package server

import (
	"bytes"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"
)

const viewUA = "kiritori-test-agent/1.0"

func postView(h http.Handler, id, remote, xff string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "/c/"+id+"/view", nil)
	req.RemoteAddr = remote
	req.Header.Set("User-Agent", viewUA)
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
		req.Header.Set("CF-Connecting-IP", xff)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return &buf
}

func TestRecordViewHandler(t *testing.T) {
	h, fs := newTestServer(t, fakeResolver{})
	before := time.Now()
	// 数えたか重複かは store が判断し、どちらも 204
	for range 2 {
		rec := postView(h, "abc1234567", "198.51.100.1:5000", "")
		if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
			t.Fatalf("POST view = %d %q, want 204 with no body", rec.Code, rec.Body.String())
		}
	}
	if len(fs.views) != 2 {
		t.Fatalf("RecordView calls = %d, want 2", len(fs.views))
	}
	got := fs.views[0]
	if got.clipID != "abc1234567" || got.ip != netip.MustParseAddr("198.51.100.1") || got.ua != viewUA {
		t.Fatalf("RecordView args = %+v", got)
	}
	if got.at.Before(before) || got.at.After(time.Now()) {
		t.Fatalf("at = %v, want now", got.at)
	}
}

func TestRecordViewHandlerClientIP(t *testing.T) {
	const fake, real = "192.0.2.66", "203.0.113.9"
	tests := []struct {
		name, trusted, remote, xff, want string
	}{
		{"no config", "", "10.0.0.1:5000", fake, "10.0.0.1"},
		{"untrusted peer", "10.0.0.0/8", "198.51.100.1:5000", fake, "198.51.100.1"},
		{"trusted peer", "10.0.0.0/8", "10.0.0.1:5000", fake + ", " + real, real},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			trusted, err := ParseTrustedProxies(tt.trusted)
			if err != nil {
				t.Fatal(err)
			}
			fs := &fakeStore{}
			h, err := New(Deps{Store: fs, Resolver: fakeResolver{}, TrustedProxies: trusted})
			if err != nil {
				t.Fatal(err)
			}
			if code := postView(h, "abc1234567", tt.remote, tt.xff).Code; code != http.StatusNoContent {
				t.Fatalf("status = %d", code)
			}
			if len(fs.views) != 1 || fs.views[0].ip != netip.MustParseAddr(tt.want) {
				t.Fatalf("RecordView calls = %+v, want ip %s", fs.views, tt.want)
			}
		})
	}
}

func TestRecordViewHandlerErrors(t *testing.T) {
	const ip = "198.51.100.1"
	for _, tt := range []struct {
		name, id string
		err      error
		want     int
	}{
		{"missing clip", "missing", nil, http.StatusNotFound},
		{"store failure", "abc1234567", errors.New("db down"), http.StatusInternalServerError},
	} {
		t.Run(tt.name, func(t *testing.T) {
			logs := captureLog(t)
			h, fs := newTestServer(t, fakeResolver{})
			fs.viewErr = tt.err
			rec := postView(h, tt.id, ip+":5000", "")
			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d", rec.Code, tt.want)
			}
			// 実 IP・UA はログにもエラーメッセージにも出さない
			for _, out := range []string{logs.String(), rec.Body.String()} {
				if strings.Contains(out, ip) || strings.Contains(out, viewUA) {
					t.Errorf("IP or UA leaked: %q", out)
				}
			}
			if tt.err != nil && !strings.Contains(logs.String(), "db down") {
				t.Errorf("store failure is not logged: %q", logs.String())
			}
		})
	}
}

func TestPageViewIsNotCounted(t *testing.T) {
	h, fs := newTestServer(t, fakeResolver{})
	get(h, "/c/abc1234567")
	get(h, "/c/abc1234567/view")
	request(h, "HEAD", "/c/abc1234567")
	if len(fs.views) != 0 {
		t.Fatalf("RecordView calls = %d, want 0", len(fs.views))
	}
}

// 作成者本人を含め、ログイン中でも同じように数える
func TestRecordViewLoggedIn(t *testing.T) {
	h, fs, _, _ := newAuthServer(t)
	sc := login(t, h)
	if code := postView(h, "abc1234567", "198.51.100.1:5000", "", sc).Code; code != http.StatusNoContent {
		t.Fatalf("status = %d", code)
	}
	if len(fs.views) != 1 {
		t.Fatalf("RecordView calls = %d, want 1", len(fs.views))
	}
}

func TestClipPageHasClipID(t *testing.T) {
	h, _ := newTestServer(t, fakeResolver{})
	if body := get(h, "/c/abc1234567").Body.String(); !strings.Contains(body, `data-clip-id="abc1234567"`) {
		t.Error(`clip page missing data-clip-id="abc1234567"`)
	}
}
