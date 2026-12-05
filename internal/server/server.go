// Package server exposes the read-only dashboard API and the embedded UI.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"gitlab-dashboard/internal/config"
	"gitlab-dashboard/internal/dashboard"
	"gitlab-dashboard/internal/gitlab"
	"gitlab-dashboard/internal/visitors"
)

type Server struct {
	cfg      *config.Config
	svc      *dashboard.Service
	ui       fs.FS
	logo     []byte
	log      *slog.Logger
	visitors *visitors.Tracker

	blockFile    *visitors.BlockFile // nil until StartBlocklist, and without BLOCKLIST_FILE
	blockFailing bool
	blockKick    chan struct{} // a new abuser: write the block list now
}

func New(cfg *config.Config, svc *dashboard.Service, ui fs.FS, log *slog.Logger) (*Server, error) {
	s := &Server{cfg: cfg, svc: svc, ui: ui, log: log}
	// Visitors and abusers are kept in memory; host names come from reverse
	// DNS, in the background.
	s.visitors = visitors.New(visitors.NewMemory(visitors.MaxAddresses), visitors.NewMemoryAbusers(visitors.MaxAbusers), net.DefaultResolver.LookupAddr)
	if cfg.MaxTabs > 0 && cfg.MaxReloads > 0 && len(cfg.BlockDurations) > 0 {
		s.visitors.Limits = visitors.Limits{MaxTabs: cfg.MaxTabs, MaxReloads: cfg.MaxReloads, BlockFor: cfg.BlockDurations}
	}
	if svc != nil {
		s.visitors.GitLabCalls = svc.GitLabCallsPerMinute
	}
	var never *visitors.PrefixFile
	if cfg.WhitelistFile != "" {
		never = visitors.NewPrefixFile(cfg.WhitelistFile, func(err error) { log.Warn("whitelist file", "err", err) })
		never.Recheck = cfg.WhitelistSyncInterval
	}
	// Trusted proxies and whitelisted addresses are never blocked: without
	// TRUSTED_PROXIES every visitor looks like the proxy, which mustn't be blocked.
	s.blockKick = make(chan struct{}, 1)
	s.visitors.OnNewEpisode = func() {
		select {
		case s.blockKick <- struct{}{}:
		default: // a write is already due
		}
	}
	s.visitors.NeverBlock = func(ip string) bool {
		a, err := netip.ParseAddr(ip)
		return err == nil && (s.trusted(a.Unmap()) || (never != nil && never.Contains(a)))
	}
	if cfg.LogoFile != "" {
		b, err := os.ReadFile(cfg.LogoFile)
		if err != nil {
			return nil, err
		}
		s.logo = b
	}
	return s, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /api/config", s.handleConfig)
	mux.HandleFunc("GET /api/scopes", s.handleScopes)
	mux.HandleFunc("GET /api/pipelines", s.handlePipelines)
	mux.HandleFunc("GET /api/children", s.handleChildren)
	mux.HandleFunc("GET /api/scope", s.handleScope)
	mux.HandleFunc("GET /api/groups", s.handleGroups)
	mux.HandleFunc("GET /api/runs", s.handleRuns)
	mux.HandleFunc("GET /api/summary", s.handleSummary)
	mux.HandleFunc("GET /api/stage-jobs", s.handleStageJobs)
	mux.HandleFunc("GET /api/trigger-children", s.handleTriggerChildren)
	mux.HandleFunc("GET /api/merge-requests", s.handleMergeRequests)
	mux.HandleFunc("GET /api/mr-failures", s.handleMRFailures)
	mux.HandleFunc("GET /api/mr-retries", s.handleMRRetries)
	mux.HandleFunc("GET /api/landed", s.handleLanded)
	mux.HandleFunc("GET /api/landed-branch", s.handleLandedBranch)
	mux.HandleFunc("GET /api/trace", s.handleTrace)
	mux.HandleFunc("GET /api/incoming", s.handleIncoming)
	mux.HandleFunc("GET /api/visitors", s.handleVisitors)
	mux.HandleFunc("GET /api/abusers", s.handleAbusers)
	mux.HandleFunc("GET /logo", s.handleLogo)
	mux.HandleFunc("GET /api/", func(w http.ResponseWriter, _ *http.Request) {
		writeErr(w, http.StatusNotFound, "unknown API endpoint")
	})
	mux.HandleFunc("GET /", s.handleUI)
	return s.logRequests(s.trackVisitors(securityHeaders(mux)))
}

