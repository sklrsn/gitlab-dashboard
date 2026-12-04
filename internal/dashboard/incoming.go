package dashboard

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"gitlab-dashboard/internal/cache"
	"gitlab-dashboard/internal/gitlab"
)

const (
	// maxIncoming caps the commits listed for one merge or push.
	maxIncoming = 100
	// maxCherryBranches caps the branches searched for cherry-picks of a commit.
	maxCherryBranches = 20
	maxCherryOrigins  = 3
)

// cherryLine is the line git cherry-pick -x and GitLab's Cherry-pick button
// add to the new commit's message.
var cherryLine = regexp.MustCompile(`\(cherry picked from commit ([0-9a-fA-F]{7,40})\)`)

// Incoming lists the commits one landing (a merge or a push) brought onto its
// branch: those between the branch's head before the push and after it.
type Incoming struct {
	Project  string           `json:"project"`
	Pipeline int64            `json:"pipeline"`
	SHA      string           `json:"sha"`
	Commits  []IncomingCommit `json:"commits"` // newest first
	More     bool             `json:"more,omitempty"`
	// NewBranch: the push created the branch, so only its newest commit is listed.
	NewBranch bool `json:"newBranch,omitempty"`
}

type IncomingCommit struct {
	SHA        string     `json:"sha"`
	Title      string     `json:"title"`
	Author     string     `json:"author,omitempty"`
	AuthoredAt *time.Time `json:"authoredAt,omitempty"`
	WebURL     string     `json:"webUrl,omitempty"`
	Merge      bool       `json:"merge,omitempty"`      // joins two lines of history
	CherryFrom []string   `json:"cherryFrom,omitempty"` // commits it was cherry-picked from
	MR         *LandedMR  `json:"mr,omitempty"`         // the merge request it came in with
}

// IncomingCommits lists what a landing's pipeline brought in. mrIID names the
// merge request it landed through, if known. A landing never changes, so the
// answer is cached long.
func (s *Service) IncomingCommits(ctx context.Context, project string, pipeline, mrIID int64) (Incoming, error) {
	key := fmt.Sprintf("in|%s|%d|%d", project, pipeline, mrIID)
	return cache.Do(ctx, s.long, key, func(ctx context.Context) (Incoming, error) {
		pd, err := s.gl.GetPipeline(ctx, project, pipeline)
		if err != nil {
			return Incoming{}, err
		}
		out := Incoming{Project: project, Pipeline: pipeline, SHA: pd.SHA, Commits: []IncomingCommit{}}
		var commits []gitlab.Commit
		if strings.Trim(pd.BeforeSHA, "0") == "" {
			// A new branch has no "before": list just the commit pushed.
			c, err := s.gl.GetCommit(ctx, project, pd.SHA)
			if err != nil {
				return Incoming{}, err
			}
			commits, out.NewBranch = []gitlab.Commit{c}, true
		} else {
			commits, err = s.gl.Commits(ctx, project, pd.BeforeSHA+".."+pd.SHA, time.Time{}, maxIncoming+1)
			if err != nil {
				return Incoming{}, err
			}
			if len(commits) > maxIncoming {
				commits, out.More = commits[:maxIncoming], true
			}
		}

		var mr *LandedMR
		if mrIID > 0 {
			if mrs, err := s.gl.MergeRequestsByIID(ctx, project, []int64{mrIID}); err == nil && len(mrs) > 0 {
				mr = s.landedMR(&mrs[0], "")
			}
		}
		for _, c := range commits {
			ic := IncomingCommit{SHA: c.ID, Title: c.Title, Author: c.AuthorName, AuthoredAt: c.AuthoredDate,
				WebURL: absURL(s.base, c.WebURL), Merge: len(c.ParentIDs) > 1, CherryFrom: cherryFrom(c.Message), MR: mr}
			out.Commits = append(out.Commits, ic)
		}
		return out, nil
	})
}

func cherryFrom(msg string) []string {
	var out []string
	for _, m := range cherryLine.FindAllStringSubmatch(msg, maxCherryOrigins) {
		out = append(out, strings.ToLower(m[1]))
	}
	return out
}

