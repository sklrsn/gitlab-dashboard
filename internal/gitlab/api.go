package gitlab

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const pipelineFields = `
fragment PipelineFields on Pipeline {
  id iid name status source ref sha path createdAt startedAt finishedAt duration
  detailedStatus { group label }
  user { username name avatarUrl }
  commit { title }
  project { fullPath name webUrl }
  upstream { id path project { fullPath } }
  downstream { count }
  stages { nodes { name detailedStatus { group label } } }
}`

const projectPipelinesQuery = `
query ProjectPipelines($fullPath: ID!, $first: Int!, $after: String, $ref: String, $status: PipelineStatusEnum) {
  project(fullPath: $fullPath) {
    pipelines(first: $first, after: $after, ref: $ref, status: $status) {
      pageInfo { hasNextPage endCursor }
      nodes { ...PipelineFields }
    }
  }
}` + pipelineFields

const downstreamQuery = `
query PipelineDownstream($fullPath: ID!, $iid: ID!) {
  project(fullPath: $fullPath) {
    pipeline(iid: $iid) {
      downstream(first: 100) { nodes { ...PipelineFields } }
    }
  }
}` + pipelineFields

type Status struct {
	Group string `json:"group"`
	Label string `json:"label"`
}

type Pipeline struct {
	ID             string     `json:"id"`
	IID            string     `json:"iid"`
	Name           string     `json:"name"`
	Status         string     `json:"status"`
	Source         string     `json:"source"`
	Ref            string     `json:"ref"`
	SHA            string     `json:"sha"`
	Path           string     `json:"path"`
	CreatedAt      *time.Time `json:"createdAt"`
	StartedAt      *time.Time `json:"startedAt"`
	FinishedAt     *time.Time `json:"finishedAt"`
	Duration       *int       `json:"duration"`
	DetailedStatus Status     `json:"detailedStatus"`
	User           *struct {
		Username  string `json:"username"`
		Name      string `json:"name"`
		AvatarURL string `json:"avatarUrl"`
	} `json:"user"`
	Commit *struct {
		Title string `json:"title"`
	} `json:"commit"`
	Project struct {
		FullPath string `json:"fullPath"`
		Name     string `json:"name"`
		WebURL   string `json:"webUrl"`
	} `json:"project"`
	Upstream *struct {
		ID      string `json:"id"`
		Path    string `json:"path"`
		Project struct {
			FullPath string `json:"fullPath"`
		} `json:"project"`
	} `json:"upstream"`
	Downstream struct {
		Count int `json:"count"`
	} `json:"downstream"`
	Stages struct {
		Nodes []struct {
			Name           string `json:"name"`
			DetailedStatus Status `json:"detailedStatus"`
		} `json:"nodes"`
	} `json:"stages"`
}

// NumericID extracts 123 from "gid://gitlab/Ci::Pipeline/123".
func NumericID(gid string) int64 {
	n, _ := strconv.ParseInt(gid[strings.LastIndexByte(gid, '/')+1:], 10, 64)
	return n
}

type PipelineFilter struct {
	Ref    string
	Status string // GraphQL PipelineStatusEnum value, e.g. "FAILED"
}

type PipelinePage struct {
	Pipelines   []Pipeline
	HasNextPage bool
	EndCursor   string
}

func (c *Client) ProjectPipelines(ctx context.Context, fullPath string, first int, after string, f PipelineFilter) (PipelinePage, error) {
	vars := map[string]any{"fullPath": fullPath, "first": first}
	if after != "" {
		vars["after"] = after
	}
	if f.Ref != "" {
		vars["ref"] = f.Ref
	}
	if f.Status != "" {
		vars["status"] = f.Status
	}
	var data struct {
		Project *struct {
			Pipelines struct {
				PageInfo struct {
					HasNextPage bool   `json:"hasNextPage"`
					EndCursor   string `json:"endCursor"`
				} `json:"pageInfo"`
				Nodes []Pipeline `json:"nodes"`
			} `json:"pipelines"`
		} `json:"project"`
	}
	if err := c.GraphQL(ctx, "ProjectPipelines", projectPipelinesQuery, vars, &data); err != nil {
		return PipelinePage{}, err
	}
	if data.Project == nil {
		return PipelinePage{}, &Error{Status: 404, Message: "project " + fullPath + " not found, or the token can't see it"}
	}
	p := data.Project.Pipelines
	return PipelinePage{Pipelines: p.Nodes, HasNextPage: p.PageInfo.HasNextPage, EndCursor: p.PageInfo.EndCursor}, nil
}

