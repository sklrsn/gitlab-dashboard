package fakegitlab

import (
	"crypto/sha1"
	"fmt"
	"time"
)

// Demo returns a server seeded with a realistic group of projects, including
// nested child pipelines, multi-project downstreams, and a hidden project.
func Demo(token string, now time.Time) *Server {
	s := New(token)
	for _, g := range []string{"platform", "platform/infra", "secret"} {
		s.AddGroup(g)
	}
	for _, p := range []string{"platform/api", "platform/web", "platform/cli", "platform/deploy", "platform/infra/terraform", "secret/vault"} {
		s.AddProject(p)
	}
	s.Hidden["secret/vault"] = true

	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	ok := []Stage{{"build", "success"}, {"test", "success"}, {"package", "success"}}
	sha := func(id int64) string { return fmt.Sprintf("%08x%032x", id*2654435761%0xffffffff, id) }
	iid := 900
	add := func(p *Pipeline) *Pipeline {
		iid++
		p.IID = iid
		if p.SHA == "" {
			p.SHA = sha(p.ID)
		}
		if p.User == "" {
			p.User = "release-bot"
		}
		if p.Source == "" {
			p.Source = "push"
		}
		s.Add(p)
		return p
	}

	// Older history for pagination.
	for i := range 40 {
		id := int64(48100 + i)
		st := "success"
		if i%4 == 1 {
			st = "failed"
		}
		add(&Pipeline{ID: id, Project: "platform/api", Status: st, Ref: "main", Created: ago(time.Duration(60-i) * time.Hour),
			Started: ago(time.Duration(60-i) * time.Hour), Duration: 400 + i*13, User: "alice", Commit: fmt.Sprintf("Refactor handler %d", i),
			Stages: []Stage{{"build", "success"}, {"test", st}}, Jobs: historyJobs(id, i)})
	}

	// Earlier nightly runs, one a day before the history above, each with two
	// child pipelines. IDs grow with time, as in GitLab.
	for d := range 6 {
		id := int64(48070 + 4*(5-d))
		kid := id + 1
		st, tests := "success", "success"
		if d == 1 || d == 4 {
			st, tests = "failed", "failed"
		}
		at := ago(time.Duration(63+24*d) * time.Hour)
		add(&Pipeline{ID: id, Project: "platform/api", Name: "Nightly release", Source: "schedule", Status: st, Ref: "main",
			Created: at, Started: at, Duration: 1180 + 37*d, Commit: fmt.Sprintf("Nightly build %d", d), Stages: []Stage{{"build", "success"}, {"test", tests}},
			Bridges: []Bridge{{600 + id, "build-images", "success", kid, ""}, {601 + id, "integration-tests", tests, kid + 1, "test"}},
			Jobs:    nightlyJobs(id, d == 1)})
		add(&Pipeline{ID: kid, Project: "platform/api", Source: "parent_pipeline", Upstream: id, Status: "success", Ref: "main",
			Created: at, Started: at, Duration: 240 + d, Commit: fmt.Sprintf("Nightly build %d", d), Stages: []Stage{{"build", "success"}}})
		add(&Pipeline{ID: kid + 1, Project: "platform/api", Name: "Integration tests", Source: "parent_pipeline", Upstream: id, Status: tests, Ref: "main",
			Created: at, Started: at, Duration: 600 + 9*d, Commit: fmt.Sprintf("Nightly build %d", d), Stages: []Stage{{"test", tests}},
			Jobs: []Job{{ID: (kid + 1) * 10, Name: "api-integration", Stage: "test", Status: tests}}})
	}

	// A finished nightly with three children, one in another project.
	add(&Pipeline{ID: 48201, Project: "platform/api", Name: "Nightly release", Source: "schedule", Status: "success", Ref: "main",
		Created: ago(3 * time.Hour), Started: ago(3 * time.Hour), Duration: 1260, Commit: "Bump version to 2.8.0", Stages: ok,
		Bridges: []Bridge{{701, "build-images", "success", 48202, ""}, {702, "integration-tests", "success", 48203, ""}, {703, "deploy-staging", "success", 48204, ""}}})
	add(&Pipeline{ID: 48202, Project: "platform/api", Source: "parent_pipeline", Upstream: 48201, Status: "success", Ref: "main",
		Created: ago(3 * time.Hour), Started: ago(3 * time.Hour), Duration: 250, Commit: "Bump version to 2.8.0", Stages: []Stage{{"build", "success"}, {"push", "success"}}})
	add(&Pipeline{ID: 48203, Project: "platform/api", Name: "Integration tests", Source: "parent_pipeline", Upstream: 48201, Status: "success", Ref: "main",
		Created: ago(3 * time.Hour), Started: ago(3 * time.Hour), Duration: 610, Commit: "Bump version to 2.8.0", Stages: []Stage{{"test", "success"}}})
	add(&Pipeline{ID: 48204, Project: "platform/deploy", Name: "Deploy staging", Source: "pipeline", Upstream: 48201, Status: "success", Ref: "main",
		Created: ago(150 * time.Minute), Started: ago(150 * time.Minute), Duration: 190, Commit: "Deploy api 2.8.0", Stages: []Stage{{"deploy", "success"}, {"verify", "success"}}})

	add(&Pipeline{ID: 48205, Project: "platform/cli", Status: "canceled", Ref: "v1.4.0", Created: ago(2 * time.Hour), Started: ago(2 * time.Hour),
		Duration: 45, User: "bob", Commit: "Release v1.4.0", Stages: []Stage{{"build", "success"}, {"release", "canceled"}}})
	add(&Pipeline{ID: 48210, Project: "platform/web", Status: "success-with-warnings", Ref: "main", Created: ago(70 * time.Minute),
		Started: ago(70 * time.Minute), Duration: 512, User: "carol", Commit: "Update landing page copy", Stages: []Stage{{"build", "success"}, {"lint", "success-with-warnings"}, {"test", "success"}}})
	add(&Pipeline{ID: 48212, Project: "platform/deploy", Name: "Rotate certificates", Status: "success", Ref: "main", Created: ago(40 * time.Minute),
		Started: ago(40 * time.Minute), Duration: 88, User: "dave", Commit: "Rotate certs", Stages: []Stage{{"rotate", "success"}}})

	// A failed nightly: nested children, a skipped trigger, and a child the token can't see.
	add(&Pipeline{ID: 48213, Project: "platform/api", Name: "Nightly release", Source: "schedule", Status: "failed", Ref: "main",
		Created: ago(8 * time.Minute), Started: ago(8 * time.Minute), Duration: 724, Commit: "Add rate limiting to auth endpoints",
		Stages:  []Stage{{"build", "success"}, {"test", "success"}, {"integration", "failed"}, {"deploy", "skipped"}},
		Bridges: []Bridge{{711, "build-images", "success", 48214, ""}, {712, "integration-tests", "failed", 48215, "integration"}, {713, "vault-sync", "success", 48218, ""}, {714, "deploy-production", "skipped", 0, ""}}})
	add(&Pipeline{ID: 48214, Project: "platform/api", Source: "parent_pipeline", Upstream: 48213, Status: "success", Ref: "main",
		Created: ago(8 * time.Minute), Started: ago(8 * time.Minute), Duration: 250, Commit: "Add rate limiting to auth endpoints", Stages: []Stage{{"build", "success"}, {"push", "success"}}})
	add(&Pipeline{ID: 48215, Project: "platform/api", Name: "Integration tests", Source: "parent_pipeline", Upstream: 48213, Status: "failed", Ref: "main",
		Created: ago(7 * time.Minute), Started: ago(7 * time.Minute), Duration: 411, Commit: "Add rate limiting to auth endpoints", Stages: []Stage{{"setup", "success"}, {"shards", "failed"}},
		Bridges: []Bridge{{721, "e2e-shard-1", "failed", 48216, "shards"}, {722, "e2e-shard-2", "success", 48217, "shards"}}})
	add(&Pipeline{ID: 48216, Project: "platform/api", Source: "parent_pipeline", Upstream: 48215, Status: "failed", Ref: "main",
		Created: ago(6 * time.Minute), Started: ago(6 * time.Minute), Duration: 300, Commit: "Add rate limiting to auth endpoints", Stages: []Stage{{"e2e", "failed"}},
		Jobs: []Job{{ID: 482160, Name: "browser-e2e", Stage: "e2e", Status: "failed"}}})
	add(&Pipeline{ID: 48217, Project: "platform/api", Source: "parent_pipeline", Upstream: 48215, Status: "success", Ref: "main",
		Created: ago(6 * time.Minute), Started: ago(6 * time.Minute), Duration: 280, Commit: "Add rate limiting to auth endpoints", Stages: []Stage{{"e2e", "success"}}})
	add(&Pipeline{ID: 48218, Project: "secret/vault", Source: "pipeline", Upstream: 48213, Status: "success", Ref: "main",
		Created: ago(6 * time.Minute), Started: ago(6 * time.Minute), Duration: 60, Commit: "Sync secrets", Stages: []Stage{{"sync", "success"}}})

	// Unnamed running pipeline with a running child.
	add(&Pipeline{ID: 48219, Project: "platform/web", Status: "running", Ref: "feat/auth", Created: ago(3 * time.Minute), Started: ago(3 * time.Minute),
		User: "carol", Commit: "Fix token refresh", Stages: []Stage{{"build", "success"}, {"test", "running"}, {"deploy", "created"}},
		Bridges: []Bridge{{731, "frontend-tests", "running", 48220, ""}}})
	add(&Pipeline{ID: 48220, Project: "platform/web", Source: "parent_pipeline", Upstream: 48219, Status: "running", Ref: "feat/auth",
		Created: ago(2 * time.Minute), Started: ago(2 * time.Minute), Commit: "Fix token refresh", Stages: []Stage{{"unit", "success"}, {"browser", "running"}}})

	add(&Pipeline{ID: 48221, Project: "platform/cli", Status: "pending", Ref: "renovate/go", Created: ago(time.Minute), User: "renovate-bot",
		Commit: "Update Go dependencies", Stages: []Stage{{"build", "created"}, {"test", "created"}}})
	add(&Pipeline{ID: 48222, Project: "platform/infra/terraform", Name: "Terraform plan", Status: "manual", Ref: "main", Created: ago(25 * time.Minute),
		Started: ago(25 * time.Minute), Duration: 96, User: "erin", Commit: "Add NAT gateway", Stages: []Stage{{"plan", "success"}, {"apply", "manual"}}})

	// Merge request pipelines: merged results for !42 (with a child), and one
	// for !77, a merge request the fake doesn't know (lookup falls back to "!77").
	s.MRs["platform/web"] = []MR{{42, "Fix token refresh", "feat/auth", "main"}}
	add(&Pipeline{ID: 48223, Project: "platform/web", Source: "merge_request_event", Status: "success", Ref: "refs/merge-requests/42/merge",
		Created: ago(40 * time.Second), Started: ago(40 * time.Second), Duration: 30, User: "carol", Commit: "Merge branch 'feat/auth' into 'main'",
		Stages: []Stage{{"build", "success"}, {"test", "success"}}, Bridges: []Bridge{{741, "frontend-tests", "success", 48224, ""}}})
	add(&Pipeline{ID: 48224, Project: "platform/web", Source: "parent_pipeline", Upstream: 48223, Status: "success", Ref: "refs/merge-requests/42/merge",
		Created: ago(35 * time.Second), Started: ago(35 * time.Second), Duration: 20, User: "carol", Commit: "Merge branch 'feat/auth' into 'main'",
		Stages: []Stage{{"unit", "success"}}})
	add(&Pipeline{ID: 48225, Project: "platform/cli", Source: "merge_request_event", Status: "failed", Ref: "refs/merge-requests/77/head",
		Created: ago(20 * time.Second), Started: ago(20 * time.Second), Duration: 15, User: "bob", Commit: "Add completion command",
		Stages: []Stage{{"test", "failed"}}, Jobs: []Job{{ID: 948225, Name: "go-test", Stage: "test", Status: "failed"}}})
	return s
}

