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
	"os/exec"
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
	for _, storage := range []string{"filesystem", "postgres"} {
		t.Run(storage, func(t *testing.T) { testUploadToChat(t, storage, false) })
	}
	t.Run("postgres PDF", func(t *testing.T) {
		if _, err := exec.LookPath("pdftotext"); err != nil {
			t.Skip("install Poppler for PDF integration")
		}
		testUploadToChat(t, "postgres", true)
	})
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func testUploadToChat(t *testing.T, storage string, pdf bool) {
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
		cf := r.URL.Path == "/client/v4/accounts/test-account/ai/run/"+config.CloudflareModel
		if r.URL.Path == "/api/embed" || cf {
			var req struct {
				Input []string `json:"input"`
				Text  []string `json:"text"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			if cf {
				if r.Header.Get("Authorization") != "Bearer test-cf" || len(req.Text) == 0 {
					t.Error("invalid Workers AI request")
				}
				req.Input = req.Text
			}
			vectors := make([][]float64, len(req.Input))
			for i := range vectors {
				vectors[i] = make([]float64, 384)
				vectors[i][0] = 1
			}
			if cf {
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{"data": vectors}})
			} else {
				_ = json.NewEncoder(w).Encode(map[string]any{"embeddings": vectors})
			}
			return
		}
		message := map[string]string{"content": `{"answer":"Hold Quiet for three seconds.","citations":[1]}`}
		if r.URL.Path == "/chat/completions" {
			_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": message}}})
		} else {
			_ = json.NewEncoder(w).Encode(map[string]any{"message": message})
		}
	}))
	defer model.Close()
	c := config.Config{Password: "integration-test-password", SessionSecret: strings.Repeat("s", 32), Origin: "https://manualmate.test", UploadDir: t.TempDir(), OllamaURL: model.URL, Provider: "ollama", EmbedModel: "all-minilm:22m", ChatModel: "test-model"}
	c.SecureCookies = true
	c.ManualStorage = storage
	if storage == "postgres" {
		c.EmbedProvider, c.EmbedModel = "cloudflare", config.CloudflareModel
		c.CloudflareAccountID, c.CloudflareToken = "test-account", "test-cf"
		c.Provider, c.APIURL, c.APIModel, c.APIKey = "groq", model.URL, "test-model", "test-groq"
	}
	client := ai.New(c)
	mockURL, _ := url.Parse(model.URL)
	client.HTTP.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "api.cloudflare.com" {
			r = r.Clone(r.Context())
			r.URL.Scheme, r.URL.Host = mockURL.Scheme, mockURL.Host
		}
		if r.URL.Host != mockURL.Host {
			return nil, fmt.Errorf("unexpected model host %s", r.URL.Host)
		}
		return http.DefaultTransport.RoundTrip(r)
	})
	gate := make(chan struct{}, 1)
	worker := ingest.New(db, client, gate)
	app, err := New(c, db, client, gate, worker.Wake)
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
	login := request("POST", "/api/login", strings.NewReader(`{"username":"owner","password":"integration-test-password"}`), nil, "application/json")
	if login.Code != 200 {
		t.Fatalf("login: %d %s", login.Code, login.Body)
	}
	cookie := login.Result().Cookies()[0]
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("insecure cookie")
	}
	credentials := `{"username":"Alice","password":"unique-test-password"}`
	register := func(data string) *httptest.ResponseRecorder {
		return request("POST", "/api/register", strings.NewReader(data), nil, "application/json")
	}
	if register(`{"username":"OWNER","password":"another-secret"}`).Code != 409 {
		t.Fatal("owner was claimable")
	}
	first := register(credentials)
	if first.Code != 200 {
		t.Fatal(first.Code, first.Body)
	}
	if register(strings.ToLower(credentials)).Code != 409 {
		t.Fatal("duplicate name accepted")
	}
	guest := first.Result().Cookies()[0]
	tampered := *guest
	tampered.Value += "a"
	if request("GET", "/api/status", nil, &tampered, "").Code != 401 {
		t.Fatal("altered session accepted")
	}
	if request("POST", "/api/login", strings.NewReader(`{"username":"alice","password":"incorrect"}`), nil, "").Code != 401 {
		t.Fatal("wrong password accepted")
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	_ = form.WriteField("name", "Integration coffee maker")
	_ = form.WriteField("category", "kitchen")
	filename := "manual.txt"
	original := []byte("Quiet mode: Hold Quiet for three seconds to enable Quiet Mode. The moon indicator lights up.")
	wantPage := 1
	if pdf {
		filename, wantPage = "quiet-mode.pdf", 2
		original, err = os.ReadFile(filepath.Join("testdata", filename))
		if err != nil {
			t.Fatal(err)
		}
	}
	file, err := form.CreateFormFile("manual", filename)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = file.Write(original)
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
	if len(history) != 2 || len(history[1].Sources) != 1 || history[1].Sources[0].Page != wantPage {
		t.Fatalf("bad sourced answer: %#v", history)
	}
	appliancePath := "/api/appliances/" + a.ID
	messagePath := "/api/chats/" + chats[0].ID + "/messages"
	if got := request("GET", "/api/appliances", nil, guest, ""); strings.TrimSpace(got.Body.String()) != "[]" {
		t.Fatal("another user's library was visible", got.Code)
	}
	for _, tc := range []struct {
		method, path, body string
		want               int
	}{
		{"GET", appliancePath + "/manual", "", 404},
		{"GET", appliancePath + "/chats", "", 404},
		{"POST", appliancePath + "/chats", "", 404},
		{"POST", appliancePath + "/retry", "", 409},
		{"GET", messagePath, "", 404},
		{"POST", messagePath, `{"question":"Quiet mode?"}`, 404},
		{"DELETE", appliancePath, "", 404},
	} {
		if got := request(tc.method, tc.path, strings.NewReader(tc.body), guest, ""); got.Code != tc.want {
			t.Errorf("%s %s: %d", tc.method, tc.path, got.Code)
		}
	}
	if request("POST", "/api/logout", nil, guest, "").Code != 200 || request("GET", "/api/status", nil, guest, "").Code != 401 {
		t.Fatal("logout did not revoke session")
	}
	relogin := request("POST", "/api/login", strings.NewReader(credentials), nil, "")
	if relogin.Code != 200 {
		t.Fatal("account login failed", relogin.Body)
	}
	manual := request("GET", fmt.Sprintf("/api/appliances/%s/manual", a.ID), nil, cookie, "")
	if manual.Code != 200 || !bytes.Equal(manual.Body.Bytes(), original) {
		t.Fatalf("manual: %d", manual.Code)
	}
	if storage == "filesystem" {
		// Moving a legacy library preserves the originals on disk and supports
		// resuming the migration before the database is exported to Neon.
		for range 2 {
			if err := db.MigrateOriginals(ctx); err != nil {
				t.Fatal(err)
			}
		}
		content, err := db.ManualBytes(ctx, a.ID)
		if err != nil || !bytes.Equal(content, original) {
			t.Fatal("legacy original was not copied")
		}
		if err := os.Remove(a.Filepath); err != nil {
			t.Fatal(err)
		}
		migrated := request("GET", "/api/appliances/"+a.ID+"/manual", nil, cookie, "")
		if migrated.Code != 200 || !bytes.Equal(migrated.Body.Bytes(), original) {
			t.Fatal("migrated original unavailable")
		}
	} else {
		if a.Filepath != "" {
			t.Fatal("database-backed upload has a filesystem path")
		}
		if _, err = db.DB.Exec(ctx, "UPDATE appliances SET embedding_model='old-model' WHERE id=$1", a.ID); err != nil {
			t.Fatal(err)
		}
		worker.Wake()
		deadline = time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			a, err = db.Appliance(ctx, a.ID)
			if err != nil {
				t.Fatal(err)
			}
			if a.Status == "ready" && a.EmbeddingModel == c.EmbedModel {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if a.EmbeddingModel != c.EmbedModel {
			t.Fatal("old embeddings were not rebuilt")
		}
		after, err := db.Chats(ctx, a.ID)
		if err != nil || len(after) != 1 || after[0].ID != chats[0].ID {
			t.Fatal("reindex changed chat identity")
		}
	}
	removed := request("DELETE", "/api/appliances/"+a.ID, nil, cookie, "")
	if removed.Code != 200 {
		t.Fatalf("delete: %s", removed.Body)
	}
	if _, err := db.ManualBytes(ctx, a.ID); err != store.ErrNotFound {
		t.Fatal("stored original remained after delete", err)
	}
	if _, err = os.Stat(filepath.Join(c.UploadDir, a.ID+".txt")); !os.IsNotExist(err) {
		t.Fatal("original file remained after delete")
	}
}