type configResp struct {
	// Blocking: abusive addresses are written for the reverse proxy to block.
	Blocking     bool          `json:"blocking"`
	HasLogo      bool          `json:"hasLogo"`
	GitLabURL    string        `json:"gitlabUrl"`
	DefaultScope *config.Scope `json:"defaultScope,omitempty"`
}

func (s *Server) handleConfig(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, configResp{
		Blocking:     s.cfg.BlocklistFile != "",
		HasLogo:      s.logo != nil,
		GitLabURL:    s.cfg.GitLabURL.String(),
		DefaultScope: s.cfg.DefaultScope,
	})
}

func (s *Server) handleScopes(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("search"))
	if len(q) > 100 {
		writeErr(w, http.StatusBadRequest, "search is too long")
		return
	}
	items, err := s.svc.Scopes(r.Context(), q)
	if err != nil {
		s.upstreamErr(w, r, err)
		return
	}
	writeJSON(w, items)
}

func (s *Server) handlePipelines(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := dashboard.Filter{Ref: strings.TrimSpace(q.Get("ref")), Status: q.Get("status")}
	if len(f.Ref) > 255 {
		writeErr(w, http.StatusBadRequest, "ref is too long")
		return
	}
	group, project := q.Get("group"), q.Get("project")
	var (
		page dashboard.Page
		err  error
	)
	switch {
	case project != "" && config.ValidPath(project):
		page, err = s.svc.ProjectPage(r.Context(), project, f, q.Get("cursor"))
	case group != "" && config.ValidPath(group):
		limit, _ := strconv.Atoi(q.Get("limit"))
		page, err = s.svc.GroupPage(r.Context(), group, f, limit)
	default:
		writeErr(w, http.StatusBadRequest, "pass a valid group or project path")
		return
	}
	if err != nil {
		s.upstreamErr(w, r, err)
		return
	}
	writeJSON(w, page)
}

func (s *Server) handleChildren(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	project, iid := q.Get("project"), q.Get("iid")
	id, err := strconv.ParseInt(q.Get("id"), 10, 64)
	if !config.ValidPath(project) || err != nil || id <= 0 || !isDigits(iid) {
		writeErr(w, http.StatusBadRequest, "pass a valid project, iid and id")
		return
	}
	kids, err := s.svc.Children(r.Context(), project, iid, id)
	if err != nil {
		s.upstreamErr(w, r, err)
		return
	}
	writeJSON(w, kids)
}

// scopeParam reads ?group= or ?project= with a valid path.
func scopeParam(q url.Values) (kind, path string, ok bool) {
	if p := q.Get("project"); p != "" {
		return "project", p, config.ValidPath(p)
	}
	if g := q.Get("group"); g != "" {
		return "group", g, config.ValidPath(g)
	}
	return "", "", false
}

func (s *Server) handleScope(w http.ResponseWriter, r *http.Request) {
	kind, p, ok := scopeParam(r.URL.Query())
	if !ok {
		writeErr(w, http.StatusBadRequest, "pass a valid group or project path")
		return
	}
	item, err := s.svc.Scope(r.Context(), kind, p)
	if err != nil {
		s.upstreamErr(w, r, err)
		return
	}
	writeJSON(w, item)
}

