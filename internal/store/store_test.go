package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pressly/goose/v3"

	"kiritori/migrations"
)

// 6 characters out of lowercase letters and digits, without the look-alikes 0 1 i l o.
var newTagPattern = regexp.MustCompile(`^[23456789abcdefghjkmnpqrstuvwxyz]{6}$`)

func testURL(t *testing.T) string {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("DATABASE_URL must be set in CI")
		}
		t.Skip("DATABASE_URL not set")
	}
	return url
}

func openTest(t *testing.T) *Store {
	t.Helper()
	url := testURL(t)
	if err := Migrate(context.Background(), url); err != nil {
		t.Fatal(err)
	}
	s, err := Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func TestNewID(t *testing.T) {
	id, err := newID()
	if err != nil {
		t.Fatal(err)
	}
	if len(id) != idLength {
		t.Fatalf("len = %d, want %d", len(id), idLength)
	}
}

func TestCreateAndGetClip(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()

	c, err := s.CreateClip(ctx, NewClip{SourceID: "dQw4w9WgXcQ", Title: "test", StartSec: 10, EndSec: 40})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.pool.Exec(ctx, `DELETE FROM clips WHERE id = $1`, c.ID) })

	got, err := s.GetClip(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Platform != "youtube" || got.SourceID != "dQw4w9WgXcQ" || got.StartSec != 10 || got.EndSec != 40 || got.UserID != nil {
		t.Fatalf("unexpected clip: %+v", got)
	}

	if _, err := s.GetClip(ctx, "nonexistent"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestCreateClipRejectsLongRange(t *testing.T) {
	s := openTest(t)
	_, err := s.CreateClip(context.Background(), NewClip{SourceID: "x", Title: "t", StartSec: 0, EndSec: 61})
	if err == nil {
		t.Fatal("expected check constraint error")
	}
}

func TestUserAndSession(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	sub := "test-sub-" + time.Now().Format("150405.000000000")

	u1, err := s.UpsertUserByGoogleSub(ctx, sub)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.pool.Exec(ctx, `DELETE FROM users WHERE id = $1::uuid`, u1.ID) })
	if u1.DisplayName != "ユーザー" {
		t.Fatalf("display name = %q, want ユーザー", u1.DisplayName)
	}
	if !newTagPattern.MatchString(u1.Tag) {
		t.Fatalf("tag = %q, want %s", u1.Tag, newTagPattern)
	}

	// 表示名を変えたユーザーは、再ログインしても名前が保たれる
	if _, err := s.pool.Exec(ctx, `UPDATE users SET display_name = '変更後' WHERE id = $1::uuid`, u1.ID); err != nil {
		t.Fatal(err)
	}
	u2, err := s.UpsertUserByGoogleSub(ctx, sub)
	if err != nil {
		t.Fatal(err)
	}
	if u2.ID != u1.ID || u2.DisplayName != "変更後" || u2.Tag != u1.Tag {
		t.Fatalf("second upsert = %+v, first = %+v", u2, u1)
	}

	hash := sha256.Sum256([]byte("token-" + sub))
	if err := s.CreateSession(ctx, hash[:], u1.ID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetSessionUser(ctx, hash[:])
	if err != nil || got.ID != u1.ID || got.Tag != u1.Tag {
		t.Fatalf("GetSessionUser = %+v, %v", got, err)
	}
	var stored []byte
	if err := s.pool.QueryRow(ctx, `SELECT id_hash FROM sessions WHERE user_id = $1::uuid`, u1.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stored, hash[:]) {
		t.Fatal("stored id_hash differs from the hash passed in")
	}

	if err := s.DeleteSession(ctx, hash[:]); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetSessionUser(ctx, hash[:]); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete err = %v, want ErrNotFound", err)
	}
}

func TestExpiredSession(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	u, err := s.UpsertUserByGoogleSub(ctx, "test-expired-"+time.Now().Format("150405.000000000"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.pool.Exec(ctx, `DELETE FROM users WHERE id = $1::uuid`, u.ID) })

	hash := sha256.Sum256([]byte("expired-" + u.ID))
	if err := s.CreateSession(ctx, hash[:], u.ID, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetSessionUser(ctx, hash[:]); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestNewTag(t *testing.T) {
	seen := map[string]bool{}
	for range 1000 {
		tag, err := newTag()
		if err != nil {
			t.Fatal(err)
		}
		if !newTagPattern.MatchString(tag) {
			t.Fatalf("tag = %q, want %s", tag, newTagPattern)
		}
		seen[tag] = true
	}
	if len(seen) < 990 {
		t.Fatalf("only %d distinct tags out of 1000", len(seen))
	}
}

// newUser creates a throwaway user and returns it with its google_sub.
func newUser(t *testing.T, s *Store, label string) (User, string) {
	t.Helper()
	ctx := context.Background()
	sub := "test-" + label + "-" + time.Now().Format("150405.000000000")
	u, err := s.UpsertUserByGoogleSub(ctx, sub)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.pool.Exec(ctx, `DELETE FROM users WHERE id = $1::uuid`, u.ID) })
	return u, sub
}

