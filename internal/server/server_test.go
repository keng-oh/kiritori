package server

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"kiritori/internal/store"
	"kiritori/internal/youtube"
)

type fakeStore struct {
	created []store.NewClip
	views   []viewCall
	viewErr error

	// 一覧。mu は、同時アクセスのテストで呼び出しの記録を守る
	mu                               sync.Mutex
	newClips, topClips               []store.ListedClip
	ranks                            []store.WeeklyRank
	listed                           []store.ListedClip // ListClipsByID が取り出せるクリップ
	newErr, topErr, rankErr, byIDErr error
	newCalls, topCalls, rankCalls    int
	rankAt                           []time.Time
	// onRank があれば RankWeekly の中で呼ぶ。call は 1 から数える
	onRank func(ctx context.Context, call int) error
}

func (f *fakeStore) ListNewClips(_ context.Context, limit int) ([]store.ListedClip, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.newCalls++
	if f.newErr != nil {
		return nil, f.newErr
	}
	return slices.Clone(f.newClips[:min(limit, len(f.newClips))]), nil
}

func (f *fakeStore) ListTopClips(_ context.Context, limit int) ([]store.ListedClip, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.topCalls++
	if f.topErr != nil {
		return nil, f.topErr
	}
	return slices.Clone(f.topClips[:min(limit, len(f.topClips))]), nil
}