func (c *Client) Downstream(ctx context.Context, fullPath, iid string) ([]Pipeline, error) {
	var data struct {
		Project *struct {
			Pipeline *struct {
				Downstream struct {
					Nodes []Pipeline `json:"nodes"`
				} `json:"downstream"`
			} `json:"pipeline"`
		} `json:"project"`
	}
	if err := c.GraphQL(ctx, "PipelineDownstream", downstreamQuery, map[string]any{"fullPath": fullPath, "iid": iid}, &data); err != nil {
		return nil, err
	}
	if data.Project == nil || data.Project.Pipeline == nil {
		return nil, &Error{Status: 404, Message: "pipeline not found, or the token can't see it"}
	}
	return data.Project.Pipeline.Downstream.Nodes, nil
}

// Bridge is a trigger job that starts a child or multi-project pipeline.
type Bridge struct {
	ID                 int64  `json:"id"`
	Name               string `json:"name"`
	Stage              string `json:"stage"`
	Status             string `json:"status"`
	AllowFailure       bool   `json:"allow_failure"`
	WebURL             string `json:"web_url"`
	DownstreamPipeline *struct {
		ID        int64      `json:"id"`
		ProjectID int64      `json:"project_id"`
		Ref       string     `json:"ref"`
		SHA       string     `json:"sha"`
		Status    string     `json:"status"`
		WebURL    string     `json:"web_url"`
		CreatedAt *time.Time `json:"created_at"`
	} `json:"downstream_pipeline"`
}

func (c *Client) Bridges(ctx context.Context, fullPath string, pipelineID int64) ([]Bridge, error) {
	var out []Bridge
	q := url.Values{"per_page": {"100"}}
	err := c.REST(ctx, "projects/"+ProjectID(fullPath)+"/pipelines/"+strconv.FormatInt(pipelineID, 10)+"/bridges", q, &out)
	return out, err
}

// Job is a CI job of a pipeline (trigger jobs are Bridges).
type Job struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Stage        string `json:"stage"`
	Status       string `json:"status"`
	AllowFailure bool   `json:"allow_failure"`
	WebURL       string `json:"web_url"`
}

// FailedJobs lists a pipeline's failed jobs, latest attempts only (GitLab
// leaves retried attempts out unless asked).
func (c *Client) FailedJobs(ctx context.Context, fullPath string, pipelineID int64) ([]Job, error) {
	var out []Job
	q := url.Values{"scope[]": {"failed"}, "per_page": {"100"}}
	err := c.REST(ctx, "projects/"+ProjectID(fullPath)+"/pipelines/"+strconv.FormatInt(pipelineID, 10)+"/jobs", q, &out)
	return out, err
}

type Project struct {
	ID                int64  `json:"id"`
	PathWithNamespace string `json:"path_with_namespace"`
	NameWithNamespace string `json:"name_with_namespace"`
	WebURL            string `json:"web_url"`
	DefaultBranch     string `json:"default_branch"`
}

// GroupProjects lists non-archived projects in a group and its subgroups, most recently active first.
func (c *Client) GroupProjects(ctx context.Context, groupPath string, limit int) ([]Project, error) {
	var out []Project
	q := url.Values{
		"include_subgroups": {"true"},
		"archived":          {"false"},
		"order_by":          {"last_activity_at"},
		"sort":              {"desc"},
		"simple":            {"true"},
		"per_page":          {strconv.Itoa(limit)},
	}
	err := c.REST(ctx, "groups/"+ProjectID(groupPath)+"/projects", q, &out)
	return out, err
}

type Group struct {
	ID       int64  `json:"id"`
	FullPath string `json:"full_path"`
	FullName string `json:"full_name"`
	WebURL   string `json:"web_url"`
}

func (c *Client) SearchGroups(ctx context.Context, search string, limit int) ([]Group, error) {
	var out []Group
	q := url.Values{"all_available": {"true"}, "order_by": {"path"}, "per_page": {strconv.Itoa(limit)}}
	if search != "" {
		q.Set("search", search)
	}
	err := c.REST(ctx, "groups", q, &out)
	return out, err
}

func (c *Client) SearchProjects(ctx context.Context, search string, limit int) ([]Project, error) {
	var out []Project
	q := url.Values{
		"simple":   {"true"},
		"archived": {"false"},
		"order_by": {"last_activity_at"},
		"per_page": {strconv.Itoa(limit)},
	}
	if search == "" {
		q.Set("membership", "true")
	} else {
		q.Set("search", search)
		q.Set("search_namespaces", "true")
	}
	err := c.REST(ctx, "projects", q, &out)
	return out, err
}

