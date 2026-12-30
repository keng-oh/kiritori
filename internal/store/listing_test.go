package store

import (
	"context"
	"net/url"
	"reflect"
	"slices"
	"testing"
	"time"
)

// 手元の DB に既存のデータがあっても通るように、新着は遠い未来の作成日時、総再生は非常に
// 大きい再生数を使って自分のデータを先頭に集め、週間は 2001 年の日付だけを使う。

var listingFuture = time.Date(2900, 1, 1, 0, 0, 0, 0, time.UTC)

const listingHugeViews = int64(9_000_000_000_000_000)

// listingClip creates a clip with the given creation time and view count.
// userID が nil なら匿名。クリップはユーザーより後に作るので、後片付けは先に走る。
func listingClip(t *testing.T, s *Store, userID *string, created time.Time, views int64) string {
	t.Helper()
	ctx := context.Background()
	src := "元動画"
	c, err := s.CreateClip(ctx, NewClip{SourceID: "dQw4w9WgXcQ", Title: "listing test", SourceTitle: &src,
		StartSec: 5, EndSec: 50, UserID: userID})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := s.pool.Exec(ctx, `DELETE FROM clips WHERE id = $1`, c.ID); err != nil {
			t.Errorf("delete clip: %v", err)
		}
	})
	if _, err := s.pool.Exec(ctx, `UPDATE clips SET created_at = $2, view_count = $3 WHERE id = $1`,
		c.ID, created, views); err != nil {
		t.Fatal(err)
	}
	return c.ID
}

