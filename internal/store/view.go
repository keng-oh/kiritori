package store

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"net/netip"
	"time"
)

// jst は再生の日付の区切り。夏時間が無いので固定のオフセットでよく、tzdata も要らない。
var jst = time.FixedZone("JST", 9*60*60)

// RecordView counts one view of the clip unless the same visitor (ip and
// userAgent) was already counted on the JST day of at. It returns ErrNotFound
// for unknown or deleted clips. Neither ip nor userAgent is stored.
func (s *Store) RecordView(ctx context.Context, clipID string, ip netip.Addr, userAgent string, at time.Time) error {
	day := at.In(jst).Format(time.DateOnly)
	salt, err := s.viewSalt(ctx, day)
	if err != nil {
		return err
	}
	mac := hmac.New(sha256.New, salt)
	mac.Write([]byte(day + "\n" + ip.String() + "\n" + userAgent))

	// 1文にすることで、3つのテーブルの更新が全部成功か全部失敗になる
	var found bool
	err = s.pool.QueryRow(ctx, `
		WITH c AS (
			SELECT id FROM clips WHERE id = $1 AND deleted_at IS NULL
		), ins AS (
			INSERT INTO clip_view_dedup (clip_id, visitor_hash, day)
			SELECT id, $2, $3::date FROM c
			ON CONFLICT DO NOTHING RETURNING clip_id
		), upd AS (
			UPDATE clips SET view_count = view_count + 1, last_viewed_at = $4
			FROM ins WHERE clips.id = ins.clip_id RETURNING clips.id
		), daily AS (
			INSERT INTO clip_view_daily (clip_id, day, views)
			SELECT id, $3::date, 1 FROM upd
			ON CONFLICT (clip_id, day) DO UPDATE SET views = clip_view_daily.views + 1
		)
		SELECT EXISTS (SELECT 1 FROM c)`,
		clipID, mac.Sum(nil), day, at).Scan(&found)
	if err != nil {
		return err
	}
	if !found {
		return ErrNotFound
	}
	return nil
}

// viewSalt returns the salt for day, creating it if needed, and drops the salts
// of earlier days so that their hashes can no longer be brute-forced.
func (s *Store) viewSalt(ctx context.Context, day string) ([]byte, error) {
	fresh := make([]byte, 32)
	if _, err := rand.Read(fresh); err != nil {
		return nil, err
	}
	var salt []byte
	err := s.pool.QueryRow(ctx, `
		INSERT INTO view_salts (day, salt) VALUES ($1::date, $2)
		ON CONFLICT (day) DO UPDATE SET salt = view_salts.salt
		RETURNING salt`, day, fresh).Scan(&salt)
	if err != nil {
		return nil, err
	}
	_, err = s.pool.Exec(ctx, `DELETE FROM view_salts WHERE day < $1::date`, day)
	return salt, err
}
