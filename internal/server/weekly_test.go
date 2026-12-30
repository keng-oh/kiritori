package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"kiritori/internal/store"
)

// 週間の順位のキャッシュは、型に触れず /?sort=weekly を通して確かめる。

const weeklyPath = "/?sort=weekly"

func weeklyServer(t *testing.T) (http.Handler, *fakeStore) {
	t.Helper()
	h, fs := newTestServer(t, fakeResolver{})
	fs.listed = []store.ListedClip{listed("week000001", "週1", 30, 100), listed("week000002", "週2", 30, 200)}
	fs.ranks = []store.WeeklyRank{{ID: "week000001", Views: 8}, {ID: "week000002", Views: 3}}
	return h, fs
}

// weeklyShown returns "id views" of each item on the weekly list.
func weeklyShown(t *testing.T, h http.Handler) []string {
	t.Helper()
	var shown []string
	for _, c := range cardsIn(getHome(t, h, weeklyPath)) {
		shown = append(shown, c.id+" "+c.views())
	}
	return shown
}

var (
	firstRanking  = []string{"week000001 週間8回再生", "week000002 週間3回再生"}
	secondRanking = []string{"week000002 週間20回再生", "week000001 週間9回再生"}
)

func rerank(f *fakeStore) {
	f.ranks = []store.WeeklyRank{{ID: "week000002", Views: 20}, {ID: "week000001", Views: 9}}
}

func wantWeekly(t *testing.T, h http.Handler, f *fakeStore, shown []string, calls int) {
	t.Helper()
	if got := weeklyShown(t, h); !slices.Equal(got, shown) {
		t.Fatalf("weekly = %v, want %v", got, shown)
	}
	if f.rankCalls != calls {
		t.Fatalf("RankWeekly calls = %d, want %d", f.rankCalls, calls)
	}
}

func TestWeeklyCacheExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, fs := weeklyServer(t)
		start := time.Now()
		wantWeekly(t, h, fs, firstRanking, 1)
		rerank(fs)

		time.Sleep(time.Minute)
		wantWeekly(t, h, fs, firstRanking, 1)
		// 期限は集計した時から数える。表示のたびに延びない
		time.Sleep(4*time.Minute - time.Second)
		wantWeekly(t, h, fs, firstRanking, 1)
		time.Sleep(2 * time.Second)
		wantWeekly(t, h, fs, secondRanking, 2)
		wantWeekly(t, h, fs, secondRanking, 2)

		// 表示が無い間は集計せず、次の表示で 1 回だけ集計する
		time.Sleep(time.Hour)
		if fs.rankCalls != 2 {
			t.Fatalf("RankWeekly calls without requests = %d, want 2", fs.rankCalls)
		}
		wantWeekly(t, h, fs, secondRanking, 3)

		// 本番は現在時刻で集計する
		want := []time.Time{start, start.Add(5*time.Minute + time.Second), time.Now()}
		if !slices.EqualFunc(fs.rankAt, want, time.Time.Equal) {
			t.Errorf("RankWeekly at = %v, want %v", fs.rankAt, want)
		}
	})
}

func TestWeeklyCacheKeepsEmptyResult(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, fs := weeklyServer(t)
		fs.ranks = nil
		wantWeekly(t, h, fs, nil, 1)
		rerank(fs)
		time.Sleep(4 * time.Minute)
		wantWeekly(t, h, fs, nil, 1)
		time.Sleep(time.Minute + time.Second)
		wantWeekly(t, h, fs, secondRanking, 2)
	})
}

func TestWeeklyCacheDoesNotKeepErrors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, fs := weeklyServer(t)
		fail := func() {
			t.Helper()
			if got := get(h, weeklyPath).Code; got != http.StatusInternalServerError {
				t.Fatalf("GET %s = %d, want 500", weeklyPath, got)
			}
		}
		fs.rankErr = errors.New("db down")
		fail()
		fail()
		fs.rankErr = nil
		wantWeekly(t, h, fs, firstRanking, 3)
		wantWeekly(t, h, fs, firstRanking, 3)

		// 期限切れの後の失敗も保存しない
		time.Sleep(5*time.Minute + time.Second)
		rerank(fs)
		fs.rankErr = errors.New("db down")
		fail()
		fs.rankErr = nil
		wantWeekly(t, h, fs, secondRanking, 5)
		wantWeekly(t, h, fs, secondRanking, 5)
	})
}