// RankWeekly は、本物の問い合わせと同じく、中断された ctx ではエラーを返す。
func (f *fakeStore) RankWeekly(ctx context.Context, at time.Time, limit int) ([]store.WeeklyRank, error) {
	f.mu.Lock()
	f.rankCalls++
	call, hook := f.rankCalls, f.onRank
	f.rankAt = append(f.rankAt, at)
	f.mu.Unlock()
	if hook != nil {
		if err := hook(ctx, call); err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rankErr != nil {
		return nil, f.rankErr
	}
	return slices.Clone(f.ranks[:min(limit, len(f.ranks))]), nil
}

// ListClipsByID は本物と同じく、渡した順に返し、無いクリップは飛ばす。
func (f *fakeStore) ListClipsByID(_ context.Context, ids []string) ([]store.ListedClip, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.byIDErr != nil {
		return nil, f.byIDErr
	}
	var found []store.ListedClip
	for _, id := range ids {
		for _, c := range f.listed {
			if c.ID == id {
				found = append(found, c)
			}
		}
	}
	return found, nil
}

type viewCall struct {
	clipID string
	ip     netip.Addr
	ua     string
	at     time.Time
}

func (f *fakeStore) RecordView(_ context.Context, clipID string, ip netip.Addr, userAgent string, at time.Time) error {
	f.views = append(f.views, viewCall{clipID, ip, userAgent, at})
	if f.viewErr != nil {
		return f.viewErr
	}
	if clipID != "abc1234567" {
		return store.ErrNotFound
	}
	return nil
}

func (f *fakeStore) CreateClip(_ context.Context, in store.NewClip) (store.Clip, error) {
	f.created = append(f.created, in)
	return store.Clip{ID: "abc1234567", SourceID: in.SourceID, Title: in.Title,
		StartSec: in.StartSec, EndSec: in.EndSec, SourceTitle: in.SourceTitle}, nil
}

func (f *fakeStore) GetClip(_ context.Context, id string) (store.Clip, error) {
	if id != "abc1234567" {
		return store.Clip{}, store.ErrNotFound
	}
	return store.Clip{ID: id, SourceID: "dQw4w9WgXcQ", Title: "ほげ", StartSec: 10, EndSec: 40}, nil
}

type fakeResolver struct{ err error }

func (f fakeResolver) Resolve(context.Context, string) (string, error) { return "元動画", f.err }

func newTestServer(t *testing.T, res VideoResolver) (http.Handler, *fakeStore) {
	t.Helper()
	fs := &fakeStore{}
	h, err := New(Deps{Store: fs, Resolver: res})
	if err != nil {
		t.Fatal(err)
	}
	return h, fs
}

func post(h http.Handler, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "/clips", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func get(h http.Handler, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	return rec
}

func TestPages(t *testing.T) {
	h, _ := newTestServer(t, fakeResolver{})
	for path, want := range map[string]int{
		"/healthz": 200, "/": 200, "/new": 200, "/c/abc1234567": 200,
		"/c/missing": 404, "/nope": 404,
		// TypeScript へ移したので、元のスクリプトは配らない
		"/static/new.js": 404, "/static/range.js": 404, "/static/watch.js": 404,
	} {
		if got := get(h, path).Code; got != want {
			t.Errorf("GET %s = %d, want %d", path, got, want)
		}
	}
}

func TestClipPageContent(t *testing.T) {
	h, _ := newTestServer(t, fakeResolver{})
	body := get(h, "/c/abc1234567").Body.String()
	for _, want := range []string{`data-video-id="dQw4w9WgXcQ"`, `data-start="10"`, `data-end="40"`,
		"watch?v=dQw4w9WgXcQ&amp;t=40s", `property="og:title"`} {
		if !strings.Contains(body, want) {
			t.Errorf("clip page missing %q", want)
		}
	}
}

func TestCreateClip(t *testing.T) {
	valid := url.Values{"url": {"https://youtu.be/dQw4w9WgXcQ"}, "start": {"10"}, "end": {"40"}, "title": {"ほげ"}}
	with := func(k, v string) url.Values {
		c := url.Values{}
		for kk, vv := range valid {
			c[kk] = vv
		}
		c.Set(k, v)
		return c
	}

	tests := []struct {
		name   string
		form   url.Values
		res    error
		status int
		stored int
	}{
		{"ok", valid, nil, http.StatusSeeOther, 1},
		{"bad url", with("url", "https://example.com"), nil, 400, 0},
		{"non numeric", with("start", "abc"), nil, 400, 0},
		{"negative start", with("start", "-1"), nil, 400, 0},
		{"empty start", with("start", ""), nil, 400, 0},
		{"empty end", with("end", ""), nil, 400, 0},
		{"decimal start", with("start", "10.5"), nil, 400, 0},
		{"decimal end", with("end", "40.5"), nil, 400, 0},
		{"zero length", with("end", "10"), nil, 400, 0},
		{"end before start", with("end", "5"), nil, 400, 0},
		{"too long", with("end", "71"), nil, 400, 0},
		{"exactly 60s", with("end", "70"), nil, http.StatusSeeOther, 1},
		{"empty title", with("title", "  "), nil, 400, 0},
		{"long title", with("title", strings.Repeat("あ", 101)), nil, 400, 0},
		{"unavailable video", valid, youtube.ErrUnavailable, 422, 0},
		{"resolver outage still saves", valid, context.DeadlineExceeded, http.StatusSeeOther, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, fs := newTestServer(t, fakeResolver{err: tt.res})
			rec := post(h, tt.form)
			if rec.Code != tt.status {
				t.Fatalf("status = %d, want %d", rec.Code, tt.status)
			}
			if len(fs.created) != tt.stored {
				t.Fatalf("stored = %d, want %d", len(fs.created), tt.stored)
			}
			if tt.status == http.StatusSeeOther && rec.Header().Get("Location") != "/c/abc1234567" {
				t.Fatalf("Location = %q", rec.Header().Get("Location"))
			}
		})
	}
}

const timestampMessage = "開始と終了は 1:21:32 の形で入力してください。"

func clipValues(start, end string) url.Values {
	return url.Values{"url": {"https://youtu.be/dQw4w9WgXcQ"}, "start": {start}, "end": {end}, "title": {"ほげ"}}
}

// hms は、テストの相手方の値を 時:分:秒 で作る。秒だけの形は 5 桁までしか送れないため。
func hms(sec int) string {
	return fmt.Sprintf("%d:%02d:%02d", sec/3600, sec/60%60, sec%60)
}

func TestCreateClipReadsTimestamps(t *testing.T) {
	for _, c := range timestampCases(t) {
		if c.Seconds == nil {
			continue
		}
		t.Run(fmt.Sprintf("%q", c.Input), func(t *testing.T) {
			// 長さが 30 秒になる相手を組み合わせる。例の値は、できるだけ終了に使う
			n := *c.Seconds
			form, start, end := clipValues(hms(n-30), c.Input), n-30, n
			if n < 30 {
				form, start, end = clipValues(c.Input, hms(n+30)), n, n+30
			}
			h, fs := newTestServer(t, fakeResolver{})
			if rec := post(h, form); rec.Code != http.StatusSeeOther {
				t.Fatalf("status = %d, want 303 (form %v)", rec.Code, form)
			}
			if len(fs.created) != 1 || fs.created[0].StartSec != start || fs.created[0].EndSec != end {
				t.Fatalf("created = %+v, want %d-%d", fs.created, start, end)
			}
		})
	}
}

// formValues は、エラー画面がフォームに戻した開始と終了の値を返す。
func formValues(t *testing.T, body string) [2]string {
	t.Helper()
	mount := byID(t, elements(body), "new-clip")
	return [2]string{html.UnescapeString(mount.attrs["data-start"]), html.UnescapeString(mount.attrs["data-end"])}
}

func TestCreateClipRejectsUnreadableTimestamps(t *testing.T) {
	for _, c := range timestampCases(t) {
		if c.Seconds != nil {
			continue
		}
		// 前後の空白は、今までどおりサーバーが除いてから画面に戻す
		kept := strings.TrimSpace(c.Input)
		for _, pair := range [][2]string{{c.Input, "1:00"}, {"0:10", c.Input}} {
			t.Run(fmt.Sprintf("%q", pair), func(t *testing.T) {
				h, fs := newTestServer(t, fakeResolver{})
				rec := post(h, clipValues(pair[0], pair[1]))
				if rec.Code != http.StatusBadRequest || len(fs.created) != 0 {
					t.Fatalf("status = %d, stored = %d; want 400, 0", rec.Code, len(fs.created))
				}
				body := rec.Body.String()
				if !strings.Contains(body, timestampMessage) {
					t.Errorf("body missing %q", timestampMessage)
				}
				want := pair
				if pair[0] == c.Input {
					want[0] = kept
				} else {
					want[1] = kept
				}
				if got := formValues(t, body); got != want {
					t.Errorf("form values = %q, want %q", got, want)
				}
			})
		}
	}
}

// 読めるが長さが外れる値も、直さずに入力した形のまま戻す。
func TestCreateClipKeepsTypedTimestamps(t *testing.T) {
	for _, pair := range [][2]string{{"81:32", "4892"}, {"１：２０", "1:19"}, {"0:00", "1:01"}} {
		h, fs := newTestServer(t, fakeResolver{})
		rec := post(h, clipValues(pair[0], pair[1]))
		if rec.Code != http.StatusBadRequest || len(fs.created) != 0 {
			t.Fatalf("%q: status = %d, stored = %d; want 400, 0", pair, rec.Code, len(fs.created))
		}
		if body := rec.Body.String(); !strings.Contains(body, "クリップの長さは1〜60秒にしてください。") {
			t.Errorf("%q: body missing the length message", pair)
		} else if got := formValues(t, body); got != pair {
			t.Errorf("form values = %q, want %q", got, pair)
		}
	}
}

// rangedStore は、GetClip が返すクリップの区間を差し替える。
type rangedStore struct {
	*fakeStore
	start, end int
}

func (s rangedStore) GetClip(ctx context.Context, id string) (store.Clip, error) {
	c, err := s.fakeStore.GetClip(ctx, id)
	c.StartSec, c.EndSec = s.start, s.end
	return c, err
}

func TestClipPageShowsTimestamps(t *testing.T) {
	for _, tt := range []struct {
		start, end int
		want       string
	}{
		{10, 40, "0:10 〜 0:40（30秒）"},
		{80, 110, "1:20 〜 1:50（30秒）"},
		{3570, 3600, "59:30 〜 1:00:00（30秒）"},
		{4892, 4922, "1:21:32 〜 1:22:02（30秒）"},
	} {
		h, err := New(Deps{Store: rangedStore{&fakeStore{}, tt.start, tt.end}, Resolver: fakeResolver{}})
		if err != nil {
			t.Fatal(err)
		}
		body := get(h, "/c/abc1234567").Body.String()
		if text := visibleText(body); !strings.Contains(text, tt.want) {
			t.Errorf("clip page missing %q", tt.want)
		}
		// 表示だけを変える。再生する区間と続きのリンクは秒のまま
		for _, want := range []string{fmt.Sprintf(`data-start="%d"`, tt.start),
			fmt.Sprintf(`data-end="%d"`, tt.end), fmt.Sprintf("&amp;t=%ds", tt.end)} {
			if !strings.Contains(body, want) {
				t.Errorf("clip page missing %q", want)
			}
		}
	}
}

type fakeAuth struct {
	sub                  string
	err                  error
	gotCode, gotVerifier string
	gotNonce             string
	exchanged            int
}

func (f *fakeAuth) AuthCodeURL(state, nonce, verifier string) string {
	return "https://accounts.example/auth?state=" + state + "&nonce=" + nonce
}

func (f *fakeAuth) Exchange(_ context.Context, code, verifier, nonce string) (string, error) {
	f.exchanged++
	f.gotCode, f.gotVerifier, f.gotNonce = code, verifier, nonce
	return f.sub, f.err
}

// fakeTag is the tag of every user fakeSessions creates.
const fakeTag = "a3f9k2"

type fakeSessions struct {
	users    map[string]store.User // key: string(tokenHash)
	profiles map[string]store.User // key: user ID
	created  map[string]time.Time
	deleted  [][]byte
	updates  []string // names passed to UpdateDisplayName
}

func newFakeSessions() *fakeSessions {
	return &fakeSessions{users: map[string]store.User{}, profiles: map[string]store.User{},
		created: map[string]time.Time{}}
}

// UpsertUserByGoogleSub leaves an existing user's name and tag alone, like the real store.
func (f *fakeSessions) UpsertUserByGoogleSub(_ context.Context, sub string) (store.User, error) {
	id := "user-" + sub
	u, ok := f.profiles[id]
	if !ok {
		u = store.User{ID: id, DisplayName: "ユーザー", Tag: fakeTag}
		f.profiles[id] = u
	}
	return u, nil
}

func (f *fakeSessions) CreateSession(_ context.Context, hash []byte, userID string, exp time.Time) error {
	f.users[string(hash)] = f.profiles[userID]
	f.created[string(hash)] = exp
	return nil
}

// GetSessionUser reads the current profile, so a rename shows up on the next request.
func (f *fakeSessions) GetSessionUser(_ context.Context, hash []byte) (store.User, error) {
	u, ok := f.users[string(hash)]
	if !ok {
		return store.User{}, store.ErrNotFound
	}
	return f.profiles[u.ID], nil
}

func (f *fakeSessions) UpdateDisplayName(_ context.Context, userID, name string) error {
	f.updates = append(f.updates, name)
	u := f.profiles[userID]
	u.DisplayName = name
	f.profiles[userID] = u
	return nil
}

func (f *fakeSessions) DeleteSession(_ context.Context, hash []byte) error {
	f.deleted = append(f.deleted, hash)
	delete(f.users, string(hash))
	return nil
}

func newAuthServer(t *testing.T) (http.Handler, *fakeStore, *fakeAuth, *fakeSessions) {
	t.Helper()
	fs, fa, ss := &fakeStore{}, &fakeAuth{sub: "g-sub"}, newFakeSessions()
	h, err := New(Deps{Store: fs, Resolver: fakeResolver{}, Auth: fa, Sessions: ss})
	if err != nil {
		t.Fatal(err)
	}
	return h, fs, fa, ss
}

func cookieNamed(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func request(h http.Handler, method, target string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// startLogin performs GET /login and returns the oauth cookie and the state sent to Google.
func startLogin(t *testing.T, h http.Handler) (*http.Cookie, string) {
	t.Helper()
	rec := request(h, "GET", "/login")
	if rec.Code != http.StatusFound {
		t.Fatalf("/login = %d, want 302", rec.Code)
	}
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil || loc.Host != "accounts.example" {
		t.Fatalf("Location = %q", rec.Header().Get("Location"))
	}
	c := cookieNamed(rec, "kiritori_oauth")
	if c == nil {
		t.Fatal("no kiritori_oauth cookie")
	}
	return c, loc.Query().Get("state")
}

// login completes a login and returns the session cookie.
func login(t *testing.T, h http.Handler) *http.Cookie {
	t.Helper()
	oc, state := startLogin(t, h)
	rec := request(h, "GET", "/auth/callback?code=c&state="+url.QueryEscape(state), oc)
	c := cookieNamed(rec, "kiritori_session")
	if rec.Code != http.StatusSeeOther || c == nil {
		t.Fatalf("callback = %d, session cookie = %v", rec.Code, c)
	}
	return &http.Cookie{Name: c.Name, Value: c.Value}
}

func TestLoginRedirect(t *testing.T) {
	h, _, _, _ := newAuthServer(t)
	oc, state := startLogin(t, h)
	if !oc.HttpOnly || !oc.Secure || oc.SameSite != http.SameSiteLaxMode || oc.Path != "/auth/" || oc.MaxAge != 600 {
		t.Fatalf("oauth cookie attributes: %+v", oc)
	}
	if state == "" || !strings.HasPrefix(oc.Value, state+".") {
		t.Fatalf("state %q is not carried in cookie %q", state, oc.Value)
	}
}

func TestAuthCallback(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		h, _, fa, ss := newAuthServer(t)
		oc, state := startLogin(t, h)
		parts := strings.Split(oc.Value, ".")

		rec := request(h, "GET", "/auth/callback?code=the-code&state="+url.QueryEscape(state), oc)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
			t.Fatalf("callback = %d %q", rec.Code, rec.Header().Get("Location"))
		}
		if fa.gotCode != "the-code" || fa.gotNonce != parts[1] || fa.gotVerifier != parts[2] {
			t.Fatalf("Exchange args = %q %q %q", fa.gotCode, fa.gotNonce, fa.gotVerifier)
		}
		if gone := cookieNamed(rec, "kiritori_oauth"); gone == nil || gone.MaxAge >= 0 {
			t.Fatalf("oauth cookie not cleared: %+v", gone)
		}

		sc := cookieNamed(rec, "kiritori_session")
		if sc == nil {
			t.Fatal("no session cookie")
		}
		if !sc.HttpOnly || !sc.Secure || sc.SameSite != http.SameSiteLaxMode || sc.Path != "/" ||
			sc.MaxAge != 30*24*60*60 {
			t.Fatalf("session cookie attributes: %+v", sc)
		}
		hash := sha256.Sum256([]byte(sc.Value))
		exp, ok := ss.created[string(hash[:])]
		if !ok || len(ss.created) != 1 {
			t.Fatalf("session must be stored under sha256(token); created = %d", len(ss.created))
		}
		if d := time.Until(exp) - 30*24*time.Hour; d > time.Minute || d < -time.Minute {
			t.Fatalf("expiry = %v, want about 30 days from now", exp)
		}
		if u := ss.users[string(hash[:])]; u.ID != "user-g-sub" {
			t.Fatalf("session user = %+v", u)
		}
	})

	tests := []struct {
		name  string
		query func(state string) string
		keep  bool // send the oauth cookie
		err   error
		want  int
	}{
		{"state mismatch", func(string) string { return "?code=c&state=forged" }, true, nil, 400},
		{"missing state", func(string) string { return "?code=c" }, true, nil, 400},
		{"no oauth cookie", func(s string) string { return "?code=c&state=" + s }, false, nil, 400},
		{"missing code", func(s string) string { return "?state=" + s }, true, nil, 400},
		{"exchange fails (e.g. nonce mismatch)", func(s string) string { return "?code=c&state=" + s }, true, errors.New("nonce mismatch"), 400},
		{"denied at Google", func(string) string { return "?error=access_denied" }, true, nil, 303},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, _, fa, ss := newAuthServer(t)
			fa.err = tt.err
			oc, state := startLogin(t, h)
			var cookies []*http.Cookie
			if tt.keep {
				cookies = append(cookies, oc)
			}
			rec := request(h, "GET", "/auth/callback"+tt.query(url.QueryEscape(state)), cookies...)
			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d", rec.Code, tt.want)
			}
			if cookieNamed(rec, "kiritori_session") != nil || len(ss.created) != 0 {
				t.Fatal("a session must not be created")
			}
		})
	}
}

