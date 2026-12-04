package dashboard

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"time"

	"gitlab-dashboard/internal/cache"
	"gitlab-dashboard/internal/gitlab"
)

const (
	// maxLandings is how many landings one branch lists.
	maxLandings = 50
	// tagsChecked is how many recently updated tags tell tag pipelines apart.
	tagsChecked = 100
	// Trace limits: pipeline tree depth and size, tags and pipelines per commit.
	maxTraceDepth = 3
	maxTraceNodes = 40
	maxTraceTags  = 5
	maxTraceRuns  = 5
)

// LandedReport is the "What landed" section: push pipelines on branches in
// the range, one per landing (a merge or a direct push), by branch.
type LandedReport struct {
	Landings int            `json:"landings"`
	Since    *time.Time     `json:"since,omitempty"`
	Capped   bool           `json:"capped"`
	Warnings []string       `json:"warnings,omitempty"`
	Branches []LandedBranch `json:"branches"` // default branches first, then most landings
}

type LandedBranch struct {
	Project string     `json:"project"`
	Branch  string     `json:"branch"`
	Default bool       `json:"default,omitempty"`
	Landed  int        `json:"landed"`
	Failed  int        `json:"failed"` // landings whose pipeline failed
	LastAt  *time.Time `json:"lastAt,omitempty"`
}

// Landing is one push pipeline on a branch and how its commit got there.
type Landing struct {
	ID        int64      `json:"id"`
	SHA       string     `json:"sha"`
	Title     string     `json:"title"`
	Status    string     `json:"status"`
	WebURL    string     `json:"webUrl"`
	CreatedAt *time.Time `json:"createdAt,omitempty"`
	User      *User      `json:"user,omitempty"` // who pushed or merged
	MR        *LandedMR  `json:"mr,omitempty"`   // nil: a direct push
}

type LandedMR struct {
	IID          int64      `json:"iid"`
	Title        string     `json:"title"`
	WebURL       string     `json:"webUrl"`
	SourceBranch string     `json:"sourceBranch"`
	TargetBranch string     `json:"targetBranch"`
	Author       *User      `json:"author,omitempty"`
	MergedBy     *User      `json:"mergedBy,omitempty"`
	MergedAt     *time.Time `json:"mergedAt,omitempty"`
	SHA          string     `json:"sha,omitempty"` // the merge request's head
	// How it landed: "merge", "squash" or "fast-forward".
	How string `json:"how,omitempty"`
}

type BranchLandings struct {
	Project  string    `json:"project"`
	Branch   string    `json:"branch"`
	Total    int       `json:"total"`
	Landings []Landing `json:"landings"` // newest first, up to maxLandings
	// Merge requests merged into the branch in the range with no push pipeline
	// for the commit they landed as (e.g. [skip ci]).
	NoPipeline []LandedMR `json:"noPipeline,omitempty"`
	// MRUnknown is set when the merged merge requests couldn't be read, so
	// landings can't be told apart from direct pushes.
	MRUnknown bool `json:"mrUnknown,omitempty"`
}

// Landed builds the folded summary and branch list. It reads only the
// pipelines the range already holds, plus each project's recent tags (cached)
// to leave tag pipelines out.
func (s *Service) Landed(ctx context.Context, kind, path string, w Window, ref string) (LandedReport, error) {
	runs, win, err := s.landingRuns(ctx, kind, path, w, ref)
	if err != nil {
		return LandedReport{}, err
	}
	defaults := s.defaultBranches(ctx, kind, path)
	out := LandedReport{Since: win.since, Capped: win.capped, Warnings: win.warnings, Branches: []LandedBranch{}}
	idx := map[string]int{}
	for _, p := range runs {
		k := p.Project.Path + "\x1f" + p.Ref
		i, ok := idx[k]
		if !ok {
			i = len(out.Branches)
			idx[k] = i
			out.Branches = append(out.Branches, LandedBranch{Project: p.Project.Path, Branch: p.Ref, Default: defaults[p.Project.Path] == p.Ref, LastAt: p.CreatedAt})
		}
		b := &out.Branches[i]
		b.Landed++
		if p.Status == "failed" {
			b.Failed++
		}
		out.Landings++
	}
	sort.SliceStable(out.Branches, func(i, j int) bool {
		a, b := out.Branches[i], out.Branches[j]
		if a.Default != b.Default {
			return a.Default
		}
		if a.Landed != b.Landed {
			return a.Landed > b.Landed
		}
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		return a.Branch < b.Branch
	})
	return out, nil
}

