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

func setupLanded(t *testing.T) (*Service, *fakegitlab.Server) {
	t.Helper()
	now := time.Now()
	fake := fakegitlab.Demo("good-token", now)
	fakegitlab.AddLandingDemo(fake, now)
	ts := httptest.NewServer(fake)
	t.Cleanup(ts.Close)
	u, _ := url.Parse(ts.URL)
	gl, err := gitlab.New(gitlab.Options{BaseURL: u, Token: "good-token", Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	return NewService(gl, time.Minute, 50), fake
}

func TestLandedBranches(t *testing.T) {
	svc, fake := setupLanded(t)
	w, _ := ParseWindow("24h")
	rep, err := svc.Landed(context.Background(), "project", "platform/api", w, "")
	if err != nil {
		t.Fatal(err)
	}
	// main: 3 direct pushes from Demo (one failed), !60's merge commit and !61's
	// squash commit. The v2.8.0 tag pipeline and scheduled pipelines don't count.
	if rep.Landings != 5 || len(rep.Branches) != 1 {
		t.Fatalf("report: %+v", rep)
	}
	if b := rep.Branches[0]; b.Branch != "main" || !b.Default || b.Landed != 5 || b.Failed != 1 {
		t.Errorf("main: %+v", b)
	}
	if fake.CallCount("rest:mergedMRs") != 0 || fake.CallCount("rest:commit") != 0 {
		t.Errorf("the branch list mustn't read merge requests or commits")
	}
}

func TestBranchLandingsMatchMergeRequests(t *testing.T) {
	svc, _ := setupLanded(t)
	w, _ := ParseWindow("24h")
	bl, err := svc.BranchLandings(context.Background(), "project", "platform/api", w, "", "platform/api", "main")
	if err != nil {
		t.Fatal(err)
	}
	if bl.Total != 5 || len(bl.Landings) != 5 || bl.MRUnknown {
		t.Fatalf("landings: %+v", bl)
	}
	sq, mg, direct := bl.Landings[0], bl.Landings[1], bl.Landings[2]
	if sq.ID != 48255 || sq.MR == nil || sq.MR.IID != 61 || sq.MR.How != "squash" {
		t.Errorf("squash merge: %+v %+v", sq, sq.MR)
	}
	if mg.ID != 48252 || mg.MR == nil || mg.MR.IID != 60 || mg.MR.How != "merge" || mg.MR.Author.Username != "alice" || mg.MR.MergedBy.Username != "carol" {
		t.Errorf("merge commit: %+v %+v", mg, mg.MR)
	}
	if direct.ID != 48139 || direct.MR != nil || direct.User == nil || direct.User.Username != "alice" || direct.Title != "Refactor handler 39" {
		t.Errorf("direct push: %+v", direct)
	}
	if len(bl.NoPipeline) != 1 || bl.NoPipeline[0].IID != 62 {
		t.Errorf("merged without a pipeline: %+v", bl.NoPipeline)
	}
}

func TestCommitTraceFromMergeRequestToTag(t *testing.T) {
	svc, _ := setupLanded(t)
	w, _ := ParseWindow("24h")
	bl, _ := svc.BranchLandings(context.Background(), "project", "platform/api", w, "", "platform/api", "main")
	merge := bl.Landings[1].SHA
	for _, iid := range []int64{60, 0} { // known from the branch list, or looked up
		tr, err := svc.CommitTrace(context.Background(), "platform/api", merge, iid)
		if err != nil {
			t.Fatal(err)
		}
		if tr.Commit.Title != "Merge branch 'feat/token' into 'main'" || tr.MR == nil || tr.MR.IID != 60 || tr.MR.How != "merge" {
			t.Fatalf("iid %d: commit %+v mr %+v", iid, tr.Commit, tr.MR)
		}
		// Tries oldest first, the failure explained.
		if len(tr.MR.Tries) != 2 || tr.MR.Tries[0].ID != 48250 || tr.MR.Tries[0].Failure == nil || tr.MR.Tries[0].Failure.Job != "unit-tests" || tr.MR.Tries[1].Status != "success" {
			t.Errorf("tries: %+v", tr.MR.Tries)
		}
		// The push pipeline and its cross-project deploy; the tag pipeline only under the tag.
		if len(tr.Runs) != 1 || tr.Runs[0].ID != 48252 || len(tr.Runs[0].Children) != 1 {
			t.Fatalf("runs: %+v", tr.Runs)
		}
		if k := tr.Runs[0].Children[0]; k.ID != 48253 || k.TriggerJob != "deploy-staging" || !k.CrossProject || k.Project != "platform/deploy" {
			t.Errorf("deploy child: %+v", k)
		}
		if len(tr.Tags) != 1 || tr.Tags[0].Name != "v2.8.0" || tr.Tags[0].Run == nil || tr.Tags[0].Run.ID != 48256 ||
			len(tr.Tags[0].Run.Children) != 1 || tr.Tags[0].Run.Children[0].TriggerJob != "deploy-production" {
			t.Errorf("tags: %+v", tr.Tags)
		}
	}
}

func TestCommitTraceDirectPush(t *testing.T) {
	svc, _ := setupLanded(t)
	w, _ := ParseWindow("24h")
	bl, _ := svc.BranchLandings(context.Background(), "project", "platform/api", w, "", "platform/api", "main")
	tr, err := svc.CommitTrace(context.Background(), "platform/api", bl.Landings[2].SHA, 0)
	if err != nil {
		t.Fatal(err)
	}
	if tr.MR != nil || len(tr.Runs) != 1 || tr.Runs[0].ID != 48139 || len(tr.Tags) != 0 {
		t.Errorf("direct push: %+v", tr)
	}
}

func TestMRsBySHAPrefersLandedCommit(t *testing.T) {
	mrs := []gitlab.MergeRequest{
		{IID: 1, SHA: "aaa", MergeCommitSHA: "bbb"},
		{IID: 2, SHA: "bbb"}, // its head is 1's merge commit: 1 wins
		{IID: 3, SHA: "ccc"}, // fast-forward
	}
	by, how := mrsBySHA(mrs)
	if by["bbb"].IID != 1 || how["bbb"] != "merge" || by["ccc"].IID != 3 || how["ccc"] != "fast-forward" || by["aaa"].IID != 1 {
		t.Errorf("by sha: %v %v", by, how)
	}
}
