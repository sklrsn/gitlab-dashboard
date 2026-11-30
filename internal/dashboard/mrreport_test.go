package dashboard

import (
	"context"
	"fmt"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"gitlab-dashboard/internal/fakegitlab"
	"gitlab-dashboard/internal/gitlab"
)

func setupMRs(t *testing.T) *Service {
	t.Helper()
	now := time.Now()
	fake := fakegitlab.Demo("good-token", now)
	fakegitlab.AddMergeRequestDemo(fake, now)
	ts := httptest.NewServer(fake)
	t.Cleanup(ts.Close)
	u, _ := url.Parse(ts.URL)
	gl, err := gitlab.New(gitlab.Options{BaseURL: u, Token: "good-token", Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	return NewService(gl, time.Minute, 50)
}

func TestMergeRequestsByTargetBranch(t *testing.T) {
	svc := setupMRs(t)
	w, _ := ParseWindow("24h")
	rep, err := svc.MergeRequests(context.Background(), "project", "platform/web", w, "")
	if err != nil {
		t.Fatal(err)
	}
	// !42, !50 and !54 pass (!50 and !54 after a failure), !51 and !52 fail, !53 runs.
	if rep.MergeRequests != 6 || rep.Passing != 3 || rep.Failing != 2 || rep.Other != 1 || rep.Pipelines != 8 {
		t.Errorf("totals: %+v", rep)
	}
	if len(rep.Branches) != 2 {
		t.Fatalf("branches: %+v", rep.Branches)
	}
	main, rel := rep.Branches[0], rep.Branches[1]
	if main.Target != "main" || main.MergeRequests != 3 || main.Failing != 1 || main.Passing != 2 || main.Pipelines != 4 || main.FailedPipelines != 2 {
		t.Errorf("main: %+v", main)
	}
	if rel.Target != "release/2.8" || rel.MergeRequests != 3 || rel.Failing != 1 || rel.Other != 1 || rel.Pipelines != 4 || rel.NeededRetries != 1 {
		t.Errorf("release/2.8: %+v", rel)
	}
	// Failing first, then newest.
	if main.Items[0].IID != 51 || main.Items[1].IID != 50 || main.Items[2].IID != 42 {
		t.Errorf("main items: %+v", main.Items)
	}
	if it := main.Items[0]; it.Status != "failed" || len(it.FailedStages) != 1 || it.FailedStages[0] != "workflows" || it.SourceBranch != "topic/syntax-highlighter" || it.WebURL == "" {
		t.Errorf("!51: %+v", it)
	}
	if it := main.Items[1]; it.Status != "success" || it.Runs != 2 || it.Failed != 1 || it.LatestID != 48232 || it.FailsBeforePass != 1 {
		t.Errorf("!50 counts as passing by its latest pipeline: %+v", it)
	}
	if rep.PassedFirstTry != 1 || rep.NeededRetries != 2 || rep.FailsBeforePass != 2 || main.NeededRetries != 1 || main.FailsBeforePass != 1 {
		t.Errorf("retries: %+v", rep)
	}
	// Tries oldest first, failed ones with their failed stages.
	tries := main.Items[1].Tries
	if len(tries) != 2 || tries[0].ID != 48231 || tries[0].Status != "failed" || len(tries[0].FailedStages) != 1 || tries[0].FailedStages[0] != "test" || tries[1].ID != 48232 {
		t.Errorf("!50 tries: %+v", tries)
	}
}

func TestMergeRequestRetriesByAuthor(t *testing.T) {
	svc := setupMRs(t)
	w, _ := ParseWindow("24h")
	rep, err := svc.MergeRequests(context.Background(), "project", "platform/web", w, "")
	if err != nil {
		t.Fatal(err)
	}
	// Passing now: alice's !50 and !54 each failed once first; carol's !42 passed
	// first time. bob's merge requests are still failing, so he isn't listed.
	if len(rep.Authors) != 2 {
		t.Fatalf("authors: %+v", rep.Authors)
	}
	alice, carol := rep.Authors[0], rep.Authors[1]
	if alice.User == nil || alice.User.Username != "alice" || alice.User.Name != "Alice" ||
		alice.Passing != 2 || alice.PassedFirstTry != 0 || alice.NeededRetries != 2 || alice.FailsBeforePass != 2 {
		t.Errorf("alice: %+v %+v", alice, alice.User)
	}
	if carol.User == nil || carol.User.Username != "carol" || carol.Passing != 1 || carol.PassedFirstTry != 1 || carol.FailsBeforePass != 0 {
		t.Errorf("carol: %+v", carol)
	}
	if it := rep.Branches[0].Items[0]; it.IID != 51 || it.Author == nil || it.Author.Username != "bob" {
		t.Errorf("items carry their author: %+v", it)
	}
}

func TestMRFailedBeforePass(t *testing.T) {
	p := func(id int64, st string) Pipeline { return Pipeline{ID: id, Status: st} }
	for _, c := range []struct {
		pipes []Pipeline // newest first
		want  []int64
	}{
		{[]Pipeline{p(5, "success"), p(4, "failed"), p(3, "canceled"), p(2, "failed"), p(1, "success")}, []int64{2, 4}},
		{[]Pipeline{p(3, "failed"), p(2, "success"), p(1, "failed")}, []int64{1}}, // failed again after passing: only before the pass
		{[]Pipeline{p(2, "failed"), p(1, "failed")}, nil},                         // never passed
		{[]Pipeline{p(1, "success-with-warnings")}, nil},
	} {
		var got []int64
		for _, x := range (mrGroup{pipes: c.pipes}).failedBeforePass() {
			got = append(got, x.ID)
		}
		if fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%v: got %v want %v", c.pipes, got, c.want)
		}
	}
}

func TestMRRetriesRankChildStages(t *testing.T) {
	svc := setupMRs(t)
	w, _ := ParseWindow("24h")
	r, err := svc.MRRetries(context.Background(), "project", "platform/web", w, "")
	if err != nil {
		t.Fatal(err)
	}
	// !50 failed in test; !54 failed in workflows through its trigger job, whose
	// child failed in unit-test, which counts instead.
	if r.Runs != 2 || r.Partial || len(r.Stages) != 2 || r.Stages[0] != (NameCount{"test", 1}) || r.Stages[1] != (NameCount{"unit-test", 1}) {
		t.Errorf("retries: %+v", r)
	}
}

func TestMergeRequestsBranchFilterAndUnknownTarget(t *testing.T) {
	svc := setupMRs(t)
	w, _ := ParseWindow("24h")
	rel, err := svc.MergeRequests(context.Background(), "project", "platform/web", w, "release/2.8")
	if err != nil || rel.MergeRequests != 3 || len(rel.Branches) != 1 {
		t.Errorf("target filter: %+v %v", rel, err)
	}
	src, _ := svc.MergeRequests(context.Background(), "project", "platform/web", w, "fix/backport")
	if src.MergeRequests != 1 || src.Branches[0].Items[0].IID != 52 {
		t.Errorf("source filter: %+v", src)
	}
	// In the group, platform/cli's !77 can't be read: it lands under an unknown target.
	grp, err := svc.MergeRequests(context.Background(), "group", "platform", w, "")
	if err != nil {
		t.Fatal(err)
	}
	last := grp.Branches[len(grp.Branches)-1]
	if grp.MergeRequests != 7 || grp.Failing != 3 || last.Target != "" || last.Items[0].IID != 77 || last.Items[0].Project != "platform/cli" {
		t.Errorf("group: %+v", grp)
	}
}

func TestMRFailuresExplainLatestPipelines(t *testing.T) {
	svc := setupMRs(t)
	w, _ := ParseWindow("24h")
	main, err := svc.MRFailures(context.Background(), "project", "platform/web", w, "", "main")
	if err != nil {
		t.Fatal(err)
	}
	// Every failed try is explained: !51's latest and !50's earlier failure.
	if f := main["48231"]; f.Stage != "test" || f.Job != "unit-tests" {
		t.Errorf("!50's failed try: %+v", f)
	}
	f, ok := main["48233"]
	if len(main) != 2 || !ok || f.Stage != "workflows" || f.Job != "merge-request" || !f.Trigger || f.Child == nil {
		t.Fatalf("main: %+v", main)
	}
	if c := f.Child; c.ChildID != 48234 || c.LeafID != 48234 || c.Stage != "unit-test" || c.Job != "pytest-unit" || c.JobURL == "" {
		t.Errorf("child: %+v", c)
	}
	rel, _ := svc.MRFailures(context.Background(), "project", "platform/web", w, "", "release/2.8")
	if f := rel["48235"]; len(rel) != 2 || f.Stage != "test" || f.Job != "lint" || f.Trigger || f.Child != nil {
		t.Errorf("release/2.8: %+v", rel)
	}
}