func softDelete(t *testing.T, s *Store, id string) {
	t.Helper()
	if _, err := s.pool.Exec(context.Background(), `UPDATE clips SET deleted_at = now() WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
}

func addDaily(t *testing.T, s *Store, id, day string, views int) {
	t.Helper()
	if _, err := s.pool.Exec(context.Background(),
		`INSERT INTO clip_view_daily (clip_id, day, views) VALUES ($1, $2::text::date, $3)`,
		id, day, views); err != nil {
		t.Fatal(err)
	}
}

// byIDOrder sorts ids the way the database does, which may differ from Go's order.
func byIDOrder(t *testing.T, s *Store, ids ...string) []string {
	t.Helper()
	var sorted []string
	if err := s.pool.QueryRow(context.Background(),
		`SELECT array_agg(id ORDER BY id) FROM clips WHERE id = ANY($1)`, ids).Scan(&sorted); err != nil {
		t.Fatal(err)
	}
	return sorted
}

// mineOf keeps the ids that are in mine, preserving the order of got.
func mineOf(got, mine []string) []string {
	var kept []string
	for _, id := range got {
		if slices.Contains(mine, id) {
			kept = append(kept, id)
		}
	}
	return kept
}

func listedIDs(clips []ListedClip) []string {
	var ids []string
	for _, c := range clips {
		ids = append(ids, c.ID)
	}
	return ids
}

// wantListed checks that got carries every column of the clip and its author.
func wantListed(t *testing.T, s *Store, got ListedClip, author User, name string) {
	t.Helper()
	want, err := s.GetClip(context.Background(), got.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Clip, want) {
		t.Errorf("clip = %+v, want %+v", got.Clip, want)
	}
	if got.AuthorName != name || got.AuthorTag != author.Tag {
		t.Errorf("author = %q#%q, want %q#%q", got.AuthorName, got.AuthorTag, name, author.Tag)
	}
}

func renamedUser(t *testing.T, s *Store, label, name string) User {
	t.Helper()
	u, _ := newUser(t, s, label)
	if err := s.UpdateDisplayName(context.Background(), u.ID, name); err != nil {
		t.Fatal(err)
	}
	return u
}

func TestListNewClips(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	u := renamedUser(t, s, "listnew", "しんちゃく")
	at := func(h int) time.Time { return listingFuture.Add(time.Duration(h) * time.Hour) }

	// 再生数は作成日時と逆にして、並びが作成日時で決まることを見る
	oldest := listingClip(t, s, &u.ID, at(1), 100)
	tie1 := listingClip(t, s, &u.ID, at(2), 0)
	tie2 := listingClip(t, s, &u.ID, at(2), 50)
	newest := listingClip(t, s, &u.ID, at(3), 1)
	anon := listingClip(t, s, nil, at(4), 0)
	deleted := listingClip(t, s, &u.ID, at(5), 0)
	softDelete(t, s, deleted)

	want := append([]string{newest}, byIDOrder(t, s, tie1, tie2)...)
	want = append(want, oldest)

	got, err := s.ListNewClips(ctx, 24)
	if err != nil {
		t.Fatal(err)
	}
	mine := []string{oldest, tie1, tie2, newest, anon, deleted}
	if ids := mineOf(listedIDs(got), mine); !slices.Equal(ids, want) {
		t.Fatalf("new = %v, want %v (anonymous %s and deleted %s must be excluded)", ids, want, anon, deleted)
	}
	if len(got) > 24 {
		t.Fatalf("len = %d, want at most 24", len(got))
	}
	wantListed(t, s, got[0], u, "しんちゃく")

	limited, err := s.ListNewClips(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if ids := listedIDs(limited); !slices.Equal(ids, want[:2]) {
		t.Fatalf("limit 2 = %v, want %v", ids, want[:2])
	}
}

func TestListTopClips(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	u := renamedUser(t, s, "listtop", "そうさいせい")
	at := func(h int) time.Time { return time.Date(2001, 6, 1, h, 0, 0, 0, time.UTC) }

	low := listingClip(t, s, &u.ID, at(9), listingHugeViews+1)
	tieOld := listingClip(t, s, &u.ID, at(1), listingHugeViews+2)
	tieNew1 := listingClip(t, s, &u.ID, at(2), listingHugeViews+2)
	tieNew2 := listingClip(t, s, &u.ID, at(2), listingHugeViews+2)
	high := listingClip(t, s, &u.ID, at(0), listingHugeViews+3)
	anon := listingClip(t, s, nil, at(3), listingHugeViews+10)
	deleted := listingClip(t, s, &u.ID, at(3), listingHugeViews+11)
	softDelete(t, s, deleted)

	want := append([]string{high}, byIDOrder(t, s, tieNew1, tieNew2)...)
	want = append(want, tieOld, low)

	got, err := s.ListTopClips(ctx, 24)
	if err != nil {
		t.Fatal(err)
	}
	mine := []string{low, tieOld, tieNew1, tieNew2, high, anon, deleted}
	if ids := mineOf(listedIDs(got), mine); !slices.Equal(ids, want) {
		t.Fatalf("top = %v, want %v (anonymous %s and deleted %s must be excluded)", ids, want, anon, deleted)
	}
	if len(got) > 24 {
		t.Fatalf("len = %d, want at most 24", len(got))
	}
	wantListed(t, s, got[0], u, "そうさいせい")
	if got[0].ViewCount != listingHugeViews+3 {
		t.Errorf("view count = %d", got[0].ViewCount)
	}

	limited, err := s.ListTopClips(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if ids := listedIDs(limited); !slices.Equal(ids, want[:2]) {
		t.Fatalf("limit 2 = %v, want %v", ids, want[:2])
	}
}

type rankRow struct {
	id    string
	views int64
}

// rankMine runs RankWeekly and keeps the rows of the clips in mine.
func rankMine(t *testing.T, s *Store, at time.Time, mine []string) []rankRow {
	t.Helper()
	ranks, err := s.RankWeekly(context.Background(), at, 1000)
	if err != nil {
		t.Fatal(err)
	}
	var rows []rankRow
	for _, r := range ranks {
		if slices.Contains(mine, r.ID) {
			rows = append(rows, rankRow{r.ID, int64(r.Views)})
		}
	}
	return rows
}

// openZone opens a store whose sessions use the given time zone.
func openZone(t *testing.T, zone string) *Store {
	t.Helper()
	u, err := url.Parse(testURL(t))
	if err != nil || u.Scheme == "" {
		t.Fatal("DATABASE_URL must be a postgres:// URL")
	}
	q := u.Query()
	q.Set("timezone", zone)
	u.RawQuery = q.Encode()
	s, err := Open(context.Background(), u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	var got string
	if err := s.pool.QueryRow(context.Background(), `SHOW timezone`).Scan(&got); err != nil || got != zone {
		t.Fatalf("session timezone = %q, %v; want %q", got, err, zone)
	}
	return s
}

// 直近 7 日は、at の JST の日付を含む 7 つの暦日。DB セッションのタイムゾーンに左右されない。
func TestRankWeeklyWindow(t *testing.T) {
	s := openTest(t)
	u, _ := newUser(t, s, "window")
	created := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)

	// 日ごとに桁を変えて、合計からどの日が入ったか分かるようにする
	clip := listingClip(t, s, &u.ID, created, 0)
	addDaily(t, s, clip, "2001-01-04", 1000)
	addDaily(t, s, clip, "2001-01-05", 1)
	addDaily(t, s, clip, "2001-01-11", 10)
	addDaily(t, s, clip, "2001-01-12", 100000)
	// 期間の外にしか再生が無いクリップと、再生が無いクリップは出ない
	outside := listingClip(t, s, &u.ID, created, 500)
	addDaily(t, s, outside, "2000-12-20", 7)
	addDaily(t, s, outside, "2001-01-20", 7)
	unplayed := listingClip(t, s, &u.ID, created, 500)
	mine := []string{clip, outside, unplayed}

	midnight := time.Date(2001, 1, 10, 15, 0, 0, 0, time.UTC) // JST 01-11 00:00:00
	tests := []struct {
		name string
		at   time.Time
		want int64
	}{
		{"JST 01-11 00:00:00", midnight, 11},                     // 01-05..01-11
		{"JST 01-10 23:59:59", midnight.Add(-time.Second), 1001}, // 01-04..01-10
		{"JST 01-11 23:59:59", midnight.Add(24*time.Hour - time.Second), 11},
		{"same instant in another location", midnight.In(time.FixedZone("x", -10*60*60)), 11},
	}
	for name, store := range map[string]*Store{
		"default":            s,
		"UTC":                openZone(t, "UTC"),
		"America/New_York":   openZone(t, "America/New_York"),
		"Pacific/Kiritimati": openZone(t, "Pacific/Kiritimati"),
	} {
		for _, tt := range tests {
			t.Run(name+" "+tt.name, func(t *testing.T) {
				got := rankMine(t, store, tt.at, mine)
				if want := []rankRow{{clip, tt.want}}; !slices.Equal(got, want) {
					t.Fatalf("rank = %v, want %v", got, want)
				}
			})
		}
	}
}

func TestRankWeeklyOrderAndListing(t *testing.T) {
	s := openTest(t)
	u, _ := newUser(t, s, "rankorder")
	at := time.Date(2001, 5, 10, 3, 0, 0, 0, time.UTC) // JST 05-10
	created := func(h int) time.Time { return time.Date(2001, 5, 1, h, 0, 0, 0, time.UTC) }

	// 総再生数は順位と逆にして、並びが期間内の合計で決まることを見る
	low := listingClip(t, s, &u.ID, created(9), 900)
	addDaily(t, s, low, "2001-05-10", 4)
	tieOld := listingClip(t, s, &u.ID, created(1), 800)
	addDaily(t, s, tieOld, "2001-05-10", 5)
	tieNew1 := listingClip(t, s, &u.ID, created(2), 700)
	addDaily(t, s, tieNew1, "2001-05-09", 5)
	tieNew2 := listingClip(t, s, &u.ID, created(2), 600)
	addDaily(t, s, tieNew2, "2001-05-08", 5)
	high := listingClip(t, s, &u.ID, created(0), 1) // 1 日ごとは少なくても合計で 1 位
	for _, day := range []string{"2001-05-04", "2001-05-07", "2001-05-10"} {
		addDaily(t, s, high, day, 3)
	}
	anon := listingClip(t, s, nil, created(3), 0)
	addDaily(t, s, anon, "2001-05-10", 100)
	deleted := listingClip(t, s, &u.ID, created(3), 0)
	addDaily(t, s, deleted, "2001-05-10", 100)
	softDelete(t, s, deleted)

	want := []rankRow{{high, 9}}
	for _, id := range byIDOrder(t, s, tieNew1, tieNew2) {
		want = append(want, rankRow{id, 5})
	}
	want = append(want, rankRow{tieOld, 5}, rankRow{low, 4})

	mine := []string{low, tieOld, tieNew1, tieNew2, high, anon, deleted}
	if got := rankMine(t, s, at, mine); !slices.Equal(got, want) {
		t.Fatalf("rank = %v, want %v (anonymous %s and deleted %s must be excluded)", got, want, anon, deleted)
	}

	limited, err := s.RankWeekly(context.Background(), at, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(limited) != 2 {
		t.Fatalf("limit 2 returned %d rows", len(limited))
	}
}

func TestListClipsByID(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	u1 := renamedUser(t, s, "byid1", "ひとりめ")
	u2 := renamedUser(t, s, "byid2", "ふたりめ")
	created := time.Date(2001, 7, 1, 0, 0, 0, 0, time.UTC)

	a := listingClip(t, s, &u1.ID, created, 3)
	b := listingClip(t, s, &u2.ID, created.Add(time.Hour), 2)
	c := listingClip(t, s, &u1.ID, created.Add(2*time.Hour), 1)
	anon := listingClip(t, s, nil, created, 0)
	deleted := listingClip(t, s, &u1.ID, created, 0)
	softDelete(t, s, deleted)

	// 作成日時や ID の順ではなく、渡した順
	for _, order := range [][]string{{b, a, c}, {c, a, b}} {
		in := []string{order[0], anon, order[1], "nonexistent", deleted, order[2]}
		got, err := s.ListClipsByID(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		if ids := listedIDs(got); !slices.Equal(ids, order) {
			t.Fatalf("ListClipsByID(%v) = %v, want %v", in, ids, order)
		}
	}

	got, err := s.ListClipsByID(ctx, []string{a, b})
	if err != nil || len(got) != 2 {
		t.Fatalf("ListClipsByID = %v, %v", got, err)
	}
	wantListed(t, s, got[0], u1, "ひとりめ")
	wantListed(t, s, got[1], u2, "ふたりめ")

	for _, ids := range [][]string{nil, {}, {anon, deleted}} {
		if got, err := s.ListClipsByID(ctx, ids); err != nil || len(got) != 0 {
			t.Errorf("ListClipsByID(%v) = %v, %v; want empty", ids, got, err)
		}
	}
}
