package visitors

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func abuserIPs(tr *Tracker) []string {
	var out []string
	for _, a := range tr.Abusers() {
		out = append(out, a.Address)
	}
	return out
}

func TestAbuserWhenHeavyFor15Minutes(t *testing.T) {
	now := t0
	tr := newTracker(NewMemory(MaxAddresses), nil, &now)
	hit := func(s, tabs int) {
		now = t0.Add(time.Duration(s) * time.Second)
		tr.Record(Hit{IP: "10.0.0.1", Tab: fmt.Sprint("t", (s/10)%tabs), At: now})
	}
	for s := 0; s <= 1000; s += 10 { // three tabs, the most allowed: fine for good
		hit(s, 3)
	}
	if got := abuserIPs(tr); len(got) != 0 {
		t.Fatalf("three tabs are allowed: %v", got)
	}
	for s := 1000; s <= 1900; s += 10 { // four tabs from second 1030 on: too many for 14m40s
		hit(s, 4)
	}
	if got := abuserIPs(tr); len(got) != 0 {
		t.Fatalf("not abusive before 15 minutes: %v", got)
	}
	for s := 1910; s <= 1930; s += 10 {
		hit(s, 4)
	}
	ab := tr.Abusers()
	if len(ab) != 1 || ab[0].Address != "10.0.0.1" || !ab[0].Blocked || ab[0].PeakTabs != 4 || ab[0].Reason != "4 tabs open for 15 minutes+" || ab[0].Episodes != 1 {
		t.Fatalf("abuser: %+v", ab)
	}
	if bl := tr.Blocklist(); len(bl) != 1 || bl[0].IP != "10.0.0.1" || !bl[0].Until.Equal(now.Add(time.Hour)) {
		t.Errorf("block list: %+v", bl)
	}
}

func TestABreakResetsTheClock(t *testing.T) {
	now := t0
	tr := newTracker(NewMemory(MaxAddresses), nil, &now)
	at := 0
	heavyFor := func(d int) {
		for end := at + d; at < end; at += 10 {
			now = t0.Add(time.Duration(at) * time.Second)
			tr.Record(Hit{IP: "10.0.0.1", Tab: fmt.Sprint("t", (at/10)%4), At: now})
		}
	}
	heavyFor(600)
	// Six quiet minutes with one tab: the second tab drops out of the last 5 minutes.
	for end := at + 360; at < end; at += 10 {
		now = t0.Add(time.Duration(at) * time.Second)
		tr.Record(Hit{IP: "10.0.0.1", Tab: "t0", At: now})
	}
	heavyFor(600)
	if got := abuserIPs(tr); len(got) != 0 {
		t.Errorf("10 + 10 minutes with a break isn't 15 in a row: %v", got)
	}
}

func TestAbuserOnReloadBurst(t *testing.T) {
	now := t0
	tr := newTracker(NewMemory(MaxAddresses), nil, &now)
	load := func(i int) {
		now = t0.Add(time.Duration(i*5) * time.Second)
		tr.Record(Hit{IP: "10.0.0.7", Page: true, At: now})
	}
	for i := range 15 {
		load(i)
	}
	if got := abuserIPs(tr); len(got) != 0 {
		t.Fatalf("15 reloads are allowed: %v", got)
	}
	load(15)
	ab := tr.Abusers()
	if len(ab) != 1 || ab[0].Reason != "16 reloads in 5 minutes" || ab[0].PeakReloads != 16 {
		t.Errorf("burst: %+v", ab)
	}
}

func TestAbuserScriptWithoutTabs(t *testing.T) {
	now := t0
	tr := newTracker(NewMemory(MaxAddresses), nil, &now)
	run := func(fromMs, toMs, everyMs int, ip string) {
		for ms := fromMs; ms < toMs; ms += everyMs {
			now = t0.Add(time.Duration(ms) * time.Millisecond)
			tr.Record(Hit{IP: ip, UserAgent: "curl/8.5.0", At: now})
		}
	}
	run(0, 1_300_000, 1500, "10.0.0.8") // 40 a minute: allowed (up to 45)
	run(0, 1_000_000, 1200, "10.0.0.9") // 50 a minute, for under 15 minutes of it
	if got := abuserIPs(tr); len(got) != 0 {
		t.Fatalf("not yet: %v", got)
	}
	run(1_000_000, 1_300_000, 1200, "10.0.0.9")
	ab := tr.Abusers()
	if len(ab) != 1 || ab[0].Address != "10.0.0.9" || !strings.Contains(ab[0].Reason, "requests a minute for 15 minutes+") {
		t.Errorf("script: %+v", ab)
	}
}

