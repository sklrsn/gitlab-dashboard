package visitors

import (
	"bufio"
	"bytes"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// SustainFor is how long too many tabs, or too many requests, must last
	// without a break before an address counts as abusive.
	SustainFor = 15 * time.Minute
	// busyPerTab is the requests a minute allowed per allowed tab, for
	// scripts and tools that have no tabs.
	busyPerTab = 15
	// KeepAbusers is how long an abuser's history is kept after it was last abusive.
	KeepAbusers = 90 * 24 * time.Hour
	MaxAbusers  = 200
	// A new episode starts when an address turns abusive again after this long.
	episodeGap = 10 * time.Minute
)

// Limits say when an address is heavy or abusive, and how long it's blocked.
// An address is heavy with more than MaxTabs tabs open, or more than
// MaxReloads page loads in Recent. It's abusive, and blocked, with more than
// MaxReloads page loads in Recent (at once), or more than MaxTabs tabs or
// more than busyPerTab*MaxTabs requests a minute for SustainFor.
type Limits struct {
	MaxTabs    int
	MaxReloads int
	// BlockFor is the block length for the 1st, 2nd, ... episode; the last repeats.
	BlockFor []time.Duration
}

func DefaultLimits() Limits {
	return Limits{MaxTabs: 3, MaxReloads: 15, BlockFor: []time.Duration{time.Hour, 6 * time.Hour, 24 * time.Hour}}
}

// MaxReqPerMin is the request rate allowed per address.
func (l Limits) MaxReqPerMin() int { return busyPerTab * l.MaxTabs }

// Block is how long the episode-th block (from 1) lasts.
func (l Limits) Block(episode int) time.Duration {
	if len(l.BlockFor) == 0 {
		return DefaultLimits().Block(episode)
	}
	return l.BlockFor[min(max(episode, 1), len(l.BlockFor))-1]
}

// Abuser is the history of an address that was abusive.
type Abuser struct {
	IP            string
	First, Last   time.Time // first and last time seen abusive
	Until         time.Time // when its current block runs out
	Episodes      int
	PeakTabs      int
	PeakReloads   int
	PeakReqPerMin float64
	Reason        string // why, the last time
}

// AbuserStore keeps abuser history. Implementations must be safe for concurrent use.
type AbuserStore interface {
	// Note records that ip was abusive at at, with what it was doing then, and
	// blocks it until at plus block(episode). It reports whether this starts a
	// new episode (a first, or a return after a break).
	Note(ip string, at time.Time, tabs, reloads int, reqPerMin float64, reason string, block func(episode int) time.Duration) (started bool)
	// Restore brings back a block written before a restart, as of at.
	Restore(ip string, at, until time.Time)
	List() []Abuser
	// Expire forgets addresses last abusive before before.
	Expire(before time.Time)
}

// MemoryAbusers is an AbuserStore in process memory, capped at Max
// addresses: when full, the one abusive longest ago makes room.
type MemoryAbusers struct {
	Max int

	mu sync.Mutex
	m  map[string]*Abuser
}

func NewMemoryAbusers(max int) *MemoryAbusers {
	return &MemoryAbusers{Max: max, m: map[string]*Abuser{}}
}

func (s *MemoryAbusers) Note(ip string, at time.Time, tabs, reloads int, reqPerMin float64, reason string, block func(episode int) time.Duration) (started bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.getLocked(ip, at)
	if a.Episodes == 0 || at.Sub(a.Last) > episodeGap {
		a.Episodes++
		started = true
	}
	if at.After(a.Last) {
		a.Last = at
	}
	a.PeakTabs = max(a.PeakTabs, tabs)
	a.PeakReloads = max(a.PeakReloads, reloads)
	a.PeakReqPerMin = max(a.PeakReqPerMin, reqPerMin)
	if reason != "" {
		a.Reason = reason
	}
	if until := at.Add(block(a.Episodes)); until.After(a.Until) {
		a.Until = until
	}
	return started
}

func (s *MemoryAbusers) Restore(ip string, at, until time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.getLocked(ip, at)
	if a.Episodes == 0 {
		a.Episodes, a.Last, a.Reason = 1, at, "listed before the last restart"
	}
	if until.After(a.Until) {
		a.Until = until
	}
}

// getLocked finds or adds ip's record, making room when full.
func (s *MemoryAbusers) getLocked(ip string, at time.Time) *Abuser {
	a := s.m[ip]
	if a == nil {
		if len(s.m) >= s.Max {
			var oldest string
			for k, v := range s.m {
				if oldest == "" || v.Last.Before(s.m[oldest].Last) {
					oldest = k
				}
			}
			delete(s.m, oldest)
		}
		a = &Abuser{IP: ip, First: at}
		s.m[ip] = a
	}
	return a
}

func (s *MemoryAbusers) List() []Abuser {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Abuser, 0, len(s.m))
	for _, a := range s.m {
		out = append(out, *a)
	}
	return out
}

func (s *MemoryAbusers) Expire(before time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for ip, a := range s.m {
		if a.Last.Before(before) {
			delete(s.m, ip)
		}
	}
}

