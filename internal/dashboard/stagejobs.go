package dashboard

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gitlab-dashboard/internal/cache"
	"gitlab-dashboard/internal/gitlab"
)

// StageJobs breaks one row of "Where pipelines fail" down into the jobs that
// failed. Only the newest maxStageFailRuns failed pipelines are read, one
// GitLab call pair (jobs + trigger jobs) each.
type StageJobs struct {
	Stage    string `json:"stage"`
	Pipeline string `json:"pipeline,omitempty"`
	// Pipelines that failed in this stage in the range, and how many of those were read.
	Pipelines int `json:"pipelines"`
	Checked   int `json:"checked"`
	// Failures sums the job counts; a pipeline can fail in several jobs.
	Failures int           `json:"failures"`
	Jobs     []JobFailures `json:"jobs"`
	// Pipelines whose jobs couldn't be read, and those with no failed job in this stage.
	Unreadable int      `json:"unreadable,omitempty"`
	NoJobs     int      `json:"noJobs,omitempty"`
	Warnings   []string `json:"warnings,omitempty"`
}

type JobFailures struct {
	// Name is the job name; parallel and matrix jobs are folded into one name.
	Name    string `json:"name"`
	Count   int    `json:"count"` // pipelines this job failed in
	Trigger bool   `json:"trigger,omitempty"`
	// Parallel jobs: how many different shards failed, out of how many.
	// Matrix jobs: how many variants failed (ShardTotal 0).
	Shards     int         `json:"shards,omitempty"`
	ShardTotal int         `json:"shardTotal,omitempty"`
	Matrix     bool        `json:"matrix,omitempty"`
	Pipelines  []NameCount `json:"pipelines"`
	Runs       []JobRun    `json:"runs"` // newest first
}

type JobRun struct {
	FailedRun
	JobID   int64  `json:"jobId"`
	JobName string `json:"jobName"` // the failed job(s), e.g. "e2e 2/4"
	JobURL  string `json:"jobUrl"`
}

var (
	parallelJob = regexp.MustCompile(`^(.+) (\d+)/(\d+)$`)
	matrixJob   = regexp.MustCompile(`^(.+?): \[.*\]$`)
)

// jobBase folds "e2e 2/4" into ("e2e", "2", 4) and "test: [ruby, 3.2]" into
// ("test", "[ruby, 3.2]", 0). Other names come back unchanged.
func jobBase(name string) (base, shard string, total int, matrix bool) {
	if m := parallelJob.FindStringSubmatch(name); m != nil {
		t, _ := strconv.Atoi(m[3])
		return m[1], m[2], t, false
	}
	if m := matrixJob.FindStringSubmatch(name); m != nil {
		return m[1], name[len(m[1])+2:], 0, true
	}
	return name, "", 0, false
}

type failedJob struct {
	name, stage, url string
	id               int64
	trigger          bool
	// For trigger jobs: the pipeline it started (project path, id, link).
	downProject, downURL string
	downID               int64
}

// StageJobs reads the failed jobs of the range's pipelines that failed in
// stage. With pipeline set, only pipelines with that label count (the
// "By pipeline · stage" rows).
func (s *Service) StageJobs(ctx context.Context, kind, path string, w Window, ref, stage, pipeline string) (StageJobs, error) {
	sel, err := s.stageCandidates(ctx, kind, path, w, ref, stage, pipeline)
	if err != nil {
		return StageJobs{}, err
	}
	runs, labelOf := sel.runs, sel.labelOf
	out := StageJobs{Stage: stage, Pipeline: pipeline, Jobs: []JobFailures{}, Warnings: sel.warnings, Pipelines: sel.total, Checked: len(runs)}

	jobs := make([][]failedJob, len(runs))
	errs := make([]error, len(runs))
	parallel(len(runs), func(i int) { jobs[i], errs[i] = s.failedJobsOf(ctx, runs[i]) })

	type entry struct {
		jf     JobFailures
		names  map[string]int
		shards map[string]bool
	}
	byName := map[string]*entry{}
	for i, p := range runs {
		if errs[i] != nil {
			out.Unreadable++
			continue
		}
		label := labelOf(p)
		run := failedRun(p)
		// One run per job name per pipeline, even when several shards failed.
		inPipe := map[string]*JobRun{}
		var order []string
		for _, j := range jobs[i] {
			if j.stage != stage {
				continue
			}
			base, shard, total, matrix := jobBase(j.name)
			e := byName[base]
			if e == nil {
				e = &entry{jf: JobFailures{Name: base, Trigger: j.trigger, Matrix: matrix}, names: map[string]int{}, shards: map[string]bool{}}
				byName[base] = e
			}
			if shard != "" {
				e.shards[shard] = true
				e.jf.ShardTotal = max(e.jf.ShardTotal, total)
			}
			if r := inPipe[base]; r != nil {
				r.JobName += ", " + j.name
				continue
			}
			inPipe[base] = &JobRun{FailedRun: run, JobID: j.id, JobName: j.name, JobURL: j.url}
			order = append(order, base)
		}
		if len(order) == 0 {
			out.NoJobs++
		}
		for _, base := range order {
			e := byName[base]
			e.jf.Count++
			e.names[label]++
			out.Failures++
			if len(e.jf.Runs) < maxStageFailRuns {
				e.jf.Runs = append(e.jf.Runs, *inPipe[base])
			}
		}
	}
	if out.Unreadable > 0 && out.Unreadable == len(runs) {
		return StageJobs{}, firstErr(errs)
	}

	for _, e := range byName {
		e.jf.Shards = len(e.shards)
		e.jf.Pipelines = []NameCount{}
		for n, c := range e.names {
			e.jf.Pipelines = append(e.jf.Pipelines, NameCount{n, c})
		}
		sort.Slice(e.jf.Pipelines, func(i, j int) bool {
			a, b := e.jf.Pipelines[i], e.jf.Pipelines[j]
			return a.Count > b.Count || (a.Count == b.Count && a.Name < b.Name)
		})
		out.Jobs = append(out.Jobs, e.jf)
	}
	sort.Slice(out.Jobs, func(i, j int) bool {
		a, b := out.Jobs[i], out.Jobs[j]
		return a.Count > b.Count || (a.Count == b.Count && a.Name < b.Name)
	})
	return out, nil
}

