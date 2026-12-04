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
	tabs := []string{"t1", "t2"}
	hit := func(s int) {
		now = t0.Add(time.Duration(s) * time.Second)
		tr.Record(Hit{IP: "10.0.0.1", Tab: tabs[(s/10)%2], At: now})
	}
	for s := 0; s <= 900; s += 10 { // two tabs from second 10 on: heavy for 14m50s
		hit(s)
	}
	if got := abuserIPs(tr); len(got) != 0 {
		t.Fatalf("not abusive before 15 minutes: %v", got)
	}
	for s := 910; s <= 930; s += 10 {
		hit(s)
	}
	ab := tr.Abusers()
	if len(ab) != 1 || ab[0].Address != "10.0.0.1" || !ab[0].Blocked || ab[0].PeakTabs != 2 || ab[0].Reason != "2 tabs open for 15 minutes+" || ab[0].Episodes != 1 {
		t.Fatalf("abuser: %+v", ab)
	}
	if bl := tr.Blocklist(); len(bl) != 1 || bl[0].IP != "10.0.0.1" || !bl[0].Until.Equal(now.Add(BlockFor)) {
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
			tr.Record(Hit{IP: "10.0.0.1", Tab: fmt.Sprint("t", (at/10)%2), At: now})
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
	for i := range 31 {
		now = t0.Add(time.Duration(i*5) * time.Second)
		tr.Record(Hit{IP: "10.0.0.7", Page: true, At: now})
	}
	ab := tr.Abusers()
	if len(ab) != 1 || ab[0].Reason != "31 reloads in 5 minutes" || ab[0].PeakReloads != 31 {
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
	run(0, 1_300_000, 2000, "10.0.0.8") // exactly 30 a minute: allowed
	run(0, 1_000_000, 1500, "10.0.0.9") // 40 a minute, for under 15 minutes of it
	if got := abuserIPs(tr); len(got) != 0 {
		t.Fatalf("not yet: %v", got)
	}
	run(1_000_000, 1_300_000, 1500, "10.0.0.9")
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
	ab.Note("10.0.0.1", t0, 3, 0, 0, "3 tabs open for 15 minutes+")
	ab.Note("10.0.0.2", t0, 5, 0, 0, "5 tabs open for 15 minutes+")
	ab.Note("10.0.0.1", t0.Add(20*time.Minute), 4, 0, 0, "4 tabs open for 15 minutes+") // a second episode
	bl := tr.Blocklist()
	if len(bl) != 1 || bl[0].IP != "10.0.0.1" {
		t.Errorf("never-block addresses stay out: %+v", bl)
	}
	views := tr.Abusers()
	if views[0].Address != "10.0.0.1" || !views[0].Blocked || views[0].Episodes != 2 || views[0].PeakTabs != 4 || views[1].Blocked || !views[1].Never {
		t.Errorf("views: %+v", views)
	}
	now = t0.Add(20*time.Minute + BlockFor + time.Second)
	if bl := tr.Blocklist(); len(bl) != 0 {
		t.Errorf("blocks run out after a day: %+v", bl)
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
	ab.Note("a", t0, 0, 0, 0, "")
	ab.Note("b", t0.Add(time.Minute), 0, 0, 0, "")
	ab.Note("c", t0.Add(2*time.Minute), 0, 0, 0, "")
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
	until := t0.Add(BlockFor)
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
	got, err := ReadBlockFile(path)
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
	if missing, err := ReadBlockFile(filepath.Join(t.TempDir(), "nope")); err != nil || missing != nil {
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
