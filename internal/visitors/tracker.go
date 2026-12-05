package visitors

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// Keep is how long an address is kept after it was last seen: the longest range.
	Keep = 30 * 24 * time.Hour
	// MaxAddresses caps the addresses kept in memory.
	MaxAddresses = 1000
	sweepEvery   = 5 * time.Minute
)

// Tracker records hits, spots abusers and builds the Visitors report.
type Tracker struct {
	store   Store
	abusers AbuserStore
	names   *Names
	started time.Time
	now     func() time.Time
	// GitLabCalls, when set, reports GitLab API calls in the last minute.
	GitLabCalls func() int
	// NeverBlock, when set, names addresses that must never be blocked
	// (trusted proxies, shared office or VPN addresses).
	NeverBlock func(ip string) bool
	// OnNewEpisode, when set, is told when an address turns abusive (again),
	// so the block list can be written at once rather than at the next tick.
	OnNewEpisode func()
	// Limits say when an address is heavy or abusive, and how long it's blocked.
	Limits Limits

	mu        sync.Mutex
	lastSweep time.Time
	watch     map[string]*watch
}

// watch follows how long an address has had too many tabs, or too many
// requests, without a break.
type watch struct{ tabsSince, busySince, seen time.Time }

// New makes a Tracker over store and abusers; lookup resolves addresses to
// host names (nil: no host names).
func New(store Store, abusers AbuserStore, lookup Lookup) *Tracker {
	t := &Tracker{store: store, abusers: abusers, now: time.Now, watch: map[string]*watch{}, Limits: DefaultLimits()}
	t.started = t.now()
	t.lastSweep = t.started
	if lookup != nil {
		t.names = NewNames(lookup)
	}
	return t
}

func (t *Tracker) Record(h Hit) {
	if h.At.IsZero() {
		h.At = t.now()
	}
	t.store.Record(h)
	if t.names != nil {
		t.names.Want(h.IP)
	}
	t.check(h.IP, h.At)
	t.mu.Lock()
	sweep := h.At.Sub(t.lastSweep) >= sweepEvery
	if sweep {
		t.lastSweep = h.At
		for ip, w := range t.watch {
			if h.At.Sub(w.seen) > Recent {
				delete(t.watch, ip)
			}
		}
	}
	t.mu.Unlock()
	if sweep {
		t.store.Expire(h.At.Add(-Keep))
		t.abusers.Expire(h.At.Add(-KeepAbusers))
		if t.names != nil {
			t.names.Expire(h.At)
		}
	}
}

// check notes ip as an abuser if it reloads more than MaxReloads times in
// Recent, or keeps more than MaxTabs tabs open, or more than MaxReqPerMin
// requests a minute going, for SustainFor.
func (t *Tracker) check(ip string, now time.Time) {
	e, ok := t.store.Entry(ip, now)
	if !ok {
		return
	}
	l := t.Limits
	tooManyTabs := e.RecentTabs > l.MaxTabs
	rpm := float64(e.RecentReqs) / Recent.Minutes()
	busy := rpm > float64(l.MaxReqPerMin())
	t.mu.Lock()
	w := t.watch[ip]
	if w == nil {
		w = &watch{}
		t.watch[ip] = w
	}
	w.seen = now
	w.tabsSince = since(tooManyTabs, w.tabsSince, now)
	w.busySince = since(busy, w.busySince, now)
	sustainedTabs := tooManyTabs && now.Sub(w.tabsSince) >= SustainFor
	sustainedBusy := busy && now.Sub(w.busySince) >= SustainFor
	t.mu.Unlock()

	var reason string
	switch {
	case e.RecentPages > l.MaxReloads:
		reason = fmt.Sprintf("%d reloads in 5 minutes", e.RecentPages)
	case sustainedTabs:
		reason = fmt.Sprintf("%d tabs open for %s+", e.RecentTabs, humanMin(SustainFor))
	case sustainedBusy:
		reason = fmt.Sprintf("%.0f requests a minute for %s+", rpm, humanMin(SustainFor))
	default:
		return
	}
	if t.abusers.Note(ip, now, e.RecentTabs, e.RecentPages, rpm, reason, l.Block) && t.OnNewEpisode != nil {
		t.OnNewEpisode()
	}
}

func since(on bool, from, now time.Time) time.Time {
	switch {
	case !on:
		return time.Time{}
	case from.IsZero():
		return now
	}
	return from
}

func humanMin(d time.Duration) string { return fmt.Sprintf("%d minutes", int(d.Minutes())) }

// Seed restores block list entries written before a restart, so their
// blocks run out when they would have.
func (t *Tracker) Seed(entries []BlockEntry) {
	now := t.now()
	for _, e := range entries {
		if e.Until.After(now) {
			t.abusers.Restore(e.IP, now, e.Until)
		}
	}
}

