package server

import (
	"context"
	"sync"
	"time"

	"kiritori/internal/store"
)

// weeklyTTL は週間ランキングを集計し直すまでの時間。
const weeklyTTL = 5 * time.Minute

// weeklyCache は週間の集計結果を持つ。持つのは順位の ID と再生数だけで、
// クリップの内容は表示のたびに取り直す(削除したクリップが残らないように)。
type weeklyCache struct {
	mu      sync.Mutex
	ranks   []store.WeeklyRank
	expires time.Time
}

func (c *weeklyCache) get(ctx context.Context, s ClipStore) ([]store.WeeklyRank, error) {
	// 集計が終わるまでロックを持ち、同時アクセスで集計が重ならないようにする
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Now().Before(c.expires) {
		return c.ranks, nil
	}
	ranks, err := s.RankWeekly(ctx, time.Now(), listLimit)
	if err != nil {
		return nil, err // 失敗は保存せず、次の呼び出しで集計し直す
	}
	c.ranks, c.expires = ranks, time.Now().Add(weeklyTTL)
	return ranks, nil
}