func TestMalformedOAuthCookie(t *testing.T) {
	h, _, fa, ss := newAuthServer(t)
	rec := request(h, "GET", "/auth/callback?code=c&state=x", &http.Cookie{Name: "kiritori_oauth", Value: "x"})
	if rec.Code != 400 || fa.exchanged != 0 || len(ss.created) != 0 {
		t.Fatalf("status = %d, exchanged = %d, sessions = %d", rec.Code, fa.exchanged, len(ss.created))
	}
}

func TestCreateClipRecordsUser(t *testing.T) {
	form := url.Values{"url": {"https://youtu.be/dQw4w9WgXcQ"}, "start": {"10"}, "end": {"40"}, "title": {"ほげ"}}
	send := func(h http.Handler, c *http.Cookie) {
		req := httptest.NewRequest("POST", "/clips", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if c != nil {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
	}

	h, fs, _, _ := newAuthServer(t)
	send(h, nil)
	send(h, login(t, h))
	if len(fs.created) != 2 {
		t.Fatalf("created = %d", len(fs.created))
	}
	if fs.created[0].UserID != nil {
		t.Errorf("anonymous clip has UserID %q", *fs.created[0].UserID)
	}
	if got := fs.created[1].UserID; got == nil || *got != "user-g-sub" {
		t.Errorf("logged-in clip UserID = %v", got)
	}
}

func TestLoginNotice(t *testing.T) {
	const notice = "ログインして作ると、一覧・ランキングに載ります。"
	h, _, _, _ := newAuthServer(t)

	if body := request(h, "GET", "/new").Body.String(); !strings.Contains(body, notice) || !strings.Contains(body, `href="/login"`) {
		t.Error("anonymous /new should show the login notice and link")
	}
	// 編集・削除はまだ無いので案内しない
	if body := request(h, "GET", "/new").Body.String(); strings.Contains(body, "編集") || strings.Contains(body, "削除") {
		t.Error("/new must not mention editing or deleting")
	}
	sc := login(t, h)
	body := request(h, "GET", "/new", sc).Body.String()
	if strings.Contains(body, notice) || strings.Contains(body, `href="/login"`) || !strings.Contains(body, `action="/logout"`) {
		t.Error("logged-in /new should show logout, not the notice")
	}

	// セッションが DB に無い（期限切れ）Cookie は未ログイン扱い
	stale := &http.Cookie{Name: "kiritori_session", Value: "expired-token"}
	if body := request(h, "GET", "/new", stale).Body.String(); !strings.Contains(body, notice) {
		t.Error("expired session should be treated as logged out")
	}
}

func TestLogout(t *testing.T) {
	h, _, _, ss := newAuthServer(t)
	sc := login(t, h)
	hash := sha256.Sum256([]byte(sc.Value))

	rec := request(h, "POST", "/logout", sc)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("logout = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if len(ss.deleted) != 1 || string(ss.deleted[0]) != string(hash[:]) {
		t.Fatalf("DeleteSession calls = %v", ss.deleted)
	}
	if c := cookieNamed(rec, "kiritori_session"); c == nil || c.MaxAge >= 0 {
		t.Fatalf("session cookie not cleared: %+v", c)
	}
	if body := request(h, "GET", "/new", sc).Body.String(); !strings.Contains(body, `href="/login"`) {
		t.Error("session must be unusable after logout")
	}
}

func TestLoginDisabled(t *testing.T) {
	h, _ := newTestServer(t, fakeResolver{})
	for _, tc := range []struct{ method, path string }{
		{"GET", "/login"}, {"GET", "/auth/callback"}, {"POST", "/logout"},
	} {
		if got := request(h, tc.method, tc.path).Code; got == http.StatusOK || got == http.StatusFound || got == http.StatusSeeOther {
			t.Errorf("%s %s = %d, want it unavailable", tc.method, tc.path, got)
		}
	}
	if got := request(h, "GET", "/login").Code; got != 404 {
		t.Errorf("GET /login = %d, want 404", got)
	}
	body := request(h, "GET", "/new").Body.String()
	for _, bad := range []string{"/login", "/logout", "ログイン"} {
		if strings.Contains(body, bad) {
			t.Errorf("/new mentions %q while login is disabled", bad)
		}
	}
	if body := request(h, "GET", "/").Body.String(); strings.Contains(body, "/login") {
		t.Error("home mentions login while disabled")
	}
}

// element は HTML の要素1つ。hidden と inHeader は祖先の分も含む。
type element struct {
	tag              string
	attrs            map[string]string
	hidden, inHeader bool
	inNav            bool
	text             string
}

var (
	tagPattern  = regexp.MustCompile(`<(/?)([a-zA-Z][a-zA-Z0-9]*)((?:\s+[^\s"'<>/=]+(?:\s*=\s*(?:"[^"]*"|'[^']*'|[^\s"'<>]+))?)*)\s*(/?)>`)
	attrPattern = regexp.MustCompile(`([^\s"'<>/=]+)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'<>]+)))?`)
)

// elements はテンプレートが出す素直な HTML だけを読む簡易パーサー。
func elements(body string) []*element {
	var all, open []*element
	last := 0
	for _, m := range tagPattern.FindAllStringSubmatchIndex(body, -1) {
		for _, e := range open {
			e.text += body[last:m[0]]
		}
		last = m[1]
		tag := strings.ToLower(body[m[4]:m[5]])
		if body[m[2]:m[3]] == "/" {
			for i := len(open) - 1; i >= 0; i-- {
				if open[i].tag == tag {
					open = open[:i]
					break
				}
			}
			continue
		}
		e := &element{tag: tag, attrs: map[string]string{}}
		for _, a := range attrPattern.FindAllStringSubmatch(body[m[6]:m[7]], -1) {
			e.attrs[strings.ToLower(a[1])] = a[2] + a[3] + a[4]
		}
		if n := len(open); n > 0 {
			e.hidden, e.inHeader, e.inNav = open[n-1].hidden, open[n-1].inHeader, open[n-1].inNav
		}
		_, hidden := e.attrs["hidden"]
		e.hidden = e.hidden || hidden
		e.inHeader = e.inHeader || tag == "header"
		e.inNav = e.inNav || tag == "nav"
		all = append(all, e)
		switch tag {
		case "area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "source", "track", "wbr":
		default:
			if body[m[8]:m[9]] != "/" {
				open = append(open, e)
			}
		}
	}
	return all
}

func find(els []*element, match func(*element) bool) []*element {
	var found []*element
	for _, e := range els {
		if match(e) {
			found = append(found, e)
		}
	}
	return found
}

func byID(t *testing.T, els []*element, id string) *element {
	t.Helper()
	found := find(els, func(e *element) bool { return e.attrs["id"] == id })
	if len(found) != 1 {
		t.Fatalf("elements with id=%q = %d, want 1", id, len(found))
	}
	return found[0]
}

func hasClass(e *element, class string) bool {
	for _, c := range strings.Fields(e.attrs["class"]) {
		if c == class {
			return true
		}
	}
	return false
}

func TestHeader(t *testing.T) {
	plain, _ := newTestServer(t, fakeResolver{})
	auth, _, _, _ := newAuthServer(t)
	sc := login(t, auth)

	for _, path := range []string{"/", "/new", "/c/abc1234567"} {
		for _, tt := range []struct {
			name          string
			body          string
			login, logout bool
		}{
			{"login disabled", get(plain, path).Body.String(), false, false},
			{"anonymous", request(auth, "GET", path).Body.String(), true, false},
			{"logged in", request(auth, "GET", path, sc).Body.String(), false, true},
		} {
			t.Run(tt.name+" "+path, func(t *testing.T) {
				els := elements(tt.body)
				count := func(match func(*element) bool) int { return len(find(els, match)) }

				if count(func(e *element) bool {
					return e.inHeader && e.tag == "a" && e.attrs["href"] == "/" && strings.Contains(e.text, "キリトリ")
				}) != 1 {
					t.Error("header should have the logo linking to /")
				}
				if count(func(e *element) bool {
					return e.inHeader && e.tag == "svg" && e.attrs["aria-hidden"] == "true"
				}) == 0 {
					t.Error("logo icon should be an inline svg with aria-hidden")
				}
				if count(func(e *element) bool {
					return e.inHeader && e.inNav && e.tag == "a" && e.attrs["href"] == "/new" &&
						hasClass(e, "button") && strings.Contains(e.text, "クリップ作成")
				}) != 1 {
					t.Error("header nav should have the クリップ作成 button")
				}
				gotLogin := count(func(e *element) bool {
					return e.inHeader && e.inNav && e.tag == "a" && e.attrs["href"] == "/login"
				}) == 1
				gotLogout := count(func(e *element) bool {
					return e.inHeader && e.inNav && e.tag == "form" && e.attrs["action"] == "/logout"
				}) == 1
				if gotLogin != tt.login || gotLogout != tt.logout {
					t.Errorf("header login = %v, logout = %v, want %v, %v", gotLogin, gotLogout, tt.login, tt.logout)
				}
				if !tt.login && !tt.logout &&
					(strings.Contains(tt.body, "ログイン") || strings.Contains(tt.body, "ログアウト")) {
					t.Error("no login/logout text when login is disabled")
				}
			})
		}
	}
}

// 作成画面のフォームは JS が描くので、サーバーは入力値を #new-clip の data-* に置く。
func TestNewPageMountPoint(t *testing.T) {
	h, _ := newTestServer(t, fakeResolver{})
	// URL の欄の値は、属性の文脈しだいで html/template が %22 などに変えてしまう
	odd := url.Values{
		"url":   {`https://example.com/?a="<b>&c='d' あ`},
		"start": {`4"0<`},
		"end":   {`<10>`},
		"title": {`</div><script>alert("x")</script> &lt; 'ほげ'`},
	}
	ok := url.Values{"url": {"https://youtu.be/dQw4w9WgXcQ?t=5&x=1"}, "start": {"40"}, "end": {"10"}, "title": {"ほげ"}}

	for _, tt := range []struct {
		name  string
		rec   *httptest.ResponseRecorder
		form  url.Values
		error string
	}{
		{"new", get(h, "/new"), url.Values{}, ""},
		{"error page", post(h, ok), ok, "クリップの長さは1〜60秒にしてください。"},
		{"error page with markup", post(h, odd), odd, "YouTubeのURLを正しく入力してください。"},
		{"javascript: url", post(h, url.Values{"url": {"javascript:alert(1)"}}),
			url.Values{"url": {"javascript:alert(1)"}}, "YouTubeのURLを正しく入力してください。"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			body := tt.rec.Body.String()
			els := elements(body)
			mount := byID(t, els, "new-clip")
			if mount.tag != "div" || mount.hidden {
				t.Errorf("#new-clip should be a visible div: <%s> hidden=%v", mount.tag, mount.hidden)
			}

			for attr, field := range map[string]string{"data-start": "start", "data-end": "end", "data-title": "title"} {
				got, found := mount.attrs[attr]
				if want := tt.form.Get(field); !found || html.UnescapeString(got) != want {
					t.Errorf("%s = %q (found %v), want %q", attr, html.UnescapeString(got), found, want)
				}
			}
			// URL の属性名は問わない（どれを読むかは NewClip.test.ts が new.html と new.ts を突き合わせる）
			var rest []string
			for attr, v := range mount.attrs {
				if strings.HasPrefix(attr, "data-") && attr != "data-start" && attr != "data-end" && attr != "data-title" {
					rest = append(rest, html.UnescapeString(v))
				}
			}
			if want := tt.form.Get("url"); !slices.Contains(rest, want) {
				t.Errorf("no data-* attribute of #new-clip holds the URL %q; got %q", want, rest)
			}

			if strings.Contains(body, "<script>alert") {
				t.Error("input is not escaped")
			}
			errs := find(els, func(e *element) bool { return hasClass(e, "error") })
			if tt.error == "" {
				if len(errs) != 0 {
					t.Errorf("unexpected error message %q", errs[0].text)
				}
			} else if len(errs) != 1 || errs[0].hidden || errs[0].text != tt.error {
				t.Errorf("error message should be %q", tt.error)
			}

			noscript := find(els, func(e *element) bool { return e.tag == "noscript" })
			if len(noscript) != 1 || !strings.Contains(noscript[0].text, "クリップを作るには、JavaScript を有効にしてください。") {
				t.Error("<noscript> should ask to enable JavaScript")
			}
			// フォームは JS が描く。JS が無効のときに、動かない入力欄を見せない
			if n := len(find(els, func(e *element) bool { return e.tag == "form" && e.attrs["action"] == "/clips" })); n != 0 {
				t.Errorf("server-rendered clip forms = %d, want 0", n)
			}
		})
	}
}

// 画面の JS は、ビルドした web/static/dist を埋め込んで配る。
func TestPageScripts(t *testing.T) {
	h, _ := newTestServer(t, fakeResolver{})
	for page, src := range map[string]string{"/new": "/static/dist/new.js", "/c/abc1234567": "/static/dist/watch.js"} {
		scripts := find(elements(get(h, page).Body.String()), func(e *element) bool { return e.tag == "script" })
		if len(scripts) != 1 || scripts[0].attrs["src"] != src || scripts[0].attrs["type"] != "module" {
			t.Errorf(`%s should load only <script type="module" src="%s">`, page, src)
		}
	}
}

// ビルドを忘れても go build は通るので、ここで気づく。手元ではスキップし、CI では失敗させる。
func TestBuiltScripts(t *testing.T) {
	h, _ := newTestServer(t, fakeResolver{})
	// 共通部分は別のファイルに分かれるので、相対 import もたどる
	imports := regexp.MustCompile(`(?:from|import)\s*["']\./([^"']+\.js)["']`)
	queue := []string{"new.js", "watch.js"}
	seen := map[string]bool{}
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		if seen[name] {
			continue
		}
		seen[name] = true
		rec := get(h, "/static/dist/"+name)
		if rec.Code != http.StatusOK {
			msg := fmt.Sprintf("GET /static/dist/%s = %d: build the JavaScript first (make js)", name, rec.Code)
			if os.Getenv("CI") != "" {
				t.Fatal(msg)
			}
			t.Skip(msg)
		}
		// module の script は、JavaScript の MIME タイプでないと実行されない
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
			t.Errorf("%s: Content-Type = %q", name, ct)
		}
		for _, m := range imports.FindAllStringSubmatch(rec.Body.String(), -1) {
			queue = append(queue, m[1])
		}
	}
}