func TestUserTagIsUnique(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	u1, _ := newUser(t, s, "tag1")
	u2, _ := newUser(t, s, "tag2")
	if u1.Tag == u2.Tag {
		t.Fatalf("two users share the tag %q", u1.Tag)
	}

	sub := "test-dup-" + u1.ID
	t.Cleanup(func() { s.pool.Exec(ctx, `DELETE FROM users WHERE google_sub = $1`, sub) })
	_, err := s.pool.Exec(ctx,
		`INSERT INTO users (google_sub, display_name, tag) VALUES ($1, 'ユーザー', $2)`, sub, u1.Tag)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != uniqueViolation || pgErr.ConstraintName != "users_tag_key" {
		t.Fatalf("duplicate tag: err = %v, want unique violation of users_tag_key", err)
	}
}

func TestUpdateDisplayName(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	u1, sub1 := newUser(t, s, "rename1")
	u2, _ := newUser(t, s, "rename2")

	hash := sha256.Sum256([]byte("rename-" + u1.ID))
	if err := s.CreateSession(ctx, hash[:], u1.ID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	// 何度でも変えられ、固有 ID は変わらない
	for _, name := range []string{"はなこ", "たろう 🎉"} {
		if err := s.UpdateDisplayName(ctx, u1.ID, name); err != nil {
			t.Fatal(err)
		}
		want := User{ID: u1.ID, DisplayName: name, Tag: u1.Tag}
		if got, err := s.GetSessionUser(ctx, hash[:]); err != nil || got != want {
			t.Fatalf("GetSessionUser = %+v, %v, want %+v", got, err, want)
		}
		if got, err := s.UpsertUserByGoogleSub(ctx, sub1); err != nil || got != want {
			t.Fatalf("upsert after rename = %+v, %v, want %+v", got, err, want)
		}
	}

	var name2 string
	if err := s.pool.QueryRow(ctx, `SELECT display_name FROM users WHERE id = $1::uuid`, u2.ID).Scan(&name2); err != nil {
		t.Fatal(err)
	}
	if name2 != "ユーザー" {
		t.Fatalf("another user's name changed to %q", name2)
	}

	// ほかのユーザーと同じ表示名も保存できる
	if err := s.UpdateDisplayName(ctx, u2.ID, "たろう 🎉"); err != nil {
		t.Fatalf("same name as another user: %v", err)
	}
}

// Google の氏名・メールアドレスを入れる列を作らない。
func TestUsersHasNoPersonalColumns(t *testing.T) {
	s := openTest(t)
	rows, err := s.pool.Query(context.Background(), `
		SELECT column_name::text FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'users'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	personal := regexp.MustCompile(`mail|name|picture|avatar`)
	for rows.Next() {
		var col string
		if err := rows.Scan(&col); err != nil {
			t.Fatal(err)
		}
		if col != "display_name" && personal.MatchString(col) {
			t.Errorf("users has a column %q", col)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

// 固有 ID の無いころからいるユーザーにも、migration で ID が付く。
// 手元のデータに触れないよう、使い捨てのスキーマで最初の migration から流す。
func TestMigrationTagsExistingUsers(t *testing.T) {
	base := testURL(t)
	ctx := context.Background()
	admin, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close() })

	schema := "migtest_" + strings.ReplaceAll(time.Now().Format("150405.000000000"), ".", "_")
	if _, err := admin.ExecContext(ctx, `CREATE SCHEMA `+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.ExecContext(ctx, `DROP SCHEMA `+schema+` CASCADE`) })

	u, err := url.Parse(base)
	if err != nil {
		t.Fatal("DATABASE_URL must be a postgres:// URL")
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	p, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 1); err != nil {
		t.Fatal(err)
	}
	const users = 50
	if _, err := db.ExecContext(ctx, `
		INSERT INTO users (google_sub, display_name)
		SELECT 'old-' || i, 'ユーザーAb12Cd' FROM generate_series(1, $1::int) AS i`, users); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("migrate with existing users: %v", err)
	}

	var total, tagged, distinct, renamed int
	if err := db.QueryRowContext(ctx, `
		SELECT count(*),
		       count(*) FILTER (WHERE tag ~ '^[0-9a-z]{6}$'),
		       count(DISTINCT tag),
		       count(*) FILTER (WHERE display_name = 'ユーザー')
		FROM users`).Scan(&total, &tagged, &distinct, &renamed); err != nil {
		t.Fatal(err)
	}
	if total != users || tagged != users || distinct != users || renamed != users {
		t.Fatalf("total = %d, tagged = %d, distinct = %d, renamed = %d, want all %d",
			total, tagged, distinct, renamed, users)
	}

	if _, err := db.ExecContext(ctx,
		`INSERT INTO users (google_sub, display_name) VALUES ('no-tag', 'ユーザー')`); err == nil {
		t.Fatal("a user without a tag must be rejected")
	}

	if _, err := p.DownTo(ctx, 1); err != nil {
		t.Fatalf("migrate down: %v", err)
	}
	var columns int
	if err := db.QueryRowContext(ctx, `
		SELECT count(*) FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'users' AND column_name = 'tag'`).Scan(&columns); err != nil {
		t.Fatal(err)
	}
	if columns != 0 {
		t.Fatal("tag column remains after down")
	}
}
