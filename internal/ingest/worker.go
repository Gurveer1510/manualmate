package ingest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"manualmate/internal/ai"
	"manualmate/internal/domain"
	"manualmate/internal/rag"
	"manualmate/internal/store"
)

type Worker struct {
	Store *store.Store
	AI    *ai.Client
	Gate  chan struct{}
	wake  chan struct{}
}

func New(db *store.Store, client *ai.Client, gate chan struct{}) *Worker {
	return &Worker{Store: db, AI: client, Gate: gate, wake: make(chan struct{}, 1)}
}

// Wake coalesces notifications. The database owns the durable queue.
func (w *Worker) Wake() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func (w *Worker) Run(ctx context.Context) {
	w.Wake()
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.wake:
		}
		if err := w.drain(ctx); err != nil && ctx.Err() == nil {
			slog.Error("import queue unavailable", "error", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
				w.Wake()
			}
		}
	}
}

func (w *Worker) drain(ctx context.Context) error {
	// Render may briefly run two versions. Closing this dedicated session
	// releases the import lock, including on cancellation.
	pooled, err := w.Store.DB.Acquire(ctx)
	if err != nil {
		return err
	}
	session := pooled.Hijack()
	defer session.Close(context.Background())
	if _, err = session.Exec(ctx, "SELECT pg_advisory_lock(7712403)"); err != nil {
		return err
	}
	if err = w.Store.Recover(ctx, w.AI.Config.EmbedModel); err != nil {
		return err
	}
	for {
		a, err := w.Store.Claim(ctx)
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		jobCtx, cancel := context.WithTimeout(ctx, 30*time.Minute)
		err = w.process(jobCtx, a)
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.Error("import failed", "appliance", a.ID, "error", err)
			if err = w.Store.Fail(ctx, a.ID, err); err != nil {
				return err
			}
		}
	}
}

func (w *Worker) process(ctx context.Context, a domain.Appliance) error {
	extractCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	pages, err := w.extract(extractCtx, a)
	cancel()
	if err != nil {
		return err
	}
	chunks := rag.ChunkPages(pages)
	if len(chunks) == 0 {
		return errors.New("manual has no usable text")
	}
	if len(chunks) > 2000 {
		return errors.New("manual exceeds 2,000 passages; upload a shorter manual")
	}
	for start := 0; start < len(chunks); start += 4 {
		end := min(start+4, len(chunks))
		texts := []string{}
		for _, c := range chunks[start:end] {
			texts = append(texts, c.Text)
		}
		// One model request at a time protects the small VPS.
		select {
		case w.Gate <- struct{}{}:
		case <-ctx.Done():
			return ctx.Err()
		}
		vectors, err := w.AI.Embed(ctx, texts)
		<-w.Gate
		if err != nil {
			return fmt.Errorf("could not index manual: %w", err)
		}
		for i, v := range vectors {
			chunks[start+i].Vector = v
		}
		if err = w.Store.Progress(ctx, a.ID, fmt.Sprintf("Indexing passages · %d of %d", end, len(chunks)), 10+end*85/len(chunks)); err != nil {
			return err
		}
	}
	a.EmbeddingModel = w.AI.Config.EmbedModel
	return w.Store.Finish(ctx, a, chunks, len(pages))
}

func (w *Worker) extract(ctx context.Context, a domain.Appliance) ([]string, error) {
	pdf := strings.EqualFold(filepath.Ext(a.Filename), ".pdf")
	if a.Filepath != "" {
		return rag.Extract(ctx, a.Filepath, pdf)
	}
	content, err := w.Store.ManualBytes(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	return rag.ExtractReader(ctx, bytes.NewReader(content), pdf)
}