func TestHeaderDisplayNameLink(t *testing.T) {
	const link = `href="/settings/name"`
	h, _, _, _ := newAuthServer(t)
	sc := login(t, h)
	for _, path := range []string{"/", "/new", "/c/abc1234567"} {
		if body := request(h, "GET", path).Body.String(); strings.Contains(body, link) {
			t.Errorf("anonymous %s shows the display name link", path)
		}
		body := request(h, "GET", path, sc).Body.String()
		if !strings.Contains(body, link) || !strings.Contains(body, ">表示名</a>") {
			t.Errorf("logged-in %s should link to /settings/name as 表示名", path)
		}
	}

	disabled, _ := newTestServer(t, fakeResolver{})
	if body := get(disabled, "/").Body.String(); strings.Contains(body, link) {
		t.Error("display name link shown while login is disabled")
	}
}

// listed は一覧に載るクリップを作る。seconds は長さ。
func listed(id, title string, seconds int, views int64) store.ListedClip {
	return store.ListedClip{
		Clip: store.Clip{ID: id, Platform: "youtube", SourceID: "vid-" + id, Title: title,
			StartSec: 100, EndSec: 100 + seconds, ViewCount: views},
		AuthorName: "たろう",
		AuthorTag:  fakeTag,
	}
}

// card はトップページの一覧の項目1つ(クリップページへのリンク全体)。
type card struct {
	id, inner string
	// text はタグを空白に置き換えて、空白をまとめた見た目の文字列
	text string
}

