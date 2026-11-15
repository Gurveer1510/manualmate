package rag

import (
	"strings"
	"unicode"

	"manualmate/internal/domain"
)

// Small, overlapping windows fit MiniLM's context and retain physical PDF pages.
func ChunkPages(pages []string) []domain.Chunk {
	var chunks []domain.Chunk
	for page, raw := range pages {
		text := []rune(strings.Join(strings.Fields(raw), " "))
		for start := 0; start < len(text); {
			end := min(start+650, len(text))
			if end < len(text) {
				for i := end; i > start+450; i-- {
					if unicode.IsSpace(text[i-1]) {
						end = i
						break
					}
				}
			}
			piece := strings.TrimSpace(string(text[start:end]))
			if piece != "" {
				chunks = append(chunks, domain.Chunk{Page: page + 1, Text: piece})
			}
			if end == len(text) {
				break
			}
			start = end - 90
			for start < end && !unicode.IsSpace(text[start]) {
				start++
			}
		}
	}
	return chunks
}