func TestBlocksRunOutAndNeverBlock(t *testing.T) {
	now := t0
	ab := NewMemoryAbusers(MaxAbusers)
	tr := New(NewMemory(MaxAddresses), ab, nil)
	tr.now = func() time.Time { return now }
	tr.NeverBlock = func(ip string) bool { return ip == "10.0.0.2" }
	block := DefaultLimits().Block
	ab.Note("10.0.0.1", t0, 4, 0, 0, "4 tabs open for 15 minutes+", block)
	ab.Note("10.0.0.2", t0, 6, 0, 0, "6 tabs open for 15 minutes+", block)
	ab.Note("10.0.0.1", t0.Add(20*time.Minute), 5, 0, 0, "5 tabs open for 15 minutes+", block) // a second episode: 6 hours
	bl := tr.Blocklist()
	if len(bl) != 1 || bl[0].IP != "10.0.0.1" {
		t.Errorf("never-block addresses stay out: %+v", bl)
	}
	views := tr.Abusers()
	if views[0].Address != "10.0.0.1" || !views[0].Blocked || views[0].Episodes != 2 || views[0].PeakTabs != 5 || views[1].Blocked || !views[1].Never {
		t.Errorf("views: %+v", views)
	}
	now = t0.Add(20*time.Minute + 6*time.Hour - time.Second)
	if bl := tr.Blocklist(); len(bl) != 1 {
		t.Errorf("the second block lasts 6 hours: %+v", bl)
	}
	now = t0.Add(20*time.Minute + 6*time.Hour + time.Second)
	if bl := tr.Blocklist(); len(bl) != 0 {
		t.Errorf("blocks run out: %+v", bl)
	}
	if v := tr.Abusers()[0]; v.Blocked || v.Never {
		t.Errorf("history stays, unblocked: %+v", v)
	}
	// History goes after 90 days, at the next sweep.
	now = t0.Add(KeepAbusers + time.Hour)
	tr.Record(Hit{IP: "10.9.9.9", At: now})
	if v := tr.Abusers(); len(v) != 0 {
		t.Errorf("history expires: %+v", v)
	}
}

func TestMemoryAbusersCap(t *testing.T) {
	ab := NewMemoryAbusers(2)
	block := DefaultLimits().Block
	ab.Note("a", t0, 0, 0, 0, "", block)
	ab.Note("b", t0.Add(time.Minute), 0, 0, 0, "", block)
	ab.Note("c", t0.Add(2*time.Minute), 0, 0, 0, "", block)
	got := map[string]bool{}
	for _, a := range ab.List() {
		got[a.IP] = true
	}
	if len(got) != 2 || got["a"] {
		t.Errorf("the one abusive longest ago makes room: %v", got)
	}
}

func TestBlockFileSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "block.lst")
	until := t0.Add(24 * time.Hour)
	f := &BlockFile{Path: path}
	if err := f.Write([]BlockEntry{{"10.0.0.9", until}, {"10.0.0.1", until.Add(-time.Hour)}}, t0); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if lines[len(lines)-2] != "10.0.0.1" || lines[len(lines)-1] != "10.0.0.9" || !strings.HasPrefix(lines[0], "# Written by gitlab-dashboard") {
		t.Errorf("file:\n%s", b)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o644 {
		t.Errorf("mode %v", st.Mode().Perm())
	}
	// Same addresses, later expiry: not rewritten, so HAProxy isn't reloaded.
	if err := f.Write([]BlockEntry{{"10.0.0.1", until}, {"10.0.0.9", until.Add(time.Hour)}}, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if b2, _ := os.ReadFile(path); string(b2) != string(b) {
		t.Errorf("rewritten without a change")
	}
	got, err := ReadBlockFile(path, time.Hour)
	if err != nil || len(got) != 2 || got[0].IP != "10.0.0.1" || !got[0].Until.Equal(until.Add(-time.Hour)) || !got[1].Until.Equal(until) {
		t.Fatalf("read back: %+v %v", got, err)
	}
	// A restart restores the blocks with their own end times.
	now := t0.Add(time.Hour)
	tr := newTracker(NewMemory(MaxAddresses), nil, &now)
	tr.Seed(got)
	if bl := tr.Blocklist(); len(bl) != 2 || !bl[1].Until.Equal(until) {
		t.Errorf("restored: %+v", bl)
	}
	if v := tr.Abusers(); len(v) != 2 || v[0].Episodes != 1 || v[0].Reason != "listed before the last restart" {
		t.Errorf("restored history: %+v", v)
	}
	// A line without its comment (added by hand) is blocked for the fallback from the file's time.
	os.WriteFile(path, []byte("10.0.0.3\n"), 0o644)
	mtime := t0.Add(-time.Minute)
	os.Chtimes(path, mtime, mtime)
	if got, err := ReadBlockFile(path, time.Hour); err != nil || len(got) != 1 || !got[0].Until.Equal(mtime.Add(time.Hour)) {
		t.Errorf("no comment: %+v %v", got, err)
	}
	if missing, err := ReadBlockFile(filepath.Join(t.TempDir(), "nope"), time.Hour); err != nil || missing != nil {
		t.Errorf("a missing file is empty: %v %v", missing, err)
	}
}

func TestWhitelistFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "whitelist.lst")
	os.WriteFile(path, []byte("# office NAT\n10.20.0.1\n10.30.0.0/16  # VPN pool\n\nnot-an-ip\n"), 0o644)
	var errs []error
	p := NewPrefixFile(path, func(err error) { errs = append(errs, err) })
	now := t0
	p.now = func() time.Time { return now }
	in := func(s string) bool { return p.Contains(netip.MustParseAddr(s)) }
	if !in("10.20.0.1") || !in("10.30.4.5") || in("10.20.0.2") || !in("::ffff:10.20.0.1") {
		t.Errorf("contains")
	}
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "line 5") {
		t.Errorf("bad line reported once: %v", errs)
	}
	// An edit is picked up after the recheck interval, without a restart.
	os.WriteFile(path, []byte("10.20.0.2\n"), 0o644)
	os.Chtimes(path, time.Now().Add(time.Minute), time.Now().Add(time.Minute))
	if !in("10.20.0.1") {
		t.Errorf("rechecked too soon")
	}
	now = now.Add(recheck)
	if in("10.20.0.1") || !in("10.20.0.2") {
		t.Errorf("edit not picked up")
	}
	os.Remove(path)
	now = now.Add(recheck)
	if in("10.20.0.2") {
		t.Errorf("a removed file lists nothing")
	}
	if len(errs) != 1 {
		t.Errorf("no new errors: %v", errors.Join(errs...))
	}
}

