package dashboard

import (
	"context"
	"testing"
)

func TestStageJobsBreakdown(t *testing.T) {
	svc, fake := setup(t, "good-token")
	w, _ := ParseWindow("7d")
	sj, err := svc.StageJobs(context.Background(), "project", "platform/api", w, "", "test", "")
	if err != nil {
		t.Fatal(err)
	}
	if sj.Pipelines != 12 || sj.Checked != 12 || sj.Unreadable != 0 || sj.NoJobs != 0 {
		t.Errorf("pipelines: %+v", sj)
	}
	// unit-tests 8 history + 1 nightly; lint 3 (the retried attempt doesn't add
	// one); e2e shards 2/4 and 4/4; the nightly's integration-tests trigger job
	// twice. The allowed flaky-check failure doesn't count.
	type row struct {
		name           string
		count          int
		trigger        bool
		shards, totals int
	}
	want := []row{{"unit-tests", 9, false, 0, 0}, {"lint", 3, false, 0, 0}, {"e2e", 2, false, 2, 4}, {"integration-tests", 2, true, 0, 0}}
	if len(sj.Jobs) != len(want) {
		t.Fatalf("jobs: %+v", sj.Jobs)
	}
	for i, w := range want {
		j := sj.Jobs[i]
		if (row{j.Name, j.Count, j.Trigger, j.Shards, j.ShardTotal}) != w {
			t.Errorf("job %d: got %+v want %+v", i, row{j.Name, j.Count, j.Trigger, j.Shards, j.ShardTotal}, w)
		}
	}
	if sj.Failures != 16 {
		t.Errorf("failures: %d", sj.Failures)
	}
	unit := sj.Jobs[0]
	if len(unit.Pipelines) != 2 || unit.Pipelines[0] != (NameCount{"push · main", 8}) || unit.Pipelines[1] != (NameCount{"Nightly release", 1}) {
		t.Errorf("unit-tests pipelines: %+v", unit.Pipelines)
	}
	if r := unit.Runs[0]; r.ID != 48137 || r.JobName != "unit-tests" || r.JobURL == "" || r.WebURL == "" || r.Branch != "main" {
		t.Errorf("unit-tests runs should be newest first with job links: %+v", r)
	}
	e2e := sj.Jobs[2]
	if e2e.Runs[0].JobName != "e2e 4/4" || e2e.Runs[1].JobName != "e2e 2/4" {
		t.Errorf("e2e runs: %+v", e2e.Runs)
	}

	calls := fake.CallCount("rest:jobs")
	if _, err := svc.StageJobs(context.Background(), "project", "platform/api", w, "", "test", ""); err != nil {
		t.Fatal(err)
	}
	if fake.CallCount("rest:jobs") != calls {
		t.Errorf("jobs should come from the cache the second time")
	}
}

func TestStageJobsForOnePipelineName(t *testing.T) {
	svc, _ := setup(t, "good-token")
	w, _ := ParseWindow("7d")
	sj, err := svc.StageJobs(context.Background(), "project", "platform/api", w, "", "test", "Nightly release")
	if err != nil {
		t.Fatal(err)
	}
	if sj.Pipelines != 2 || len(sj.Jobs) != 2 || sj.Jobs[0].Name != "integration-tests" || sj.Jobs[0].Count != 2 || sj.Jobs[1].Name != "unit-tests" || sj.Jobs[1].Count != 1 {
		t.Errorf("nightly test jobs: %+v", sj)
	}
	in, err := svc.StageJobs(context.Background(), "project", "platform/api", w, "", "integration", "")
	if err != nil {
		t.Fatal(err)
	}
	if in.Pipelines != 1 || len(in.Jobs) != 1 || in.Jobs[0].Name != "integration-tests" || !in.Jobs[0].Trigger {
		t.Errorf("integration stage: %+v", in)
	}
	none, err := svc.StageJobs(context.Background(), "project", "platform/api", w, "", "no-such-stage", "")
	if err != nil || none.Pipelines != 0 || none.Jobs == nil || len(none.Jobs) != 0 {
		t.Errorf("unknown stage: %+v %v", none, err)
	}
}

func TestJobBase(t *testing.T) {
	for _, c := range []struct {
		in, base, shard string
		total           int
		matrix          bool
	}{
		{"e2e 2/4", "e2e", "2", 4, false},
		{"unit tests 10/12", "unit tests", "10", 12, false},
		{"test: [ruby, 3.2]", "test", "[ruby, 3.2]", 0, true},
		{"lint", "lint", "", 0, false},
		{"build 2024", "build 2024", "", 0, false},
	} {
		b, s, n, m := jobBase(c.in)
		if b != c.base || s != c.shard || n != c.total || m != c.matrix {
			t.Errorf("%q: got %q %q %d %v", c.in, b, s, n, m)
		}
	}
}