// TraceOrigin is a commit the traced commit was cherry-picked from.
type TraceOrigin struct {
	SHA      string    `json:"sha"`
	Title    string    `json:"title,omitempty"`
	WebURL   string    `json:"webUrl,omitempty"`
	Branches []string  `json:"branches,omitempty"`
	MR       *LandedMR `json:"mr,omitempty"`
	Missing  bool      `json:"missing,omitempty"` // not in this project, or can't be read
}

// TraceCherry is a cherry-pick of the traced commit on another branch.
type TraceCherry struct {
	Branch string     `json:"branch"`
	SHA    string     `json:"sha"`
	Title  string     `json:"title"`
	At     *time.Time `json:"at,omitempty"`
	WebURL string     `json:"webUrl,omitempty"`
}

// cherryOrigins describes the commits sha was cherry-picked from.
func (s *Service) cherryOrigins(ctx context.Context, project string, shas []string) []TraceOrigin {
	out := make([]TraceOrigin, len(shas))
	parallel(len(shas), func(i int) {
		o := TraceOrigin{SHA: shas[i]}
		c, err := s.gl.GetCommit(ctx, project, shas[i])
		if err != nil {
			o.Missing = true
			out[i] = o
			return
		}
		o.SHA, o.Title, o.WebURL = c.ID, c.Title, absURL(s.base, c.WebURL)
		o.Branches, _ = s.gl.CommitBranches(ctx, project, c.ID)
		if len(o.Branches) > 5 {
			o.Branches = o.Branches[:5]
		}
		if mrs, err := s.gl.CommitMRs(ctx, project, c.ID); err == nil {
			if mr := pickMR(mrs, c.ID, 0); mr != nil {
				o.MR = s.landedMR(mr, "")
			}
		}
		out[i] = o
	})
	return out
}

// cherryPickedTo finds cherry-picks of sha (committed at since) on the
// project's recently updated branches that don't already contain it, by the
// "(cherry picked from commit …)" line. One call per branch, cached.
func (s *Service) cherryPickedTo(ctx context.Context, project, sha string, since time.Time, own []string) ([]TraceCherry, bool) {
	branches, err := cache.Do(ctx, s.short, "rb|"+project, func(ctx context.Context) ([]gitlab.Branch, error) {
		return s.gl.RecentBranches(ctx, project, 50)
	})
	if err != nil {
		return nil, false
	}
	skip := map[string]bool{}
	for _, b := range own {
		skip[b] = true
	}
	var cands []string
	for _, b := range branches {
		if skip[b.Name] || (b.Commit.CommittedDate != nil && b.Commit.CommittedDate.Before(since)) {
			continue // has the commit itself, or nothing new since it
		}
		cands = append(cands, b.Name)
	}
	partial := false
	if len(cands) > maxCherryBranches {
		cands, partial = cands[:maxCherryBranches], true
	}
	found := make([][]TraceCherry, len(cands))
	parallel(len(cands), func(i int) {
		key := fmt.Sprintf("cb|%s|%s|%d", project, cands[i], since.Unix())
		cs, err := cache.Do(ctx, s.short, key, func(ctx context.Context) ([]gitlab.Commit, error) {
			return s.gl.Commits(ctx, project, cands[i], since, 100)
		})
		if err != nil {
			return
		}
		for _, c := range cs {
			for _, from := range cherryFrom(c.Message) {
				if strings.HasPrefix(sha, from) {
					found[i] = append(found[i], TraceCherry{Branch: cands[i], SHA: c.ID, Title: c.Title, At: c.CommittedDate, WebURL: absURL(s.base, c.WebURL)})
				}
			}
		}
	})
	var out []TraceCherry
	seen := map[string]bool{}
	for _, f := range found {
		for _, c := range f {
			if !seen[c.SHA] { // a cherry-pick merged on into another branch shows once
				seen[c.SHA] = true
				out = append(out, c)
			}
		}
	}
	return out, partial
}