var (
	cardPattern     = regexp.MustCompile(`(?s)<a\b[^>]*\bhref="/c/([^"]*)"[^>]*>(.*?)</a>`)
	anyTagPattern   = regexp.MustCompile(`<[^>]*>`)
	viewsPattern    = regexp.MustCompile(`(?:^| )((?:週間 ?)?[0-9][0-9.,]*万? ?回再生)`)
	durationPattern = regexp.MustCompile(`(?:^| )([0-9]+:[0-9]+)(?: |$)`)
)

func visibleText(fragment string) string {
	return strings.Join(strings.Fields(html.UnescapeString(anyTagPattern.ReplaceAllString(fragment, " "))), " ")
}

func cardsIn(body string) []card {
	var all []card
	for _, m := range cardPattern.FindAllStringSubmatch(body, -1) {
		all = append(all, card{id: m[1], inner: m[2], text: visibleText(m[2])})
	}
	return all
}

func cardIDs(body string) []string {
	var ids []string
	for _, c := range cardsIn(body) {
		ids = append(ids, c.id)
	}
	return ids
}

// views は項目の再生数の表記を、空白を除いて返す。
func (c card) views() string {
	m := viewsPattern.FindStringSubmatch(c.text)
	if m == nil {
		return ""
	}
	return strings.ReplaceAll(m[1], " ", "")
}