// 中断されたリクエストの ctx が集計に渡り、その失敗は次の表示に残らない。
func TestWeeklyCacheCanceledRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, fs := weeklyServer(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, "GET", weeklyPath, nil))
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("canceled request = %d, want 500", rec.Code)
		}
		before := fs.rankCalls
		wantWeekly(t, h, fs, firstRanking, before+1)
	})
}

// キャッシュの期間内でも、削除されたクリップはすぐに消える。順位は集計し直さない。
func TestWeeklyCacheDropsDeletedClips(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, fs := weeklyServer(t)
		wantWeekly(t, h, fs, firstRanking, 1)

		fs.listed = fs.listed[1:] // week000001 が削除された
		time.Sleep(time.Second)
		wantWeekly(t, h, fs, firstRanking[1:], 1)

		fs.listed = nil
		wantWeekly(t, h, fs, nil, 1)
	})
}

// 表示の内容は保存せず、毎回取り直す。
func TestWeeklyCacheRefetchesClips(t *testing.T) {
	h, fs := weeklyServer(t)
	getHome(t, h, weeklyPath)
	fs.listed[0].Title = "変更後の題"
	got := cardsIn(getHome(t, h, weeklyPath))
	if len(got) != 2 || got[0].id != "week000001" || !strings.Contains(got[0].text, "変更後の題") {
		t.Fatalf("cards = %+v, want the new title", got)
	}
}

// synctest の中では sync.Mutex の待ちが「止まっている」に数えられないので、外で書く。
func TestWeeklyCacheConcurrent(t *testing.T) {
	h, fs := weeklyServer(t)
	const requests = 10
	entered := make(chan struct{}, requests)
	release := make(chan struct{})
	fs.onRank = func(context.Context, int) error {
		entered <- struct{}{}
		<-release
		return nil
	}

	recs := make([]*httptest.ResponseRecorder, requests)
	var wg sync.WaitGroup
	send := func(i int) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			recs[i] = get(h, weeklyPath)
		}()
	}
	send(0)
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("RankWeekly was not called")
	}
	for i := 1; i < requests; i++ {
		send(i)
	}
	time.Sleep(200 * time.Millisecond) // ほかのリクエストを走らせる
	close(release)
	wg.Wait()

	if fs.rankCalls != 1 {
		t.Fatalf("RankWeekly calls = %d, want 1", fs.rankCalls)
	}
	for i, rec := range recs {
		if ids := cardIDs(rec.Body.String()); rec.Code != http.StatusOK || len(ids) != 2 {
			t.Errorf("request %d = %d, cards %v", i, rec.Code, ids)
		}
	}
}

// 集計中のリクエストが中断されても、待っていたリクエストは集計し直して表示できる。
func TestWeeklyCacheCancelDoesNotAffectWaiter(t *testing.T) {
	h, fs := weeklyServer(t)
	entered := make(chan struct{})
	fs.onRank = func(ctx context.Context, call int) error {
		if call != 1 {
			return nil
		}
		close(entered)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Second):
			return errors.New("the request context was not passed to RankWeekly")
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first, second := httptest.NewRecorder(), httptest.NewRecorder()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		h.ServeHTTP(first, httptest.NewRequestWithContext(ctx, "GET", weeklyPath, nil))
	}()
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("RankWeekly was not called")
	}
	go func() {
		defer wg.Done()
		h.ServeHTTP(second, httptest.NewRequest("GET", weeklyPath, nil))
	}()
	time.Sleep(100 * time.Millisecond) // 2 番目を待たせる
	cancel()
	wg.Wait()

	if first.Code != http.StatusInternalServerError {
		t.Errorf("canceled request = %d, want 500", first.Code)
	}
	if ids := cardIDs(second.Body.String()); second.Code != http.StatusOK || len(ids) != 2 {
		t.Errorf("waiting request = %d, cards %v", second.Code, ids)
	}
	if fs.rankCalls != 2 {
		t.Errorf("RankWeekly calls = %d, want 2", fs.rankCalls)
	}
}
