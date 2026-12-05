export type Scope = { kind: "group" | "project"; path: string };

export type AppConfig = {
  blocking?: boolean;
  hasLogo: boolean;
  gitlabUrl: string;
  defaultScope?: Scope;
};

export type ScopeItem = Scope & { name: string; webUrl: string };

export type Stage = { name: string; status: string; label: string };

export type MRRef = { iid: number; title?: string; sourceBranch?: string; targetBranch?: string; webUrl?: string };

export type Pipeline = {
  key: string;
  id?: number;
  iid?: string;
  name?: string;
  title: string;
  status: string;
  statusLabel: string;
  source?: string;
  ref?: string;
  branch?: string;
  mergeRequest?: MRRef;
  sha?: string;
  webUrl: string;
  project: { path: string; name: string; webUrl: string };
  createdAt?: string;
  startedAt?: string;
  finishedAt?: string;
  duration?: number;
  user?: { username: string; name: string; avatarUrl?: string };
  commitTitle?: string;
  stages: Stage[];
  childCount: number;
  upstream?: { id: number; projectPath: string; webUrl: string };
  triggerJob?: string;
  crossProject?: boolean;
  limited?: boolean;
  parent?: { id: number; title: string; webUrl: string };
};

export type PipelineGroup = {
  key: string;
  label: string;
  sub?: string;
  status: string;
  statusLabel: string;
  limited?: boolean;
  lastAt?: string;
  runs: number;
  passed: number;
  failed: number;
  avgDuration?: number;
  history: { status: string; id?: number; webUrl?: string }[];
  olderProject?: string;
  olderName?: string;
  mergeRequest?: MRRef;
  branches?: PipelineGroup[];
  items?: Pipeline[];
};

export type GroupedPage = {
  groups: PipelineGroup[];
  pipelines: number;
  since?: string;
  capped: boolean;
  warnings?: string[];
};

export type Page = {
  pipelines: Pipeline[];
  nextCursor?: string;
  hasMore: boolean;
  projects?: number;
  warnings?: string[];
};

export type FailedRun = {
  id: number;
  title: string;
  branch?: string;
  project?: string;
  mergeRequest?: MRRef;
  createdAt?: string;
  webUrl: string;
};

export type StageFailures = {
  key: string;
  stage: string;
  pipeline?: string;
  count: number;
  pipelines?: { name: string; count: number }[];
  runs: FailedRun[];
};

export type Summary = {
  pipelines: number;
  passed: number;
  failed: number;
  canceled: number;
  other: number;
  since?: string;
  capped: boolean;
  warnings?: string[];
  byStage: StageFailures[];
  byPipelineStage: StageFailures[];
};

export type ChildFailure = {
  childId?: number;
  childUrl?: string;
  leafId?: number;
  leafUrl?: string;
  depth?: number;
  stage?: string;
  job?: string;
  jobUrl?: string;
  more?: number;
  note?: string;
};

export type TriggerChildren = {
  job: string;
  stage: string;
  children: number;
  unreadable?: number;
  stages: { stage: string; count: number; jobs: { name: string; count: number }[] }[];
  runs: Record<string, ChildFailure>;
};

export type MRItem = {
  iid: number;
  title?: string;
  sourceBranch?: string;
  webUrl?: string;
  project: string;
  status: string;
  runs: number;
  failed: number;
  lastAt?: string;
  latestId: number;
  latestUrl: string;
  failedStages?: string[];
  failsBeforePass: number;
  tries: { id: number; status: string; webUrl: string; failedStages?: string[] }[];
  author?: MRUser;
};

export type MRUser = { username: string; name: string; avatarUrl?: string };

export type MRAuthor = {
  user?: MRUser;
  passing: number;
  passedFirstTry: number;
  neededRetries: number;
  failsBeforePass: number;
};

export type MRBranch = {
  target: string;
  mergeRequests: number;
  passing: number;
  failing: number;
  other: number;
  pipelines: number;
  failedPipelines: number;
  neededRetries: number;
  failsBeforePass: number;
  items: MRItem[];
};

export type MRReport = {
  mergeRequests: number;
  passing: number;
  failing: number;
  other: number;
  pipelines: number;
  passedFirstTry: number;
  neededRetries: number;
  failsBeforePass: number;
  since?: string;
  capped: boolean;
  warnings?: string[];
  branches: MRBranch[];
  authors: MRAuthor[];
};

export type MRRetries = { runs: number; stages: { name: string; count: number }[]; partial?: boolean };

export type PipelineFailure = {
  stage?: string;
  job?: string;
  jobUrl?: string;
  trigger?: boolean;
  child?: ChildFailure;
  more?: number;
  note?: string;
};

export type JobRun = FailedRun & { jobId: number; jobName: string; jobUrl: string };

export type JobFailures = {
  name: string;
  count: number;
  trigger?: boolean;
  shards?: number;
  shardTotal?: number;
  matrix?: boolean;
  pipelines: { name: string; count: number }[];
  runs: JobRun[];
};