func (c card) duration() string {
	m := durationPattern.FindStringSubmatch(c.text)
	if m == nil {
		return ""
	}
	return m[1]
}

// getHome は 200 のトップページの本文を返す。
func getHome(t *testing.T, h http.Handler, path string) string {
	t.Helper()
	rec := get(h, path)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s = %d, want 200", path, rec.Code)
	}
	return rec.Body.String()
}

const (
	emptyMessage       = "まだクリップがありません。"
	emptyWeeklyMessage = "この7日間に再生されたクリップはまだありません。"
)

// fillLists は 3 つの一覧にそれぞれ別のクリップを入れる。
func fillLists(f *fakeStore) {
	f.newClips = []store.ListedClip{listed("new0000002", "新しい2", 30, 1), listed("new0000001", "新しい1", 30, 9)}
	f.topClips = []store.ListedClip{listed("top0000002", "人気2", 30, 500), listed("top0000001", "人気1", 30, 20)}
	f.listed = []store.ListedClip{listed("week000001", "週1", 30, 1000), listed("week000002", "週2", 30, 2000)}
	f.ranks = []store.WeeklyRank{{ID: "week000002", Views: 8}, {ID: "week000001", Views: 3}}
}

var tabs = []struct{ sort, label string }{{"weekly", "週間"}, {"views", "総再生"}, {"new", "新着"}}

