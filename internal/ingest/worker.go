package ingest

import (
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
}

func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		a, err := w.Store.Claim(ctx)
		if errors.Is(err, store.ErrNotFound) {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				continue
			}
		}
		if err != nil {
			slog.Error("claim import", "error", err)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				continue
			}
		}
		jobCtx, cancel := context.WithTimeout(ctx, 30*time.Minute)
		err = w.process(jobCtx, a)
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.Error("import failed", "appliance", a.ID, "error", err)
			w.Store.Fail(ctx, a.ID, err)
		}
	}
}

func (w *Worker) process(ctx context.Context, a domain.Appliance) error {
	extractCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	pages, err := rag.Extract(extractCtx, a.Filepath, strings.EqualFold(filepath.Ext(a.Filepath), ".pdf"))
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
	return w.Store.Finish(ctx, a, chunks, len(pages))
}
