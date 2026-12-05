package config

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Scope struct {
	Kind string `json:"kind"` // "group" or "project"
	Path string `json:"path"`
}

type Config struct {
	GitLabURL        *url.URL
	GitLabToken      string
	GitLabCAFile     string
	ListenAddr       string
	TLSCertFile      string
	TLSKeyFile       string
	LogoFile         string
	DefaultScope     *Scope
	GroupFanoutLimit int
	CacheTTL         time.Duration
	RequestTimeout   time.Duration
	// TrustedProxies may set X-Forwarded-For: requests from them are credited
	// to the address they forward for (e.g. HAProxy with option forwardfor).
	TrustedProxies []netip.Prefix
	// BlocklistFile, when set, is kept up to date with the addresses to block
	// (for HAProxy). WhitelistFile lists addresses never to block.
	BlocklistFile string
	WhitelistFile string
	// WhitelistSyncInterval is how often the whitelist is re-read and the
	// block list refreshed for whitelist edits and expired blocks. New
	// abusers are written at once.
	WhitelistSyncInterval time.Duration
	// MaxTabs and MaxReloads: open tabs, and page loads in 5 minutes, allowed
	// per address. BlockDurations: how long the 1st, 2nd, ... block lasts
	// (the last one repeats).
	MaxTabs        int
	MaxReloads     int
	BlockDurations []time.Duration
}

func Load(getenv func(string) string) (*Config, error) {
	var errs []error
	c := &Config{
		GitLabCAFile: getenv("GITLAB_CA_FILE"),
		ListenAddr:   orDefault(getenv("LISTEN_ADDR"), ":8080"),
		TLSCertFile:  getenv("TLS_CERT_FILE"),
		TLSKeyFile:   getenv("TLS_KEY_FILE"),
		LogoFile:     getenv("LOGO_FILE"),

		BlocklistFile: getenv("BLOCKLIST_FILE"),
		WhitelistFile: getenv("WHITELIST_FILE"),
	}

	raw := strings.TrimRight(getenv("GITLAB_URL"), "/")
	if raw == "" {
		errs = append(errs, errors.New("GITLAB_URL is required"))
	} else if u, err := url.Parse(raw); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		errs = append(errs, fmt.Errorf("GITLAB_URL %q must be an http(s) URL", raw))
	} else {
		c.GitLabURL = u
	}

	token, err := secret(getenv, "GITLAB_TOKEN")
	if err != nil {
		errs = append(errs, err)
	} else if token == "" {
		errs = append(errs, errors.New("GITLAB_TOKEN or GITLAB_TOKEN_FILE is required"))
	}
	c.GitLabToken = token

	for name, p := range map[string]string{"BLOCKLIST_FILE": c.BlocklistFile, "WHITELIST_FILE": c.WhitelistFile} {
		if p != "" && !strings.HasPrefix(p, "/") {
			errs = append(errs, fmt.Errorf("%s must be an absolute path", name))
		}
	}

	if (c.TLSCertFile == "") != (c.TLSKeyFile == "") {
		errs = append(errs, errors.New("TLS_CERT_FILE and TLS_KEY_FILE must be set together"))
	}

	if s := getenv("DEFAULT_SCOPE"); s != "" {
		scope, err := ParseScope(s)
		if err != nil {
			errs = append(errs, fmt.Errorf("DEFAULT_SCOPE: %w", err))
		}
		c.DefaultScope = scope
	}

	c.GroupFanoutLimit = intEnv(getenv, "GROUP_FANOUT_LIMIT", 50, 1, 200, &errs)
	c.MaxTabs = intEnv(getenv, "MAX_TABS", 3, 1, 100, &errs)
	c.MaxReloads = intEnv(getenv, "MAX_RELOADS", 15, 1, 1000, &errs)
	c.BlockDurations = durListEnv(getenv, "BLOCK_DURATIONS", "1h,6h,24h", &errs)
	c.CacheTTL = durEnv(getenv, "CACHE_TTL", 10*time.Second, &errs)
	c.RequestTimeout = durEnv(getenv, "GITLAB_TIMEOUT", 20*time.Second, &errs)
	c.WhitelistSyncInterval = durEnv(getenv, "WHITELIST_SYNC_INTERVAL", 15*time.Second, &errs)
	if c.WhitelistSyncInterval < 5*time.Second || c.WhitelistSyncInterval > time.Hour {
		errs = append(errs, errors.New("WHITELIST_SYNC_INTERVAL must be between 5s and 1h"))
		c.WhitelistSyncInterval = 15 * time.Second
	}

	for _, f := range strings.FieldsFunc(getenv("TRUSTED_PROXIES"), func(r rune) bool { return r == ',' || r == ' ' }) {
		p, err := ParsePrefix(f)
		if err != nil {
			errs = append(errs, fmt.Errorf("TRUSTED_PROXIES: %q is not an IP address or CIDR range", f))
			continue
		}
		c.TrustedProxies = append(c.TrustedProxies, p)
	}

	return c, errors.Join(errs...)
}

