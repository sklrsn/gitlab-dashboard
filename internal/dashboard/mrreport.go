package dashboard

import (
	"context"
	"sort"
	"strconv"
	"time"
)

const (
	// maxMRFailures caps the failed pipelines explained for one branch.
	maxMRFailures = 60
	// maxMRTries is how many of a merge request's newest tries are listed.
	maxMRTries = 10
	// maxRetryReads caps the pipelines read to find child stages for the retry ranking.
	maxRetryReads = 100
)

// MRReport counts the merge requests that ran pipelines in the range, by
// target branch. A merge request is passing, failing or other by its latest
// pipeline in the range.
type MRReport struct {
	MergeRequests int `json:"mergeRequests"`
	Passing       int `json:"passing"`
	Failing       int `json:"failing"`
	Other         int `json:"other"`
	Pipelines     int `json:"pipelines"`
	// Of the passing merge requests: passed with no failed try before, or
	// needed retries, and the failed tries those had before passing.
	PassedFirstTry  int        `json:"passedFirstTry"`
	NeededRetries   int        `json:"neededRetries"`
	FailsBeforePass int        `json:"failsBeforePass"`
	Since           *time.Time `json:"since,omitempty"`
	Capped          bool       `json:"capped"`
	Warnings        []string   `json:"warnings,omitempty"`
	Branches        []MRBranch `json:"branches"` // most failing first
	// Authors of the passing merge requests: who needed retries, most failed tries first.
	Authors []MRAuthor `json:"authors"`
}

type MRBranch struct {
	Target          string   `json:"target"` // "" when the merge request couldn't be read
	MergeRequests   int      `json:"mergeRequests"`
	Passing         int      `json:"passing"`
	Failing         int      `json:"failing"`
	Other           int      `json:"other"`
	Pipelines       int      `json:"pipelines"`
	FailedPipelines int      `json:"failedPipelines"`
	NeededRetries   int      `json:"neededRetries"`
	FailsBeforePass int      `json:"failsBeforePass"`
	Items           []MRItem `json:"items"` // failing first, then most recent
}

type MRItem struct {
	IID          int64      `json:"iid"`
	Title        string     `json:"title,omitempty"`
	SourceBranch string     `json:"sourceBranch,omitempty"`
	WebURL       string     `json:"webUrl,omitempty"`
	Project      string     `json:"project"`
	Status       string     `json:"status"` // latest pipeline's
	Runs         int        `json:"runs"`
	Failed       int        `json:"failed"`
	LastAt       *time.Time `json:"lastAt,omitempty"`
	LatestID     int64      `json:"latestId"`
	LatestURL    string     `json:"latestUrl"`
	// Stages that failed in the latest pipeline, from its stage results.
	FailedStages []string `json:"failedStages,omitempty"`
	// Failed tries before the latest passing one (0 when it isn't passing).
	FailsBeforePass int `json:"failsBeforePass"`
	// The newest maxMRTries tries, oldest first.
	Tries  []MRTry `json:"tries"`
	Author *User   `json:"author,omitempty"`
}

type MRAuthor struct {
	User            *User `json:"user,omitempty"` // nil when the merge request couldn't be read
	Passing         int   `json:"passing"`
	PassedFirstTry  int   `json:"passedFirstTry"`
	NeededRetries   int   `json:"neededRetries"`
	FailsBeforePass int   `json:"failsBeforePass"`
}

type MRTry struct {
	ID           int64    `json:"id"`
	Status       string   `json:"status"`
	WebURL       string   `json:"webUrl"`
	FailedStages []string `json:"failedStages,omitempty"`
}

// MergeRequests builds the "Merge requests" section. With ref set, only
// merge requests from or into that branch count: merge request pipelines run
// on refs/merge-requests/N/..., so an exact ref filter would match none.
func (s *Service) MergeRequests(ctx context.Context, kind, path string, w Window, ref string) (MRReport, error) {
	win, err := s.windowRuns(ctx, kind, path, w, Filter{})
	if err != nil {
		return MRReport{}, err
	}
	out := mrReport(win.runs, ref)
	out.Since, out.Capped, out.Warnings = win.since, win.capped, win.warnings
	return out, nil
}

