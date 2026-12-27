package store

import (
	"context"
	"github.com/jackc/pgx/v5"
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
		if err = s.Create(ctx, "owner", item, nil); err != nil {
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

func TestUpgradeSharedLibrary(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("set TEST_DATABASE_URL for migration test")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	// Re-run the upgrade against an isolated copy of the old schema and
	// existing data, simulating both the first deployment and a restart.
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	schemaName := "upgrade_" + ID()
	if _, err = tx.Exec(ctx, "CREATE SCHEMA "+schemaName+"; SET LOCAL search_path TO "+schemaName+",public;"+schema+"\n"+manualFilesMigration); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO appliances(id,name,filename,filepath,embedding_model) VALUES ('legacy','Oven','oven.pdf','','old');
		INSERT INTO manual_files(appliance_id,content) VALUES('legacy','original');
		INSERT INTO chats(id,appliance_id) VALUES ('prior','legacy');
		INSERT INTO messages(chat_id,role,content) VALUES ('prior','user','Existing question')`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err = tx.Exec(ctx, accountsMigration); err != nil {
			t.Fatal(err)
		}
	}
	var owner, body, question string
	err = tx.QueryRow(ctx, `SELECT username, convert_from(f.content,'UTF8'),m.content FROM appliances a
		JOIN manual_files f ON f.appliance_id=a.id
		JOIN chats c ON c.appliance_id=a.id JOIN messages m ON m.chat_id=c.id WHERE a.id='legacy'`).Scan(&owner, &body, &question)
	if err != nil || owner != "owner" || body != "original" || question != "Existing question" {
		t.Fatal("legacy data not preserved", err)
	}
}