func TestHomeSort(t *testing.T) {
	newIDs := []string{"new0000002", "new0000001"}
	tests := []struct {
		path, selected string
		ids, views     []string
	}{
		{"/", "new", newIDs, []string{"1回再生", "9回再生"}},
		{"/?sort=new", "new", newIDs, []string{"1回再生", "9回再生"}},
		{"/?sort=views", "views", []string{"top0000002", "top0000001"}, []string{"500回再生", "20回再生"}},
		{"/?sort=weekly", "weekly", []string{"week000002", "week000001"}, []string{"週間8回再生", "週間3回再生"}},
		{"/?sort=", "new", newIDs, []string{"1回再生", "9回再生"}},
		{"/?sort=bogus", "new", newIDs, []string{"1回再生", "9回再生"}},
		{"/?sort=WEEKLY", "new", newIDs, []string{"1回再生", "9回再生"}},
		{"/?sort=%3Cscript%3E", "new", newIDs, []string{"1回再生", "9回再生"}},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			h, fs := newTestServer(t, fakeResolver{})
			fillLists(fs)
			body := getHome(t, h, tt.path)

			if ids := cardIDs(body); !slices.Equal(ids, tt.ids) {
				t.Fatalf("cards = %v, want %v", ids, tt.ids)
			}
			for i, c := range cardsIn(body) {
				if got := c.views(); got != tt.views[i] {
					t.Errorf("card %s views = %q, want %q (text %q)", c.id, got, tt.views[i], c.text)
				}
			}

			// 3 つのタブはリンクで、選択中の 1 つだけに aria-current が付く
			els := elements(body)
			for _, tab := range tabs {
				links := find(els, func(e *element) bool { return e.tag == "a" && e.attrs["href"] == "/?sort="+tab.sort })
				if len(links) != 1 || !strings.Contains(links[0].text, tab.label) || links[0].hidden {
					t.Fatalf("tab %s: links = %d, want one visible link labelled %s", tab.sort, len(links), tab.label)
				}
				want := ""
				if tab.sort == tt.selected {
					want = "page"
				}
				if got := links[0].attrs["aria-current"]; got != want {
					t.Errorf("tab %s aria-current = %q, want %q", tab.sort, got, want)
				}
			}
			if n := len(find(els, func(e *element) bool { _, ok := e.attrs["aria-current"]; return ok })); n != 1 {
				t.Errorf("elements with aria-current = %d, want 1", n)
			}

			// 選ばれた一覧だけを取得する
			got := [3]bool{fs.rankCalls > 0, fs.topCalls > 0, fs.newCalls > 0}
			want := [3]bool{tt.selected == "weekly", tt.selected == "views", tt.selected == "new"}
			if got != want {
				t.Errorf("fetched (weekly, views, new) = %v, want %v", got, want)
			}
		})
	}
}

func TestHomeKeepsIntro(t *testing.T) {
	h, _ := newTestServer(t, fakeResolver{})
	body := getHome(t, h, "/")
	for _, want := range []string{"<title>キリトリ</title>", "リンクで共有できます。"} {
		if !strings.Contains(body, want) {
			t.Errorf("home missing %q", want)
		}
	}
	if len(find(elements(body), func(e *element) bool {
		return !e.inHeader && e.tag == "a" && e.attrs["href"] == "/new" && strings.Contains(e.text, "クリップを作る")
	})) != 1 {
		t.Error("home should keep the クリップを作る link")
	}
}

func TestHomeCard(t *testing.T) {
	for _, tab := range tabs {
		t.Run(tab.sort, func(t *testing.T) {
			h, fs := newTestServer(t, fakeResolver{})
			c := listed("card000001", "神回の瞬間", 45, 1234)
			fs.newClips, fs.topClips, fs.listed = []store.ListedClip{c}, []store.ListedClip{c}, []store.ListedClip{c}
			fs.ranks = []store.WeeklyRank{{ID: c.ID, Views: 56}}

			got := cardsIn(getHome(t, h, "/?sort="+tab.sort))
			if len(got) != 1 || got[0].id != c.ID {
				t.Fatalf("cards = %+v, want one linking to /c/%s", got, c.ID)
			}
			if !strings.Contains(got[0].text, "神回の瞬間") {
				t.Errorf("card has no title: %q", got[0].text)
			}
			if d := got[0].duration(); d != "0:45" {
				t.Errorf("duration = %q, want 0:45 (text %q)", d, got[0].text)
			}
			want := "1234回再生"
			if tab.sort == "weekly" {
				want = "週間56回再生"
			}
			if v := got[0].views(); v != want {
				t.Errorf("views = %q, want %q (text %q)", v, want, got[0].text)
			}
			if tight := strings.ReplaceAll(got[0].text, " ", ""); !strings.Contains(tight, "たろう#"+fakeTag) {
				t.Errorf("card has no たろう#%s: %q", fakeTag, got[0].text)
			}

			els := elements(got[0].inner)
			if len(find(els, func(e *element) bool { return e.tag == "bdi" && e.text == "たろう" })) != 1 {
				t.Error("author name should be wrapped in <bdi>")
			}
			if len(find(els, func(e *element) bool { return hasClass(e, "user-tag") && e.text == "#"+fakeTag })) != 1 {
				t.Error("tag should be in .user-tag")
			}
			imgs := find(els, func(e *element) bool { return e.tag == "img" })
			if len(imgs) != 1 {
				t.Fatalf("images = %d, want 1", len(imgs))
			}
			a := imgs[0].attrs
			if want := "https://i.ytimg.com/vi/vid-card000001/mqdefault.jpg"; a["src"] != want {
				t.Errorf("thumbnail = %q, want %q", a["src"], want)
			}
			if alt, ok := a["alt"]; !ok || alt != "" || a["loading"] != "lazy" || a["width"] == "" || a["height"] == "" {
				t.Errorf("thumbnail attributes = %v, want empty alt, loading=lazy, width and height", a)
			}
		})
	}
}

func TestHomeDuration(t *testing.T) {
	for seconds, want := range map[int]string{1: "0:01", 9: "0:09", 10: "0:10", 45: "0:45", 59: "0:59", 60: "1:00"} {
		h, fs := newTestServer(t, fakeResolver{})
		fs.newClips = []store.ListedClip{listed("len0000001", "長さ", seconds, 0)}
		got := cardsIn(getHome(t, h, "/"))
		if len(got) != 1 || got[0].duration() != want {
			t.Errorf("%d seconds: cards = %+v, want duration %s", seconds, got, want)
		}
	}
}

