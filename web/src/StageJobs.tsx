import { useEffect, useRef, useState } from "react";
import {
  IconArrowDownRight,
  IconChevronDown,
  IconChevronRight,
  IconCornerDownRight,
  IconFileText,
  IconListDetails,
  IconSitemap,
  IconX,
} from "@tabler/icons-react";
import {
  api,
  type ChildFailure,
  type FailedRun,
  type JobFailures,
  type JobRun,
  type Scope,
  type StageFailures,
  type StageJobs,
  type TriggerChildren,
} from "./api";
import { MRChip } from "./PipelineRow";
import { fullTime, timeAgo } from "./format";

const RUNS_SHOWN = 4;

type Props = {
  scope: Scope;
  window: string;
  gitRef: string;
  r: StageFailures;
  showProject: boolean;
  now: number;
};

// StageDetail opens under a "Where pipelines fail" row: the failed jobs in
// that stage (loaded on open), or the failed pipelines as before.
export function StageDetail({ scope, window, gitRef, r, showProject, now }: Props) {
  const [mode, setMode] = useState<"jobs" | "pipelines">("jobs");
  const [data, setData] = useState<StageJobs>();
  const [error, setError] = useState("");
  const [openJob, setOpenJob] = useState<string>();
  const [allRuns, setAllRuns] = useState<Set<string>>(new Set());
  const gen = useRef(0);

  // Reload when the summary behind this row changes (new failures, polling).
  const version = `${r.count}|${r.runs[0]?.id ?? ""}`;
  useEffect(() => {
    const g = ++gen.current;
    const ctl = new AbortController();
    api
      .stageJobs(scope, { window, ref: gitRef, stage: r.stage, pipeline: r.pipeline }, ctl.signal)
      .then((d) => {
        if (g !== gen.current) return;
        setData(d);
        setError("");
      })
      .catch((e) => {
        if (g === gen.current && (e as Error).name !== "AbortError") setError((e as Error).message);
      });
    return () => ctl.abort();
  }, [scope, window, gitRef, r.stage, r.pipeline, version]);

  const max = Math.max(1, ...(data?.jobs.map((j) => j.count) ?? []));
  const toggleAll = (name: string) =>
    setAllRuns((s) => {
      const n = new Set(s);
      if (n.has(name)) n.delete(name);
      else n.add(name);
      return n;
    });

  return (
    <div className="stage-detail">
      <div className="jobs-head">
        <IconListDetails size={14} aria-hidden />
        {mode === "jobs" ? (
          <>
            <b>Failed jobs in {r.stage}</b>
            {data && data.checked > 0 && (
              <span>
                · {data.failures} job failure{data.failures === 1 ? "" : "s"} across {data.checked} pipeline{data.checked === 1 ? "" : "s"}
              </span>
            )}
          </>
        ) : (
          <>
            <b>Failed pipelines in {r.stage}</b>
            <span>· {r.count}</span>
          </>
        )}
        <span className="seg" role="group" aria-label="Show">
          <button className={mode === "jobs" ? "on" : ""} aria-pressed={mode === "jobs"} onClick={() => setMode("jobs")}>
            Jobs
          </button>
          <button className={mode === "pipelines" ? "on" : ""} aria-pressed={mode === "pipelines"} onClick={() => setMode("pipelines")}>
            Pipelines
          </button>
        </span>
      </div>

      {mode === "pipelines" && <RunList runs={r.runs} total={r.count} showProject={showProject} now={now} />}

      {mode === "jobs" && (
        <>
          {!data && !error && <div className="jobs-note">Loading failed jobs…</div>}
          {error && <div className="jobs-note error-text">Couldn't load the failed jobs: {error}</div>}
          {data?.jobs.map((j) => {
            const open = openJob === j.name;
            return (
              <div key={j.name}>
                <JobRow j={j} max={max} of={data.checked} stage={r.stage} open={open} onToggle={() => setOpenJob(open ? undefined : j.name)} />
                {open && j.trigger && (
                  <TriggerChildBox scope={scope} window={window} gitRef={gitRef} r={r} job={j} version={version}>
                    {(kids) => (
                      <RunList
                        runs={allRuns.has(j.name) ? j.runs : j.runs.slice(0, RUNS_SHOWN)}
                        total={j.count}
                        showProject={showProject}
                        now={now}
                        job={j}
                        className="job-runs"
                        onShowAll={j.runs.length > RUNS_SHOWN ? () => toggleAll(j.name) : undefined}
                        showingAll={allRuns.has(j.name)}
                        kids={kids}
                      />
                    )}
                  </TriggerChildBox>
                )}
                {open && !j.trigger && (
                  <RunList
                    runs={allRuns.has(j.name) ? j.runs : j.runs.slice(0, RUNS_SHOWN)}
                    total={j.count}
                    showProject={showProject}
                    now={now}
                    job={j}
                    className="job-runs"
                    onShowAll={j.runs.length > RUNS_SHOWN ? () => toggleAll(j.name) : undefined}
                    showingAll={allRuns.has(j.name)}
                  />
                )}
              </div>
            );
          })}
          {data && <div className="jobs-note">{notes(data, r.stage)}</div>}
        </>
      )}
    </div>
  );
}

type ChildBoxProps = {
  scope: Scope;
  window: string;
  gitRef: string;
  r: StageFailures;
  job: JobFailures;
  version: string;
  children: (kids?: Record<string, ChildFailure>) => React.ReactNode;
};

// TriggerChildBox opens under a failed trigger job: where the pipelines it
// started failed, read when it opens.
function TriggerChildBox({ scope, window, gitRef, r, job, version, children }: ChildBoxProps) {
  const [tc, setTc] = useState<TriggerChildren>();
  const [error, setError] = useState("");
  useEffect(() => {
    const ctl = new AbortController();
    api
      .triggerChildren(scope, { window, ref: gitRef, stage: r.stage, pipeline: r.pipeline, job: job.name }, ctl.signal)
      .then((d) => {
        setTc(d);
        setError("");
      })
      .catch((e) => {
        if ((e as Error).name !== "AbortError") setError((e as Error).message);
      });
    return () => ctl.abort();
  }, [scope, window, gitRef, r.stage, r.pipeline, job.name, version]);

  const max = Math.max(1, ...(tc?.stages.map((s) => s.count) ?? []));
  return (
    <>
      <div className="child-box">
        <div className="child-head">
          <IconArrowDownRight size={14} aria-hidden />
          <b>Where its child pipelines failed</b>
          {tc && (
            <span>
              · {tc.children} child pipeline{tc.children === 1 ? "" : "s"}
              {tc.unreadable ? `, ${tc.unreadable} couldn't be read` : ""}
            </span>
          )}
        </div>
        {!tc && !error && <div className="child-note">Reading the child pipelines…</div>}
        {error && <div className="child-note error-text">Couldn't read the child pipelines: {error}</div>}
        {tc && tc.stages.length === 0 && <div className="child-note">No failed job found in the child pipelines.</div>}
        {tc?.stages.map((s) => (
          <div key={s.stage}>
            <div className="child-stage">
              <span className="job-name">{s.stage}</span>
              <div className="fail-track" aria-hidden>
                <div className="fail-fill" style={{ width: `${Math.round((100 * s.count) / max)}%` }} />
              </div>
              <span className="fail-count">{s.count}</span>
            </div>
            {s.jobs.map((j) => (
              <div key={j.name} className="child-stage child-job">
                <span className="job-name">{j.name}</span>
                <div className="fail-track" aria-hidden>
                  <div className="fail-fill" style={{ width: `${Math.round((100 * j.count) / max)}%` }} />
                </div>
                <span className="dim">{j.count}</span>
              </div>
            ))}
          </div>
        ))}
      </div>
      {children(tc?.runs)}
    </>
  );
}

export function ChildLine({ c }: { c: ChildFailure }) {
  const child = c.childId ? (
    <a href={c.childUrl} target="_blank" rel="noopener noreferrer">
      child #{c.childId}
    </a>
  ) : (
    "child pipeline"
  );
  if (!c.stage) {
    const why = c.note === "not started" ? "wasn't started" : c.note === "unreadable" ? "couldn't be read" : "has no failed job";
    return (
      <span className="child-line">
        <IconCornerDownRight size={12} aria-hidden /> {child} <span className="dim">{why}</span>
      </span>
    );
  }
  return (
    <span className="child-line">
      <IconCornerDownRight size={12} aria-hidden /> {child}
      {c.depth && c.depth > 1 && c.leafId !== c.childId && (
        <>
          {" → "}
          <a href={c.leafUrl} target="_blank" rel="noopener noreferrer">
            #{c.leafId}
          </a>
        </>
      )}{" "}
      <span className="dim">failed in</span> <b>{c.stage}</b> <span className="dim">›</span>{" "}
      <a className="mono" href={c.jobUrl} target="_blank" rel="noopener noreferrer" title="Open the job log">
        {c.job}
      </a>
      {c.more ? <span className="dim"> +{c.more} more</span> : null}
    </span>
  );
}

function notes(d: StageJobs, stage: string) {
  const out: string[] = [];
  if (d.checked > 0 && d.jobs.length === 0 && !d.unreadable) out.push(`No failed jobs found in ${stage}.`);
  if (d.pipelines > d.checked) out.push(`Jobs come from the newest ${d.checked} of ${d.pipelines} failed pipelines.`);
  if (d.unreadable) out.push(`Couldn't read the jobs of ${d.unreadable} pipeline${d.unreadable === 1 ? "" : "s"}.`);
  if (d.noJobs && d.jobs.length > 0)
    out.push(`${d.noJobs} pipeline${d.noJobs === 1 ? " has" : "s have"} no failed job in ${stage} any more (a retry may have passed).`);
  out.push("A pipeline can fail in several jobs. Jobs allowed to fail and retried attempts don't count.");
  return out.join(" ");
}

type JobRowProps = { j: JobFailures; max: number; of: number; stage: string; open: boolean; onToggle: () => void };

function JobRow({ j, max, of, stage, open, onToggle }: JobRowProps) {
  const pct = of ? Math.round((100 * j.count) / of) : 0;
  return (
    <div className="fail-row job-row" onClick={onToggle}>
      <button
        className="chev"
        aria-expanded={open}
        aria-label={open ? `Hide failed runs of ${j.name}` : `Show failed runs of ${j.name}`}
        onClick={(e) => {
          e.stopPropagation();
          onToggle();
        }}
      >
        {open ? <IconChevronDown size={16} /> : <IconChevronRight size={16} />}
      </button>
      <div className="fail-label">
        <span className="fail-name job-name">
          {j.name}
          {j.trigger && (
            <span className="chip-job" title="Trigger job: it fails when the pipeline it started fails">
              <IconSitemap size={11} aria-hidden /> trigger
            </span>
          )}
          {!!j.shards && j.shardTotal ? (
            <span className="chip-job" title="Parallel job: how many different shards failed">
              parallel · {j.shards} of {j.shardTotal} shards
            </span>
          ) : null}
          {!!j.shards && j.matrix && (
            <span className="chip-job" title="Matrix job: how many different variants failed">
              matrix · {j.shards} variant{j.shards === 1 ? "" : "s"}
            </span>
          )}
        </span>
        {j.pipelines.length > 0 && (
          <span className="fail-chips">
            {j.pipelines.slice(0, 4).map((p) => (
              <span key={p.name} className="mini-chip">
                {p.name} {p.count}
              </span>
            ))}
            {j.pipelines.length > 4 && <span className="mini-chip">+{j.pipelines.length - 4}</span>}
          </span>
        )}
      </div>
      <div className="fail-track" aria-hidden>
        <div className="fail-fill" style={{ width: `${Math.round((100 * j.count) / max)}%` }} />
      </div>
      <div className="fail-count">{j.count}</div>
      <div className="fail-share">
        {pct}% of {stage} fails
      </div>
    </div>
  );
}

type RunListProps = {
  runs: (FailedRun | JobRun)[];
  total: number;
  showProject: boolean;
  now: number;
  job?: JobFailures;
  className?: string;
  onShowAll?: () => void;
  showingAll?: boolean;
  // For trigger job rows: where each run's child pipeline failed, by run ID.
  kids?: Record<string, ChildFailure>;
};

// RunList lists failed pipelines, newest first, with a job log link when they come from a job row.
export function RunList({ runs, total, showProject, now, job, className, onShowAll, showingAll, kids }: RunListProps) {
  return (
    <div className={`fail-runs${className ? " " + className : ""}`}>
      {runs.map((p) => {
        const jr = "jobUrl" in p ? p : undefined;
        return (
          <div key={p.id} className="fail-run">
            <span className="fail-run-main">
              <a href={p.webUrl} target="_blank" rel="noopener noreferrer" className="fail-run-title">
                <IconX size={13} className="tone-text-failed" aria-hidden /> {p.title} <span className="mono dim">#{p.id}</span>
              </a>
              {kids?.[String(p.id)] && <ChildLine c={kids[String(p.id)]} />}
            </span>
            <span className="fail-run-meta">
              {showProject && p.project && <span className="dim">{p.project}</span>}
              {p.branch && !(p.mergeRequest && p.branch === `!${p.mergeRequest.iid}`) && <span className="chip">{p.branch}</span>}
              {p.mergeRequest && <MRChip mr={p.mergeRequest} />}
              {jr && (
                <a className="job-link" href={jr.jobUrl} target="_blank" rel="noopener noreferrer" title={`Open ${jr.jobName} in GitLab`}>
                  <IconFileText size={13} aria-hidden /> {job?.trigger ? "trigger job" : jr.jobName !== job?.name ? jr.jobName : "job log"}
                </a>
              )}
            </span>
            <span className="dim small" title={fullTime(p.createdAt)}>
              {timeAgo(p.createdAt, now)}
            </span>
          </div>
        );
      })}
      {(total > runs.length || showingAll) && (
        <div className="fail-run dim">
          {showingAll ? `Showing ${runs.length} of ${total}.` : `Showing the newest ${runs.length} of ${total}.`}
          {onShowAll && (
            <>
              {" "}
              <button className="link-btn" onClick={onShowAll}>
                {showingAll ? "Show fewer" : "Show all"}
              </button>
            </>
          )}
        </div>
      )}
    </div>
  );
}