// GetGroup returns one group's display name and URL.
func (c *Client) GetGroup(ctx context.Context, fullPath string) (Group, error) {
	var out Group
	err := c.REST(ctx, "groups/"+ProjectID(fullPath), url.Values{"with_projects": {"false"}}, &out)
	return out, err
}

// GetProject returns one project's display name and URL.
func (c *Client) GetProject(ctx context.Context, fullPath string) (Project, error) {
	var out Project
	err := c.REST(ctx, "projects/"+ProjectID(fullPath), nil, &out)
	return out, err
}

// RESTPipeline is the short pipeline record from the REST list endpoint.
type RESTPipeline struct {
	ID        int64      `json:"id"`
	IID       int64      `json:"iid"`
	Name      string     `json:"name"`
	Status    string     `json:"status"`
	Source    string     `json:"source"`
	Ref       string     `json:"ref"`
	SHA       string     `json:"sha"`
	WebURL    string     `json:"web_url"`
	CreatedAt *time.Time `json:"created_at"`
}

// PipelinesByName lists a project's pipelines with this exact name, newest first.
func (c *Client) PipelinesByName(ctx context.Context, fullPath, name string, page, perPage int) ([]RESTPipeline, error) {
	var out []RESTPipeline
	q := url.Values{
		"name":     {name},
		"order_by": {"id"},
		"sort":     {"desc"},
		"page":     {strconv.Itoa(page)},
		"per_page": {strconv.Itoa(perPage)},
	}
	err := c.REST(ctx, "projects/"+ProjectID(fullPath)+"/pipelines", q, &out)
	return out, err
}

type MergeRequest struct {
	IID          int64  `json:"iid"`
	Title        string `json:"title"`
	SourceBranch string `json:"source_branch"`
	TargetBranch string `json:"target_branch"`
	WebURL       string `json:"web_url"`
	Author       *User  `json:"author"`
	// Set once merged: the merge request's head, and the commit it landed as
	// (a merge commit, a squash commit, or the head itself when fast-forwarded).
	State           string     `json:"state"`
	SHA             string     `json:"sha"`
	MergeCommitSHA  string     `json:"merge_commit_sha"`
	SquashCommitSHA string     `json:"squash_commit_sha"`
	MergedAt        *time.Time `json:"merged_at"`
	MergedBy        *User      `json:"merged_by"`
}

// User is a GitLab user as REST endpoints embed it.
type User struct {
	Username  string `json:"username"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url"`
}

// MergedMRs lists merge requests merged into target, updated since since, newest first.
func (c *Client) MergedMRs(ctx context.Context, fullPath, target string, since time.Time) ([]MergeRequest, error) {
	var out []MergeRequest
	q := url.Values{
		"state":         {"merged"},
		"target_branch": {target},
		"updated_after": {since.UTC().Format(time.RFC3339)},
		"order_by":      {"updated_at"},
		"sort":          {"desc"},
		"per_page":      {"100"},
	}
	err := c.REST(ctx, "projects/"+ProjectID(fullPath)+"/merge_requests", q, &out)
	return out, err
}

// CommitMRs lists the merge requests that contain a commit.
func (c *Client) CommitMRs(ctx context.Context, fullPath, sha string) ([]MergeRequest, error) {
	var out []MergeRequest
	err := c.REST(ctx, "projects/"+ProjectID(fullPath)+"/repository/commits/"+url.PathEscape(sha)+"/merge_requests", nil, &out)
	return out, err
}

// MRPipelines lists a merge request's pipelines, newest first.
func (c *Client) MRPipelines(ctx context.Context, fullPath string, iid int64) ([]RESTPipeline, error) {
	var out []RESTPipeline
	q := url.Values{"per_page": {"50"}}
	err := c.REST(ctx, "projects/"+ProjectID(fullPath)+"/merge_requests/"+strconv.FormatInt(iid, 10)+"/pipelines", q, &out)
	return out, err
}

type Commit struct {
	ID            string     `json:"id"`
	ShortID       string     `json:"short_id"`
	Title         string     `json:"title"`
	Message       string     `json:"message"`
	AuthorName    string     `json:"author_name"`
	AuthoredDate  *time.Time `json:"authored_date"`
	CommittedDate *time.Time `json:"committed_date"`
	ParentIDs     []string   `json:"parent_ids"`
	WebURL        string     `json:"web_url"`
}