// landingRuns returns the range's top-level push pipelines on branches, newest first.
func (s *Service) landingRuns(ctx context.Context, kind, path string, w Window, ref string) ([]Pipeline, window, error) {
	win, err := s.windowRuns(ctx, kind, path, w, Filter{Ref: ref})
	if err != nil {
		return nil, win, err
	}
	projects := map[string]bool{}
	for _, p := range win.runs {
		if p.Source == "push" {
			projects[p.Project.Path] = true
		}
	}
	tags := s.tagSets(ctx, projects)
	var out []Pipeline
	for _, p := range win.runs {
		if p.Source == "push" && p.Ref != "" && !tags[p.Project.Path][p.Ref] {
			out = append(out, p)
		}
	}
	return out, win, nil
}

// tagSets reads each project's recently updated tag names (cached). A
// project whose tags can't be read gets none: its tag pipelines then show as
// branches, which is better than failing the section.
func (s *Service) tagSets(ctx context.Context, projects map[string]bool) map[string]map[string]bool {
	list := make([]string, 0, len(projects))
	for p := range projects {
		list = append(list, p)
	}
	sets := make([]map[string]bool, len(list))
	parallel(len(list), func(i int) {
		names, err := cache.Do(ctx, s.long, "tg|"+list[i], func(ctx context.Context) ([]string, error) {
			return s.gl.Tags(ctx, list[i], tagsChecked)
		})
		set := map[string]bool{}
		if err == nil {
			for _, n := range names {
				set[n] = true
			}
		}
		sets[i] = set
	})
	out := make(map[string]map[string]bool, len(list))
	for i, p := range list {
		out[p] = sets[i]
	}
	return out
}

// defaultBranches maps project paths to their default branch (cached).
func (s *Service) defaultBranches(ctx context.Context, kind, path string) map[string]string {
	out := map[string]string{}
	if kind == "group" {
		ps, err := s.groupProjects(ctx, path)
		if err == nil {
			for _, p := range ps {
				out[p.PathWithNamespace] = p.DefaultBranch
			}
		}
		return out
	}
	p, err := cache.Do(ctx, s.long, "pj|"+path, func(ctx context.Context) (gitlab.Project, error) {
		return s.gl.GetProject(ctx, path)
	})
	if err == nil {
		out[path] = p.DefaultBranch
	}
	return out
}

// BranchLandings lists one branch's landings in the range and which merge
// request each came from, read when the branch is opened.
func (s *Service) BranchLandings(ctx context.Context, kind, path string, w Window, ref, project, branch string) (BranchLandings, error) {
	runs, win, err := s.landingRuns(ctx, kind, path, w, ref)
	if err != nil {
		return BranchLandings{}, err
	}
	out := BranchLandings{Project: project, Branch: branch, Landings: []Landing{}}
	var mine []Pipeline
	for _, p := range runs {
		if p.Project.Path == project && p.Ref == branch {
			mine = append(mine, p)
		}
	}
	out.Total = len(mine)
	if len(mine) > maxLandings {
		mine = mine[:maxLandings]
	}

	since := s.now()
	if w.Span > 0 {
		since = since.Add(-w.Span)
	} else if win.since != nil {
		since = *win.since
	}
	mrs, err := cache.Do(ctx, s.short, fmt.Sprintf("mm|%s|%s|%d", project, branch, since.Unix()/60), func(ctx context.Context) ([]gitlab.MergeRequest, error) {
		return s.gl.MergedMRs(ctx, project, branch, since)
	})
	if err != nil {
		out.MRUnknown = true
	}
	bySHA, how := mrsBySHA(mrs)
	used := map[int64]bool{}
	for _, p := range mine {
		l := Landing{ID: p.ID, SHA: p.SHA, Title: orStr(p.CommitTitle, p.Title), Status: p.Status, WebURL: p.WebURL, CreatedAt: p.CreatedAt, User: p.User}
		if mr := bySHA[p.SHA]; mr != nil {
			l.MR = s.landedMR(mr, how[p.SHA])
			used[mr.IID] = true
		}
		out.Landings = append(out.Landings, l)
	}
	for i := range mrs {
		mr := &mrs[i]
		if !used[mr.IID] && mr.MergedAt != nil && !mr.MergedAt.Before(since) {
			out.NoPipeline = append(out.NoPipeline, *s.landedMR(mr, ""))
		}
	}
	return out, nil
}