export type StageJobs = {
  stage: string;
  pipeline?: string;
  pipelines: number;
  checked: number;
  failures: number;
  jobs: JobFailures[];
  unreadable?: number;
  noJobs?: number;
  warnings?: string[];
};

export type LandedBranch = { project: string; branch: string; default?: boolean; landed: number; failed: number; lastAt?: string };

export type LandedReport = { landings: number; since?: string; capped: boolean; warnings?: string[]; branches: LandedBranch[] };

export type LandedMR = {
  iid: number;
  title: string;
  webUrl: string;
  sourceBranch: string;
  targetBranch: string;
  author?: MRUser;
  mergedBy?: MRUser;
  mergedAt?: string;
  sha?: string;
  how?: "merge" | "squash" | "fast-forward" | "";
};

export type Landing = {
  id: number;
  sha: string;
  title: string;
  status: string;
  webUrl: string;
  createdAt?: string;
  user?: MRUser;
  mr?: LandedMR;
};

export type BranchLandings = { project: string; branch: string; total: number; landings: Landing[]; noPipeline?: LandedMR[]; mrUnknown?: boolean };

export type TraceNode = {
  id: number;
  title: string;
  triggerJob?: string;
  project: string;
  crossProject?: boolean;
  source?: string;
  ref?: string;
  status: string;
  webUrl: string;
  createdAt?: string;
  failedStages?: string[];
  children?: TraceNode[];
  limited?: boolean;
};

export type Trace = {
  project: string;
  commit: { sha: string; title: string; author?: string; authoredAt?: string; webUrl?: string };
  mr?: LandedMR & { tries: { id: number; status: string; webUrl: string; failure?: PipelineFailure }[]; more?: number };
  runs: TraceNode[];
  tags: { name: string; run?: TraceNode }[];
  notes?: string[];
  cherryFrom?: { sha: string; title?: string; webUrl?: string; branches?: string[]; mr?: LandedMR; missing?: boolean }[];
  cherryTo?: { branch: string; sha: string; title: string; at?: string; webUrl?: string }[];
};

export type IncomingCommit = {
  sha: string;
  title: string;
  author?: string;
  authoredAt?: string;
  webUrl?: string;
  merge?: boolean;
  cherryFrom?: string[];
  mr?: LandedMR;
};

export type Incoming = { project: string; pipeline: number; sha: string; commits: IncomingCommit[]; more?: boolean; newBranch?: boolean };

export type Visitor = {
  address: string;
  host?: string;
  browser: string;
  tabs: number;
  reloads: number;
  reqPerMin: number;
  requests: number;
  firstSeen: string;
  lastSeen: string;
  heavy?: boolean;
  you?: boolean;
};

export type AbuserView = {
  address: string;
  host?: string;
  episodes: number;
  peakTabs: number;
  peakReloads: number;
  peakReqPerMin: number;
  first: string;
  last: string;
  reason: string;
  blocked?: boolean;
  never?: boolean;
  until?: string;
  you?: boolean;
};

export type VisitorsReport = {
  since: string;
  addresses: number;
  heavy: number;
  reqPerMin: number;
  heaviestPct: number;
  gitlabPerMin: number;
  visitors: Visitor[];
  abusers: AbuserView[];
  blocked: number;
  // The configured limits (MAX_TABS, MAX_RELOADS), and the request rate allowed.
  maxTabs: number;
  maxReloads: number;
  maxReqPerMin: number;
};

export class ApiError extends Error {}

// A random ID for this open tab, so the server can tell open tabs apart
// (Visitors). It's kept in the tab's session storage, which survives a reload
// (a reload isn't a new tab) and goes when the tab is closed.
const TAB_ID = (() => {
  const fresh = () =>
    typeof crypto !== "undefined" && "randomUUID" in crypto ? crypto.randomUUID() : Math.random().toString(36).slice(2) + Date.now().toString(36);
  try {
    let id = sessionStorage.getItem("dashboard-tab");
    if (!id) {
      id = fresh();
      sessionStorage.setItem("dashboard-tab", id);
    }
    return id;
  } catch {
    return fresh(); // storage blocked: a reload then looks like a new tab for a minute
  }
})();

type Params = Record<string, string | string[] | undefined>;

async function get<T>(path: string, params: Params = {}, signal?: AbortSignal): Promise<T> {
  const qs = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (Array.isArray(v)) v.forEach((x) => qs.append(k, x));
    else if (v) qs.set(k, v);
  }
  return getURL<T>(qs.size ? `${path}?${qs}` : path, signal);
}