func (s *Server) handleGroups(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind, p, ok := scopeParam(q)
	if !ok {
		writeErr(w, http.StatusBadRequest, "pass a valid group or project path")
		return
	}
	by := q.Get("by")
	if !dashboard.GroupByKinds[by] || (by == "project" && kind != "group") {
		writeErr(w, http.StatusBadRequest, "unknown grouping")
		return
	}
	win, err := dashboard.ParseWindow(q.Get("window"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	f := dashboard.Filter{Ref: strings.TrimSpace(q.Get("ref")), Status: q.Get("status")}
	if len(f.Ref) > 255 {
		writeErr(w, http.StatusBadRequest, "ref is too long")
		return
	}
	open := map[string]bool{}
	for _, k := range q["open"] {
		if len(open) >= 20 || len(k) > 600 {
			writeErr(w, http.StatusBadRequest, "too many open groups")
			return
		}
		open[k] = true
	}
	page, err := s.svc.GroupedPage(r.Context(), kind, p, by, win, f, open)
	if err != nil {
		s.upstreamErr(w, r, err)
		return
	}
	writeJSON(w, page)
}

func (s *Server) handleSummary(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind, p, ok := scopeParam(q)
	if !ok {
		writeErr(w, http.StatusBadRequest, "pass a valid group or project path")
		return
	}
	win, err := dashboard.ParseWindow(q.Get("window"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ref := strings.TrimSpace(q.Get("ref"))
	if len(ref) > 255 {
		writeErr(w, http.StatusBadRequest, "ref is too long")
		return
	}
	sum, err := s.svc.Summary(r.Context(), kind, p, win, ref)
	if err != nil {
		s.upstreamErr(w, r, err)
		return
	}
	writeJSON(w, sum)
}

// rangeParams reads the scope, window and branch filter shared by the panels.
func rangeParams(w http.ResponseWriter, q url.Values) (kind, path string, win dashboard.Window, ref string, ok bool) {
	kind, path, ok = scopeParam(q)
	if !ok {
		writeErr(w, http.StatusBadRequest, "pass a valid group or project path")
		return
	}
	win, err := dashboard.ParseWindow(q.Get("window"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return kind, path, win, ref, false
	}
	ref = strings.TrimSpace(q.Get("ref"))
	if len(ref) > 255 {
		writeErr(w, http.StatusBadRequest, "ref is too long")
		return kind, path, win, ref, false
	}
	return kind, path, win, ref, true
}

// handleVisitors lists the addresses that used the dashboard in the range.
func (s *Server) handleVisitors(w http.ResponseWriter, r *http.Request) {
	win, err := dashboard.ParseWindow(r.URL.Query().Get("window"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var since time.Time
	if win.Span > 0 {
		since = time.Now().Add(-win.Span)
	}
	writeJSON(w, s.visitors.Report(since, s.clientIP(r)))
}

// handleAbusers lists the addresses in the block list now, for the banner.
func (s *Server) handleAbusers(w http.ResponseWriter, r *http.Request) {
	you := s.clientIP(r)
	out := []visitors.AbuserView{}
	for _, a := range s.visitors.Abusers() {
		if a.Blocked {
			a.You = a.Address == you
			out = append(out, a)
		}
	}
	writeJSON(w, out)
}

// StartBlocklist restores the blocks BLOCKLIST_FILE lists, so a restart
// doesn't lift them, and writes the file once, so it exists before the
// reverse proxy that reads it starts. It does nothing when the setting is empty.
func (s *Server) StartBlocklist() {
	path := s.cfg.BlocklistFile
	if path == "" || s.blockFile != nil {
		return
	}
	if entries, err := visitors.ReadBlockFile(path, s.visitors.Limits.Block(1)); err != nil {
		s.log.Warn("reading abusive IPs file", "path", path, "err", err)
	} else if len(entries) > 0 {
		s.visitors.Seed(entries)
		s.log.Info("restored blocked addresses", "path", path, "count", len(entries))
	}
	s.blockFile = &visitors.BlockFile{Path: path}
	s.writeBlocklist()
}

func (s *Server) writeBlocklist() {
	err := s.blockFile.Write(s.visitors.Blocklist(), time.Now())
	if err != nil && !s.blockFailing {
		s.log.Warn("writing abusive IPs file", "path", s.blockFile.Path, "err", err)
	} else if err == nil && s.blockFailing {
		s.log.Info("writing abusive IPs file works again", "path", s.blockFile.Path)
	}
	s.blockFailing = err != nil
}

// RunBlocklist keeps BLOCKLIST_FILE up to date until ctx ends: at once for
// a new abuser, and every WHITELIST_SYNC_INTERVAL for whitelist edits and
// blocks that ran out.
func (s *Server) RunBlocklist(ctx context.Context, every time.Duration) {
	s.StartBlocklist()
	if s.blockFile == nil {
		return
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.writeBlocklist()
		case <-s.blockKick:
			s.writeBlocklist()
		}
	}
}

// trackVisitors records each page load and API call (not static files).
func (s *Server) trackVisitors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p != "/healthz" && p != "/logo" && !strings.HasPrefix(p, "/assets/") && !strings.Contains(path.Base(p), ".") {
			ua := r.UserAgent()
			if len(ua) > 300 {
				ua = ua[:300]
			}
			s.visitors.Record(visitors.Hit{IP: s.clientIP(r), UserAgent: ua, Tab: tabID(r.Header.Get("X-Dashboard-Tab")), Page: !strings.HasPrefix(p, "/api/")})
		}
		next.ServeHTTP(w, r)
	})
}

// clientIP is the request's address, or, when it comes from a trusted proxy,
// the nearest address in X-Forwarded-For that isn't a trusted proxy.
func (s *Server) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	addr = addr.Unmap()
	if !s.trusted(addr) {
		return addr.String()
	}
	var hops []string
	for _, h := range r.Header.Values("X-Forwarded-For") {
		hops = append(hops, strings.Split(h, ",")...)
	}
	for i := len(hops) - 1; i >= 0; i-- {
		a, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			break // a malformed hop: stop at the last good one
		}
		addr = a.Unmap()
		if !s.trusted(addr) {
			break
		}
	}
	return addr.String()
}

func (s *Server) trusted(a netip.Addr) bool {
	for _, p := range s.cfg.TrustedProxies {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// tabID accepts the random tab ID the page sends, or "".
func tabID(v string) string {
	if len(v) == 0 || len(v) > 64 {
		return ""
	}
	for _, c := range v {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return ""
		}
	}
	return v
}

// handleLanded lists the branches that had landings (push pipelines) in the range.
func (s *Server) handleLanded(w http.ResponseWriter, r *http.Request) {
	kind, p, win, ref, ok := rangeParams(w, r.URL.Query())
	if !ok {
		return
	}
	out, err := s.svc.Landed(r.Context(), kind, p, win, ref)
	if err != nil {
		s.upstreamErr(w, r, err)
		return
	}
	writeJSON(w, out)
}

// handleLandedBranch lists one branch's landings and the merge requests they came from.
func (s *Server) handleLandedBranch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind, p, win, ref, ok := rangeParams(w, q)
	if !ok {
		return
	}
	project, branch := q.Get("in"), q.Get("branch")
	if !config.ValidPath(project) || branch == "" || len(branch) > 255 || (kind == "project" && project != p) {
		writeErr(w, http.StatusBadRequest, "pass the branch and the project it's in")
		return
	}
	out, err := s.svc.BranchLandings(r.Context(), kind, p, win, ref, project, branch)
	if err != nil {
		s.upstreamErr(w, r, err)
		return
	}
	writeJSON(w, out)
}

// handleIncoming lists the commits one landing (a merge or a push) brought in.
func (s *Server) handleIncoming(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	project := q.Get("project")
	pipeline, err := strconv.ParseInt(q.Get("pipeline"), 10, 64)
	var mr int64
	if v := q.Get("mr"); v != "" && err == nil {
		mr, err = strconv.ParseInt(v, 10, 64)
	}
	if !config.ValidPath(project) || err != nil || pipeline <= 0 || mr < 0 {
		writeErr(w, http.StatusBadRequest, "pass a valid project, pipeline and merge request number")
		return
	}
	out, err := s.svc.IncomingCommits(r.Context(), project, pipeline, mr)
	if err != nil {
		s.upstreamErr(w, r, err)
		return
	}
	writeJSON(w, out)
}

// handleTrace follows one commit: merge request, pipelines, children, tags.
func (s *Server) handleTrace(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	project, sha := q.Get("project"), q.Get("sha")
	var iid int64
	if v := q.Get("mr"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			writeErr(w, http.StatusBadRequest, "mr must be a merge request number")
			return
		}
		iid = n
	}
	if !config.ValidPath(project) || !isHex(sha) || len(sha) < 7 || len(sha) > 64 {
		writeErr(w, http.StatusBadRequest, "pass a valid project and commit SHA")
		return
	}
	out, err := s.svc.CommitTrace(r.Context(), project, sha, iid)
	if err != nil {
		s.upstreamErr(w, r, err)
		return
	}
	writeJSON(w, out)
}

