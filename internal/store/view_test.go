package store

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// 再生のテストは過去の日付だけを使う。記録すると前の日の salt が消えるので、
// 未来の日付を使うと開発用 DB の当日の salt を消してしまう。

const testUA = "kiritori-test-agent/1.0"

var testIP = netip.MustParseAddr("203.0.113.7")

func jstNoon(month time.Month, day int) time.Time {
	return time.Date(2001, month, day, 3, 0, 0, 0, time.UTC) // JST 12:00
}

func cleanSalts(t *testing.T, s *Store) {
	t.Helper()
	del := func() {
		if _, err := s.pool.Exec(context.Background(), `DELETE FROM view_salts WHERE day < '2002-01-01'`); err != nil {
			t.Errorf("clean view_salts: %v", err)
		}
	}
	del()
	t.Cleanup(del)
}

// viewClip creates a clip for view tests. The clip and its view rows are removed afterwards.
func viewClip(t *testing.T, s *Store) string {
	t.Helper()
	ctx := context.Background()
	c, err := s.CreateClip(ctx, NewClip{SourceID: "dQw4w9WgXcQ", Title: "view test", StartSec: 0, EndSec: 10})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.pool.Exec(ctx, `DELETE FROM clips WHERE id = $1`, c.ID) })
	return c.ID
}

type viewState struct {
	count      int64     // clips.view_count
	lastViewed time.Time // clips.last_viewed_at (zero if NULL)
	dailySum   int64
	dedup      int64
}

func stateOf(t *testing.T, s *Store, id string) viewState {
	t.Helper()
	var st viewState
	var last *time.Time
	err := s.pool.QueryRow(context.Background(), `
		SELECT view_count, last_viewed_at,
			(SELECT COALESCE(sum(views), 0) FROM clip_view_daily WHERE clip_id = $1),
			(SELECT count(*) FROM clip_view_dedup WHERE clip_id = $1)
		FROM clips WHERE id = $1`, id).Scan(&st.count, &last, &st.dailySum, &st.dedup)
	if err != nil {
		t.Fatal(err)
	}
	if last != nil {
		st.lastViewed = last.UTC()
	}
	return st
}