async function getURL<T>(url: string, signal?: AbortSignal): Promise<T> {
  let res: Response;
  try {
    res = await fetch(url, { signal, headers: { Accept: "application/json", "X-Dashboard-Tab": TAB_ID } });
  } catch (e) {
    if ((e as Error).name === "AbortError") throw e;
    throw new ApiError("Can't reach the dashboard server.");
  }
  const body = await res.json().catch(() => null);
  if (!res.ok) throw new ApiError(body?.error ?? `Request failed (HTTP ${res.status})`);
  return body as T;
}

export const api = {
  config: () => get<AppConfig>("/api/config"),
  scopes: (search: string, signal?: AbortSignal) => get<ScopeItem[]>("/api/scopes", { search }, signal),
  pipelines: (
    scope: Scope,
    f: { ref?: string; status?: string; cursor?: string; limit?: number },
    signal?: AbortSignal,
  ) =>
    get<Page>(
      "/api/pipelines",
      { [scope.kind]: scope.path, ref: f.ref, status: f.status, cursor: f.cursor, limit: f.limit ? String(f.limit) : undefined },
      signal,
    ),
  scope: (scope: Scope, signal?: AbortSignal) => get<ScopeItem>("/api/scope", { [scope.kind]: scope.path }, signal),
  groups: (
    scope: Scope,
    f: { by: string; window?: string; ref?: string; status?: string; open?: string[] },
    signal?: AbortSignal,
  ) =>
    get<GroupedPage>(
      "/api/groups",
      { [scope.kind]: scope.path, by: f.by, window: f.window, ref: f.ref, status: f.status, open: f.open },
      signal,
    ),
  summary: (scope: Scope, f: { window?: string; ref?: string }, signal?: AbortSignal) =>
    get<Summary>("/api/summary", { [scope.kind]: scope.path, window: f.window, ref: f.ref }, signal),
  stageJobs: (
    scope: Scope,
    f: { window?: string; ref?: string; stage: string; pipeline?: string },
    signal?: AbortSignal,
  ) =>
    get<StageJobs>(
      "/api/stage-jobs",
      { [scope.kind]: scope.path, window: f.window, ref: f.ref, stage: f.stage, pipeline: f.pipeline },
      signal,
    ),
  triggerChildren: (
    scope: Scope,
    f: { window?: string; ref?: string; stage: string; pipeline?: string; job: string },
    signal?: AbortSignal,
  ) =>
    get<TriggerChildren>(
      "/api/trigger-children",
      { [scope.kind]: scope.path, window: f.window, ref: f.ref, stage: f.stage, pipeline: f.pipeline, job: f.job },
      signal,
    ),
  mergeRequests: (scope: Scope, f: { window?: string; ref?: string }, signal?: AbortSignal) =>
    get<MRReport>("/api/merge-requests", { [scope.kind]: scope.path, window: f.window, ref: f.ref }, signal),
  mrRetries: (scope: Scope, f: { window?: string; ref?: string }, signal?: AbortSignal) =>
    get<MRRetries>("/api/mr-retries", { [scope.kind]: scope.path, window: f.window, ref: f.ref }, signal),
  mrFailures: (scope: Scope, f: { window?: string; ref?: string; target: string }, signal?: AbortSignal) => {
    const qs = new URLSearchParams({ [scope.kind]: scope.path, target: f.target });
    if (f.window) qs.set("window", f.window);
    if (f.ref) qs.set("ref", f.ref);
    // target can be empty (unknown target), which get() would drop.
    return getURL<Record<string, PipelineFailure>>(`/api/mr-failures?${qs}`, signal);
  },
  landed: (scope: Scope, f: { window?: string; ref?: string }, signal?: AbortSignal) =>
    get<LandedReport>("/api/landed", { [scope.kind]: scope.path, window: f.window, ref: f.ref }, signal),
  landedBranch: (scope: Scope, f: { window?: string; ref?: string; project: string; branch: string }, signal?: AbortSignal) =>
    get<BranchLandings>("/api/landed-branch", { [scope.kind]: scope.path, window: f.window, ref: f.ref, in: f.project, branch: f.branch }, signal),
  incoming: (project: string, pipeline: number, mr?: number, signal?: AbortSignal) =>
    get<Incoming>("/api/incoming", { project, pipeline: String(pipeline), mr: mr ? String(mr) : undefined }, signal),
  trace: (project: string, sha: string, mr?: number, signal?: AbortSignal) =>
    get<Trace>("/api/trace", { project, sha, mr: mr ? String(mr) : undefined }, signal),
  visitors: (window: string, signal?: AbortSignal) => get<VisitorsReport>("/api/visitors", { window }, signal),
  abusers: (signal?: AbortSignal) => get<AbuserView[]>("/api/abusers", {}, signal),
  runs: (project: string, name: string, page: number, signal?: AbortSignal) =>
    get<Page>("/api/runs", { project, name, page: String(page) }, signal),
  children: (p: Pipeline, signal?: AbortSignal) =>
    get<Pipeline[]>("/api/children", { project: p.project.path, iid: p.iid, id: String(p.id) }, signal),
};
