package rag

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"unicode/utf8"
)

const MaxExtractedBytes = 4 << 20

type cappedBuffer struct {
	data  []byte
	limit int
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if len(b.data)+len(p) > b.limit {
		return 0, errors.New("extracted text is too large")
	}
	b.data = append(b.data, p...)
	return len(p), nil
}

func Extract(ctx context.Context, path string, pdf bool) ([]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return ExtractReader(ctx, file, pdf)
}

func ExtractReader(ctx context.Context, src io.Reader, pdf bool) ([]string, error) {
	var text []byte
	if pdf {
		out := &cappedBuffer{limit: MaxExtractedBytes}
		stderr := &cappedBuffer{limit: 4096}
		cmd := exec.CommandContext(ctx, "pdftotext", "-layout", "-enc", "UTF-8", "-f", "1", "-l", "301", "-", "-")
		cmd.Stdin = src
		cmd.Stdout, cmd.Stderr = out, stderr
		if err := cmd.Run(); err != nil {
			return nil, fmt.Errorf("PDF extraction failed; use an unlocked, text-based PDF: %w", err)
		}
		text = out.data
	} else {
		var err error
		text, err = io.ReadAll(io.LimitReader(src, MaxExtractedBytes+1))
		if err != nil {
			return nil, err
		}
		if len(text) > MaxExtractedBytes {
			return nil, errors.New("text manual exceeds 4 MB")
		}
	}
	if !utf8.Valid(text) {
		return nil, errors.New("text manuals must use UTF-8 encoding")
	}
	pages := strings.Split(strings.ReplaceAll(string(text), "\x00", ""), "\f")
	if len(pages) > 1 && strings.TrimSpace(pages[len(pages)-1]) == "" {
		pages = pages[:len(pages)-1]
	}
	if len(pages) > 300 {
		return nil, errors.New("manual exceeds the 300-page limit")
	}
	if len(strings.TrimSpace(string(text))) < 30 {
		return nil, errors.New("no readable text found; scanned PDFs need OCR before upload")
	}
	return pages, nil
}
