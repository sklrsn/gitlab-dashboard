package dashboard

import (
	"context"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"gitlab-dashboard/internal/fakegitlab"
	"gitlab-dashboard/internal/gitlab"
)

func setupCherry(t *testing.T) *Service {
	t.Helper()
	now := time.Now()
	fake := fakegitlab.Demo("good-token", now)
	fakegitlab.AddLandingDemo(fake, now)
	fakegitlab.AddCherryPickDemo(fake, now)
	ts := httptest.NewServer(fake)
	t.Cleanup(ts.Close)
	u, _ := url.Parse(ts.URL)
	gl, err := gitlab.New(gitlab.Options{BaseURL: u, Token: "good-token", Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	return NewService(gl, time.Minute, 50)
}

func titles(in Incoming) []string {
	var out []string
	for _, c := range in.Commits {
		out = append(out, c.Title)
	}
	return out
}

func TestIncomingCommits(t *testing.T) {
	svc := setupCherry(t)
	ctx := context.Background()

	// !60's merge brought in its two commits and the merge commit, newest first.
	in, err := svc.IncomingCommits(ctx, "platform/api", 48252, 60)
	if err != nil {
		t.Fatal(err)
	}
	if got := titles(in); len(got) != 3 || got[0] != "Merge branch 'feat/token' into 'main'" || got[1] != "Fix token refresh test" || got[2] != "Fix token refresh" {
		t.Fatalf("merge: %v", got)
	}
	if !in.Commits[0].Merge || in.Commits[1].Merge || in.Commits[1].MR == nil || in.Commits[1].MR.IID != 60 {
		t.Errorf("merge commit and merge request: %+v", in.Commits)
	}

	// The backport merge request brought two cherry-picks and a commit of its own.
	bp, err := svc.IncomingCommits(ctx, "platform/api", 48260, 131)
	if err != nil {
		t.Fatal(err)
	}
	if len(bp.Commits) != 4 || len(bp.Commits[3].CherryFrom) != 1 || len(bp.Commits[2].CherryFrom) != 1 || len(bp.Commits[1].CherryFrom) != 0 {
		t.Fatalf("backport: %+v", bp.Commits)
	}
	if bp.Commits[3].Title != "Fix token refresh" || bp.Commits[3].CherryFrom[0] != in.Commits[2].SHA {
		t.Errorf("cherry-picked from the original: %+v", bp.Commits[3])
	}

	// A direct push of two commits, a squash merge, and a push of one.
	for _, c := range []struct {
		id   int64
		want []string
	}{
		{48262, []string{"Update changelog", "Bump version to 2.8.1"}},
		{48255, []string{"Tidy request logging"}},
		{48139, []string{"Refactor handler 39"}},
	} {
		got, err := svc.IncomingCommits(ctx, "platform/api", c.id, 0)
		if err != nil || len(titles(got)) != len(c.want) {
			t.Errorf("%d: %v %v", c.id, titles(got), err)
			continue
		}
		for i, w := range c.want {
			if got.Commits[i].Title != w || got.Commits[i].MR != nil {
				t.Errorf("%d: %+v", c.id, got.Commits)
			}
		}
	}
}

func TestCherryPickLinksBothWays(t *testing.T) {
	svc := setupCherry(t)
	ctx := context.Background()
	bp, _ := svc.IncomingCommits(ctx, "platform/api", 48260, 131)
	picked := bp.Commits[3] // "Fix token refresh" on release/2.8
	original := picked.CherryFrom[0]

	// Backwards: the cherry-pick's trace names the original, its branch and merge request.
	tr, err := svc.CommitTrace(ctx, "platform/api", picked.SHA, 0)
	if err != nil {
		t.Fatal(err)
	}
	if tr.MR == nil || tr.MR.IID != 131 || len(tr.Runs) != 0 {
		t.Errorf("came in via !131, with no pipeline of its own: mr %+v runs %d", tr.MR, len(tr.Runs))
	}
	if len(tr.CherryFrom) != 1 {
		t.Fatalf("cherry from: %+v", tr.CherryFrom)
	}
	o := tr.CherryFrom[0]
	if o.SHA != original || o.Title != "Fix token refresh" || len(o.Branches) != 1 || o.Branches[0] != "main" || o.MR == nil || o.MR.IID != 60 {
		t.Errorf("origin: %+v", o)
	}

	// Forwards: the original's trace lists where it was cherry-picked to.
	ot, err := svc.CommitTrace(ctx, "platform/api", original, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(ot.CherryTo) != 1 || ot.CherryTo[0].Branch != "release/2.8" || ot.CherryTo[0].SHA != picked.SHA || ot.MR == nil || ot.MR.IID != 60 {
		t.Errorf("cherry to: %+v (mr %+v)", ot.CherryTo, ot.MR)
	}
	if len(ot.CherryFrom) != 0 {
		t.Errorf("the original wasn't picked from anything: %+v", ot.CherryFrom)
	}

	// A commit nobody picked lists nothing.
	mt, _ := svc.CommitTrace(ctx, "platform/api", bp.Commits[1].SHA, 0)
	if len(mt.CherryTo) != 0 || len(mt.CherryFrom) != 0 {
		t.Errorf("plain commit: %+v %+v", mt.CherryTo, mt.CherryFrom)
	}
}

func TestCherryFromLine(t *testing.T) {
	msg := "Fix\n\n(cherry picked from commit ABCDEF1234567)\n(cherry picked from commit 0123456789abcdef0123456789abcdef01234567)\n"
	got := cherryFrom(msg)
	if len(got) != 2 || got[0] != "abcdef1234567" || got[1] != "0123456789abcdef0123456789abcdef01234567" {
		t.Errorf("got %v", got)
	}
	if cherryFrom("Fix (picked from main)") != nil {
		t.Errorf("no line, no origin")
	}
}
