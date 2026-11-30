package dashboard

import (
	"context"
	"sort"
	"strconv"
	"sync"

	"gitlab-dashboard/internal/cache"
)

const (
	// maxTriggerDepth is how many pipeline levels a failed trigger job is followed.
	maxTriggerDepth = 3
	// maxTriggerReads caps the child pipelines read for one trigger job row.
	maxTriggerReads = 60
)

// TriggerChildren explains a failed trigger job: where the pipelines it
// started failed. A child that only failed through its own trigger job is
// followed down, up to maxTriggerDepth levels.
type TriggerChildren struct {
	Job   string `json:"job"`
	Stage string `json:"stage"`
	// Child pipelines started by the failed trigger jobs, and how many of them couldn't be read.
	Children   int `json:"children"`
	Unreadable int `json:"unreadable,omitempty"`
	// Stages that failed in those pipelines (or their own children), most first.
	Stages []ChildStage `json:"stages"`
	// Per run of the trigger job (keyed by pipeline ID): where its child failed.
	Runs map[string]ChildFailure `json:"runs"`
}

type ChildStage struct {
	Stage string      `json:"stage"`
	Count int         `json:"count"` // child pipelines that failed in this stage
	Jobs  []NameCount `json:"jobs"`
}

type ChildFailure struct {
	ChildID  int64  `json:"childId,omitempty"`
	ChildURL string `json:"childUrl,omitempty"`
	// The pipeline where a real job failed: the child, or one of its own
	// children (Depth > 1).
	LeafID  int64  `json:"leafId,omitempty"`
	LeafURL string `json:"leafUrl,omitempty"`
	Depth   int    `json:"depth,omitempty"`
	Stage   string `json:"stage,omitempty"`
	Job     string `json:"job,omitempty"`
	JobURL  string `json:"jobUrl,omitempty"`
	// Other failed jobs in the same pipeline(s).
	More int `json:"more,omitempty"`
	// Why nothing more is known: "not started", "unreadable", "no failed job".
	Note string `json:"note,omitempty"`
}

// leaf is a pipeline with a real (non-trigger) job failure.
type leaf struct {
	depth int
	pid   int64
	url   string
	jobs  []failedJob
}

