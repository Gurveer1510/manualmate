package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
	"manualmate/internal/ai"
	"manualmate/internal/config"
	"manualmate/internal/domain"
	"manualmate/internal/store"
	"manualmate/internal/web"
)

type Server struct {
	Config       config.Config
	Store        *store.Store
	AI           *ai.Client
	Gate         chan struct{}
	passwordHash []byte
	loginLimit   limiter
	wakeWorker   func()
}

func New(c config.Config, db *store.Store, model *ai.Client, gate chan struct{}, wakeWorker func()) (*Server, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(c.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	return &Server{Config: c, Store: db, AI: model, Gate: gate, passwordHash: hash, wakeWorker: wakeWorker}, nil
}
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]string{"status": "ok"}) })
	mux.HandleFunc("POST /api/login", s.login)
	mux.HandleFunc("POST /api/register", s.register)
	mux.HandleFunc("POST /api/logout", s.protect(s.logout))
	mux.HandleFunc("GET /api/status", s.protect(s.status))
	mux.HandleFunc("GET /api/appliances", s.protect(s.list))
	mux.HandleFunc("POST /api/appliances", s.protect(s.upload))
	mux.HandleFunc("DELETE /api/appliances/{id}", s.protect(s.remove))
	mux.HandleFunc("POST /api/appliances/{id}/retry", s.protect(s.retry))
	mux.HandleFunc("GET /api/appliances/{id}/manual", s.protect(s.manual))
	mux.HandleFunc("GET /api/appliances/{id}/chats", s.protect(s.chats))
	mux.HandleFunc("POST /api/appliances/{id}/chats", s.protect(s.newChat))
	mux.HandleFunc("GET /api/chats/{id}/messages", s.protect(s.messages))
	mux.HandleFunc("POST /api/chats/{id}/messages", s.protect(s.ask))
	mux.Handle("GET /", web.Handler())
	return s.middleware(mux)
}
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
func serverError(w http.ResponseWriter, err error) {
	slog.Error("request failed", "error", err)
	if errors.Is(err, store.ErrNotFound) {
		fail(w, 404, "This item no longer exists.")
	} else {
		fail(w, 500, "Something went wrong. Please try again.")
	}
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"username": username(r), "provider": s.Config.Provider, "model": s.AI.ModelName(), "embedding_provider": s.Config.EmbedProvider, "embedding_model": s.Config.EmbedModel, "local": s.Config.Provider == "ollama"})
}
func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	a, err := s.Store.List(r.Context(), username(r))
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, 200, a)
}

