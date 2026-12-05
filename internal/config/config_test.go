package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoadDefaults(t *testing.T) {
	c, err := Load(env(map[string]string{"GITLAB_URL": "https://gitlab.example.com/", "GITLAB_TOKEN": " tok "}))
	if err != nil {
		t.Fatal(err)
	}
	if c.GitLabURL.String() != "https://gitlab.example.com" || c.GitLabToken != "tok" || c.ListenAddr != ":8080" ||
		c.GroupFanoutLimit != 50 || c.CacheTTL != 10*time.Second || c.DefaultScope != nil {
		t.Errorf("unexpected defaults: %+v", c)
	}
}

func TestLoadErrorsAreCollected(t *testing.T) {
	_, err := Load(env(map[string]string{"GITLAB_URL": "ftp://x", "TLS_CERT_FILE": "a", "GROUP_FANOUT_LIMIT": "0", "DEFAULT_SCOPE": "team:x"}))
	if err == nil {
		t.Fatal("expected errors")
	}
	for _, want := range []string{"GITLAB_URL", "GITLAB_TOKEN", "TLS_CERT_FILE and TLS_KEY_FILE", "GROUP_FANOUT_LIMIT", "DEFAULT_SCOPE"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in %v", want, err)
		}
	}
}

func TestTokenFile(t *testing.T) {
	f := filepath.Join(t.TempDir(), "token")
	os.WriteFile(f, []byte("from-file\n"), 0o600)
	c, err := Load(env(map[string]string{"GITLAB_URL": "https://g", "GITLAB_TOKEN_FILE": f, "GITLAB_TOKEN": "ignored"}))
	if err != nil || c.GitLabToken != "from-file" {
		t.Fatalf("token=%q err=%v", c.GitLabToken, err)
	}
}

func TestParseScope(t *testing.T) {
	s, err := ParseScope("project:platform/infra/terraform")
	if err != nil || s.Kind != "project" || s.Path != "platform/infra/terraform" {
		t.Fatalf("%+v %v", s, err)
	}
	for _, bad := range []string{"platform", "user:x", "group:", "group:/x", "group:a/../b", "group:a b", "group:a?b"} {
		if _, err := ParseScope(bad); err == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
}

func TestProxyAndBlockSettings(t *testing.T) {
	base := map[string]string{"GITLAB_URL": "https://g.example.com", "GITLAB_TOKEN": "t",
		"TRUSTED_PROXIES": "10.1.0.5, 10.2.0.0/16,::1", "BLOCKLIST_FILE": "/etc/gitlab-dashboard/block.lst", "WHITELIST_FILE": "/etc/gitlab-dashboard/whitelist.lst"}
	c, err := Load(env(base))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.TrustedProxies) != 3 || c.TrustedProxies[0].String() != "10.1.0.5/32" || c.TrustedProxies[1].String() != "10.2.0.0/16" ||
		c.BlocklistFile != "/etc/gitlab-dashboard/block.lst" || c.WhitelistFile != "/etc/gitlab-dashboard/whitelist.lst" {
		t.Errorf("parsed: %+v", c)
	}
	if c.WhitelistSyncInterval != 15*time.Second {
		t.Errorf("default interval: %v", c.WhitelistSyncInterval)
	}
	base["WHITELIST_SYNC_INTERVAL"] = "2m"
	if c, err := Load(env(base)); err != nil || c.WhitelistSyncInterval != 2*time.Minute {
		t.Errorf("interval: %v %v", c, err)
	}
	base["TRUSTED_PROXIES"], base["BLOCKLIST_FILE"], base["WHITELIST_SYNC_INTERVAL"] = "haproxy.local", "block.lst", "1s"
	_, err = Load(env(base))
	if err == nil || !strings.Contains(err.Error(), "TRUSTED_PROXIES") || !strings.Contains(err.Error(), "BLOCKLIST_FILE must be an absolute path") ||
		!strings.Contains(err.Error(), "WHITELIST_SYNC_INTERVAL must be between 5s and 1h") {
		t.Errorf("errors: %v", err)
	}
}

func TestLimits(t *testing.T) {
	base := map[string]string{"GITLAB_URL": "https://g.example.com", "GITLAB_TOKEN": "t"}
	c, err := Load(env(base))
	if err != nil || c.MaxTabs != 3 || c.MaxReloads != 15 || fmt.Sprint(c.BlockDurations) != "[1h0m0s 6h0m0s 24h0m0s]" {
		t.Fatalf("defaults: %+v %v", c, err)
	}
	base["MAX_TABS"], base["MAX_RELOADS"], base["BLOCK_DURATIONS"] = "5", "40", "30m, 2h"
	if c, err = Load(env(base)); err != nil || c.MaxTabs != 5 || c.MaxReloads != 40 || fmt.Sprint(c.BlockDurations) != "[30m0s 2h0m0s]" {
		t.Errorf("set: %+v %v", c, err)
	}
	for _, bad := range []string{"1h,soon", "30s", "1000h", "1h,,2h"} {
		base["MAX_TABS"], base["MAX_RELOADS"], base["BLOCK_DURATIONS"] = "0", "x", bad
		c, err = Load(env(base))
		if err == nil || !strings.Contains(err.Error(), "MAX_TABS must be") || !strings.Contains(err.Error(), "MAX_RELOADS must be") ||
			!strings.Contains(err.Error(), "BLOCK_DURATIONS must be") || strings.Count(err.Error(), "BLOCK_DURATIONS") != 1 {
			t.Errorf("%q: %v", bad, err)
		}
		if c.MaxTabs != 3 || c.MaxReloads != 15 || len(c.BlockDurations) != 3 {
			t.Errorf("%q: falls back to the defaults: %+v", bad, c)
		}
	}
	base["MAX_TABS"], base["MAX_RELOADS"], base["BLOCK_DURATIONS"] = "", "", strings.Repeat("1h,", 11)+"1h"
	if c, err = Load(env(base)); err == nil || len(c.BlockDurations) != 10 {
		t.Errorf("too many: %d %v", len(c.BlockDurations), err)
	}
}