func mrBucket(status string) string {
	switch {
	case passed(status):
		return "passing"
	case status == "failed":
		return "failing"
	}
	return "other"
}

// mrGroup is one merge request's pipelines in the range, newest first.
type mrGroup struct {
	target string
	pipes  []Pipeline
}

// mrGroups splits the range's top-level merge request pipelines (newest
// first) by merge request, most recently active first.
func mrGroups(runs []Pipeline, ref string) []mrGroup {
	type mrKey struct {
		project string
		iid     int64
	}
	idx := map[mrKey]int{}
	var out []mrGroup
	for _, p := range runs {
		mr := p.MergeRequest
		if mr == nil || (ref != "" && mr.SourceBranch != ref && mr.TargetBranch != ref) {
			continue
		}
		k := mrKey{p.Project.Path, mr.IID}
		i, ok := idx[k]
		if !ok {
			i = len(out)
			idx[k] = i
			out = append(out, mrGroup{target: mr.TargetBranch})
		}
		out[i].pipes = append(out[i].pipes, p)
	}
	return out
}

// failedBeforePass returns the failed pipelines that came before the latest
// passing one, oldest first; nil when no pipeline passed.
func (g mrGroup) failedBeforePass() []Pipeline {
	pass := -1
	for i, p := range g.pipes {
		if passed(p.Status) {
			pass = i
			break
		}
	}
	if pass < 0 {
		return nil
	}
	var out []Pipeline
	for i := len(g.pipes) - 1; i > pass; i-- {
		if g.pipes[i].Status == "failed" {
			out = append(out, g.pipes[i])
		}
	}
	return out
}

func failedStages(p Pipeline) []string {
	var out []string
	seen := map[string]bool{}
	for _, st := range p.Stages {
		if st.Status == "failed" && !seen[st.Name] {
			seen[st.Name] = true
			out = append(out, st.Name)
		}
	}
	return out
}

// mrReport works on top-level pipelines, newest first.
func mrReport(runs []Pipeline, ref string) MRReport {
	out := MRReport{Branches: []MRBranch{}, Authors: []MRAuthor{}}
	byTarget := map[string]*MRBranch{}
	byAuthor := map[string]*MRAuthor{}
	for _, g := range mrGroups(runs, ref) {
		last := g.pipes[0]
		mr := last.MergeRequest
		it := MRItem{IID: mr.IID, Title: mr.Title, SourceBranch: mr.SourceBranch, WebURL: mr.WebURL, Project: last.Project.Path,
			Status: last.Status, LastAt: last.CreatedAt, LatestID: last.ID, LatestURL: last.WebURL, Runs: len(g.pipes), Tries: []MRTry{}, Author: mr.Author}
		if last.Status == "failed" {
			it.FailedStages = failedStages(last)
		}
		for i := len(g.pipes) - 1; i >= 0; i-- {
			p := g.pipes[i]
			if p.Status == "failed" {
				it.Failed++
			}
			if i < maxMRTries {
				t := MRTry{ID: p.ID, Status: p.Status, WebURL: p.WebURL}
				if p.Status == "failed" {
					t.FailedStages = failedStages(p)
				}
				it.Tries = append(it.Tries, t)
			}
		}
		fb := g.failedBeforePass()
		it.FailsBeforePass = len(fb)

		b := byTarget[g.target]
		if b == nil {
			b = &MRBranch{Target: g.target, Items: []MRItem{}}
			byTarget[g.target] = b
		}
		b.MergeRequests++
		b.Pipelines += it.Runs
		b.FailedPipelines += it.Failed
		out.Pipelines += it.Runs
		out.MergeRequests++
		switch mrBucket(it.Status) {
		case "passing":
			b.Passing++
			out.Passing++
			ak := ""
			if mr.Author != nil {
				ak = mr.Author.Username
			}
			a := byAuthor[ak]
			if a == nil {
				a = &MRAuthor{User: mr.Author}
				byAuthor[ak] = a
			}
			a.Passing++
			a.FailsBeforePass += len(fb)
			if len(fb) == 0 {
				a.PassedFirstTry++
			} else {
				a.NeededRetries++
			}
			if len(fb) == 0 {
				out.PassedFirstTry++
			} else {
				b.NeededRetries++
				b.FailsBeforePass += len(fb)
				out.NeededRetries++
				out.FailsBeforePass += len(fb)
			}
		case "failing":
			b.Failing++
			out.Failing++
		default:
			b.Other++
			out.Other++
		}
		b.Items = append(b.Items, it)
	}
	for _, a := range byAuthor {
		out.Authors = append(out.Authors, *a)
	}
	sort.Slice(out.Authors, func(i, j int) bool {
		a, b := out.Authors[i], out.Authors[j]
		if a.FailsBeforePass != b.FailsBeforePass {
			return a.FailsBeforePass > b.FailsBeforePass
		}
		if a.NeededRetries != b.NeededRetries {
			return a.NeededRetries > b.NeededRetries
		}
		if a.Passing != b.Passing {
			return a.Passing > b.Passing
		}
		if (a.User == nil) != (b.User == nil) {
			return b.User == nil // unknown author last
		}
		return a.User != nil && a.User.Username < b.User.Username
	})
	for _, b := range byTarget {
		sort.SliceStable(b.Items, func(i, j int) bool {
			fi, fj := b.Items[i].Status == "failed", b.Items[j].Status == "failed"
			if fi != fj {
				return fi
			}
			return b.Items[i].LatestID > b.Items[j].LatestID
		})
		out.Branches = append(out.Branches, *b)
	}
	sort.Slice(out.Branches, func(i, j int) bool {
		a, b := out.Branches[i], out.Branches[j]
		if a.Failing != b.Failing {
			return a.Failing > b.Failing
		}
		if a.MergeRequests != b.MergeRequests {
			return a.MergeRequests > b.MergeRequests
		}
		if (a.Target == "") != (b.Target == "") {
			return b.Target == "" // unknown target last among equals
		}
		return a.Target < b.Target
	})
	return out
}

