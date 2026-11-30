package dashboard

import (
	"context"
	"testing"
)

func TestTriggerChildrenFollowsChildPipelines(t *testing.T) {
	svc, _ := setup(t, "good-token")
	w, _ := ParseWindow("7d")
	// The failed nightlies' integration-tests trigger job (stage "test") started
	// "Integration tests" children that failed in test › api-integration.
	tc, err := svc.TriggerChildren(context.Background(), "project", "platform/api", w, "", "test", "", "integration-tests")
	if err != nil {
		t.Fatal(err)
	}
	if tc.Children != 2 || tc.Unreadable != 0 || len(tc.Runs) != 2 {
		t.Fatalf("children: %+v", tc)
	}
	if len(tc.Stages) != 1 || tc.Stages[0].Stage != "test" || tc.Stages[0].Count != 2 || tc.Stages[0].Jobs[0] != (NameCount{"api-integration", 2}) {
		t.Errorf("stages: %+v", tc.Stages)
	}
	for id, cf := range tc.Runs {
		if cf.Depth != 1 || cf.LeafID != cf.ChildID || cf.Job != "api-integration" || cf.JobURL == "" || cf.ChildURL == "" {
			t.Errorf("run %s: %+v", id, cf)
		}
	}
}

func TestTriggerChildrenGoesDownLevels(t *testing.T) {
	svc, _ := setup(t, "good-token")
	w, _ := ParseWindow("24h")
	// 48213's integration-tests started 48215, which only failed through its
	// e2e-shard-1 trigger job; the real failure is in 48216.
	tc, err := svc.TriggerChildren(context.Background(), "project", "platform/api", w, "", "integration", "", "integration-tests")
	if err != nil {
		t.Fatal(err)
	}
	cf, ok := tc.Runs["48213"]
	if !ok || cf.ChildID != 48215 || cf.LeafID != 48216 || cf.Depth != 2 || cf.Stage != "e2e" || cf.Job != "browser-e2e" {
		t.Fatalf("run 48213: %+v (%+v)", cf, tc)
	}
	if len(tc.Stages) != 1 || tc.Stages[0].Stage != "e2e" || tc.Stages[0].Count != 1 {
		t.Errorf("stages: %+v", tc.Stages)
	}
	none, err := svc.TriggerChildren(context.Background(), "project", "platform/api", w, "", "integration", "", "no-such-job")
	if err != nil || none.Children != 0 || len(none.Stages) != 0 {
		t.Errorf("unknown job: %+v %v", none, err)
	}
}

func TestProjectOfDownstreamLink(t *testing.T) {
	svc, _ := setup(t, "good-token")
	for in, want := range map[string]string{
		"http://gitlab.test/platform/api/-/pipelines/5": "platform/api",
		"http://gitlab.test/a/b/c/-/pipelines/5":        "a/b/c",
		"http://gitlab.test/nonsense":                   "",
	} {
		if got := svc.projectOf(in, 0); got != want {
			t.Errorf("%s: got %q want %q", in, got, want)
		}
	}
	if got := svc.projectOf("", 42); got != "42" {
		t.Errorf("falls back to the project ID: %q", got)
	}
	svc.base.Path = "/gitlab"
	if got := svc.projectOf("https://x/gitlab/g/p/-/pipelines/1", 0); got != "g/p" {
		t.Errorf("relative URL root: %q", got)
	}
}