// mrsBySHA indexes merged merge requests by the commit they landed as.
func mrsBySHA(mrs []gitlab.MergeRequest) (map[string]*gitlab.MergeRequest, map[string]string) {
	by, how := map[string]*gitlab.MergeRequest{}, map[string]string{}
	set := func(sha, h string, mr *gitlab.MergeRequest) {
		if sha != "" && by[sha] == nil {
			by[sha], how[sha] = mr, h
		}
	}
	for i := range mrs {
		mr := &mrs[i]
		set(mr.SquashCommitSHA, "squash", mr)
		set(mr.MergeCommitSHA, "merge", mr)
	}
	// A fast-forward merge lands the head itself; only when nothing else matched.
	for i := range mrs {
		set(mrs[i].SHA, "fast-forward", &mrs[i])
	}
	return by, how
}

func (s *Service) landedMR(mr *gitlab.MergeRequest, how string) *LandedMR {
	return &LandedMR{IID: mr.IID, Title: mr.Title, WebURL: absURL(s.base, mr.WebURL), SourceBranch: mr.SourceBranch, TargetBranch: mr.TargetBranch,
		Author: s.user(mr.Author), MergedBy: s.user(mr.MergedBy), MergedAt: mr.MergedAt, SHA: mr.SHA, How: how}
}

func (s *Service) user(u *gitlab.User) *User {
	if u == nil || u.Username == "" {
		return nil
	}
	return &User{Username: u.Username, Name: u.Name, AvatarURL: absURL(s.base, u.AvatarURL)}
}

// Trace follows one commit from where it came from to the pipelines it ran:
// its merge request and that merge request's tries, the pipelines on the
// commit with their child and downstream pipelines, and the tags containing
// it with their pipelines.
type Trace struct {
	Project string      `json:"project"`
	Commit  TraceCommit `json:"commit"`
	MR      *TraceMR    `json:"mr,omitempty"` // nil: pushed directly
	Runs    []TraceNode `json:"runs"`         // pipelines on the commit, newest first
	Tags    []TraceTag  `json:"tags"`
	// Cherry-picks: where this commit was picked from, and where it was picked to.
	CherryFrom []TraceOrigin `json:"cherryFrom,omitempty"`
	CherryTo   []TraceCherry `json:"cherryTo,omitempty"`
	Notes      []string      `json:"notes,omitempty"` // parts that couldn't be read
}

type TraceCommit struct {
	SHA        string     `json:"sha"`
	Title      string     `json:"title"`
	Author     string     `json:"author,omitempty"`
	AuthoredAt *time.Time `json:"authoredAt,omitempty"`
	WebURL     string     `json:"webUrl,omitempty"`
}

type TraceMR struct {
	LandedMR
	Tries []TraceTry `json:"tries"` // oldest first, the newest maxMRTries
	More  int        `json:"more,omitempty"`
}

type TraceTry struct {
	ID      int64            `json:"id"`
	Status  string           `json:"status"`
	WebURL  string           `json:"webUrl"`
	Failure *PipelineFailure `json:"failure,omitempty"`
}

type TraceTag struct {
	Name string     `json:"name"`
	Run  *TraceNode `json:"run,omitempty"` // the tag's newest pipeline
}