// TriggerChildren reads the children of the failed trigger jobs named job
// (folded name, as in StageJobs) in the runs behind one failing stage row.
func (s *Service) TriggerChildren(ctx context.Context, kind, path string, w Window, ref, stage, pipeline, job string) (TriggerChildren, error) {
	sel, err := s.stageCandidates(ctx, kind, path, w, ref, stage, pipeline)
	if err != nil {
		return TriggerChildren{}, err
	}
	out := TriggerChildren{Job: job, Stage: stage, Stages: []ChildStage{}, Runs: map[string]ChildFailure{}}

	jobs := make([][]failedJob, len(sel.runs))
	errs := make([]error, len(sel.runs))
	parallel(len(sel.runs), func(i int) { jobs[i], errs[i] = s.failedJobsOf(ctx, sel.runs[i]) })

	// The trigger jobs to follow, per run.
	type start struct {
		run int
		fj  failedJob
		c   *cache.Cache
	}
	var starts []start
	for i, p := range sel.runs {
		if errs[i] != nil {
			continue
		}
		for _, j := range jobs[i] {
			if base, _, _, _ := jobBase(j.name); j.trigger && j.stage == stage && base == job {
				starts = append(starts, start{i, j, s.cacheFor(p)})
			}
		}
	}

	budget := &readBudget{left: maxTriggerReads}
	leaves := make([][]leaf, len(starts))
	notes := make([]string, len(starts))
	parallel(len(starts), func(k int) {
		st := starts[k]
		if st.fj.downID == 0 || st.fj.downProject == "" {
			notes[k] = "not started"
			return
		}
		leaves[k], notes[k] = s.followTrigger(ctx, st.c, st.fj.downProject, st.fj.downID, st.fj.downURL, 1, budget)
	})

	type agg struct {
		count int
		jobs  map[string]int
	}
	byStage := map[string]*agg{}
	for k, st := range starts {
		key := strconv.FormatInt(sel.runs[st.run].ID, 10)
		if _, seen := out.Runs[key]; seen {
			continue // several trigger jobs of this name in one run: the first explains it
		}
		out.Children++
		cf := ChildFailure{ChildID: st.fj.downID, ChildURL: st.fj.downURL, Note: notes[k]}
		if notes[k] == "unreadable" {
			out.Unreadable++
		}
		if ls := leaves[k]; len(ls) > 0 {
			first := ls[0]
			j := first.jobs[0]
			cf.LeafID, cf.LeafURL, cf.Depth, cf.Stage, cf.Job, cf.JobURL = first.pid, first.url, first.depth, j.stage, j.name, j.url
			for _, l := range ls {
				cf.More += len(l.jobs)
				// Each failed pipeline counts once per stage, each job once per pipeline.
				seenStage, seenJob := map[string]bool{}, map[string]bool{}
				for _, fj := range l.jobs {
					a := byStage[fj.stage]
					if a == nil {
						a = &agg{jobs: map[string]int{}}
						byStage[fj.stage] = a
					}
					if !seenStage[fj.stage] {
						seenStage[fj.stage] = true
						a.count++
					}
					if base, _, _, _ := jobBase(fj.name); !seenJob[fj.stage+"\x1f"+base] {
						seenJob[fj.stage+"\x1f"+base] = true
						a.jobs[base]++
					}
				}
			}
			cf.More--
		}
		out.Runs[key] = cf
	}
	for name, a := range byStage {
		cs := ChildStage{Stage: name, Count: a.count, Jobs: []NameCount{}}
		for n, c := range a.jobs {
			cs.Jobs = append(cs.Jobs, NameCount{n, c})
		}
		sort.Slice(cs.Jobs, func(i, j int) bool {
			x, y := cs.Jobs[i], cs.Jobs[j]
			return x.Count > y.Count || (x.Count == y.Count && x.Name < y.Name)
		})
		out.Stages = append(out.Stages, cs)
	}
	sort.Slice(out.Stages, func(i, j int) bool {
		x, y := out.Stages[i], out.Stages[j]
		return x.Count > y.Count || (x.Count == y.Count && x.Stage < y.Stage)
	})
	return out, nil
}

type readBudget struct {
	mu   sync.Mutex
	left int
}

func (b *readBudget) take() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.left <= 0 {
		return false
	}
	b.left--
	return true
}

// followTrigger returns the pipelines under (and including) one child where a
// real job failed. A child that only failed through trigger jobs is followed
// into those, down to maxTriggerDepth.
func (s *Service) followTrigger(ctx context.Context, c *cache.Cache, project string, id int64, webURL string, depth int, budget *readBudget) ([]leaf, string) {
	if !budget.take() {
		return nil, "unreadable"
	}
	jobs, err := s.failedJobsAt(ctx, c, project, id)
	if err != nil {
		return nil, "unreadable"
	}
	var real, triggers []failedJob
	for _, j := range jobs {
		if j.trigger {
			triggers = append(triggers, j)
		} else {
			real = append(real, j)
		}
	}
	if len(real) > 0 {
		return []leaf{{pid: id, url: webURL, depth: depth, jobs: real}}, ""
	}
	if depth >= maxTriggerDepth || len(triggers) == 0 {
		return nil, "no failed job"
	}
	var out []leaf
	note := "no failed job"
	for _, t := range triggers {
		if t.downID == 0 || t.downProject == "" {
			continue
		}
		ls, n := s.followTrigger(ctx, c, t.downProject, t.downID, t.downURL, depth+1, budget)
		out = append(out, ls...)
		if n == "unreadable" {
			note = n
		}
	}
	if len(out) > 0 {
		return out, ""
	}
	return nil, note
}
