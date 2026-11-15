package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"manualmate/internal/config"
	"manualmate/internal/domain"
)

func TestAnswerSources(t *testing.T) {
	chunks := []domain.Chunk{{ID: 17, Page: 12, Text: "Hold Quiet for three seconds."}, {ID: 19, Page: 13, Text: "Press Display twice."}}
	for _, tc := range []struct {
		name, raw   string
		wantSources int
		wantErr     bool
	}{
		{"valid", `{"answer":"Press Display twice.","citations":[2,2]}`, 1, false},
		{"invented source", `{"answer":"Reset it.","citations":[77]}`, 0, true},
		{"missing answer", `{"answer":"Not found in the manual.","citations":[]}`, 0, false},
		{"unsupported answer", `{"answer":"Reset it.","citations":[]}`, 0, false},
		{"invalid json", `The answer is 42`, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			answer, sources, err := ValidateAnswer(tc.raw, chunks)
			if (err != nil) != tc.wantErr {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(sources) != tc.wantSources {
				t.Fatalf("sources: %v", sources)
			}
			if tc.name == "valid" && sources[0].Page != 13 {
				t.Fatal("source page mismatch")
			}
			if tc.name == "unsupported answer" && answer != NotFound {
				t.Fatal("uncited answer was accepted")
			}
		})
	}
}
func TestEmbeddingContract(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/embed" {
			t.Errorf("wrong path %s", r.URL.Path)
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["truncate"] != false {
			t.Error("silent truncation enabled")
		}
		v := make([]float64, Dimensions)
		v[0] = 1
		_ = json.NewEncoder(w).Encode(map[string]any{"embeddings": [][]float64{v}})
	}))
	defer server.Close()
	c := New(config.Config{OllamaURL: server.URL, EmbedModel: "all-minilm:22m"})
	v, err := c.Embed(context.Background(), []string{"quiet mode"})
	if err != nil || len(v) != 1 {
		t.Fatalf("%v %v", v, err)
	}
}
func TestEmbeddingDimensionMismatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"embeddings":[[1,2,3]]}`)) }))
	defer srv.Close()
	c := New(config.Config{OllamaURL: srv.URL})
	if _, err := c.Embed(context.Background(), []string{"test"}); err == nil {
		t.Fatal("accepted incompatible vectors")
	}
}
func TestHostedChatAndRateLimit(t *testing.T) {
	for _, status := range []int{200, 429} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer test-only-key" {
					t.Error("missing server-side key")
				}
				var payload map[string]any
				_ = json.NewDecoder(r.Body).Decode(&payload)
				if payload["model"] != "test-model" {
					t.Error("model mismatch")
				}
				w.WriteHeader(status)
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": `{"answer":"Press Display twice.","citations":[1]}`}}}})
			}))
			defer srv.Close()
			c := New(config.Config{Provider: "groq", APIURL: srv.URL, APIModel: "test-model", APIKey: "test-only-key"})
			a, sources, err := c.Answer(context.Background(), "brightness", []domain.Chunk{{Page: 13, Text: "Press Display twice."}})
			if status == 429 {
				if err == nil || !strings.Contains(err.Error(), "rate limit") {
					t.Fatalf("%v", err)
				}
				return
			}
			if err != nil || a != "Press Display twice." || len(sources) != 1 {
				t.Fatalf("%s %v %v", a, sources, err)
			}
		})
	}
}
func TestLocalChatBudget(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Options struct {
				Context int `json:"num_ctx"`
				Threads int `json:"num_thread"`
			} `json:"options"`
			Stream bool `json:"stream"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body.Options.Context != 2048 || body.Options.Threads != 1 || body.Stream {
			t.Error("local resource budget changed")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"content": `{"answer":"Hold Quiet for three seconds.","citations":[1]}`}})
	}))
	defer srv.Close()
	c := New(config.Config{Provider: "ollama", OllamaURL: srv.URL})
	_, sources, err := c.Answer(context.Background(), "quiet mode", []domain.Chunk{{Page: 12, Text: "Hold Quiet for three seconds."}})
	if err != nil || len(sources) != 1 {
		t.Fatalf("%v %v", sources, err)
	}
}