// historyJobs gives the older platform/api runs their jobs. Failed runs (every
// fourth) fail in unit-tests, lint or an e2e shard, plus an allowed failure and
// a retried attempt that the dashboard must not count.
func historyJobs(id int64, i int) []Job {
	k, failed := i/4, i%4 == 1
	st := func(fail bool) string {
		if failed && fail {
			return "failed"
		}
		return "success"
	}
	base := id * 10
	jobs := []Job{
		{ID: base, Name: "compile", Stage: "build", Status: "success"},
		{ID: base + 1, Name: "unit-tests", Stage: "test", Status: st(k != 2 && k != 6)},
		{ID: base + 2, Name: "lint", Stage: "test", Status: st(k == 1 || k == 4 || k == 7)},
	}
	for n := 1; n <= 4; n++ {
		jobs = append(jobs, Job{ID: base + 2 + int64(n), Name: fmt.Sprintf("e2e %d/4", n), Stage: "test", Status: st((k == 2 && n == 2) || (k == 6 && n == 4))})
	}
	if failed && k == 3 {
		jobs = append(jobs, Job{ID: base + 7, Name: "flaky-check", Stage: "test", Status: "failed", AllowFailure: true})
	}
	if failed && k == 5 {
		jobs = append(jobs, Job{ID: base + 8, Name: "lint", Stage: "test", Status: "failed", Retried: true})
	}
	return jobs
}

