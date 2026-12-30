package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type User struct {
	ID          string
	DisplayName string
	// Tag は同じ表示名の別人を見分ける固有ID。変更できない
	Tag string
}

const defaultDisplayName = "ユーザー"

// UpsertUserByGoogleSub returns the user for sub, creating one with the default
// display name and a fresh tag if needed, retrying on tag collision. An existing
// user's name and tag are left alone.
func (s *Store) UpsertUserByGoogleSub(ctx context.Context, sub string) (User, error) {
	for range 5 {
		tag, err := newTag()
		if err != nil {
			return User{}, err
		}
		var u User
		err = s.pool.QueryRow(ctx, `
			INSERT INTO users (google_sub, display_name, tag) VALUES ($1, $2, $3)
			ON CONFLICT (google_sub) DO UPDATE SET google_sub = EXCLUDED.google_sub
			RETURNING id::text, display_name, tag`,
			sub, defaultDisplayName, tag).Scan(&u.ID, &u.DisplayName, &u.Tag)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation && pgErr.ConstraintName == "users_tag_key" {
			continue
		}
		return u, err
	}
	return User{}, errors.New("store: could not generate unique user tag")
}

// UpdateDisplayName changes the user's display name. The caller validates name.
func (s *Store) UpdateDisplayName(ctx context.Context, userID, name string) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE users SET display_name = $2 WHERE id = $1::uuid`, userID, name)
	return err
}

func (s *Store) CreateSession(ctx context.Context, tokenHash []byte, userID string, expiresAt time.Time) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO sessions (id_hash, user_id, expires_at) VALUES ($1, $2::uuid, $3)`,
		tokenHash, userID, expiresAt)
	return err
}

// GetSessionUser returns ErrNotFound for unknown or expired sessions.
func (s *Store) GetSessionUser(ctx context.Context, tokenHash []byte) (User, error) {
	var u User
	err := s.pool.QueryRow(ctx, `
		SELECT u.id::text, u.display_name, u.tag
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.id_hash = $1 AND s.expires_at > now()`, tokenHash).Scan(&u.ID, &u.DisplayName, &u.Tag)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return u, err
}

func (s *Store) DeleteSession(ctx context.Context, tokenHash []byte) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE id_hash = $1`, tokenHash)
	return err
}