// ParsePrefix accepts an IP address (as a one-address range) or a CIDR range.
func ParsePrefix(s string) (netip.Prefix, error) {
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		return p.Masked(), err
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, err
	}
	a = a.Unmap()
	return netip.PrefixFrom(a, a.BitLen()), nil
}

// ParseScope accepts "group:path/to/group" or "project:path/to/project".
func ParseScope(s string) (*Scope, error) {
	kind, path, ok := strings.Cut(s, ":")
	if !ok || (kind != "group" && kind != "project") || !ValidPath(path) {
		return nil, fmt.Errorf("%q must look like group:<path> or project:<path>", s)
	}
	return &Scope{Kind: kind, Path: path}, nil
}

// ValidPath checks a GitLab namespace/project full path.
func ValidPath(p string) bool {
	if p == "" || len(p) > 1024 || strings.HasPrefix(p, "/") || strings.HasSuffix(p, "/") || strings.Contains(p, "//") {
		return false
	}
	for _, r := range p {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '-', r == '_', r == '.', r == '/':
		default:
			return false
		}
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

func secret(getenv func(string) string, name string) (string, error) {
	if f := getenv(name + "_FILE"); f != "" {
		b, err := os.ReadFile(f)
		if err != nil {
			return "", fmt.Errorf("%s_FILE: %w", name, err)
		}
		return strings.TrimSpace(string(b)), nil
	}
	return strings.TrimSpace(getenv(name)), nil
}

func orDefault(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

// durListEnv reads a comma-separated list of durations, each 1m to 30 days.
func durListEnv(getenv func(string) string, name, def string, errs *[]error) []time.Duration {
	v := getenv(name)
	if v == "" {
		v = def
	}
	var out []time.Duration
	for _, f := range strings.Split(v, ",") {
		d, err := time.ParseDuration(strings.TrimSpace(f))
		if err != nil || d < time.Minute || d > 30*24*time.Hour {
			*errs = append(*errs, fmt.Errorf("%s must be durations from 1m to 720h, comma-separated, like 1h,6h,24h", name))
			return durListEnv(func(string) string { return "" }, name, def, errs)
		}
		out = append(out, d)
	}
	if len(out) > 10 {
		*errs = append(*errs, fmt.Errorf("%s has more than 10 durations", name))
		out = out[:10]
	}
	return out
}

func intEnv(getenv func(string) string, name string, def, min, max int, errs *[]error) int {
	v := getenv(name)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < min || n > max {
		*errs = append(*errs, fmt.Errorf("%s must be an integer between %d and %d", name, min, max))
		return def
	}
	return n
}

func durEnv(getenv func(string) string, name string, def time.Duration, errs *[]error) time.Duration {
	v := getenv(name)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < 0 {
		*errs = append(*errs, fmt.Errorf("%s must be a duration like 10s", name))
		return def
	}
	return d
}