// nightlyJobs: the nightly's test stage holds unit tests and the
// integration-tests trigger job (a bridge, listed separately).
func nightlyJobs(id int64, unitFails bool) []Job {
	st := "success"
	if unitFails {
		st = "failed"
	}
	return []Job{{ID: id * 10, Name: "compile", Stage: "build", Status: "success"}, {ID: id*10 + 1, Name: "unit-tests", Stage: "test", Status: st}}
}

// AddMergeRequestDemo adds merge request pipelines in platform/web to two
// target branches: one fixed after a failure, one failing inside a child
// pipeline started by a trigger job, one failing outright and one running.
// It's separate from Demo so the counts other tests rely on stay put.
func AddMergeRequestDemo(s *Server, now time.Time) {
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	s.MRs["platform/web"] = append(s.MRs["platform/web"],
		MR{50, "Add rate limiter", "feat/rate-limit", "main"},
		MR{51, "Syntax highlighter layout effect", "topic/syntax-highlighter", "main"},
		MR{52, "Backport token fix", "fix/backport", "release/2.8"},
		MR{53, "Fix docs typo", "docs/typo", "release/2.8"},
		MR{54, "Speed up startup", "perf/startup", "release/2.8"},
	)
	for iid, who := range map[int64]string{42: "carol", 50: "alice", 51: "bob", 52: "bob", 53: "carol", 54: "alice"} {
		s.MRAuthors[fmt.Sprintf("platform/web!%d", iid)] = who
	}
	add := func(p *Pipeline) {
		p.Project, p.IID, p.User = "platform/web", int(p.ID-47000), "carol"
		p.SHA = fmt.Sprintf("%08x%032x", p.ID*2654435761%0xffffffff, p.ID)
		if p.Source == "" {
			p.Source = "merge_request_event"
		}
		s.Add(p)
	}
	mr := func(n int) string { return fmt.Sprintf("refs/merge-requests/%d/head", n) }
	add(&Pipeline{ID: 48231, Status: "failed", Ref: mr(50), Created: ago(50 * time.Minute), Started: ago(50 * time.Minute), Duration: 210, Commit: "Add rate limiter",
		Stages: []Stage{{"build", "success"}, {"test", "failed"}},
		Jobs:   []Job{{ID: 482310, Name: "unit-tests", Stage: "test", Status: "failed"}}})
	add(&Pipeline{ID: 48232, Status: "success", Ref: mr(50), Created: ago(25 * time.Minute), Started: ago(25 * time.Minute), Duration: 205, Commit: "Fix rate limiter test",
		Stages: []Stage{{"build", "success"}, {"test", "success"}}})
	add(&Pipeline{ID: 48233, Status: "failed", Ref: mr(51), Created: ago(40 * time.Minute), Started: ago(40 * time.Minute), Duration: 640, Commit: "Syntax highlighter layout effect",
		Stages:  []Stage{{"build", "success"}, {"workflows", "failed"}},
		Bridges: []Bridge{{7331, "merge-request", "failed", 48234, "workflows"}}})
	add(&Pipeline{ID: 48234, Source: "parent_pipeline", Upstream: 48233, Status: "failed", Ref: mr(51), Created: ago(39 * time.Minute), Started: ago(39 * time.Minute),
		Duration: 600, Commit: "Syntax highlighter layout effect", Stages: []Stage{{"build", "success"}, {"unit-test", "failed"}, {"smoke", "skipped"}},
		Jobs: []Job{{ID: 482340, Name: "pytest-unit", Stage: "unit-test", Status: "failed"}}})
	add(&Pipeline{ID: 48235, Status: "failed", Ref: mr(52), Created: ago(30 * time.Minute), Started: ago(30 * time.Minute), Duration: 120, Commit: "Backport token fix",
		Stages: []Stage{{"build", "success"}, {"test", "failed"}},
		Jobs:   []Job{{ID: 482350, Name: "lint", Stage: "test", Status: "failed"}}})
	add(&Pipeline{ID: 48236, Status: "running", Ref: mr(53), Created: ago(5 * time.Minute), Started: ago(5 * time.Minute), Commit: "Fix docs typo",
		Stages: []Stage{{"build", "success"}, {"test", "running"}}})
	// !54 failed inside its child pipeline, then passed.
	add(&Pipeline{ID: 48237, Status: "failed", Ref: mr(54), Created: ago(45 * time.Minute), Started: ago(45 * time.Minute), Duration: 500, Commit: "Speed up startup",
		Stages:  []Stage{{"build", "success"}, {"workflows", "failed"}},
		Bridges: []Bridge{{7371, "merge-request", "failed", 48238, "workflows"}}})
	add(&Pipeline{ID: 48238, Source: "parent_pipeline", Upstream: 48237, Status: "failed", Ref: mr(54), Created: ago(44 * time.Minute), Started: ago(44 * time.Minute),
		Duration: 450, Commit: "Speed up startup", Stages: []Stage{{"build", "success"}, {"unit-test", "failed"}},
		Jobs: []Job{{ID: 482380, Name: "pytest-unit", Stage: "unit-test", Status: "failed"}}})
	add(&Pipeline{ID: 48239, Status: "success", Ref: mr(54), Created: ago(15 * time.Minute), Started: ago(15 * time.Minute), Duration: 480, Commit: "Fix slow import",
		Stages:  []Stage{{"build", "success"}, {"workflows", "success"}},
		Bridges: []Bridge{{7391, "merge-request", "success", 0, "workflows"}}})
}

