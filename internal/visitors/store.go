// Package visitors keeps track of who uses the dashboard: per client address,
// when it was first and last seen, how much it requests, how many tabs it has
// open and how often it reloads. Storage sits behind Store so a persistent
// version can replace the in-memory one later.
package visitors

import (
	"sync"
	"time"

	"gitlab-dashboard/internal/rate"
)

// Hit is one request to the dashboard.
type Hit struct {
	IP        string
	UserAgent string
	Tab       string // random per open tab; empty for requests without one
	Page      bool   // a page load (or reload), not the page's own API calls
	At        time.Time
}

// Entry is what a Store knows about one address. The "recent" counts cover
// the last Recent span.
type Entry struct {
	IP          string
	UserAgent   string
	First, Last time.Time
	Requests    int64
	RecentReqs  int
	RecentPages int
	RecentTabs  int // tabs heard from within TabOpen
}

// Recent is the span the Entry "recent" counts cover.
const Recent = 5 * time.Minute

// TabOpen is how recently a tab must have been heard from to count as open.
// An open tab refreshes at least every 30 seconds; a closed or hidden one goes quiet.
const TabOpen = 70 * time.Second

// Store keeps visitor entries. Implementations must be safe for concurrent use.
type Store interface {
	Record(h Hit)
	// Entries lists every address kept, with recent counts as of now.
	Entries(now time.Time) []Entry
	// Entry returns one address, with recent counts as of now.
	Entry(ip string, now time.Time) (Entry, bool)
	// Expire forgets addresses last seen before before.
	Expire(before time.Time)
}

// Memory is a Store in process memory, capped at Max addresses: when full,
// the least recently seen address makes room. Per address it keeps only a
// few hundred bytes.
type Memory struct {
	Max int

	mu sync.Mutex
	m  map[string]*memEntry
}

const (
	maxPageTimes = 64 // page loads remembered per address, within Recent
	maxTabs      = 16 // tabs remembered per address, within Recent
)

type memEntry struct {
	ua          string
	first, last time.Time
	requests    int64
	rate        rate.Window
	pages       []time.Time
	tabs        map[string]time.Time
}

func NewMemory(max int) *Memory { return &Memory{Max: max, m: map[string]*memEntry{}} }

func (s *Memory) Record(h Hit) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.m[h.IP]
	if e == nil {
		if len(s.m) >= s.Max {
			s.evictLocked()
		}
		e = &memEntry{first: h.At, tabs: map[string]time.Time{}}
		s.m[h.IP] = e
	}
	if h.UserAgent != "" {
		e.ua = h.UserAgent
	}
	if h.At.After(e.last) {
		e.last = h.At
	}
	e.requests++
	e.rate.Add(h.At)
	cut := h.At.Add(-Recent)
	if h.Page {
		e.pages = append(trimTimes(e.pages, cut), h.At)
		if len(e.pages) > maxPageTimes {
			e.pages = e.pages[len(e.pages)-maxPageTimes:]
		}
	}
	if h.Tab != "" {
		open := h.At.Add(-TabOpen)
		for k, t := range e.tabs {
			if t.Before(open) {
				delete(e.tabs, k)
			}
		}
		if _, ok := e.tabs[h.Tab]; ok || len(e.tabs) < maxTabs {
			e.tabs[h.Tab] = h.At
		}
	}
}

// evictLocked drops the least recently seen address.
func (s *Memory) evictLocked() {
	var oldest string
	var at time.Time
	for ip, e := range s.m {
		if oldest == "" || e.last.Before(at) {
			oldest, at = ip, e.last
		}
	}
	delete(s.m, oldest)
}

func (s *Memory) Entries(now time.Time) []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Entry, 0, len(s.m))
	for ip, e := range s.m {
		out = append(out, e.snapshot(ip, now))
	}
	return out
}

func (s *Memory) Entry(ip string, now time.Time) (Entry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.m[ip]
	if e == nil {
		return Entry{}, false
	}
	return e.snapshot(ip, now), true
}

func (e *memEntry) snapshot(ip string, now time.Time) Entry {
	cut, open := now.Add(-Recent), now.Add(-TabOpen)
	tabs := 0
	for _, t := range e.tabs {
		if !t.Before(open) {
			tabs++
		}
	}
	return Entry{IP: ip, UserAgent: e.ua, First: e.first, Last: e.last, Requests: e.requests,
		RecentReqs: e.rate.Count(now, Recent), RecentPages: len(trimTimes(e.pages, cut)), RecentTabs: tabs}
}

func (s *Memory) Expire(before time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for ip, e := range s.m {
		if e.last.Before(before) {
			delete(s.m, ip)
		}
	}
}

// trimTimes drops times before cut from an ascending list.
func trimTimes(ts []time.Time, cut time.Time) []time.Time {
	i := 0
	for i < len(ts) && ts[i].Before(cut) {
		i++
	}
	return ts[i:]
}
