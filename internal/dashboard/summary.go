package dashboard

import (
	"context"
	"sort"
	"time"
)

const maxStageFailRuns = 20

// Summary counts the range's top-level pipelines by outcome and ranks the
// stages they failed in.
type Summary struct {
	Pipelines int        `json:"pipelines"`
	Passed    int        `json:"passed"` // includes passed with warnings
	Failed    int        `json:"failed"`
	Canceled  int        `json:"canceled"`
	Other     int        `json:"other"` // running, pending, manual, skipped, created, scheduled, ...
	Since     *time.Time `json:"since,omitempty"`
	Capped    bool       `json:"capped"`
	Warnings  []string   `json:"warnings,omitempty"`
	// Stages that failed in failed pipelines, most failures first.
	ByStage         []StageFailures `json:"byStage"`
	ByPipelineStage []StageFailures `json:"byPipelineStage"`
}

type StageFailures struct {
	Key      string `json:"key"`
	Stage    string `json:"stage"`
	Pipeline string `json:"pipeline,omitempty"` // only in ByPipelineStage
	Count    int    `json:"count"`
	// Which pipelines this stage failed in, most failures first (ByStage only).
	Pipelines []NameCount `json:"pipelines,omitempty"`
	// The newest failed runs, newest first.
	Runs []FailedRun `json:"runs"`
}

type NameCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type FailedRun struct {
	ID           int64      `json:"id"`
	Title        string     `json:"title"`
	Branch       string     `json:"branch,omitempty"`
	Project      string     `json:"project,omitempty"`
	MergeRequest *MRRef     `json:"mergeRequest,omitempty"`
	CreatedAt    *time.Time `json:"createdAt,omitempty"`
	WebURL       string     `json:"webUrl"`
}

func failedRun(p Pipeline) FailedRun {
	return FailedRun{ID: p.ID, Title: p.Title, Branch: orStr(p.Branch, p.Ref), Project: p.Project.Path, MergeRequest: p.MergeRequest, CreatedAt: p.CreatedAt, WebURL: p.WebURL}
}

// Summary reads the range like the grouped views do (same cache and caps).
// Only the branch/tag filter applies; the status filter never does.
func (s *Service) Summary(ctx context.Context, kind, path string, w Window, ref string) (Summary, error) {
	win, err := s.windowRuns(ctx, kind, path, w, Filter{Ref: ref})
	if err != nil {
		return Summary{}, err
	}
	out := summarize(win.runs)
	out.Since, out.Capped, out.Warnings = win.since, win.capped, win.warnings
	return out, nil
}

// summarize works on top-level pipelines, newest first.
func summarize(runs []Pipeline) Summary {
	out := Summary{Pipelines: len(runs), ByStage: []StageFailures{}, ByPipelineStage: []StageFailures{}}
	type entry struct {
		sf    StageFailures
		names map[string]int
	}
	byStage, byPair := map[string]*entry{}, map[string]*entry{}
	add := func(m map[string]*entry, key string, sf StageFailures, name string, run FailedRun) {
		e := m[key]
		if e == nil {
			e = &entry{sf: sf, names: map[string]int{}}
			m[key] = e
		}
		e.sf.Count++
		e.names[name]++
		if len(e.sf.Runs) < maxStageFailRuns {
			e.sf.Runs = append(e.sf.Runs, run)
		}
	}

	for _, p := range runs {
		switch {
		case passed(p.Status):
			out.Passed++
		case p.Status == "failed":
			out.Failed++
		case p.Status == "canceled":
			out.Canceled++
		default:
			out.Other++
		}
		if p.Status != "failed" {
			continue
		}
		_, name, _ := groupKey("name", p)
		run := failedRun(p)
		seen := map[string]bool{}
		for _, st := range p.Stages {
			// Allowed failures show as success-with-warnings, so they don't count.
			if st.Status != "failed" || seen[st.Name] {
				continue
			}
			seen[st.Name] = true
			add(byStage, "s:"+st.Name, StageFailures{Key: "s:" + st.Name, Stage: st.Name}, name, run)
			pk := "p:" + name + "\x1f" + st.Name
			add(byPair, pk, StageFailures{Key: pk, Stage: st.Name, Pipeline: name}, name, run)
		}
	}

	for _, e := range byStage {
		for n, c := range e.names {
			e.sf.Pipelines = append(e.sf.Pipelines, NameCount{n, c})
		}
		sort.Slice(e.sf.Pipelines, func(i, j int) bool {
			a, b := e.sf.Pipelines[i], e.sf.Pipelines[j]
			return a.Count > b.Count || (a.Count == b.Count && a.Name < b.Name)
		})
		out.ByStage = append(out.ByStage, e.sf)
	}
	for _, e := range byPair {
		out.ByPipelineStage = append(out.ByPipelineStage, e.sf)
	}
	rank := func(l []StageFailures) {
		sort.Slice(l, func(i, j int) bool {
			a, b := l[i], l[j]
			if a.Count != b.Count {
				return a.Count > b.Count
			}
			if a.Pipeline != b.Pipeline {
				return a.Pipeline < b.Pipeline
			}
			return a.Stage < b.Stage
		})
	}
	rank(out.ByStage)
	rank(out.ByPipelineStage)
	return out
}
