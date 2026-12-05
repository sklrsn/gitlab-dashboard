package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"gitlab-dashboard/internal/config"
	"gitlab-dashboard/internal/visitors"
)

func TestClientIPTrustsOnlyConfiguredProxies(t *testing.T) {
	proxy := netip.MustParsePrefix("10.1.0.5/32")
	s := &Server{cfg: &config.Config{TrustedProxies: []netip.Prefix{proxy, netip.MustParsePrefix("10.2.0.0/16")}}}
	for _, c := range []struct {
		remote, xff, want string
	}{
		{"10.20.4.17:5555", "", "10.20.4.17"},
		{"10.20.4.17:5555", "1.2.3.4", "10.20.4.17"},           // not a proxy: the header is ignored
		{"10.1.0.5:443", "10.20.4.17", "10.20.4.17"},           // HAProxy forwards for the visitor
		{"10.1.0.5:443", "6.6.6.6, 10.20.4.17", "10.20.4.17"},  // a forged first hop is ignored
		{"10.1.0.5:443", "10.20.4.17, 10.2.3.4", "10.20.4.17"}, // through two trusted proxies
		{"10.1.0.5:443", "", "10.1.0.5"},
		{"[::ffff:10.20.4.17]:80", "", "10.20.4.17"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := s.clientIP(r); got != c.want {
			t.Errorf("%s via %q: got %s want %s", c.remote, c.xff, got, c.want)
		}
	}
}

func TestVisitorsEndpoint(t *testing.T) {
	ts := newTestServer(t)
	do := func(path, tab string) {
		req, _ := http.NewRequest("GET", ts.URL+path, nil)
		req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0")
		if tab != "" {
			req.Header.Set("X-Dashboard-Tab", tab)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	do("/", "")
	do("/api/config", "tab-1")
	do("/api/config", "tab-2")
	do("/assets/app.js", "tab-1") // static files don't count
	do("/api/config", "bad tab!") // an invalid tab ID is ignored
	resp, body := get(t, ts, "/api/visitors?window=1h")
	if resp.StatusCode != 200 {
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}
	var rep visitors.Report
	if err := json.Unmarshal([]byte(body), &rep); err != nil {
		t.Fatal(err)
	}
	if rep.Addresses != 1 || len(rep.Visitors) != 1 {
		t.Fatalf("report: %+v", rep)
	}
	v := rep.Visitors[0]
	// 4 counted requests plus this one; 2 tabs are allowed. The latest
	// User-Agent wins: this request's.
	if !v.You || v.Address != "127.0.0.1" || v.Reloads != 1 || v.Tabs != 2 || v.Heavy || v.Requests != 5 || v.Browser != "Go-http-client" {
		t.Errorf("visitor: %+v", v)
	}
	if rep.MaxTabs != 3 || rep.MaxReloads != 15 || rep.MaxReqPerMin != 45 {
		t.Errorf("default limits: %+v", rep)
	}
	if r, _ := get(t, ts, "/api/visitors?window=nope"); r.StatusCode != 400 {
		t.Errorf("bad window: %d", r.StatusCode)
	}
}

func TestBlocklistFileRestoredAndFiltered(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "block.lst")
	never := filepath.Join(dir, "whitelist.lst")
	until := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	os.WriteFile(path, []byte("# 10.0.0.5 blocked until "+until+"\n# 10.1.0.5 blocked until "+until+"\n# 10.20.0.1 blocked until "+until+"\n10.0.0.5\n10.1.0.5\n10.20.0.1\n"), 0o644)
	os.WriteFile(never, []byte("10.20.0.0/24\n"), 0o644)
	cfg := &config.Config{BlocklistFile: path, WhitelistFile: never, TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.1.0.5/32")}}
	s, err := New(cfg, nil, fstest.MapFS{"index.html": {Data: []byte("x")}}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.RunBlocklist(ctx, time.Hour); close(done) }()
	deadline := time.Now().Add(2 * time.Second)
	var b []byte
	for time.Now().Before(deadline) {
		b, _ = os.ReadFile(path)
		if strings.Contains(string(b), "Written by gitlab-dashboard") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	// The restart kept 10.0.0.5 blocked; the trusted proxy and the never-block address are dropped.
	if !strings.HasSuffix(string(b), "\n10.0.0.5\n") || strings.Contains(string(b), "\n10.1.0.5\n") || strings.Contains(string(b), "\n10.20.0.1\n") {
		t.Errorf("file:\n%s", b)
	}
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	resp, body := get(t, ts, "/api/abusers")
	var list []visitors.AbuserView
	json.Unmarshal([]byte(body), &list)
	if resp.StatusCode != 200 || len(list) != 1 || list[0].Address != "10.0.0.5" || !list[0].Blocked {
		t.Errorf("banner list: %d %s", resp.StatusCode, body)
	}
}

func TestBlocklistOffWithoutFile(t *testing.T) {
	s, _ := New(&config.Config{}, nil, fstest.MapFS{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	done := make(chan struct{})
	go func() { s.RunBlocklist(context.Background(), time.Millisecond); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("RunBlocklist should return at once when BLOCKLIST_FILE is unset")
	}
}

func TestNewAbuserWrittenAtOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "block.lst")
	cfg := &config.Config{BlocklistFile: path, MaxTabs: 3, MaxReloads: 4, BlockDurations: []time.Duration{2 * time.Hour}}
	s, err := New(cfg, nil, fstest.MapFS{"index.html": {Data: []byte("x")}}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.RunBlocklist(ctx, time.Hour) // the interval alone would never get there
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	start := time.Now()
	for range 5 { // a reload burst, over the configured 4
		resp, err := http.Get(ts.URL + "/")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if b, _ := os.ReadFile(path); strings.Contains(string(b), "\n127.0.0.1\n") {
			got, _ := visitors.ReadBlockFile(path, 0)
			if len(got) != 1 || got[0].Until.Before(start.Add(2*time.Hour-time.Second)) || got[0].Until.After(time.Now().Add(2*time.Hour)) {
				t.Errorf("blocked for the configured 2 hours: %+v", got)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	b, _ := os.ReadFile(path)
	t.Errorf("new abuser not written at once:\n%s", b)
}