type candidates struct {
	runs     []Pipeline // the newest maxStageFailRuns, newest first
	total    int
	labelOf  func(Pipeline) string
	warnings []string
}

// stageCandidates picks the failed top-level pipelines whose jobs explain a
// failed stage row.
func (s *Service) stageCandidates(ctx context.Context, kind, path string, w Window, ref, stage, pipeline string) (candidates, error) {
	out := candidates{labelOf: nameLabel}
	win, err := s.windowRuns(ctx, kind, path, w, Filter{Ref: ref})
	if err != nil {
		return out, err
	}
	out.warnings = win.warnings
	for _, p := range win.runs {
		if p.Status != "failed" || !stageFailed(p, stage) || (pipeline != "" && out.labelOf(p) != pipeline) {
			continue
		}
		out.total++
		if len(out.runs) < maxStageFailRuns {
			out.runs = append(out.runs, p)
		}
	}
	return out, nil
}

func nameLabel(p Pipeline) string {
	_, l, _ := groupKey("name", p)
	return l
}

func stageFailed(p Pipeline, stage string) bool {
	for _, st := range p.Stages {
		if st.Name == stage && st.Status == "failed" {
			return true
		}
	}
	return false
}

// failedJobsOf lists a pipeline's failed jobs and trigger jobs that count:
// allowed failures and retried attempts don't. Pipelines that finished a
// while ago are cached longer; a retry would only change them later.
func (s *Service) failedJobsOf(ctx context.Context, p Pipeline) ([]failedJob, error) {
	return s.failedJobsAt(ctx, s.cacheFor(p), p.Project.Path, p.ID)
}

func (s *Service) failedJobsAt(ctx context.Context, c *cache.Cache, project string, id int64) ([]failedJob, error) {
	return cache.Do(ctx, c, fmt.Sprintf("fj|%s|%d", project, id), func(ctx context.Context) ([]failedJob, error) {
		var (
			wg             sync.WaitGroup
			jobs           []gitlab.Job
			bridges        []gitlab.Bridge
			jobErr, brdErr error
		)
		wg.Add(2)
		go func() { defer wg.Done(); jobs, jobErr = s.gl.FailedJobs(ctx, project, id) }()
		go func() { defer wg.Done(); bridges, brdErr = s.bridgesAt(ctx, c, project, id) }()
		wg.Wait()
		if jobErr != nil {
			return nil, jobErr
		}
		out := []failedJob{}
		for _, j := range jobs {
			if j.Status == "failed" && !j.AllowFailure {
				out = append(out, failedJob{name: j.Name, stage: j.Stage, url: j.WebURL, id: j.ID})
			}
		}
		// Trigger jobs are a bonus: without them the plain jobs still show.
		if brdErr == nil {
			for _, b := range bridges {
				if b.Status == "failed" && !b.AllowFailure {
					fj := failedJob{name: b.Name, stage: b.Stage, url: b.WebURL, id: b.ID, trigger: true}
					if d := b.DownstreamPipeline; d != nil {
						fj.downID, fj.downURL, fj.downProject = d.ID, d.WebURL, s.projectOf(d.WebURL, d.ProjectID)
					}
					out = append(out, fj)
				}
			}
		}
		sort.SliceStable(out, func(i, j int) bool { return out[i].id < out[j].id })
		return out, nil
	})
}

// bridgesAt lists a pipeline's trigger jobs.
func (s *Service) bridgesAt(ctx context.Context, c *cache.Cache, project string, id int64) ([]gitlab.Bridge, error) {
	return cache.Do(ctx, c, fmt.Sprintf("br|%s|%d", project, id), func(ctx context.Context) ([]gitlab.Bridge, error) {
		return s.gl.Bridges(ctx, project, id)
	})
}

// projectOf finds a downstream pipeline's project from its link
// (<gitlab>/<group>/<project>/-/pipelines/<id>), or else its numeric project ID.
func (s *Service) projectOf(webURL string, projectID int64) string {
	if u, err := url.Parse(webURL); err == nil {
		p := strings.TrimPrefix(u.Path, strings.TrimSuffix(s.base.Path, "/"))
		if i := strings.Index(p, "/-/pipelines/"); i > 1 {
			return strings.TrimPrefix(p[:i], "/")
		}
	}
	if projectID > 0 {
		return strconv.FormatInt(projectID, 10)
	}
	return ""
}

// cacheFor picks the long cache for pipelines that finished a while ago:
// only a retry would change them now.
func (s *Service) cacheFor(p Pipeline) *cache.Cache {
	if finished(p.Status) && p.FinishedAt != nil && s.now().Sub(*p.FinishedAt) > 10*time.Minute {
		return s.long
	}
	return s.short
}

func firstErr(errs []error) error {
	var out error
	for _, e := range errs {
		if e != nil {
			out = cmpErr(out, e)
		}
	}
	return out
}

// ValidStage rejects empty, overlong or multi-line stage names.
func ValidStage(s string) bool {
	return s != "" && len(s) <= 255 && !strings.ContainsAny(s, "\x00\n\r")
}
