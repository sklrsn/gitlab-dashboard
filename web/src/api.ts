export type Scope = { kind: "group" | "project"; path: string };

export type AppConfig = {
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

export class ApiError extends Error {}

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
    res = await fetch(url, { signal, headers: { Accept: "application/json" } });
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
  runs: (project: string, name: string, page: number, signal?: AbortSignal) =>
    get<Page>("/api/runs", { project, name, page: String(page) }, signal),
  children: (p: Pipeline, signal?: AbortSignal) =>
    get<Pipeline[]>("/api/children", { project: p.project.path, iid: p.iid, id: String(p.id) }, signal),
};