func TestNewEpisodeIsAnnounced(t *testing.T) {
	now := t0
	tr := newTracker(NewMemory(MaxAddresses), nil, &now)
	calls := 0
	tr.OnNewEpisode = func() { calls++ }
	burst := func(from int) {
		for i := range 31 {
			now = t0.Add(time.Duration(from+i) * time.Second)
			tr.Record(Hit{IP: "10.0.0.7", Page: true, At: now})
		}
	}
	burst(0)
	if calls != 1 {
		t.Errorf("first episode: %d calls", calls)
	}
	burst(31) // still the same episode
	if calls != 1 {
		t.Errorf("same episode announced again: %d calls", calls)
	}
	burst(3600) // an hour later: a new episode
	if calls != 2 {
		t.Errorf("new episode: %d calls", calls)
	}
}

func TestBlocksEscalate(t *testing.T) {
	l := DefaultLimits()
	for ep, want := range map[int]time.Duration{0: time.Hour, 1: time.Hour, 2: 6 * time.Hour, 3: 24 * time.Hour, 7: 24 * time.Hour} {
		if got := l.Block(ep); got != want {
			t.Errorf("episode %d: %v, want %v", ep, got, want)
		}
	}
	if got := (Limits{}).Block(2); got != 6*time.Hour {
		t.Errorf("no durations: the defaults, got %v", got)
	}
	if l.MaxReqPerMin() != 45 {
		t.Errorf("15 a minute per allowed tab: %d", l.MaxReqPerMin())
	}

	ab := NewMemoryAbusers(MaxAbusers)
	until := func() time.Time { return ab.List()[0].Until }
	ab.Note("10.0.0.1", t0, 4, 0, 0, "", l.Block)
	if !until().Equal(t0.Add(time.Hour)) {
		t.Errorf("1st: %v", until())
	}
	ab.Note("10.0.0.1", t0.Add(5*time.Minute), 4, 0, 0, "", l.Block) // still abusive: the hour runs from now
	if !until().Equal(t0.Add(65 * time.Minute)) {
		t.Errorf("same episode: %v", until())
	}
	for i, c := range []struct {
		at   time.Duration
		want time.Duration
	}{{2 * time.Hour, 6 * time.Hour}, {10 * time.Hour, 24 * time.Hour}, {40 * time.Hour, 24 * time.Hour}} {
		if !ab.Note("10.0.0.1", t0.Add(c.at), 4, 0, 0, "", l.Block) {
			t.Errorf("episode %d not started", i+2)
		}
		if !until().Equal(t0.Add(c.at + c.want)) {
			t.Errorf("episode %d: until %v", i+2, until())
		}
	}
	if a := ab.List()[0]; a.Episodes != 4 {
		t.Errorf("episodes: %d", a.Episodes)
	}
}

func TestConfiguredLimits(t *testing.T) {
	now := t0
	tr := newTracker(NewMemory(MaxAddresses), nil, &now)
	tr.Limits = Limits{MaxTabs: 1, MaxReloads: 2, BlockFor: []time.Duration{30 * time.Minute}}
	for i := range 3 {
		now = t0.Add(time.Duration(i) * time.Second)
		tr.Record(Hit{IP: "10.0.0.1", Tab: fmt.Sprint("t", i%2), Page: true, At: now})
	}
	rep := tr.Report(time.Time{}, "")
	if rep.MaxTabs != 1 || rep.MaxReloads != 2 || rep.MaxReqPerMin != 15 || !rep.Visitors[0].Heavy {
		t.Errorf("report: %+v", rep)
	}
	if bl := tr.Blocklist(); len(bl) != 1 || !bl[0].Until.Equal(now.Add(30*time.Minute)) {
		t.Errorf("3 reloads over a limit of 2, blocked 30 minutes: %+v", bl)
	}
}