func isHex(s string) bool {
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return s != ""
}

// handleMergeRequests counts the range's merge requests by target branch.
func (s *Server) handleMergeRequests(w http.ResponseWriter, r *http.Request) {
	kind, p, win, ref, ok := rangeParams(w, r.URL.Query())
	if !ok {
		return
	}
	out, err := s.svc.MergeRequests(r.Context(), kind, p, win, ref)
	if err != nil {
		s.upstreamErr(w, r, err)
		return
	}
	writeJSON(w, out)
}

// handleMRRetries ranks the stages that failed before merge requests passed.
func (s *Server) handleMRRetries(w http.ResponseWriter, r *http.Request) {
	kind, p, win, ref, ok := rangeParams(w, r.URL.Query())
	if !ok {
		return
	}
	out, err := s.svc.MRRetries(r.Context(), kind, p, win, ref)
	if err != nil {
		s.upstreamErr(w, r, err)
		return
	}
	writeJSON(w, out)
}

// handleMRFailures says where the failing merge requests of one target
// branch failed (target= empty for merge requests that couldn't be read).
func (s *Server) handleMRFailures(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind, p, win, ref, ok := rangeParams(w, q)
	if !ok {
		return
	}
	target := q.Get("target")
	if !q.Has("target") || len(target) > 255 {
		writeErr(w, http.StatusBadRequest, "pass a target branch")
		return
	}
	out, err := s.svc.MRFailures(r.Context(), kind, p, win, ref, target)
	if err != nil {
		s.upstreamErr(w, r, err)
		return
	}
	writeJSON(w, out)
}

