package server

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

const (
	errNameChars  = "表示名に使えない文字が含まれています。"
	errNameHash   = "表示名に「#」は使えません。"
	errNameLength = "表示名は1〜20文字で入力してください。"
)

func TestCheckDisplayName(t *testing.T) {
	tests := []struct {
		label, name, want string
	}{
		{"1 rune", "あ", ""},
		{"20 runes", strings.Repeat("あ", 20), ""},
		{"20 emoji", strings.Repeat("🎉", 20), ""},
		{"japanese", "山田たろうタロウ", ""},
		{"alphanumerics and symbols", `Taro_123-!?@<&>"'`, ""},
		{"single emoji", "🎉", ""},
		{"inner space", "Taro Yamada", ""},
		{"empty", "", errNameLength},
		{"21 runes", strings.Repeat("あ", 21), errNameLength},
		{"newline", "た\nろう", errNameChars},
		{"carriage return", "た\rろう", errNameChars},
		{"tab", "た\tろう", errNameChars},
		{"NUL", "た\x00ろう", errNameChars},
		{"zero width space", "た\u200bろう", errNameChars},
		{"zero width joiner sequence", "👨\u200d👩\u200d👧", errNameChars},
		{"byte order mark", "た\ufeffろう", errNameChars},
		{"right-to-left override", "た\u202eろう", errNameChars},
		{"inner ideographic space", "山田\u3000太郎", errNameChars},
		{"hangul filler", "\u3164", errNameChars},
		{"braille blank", "\u2800", errNameChars},
		{"inner braille blank", "た\u2800ろう", errNameChars},
		{"only variation selector", "\ufe0f", errNameChars},
		{"only supplementary variation selector", "\U000e0100", errNameChars},
		{"only combining mark", "\u0301", errNameChars},
		{"only combining marks and space", "\u0301 \u0301", errNameChars},
		{"emoji with variation selector", "\u2764\ufe0f", ""},
		{"kanji with variation selector", "葛\U000e0100城", ""},
		{"letter with combining mark", "e\u0301", ""},
		{"invalid UTF-8", "た\xffろう", errNameChars},
		{"half-width hash", "たろう#a3f9k2", errNameHash},
		{"full-width hash", "たろう＃1", errNameHash},
		// 判定の順: 使えない文字 → # → 長さ
		{"bad char before hash", "#\u200b", errNameChars},
		{"hash before length", strings.Repeat("#", 21), errNameHash},
	}
	for _, tt := range tests {
		t.Run(tt.label, func(t *testing.T) {
			if got := checkDisplayName(tt.name); got != tt.want {
				t.Errorf("checkDisplayName(%q) = %q, want %q", tt.name, got, tt.want)
			}
		})
	}
}

// shownName is how a name and its tag appear on a page.
func shownName(name string) string {
	return `<bdi>` + name + `</bdi><span class="user-tag">#` + fakeTag + `</span>`
}

var (
	nameInput = regexp.MustCompile(`<input\b[^>]*\bname="name"[^>]*>`)
	valueAttr = regexp.MustCompile(`\bvalue="([^"]*)"`)
)

// inputValue returns the unescaped value of the display name field.
func inputValue(t *testing.T, body string) string {
	t.Helper()
	tag := nameInput.FindString(body)
	if tag == "" {
		t.Fatal(`no <input name="name">`)
	}
	m := valueAttr.FindStringSubmatch(tag)
	if m == nil {
		return ""
	}
	return html.UnescapeString(m[1])
}

func postBody(h http.Handler, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "/settings/name", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func postName(h http.Handler, name string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	return postBody(h, url.Values{"name": {name}}.Encode(), cookies...)
}

func TestNameForm(t *testing.T) {
	h, _, _, _ := newAuthServer(t)
	sc := login(t, h)

	rec := request(h, "GET", "/settings/name", sc)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /settings/name = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{shownName("ユーザー"), `action="/settings/name"`, "本名は避けてください", "変更できません"} {
		if !strings.Contains(body, want) {
			t.Errorf("name page missing %q", want)
		}
	}
	if got := inputValue(t, body); got != "ユーザー" {
		t.Errorf("input value = %q, want the current name", got)
	}
	// ブラウザは maxlength を UTF-16 単位で数えるので付けない。長さはサーバーが見る
	if tag := nameInput.FindString(body); strings.Contains(tag, "maxlength") {
		t.Errorf("name input must not have maxlength: %s", tag)
	}
	if css := get(h, "/static/style.css").Body.String(); !strings.Contains(css, ".user-tag") {
		t.Error("style.css has no .user-tag rule")
	}
}

func TestUpdateName(t *testing.T) {
	h, _, _, ss := newAuthServer(t)
	sc := login(t, h)

	tests := []struct{ input, saved string }{
		{"たろう", "たろう"},
		{" \u3000 はなこ \r\n", "はなこ"},
		{"  " + strings.Repeat("あ", 20) + "  ", strings.Repeat("あ", 20)},
		{"Taro Yamada", "Taro Yamada"},
		{strings.Repeat("🎉", 20), strings.Repeat("🎉", 20)}, // UTF-16 では 40 単位
		{strings.Repeat("𠮷", 20), strings.Repeat("𠮷", 20)},
		{"ユーザー", "ユーザー"}, // ほかの人の名前と同じでもよい
	}
	for i, tt := range tests {
		rec := postName(h, tt.input, sc)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/settings/name" {
			t.Fatalf("POST %q = %d %q, want 303 /settings/name", tt.input, rec.Code, rec.Header().Get("Location"))
		}
		if len(ss.updates) != i+1 || ss.updates[i] != tt.saved {
			t.Fatalf("POST %q: saved = %q, want last %q", tt.input, ss.updates, tt.saved)
		}
		body := request(h, "GET", "/settings/name", sc).Body.String()
		if !strings.Contains(body, shownName(tt.saved)) || inputValue(t, body) != tt.saved {
			t.Errorf("page after saving %q does not show it with the tag", tt.saved)
		}
	}
}

