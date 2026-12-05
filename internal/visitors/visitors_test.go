package visitors

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

func newTracker(store Store, lookup Lookup, now *time.Time) *Tracker {
	tr := New(store, NewMemoryAbusers(MaxAbusers), lookup)
	tr.now = func() time.Time { return *now }
	tr.started, tr.lastSweep = *now, *now
	return tr
}

func TestHeavyVisitors(t *testing.T) {
	now := t0
	tr := newTracker(NewMemory(MaxAddresses), nil, &now)
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	chrome := "Mozilla/5.0 (Macintosh; Intel Mac OS X 14_0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"
	// A: one tab, a page load and its refreshes: normal.
	tr.Record(Hit{IP: "10.0.0.1", UserAgent: chrome, Tab: "a1", Page: true, At: at(140)})
	for i := range 10 {
		tr.Record(Hit{IP: "10.0.0.1", Tab: "a1", At: at(150 + 10*i)})
	}
	// B: four tabs open.
	for i, tab := range []string{"b1", "b2", "b3", "b4"} {
		tr.Record(Hit{IP: "10.0.0.2", Tab: tab, Page: true, At: at(200 + i)})
	}
	// C: 16 page loads in 4 minutes, as from someone pressing reload.
	for i := range 16 {
		tr.Record(Hit{IP: "10.0.0.3", Page: true, At: at(5 + 15*i)})
	}
	// D: seen two days ago.
	tr.Record(Hit{IP: "10.0.0.4", Page: true, At: t0.Add(-48 * time.Hour)})

	now = at(250)
	rep := tr.Report(now.Add(-24*time.Hour), "10.0.0.1")
	if rep.Addresses != 3 || rep.Heavy != 2 {
		t.Fatalf("report: %+v", rep)
	}
	got := fmt.Sprint(rep.Visitors[0].Address, rep.Visitors[1].Address, rep.Visitors[2].Address)
	if !rep.Visitors[0].Heavy || !rep.Visitors[1].Heavy || rep.Visitors[2].Address != "10.0.0.1" {
		t.Errorf("heavy first: %s", got)
	}
	a := rep.Visitors[2]
	if !a.You || a.Tabs != 1 || a.Reloads != 1 || a.Requests != 11 || a.Browser != "Chrome · macOS" || a.Heavy {
		t.Errorf("A: %+v", a)
	}
	for _, v := range rep.Visitors {
		switch v.Address {
		case "10.0.0.2":
			if v.Tabs != 4 {
				t.Errorf("B tabs: %+v", v)
			}
		case "10.0.0.3":
			if v.Reloads != 16 || v.Tabs != 0 {
				t.Errorf("C reloads: %+v", v)
			}
		}
	}
	// Requests per minute over the last 5 minutes, and the busiest address's share.
	if rep.ReqPerMin != 31.0/5 || rep.HeaviestPct != 52 {
		t.Errorf("rates: %v/min, heaviest %d%%", rep.ReqPerMin, rep.HeaviestPct)
	}
	// With no range limit, the address from two days ago shows too.
	if all := tr.Report(time.Time{}, ""); all.Addresses != 4 {
		t.Errorf("all: %d", all.Addresses)
	}
	// Five minutes later nothing is recent any more.
	now = at(250 + 400)
	for _, v := range tr.Report(time.Time{}, "").Visitors {
		if v.Tabs != 0 || v.Reloads != 0 || v.ReqPerMin != 0 || v.Heavy {
			t.Errorf("not recent any more: %+v", v)
		}
	}
}

func TestReloadIsNotANewTab(t *testing.T) {
	now := t0
	tr := newTracker(NewMemory(MaxAddresses), nil, &now)
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	// The same tab reloaded three times keeps its ID: one tab, three page loads.
	for i := range 3 {
		tr.Record(Hit{IP: "10.0.0.1", Tab: "a", Page: true, At: at(10 * i)})
	}
	now = at(25)
	if v := tr.Report(time.Time{}, "").Visitors[0]; v.Tabs != 1 || v.Reloads != 3 || v.Heavy {
		t.Errorf("reloads: %+v", v)
	}
	// A tab closed (or hidden) stops counting about a minute after it went quiet.
	tr.Record(Hit{IP: "10.0.0.1", Tab: "b", At: at(30)})
	now = at(31)
	if v := tr.Report(time.Time{}, "").Visitors[0]; v.Tabs != 2 {
		t.Errorf("two tabs: %+v", v)
	}
	tr.Record(Hit{IP: "10.0.0.1", Tab: "b", At: at(95)})
	now = at(95)
	if v := tr.Report(time.Time{}, "").Visitors[0]; v.Tabs != 1 {
		t.Errorf("tab a went quiet 75 s ago: %+v", v)
	}
}

func TestMemoryStaysBounded(t *testing.T) {
	now := t0
	store := NewMemory(3)
	tr := newTracker(store, nil, &now)
	for i := range 4 {
		tr.Record(Hit{IP: fmt.Sprintf("10.0.0.%d", i), At: t0.Add(time.Duration(i) * time.Second)})
	}
	if es := store.Entries(now); len(es) != 3 {
		t.Fatalf("cap: %d entries", len(es))
	}
	for _, e := range store.Entries(now) {
		if e.IP == "10.0.0.0" {
			t.Errorf("the least recently seen address should have made room")
		}
	}
	// Tabs and page loads per address are capped too.
	for i := range 100 {
		tr.Record(Hit{IP: "10.0.0.3", Tab: fmt.Sprintf("t%d", i), Page: true, At: t0.Add(10 * time.Second)})
	}
	for _, e := range store.Entries(t0.Add(10 * time.Second)) {
		if e.IP == "10.0.0.3" && (e.RecentTabs != maxTabs || e.RecentPages != maxPageTimes) {
			t.Errorf("per-address caps: %+v", e)
		}
	}
	// Addresses unseen for 30 days are dropped at the next sweep.
	now = t0.Add(Keep + time.Hour)
	tr.Record(Hit{IP: "10.9.9.9", At: now})
	if es := store.Entries(now); len(es) != 1 || es[0].IP != "10.9.9.9" {
		t.Errorf("expiry: %+v", es)
	}
}

func TestHostNames(t *testing.T) {
	var calls atomic.Int32
	n := NewNames(func(ctx context.Context, addr string) ([]string, error) {
		calls.Add(1)
		if addr == "10.0.0.1" {
			return []string{"alice-mbp.corp."}, nil
		}
		return nil, errors.New("no such host")
	})
	n.Want("10.0.0.1")
	n.Want("10.0.0.2")
	deadline := time.Now().Add(2 * time.Second)
	for n.Name("10.0.0.1") == "" && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := n.Name("10.0.0.1"); got != "alice-mbp.corp" {
		t.Errorf("name: %q", got)
	}
	for calls.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	n.Want("10.0.0.1")
	n.Want("10.0.0.2") // a failed lookup is cached too
	time.Sleep(20 * time.Millisecond)
	if calls.Load() != 2 || n.Name("10.0.0.2") != "" {
		t.Errorf("answers should be cached for an hour: %d lookups", calls.Load())
	}
}

func TestBrowser(t *testing.T) {
	for ua, want := range map[string]string{
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36 Edg/131.0":                   "Edge · Windows",
		"Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0":                                                                  "Firefox · Linux",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1": "Safari · iOS",
		"curl/8.5.0":         "curl",
		"":                   "unknown",
		"   ":                "unknown",
		"Go-http-client/1.1": "Go-http-client",
	} {
		if got := Browser(ua); got != want {
			t.Errorf("%q: got %q want %q", ua, got, want)
		}
	}
}