// handleTriggerChildren explains one failed trigger job row: where the
// pipelines it started failed.
func (s *Server) handleTriggerChildren(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind, p, ok := scopeParam(q)
	if !ok {
		writeErr(w, http.StatusBadRequest, "pass a valid group or project path")
		return
	}
	win, err := dashboard.ParseWindow(q.Get("window"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, stage, pipeline, job := strings.TrimSpace(q.Get("ref")), q.Get("stage"), q.Get("pipeline"), q.Get("job")
	if len(ref) > 255 || len(pipeline) > 600 || !dashboard.ValidStage(stage) || !dashboard.ValidStage(job) {
		writeErr(w, http.StatusBadRequest, "pass a valid stage and job, and ref and pipeline of reasonable length")
		return
	}
	out, err := s.svc.TriggerChildren(r.Context(), kind, p, win, ref, stage, pipeline, job)
	if err != nil {
		s.upstreamErr(w, r, err)
		return
	}
	writeJSON(w, out)
}

// handleStageJobs lists the failed jobs behind one "Where pipelines fail" row.
func (s *Server) handleStageJobs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind, p, ok := scopeParam(q)
	if !ok {
		writeErr(w, http.StatusBadRequest, "pass a valid group or project path")
		return
	}
	win, err := dashboard.ParseWindow(q.Get("window"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, stage, pipeline := strings.TrimSpace(q.Get("ref")), q.Get("stage"), q.Get("pipeline")
	if len(ref) > 255 || len(pipeline) > 600 || !dashboard.ValidStage(stage) {
		writeErr(w, http.StatusBadRequest, "pass a valid stage, and ref and pipeline of reasonable length")
		return
	}
	out, err := s.svc.StageJobs(r.Context(), kind, p, win, ref, stage, pipeline)
	if err != nil {
		s.upstreamErr(w, r, err)
		return
	}
	writeJSON(w, out)
}

func (s *Server) handleRuns(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	project, name := q.Get("project"), q.Get("name")
	page, err := strconv.Atoi(q.Get("page"))
	if !config.ValidPath(project) || name == "" || len(name) > 255 || err != nil || page < 1 || page > 50 {
		writeErr(w, http.StatusBadRequest, "pass a valid project, name and page")
		return
	}
	out, err := s.svc.OlderRuns(r.Context(), project, name, page)
	if err != nil {
		s.upstreamErr(w, r, err)
		return
	}
	writeJSON(w, out)
}

func (s *Server) handleLogo(w http.ResponseWriter, r *http.Request) {
	if s.logo == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(s.logo))
	if strings.HasSuffix(strings.ToLower(s.cfg.LogoFile), ".svg") {
		w.Header().Set("Content-Type", "image/svg+xml")
		// SVG can carry script; never let it run in our origin.
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Write(s.logo)
}

func (s *Server) handleUI(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name != "" {
		if st, err := fs.Stat(s.ui, name); err == nil && !st.IsDir() {
			if strings.HasPrefix(name, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			http.ServeFileFS(w, r, s.ui, name)
			return
		}
		if strings.HasPrefix(name, "assets/") {
			http.NotFound(w, r)
			return
		}
	}
	index, err := fs.ReadFile(s.ui, "index.html")
	if err != nil {
		http.Error(w, "UI not built: run `make build`", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(index)
}

func (s *Server) upstreamErr(w http.ResponseWriter, r *http.Request, err error) {
	var ge *gitlab.Error
	if !errors.As(err, &ge) {
		if msg := err.Error(); strings.HasPrefix(msg, "unknown status") || strings.HasPrefix(msg, "unknown grouping") {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		s.log.Error("request failed", "path", r.URL.Path, "err", err)
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	s.log.Warn("gitlab error", "path", r.URL.Path, "status", ge.Status, "err", ge.Message)
	switch ge.Status {
	case http.StatusNotFound:
		writeErr(w, http.StatusNotFound, ge.Message)
	case http.StatusTooManyRequests:
		if ge.RetryAfter != "" {
			w.Header().Set("Retry-After", ge.RetryAfter)
		}
		writeErr(w, http.StatusServiceUnavailable, ge.Message)
	default:
		writeErr(w, http.StatusBadGateway, ge.Message)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func isDigits(s string) bool {
	if s == "" || len(s) > 20 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: https: http:; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		if r.TLS != nil {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		if strings.HasPrefix(r.URL.Path, "/api/") || sw.status >= 400 {
			s.log.Info("http", "method", r.Method, "path", r.URL.Path, "status", sw.status, "dur", time.Since(start).Round(time.Millisecond))
		}
	})
}
