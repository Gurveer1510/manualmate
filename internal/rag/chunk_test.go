package rag

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestChunksPreservePagesAndOverlap(t *testing.T) {
	text := strings.Repeat("Clean the filter before starting. ", 50)
	chunks := ChunkPages([]string{"", text, "Page three has the reset procedure."})
	if len(chunks) < 3 {
		t.Fatal("expected multiple chunks")
	}
	if chunks[0].Page != 2 || chunks[len(chunks)-1].Page != 3 {
		t.Fatal("physical pages were renumbered")
	}
	for _, c := range chunks {
		if utf8.RuneCountInString(c.Text) > 650 || !utf8.ValidString(c.Text) {
			t.Fatal("invalid chunk size or encoding")
		}
	}
	first, second := []rune(chunks[0].Text), []rune(chunks[1].Text)
	if !strings.Contains(string(first), string(second[:50])) {
		t.Fatal("overlap was lost")
	}
}
func TestChunkLongWordAndUnicode(t *testing.T) {
	for _, text := range []string{strings.Repeat("x", 2000), strings.Repeat("é 你好 ", 500)} {
		chunks := ChunkPages([]string{text})
		if len(chunks) < 2 {
			t.Fatal("expected split")
		}
		for _, c := range chunks {
			if !utf8.ValidString(c.Text) {
				t.Fatal("split Unicode byte")
			}
		}
	}
}
func TestExtractionRejectsEmptyAndInvalidText(t *testing.T) {
	for _, data := range [][]byte{[]byte(" "), {0xff, 0xfe, 0xfd}} {
		path := filepath.Join(t.TempDir(), "manual.txt")
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Extract(context.Background(), path, false); err == nil {
			t.Fatal("expected rejection")
		}
	}
}
func TestExtractionPreservesFormFeedPages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manual.txt")
	if err := os.WriteFile(path, []byte("Page one: hold Quiet for three seconds.\f\fPage three: press Display twice.\f"), 0600); err != nil {
		t.Fatal(err)
	}
	pages, err := Extract(context.Background(), path, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 3 || pages[1] != "" {
		t.Fatalf("wrong pages: %#v", pages)
	}
}