// Blocklist lists the addresses whose block hasn't run out, whitelisted ones left out.
func (t *Tracker) Blocklist() []BlockEntry {
	now := t.now()
	var out []BlockEntry
	for _, a := range t.abusers.List() {
		if now.Before(a.Until) && !t.never(a.IP) {
			out = append(out, BlockEntry{IP: a.IP, Until: a.Until})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].IP < out[j].IP })
	return out
}

func (t *Tracker) never(ip string) bool { return t.NeverBlock != nil && t.NeverBlock(ip) }

// AbuserView is an abuser as the page shows it.
type AbuserView struct {
	Address       string    `json:"address"`
	Host          string    `json:"host,omitempty"`
	Episodes      int       `json:"episodes"`
	PeakTabs      int       `json:"peakTabs"`
	PeakReloads   int       `json:"peakReloads"`
	PeakReqPerMin float64   `json:"peakReqPerMin"`
	First         time.Time `json:"first"`
	Last          time.Time `json:"last"`
	Reason        string    `json:"reason"`
	// Blocked: in the block list now. Never: abusive, but never blocked.
	// Neither: the block has run out.
	Blocked bool       `json:"blocked,omitempty"`
	Never   bool       `json:"never,omitempty"`
	Until   *time.Time `json:"until,omitempty"` // when the block runs out
	You     bool       `json:"you,omitempty"`
}

// Abusers lists abuser history, blocked ones first, then most recent.
func (t *Tracker) Abusers() []AbuserView {
	now := t.now()
	list := t.abusers.List()
	out := make([]AbuserView, 0, len(list))
	for _, a := range list {
		v := AbuserView{Address: a.IP, Episodes: a.Episodes, PeakTabs: a.PeakTabs, PeakReloads: a.PeakReloads, PeakReqPerMin: a.PeakReqPerMin,
			First: a.First, Last: a.Last, Reason: a.Reason, Never: t.never(a.IP)}
		if t.names != nil {
			v.Host = t.names.Name(a.IP)
		}
		if until := a.Until; !v.Never && now.Before(until) {
			v.Blocked, v.Until = true, &until
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Blocked != b.Blocked {
			return a.Blocked
		}
		return a.Last.After(b.Last)
	})
	return out
}

type Report struct {
	Since        time.Time `json:"since"` // when counting started (the last restart)
	Addresses    int       `json:"addresses"`
	Heavy        int       `json:"heavy"`
	ReqPerMin    float64   `json:"reqPerMin"`    // all addresses, last 5 minutes
	HeaviestPct  int       `json:"heaviestPct"`  // share of that from the busiest address
	GitLabPerMin int       `json:"gitlabPerMin"` // GitLab API calls in the last minute
	Visitors     []Visitor `json:"visitors"`
	// Abusers: history, blocked first; Blocked counts those in the block list.
	Abusers []AbuserView `json:"abusers"`
	Blocked int          `json:"blocked"`
	// The limits in force, for the page to explain them.
	MaxTabs      int `json:"maxTabs"`
	MaxReloads   int `json:"maxReloads"`
	MaxReqPerMin int `json:"maxReqPerMin"`
}

type Visitor struct {
	Address   string    `json:"address"`
	Host      string    `json:"host,omitempty"`
	Browser   string    `json:"browser"`
	Tabs      int       `json:"tabs"`    // open in the last 5 minutes
	Reloads   int       `json:"reloads"` // page loads in the last 5 minutes
	ReqPerMin float64   `json:"reqPerMin"`
	Requests  int64     `json:"requests"`
	FirstSeen time.Time `json:"firstSeen"`
	LastSeen  time.Time `json:"lastSeen"`
	Heavy     bool      `json:"heavy,omitempty"`
	You       bool      `json:"you,omitempty"`
}

// Report lists addresses seen since since (zero: all kept), heaviest first.
// you is the caller's own address.
func (t *Tracker) Report(since time.Time, you string) Report {
	now := t.now()
	out := Report{Since: t.started, Visitors: []Visitor{}, MaxTabs: t.Limits.MaxTabs, MaxReloads: t.Limits.MaxReloads, MaxReqPerMin: t.Limits.MaxReqPerMin()}
	total, top := 0, 0
	for _, e := range t.store.Entries(now) {
		total += e.RecentReqs
		top = max(top, e.RecentReqs)
		if e.Last.Before(since) {
			continue
		}
		v := Visitor{Address: e.IP, Browser: Browser(e.UserAgent), Tabs: e.RecentTabs, Reloads: e.RecentPages,
			ReqPerMin: float64(e.RecentReqs) / Recent.Minutes(), Requests: e.Requests, FirstSeen: e.First, LastSeen: e.Last, You: e.IP == you}
		if t.names != nil {
			v.Host = t.names.Name(e.IP)
		}
		v.Heavy = v.Tabs > t.Limits.MaxTabs || v.Reloads > t.Limits.MaxReloads
		if v.Heavy {
			out.Heavy++
		}
		out.Visitors = append(out.Visitors, v)
	}
	out.Addresses = len(out.Visitors)
	out.ReqPerMin = float64(total) / Recent.Minutes()
	if total > 0 {
		out.HeaviestPct = (100*top + total/2) / total
	}
	if t.GitLabCalls != nil {
		out.GitLabPerMin = t.GitLabCalls()
	}
	out.Abusers = t.Abusers()
	for i, a := range out.Abusers {
		if a.Blocked {
			out.Blocked++
		}
		out.Abusers[i].You = a.Address == you
	}
	sort.Slice(out.Visitors, func(i, j int) bool {
		a, b := out.Visitors[i], out.Visitors[j]
		if a.Heavy != b.Heavy {
			return a.Heavy
		}
		if a.ReqPerMin != b.ReqPerMin {
			return a.ReqPerMin > b.ReqPerMin
		}
		return a.LastSeen.After(b.LastSeen)
	})
	return out
}

