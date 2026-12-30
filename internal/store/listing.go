package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// listedCondition は一覧・ランキングに載せるクリップの条件。
// 部分インデックス clips_listed_* の条件と同じにしておく(違うと索引が使われない)。
const listedCondition = `clips.user_id IS NOT NULL AND clips.deleted_at IS NULL`

const selectListed = `SELECT ` + clipColumns + `, users.display_name, users.tag
	FROM clips JOIN users ON users.id = clips.user_id
	WHERE ` + listedCondition

// ListedClip は一覧に載るクリップと、その作成者。
type ListedClip struct {
	Clip
	AuthorName string
	AuthorTag  string
}

// WeeklyRank は週間ランキングの1件。Views は直近7日の再生数。
type WeeklyRank struct {
	ID    string
	Views int64
}

// ListNewClips returns the most recently created listed clips.
func (s *Store) ListNewClips(ctx context.Context, limit int) ([]ListedClip, error) {
	return s.listClips(ctx, selectListed+` ORDER BY clips.created_at DESC, clips.id LIMIT $1`, limit)
}

// ListTopClips returns the listed clips with the most views in total.
func (s *Store) ListTopClips(ctx context.Context, limit int) ([]ListedClip, error) {
	return s.listClips(ctx,
		selectListed+` ORDER BY clips.view_count DESC, clips.created_at DESC, clips.id LIMIT $1`, limit)
}

// ListClipsByID returns the listed clips among ids, in the order of ids.
func (s *Store) ListClipsByID(ctx context.Context, ids []string) ([]ListedClip, error) {
	return s.listClips(ctx,
		selectListed+` AND clips.id = ANY($1) ORDER BY array_position($1, clips.id)`, ids)
}

// RankWeekly ranks the listed clips by their views over the seven JST days
// ending on the day of at. Clips without a view in that period are left out.
func (s *Store) RankWeekly(ctx context.Context, at time.Time, limit int) ([]WeeklyRank, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT clips.id, sum(daily.views)
		FROM clip_view_daily daily JOIN clips ON clips.id = daily.clip_id
		WHERE daily.day BETWEEN $1::date - 6 AND $1::date AND `+listedCondition+`
		GROUP BY clips.id
		ORDER BY sum(daily.views) DESC, clips.created_at DESC, clips.id
		LIMIT $2`, at.In(jst).Format(time.DateOnly), limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[WeeklyRank])
}

func (s *Store) listClips(ctx context.Context, query string, args ...any) ([]ListedClip, error) {
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (ListedClip, error) {
		var c ListedClip
		err := row.Scan(append(c.scanDest(), &c.AuthorName, &c.AuthorTag)...)
		return c, err
	})
}