func dailyViews(t *testing.T, s *Store, id, day string) int {
	t.Helper()
	var n int
	err := s.pool.QueryRow(context.Background(),
		`SELECT COALESCE(sum(views), 0) FROM clip_view_daily WHERE clip_id = $1 AND day = $2::text::date`, id, day).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func record(t *testing.T, s *Store, id string, ip netip.Addr, ua string, at time.Time) {
	t.Helper()
	if err := s.RecordView(context.Background(), id, ip, ua, at); err != nil {
		t.Fatalf("RecordView: %v", err)
	}
}

func wantState(t *testing.T, s *Store, id string, count int64, last time.Time) {
	t.Helper()
	got := stateOf(t, s, id)
	want := viewState{count: count, lastViewed: last.UTC(), dailySum: count, dedup: count}
	if got != want {
		t.Fatalf("state = %+v, want %+v", got, want)
	}
}

func TestRecordViewCountsOncePerDay(t *testing.T) {
	s := openTest(t)
	cleanSalts(t, s)
	id := viewClip(t, s)
	first := jstNoon(2, 1)

	record(t, s, id, testIP, testUA, first)
	wantState(t, s, id, 1, first)
	if n := dailyViews(t, s, id, "2001-02-01"); n != 1 {
		t.Fatalf("daily views = %d, want 1", n)
	}

	// 同じ日の 2 回目以降は、last_viewed_at も含めて何も変えない
	for _, d := range []time.Duration{0, time.Second, 5 * time.Hour} {
		record(t, s, id, testIP, testUA, first.Add(d))
		wantState(t, s, id, 1, first)
	}
}

func TestRecordViewDistinguishesVisitors(t *testing.T) {
	s := openTest(t)
	cleanSalts(t, s)
	id := viewClip(t, s)
	at := jstNoon(2, 2)

	record(t, s, id, testIP, testUA, at)
	record(t, s, id, testIP, testUA+" other", at.Add(time.Second))
	wantState(t, s, id, 2, at.Add(time.Second))
	record(t, s, id, netip.MustParseAddr("203.0.113.8"), testUA, at.Add(2*time.Second))
	wantState(t, s, id, 3, at.Add(2*time.Second))
	record(t, s, id, netip.MustParseAddr("2001:db8:1:2::"), testUA, at.Add(3*time.Second))
	wantState(t, s, id, 4, at.Add(3*time.Second))
	if n := dailyViews(t, s, id, "2001-02-02"); n != 4 {
		t.Fatalf("daily views = %d, want 4", n)
	}

	// 重複の判定はクリップごと
	other := viewClip(t, s)
	record(t, s, other, testIP, testUA, at)
	wantState(t, s, other, 1, at)
}

func checkJSTBoundary(t *testing.T, s *Store) {
	t.Helper()
	cleanSalts(t, s)
	id := viewClip(t, s)
	before := time.Date(2001, 1, 1, 14, 59, 59, 0, time.UTC) // JST 01-01 23:59:59
	after := time.Date(2001, 1, 1, 15, 0, 0, 0, time.UTC)    // JST 01-02 00:00:00

	record(t, s, id, testIP, testUA, before)
	record(t, s, id, testIP, testUA, after)
	wantState(t, s, id, 2, after)
	// UTC では翌日でも JST では同じ 01-02
	record(t, s, id, testIP, testUA, time.Date(2001, 1, 2, 14, 59, 59, 0, time.UTC))
	wantState(t, s, id, 2, after)

	for _, day := range []string{"2001-01-01", "2001-01-02"} {
		if n := dailyViews(t, s, id, day); n != 1 {
			t.Errorf("daily views on %s = %d, want 1", day, n)
		}
	}
}

func TestRecordViewJSTBoundary(t *testing.T) {
	checkJSTBoundary(t, openTest(t))
}

func TestRecordViewJSTBoundaryIgnoresSessionTimeZone(t *testing.T) {
	openTest(t) // skip and migrate
	for _, zone := range []string{"UTC", "America/New_York"} {
		t.Run(zone, func(t *testing.T) {
			u, err := url.Parse(os.Getenv("DATABASE_URL"))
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
			checkJSTBoundary(t, s)
		})
	}
}

func TestRecordViewSurvivesRestart(t *testing.T) {
	s := openTest(t)
	cleanSalts(t, s)
	id := viewClip(t, s)
	at := jstNoon(2, 3)
	record(t, s, id, testIP, testUA, at)

	restarted := openTest(t)
	record(t, restarted, id, testIP, testUA, at.Add(time.Minute))
	wantState(t, restarted, id, 1, at)
}

func TestRecordViewNotFound(t *testing.T) {
	s := openTest(t)
	cleanSalts(t, s)
	ctx := context.Background()
	at := jstNoon(2, 4)

	t.Run("missing", func(t *testing.T) {
		const id = "nonexistent-view"
		if err := s.RecordView(ctx, id, testIP, testUA, at); !errors.Is(err, ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
		var n int
		err := s.pool.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM clips WHERE id = $1) +
			(SELECT count(*) FROM clip_view_daily WHERE clip_id = $1) +
			(SELECT count(*) FROM clip_view_dedup WHERE clip_id = $1)`, id).Scan(&n)
		if err != nil || n != 0 {
			t.Fatalf("rows = %d, %v; want 0", n, err)
		}
	})

	t.Run("deleted", func(t *testing.T) {
		id := viewClip(t, s)
		record(t, s, id, testIP, testUA, at)
		if _, err := s.pool.Exec(ctx, `UPDATE clips SET deleted_at = now() WHERE id = $1`, id); err != nil {
			t.Fatal(err)
		}
		// 既に数えた訪問者も、新しい訪問者も 404 扱い
		for _, ua := range []string{testUA, testUA + " new"} {
			if err := s.RecordView(ctx, id, testIP, ua, at.Add(time.Hour)); !errors.Is(err, ErrNotFound) {
				t.Fatalf("err = %v, want ErrNotFound", err)
			}
			wantState(t, s, id, 1, at)
		}
	})
}

func TestRecordViewConcurrent(t *testing.T) {
	s := openTest(t)
	cleanSalts(t, s) // salt の作成も同時に走らせる
	id := viewClip(t, s)
	at := jstNoon(2, 5)
	const visitors = 200

	start := make(chan struct{})
	errs := make(chan error, 2*visitors)
	var wg sync.WaitGroup
	for i := range visitors {
		ip := netip.AddrFrom4([4]byte{198, 51, 100, byte(i)})
		for range 2 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				errs <- s.RecordView(context.Background(), id, ip, testUA, at)
			}()
		}
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("RecordView: %v", err)
		}
	}
	wantState(t, s, id, visitors, at)
}

func saltOf(t *testing.T, s *Store, day string) []byte {
	t.Helper()
	var salt []byte
	err := s.pool.QueryRow(context.Background(),
		`SELECT salt FROM view_salts WHERE day = $1::text::date`, day).Scan(&salt)
	if err != nil {
		t.Fatalf("salt of %s: %v", day, err)
	}
	return salt
}

func TestRecordViewDeletesOldSalts(t *testing.T) {
	s := openTest(t)
	cleanSalts(t, s)
	ctx := context.Background()
	id := viewClip(t, s)

	record(t, s, id, testIP, testUA, jstNoon(3, 1))
	record(t, s, id, testIP, testUA, jstNoon(3, 2))
	first := saltOf(t, s, "2001-03-02")
	record(t, s, id, testIP, testUA+" other", jstNoon(3, 2))
	if !bytes.Equal(first, saltOf(t, s, "2001-03-02")) {
		t.Fatal("salt must not change within a day")
	}
	// 何日か空いても、前の日の salt はすべて消える
	record(t, s, id, testIP, testUA, jstNoon(3, 9))

	var old int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM view_salts WHERE day < '2001-03-09'`).Scan(&old); err != nil {
		t.Fatal(err)
	}
	if old != 0 {
		t.Fatalf("old salts = %d, want 0", old)
	}
	if salt := saltOf(t, s, "2001-03-09"); len(salt) != 32 || bytes.Equal(salt, first) {
		t.Fatalf("new day's salt: len = %d, same as old = %v", len(salt), bytes.Equal(salt, first))
	}
}

func TestRecordViewStoresNoPersonalData(t *testing.T) {
	s := openTest(t)
	cleanSalts(t, s)
	ctx := context.Background()
	id := viewClip(t, s)
	record(t, s, id, testIP, testUA, jstNoon(4, 1))

	var hash []byte
	if err := s.pool.QueryRow(ctx, `SELECT visitor_hash FROM clip_view_dedup WHERE clip_id = $1`, id).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha256.New, saltOf(t, s, "2001-04-01"))
	mac.Write([]byte("2001-04-01\n" + testIP.String() + "\n" + testUA))
	if !hmac.Equal(hash, mac.Sum(nil)) {
		t.Error("visitor_hash must be HMAC-SHA256(salt, day\\nip\\nua)")
	}

	var dump string
	err := s.pool.QueryRow(ctx, `SELECT concat(
		(SELECT string_agg(to_jsonb(c)::text, '') FROM clips c WHERE id = $1),
		(SELECT string_agg(to_jsonb(d)::text, '') FROM clip_view_daily d WHERE clip_id = $1),
		(SELECT string_agg(to_jsonb(v)::text, '') FROM clip_view_dedup v WHERE clip_id = $1),
		(SELECT string_agg(to_jsonb(x)::text, '') FROM view_salts x))`, id).Scan(&dump)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{testIP.String(), testUA} {
		if strings.Contains(dump, secret) || bytes.Contains(hash, []byte(secret)) {
			t.Errorf("%q is stored in the database", secret)
		}
	}
}
