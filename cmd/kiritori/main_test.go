package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"kiritori/internal/store"
)

// TestMain lets the test binary act as the application, so that startup
// behaviour and environment variables can be tested in a child process.
func TestMain(m *testing.M) {
	if os.Getenv("KIRITORI_TEST_RUN_MAIN") == "1" {
		main()
		return
	}
	os.Exit(m.Run())
}

// tempDatabase creates an empty database and returns its URL. A separate one is
// used so that migrations here do not race with the store tests.
func tempDatabase(t *testing.T) string {
	t.Helper()
	base := os.Getenv("DATABASE_URL")
	if base == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("DATABASE_URL must be set in CI")
		}
		t.Skip("DATABASE_URL not set")
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme == "" {
		t.Fatal("DATABASE_URL must be a postgres:// URL")
	}
	b := make([]byte, 6)
	rand.Read(b)
	name := "kiritori_maintest_" + hex.EncodeToString(b)

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(ctx) })
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := conn.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)"); err != nil {
			t.Errorf("drop database: %v", err)
		}
	})
	u.Path = "/" + name
	return u.String()
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

type app struct {
	base   string
	logs   *syncBuffer
	exited chan struct{}
	err    error // valid after exited is closed
	stop   func()
}

func startApp(t *testing.T, dbURL string, env ...string) *app {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()

	cmd := exec.Command(os.Args[0])
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "KIRITORI_") && !strings.HasPrefix(kv, "GOOGLE_") && !strings.HasPrefix(kv, "DATABASE_URL=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "KIRITORI_TEST_RUN_MAIN=1", "DATABASE_URL="+dbURL, "KIRITORI_ADDR="+addr)
	cmd.Env = append(cmd.Env, env...)
	a := &app{base: "http://" + addr, logs: &syncBuffer{}, exited: make(chan struct{})}
	cmd.Stdout, cmd.Stderr = a.logs, a.logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		a.err = cmd.Wait()
		close(a.exited)
	}()
	a.stop = func() {
		cmd.Process.Kill()
		<-a.exited
	}
	t.Cleanup(a.stop)
	return a
}

func (a *app) waitReady(t *testing.T) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); {
		select {
		case <-a.exited:
			t.Fatalf("app exited: %v\n%s", a.err, a.logs)
		case <-time.After(50 * time.Millisecond):
		}
		res, err := http.Get(a.base + "/healthz")
		if err == nil {
			res.Body.Close()
			return
		}
	}
	t.Fatalf("app did not start\n%s", a.logs)
}

func TestInvalidTrustedProxiesStopsStartup(t *testing.T) {
	db := tempDatabase(t)
	for _, value := range []string{"not-a-cidr", "127.0.0.1", "127.0.0.1/32,10.0.0.0/99"} {
		t.Run(value, func(t *testing.T) {
			a := startApp(t, db, "KIRITORI_TRUSTED_PROXIES="+value)
			select {
			case <-a.exited:
			case <-time.After(20 * time.Second):
				t.Fatalf("app keeps running\n%s", a.logs)
			}
			if a.err == nil {
				t.Errorf("exit status 0, want an error\n%s", a.logs)
			}
			if strings.Contains(a.logs.String(), "listening on") {
				t.Errorf("app started listening\n%s", a.logs)
			}
		})
	}
}

// KIRITORI_TRUSTED_PROXIES が実際のサーバーに渡り、未設定ならヘッダを読まないこと。
// アプリの再起動をまたいでも同じ訪問者は数え直さない。
func TestViewsThroughRunningApp(t *testing.T) {
	db := tempDatabase(t)
	ctx := context.Background()
	const ua = "kiritori-e2e-agent/1.0"

	var clipID string
	var st *store.Store
	newClip := func() {
		c, err := st.CreateClip(ctx, store.NewClip{SourceID: "dQw4w9WgXcQ", Title: "t", StartSec: 0, EndSec: 10})
		if err != nil {
			t.Fatal(err)
		}
		clipID = c.ID
	}
	send := func(a *app, xff string) {
		t.Helper()
		req, err := http.NewRequest("POST", a.base+"/c/"+clipID+"/view", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("User-Agent", ua)
		req.Header.Set("X-Forwarded-For", xff)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusNoContent {
			t.Fatalf("status = %d\n%s", res.StatusCode, a.logs)
		}
	}
	wantCount := func(want int64) {
		t.Helper()
		c, err := st.GetClip(ctx, clipID)
		if err != nil {
			t.Fatal(err)
		}
		if c.ViewCount != want {
			t.Fatalf("view_count = %d, want %d", c.ViewCount, want)
		}
	}
	checkLogs := func(a *app) {
		t.Helper()
		for _, secret := range []string{"203.0.113.", ua} {
			if strings.Contains(a.logs.String(), secret) {
				t.Errorf("log contains %q\n%s", secret, a.logs)
			}
		}
	}

	untrusting := startApp(t, db)
	untrusting.waitReady(t)
	st, err := store.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)

	newClip()
	send(untrusting, "203.0.113.1")
	send(untrusting, "203.0.113.2")
	wantCount(1)
	untrusting.stop()
	restarted := startApp(t, db)
	restarted.waitReady(t)
	send(restarted, "203.0.113.3")
	wantCount(1) // 日付をまたいで実行した場合は 2 になる
	checkLogs(untrusting)
	checkLogs(restarted)
	restarted.stop()

	trusting := startApp(t, db, "KIRITORI_TRUSTED_PROXIES=127.0.0.1/32")
	trusting.waitReady(t)
	newClip()
	send(trusting, "203.0.113.1")
	send(trusting, "203.0.113.2")
	send(trusting, "203.0.113.99, 203.0.113.2") // 左側の値は使わない
	wantCount(2)
	checkLogs(trusting)
}
