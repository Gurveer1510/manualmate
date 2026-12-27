package store

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"manualmate/internal/domain"
)

//go:embed schema.sql
var schema string

//go:embed migrations/001_manual_files.sql
var manualFilesMigration string

//go:embed migrations/002_accounts.sql
var accountsMigration string

type Store struct{ DB *pgxpool.Pool }

var ErrNotFound = pgx.ErrNoRows

func ID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func Open(ctx context.Context, url string) (*Store, error) {
	c, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	c.MaxConns, c.MinConns = 4, 0
	p, err := pgxpool.NewWithConfig(ctx, c)
	if err != nil {
		return nil, err
	}
	if err = p.Ping(ctx); err != nil {
		p.Close()
		return nil, err
	}
	s := &Store{p}
	tx, err := p.Begin(ctx)
	if err != nil {
		p.Close()
		return nil, err
	}
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(7712401)"); err == nil {
		_, err = tx.Exec(ctx, schema+"\n"+manualFilesMigration+"\n"+accountsMigration)
	}
	if err == nil {
		err = tx.Commit(ctx)
	} else {
		_ = tx.Rollback(ctx)
	}
	if err != nil {
		p.Close()
		return nil, err
	}
	return s, nil
}

const applianceColumns = `id,name,model,category,filename,filepath,status,stage,error,pages,chunks,progress,embedding_model,created_at`

func scanAppliance(row pgx.Row) (a domain.Appliance, err error) {
	err = row.Scan(&a.ID, &a.Name, &a.Model, &a.Category, &a.Filename, &a.Filepath, &a.Status, &a.Stage, &a.Error, &a.Pages, &a.Chunks, &a.Progress, &a.EmbeddingModel, &a.CreatedAt)
	return
}
func (s *Store) List(ctx context.Context, username string) ([]domain.Appliance, error) {
	rows, err := s.DB.Query(ctx, "SELECT "+applianceColumns+" FROM appliances WHERE username=$1 ORDER BY created_at DESC", username)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.Appliance{}
	for rows.Next() {
		a, err := scanAppliance(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, a)
	}
	return items, rows.Err()
}
func (s *Store) Appliance(ctx context.Context, id string) (domain.Appliance, error) {
	return scanAppliance(s.DB.QueryRow(ctx, "SELECT "+applianceColumns+" FROM appliances WHERE id=$1", id))
}
func (s *Store) OwnedAppliance(ctx context.Context, username, id string) (domain.Appliance, error) {
	return scanAppliance(s.DB.QueryRow(ctx, "SELECT "+applianceColumns+" FROM appliances WHERE id=$1 AND username=$2", id, username))
}