// PipelineFailure says where a pipeline failed: its first failed job, and
// for a trigger job, where the pipeline it started failed.
type PipelineFailure struct {
	Stage   string        `json:"stage,omitempty"`
	Job     string        `json:"job,omitempty"`
	JobURL  string        `json:"jobUrl,omitempty"`
	Trigger bool          `json:"trigger,omitempty"`
	Child   *ChildFailure `json:"child,omitempty"`
	More    int           `json:"more,omitempty"` // other failed jobs in this pipeline
	Note    string        `json:"note,omitempty"`
}

// MRFailures explains the failed tries of one target branch's merge
// requests (newest first, up to maxMRFailures), keyed by pipeline ID. It's
// read when the branch is opened.
func (s *Service) MRFailures(ctx context.Context, kind, path string, w Window, ref, target string) (map[string]PipelineFailure, error) {
	win, err := s.windowRuns(ctx, kind, path, w, Filter{})
	if err != nil {
		return nil, err
	}
	var ps []Pipeline
	for _, g := range mrGroups(win.runs, ref) {
		if g.target != target {
			continue
		}
		for i, p := range g.pipes {
			if p.Status == "failed" && i < maxMRTries {
				ps = append(ps, p)
			}
		}
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].ID > ps[j].ID })
	if len(ps) > maxMRFailures {
		ps = ps[:maxMRFailures]
	}
	res := make([]PipelineFailure, len(ps))
	parallel(len(ps), func(i int) { res[i] = s.explainFailure(ctx, ps[i]) })
	out := make(map[string]PipelineFailure, len(ps))
	for i, p := range ps {
		out[strconv.FormatInt(p.ID, 10)] = res[i]
	}
	return out, nil
}

