package dashboard

import (
	"context"
	"testing"
	"time"
)

func TestSummaryCountsAndStages(t *testing.T) {
	svc, _ := setup(t, "good-token")
	w, _ := ParseWindow("7d")
	sum, err := svc.Summary(context.Background(), "project", "platform/api", w, "")
	if err != nil {
		t.Fatal(err)
	}
	// 40 history runs (10 failed), 5 of 6 older nightlies (2 failed), 48201, 48213 (failed).
	if sum.Pipelines != 47 || sum.Passed != 34 || sum.Failed != 13 || sum.Canceled != 0 || sum.Other != 0 {
		t.Errorf("counts: %+v", sum)
	}
	if len(sum.ByStage) != 2 || sum.ByStage[0].Stage != "test" || sum.ByStage[0].Count != 12 ||
		sum.ByStage[1].Stage != "integration" || sum.ByStage[1].Count != 1 {
		t.Fatalf("by stage: %+v", sum.ByStage)
	}
	test := sum.ByStage[0]
	if len(test.Pipelines) != 2 || test.Pipelines[0] != (NameCount{"push · main", 10}) || test.Pipelines[1] != (NameCount{"Nightly release", 2}) {
		t.Errorf("test stage pipelines: %+v", test.Pipelines)
	}
	if len(test.Runs) != 12 || test.Runs[0].ID != 48137 || test.Runs[0].Branch != "main" || test.Runs[0].WebURL == "" {
		t.Errorf("test stage runs should be newest first: %d runs, first %+v", len(test.Runs), test.Runs[0])
	}
	pairs := map[string]int{}
	for _, p := range sum.ByPipelineStage {
		pairs[p.Pipeline+" › "+p.Stage] = p.Count
	}
	if pairs["push · main › test"] != 10 || pairs["Nightly release › test"] != 2 || pairs["Nightly release › integration"] != 1 || len(pairs) != 3 {
		t.Errorf("by pipeline · stage: %v", pairs)
	}
}

func TestSummaryLast30Days(t *testing.T) {
	svc, _ := setup(t, "good-token")
	w, err := ParseWindow("30d")
	if err != nil || w.Span != 30*24*time.Hour {
		t.Fatalf("30d: %+v %v", w, err)
	}
	sum, err := svc.Summary(context.Background(), "project", "platform/api", w, "")
	if err != nil {
		t.Fatal(err)
	}
	// Adds the oldest nightly (183 hours ago) that 7 days leaves out.
	if sum.Pipelines != 48 || sum.Capped {
		t.Errorf("30 days: %+v", sum)
	}
}

func TestShortRanges(t *testing.T) {
	for in, span := range map[string]time.Duration{"1h": time.Hour, "6h": 6 * time.Hour, "12h": 12 * time.Hour} {
		w, err := ParseWindow(in)
		if err != nil || w.Name != in || w.Span != span || w.Count != 0 {
			t.Errorf("%s: %+v %v", in, w, err)
		}
	}
	svc, _ := setup(t, "good-token")
	w, _ := ParseWindow("1h")
	// Only 48213 (8 minutes ago) is a top-level platform/api pipeline from the last hour.
	sum, err := svc.Summary(context.Background(), "project", "platform/api", w, "")
	if err != nil || sum.Pipelines != 1 || sum.Failed != 1 {
		t.Errorf("last hour: %+v %v", sum, err)
	}
	w, _ = ParseWindow("6h")
	// Plus 48201, 3 hours ago.
	if sum, _ := svc.Summary(context.Background(), "project", "platform/api", w, ""); sum.Pipelines != 2 {
		t.Errorf("last 6 hours: %+v", sum)
	}
}

func TestSummaryBranchFilter(t *testing.T) {
	svc, _ := setup(t, "good-token")
	w, _ := ParseWindow("24h")
	sum, err := svc.Summary(context.Background(), "group", "platform", w, "feat/auth")
	if err != nil {
		t.Fatal(err)
	}
	if sum.Pipelines != 1 || sum.Other != 1 {
		t.Errorf("only the running feat/auth push pipeline matches its raw ref: %+v", sum)
	}
	none, _ := svc.Summary(context.Background(), "group", "platform", w, "no-such-branch")
	if none.Pipelines != 0 || none.ByStage == nil || len(none.ByStage) != 0 {
		t.Errorf("empty range: %+v", none)
	}
}

func TestSummarizeSkipsAllowedFailuresAndCapsRuns(t *testing.T) {
	var runs []Pipeline
	for i := range 25 {
		runs = append(runs, Pipeline{ID: int64(100 - i), Status: "failed", Name: "CI", Stages: []Stage{
			{Name: "lint", Status: "success-with-warnings"}, // allow_failure job failed
			{Name: "test", Status: "failed"},
			{Name: "test", Status: "failed"}, // same name twice counts once
		}})
	}
	runs = append(runs, Pipeline{ID: 1, Status: "canceling"}, Pipeline{ID: 2, Status: "success-with-warnings"}, Pipeline{ID: 3, Status: "canceled"})
	sum := summarize(runs)
	if sum.Failed != 25 || sum.Other != 1 || sum.Passed != 1 || sum.Canceled != 1 {
		t.Errorf("counts: %+v", sum)
	}
	if len(sum.ByStage) != 1 || sum.ByStage[0].Stage != "test" || sum.ByStage[0].Count != 25 || len(sum.ByStage[0].Runs) != maxStageFailRuns {
		t.Errorf("by stage: %+v", sum.ByStage)
	}
	if sum.ByStage[0].Runs[0].ID != 100 {
		t.Errorf("runs newest first, got %d", sum.ByStage[0].Runs[0].ID)
	}
}