// TraceNode is a pipeline with the pipelines it started.
type TraceNode struct {
	ID           int64       `json:"id"`
	Title        string      `json:"title"`
	TriggerJob   string      `json:"triggerJob,omitempty"`
	Project      string      `json:"project"`
	CrossProject bool        `json:"crossProject,omitempty"`
	Source       string      `json:"source,omitempty"`
	Ref          string      `json:"ref,omitempty"`
	Status       string      `json:"status"`
	WebURL       string      `json:"webUrl"`
	CreatedAt    *time.Time  `json:"createdAt,omitempty"`
	FailedStages []string    `json:"failedStages,omitempty"`
	Children     []TraceNode `json:"children,omitempty"`
	// Limited: the pipeline couldn't be read (not started, or a project the token can't see).
	Limited bool `json:"limited,omitempty"`
}

// CommitTrace traces sha in project. iid names the merge request it came from
// when the caller already knows (from BranchLandings); 0 looks it up.
func (s *Service) CommitTrace(ctx context.Context, project, sha string, iid int64) (Trace, error) {
	key := fmt.Sprintf("tr|%s|%s|%d", project, sha, iid)
	return cache.Do(ctx, s.short, key, func(ctx context.Context) (Trace, error) {
		c, err := s.gl.GetCommit(ctx, project, sha)
		if err != nil {
			return Trace{}, err
		}
		out := Trace{Project: project, Runs: []TraceNode{}, Tags: []TraceTag{},
			Commit: TraceCommit{SHA: c.ID, Title: c.Title, Author: c.AuthorName, AuthoredAt: c.AuthoredDate, WebURL: c.WebURL}}
		if out.Commit.SHA == "" {
			out.Commit.SHA = sha
		}
		full := out.Commit.SHA
		committed := s.now()
		if c.CommittedDate != nil {
			committed = *c.CommittedDate
		} else if c.AuthoredDate != nil {
			committed = *c.AuthoredDate
		}

		var (
			mrs               []gitlab.MergeRequest
			runs              []gitlab.RESTPipeline
			tags, branches    []string
			mrErr, rErr, tErr error
			partial           bool
		)
		parallel(5, func(i int) {
			switch i {
			case 0:
				mrs, mrErr = s.gl.CommitMRs(ctx, project, full)
			case 1:
				runs, rErr = s.gl.PipelinesFor(ctx, project, full, "", 20) // children share the commit
			case 2:
				tags, tErr = s.gl.CommitTags(ctx, project, full)
			case 3:
				if from := cherryFrom(c.Message); len(from) > 0 {
					out.CherryFrom = s.cherryOrigins(ctx, project, from)
				}
			case 4:
				branches, _ = s.gl.CommitBranches(ctx, project, full)
				out.CherryTo, partial = s.cherryPickedTo(ctx, project, full, committed, branches)
			}
		})
		if partial {
			out.Notes = append(out.Notes, fmt.Sprintf("Cherry-picks were looked for on the %d most recently updated branches only.", maxCherryBranches))
		}

		if mrErr != nil {
			out.Notes = append(out.Notes, "Couldn't read which merge request this commit came from.")
		} else if mr := pickMR(mrs, full, iid); mr != nil {
			_, how := mrsBySHA([]gitlab.MergeRequest{*mr})
			out.MR = &TraceMR{LandedMR: *s.landedMR(mr, how[full]), Tries: []TraceTry{}}
			s.traceTries(ctx, project, out.MR)
		}

		budget := &nodeBudget{left: maxTraceNodes}
		if rErr != nil {
			out.Notes = append(out.Notes, "Couldn't read the pipelines on this commit.")
		}
		isTag := map[string]bool{}
		for _, t := range tags {
			isTag[t] = true
		}
		for _, p := range runs {
			if mrRef.MatchString(p.Ref) || isTag[p.Ref] || p.Source == "parent_pipeline" {
				continue // listed with the merge request, under the tag, or under its parent
			}
			if len(out.Runs) == maxTraceRuns {
				break
			}
			out.Runs = append(out.Runs, s.traceNode(ctx, project, p, budget))
		}

		if tErr != nil {
			out.Notes = append(out.Notes, "Couldn't read the tags containing this commit.")
		}
		if len(tags) > maxTraceTags {
			tags = tags[:maxTraceTags]
		}
		tagRuns := make([][]gitlab.RESTPipeline, len(tags))
		parallel(len(tags), func(i int) { tagRuns[i], _ = s.gl.PipelinesFor(ctx, project, "", tags[i], maxTraceRuns) })
		for i, t := range tags {
			tt := TraceTag{Name: t}
			for _, p := range tagRuns[i] {
				if p.Source != "parent_pipeline" { // the newest top-level one
					n := s.traceNode(ctx, project, p, budget)
					tt.Run = &n
					break
				}
			}
			out.Tags = append(out.Tags, tt)
		}
		if budget.left <= 0 {
			out.Notes = append(out.Notes, fmt.Sprintf("Showing the first %d pipelines of the tree.", maxTraceNodes))
		}
		return out, nil
	})
}

