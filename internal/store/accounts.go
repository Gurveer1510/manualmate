package store

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
)

var ErrUsernameTaken = errors.New("username unavailable")

func (s *Store) PasswordHash(ctx context.Context, username string) ([]byte, error) {
	var hash []byte
	err := s.DB.QueryRow(ctx, "SELECT password_hash FROM accounts WHERE username=$1", username).Scan(&hash)
	return hash, err
}

// Commit registration and its first session together.
func (s *Store) StartSession(ctx context.Context, username string, newHash, tokenHash []byte) error {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if newHash != nil {
		tag, err := tx.Exec(ctx, "INSERT INTO accounts(username,password_hash) VALUES($1,$2) ON CONFLICT DO NOTHING", username, newHash)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrUsernameTaken
		}
	}
	if _, err = tx.Exec(ctx, "DELETE FROM sessions WHERE expires_at <= now()"); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "INSERT INTO sessions(token_hash,username,expires_at) VALUES($1,$2,now()+interval '12 hours')", tokenHash, username); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) SessionUser(ctx context.Context, tokenHash []byte) (string, error) {
	var name string
	err := s.DB.QueryRow(ctx, "SELECT username FROM sessions WHERE token_hash=$1 AND expires_at>now()", tokenHash).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return name, err
}

func (s *Store) EndSession(ctx context.Context, tokenHash []byte) error {
	_, err := s.DB.Exec(ctx, "DELETE FROM sessions WHERE token_hash=$1", tokenHash)
	return err
}