func (s *Store) Create(ctx context.Context, username string, a domain.Appliance, content []byte) error {
	// Serialize the storage quota check with uploads.
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(7712402)"); err != nil {
		return err
	}
	var count int
	if err = tx.QueryRow(ctx, "SELECT count(*) FROM appliances WHERE username=$1", username).Scan(&count); err != nil {
		return err
	}
	if count >= 100 {
		return errors.New("workspace limit is 100 appliances; remove an unused appliance first")
	}
	_, err = tx.Exec(ctx, `INSERT INTO appliances (id,name,model,category,filename,filepath,embedding_model,username) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, a.ID, a.Name, a.Model, a.Category, a.Filename, a.Filepath, a.EmbeddingModel, username)
	if err != nil {
		return err
	}
	if a.Filepath == "" {
		if _, err = tx.Exec(ctx, "INSERT INTO manual_files(appliance_id,content) VALUES($1,$2)", a.ID, content); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
func (s *Store) ManualBytes(ctx context.Context, id string) ([]byte, error) {
	var content []byte
	err := s.DB.QueryRow(ctx, "SELECT content FROM manual_files WHERE appliance_id=$1", id).Scan(&content)
	return content, err
}
func (s *Store) Delete(ctx context.Context, id string) error {
	tag, err := s.DB.Exec(ctx, "DELETE FROM appliances WHERE id=$1", id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}
func (s *Store) Retry(ctx context.Context, username, id string) error {
	tag, err := s.DB.Exec(ctx, `UPDATE appliances SET status='queued',stage='Waiting to read your manual',error='',progress=0 WHERE id=$1 AND username=$2 AND status='failed'`, id, username)
	if err == nil && tag.RowsAffected() == 0 {
		return errors.New("only failed imports can be retried")
	}
	return err
}
func (s *Store) Recover(ctx context.Context, model string) error {
	_, err := s.DB.Exec(ctx, `UPDATE appliances SET status='queued',stage='Waiting to reindex',progress=0
		WHERE status='processing' OR (status='ready' AND embedding_model <> $1)`, model)
	return err
}
func (s *Store) Claim(ctx context.Context) (domain.Appliance, error) {
	return scanAppliance(s.DB.QueryRow(ctx, `UPDATE appliances SET status='processing',stage='Reading your manual',progress=5 WHERE id=(SELECT id FROM appliances WHERE status='queued' ORDER BY created_at LIMIT 1 FOR UPDATE SKIP LOCKED) RETURNING `+applianceColumns))
}
func (s *Store) Progress(ctx context.Context, id, stage string, progress int) error {
	tag, err := s.DB.Exec(ctx, `UPDATE appliances SET stage=$2,progress=$3 WHERE id=$1 AND status='processing'`, id, stage, progress)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}
func (s *Store) Fail(ctx context.Context, id string, cause error) error {
	_, err := s.DB.Exec(ctx, `UPDATE appliances SET status='failed',stage='Import needs attention',error=$2 WHERE id=$1 AND status='processing'`, id, cause.Error())
	return err
}
func Vector(v []float64) string {
	parts := make([]string, len(v))
	for i, n := range v {
		parts[i] = strconv.FormatFloat(n, 'g', -1, 64)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

// Chunks, readiness, and the first chat commit together.
func (s *Store) Finish(ctx context.Context, a domain.Appliance, chunks []domain.Chunk, pages int) error {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "DELETE FROM chunks WHERE appliance_id=$1", a.ID); err != nil {
		return err
	}
	batch := &pgx.Batch{}
	for _, c := range chunks {
		batch.Queue(`INSERT INTO chunks(appliance_id,page,body,embedding) VALUES($1,$2,$3,$4::vector)`, a.ID, c.Page, c.Text, Vector(c.Vector))
	}
	if err = tx.SendBatch(ctx, batch).Close(); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO chats(id,appliance_id) SELECT $1,$2 WHERE NOT EXISTS (SELECT 1 FROM chats WHERE appliance_id=$2)`, ID(), a.ID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE appliances SET status='ready',stage='Ready to chat',progress=100,pages=$2,chunks=$3,embedding_model=$4,error='' WHERE id=$1`, a.ID, pages, len(chunks), a.EmbeddingModel)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Exact vector search avoids a memory-heavy ANN index for a small library.
func (s *Store) Search(ctx context.Context, id, question string, vector []float64) ([]domain.Chunk, error) {
	rows, err := s.DB.Query(ctx, `WITH semantic AS (
 SELECT id,1-(embedding <=> $2::vector) AS similarity,
 row_number() OVER(ORDER BY embedding <=> $2::vector) AS rank
 FROM chunks WHERE appliance_id=$1 ORDER BY embedding <=> $2::vector LIMIT 12
), lexical AS (
 SELECT id,row_number() OVER(ORDER BY ts_rank_cd(search,websearch_to_tsquery('english',$3)) DESC) AS rank
 FROM chunks WHERE appliance_id=$1 AND search @@ websearch_to_tsquery('english',$3)
 ORDER BY ts_rank_cd(search,websearch_to_tsquery('english',$3)) DESC LIMIT 12
), fused AS (
 SELECT coalesce(s.id,l.id) AS id,coalesce(s.similarity,0) AS similarity,
 coalesce(1.0/(60+s.rank),0)+coalesce(1.0/(60+l.rank),0) AS score
 FROM semantic s FULL JOIN lexical l ON s.id=l.id
 WHERE s.similarity>=0.20 OR l.id IS NOT NULL
)
SELECT c.id,c.page,c.body,f.similarity FROM fused f JOIN chunks c ON c.id=f.id ORDER BY f.score DESC,c.id LIMIT 3`, id, Vector(vector), question)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []domain.Chunk{}
	for rows.Next() {
		var c domain.Chunk
		if err = rows.Scan(&c.ID, &c.Page, &c.Text, &c.Score); err != nil {
			return nil, err
		}
		result = append(result, c)
	}
	return result, rows.Err()
}
func (s *Store) Chats(ctx context.Context, id string) ([]domain.Chat, error) {
	rows, err := s.DB.Query(ctx, `SELECT id,appliance_id,title,created_at FROM chats WHERE appliance_id=$1 ORDER BY created_at DESC LIMIT 100`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.Chat{}
	for rows.Next() {
		var c domain.Chat
		if err = rows.Scan(&c.ID, &c.ApplianceID, &c.Title, &c.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, c)
	}
	return items, rows.Err()
}
func (s *Store) NewChat(ctx context.Context, username, id string) (domain.Chat, error) {
	c := domain.Chat{ID: ID(), ApplianceID: id, Title: "New chat"}
	err := s.DB.QueryRow(ctx, `INSERT INTO chats(id,appliance_id) SELECT $1,id FROM appliances WHERE id=$2 AND username=$3 AND status='ready' RETURNING created_at`, c.ID, id, username).Scan(&c.CreatedAt)
	return c, err
}
func (s *Store) OwnedChat(ctx context.Context, username, id string) (domain.Chat, error) {
	var c domain.Chat
	err := s.DB.QueryRow(ctx, `SELECT id,appliance_id,title,created_at FROM chats WHERE id=$1 AND EXISTS (SELECT 1 FROM appliances WHERE appliances.id=chats.appliance_id AND username=$2)`, id, username).Scan(&c.ID, &c.ApplianceID, &c.Title, &c.CreatedAt)
	return c, err
}
func (s *Store) Messages(ctx context.Context, id string) ([]domain.Message, error) {
	rows, err := s.DB.Query(ctx, `SELECT id,role,content,sources,model,created_at FROM (SELECT * FROM messages WHERE chat_id=$1 ORDER BY id DESC LIMIT 200) recent ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.Message{}
	for rows.Next() {
		var m domain.Message
		var sources []byte
		if err = rows.Scan(&m.ID, &m.Role, &m.Content, &sources, &m.Model, &m.CreatedAt); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(sources, &m.Sources); err != nil {
			return nil, err
		}
		items = append(items, m)
	}
	return items, rows.Err()
}
func (s *Store) SaveAnswer(ctx context.Context, chat, question, answer, model string, sources []domain.Chunk) error {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if sources == nil {
		sources = []domain.Chunk{}
	}
	data, err := json.Marshal(sources)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO messages(chat_id,role,content) VALUES($1,'user',$2)`, chat, question)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO messages(chat_id,role,content,sources,model) VALUES($1,'assistant',$2,$3::jsonb,$4)`, chat, answer, string(data), model)
	if err != nil {
		return err
	}
	title := []rune(question)
	if len(title) > 55 {
		title = append(title[:55], '…')
	}
	_, err = tx.Exec(ctx, `UPDATE chats SET title=$2 WHERE id=$1 AND title='New chat'`, chat, string(title))
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) String() string {
	return fmt.Sprintf("PostgreSQL pool (%d connections)", s.DB.Config().MaxConns)
}