// pickMR picks the merge request a commit landed through: the one named by
// iid, else one that landed as this commit, else the first merged one.
func pickMR(mrs []gitlab.MergeRequest, sha string, iid int64) *gitlab.MergeRequest {
	var merged *gitlab.MergeRequest
	for i := range mrs {
		mr := &mrs[i]
		if iid != 0 && mr.IID == iid {
			return mr
		}
		if mr.MergeCommitSHA == sha || mr.SquashCommitSHA == sha {
			return mr
		}
		if merged == nil && mr.State == "merged" {
			merged = mr
		}
	}
	return merged
}

func (s *Service) traceTries(ctx context.Context, project string, mr *TraceMR) {
	ps, err := s.gl.MRPipelines(ctx, project, mr.IID)
	if err != nil {
		return
	}
	if len(ps) > maxMRTries {
		mr.More = len(ps) - maxMRTries
		ps = ps[:maxMRTries]
	}
	tries := make([]TraceTry, len(ps))
	parallel(len(ps), func(i int) {
		p := ps[i]
		t := TraceTry{ID: p.ID, Status: p.Status, WebURL: absURL(s.base, p.WebURL)}
		if p.Status == "failed" {
			f := s.explainFailure(ctx, Pipeline{ID: p.ID, Status: p.Status, Project: ProjectRef{Path: project}})
			t.Failure = &f
		}
		tries[len(ps)-1-i] = t // oldest first
	})
	mr.Tries = tries
}

type nodeBudget struct{ left int }

func (s *Service) traceNode(ctx context.Context, project string, p gitlab.RESTPipeline, budget *nodeBudget) TraceNode {
	budget.left--
	n := TraceNode{ID: p.ID, Title: p.Ref, Project: project, Source: p.Source, Ref: p.Ref, Status: p.Status, WebURL: absURL(s.base, p.WebURL), CreatedAt: p.CreatedAt}
	pl := Pipeline{ID: p.ID, IID: strconv.FormatInt(p.IID, 10), Status: p.Status, Project: ProjectRef{Path: project}}
	n.Children = s.traceChildren(ctx, pl, 1, budget)
	return n
}

func (s *Service) traceChildren(ctx context.Context, p Pipeline, depth int, budget *nodeBudget) []TraceNode {
	if depth > maxTraceDepth || budget.left <= 0 || p.IID == "" || p.ID == 0 {
		return nil
	}
	kids, err := s.Children(ctx, p.Project.Path, p.IID, p.ID)
	if err != nil {
		return nil
	}
	var out []TraceNode
	for _, k := range kids {
		if budget.left <= 0 {
			break
		}
		budget.left--
		n := TraceNode{ID: k.ID, Title: k.Title, TriggerJob: k.TriggerJob, Project: k.Project.Path, CrossProject: k.CrossProject,
			Source: k.Source, Ref: k.Ref, Status: k.Status, WebURL: k.WebURL, CreatedAt: k.CreatedAt, Limited: k.Limited}
		if k.Status == "failed" {
			n.FailedStages = failedStages(k)
		}
		if !k.Limited {
			n.Children = s.traceChildren(ctx, k, depth+1, budget)
		}
		out = append(out, n)
	}
	return out
}
