package server

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"kiritori/internal/store"
	"kiritori/internal/youtube"
)

type fakeStore struct {
	created []store.NewClip
	views   []viewCall
	viewErr error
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
		"/c/missing": 404, "/static/watch.js": 200, "/static/range.js": 200, "/nope": 404,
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

// JS が無効でも数値の直接入力で作成でき、JS が要る部品は見えない。
func TestNewPageWithoutScript(t *testing.T) {
	h, _ := newTestServer(t, fakeResolver{})
	bad := url.Values{"url": {"https://youtu.be/dQw4w9WgXcQ"}, "start": {"40"}, "end": {"10"}, "title": {"ほげ"}}

	for name, body := range map[string]string{
		"new":        get(h, "/new").Body.String(),
		"error page": post(h, bad).Body.String(),
	} {
		t.Run(name, func(t *testing.T) {
			els := elements(body)

			for _, id := range []string{"start", "end"} {
				e := byID(t, els, id)
				if e.tag != "input" || e.attrs["type"] != "number" || e.attrs["name"] != id || e.hidden {
					t.Errorf("#%s should be a visible number input: %v hidden=%v", id, e.attrs, e.hidden)
				}
			}

			sliders := find(els, func(e *element) bool { return e.tag == "input" && e.attrs["type"] == "range" })
			if len(sliders) != 2 {
				t.Fatalf("range inputs = %d, want 2", len(sliders))
			}
			labels := map[string]bool{}
			for _, e := range sliders {
				labels[e.attrs["aria-label"]] = true
				if _, named := e.attrs["name"]; named || e.attrs["step"] != "1" || !e.hidden {
					t.Errorf("slider should be hidden, step=1, without name: %v hidden=%v", e.attrs, e.hidden)
				}
			}
			if !labels["開始"] || !labels["終了"] {
				t.Errorf("slider aria-labels = %v, want 開始 and 終了", labels)
			}

			buttons := find(els, func(e *element) bool { return e.tag == "button" })
			for _, label := range []string{"5秒戻す", "再生 / 一時停止", "5秒進む",
				"再生位置を開始にする", "再生位置を終了にする", "この範囲をプレビュー"} {
				var n int
				for _, b := range buttons {
					if strings.Contains(b.text, label) {
						n++
						if !b.hidden || b.attrs["type"] != "button" {
							t.Errorf("button %q should be hidden and type=button: %v hidden=%v", label, b.attrs, b.hidden)
						}
					}
				}
				if n != 1 {
					t.Errorf("buttons %q = %d, want 1", label, n)
				}
			}
			for _, id := range []string{"set-start", "set-end", "preview"} {
				byID(t, els, id)
			}

			var submit []*element
			for _, b := range buttons {
				// type を省略した button は submit になる
				if typ := b.attrs["type"]; !b.inHeader && (typ == "submit" || typ == "") {
					submit = append(submit, b)
				}
				if strings.Contains(b.text, "読み込む") {
					t.Error("the video loads automatically; no 読み込む button")
				}
			}
			if len(submit) != 1 || strings.TrimSpace(submit[0].text) != "クリップを作成してリンクを発行" || submit[0].hidden {
				t.Errorf("submit button should read クリップを作成してリンクを発行")
			}

			// range.js は new.js より先に読み込む
			r, n := strings.Index(body, `src="/static/range.js"`), strings.Index(body, `src="/static/new.js"`)
			if r < 0 || n < 0 || r > n {
				t.Errorf("range.js (at %d) must be loaded before new.js (at %d)", r, n)
			}
		})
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