// Commits lists commits newest first. ref is a branch, tag, commit or a
// range "from..to" (the commits in to that aren't in from); since, when
// set, leaves out older commits.
func (c *Client) Commits(ctx context.Context, fullPath, ref string, since time.Time, n int) ([]Commit, error) {
	var out []Commit
	q := url.Values{"ref_name": {ref}, "per_page": {strconv.Itoa(n)}}
	if !since.IsZero() {
		q.Set("since", since.UTC().Format(time.RFC3339))
	}
	err := c.REST(ctx, "projects/"+ProjectID(fullPath)+"/repository/commits", q, &out)
	return out, err
}

// CommitBranches names the branches that contain a commit.
func (c *Client) CommitBranches(ctx context.Context, fullPath, sha string) ([]string, error) {
	return c.commitRefs(ctx, fullPath, sha, "branch")
}

type Branch struct {
	Name   string `json:"name"`
	Commit struct {
		ID            string     `json:"id"`
		CommittedDate *time.Time `json:"committed_date"`
	} `json:"commit"`
}

// RecentBranches lists a project's most recently updated branches.
func (c *Client) RecentBranches(ctx context.Context, fullPath string, n int) ([]Branch, error) {
	var out []Branch
	q := url.Values{"sort": {"updated_desc"}, "per_page": {strconv.Itoa(n)}}
	err := c.REST(ctx, "projects/"+ProjectID(fullPath)+"/repository/branches", q, &out)
	return out, err
}

// PipelineDetail is one pipeline as the single-pipeline endpoint gives it.
type PipelineDetail struct {
	RESTPipeline
	BeforeSHA string `json:"before_sha"`
}

func (c *Client) GetPipeline(ctx context.Context, fullPath string, id int64) (PipelineDetail, error) {
	var out PipelineDetail
	err := c.REST(ctx, "projects/"+ProjectID(fullPath)+"/pipelines/"+strconv.FormatInt(id, 10), nil, &out)
	return out, err
}

func (c *Client) GetCommit(ctx context.Context, fullPath, sha string) (Commit, error) {
	var out Commit
	err := c.REST(ctx, "projects/"+ProjectID(fullPath)+"/repository/commits/"+url.PathEscape(sha), nil, &out)
	return out, err
}

// CommitTags names the tags that contain a commit.
func (c *Client) CommitTags(ctx context.Context, fullPath, sha string) ([]string, error) {
	return c.commitRefs(ctx, fullPath, sha, "tag")
}

func (c *Client) commitRefs(ctx context.Context, fullPath, sha, typ string) ([]string, error) {
	var refs []struct {
		Type string `json:"type"`
		Name string `json:"name"`
	}
	q := url.Values{"type": {typ}, "per_page": {"20"}}
	if err := c.REST(ctx, "projects/"+ProjectID(fullPath)+"/repository/commits/"+url.PathEscape(sha)+"/refs", q, &refs); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(refs))
	for _, r := range refs {
		out = append(out, r.Name)
	}
	return out, nil
}

// Tags lists a project's most recently updated tags.
func (c *Client) Tags(ctx context.Context, fullPath string, n int) ([]string, error) {
	var tags []struct {
		Name string `json:"name"`
	}
	q := url.Values{"order_by": {"updated"}, "sort": {"desc"}, "per_page": {strconv.Itoa(n)}}
	if err := c.REST(ctx, "projects/"+ProjectID(fullPath)+"/repository/tags", q, &tags); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		out = append(out, t.Name)
	}
	return out, nil
}

// PipelinesFor lists a project's pipelines for a commit or a ref, newest first.
func (c *Client) PipelinesFor(ctx context.Context, fullPath, sha, ref string, n int) ([]RESTPipeline, error) {
	var out []RESTPipeline
	q := url.Values{"order_by": {"id"}, "sort": {"desc"}, "per_page": {strconv.Itoa(n)}}
	if sha != "" {
		q.Set("sha", sha)
	}
	if ref != "" {
		q.Set("ref", ref)
	}
	err := c.REST(ctx, "projects/"+ProjectID(fullPath)+"/pipelines", q, &out)
	return out, err
}

// MergeRequestsByIID fetches up to 100 of a project's merge requests by IID.
func (c *Client) MergeRequestsByIID(ctx context.Context, fullPath string, iids []int64) ([]MergeRequest, error) {
	var out []MergeRequest
	q := url.Values{"per_page": {"100"}}
	for _, iid := range iids {
		q.Add("iids[]", strconv.FormatInt(iid, 10))
	}
	err := c.REST(ctx, "projects/"+ProjectID(fullPath)+"/merge_requests", q, &out)
	return out, err
}