func TestHomeViewCountFormat(t *testing.T) {
	tests := []struct {
		views int
		want  string
	}{
		{0, "0"}, {1, "1"}, {999, "999"}, {1000, "1000"}, {9999, "9999"},
		{10000, "1万"}, {10999, "1万"}, {11000, "1.1万"}, {12999, "1.2万"},
		{19999, "1.9万"}, {20000, "2万"}, {99999, "9.9万"}, {100000, "10万"},
		{123456, "12.3万"}, {100000000, "10000万"},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprint(tt.views), func(t *testing.T) {
			h, fs := newTestServer(t, fakeResolver{})
			c := listed("num0000001", "再生数", 30, int64(tt.views))
			fs.newClips, fs.topClips = []store.ListedClip{c}, []store.ListedClip{c}
			for _, path := range []string{"/?sort=new", "/?sort=views"} {
				got := cardsIn(getHome(t, h, path))
				if len(got) != 1 || got[0].views() != tt.want+"回再生" {
					t.Errorf("GET %s: cards = %+v, want %s回再生", path, got, tt.want)
				}
			}
		})
	}
}

// 週間の再生数も同じ規則で表記し、総再生数ではなく 7 日間の数を出す。
func TestHomeWeeklyViewCountFormat(t *testing.T) {
	h, fs := newTestServer(t, fakeResolver{})
	for _, id := range []string{"a", "b", "c", "d"} {
		fs.listed = append(fs.listed, listed(id, "週 "+id, 30, 7777777))
	}
	fs.ranks = []store.WeeklyRank{{ID: "a", Views: 12999}, {ID: "b", Views: 10000}, {ID: "c", Views: 9999}, {ID: "d", Views: 1}}

	var got []string
	for _, c := range cardsIn(getHome(t, h, "/?sort=weekly")) {
		got = append(got, c.views())
	}
	want := []string{"週間1.2万回再生", "週間1万回再生", "週間9999回再生", "週間1回再生"}
	if !slices.Equal(got, want) {
		t.Fatalf("views = %v, want %v", got, want)
	}
}

func TestHomeAtMost24(t *testing.T) {
	h, fs := newTestServer(t, fakeResolver{})
	var ids []string
	for i := range 30 {
		c := listed(fmt.Sprintf("many%06d", i), "たくさん", 30, int64(100-i))
		ids = append(ids, c.ID)
		fs.newClips = append(fs.newClips, c)
		fs.ranks = append(fs.ranks, store.WeeklyRank{ID: c.ID, Views: 5})
	}
	fs.topClips, fs.listed = fs.newClips, fs.newClips

	for _, tab := range tabs {
		body := getHome(t, h, "/?sort="+tab.sort)
		if got := cardIDs(body); !slices.Equal(got, ids[:24]) {
			t.Errorf("%s: %d cards %v, want the first 24", tab.sort, len(got), got)
		}
		// ページングは無い
		if strings.Contains(body, "page=") || strings.Contains(body, "offset=") {
			t.Errorf("%s: page has pagination links", tab.sort)
		}
	}
}

func TestHomeEmpty(t *testing.T) {
	check := func(t *testing.T, h http.Handler, path, want, not string) {
		t.Helper()
		body := getHome(t, h, path)
		if !strings.Contains(body, want) || strings.Contains(body, not) {
			t.Errorf("GET %s: want %q and not %q", path, want, not)
		}
		if ids := cardIDs(body); len(ids) != 0 {
			t.Errorf("GET %s: cards = %v, want none", path, ids)
		}
	}
	h, _ := newTestServer(t, fakeResolver{})
	check(t, h, "/", emptyMessage, emptyWeeklyMessage)
	check(t, h, "/?sort=new", emptyMessage, emptyWeeklyMessage)
	check(t, h, "/?sort=views", emptyMessage, emptyWeeklyMessage)
	check(t, h, "/?sort=weekly", emptyWeeklyMessage, emptyMessage)

	t.Run("ranked clips are all gone", func(t *testing.T) {
		h, fs := newTestServer(t, fakeResolver{})
		fs.ranks = []store.WeeklyRank{{ID: "gone000001", Views: 3}}
		check(t, h, "/?sort=weekly", emptyWeeklyMessage, emptyMessage)
	})

	t.Run("not shown with clips", func(t *testing.T) {
		h, fs := newTestServer(t, fakeResolver{})
		fillLists(fs)
		for _, tab := range tabs {
			body := getHome(t, h, "/?sort="+tab.sort)
			if strings.Contains(body, emptyMessage) || strings.Contains(body, emptyWeeklyMessage) {
				t.Errorf("%s: empty message shown with clips", tab.sort)
			}
		}
	})
}

func TestHomeFetchError(t *testing.T) {
	boom := errors.New("secret-db-detail")
	tests := []struct {
		name, path string
		set        func(*fakeStore)
	}{
		{"new", "/", func(f *fakeStore) { f.newErr = boom }},
		{"views", "/?sort=views", func(f *fakeStore) { f.topErr = boom }},
		{"weekly rank", "/?sort=weekly", func(f *fakeStore) { f.rankErr = boom }},
		{"weekly clips", "/?sort=weekly", func(f *fakeStore) { f.byIDErr = boom }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, fs := newTestServer(t, fakeResolver{})
			fillLists(fs)
			tt.set(fs)
			rec := get(h, tt.path)
			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("GET %s = %d, want 500", tt.path, rec.Code)
			}
			if strings.Contains(rec.Body.String(), boom.Error()) {
				t.Error("the error detail must not be shown")
			}
		})
	}
}

func TestHomeEscapes(t *testing.T) {
	const title, name = `<script>alert("t")</script>`, `<img src=x onerror=alert(1)>`
	for _, tab := range tabs {
		h, fs := newTestServer(t, fakeResolver{})
		c := listed("esc0000001", title, 30, 1)
		c.AuthorName = name
		fs.newClips, fs.topClips, fs.listed = []store.ListedClip{c}, []store.ListedClip{c}, []store.ListedClip{c}
		fs.ranks = []store.WeeklyRank{{ID: c.ID, Views: 1}}

		body := getHome(t, h, "/?sort="+tab.sort)
		if strings.Contains(body, "<script>alert") || strings.Contains(body, "<img src=x") {
			t.Errorf("%s: title or author name is not escaped", tab.sort)
		}
		got := cardsIn(body)
		if len(got) != 1 || !strings.Contains(got[0].text, title) || !strings.Contains(got[0].text, name) {
			t.Errorf("%s: cards = %+v, want the title and name as text", tab.sort, got)
		}
	}
}
