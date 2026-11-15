package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"manualmate/internal/ai"
	"manualmate/internal/config"
	"manualmate/internal/domain"
	"manualmate/internal/ingest"
	"manualmate/internal/store"
)

func TestApplianceUploadToChat(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("set TEST_DATABASE_URL for upload-to-chat integration test")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	schema := "flow_" + store.ID()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
	u, err := url.Parse(dbURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema+",public")
	u.RawQuery = q.Encode()
	db, err := store.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.DB.Close()
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/embed" {
			var req struct {
				Input []string `json:"input"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			vectors := make([][]float64, len(req.Input))
			for i := range vectors {
				vectors[i] = make([]float64, 384)
				vectors[i][0] = 1
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"embeddings": vectors})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"content": `{"answer":"Hold Quiet for three seconds.","citations":[1]}`}})
	}))
	defer model.Close()
	c := config.Config{Password: "integration-test-password", SessionSecret: strings.Repeat("s", 32), Origin: "https://manualmate.test", UploadDir: t.TempDir(), OllamaURL: model.URL, Provider: "ollama", EmbedModel: "all-minilm:22m", ChatModel: "test-model"}
	client := ai.New(c)
	gate := make(chan struct{}, 1)
	app, err := New(c, db, client, gate)
	if err != nil {
		t.Fatal(err)
	}
	handler := app.Handler()
	request := func(method, path string, body io.Reader, cookie *http.Cookie, contentType string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, body)
		r.Header.Set("Origin", c.Origin)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		if contentType != "" {
			r.Header.Set("Content-Type", contentType)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	login := request("POST", "/api/login", strings.NewReader(`{"password":"integration-test-password"}`), nil, "application/json")
	if login.Code != 200 {
		t.Fatalf("login: %d %s", login.Code, login.Body)
	}
	cookie := login.Result().Cookies()[0]
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	_ = form.WriteField("name", "Integration coffee maker")
	_ = form.WriteField("category", "kitchen")
	file, err := form.CreateFormFile("manual", "manual.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(file, "Quiet mode: Hold Quiet for three seconds to enable Quiet Mode. The moon indicator lights up.")
	_ = form.Close()
	upload := request("POST", "/api/appliances", &body, cookie, form.FormDataContentType())
	if upload.Code != 202 {
		t.Fatalf("upload: %d %s", upload.Code, upload.Body)
	}
	var a domain.Appliance
	if err = json.Unmarshal(upload.Body.Bytes(), &a); err != nil {
		t.Fatal(err)
	}
	workerCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	worker := ingest.Worker{Store: db, AI: client, Gate: gate}
	go func() { defer close(done); worker.Run(workerCtx) }()
	defer func() { stop(); <-done }()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		a, err = db.Appliance(ctx, a.ID)
		if err != nil {
			t.Fatal(err)
		}
		if a.Status == "ready" || a.Status == "failed" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if a.Status != "ready" {
		t.Fatalf("ingestion: %#v", a)
	}
	chats, err := db.Chats(ctx, a.ID)
	if err != nil || len(chats) != 1 {
		t.Fatalf("automatic first chat: %v %v", chats, err)
	}
	ask := request("POST", fmt.Sprintf("/api/chats/%s/messages", chats[0].ID), strings.NewReader(`{"question":"How do I enable quiet mode?"}`), cookie, "application/json")
	if ask.Code != 200 {
		t.Fatalf("ask: %d %s", ask.Code, ask.Body)
	}
	var history []domain.Message
	if err = json.Unmarshal(ask.Body.Bytes(), &history); err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 || history[1].Sources[0].Page != 1 {
		t.Fatalf("bad sourced answer: %#v", history)
	}
	manual := request("GET", fmt.Sprintf("/api/appliances/%s/manual", a.ID), nil, cookie, "")
	if manual.Code != 200 || !strings.Contains(manual.Body.String(), "Quiet") {
		t.Fatalf("manual: %d", manual.Code)
	}
	removed := request("DELETE", "/api/appliances/"+a.ID, nil, cookie, "")
	if removed.Code != 200 {
		t.Fatalf("delete: %s", removed.Body)
	}
	if _, err = os.Stat(filepath.Join(c.UploadDir, a.ID+".txt")); !os.IsNotExist(err) {
		t.Fatal("original file remained after delete")
	}
}