func TestUpdateNameSurvivesRelogin(t *testing.T) {
	h, _, _, _ := newAuthServer(t)
	sc := login(t, h)
	if rec := postName(h, "たろう", sc); rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d", rec.Code)
	}
	request(h, "POST", "/logout", sc)

	body := request(h, "GET", "/settings/name", login(t, h)).Body.String()
	if !strings.Contains(body, shownName("たろう")) {
		t.Error("name or tag lost after logging in again")
	}
}

func TestUpdateNameCannotChangeTag(t *testing.T) {
	h, _, _, ss := newAuthServer(t)
	sc := login(t, h)
	postBody(h, url.Values{"name": {"たろう"}, "tag": {"zzzzzz"}}.Encode(), sc)

	if got := ss.profiles["user-g-sub"].Tag; got != fakeTag {
		t.Fatalf("tag = %q, want %q", got, fakeTag)
	}
	if body := request(h, "GET", "/settings/name", sc).Body.String(); !strings.Contains(body, shownName("たろう")) {
		t.Error("page should show the new name with the original tag")
	}
}

func TestUpdateNameRejected(t *testing.T) {
	tests := []struct {
		label, name, msg string
		kept             bool // 入力欄に残る値を比べる
	}{
		{"empty", "", errNameLength, true},
		{"only spaces", " \u3000 ", errNameLength, false},
		{"too long", strings.Repeat("あ", 21), errNameLength, true},
		{"newline", "た\nろう", errNameChars, true},
		{"zero width space", "た\u200bろう", errNameChars, true},
		{"right-to-left override", "た\u202eろう", errNameChars, true},
		{"NUL", "た\x00ろう", errNameChars, false},
		{"invalid UTF-8", "た\xffろう", errNameChars, false},
		{"hash", "たろう#a3f9k2", errNameHash, true},
		{"full-width hash", "たろう＃1", errNameHash, true},
		{"markup with hash", `"><b>#`, errNameHash, true},
	}
	for _, tt := range tests {
		t.Run(tt.label, func(t *testing.T) {
			h, _, _, ss := newAuthServer(t)
			sc := login(t, h)

			rec := postName(h, tt.name, sc)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", rec.Code)
			}
			body := rec.Body.String()
			if !strings.Contains(html.UnescapeString(body), tt.msg) {
				t.Errorf("missing error message %q", tt.msg)
			}
			if tt.kept {
				if got := inputValue(t, body); got != tt.name {
					t.Errorf("input value = %q, want %q", got, tt.name)
				}
			}
			if !strings.Contains(body, shownName("ユーザー")) {
				t.Error("current name on the page must stay the saved one")
			}
			if len(ss.updates) != 0 || ss.profiles["user-g-sub"].DisplayName != "ユーザー" {
				t.Errorf("name must not be saved: %q", ss.updates)
			}
		})
	}
}

func TestUpdateNameBadRequest(t *testing.T) {
	for label, body := range map[string]string{
		"no name field": "",
		"broken escape": "name=%zz",
		// name は正しい値。本文全体の上限だけを超える
		"too large": url.Values{"name": {"たろう"}, "pad": {strings.Repeat("a", maxFormBytes)}}.Encode(),
	} {
		t.Run(label, func(t *testing.T) {
			h, _, _, ss := newAuthServer(t)
			sc := login(t, h)
			if rec := postBody(h, body, sc); rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", rec.Code)
			}
			if len(ss.updates) != 0 {
				t.Error("name must not be saved")
			}
		})
	}
}

func TestNameIsEscaped(t *testing.T) {
	const name = "<b>x</b>"
	h, _, _, _ := newAuthServer(t)
	sc := login(t, h)
	if rec := postName(h, name, sc); rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rec.Code)
	}
	body := request(h, "GET", "/settings/name", sc).Body.String()
	if strings.Contains(body, name) {
		t.Error("display name is not escaped")
	}
	if !strings.Contains(body, shownName("&lt;b&gt;x&lt;/b&gt;")) || inputValue(t, body) != name {
		t.Error("escaped display name should be shown with the tag")
	}
}

func TestNameRequiresLogin(t *testing.T) {
	stale := &http.Cookie{Name: "kiritori_session", Value: "expired-token"}
	for label, cookies := range map[string][]*http.Cookie{"anonymous": nil, "expired session": {stale}} {
		t.Run(label, func(t *testing.T) {
			h, _, _, ss := newAuthServer(t)
			for method, rec := range map[string]*httptest.ResponseRecorder{
				"GET":  request(h, "GET", "/settings/name", cookies...),
				"POST": postName(h, "たろう", cookies...),
			} {
				if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
					t.Errorf("%s = %d %q, want 303 /login", method, rec.Code, rec.Header().Get("Location"))
				}
			}
			if len(ss.updates) != 0 {
				t.Error("name must not be saved")
			}
		})
	}
}

func TestNameLoginDisabled(t *testing.T) {
	h, _ := newTestServer(t, fakeResolver{})
	if got := get(h, "/settings/name").Code; got != http.StatusNotFound {
		t.Errorf("GET /settings/name = %d, want 404", got)
	}
	if got := postName(h, "たろう").Code; got != http.StatusNotFound {
		t.Errorf("POST /settings/name = %d, want 404", got)
	}
}