// AddLandingDemo adds what landed on platform/api's main branch: merge
// request !60 (failed once, then merged with a merge commit that deploys to
// platform/deploy and was tagged v2.8.0), !61 (squash-merged) and !62 (merged
// with no pipeline). The older pushes to main in Demo are direct pushes.
func AddLandingDemo(s *Server, now time.Time) {
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	const api = "platform/api"
	sha := demoSHA
	head1, head2, mergeSHA := sha("h60a"), sha("h60b"), sha("m60")
	head61, squash61, merge62 := sha("h61"), sha("s61"), sha("m62")
	s.MRs[api] = append(s.MRs[api],
		MR{60, "Fix token refresh", "feat/token", "main"},
		MR{61, "Tidy request logging", "chore/logging", "main"},
		MR{62, "Update README", "docs/readme", "main"},
	)
	for iid, who := range map[int64]string{60: "alice", 61: "bob", 62: "dave"} {
		s.MRAuthors[fmt.Sprintf("%s!%d", api, iid)] = who
	}
	s.Merged[api+"!60"] = Merged{SHA: head2, MergeSHA: mergeSHA, At: ago(2 * time.Hour), By: "carol"}
	s.Merged[api+"!61"] = Merged{SHA: head61, SquashSHA: squash61, At: ago(90 * time.Minute), By: "carol"}
	s.Merged[api+"!62"] = Merged{SHA: sha("h62"), MergeSHA: merge62, At: ago(30 * time.Minute), By: "carol"}
	s.Tags[api] = append(s.Tags[api], Tag{Name: "v2.8.0", SHA: mergeSHA})
	s.Tags["platform/cli"] = append(s.Tags["platform/cli"], Tag{Name: "v1.4.0", SHA: fmt.Sprintf("%08x%032x", 48205*2654435761%0xffffffff, 48205)})

	add := func(p *Pipeline) {
		if p.Project == "" {
			p.Project = api
		}
		p.IID = int(p.ID - 47000)
		if p.User == "" {
			p.User = "carol"
		}
		if p.Source == "" {
			p.Source = "push"
		}
		s.Add(p)
	}
	mr := func(n int) string { return fmt.Sprintf("refs/merge-requests/%d/head", n) }
	add(&Pipeline{ID: 48250, Source: "merge_request_event", Status: "failed", Ref: mr(60), SHA: head1, User: "alice", Created: ago(4 * time.Hour), Started: ago(4 * time.Hour),
		Duration: 300, Commit: "Fix token refresh", Stages: []Stage{{"build", "success"}, {"test", "failed"}},
		Jobs: []Job{{ID: 482500, Name: "unit-tests", Stage: "test", Status: "failed"}}})
	add(&Pipeline{ID: 48251, Source: "merge_request_event", Status: "success", Ref: mr(60), SHA: head2, User: "alice", Created: ago(3 * time.Hour), Started: ago(3 * time.Hour),
		Duration: 310, Commit: "Fix token refresh test", Stages: []Stage{{"build", "success"}, {"test", "success"}}})
	add(&Pipeline{ID: 48252, Status: "success", Ref: "main", SHA: mergeSHA, Created: ago(2 * time.Hour), Started: ago(2 * time.Hour), Duration: 420,
		Commit: "Merge branch 'feat/token' into 'main'", Stages: []Stage{{"build", "success"}, {"deploy", "success"}},
		Bridges: []Bridge{{7521, "deploy-staging", "success", 48253, "deploy"}}})
	add(&Pipeline{ID: 48253, Project: "platform/deploy", Source: "pipeline", Upstream: 48252, Status: "success", Ref: "main", SHA: sha("d253"), Created: ago(115 * time.Minute),
		Started: ago(115 * time.Minute), Duration: 180, Commit: "Deploy api to staging", Stages: []Stage{{"deploy", "success"}, {"verify", "success"}}})
	add(&Pipeline{ID: 48254, Source: "merge_request_event", Status: "success", Ref: mr(61), SHA: head61, User: "bob", Created: ago(100 * time.Minute), Started: ago(100 * time.Minute),
		Duration: 280, Commit: "Tidy request logging", Stages: []Stage{{"build", "success"}, {"test", "success"}}})
	add(&Pipeline{ID: 48255, Status: "success", Ref: "main", SHA: squash61, Created: ago(90 * time.Minute), Started: ago(90 * time.Minute), Duration: 400,
		Commit: "Tidy request logging", Stages: []Stage{{"build", "success"}, {"deploy", "success"}}})
	add(&Pipeline{ID: 48256, Status: "success", Ref: "v2.8.0", SHA: mergeSHA, Created: ago(time.Hour), Started: ago(time.Hour), Duration: 520,
		Commit: "Merge branch 'feat/token' into 'main'", Stages: []Stage{{"release", "success"}},
		Bridges: []Bridge{{7561, "deploy-production", "success", 48257, "release"}}})
	add(&Pipeline{ID: 48257, Source: "parent_pipeline", Upstream: 48256, Status: "success", Ref: "v2.8.0", SHA: mergeSHA, Created: ago(58 * time.Minute),
		Started: ago(58 * time.Minute), Duration: 240, Commit: "Merge branch 'feat/token' into 'main'", Stages: []Stage{{"deploy", "success"}}})
}