// BlockEntry is one blocked address and when its block runs out.
type BlockEntry struct {
	IP    string
	Until time.Time
}

// BlockFile writes the block list for a reverse proxy: one address per line,
// after comment lines saying when each block runs out (read back after a
// restart). It rewrites the file only when the addresses change, so the proxy
// isn't reloaded while someone stays abusive, and swaps it in whole, so
// readers never see half a file.
type BlockFile struct {
	Path string

	mu   sync.Mutex
	last string
	done bool
}

// Write replaces the file's addresses with entries, if the addresses changed.
func (b *BlockFile) Write(entries []BlockEntry, now time.Time) error {
	entries = append([]BlockEntry(nil), entries...)
	sort.Slice(entries, func(i, j int) bool { return entries[i].IP < entries[j].IP })
	ips := make([]string, len(entries))
	for i, e := range entries {
		ips[i] = e.IP
	}
	key := strings.Join(ips, "\n")
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.done && key == b.last {
		return nil
	}
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "# Written by gitlab-dashboard at %s. Do not edit: it is rewritten.\n", now.UTC().Format("2006-01-02 15:04:05 MST"))
	fmt.Fprintf(&buf, "# Blocked addresses, each with when its block runs out. Trusted proxies and whitelisted addresses are never listed.\n")
	for _, e := range entries {
		fmt.Fprintf(&buf, "# %s blocked until %s\n", e.IP, e.Until.UTC().Format(time.RFC3339))
	}
	for _, ip := range ips {
		buf.WriteString(ip + "\n")
	}
	dir := filepath.Dir(b.Path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(b.Path)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // no-op once renamed
	if _, err := f.Write(buf.Bytes()); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(0o644); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), b.Path); err != nil {
		return err
	}
	b.last, b.done = key, true
	return nil
}

// ReadBlockFile reads the entries of a block file. An address without a
// "blocked until" comment runs out fallback after the file was written. A
// missing file is no entries and no error.
func ReadBlockFile(path string, fallback time.Duration) ([]BlockEntry, error) {
	st, err := os.Stat(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	until := map[string]time.Time{}
	var out []BlockEntry
	for line := range strings.Lines(string(b)) {
		line = strings.TrimSpace(line)
		if c, ok := strings.CutPrefix(line, "#"); ok {
			if f := strings.Fields(c); len(f) == 4 && f[1] == "blocked" && f[2] == "until" {
				if t, err := time.Parse(time.RFC3339, f[3]); err == nil {
					until[f[0]] = t
				}
			}
			continue
		}
		if a, err := netip.ParseAddr(line); err == nil {
			ip := a.Unmap().String()
			u, ok := until[ip]
			if !ok {
				u = st.ModTime().Add(fallback)
			}
			out = append(out, BlockEntry{IP: ip, Until: u})
		}
	}
	return out, nil
}

// PrefixFile is a hand-edited list of addresses and CIDR ranges, one per
// line, # for comments. Edits are picked up within Recheck, no restart needed.
type PrefixFile struct {
	Path string
	// Recheck is how often the file is checked for edits (0: 15 seconds).
	Recheck time.Duration
	// OnError is told about unreadable files and lines that aren't addresses.
	OnError func(error)

	mu       sync.Mutex
	checked  time.Time
	modTime  time.Time
	size     int64
	prefixes []netip.Prefix
	now      func() time.Time
}

const recheck = 15 * time.Second

func NewPrefixFile(path string, onError func(error)) *PrefixFile {
	return &PrefixFile{Path: path, OnError: onError, now: time.Now}
}

// Contains reports whether a is listed.
func (p *PrefixFile) Contains(a netip.Addr) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	every := p.Recheck
	if every <= 0 {
		every = recheck
	}
	if now := p.now(); p.checked.IsZero() || now.Sub(p.checked) >= every {
		p.checked = now
		p.reloadLocked()
	}
	a = a.Unmap()
	for _, pr := range p.prefixes {
		if pr.Contains(a) {
			return true
		}
	}
	return false
}

func (p *PrefixFile) reloadLocked() {
	st, err := os.Stat(p.Path)
	if os.IsNotExist(err) {
		p.prefixes, p.modTime, p.size = nil, time.Time{}, 0
		return
	}
	if err != nil {
		p.report(err)
		return
	}
	if st.ModTime().Equal(p.modTime) && st.Size() == p.size {
		return
	}
	f, err := os.Open(p.Path)
	if err != nil {
		p.report(err)
		return
	}
	defer f.Close()
	var out []netip.Prefix
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(strings.SplitN(sc.Text(), "#", 2)[0])
		if line == "" {
			continue
		}
		pr, err := ParsePrefix(line)
		if err != nil {
			p.report(fmt.Errorf("%s line %d: %q is not an IP address or CIDR range", p.Path, n, line))
			continue
		}
		out = append(out, pr)
	}
	p.prefixes, p.modTime, p.size = out, st.ModTime(), st.Size()
}

func (p *PrefixFile) report(err error) {
	if p.OnError != nil {
		p.OnError(err)
	}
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