// Browser names the browser and system from a User-Agent, e.g. "Chrome · macOS".
func Browser(ua string) string {
	if strings.TrimSpace(ua) == "" {
		return "unknown"
	}
	var b string
	switch {
	case strings.Contains(ua, "Edg/"):
		b = "Edge"
	case strings.Contains(ua, "OPR/"):
		b = "Opera"
	case strings.Contains(ua, "Firefox/"):
		b = "Firefox"
	case strings.Contains(ua, "Chrome/"), strings.Contains(ua, "Chromium/"):
		b = "Chrome"
	case strings.Contains(ua, "Safari/"):
		b = "Safari"
	case strings.HasPrefix(ua, "curl/"):
		return "curl"
	case strings.HasPrefix(ua, "Wget/"):
		return "wget"
	default:
		f := strings.Fields(ua)[0]
		name, _, _ := strings.Cut(f, "/")
		if len(name) > 24 {
			name = name[:24]
		}
		return name
	}
	var os string
	switch {
	case strings.Contains(ua, "iPhone"), strings.Contains(ua, "iPad"):
		os = "iOS"
	case strings.Contains(ua, "Android"):
		os = "Android"
	case strings.Contains(ua, "Windows"):
		os = "Windows"
	case strings.Contains(ua, "Mac OS X"), strings.Contains(ua, "Macintosh"):
		os = "macOS"
	case strings.Contains(ua, "Linux"):
		os = "Linux"
	}
	if os == "" {
		return b
	}
	return b + " · " + os
}

// Lookup resolves an address to host names, like net.Resolver.LookupAddr.
type Lookup func(ctx context.Context, addr string) ([]string, error)

const (
	nameTTL      = time.Hour
	nameTimeout  = time.Second
	nameParallel = 4
)

// Names resolves addresses to host names in the background and caches the
// answers (including "no name") for an hour, so requests never wait on DNS.
type Names struct {
	lookup Lookup
	now    func() time.Time
	sem    chan struct{}

	mu sync.Mutex
	m  map[string]*nameEntry
}

type nameEntry struct {
	name    string
	exp     time.Time
	pending bool
}

func NewNames(lookup Lookup) *Names {
	return &Names{lookup: lookup, now: time.Now, sem: make(chan struct{}, nameParallel), m: map[string]*nameEntry{}}
}

// Want starts a lookup for ip unless a fresh answer or a lookup is already there.
func (n *Names) Want(ip string) {
	now := n.now()
	n.mu.Lock()
	e := n.m[ip]
	if e != nil && (e.pending || now.Before(e.exp)) {
		n.mu.Unlock()
		return
	}
	if e == nil {
		if len(n.m) >= MaxAddresses {
			n.mu.Unlock()
			return // full until the next Expire; the address just shows without a name
		}
		e = &nameEntry{}
		n.m[ip] = e
	}
	e.pending = true
	n.mu.Unlock()
	go func() {
		n.sem <- struct{}{}
		defer func() { <-n.sem }()
		ctx, cancel := context.WithTimeout(context.Background(), nameTimeout)
		defer cancel()
		name := ""
		if names, err := n.lookup(ctx, ip); err == nil && len(names) > 0 {
			name = strings.TrimSuffix(names[0], ".")
		}
		n.mu.Lock()
		e.name, e.exp, e.pending = name, n.now().Add(nameTTL), false
		n.mu.Unlock()
	}()
}

// Name returns the cached host name for ip, or "".
func (n *Names) Name(ip string) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	if e := n.m[ip]; e != nil {
		return e.name
	}
	return ""
}

// Expire forgets answers that went stale more than an hour ago.
func (n *Names) Expire(now time.Time) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for ip, e := range n.m {
		if !e.pending && e.exp.Add(nameTTL).Before(now) {
			delete(n.m, ip)
		}
	}
}