// demoSHA makes up a commit ID for a tag.
func demoSHA(tag string) string { return fmt.Sprintf("%x", sha1.Sum([]byte(tag))) }

// pipelineSHA is Demo's made-up commit ID for a pipeline.
func pipelineSHA(id int64) string { return fmt.Sprintf("%08x%032x", id*2654435761%0xffffffff, id) }

// AddCherryPickDemo adds commit history to AddLandingDemo's platform/api
// (call it after): main gets !60's two commits and merge commit; release/2.8
// gets both commits cherry-picked through backport merge request !131, then a
// direct push of two more commits.
func AddCherryPickDemo(s *Server, now time.Time) {
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	const api = "platform/api"
	commits := map[string]*Commit{}
	add := func(c *Commit) string { commits[c.SHA] = c; return c.SHA }
	s.Commits[api] = commits

	var main []string
	for i := int64(36); i <= 39; i++ {
		id := 48100 + i
		main = append(main, add(&Commit{SHA: pipelineSHA(id), Title: fmt.Sprintf("Refactor handler %d", i), Author: "alice", At: ago(time.Duration(60-i) * time.Hour)}))
		if i > 36 {
			s.pipelines[id].Before = pipelineSHA(id - 1)
		}
	}
	base := main[len(main)-1]
	head1 := add(&Commit{SHA: demoSHA("h60a"), Title: "Fix token refresh", Author: "alice", At: ago(4 * time.Hour), Parents: []string{base}})
	head2 := add(&Commit{SHA: demoSHA("h60b"), Title: "Fix token refresh test", Author: "alice", At: ago(3 * time.Hour), Parents: []string{head1}})
	merge := add(&Commit{SHA: demoSHA("m60"), Title: "Merge branch 'feat/token' into 'main'", Author: "carol", At: ago(2 * time.Hour), Parents: []string{base, head2}})
	squash := add(&Commit{SHA: demoSHA("s61"), Title: "Tidy request logging", Author: "bob", At: ago(90 * time.Minute), Parents: []string{merge}})
	main = append(main, head1, head2, merge, squash)
	s.pipelines[48252].Before, s.pipelines[48255].Before = base, merge
	m := s.Merged[api+"!60"]
	m.Commits = []string{head1, head2}
	s.Merged[api+"!60"] = m

	r0 := add(&Commit{SHA: demoSHA("r280"), Title: "Release 2.8.0", Author: "carol", At: ago(72 * time.Hour)})
	c1 := add(&Commit{SHA: demoSHA("c131a"), Title: "Fix token refresh", Message: "Fix token refresh\n\n(cherry picked from commit " + head1 + ")", Author: "sami", At: ago(56 * time.Minute), Parents: []string{r0}})
	c2 := add(&Commit{SHA: demoSHA("c131b"), Title: "Fix token refresh test", Message: "Fix token refresh test\n\n(cherry picked from commit " + head2 + ")", Author: "sami", At: ago(55 * time.Minute), Parents: []string{c1}})
	c3 := add(&Commit{SHA: demoSHA("c131c"), Title: "Adjust backport for 2.8 API", Author: "sami", At: ago(54 * time.Minute), Parents: []string{c2}})
	mb := add(&Commit{SHA: demoSHA("m131"), Title: "Merge branch 'backport/token' into 'release/2.8'", Author: "carol", At: ago(50 * time.Minute), Parents: []string{r0, c3}})
	p1 := add(&Commit{SHA: demoSHA("p281a"), Title: "Bump version to 2.8.1", Author: "bob", At: ago(21 * time.Minute), Parents: []string{mb}})
	p2 := add(&Commit{SHA: demoSHA("p281b"), Title: "Update changelog", Author: "bob", At: ago(20 * time.Minute), Parents: []string{p1}})
	s.History[api] = map[string][]string{"main": main, "release/2.8": {r0, c1, c2, c3, mb, p1, p2}}

	s.MRs[api] = append(s.MRs[api], MR{131, "Backport token fixes", "backport/token", "release/2.8"})
	s.MRAuthors[api+"!131"] = "sami"
	s.Merged[api+"!131"] = Merged{SHA: c3, MergeSHA: mb, At: ago(50 * time.Minute), By: "carol", Commits: []string{c1, c2, c3}}
	s.Tags[api] = append(s.Tags[api], Tag{Name: "v2.8.1", SHA: p2, Contains: []string{r0, c1, c2, c3, mb, p1}})

	s.Add(&Pipeline{ID: 48260, IID: 1260, Project: api, Source: "push", Status: "success", Ref: "release/2.8", SHA: mb, Before: r0, User: "carol",
		Created: ago(50 * time.Minute), Started: ago(50 * time.Minute), Duration: 380, Commit: "Merge branch 'backport/token' into 'release/2.8'",
		Stages: []Stage{{"build", "success"}, {"test", "success"}}})
	s.Add(&Pipeline{ID: 48262, IID: 1262, Project: api, Source: "push", Status: "success", Ref: "release/2.8", SHA: p2, Before: mb, User: "bob",
		Created: ago(20 * time.Minute), Started: ago(20 * time.Minute), Duration: 360, Commit: "Update changelog",
		Stages: []Stage{{"build", "success"}, {"test", "success"}}})
}