func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, (10<<20)+(64<<10))
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		fail(w, 400, "Upload a PDF or TXT manual under 10 MB.")
		return
	}
	defer r.MultipartForm.RemoveAll()
	name := strings.TrimSpace(r.FormValue("name"))
	model := strings.TrimSpace(r.FormValue("model"))
	category := r.FormValue("category")
	if name == "" || utf8.RuneCountInString(name) > 80 || utf8.RuneCountInString(model) > 80 {
		fail(w, 400, "Use an appliance name and model under 80 characters.")
		return
	}
	allowed := map[string]bool{"kitchen": true, "laundry": true, "climate": true, "cleaning": true, "other": true}
	if !allowed[category] {
		category = "other"
	}
	file, header, err := r.FormFile("manual")
	if err != nil {
		fail(w, 400, "Choose a manual.")
		return
	}
	defer file.Close()
	ext := strings.ToLower(filepath.Ext(header.Filename))
	if (ext != ".pdf" && ext != ".txt") || header.Size > 10<<20 {
		fail(w, 400, "Use a PDF or TXT file under 10 MB.")
		return
	}
	if ext == ".txt" && header.Size > 4<<20 {
		fail(w, 400, "TXT manuals must be under 4 MB.")
		return
	}
	if ext == ".pdf" {
		magic := make([]byte, 5)
		if _, err = io.ReadFull(file, magic); err != nil || string(magic) != "%PDF-" {
			fail(w, 400, "This file does not look like a PDF.")
			return
		}
		if _, err = file.Seek(0, 0); err != nil {
			serverError(w, err)
			return
		}
	}
	id := store.ID()
	a := domain.Appliance{ID: id, Name: name, Model: model, Category: category, Filename: filepath.Base(header.Filename), EmbeddingModel: s.Config.EmbedModel}
	var content []byte
	if s.Config.ManualStorage == "postgres" {
		content, err = io.ReadAll(file)
	} else {
		a.Filepath = filepath.Join(s.Config.UploadDir, id+ext)
		err = saveFile(a.Filepath, file)
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if err = s.Store.Create(r.Context(), username(r), a, content); err != nil {
		if a.Filepath != "" {
			os.Remove(a.Filepath)
		}
		serverError(w, err)
		return
	}
	s.wakeWorker()
	a, err = s.Store.OwnedAppliance(r.Context(), username(r), id)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, 202, a)
}
func saveFile(path string, src io.Reader) error {
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, src)
	err = errors.Join(copyErr, out.Close())
	if err != nil {
		os.Remove(path)
	}
	return err
}
func (s *Server) remove(w http.ResponseWriter, r *http.Request) {
	a, err := s.Store.OwnedAppliance(r.Context(), username(r), r.PathValue("id"))
	if err != nil {
		serverError(w, err)
		return
	}
	if err = s.Store.Delete(r.Context(), a.ID); err != nil {
		serverError(w, err)
		return
	}
	if a.Filepath != "" {
		if err = os.Remove(a.Filepath); err != nil && !os.IsNotExist(err) {
			slog.Error("remove manual file", "appliance", a.ID, "error", err)
		}
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
func (s *Server) retry(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.Retry(r.Context(), username(r), r.PathValue("id")); err != nil {
		fail(w, 409, "Only failed imports can be retried.")
		return
	}
	s.wakeWorker()
	writeJSON(w, 202, map[string]bool{"ok": true})
}
func (s *Server) manual(w http.ResponseWriter, r *http.Request) {
	a, err := s.Store.OwnedAppliance(r.Context(), username(r), r.PathValue("id"))
	if err != nil {
		serverError(w, err)
		return
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": a.Filename}))
	if strings.EqualFold(filepath.Ext(a.Filename), ".pdf") {
		w.Header().Set("Content-Type", "application/pdf")
	} else {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	}
	if a.Filepath != "" {
		http.ServeFile(w, r, a.Filepath)
		return
	}
	content, err := s.Store.ManualBytes(r.Context(), a.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	http.ServeContent(w, r, a.Filename, a.CreatedAt, bytes.NewReader(content))
}
func (s *Server) chats(w http.ResponseWriter, r *http.Request) {
	if _, err := s.Store.OwnedAppliance(r.Context(), username(r), r.PathValue("id")); err != nil {
		serverError(w, err)
		return
	}
	c, err := s.Store.Chats(r.Context(), r.PathValue("id"))
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, 200, c)
}
func (s *Server) newChat(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.NewChat(r.Context(), username(r), r.PathValue("id"))
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, 201, c)
}
func (s *Server) messages(w http.ResponseWriter, r *http.Request) {
	if _, err := s.Store.OwnedChat(r.Context(), username(r), r.PathValue("id")); err != nil {
		serverError(w, err)
		return
	}
	m, err := s.Store.Messages(r.Context(), r.PathValue("id"))
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, 200, m)
}
func (s *Server) ask(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var input struct {
		Question string `json:"question"`
	}
	if json.NewDecoder(r.Body).Decode(&input) != nil {
		fail(w, 400, "Enter a question.")
		return
	}
	input.Question = strings.TrimSpace(input.Question)
	if input.Question == "" || utf8.RuneCountInString(input.Question) > 500 {
		fail(w, 400, "Ask a question between 1 and 500 characters.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 150*time.Second)
	defer cancel()
	chat, err := s.Store.OwnedChat(ctx, username(r), r.PathValue("id"))
	if err != nil {
		serverError(w, err)
		return
	}
	a, err := s.Store.OwnedAppliance(ctx, username(r), chat.ApplianceID)
	if err != nil {
		serverError(w, err)
		return
	}
	if a.Status != "ready" {
		fail(w, 409, "Wait for this manual to finish indexing.")
		return
	}
	if a.EmbeddingModel != s.Config.EmbedModel {
		fail(w, 409, "This manual is waiting to be indexed with the current embedding model.")
		return
	}
	select {
	case s.Gate <- struct{}{}:
		defer func() { <-s.Gate }()
	default:
		fail(w, 429, "The model is busy with another question or import. Try again shortly.")
		return
	}
	query := input.Question
	history, err := s.Store.Messages(ctx, chat.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if isFollowup(query) {
		for i := len(history) - 1; i >= 0; i-- {
			if history[i].Role == "user" {
				query = history[i].Content + "\nFollow-up: " + query
				break
			}
		}
	}
	vector, err := s.AI.Embed(ctx, []string{query})
	if err != nil {
		fail(w, 502, err.Error())
		return
	}
	chunks, err := s.Store.Search(ctx, a.ID, query, vector[0])
	if err != nil {
		serverError(w, err)
		return
	}
	answer, sources, err := s.AI.Answer(ctx, query, chunks)
	if err != nil {
		fail(w, 502, err.Error())
		return
	}
	if err = s.Store.SaveAnswer(ctx, chat.ID, input.Question, answer, s.AI.ModelName(), sources); err != nil {
		serverError(w, err)
		return
	}
	messages, err := s.Store.Messages(ctx, chat.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, 200, messages)
}
func isFollowup(q string) bool {
	q = strings.ToLower(q)
	for _, prefix := range []string{"and ", "what about ", "how about ", "why ", "does it ", "can it ", "is it "} {
		if strings.HasPrefix(q, prefix) {
			return true
		}
	}
	return false
}

func (s *Server) String() string { return fmt.Sprintf("ManualMate on %s", s.Config.Addr) }