func (s *Service) explainFailure(ctx context.Context, p Pipeline) PipelineFailure {
	jobs, err := s.failedJobsOf(ctx, p)
	if err != nil {
		return PipelineFailure{Note: "unreadable"}
	}
	if len(jobs) == 0 {
		return PipelineFailure{Note: "no failed job"}
	}
	// Prefer a real job over a trigger job: it's the more direct cause.
	j := jobs[0]
	for _, x := range jobs {
		if !x.trigger {
			j = x
			break
		}
	}
	out := PipelineFailure{Stage: j.stage, Job: j.name, JobURL: j.url, Trigger: j.trigger, More: len(jobs) - 1}
	if j.trigger {
		cf := ChildFailure{ChildID: j.downID, ChildURL: j.downURL}
		if j.downID == 0 || j.downProject == "" {
			cf.Note = "not started"
		} else {
			leaves, note := s.followTrigger(ctx, s.cacheFor(p), j.downProject, j.downID, j.downURL, 1, &readBudget{left: maxTriggerDepth * 4})
			cf.Note = note
			if len(leaves) > 0 {
				l := leaves[0]
				cf.LeafID, cf.LeafURL, cf.Depth = l.pid, l.url, l.depth
				cf.Stage, cf.Job, cf.JobURL = l.jobs[0].stage, l.jobs[0].name, l.jobs[0].url
				for _, x := range leaves {
					cf.More += len(x.jobs)
				}
				cf.More--
			}
		}
		out.Child = &cf
	}
	return out
}

// MRRetries ranks the stages that failed in merge requests' failed tries
// before they passed. A trigger stage counts as the child pipeline's stage
// that failed, which takes reading the children (cached), so this is its
// own request.
type MRRetries struct {
	Runs    int         `json:"runs"`
	Stages  []NameCount `json:"stages"`
	Partial bool        `json:"partial,omitempty"` // some trigger stages couldn't be followed
}

func (s *Service) MRRetries(ctx context.Context, kind, path string, w Window, ref string) (MRRetries, error) {
	win, err := s.windowRuns(ctx, kind, path, w, Filter{})
	if err != nil {
		return MRRetries{}, err
	}
	var ps []Pipeline
	for _, g := range mrGroups(win.runs, ref) {
		ps = append(ps, g.failedBeforePass()...)
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].ID > ps[j].ID })
	out := MRRetries{Runs: len(ps), Stages: []NameCount{}}
	stages := make([][]string, len(ps))
	oks := make([]bool, len(ps))
	reads := 0
	follow := make([]bool, len(ps))
	for i, p := range ps {
		if p.ChildCount > 0 && reads < maxRetryReads {
			follow[i] = true
			reads++
		}
	}
	parallel(len(ps), func(i int) {
		if follow[i] {
			stages[i], oks[i] = s.deepFailedStages(ctx, ps[i])
		} else {
			stages[i], oks[i] = failedStages(ps[i]), ps[i].ChildCount == 0
		}
	})
	counts := map[string]int{}
	for i := range ps {
		out.Partial = out.Partial || !oks[i]
		for _, st := range stages[i] {
			counts[st]++
		}
	}
	for n, c := range counts {
		out.Stages = append(out.Stages, NameCount{n, c})
	}
	sort.Slice(out.Stages, func(i, j int) bool {
		a, b := out.Stages[i], out.Stages[j]
		return a.Count > b.Count || (a.Count == b.Count && a.Name < b.Name)
	})
	return out, nil
}

// deepFailedStages lists a pipeline's failed stages, with a stage that failed
// only through trigger jobs replaced by the stages that failed in the
// pipelines those started. ok is false when a trigger couldn't be followed.
func (s *Service) deepFailedStages(ctx context.Context, p Pipeline) (stages []string, ok bool) {
	base := failedStages(p)
	jobs, err := s.failedJobsOf(ctx, p)
	if err != nil {
		return base, false
	}
	real := map[string]bool{}
	trig := map[string][]failedJob{}
	for _, j := range jobs {
		if j.trigger {
			trig[j.stage] = append(trig[j.stage], j)
		} else {
			real[j.stage] = true
		}
	}
	seen := map[string]bool{}
	add := func(st string) {
		if !seen[st] {
			seen[st] = true
			stages = append(stages, st)
		}
	}
	ok = true
	for _, st := range base {
		ts := trig[st]
		if len(ts) == 0 || real[st] {
			add(st)
			continue
		}
		found := false
		for _, t := range ts {
			if t.downID == 0 || t.downProject == "" {
				continue
			}
			leaves, _ := s.followTrigger(ctx, s.cacheFor(p), t.downProject, t.downID, t.downURL, 1, &readBudget{left: maxTriggerDepth * 4})
			for _, l := range leaves {
				for _, j := range l.jobs {
					add(j.stage)
					found = true
				}
			}
		}
		if !found {
			add(st)
			ok = false
		}
	}
	return stages, ok
}
