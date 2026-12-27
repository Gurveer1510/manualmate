package store

import (
	"context"
	"os"
	"testing"

	"manualmate/internal/domain"
)

func TestDatabaseLifecycle(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to run pgvector integration tests")
	}
	ctx := context.Background()
	s, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()
	vector := make([]float64, 384)
	vector[0] = 1
	a := domain.Appliance{ID: ID(), Name: "Test coffee machine", Category: "kitchen", Filename: "test.txt", Filepath: "unused", EmbeddingModel: "all-minilm:22m"}
	b := a
	b.ID = ID()
	b.Name = "Different appliance"
	for _, item := range []domain.Appliance{a, b} {
		if err = s.Create(ctx, item, nil); err != nil {
			t.Fatal(err)
		}
		defer s.Delete(ctx, item.ID)
	}
	for _, item := range []domain.Appliance{a, b} {
		if err = s.Finish(ctx, item, []domain.Chunk{{Page: 12, Text: item.Name + " Hold Quiet for three seconds.", Vector: vector}}, 12); err != nil {
			t.Fatal(err)
		}
	}
	a, err = s.Appliance(ctx, a.ID)
	if err != nil || a.Status != "ready" {
		t.Fatalf("appliance not ready: %v", err)
	}
	chunks, err := s.Search(ctx, a.ID, "quiet mode", vector)
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 1 || chunks[0].Page != 12 || chunks[0].Text != "Test coffee machine Hold Quiet for three seconds." {
		t.Fatalf("cross-appliance retrieval: %#v", chunks)
	}
	chats, err := s.Chats(ctx, a.ID)
	if err != nil || len(chats) != 1 {
		t.Fatalf("first chat not created: %#v %v", chats, err)
	}
	if err = s.SaveAnswer(ctx, chats[0].ID, "quiet mode?", "Hold Quiet for three seconds.", "test-model", chunks); err != nil {
		t.Fatal(err)
	}
	messages, err := s.Messages(ctx, chats[0].ID)
	if err != nil || len(messages) != 2 || messages[1].Sources[0].Page != 12 {
		t.Fatalf("bad history: %#v %v", messages, err)
	}
	if err = s.Delete(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err = s.DB.QueryRow(ctx, "SELECT count(*) FROM chunks WHERE appliance_id=$1", a.ID).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatal("chunks not cascaded")
	}
}
