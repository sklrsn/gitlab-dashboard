import { useCallback, useEffect, useRef, useState } from "react";
import {
  IconAlertTriangle,
  IconArrowBackUp,
  IconArrowForwardUp,
  IconArrowMerge,
  IconChevronDown,
  IconChevronRight,
  IconCornerDownRight,
  IconGitBranch,
  IconGitCommit,
  IconGitMerge,
  IconTag,
  IconUpload,
} from "@tabler/icons-react";
import {
  api,
  type BranchLandings,
  type Incoming,
  type IncomingCommit,
  type LandedBranch,
  type LandedReport,
  type Landing,
  type Scope,
  type Trace,
  type TraceNode,
} from "./api";
import { Fold } from "./Fold";
import { StatusBadge } from "./status";
import { fullTime, timeAgo } from "./format";
import { windowOptions } from "./GroupedView";

const POLL = 30_000;

type Props = { scope: Scope; window: string; gitRef: string; refreshKey: number; now: number };

const short = (sha: string) => sha.slice(0, 8);
const who = (u?: { name: string; username: string }) => u?.name || u?.username || "";

// LandedPanel ("Commit journey") lists, per branch, the commits that landed in
// the range: merges and direct pushes. A branch reads its merged merge
// requests when opened; a commit reads its full trace when opened.
export function LandedPanel({ scope, window, gitRef, refreshKey, now }: Props) {
  const [rep, setRep] = useState<LandedReport>();
  const [error, setError] = useState("");
  const [open, setOpen] = useState<string>();
  const gen = useRef(0);

  const load = useCallback(
    async (g: number) => {
      try {
        const r = await api.landed(scope, { window, ref: gitRef });
        if (g !== gen.current) return;
        setRep(r);
        setError("");
      } catch (e) {
        if (g === gen.current) setError((e as Error).message);
      }
    },
    [scope, window, gitRef],
  );

  useEffect(() => {
    const g = ++gen.current;
    setRep(undefined);
    setError("");
    setOpen(undefined);
    load(g);
  }, [load]);

  const first = useRef(refreshKey);
  useEffect(() => {
    if (refreshKey !== first.current) load(gen.current);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [refreshKey]);

  useEffect(() => {
    let t = setTimeout(function tick() {
      if (document.hidden) t = setTimeout(tick, POLL);
      else load(gen.current);
    }, POLL);
    return () => clearTimeout(t);
  }, [rep, load]);

  const rangeLabel = windowOptions.find((w) => w.value === window)?.label.toLowerCase() ?? "range";
  const failed = rep?.branches.reduce((n, b) => n + b.failed, 0) ?? 0;
  const summary = rep ? (
    <>
      · {rep.landings} commit{rep.landings === 1 ? "" : "s"} on {rep.branches.length} branch{rep.branches.length === 1 ? "" : "es"}
      {failed > 0 && (
        <>
          {" "}
          · <span className="error-text">{failed} broke the pipeline</span>
        </>
      )}
      {rep.landings > 0 && <> · trace any one from merge request to deploy</>}
    </>
  ) : error ? (
    "· unavailable"
  ) : (
    "· counting…"
  );

  return (
    <Fold icon={<IconGitCommit size={17} className="land-icon" aria-hidden />} title="Commit journey" summary={summary}>
      <div className="fold-tools">
        <span className="dim small">
          Commits that landed on each branch in the {rangeLabel}, merged or pushed directly. Open a branch to see where each came from, and a commit
          for its whole path.
        </span>
      </div>
      {error && !rep && (
        <div className="fails-empty error-text">
          <IconAlertTriangle size={14} aria-hidden /> Commit journey is unavailable: {error}
        </div>
      )}
      {rep && rep.branches.length === 0 && <div className="fails-empty">Nothing landed in the {rangeLabel}.</div>}
      {rep?.branches.map((b) => {
        const key = `${b.project}\x1f${b.branch}`;
        const isOpen = open === key;
        return (
          <div key={key}>
            <BranchRow b={b} showProject={scope.kind === "group"} open={isOpen} onToggle={() => setOpen(isOpen ? undefined : key)} now={now} />
            {isOpen && <BranchDetail scope={scope} window={window} gitRef={gitRef} b={b} now={now} />}
          </div>
        );
      })}
      {rep?.capped && <div className="fails-foot warn-text">This range holds more pipelines than the dashboard reads; landings since {fullTime(rep.since)}.</div>}
      {rep && rep.branches.length > 0 && (
        <div className="fails-foot">A landing is a push pipeline on the branch: a merge, or a direct push (one pipeline for several commits pushed at once).</div>
      )}
    </Fold>
  );
}

function BranchRow({ b, showProject, open, onToggle, now }: { b: LandedBranch; showProject: boolean; open: boolean; onToggle: () => void; now: number }) {
  return (
    <div className="land-branch" onClick={onToggle}>
      <button
        className="chev"
        aria-expanded={open}
        aria-label={`${open ? "Hide" : "Show"} commits on ${b.branch}`}
        onClick={(e) => {
          e.stopPropagation();
          onToggle();
        }}
      >
        {open ? <IconChevronDown size={16} /> : <IconChevronRight size={16} />}
      </button>
      <span className="land-name">
        <IconGitBranch size={13} className="dim" aria-hidden />
        {showProject && <span className="dim">{b.project} ›</span>}
        <span className="job-name">{b.branch}</span>
        {b.default && <span className="chip">default</span>}
      </span>
      <span className="land-counts">
        {b.landed} landed
        {b.failed > 0 && <span className="pill-bad">{b.failed} broke the pipeline</span>}
      </span>
      <span className="dim small land-age" title={fullTime(b.lastAt)}>
        {timeAgo(b.lastAt, now)}
      </span>
    </div>
  );
}

function BranchDetail({ scope, window, gitRef, b, now }: { scope: Scope; window: string; gitRef: string; b: LandedBranch; now: number }) {
  const [data, setData] = useState<BranchLandings>();
  const [error, setError] = useState("");
  const [open, setOpen] = useState<number>();
  const version = `${b.landed}|${b.lastAt ?? ""}`;
  useEffect(() => {
    const ctl = new AbortController();
    api
      .landedBranch(scope, { window, ref: gitRef, project: b.project, branch: b.branch }, ctl.signal)
      .then((d) => {
        setData(d);
        setError("");
      })
      .catch((e) => {
        if ((e as Error).name !== "AbortError") setError((e as Error).message);
      });
    return () => ctl.abort();
  }, [scope, window, gitRef, b.project, b.branch, version]);

  if (error && !data) return <div className="land-note error-text">Couldn't read the commits on this branch: {error}</div>;
  if (!data) return <div className="land-note">Reading merged merge requests…</div>;
  const viaMR = data.landings.filter((l) => l.mr).length;
  const direct = data.landings.length - viaMR;
  return (
    <div className="land-detail">
      <div className="land-note">
        {!data.mrUnknown ? (
          <>
            <span className="pill-mr">{viaMR} via merge request</span> <span className="pill-push">{direct} direct push{direct === 1 ? "" : "es"}</span>
          </>
        ) : (
          <span className="warn-text">Merged merge requests couldn't be read, so merges and direct pushes can't be told apart.</span>
        )}
      </div>
      {data.landings.map((l) => (
        <div key={l.id}>
          <LandingRow l={l} open={open === l.id} onToggle={() => setOpen(open === l.id ? undefined : l.id)} known={!data.mrUnknown} now={now} />
          {open === l.id && <IncomingList project={data.project} landing={l} now={now} />}
        </div>
      ))}
      {data.total > data.landings.length && <div className="land-note">Showing the newest {data.landings.length} of {data.total}.</div>}
      {data.noPipeline && data.noPipeline.length > 0 && (
        <div className="land-note">
          Merged without a pipeline on {data.branch}:{" "}
          {data.noPipeline.map((m) => (
            <span key={m.iid} className="land-nopipe">
              <a className="chip chip-mr" href={m.webUrl} target="_blank" rel="noopener noreferrer">
                !{m.iid}
              </a>{" "}
              {m.title}
              {m.mergedBy && <span className="dim"> · merged by {who(m.mergedBy)}</span>}
            </span>
          ))}
        </div>
      )}
    </div>
  );
}

function LandingRow({ l, open, onToggle, known, now }: { l: Landing; open: boolean; onToggle: () => void; known: boolean; now: number }) {
  return (
    <div className="land-row" onClick={onToggle}>
      <button
        className="chev"
        aria-expanded={open}
        aria-label={`${open ? "Hide" : "Trace"} commit ${short(l.sha)}`}
        onClick={(e) => {
          e.stopPropagation();
          onToggle();
        }}
      >
        {open ? <IconChevronDown size={16} /> : <IconChevronRight size={16} />}
      </button>
      <span className="mono land-sha">{short(l.sha)}</span>
      <span className="land-title">
        <span className="land-commit">{l.title}</span>
        {l.mr ? (
          <span className="dim small">
            {" "}
            · via{" "}
            <a className="chip chip-mr" href={l.mr.webUrl} target="_blank" rel="noopener noreferrer" onClick={(e) => e.stopPropagation()}>
              !{l.mr.iid}
            </a>{" "}
            {who(l.mr.author)}
            {l.mr.mergedBy && <> · merged by {who(l.mr.mergedBy)}</>}
          </span>
        ) : known ? (
          <span className="dim small"> · direct push{l.user && <> by {who(l.user)}</>}</span>
        ) : (
          l.user && <span className="dim small"> · {who(l.user)}</span>
        )}
      </span>
      <a href={l.webUrl} target="_blank" rel="noopener noreferrer" onClick={(e) => e.stopPropagation()} title={`Pipeline #${l.id}`}>
        <StatusBadge status={l.status} />
      </a>
      <span className="dim small land-age" title={fullTime(l.createdAt)}>
        {timeAgo(l.createdAt, now)}
      </span>
    </div>
  );
}

// IncomingList lists every commit a landing (a merge or a push) brought in,
// with where each came from; each opens its own journey.
function IncomingList({ project, landing, now }: { project: string; landing: Landing; now: number }) {
  const [inc, setInc] = useState<Incoming>();
  const [error, setError] = useState("");
  const [open, setOpen] = useState<string>();
  useEffect(() => {
    const ctl = new AbortController();
    api
      .incoming(project, landing.id, landing.mr?.iid, ctl.signal)
      .then((d) => {
        setInc(d);
        if (d.commits.length === 1) setOpen(d.commits[0].sha);
      })
      .catch((e) => {
        if ((e as Error).name !== "AbortError") setError((e as Error).message);
      });
    return () => ctl.abort();
  }, [project, landing.id, landing.mr?.iid]);

  if (error) return <div className="incoming error-text">Couldn't list the incoming commits: {error}</div>;
  if (!inc) return <div className="incoming dim">Listing incoming commits…</div>;
  const n = inc.commits.length;
  return (
    <div className="incoming">
      <div className="incoming-head">
        <b>Incoming commits</b>
        <span className="dim">
          {" "}
          · {n}
          {inc.more ? "+" : ""} commit{n === 1 ? "" : "s"} came in with this {landing.mr ? "merge" : "push"}
          {inc.newBranch && " (it created the branch, so only its newest commit is shown)"}
        </span>
      </div>
      {inc.commits.map((c) => {
        const isOpen = open === c.sha;
        return (
          <div key={c.sha}>
            <div className="incoming-row" onClick={() => setOpen(isOpen ? undefined : c.sha)}>
              <button
                className="chev"
                aria-expanded={isOpen}
                aria-label={`${isOpen ? "Hide" : "Trace"} commit ${short(c.sha)}`}
                onClick={(e) => {
                  e.stopPropagation();
                  setOpen(isOpen ? undefined : c.sha);
                }}
              >
                {isOpen ? <IconChevronDown size={15} /> : <IconChevronRight size={15} />}
              </button>
              <span className="mono land-sha">{short(c.sha)}</span>
              <span className="land-title">
                {c.title}
                {c.author && <span className="dim small"> · {c.author}</span>}
              </span>
              <Origin c={c} />
            </div>
            {isOpen && (
              <TraceView
                project={project}
                sha={c.sha}
                mrIid={c.mr?.iid}
                pushedBy={c.author}
                ranIn={c.sha === inc.sha ? undefined : landing}
                now={now}
              />
            )}
          </div>
        );
      })}
      {inc.more && <div className="incoming-note">Showing the newest 100 commits.</div>}
    </div>
  );
}

function Origin({ c }: { c: IncomingCommit }) {
  if (c.merge) return <span className="origin o-merge">merge commit</span>;
  if (c.cherryFrom?.length) return <span className="origin o-cherry">cherry-picked from {short(c.cherryFrom[0])}</span>;
  if (c.mr) return <span className="origin o-mr">part of !{c.mr.iid}</span>;
  return <span className="origin o-push">pushed</span>;
}

type TraceProps = {
  project: string;
  sha: string;
  mrIid?: number;
  pushedBy?: string;
  // The pipeline a commit ran in when it has none of its own (it came in
  // with others; only the newest one runs).
  ranIn?: Landing;
  now: number;
};

// TraceView follows one commit: where it was cherry-picked from, its merge
// request and tries, the pipelines on it with what they started, the tags
// containing it, and where it was cherry-picked to.
function TraceView({ project, sha, mrIid, pushedBy, ranIn, now }: TraceProps) {
  const [tr, setTr] = useState<Trace>();
  const [error, setError] = useState("");
  const [follow, setFollow] = useState<string>();
  useEffect(() => {
    const ctl = new AbortController();
    api
      .trace(project, sha, mrIid, ctl.signal)
      .then(setTr)
      .catch((e) => {
        if ((e as Error).name !== "AbortError") setError((e as Error).message);
      });
    return () => ctl.abort();
  }, [project, sha, mrIid]);

  if (error) return <div className="trace error-text">Couldn't trace this commit: {error}</div>;
  if (!tr) return <div className="trace dim">Tracing {short(sha)}…</div>;
  const mr = tr.mr;
  const journey = (s: string) => (
    <button className="link-btn" onClick={() => setFollow(follow === s ? undefined : s)}>
      {follow === s ? "hide its journey" : "open its journey →"}
    </button>
  );
  return (
    <div className="trace">
      <div className="trace-step">
        <span className="trace-dot t-commit">
          <IconGitCommit size={12} aria-hidden />
        </span>
        <div>
          <b>Commit </b>
          <a className="mono" href={tr.commit.webUrl} target="_blank" rel="noopener noreferrer">
            {short(tr.commit.sha)}
          </a>{" "}
          “{tr.commit.title}”
          <span className="dim">
            {tr.commit.author && <> · {tr.commit.author}</>}
            {tr.commit.authoredAt && <> · {timeAgo(tr.commit.authoredAt, now)}</>}
          </span>
        </div>
      </div>

      {tr.cherryFrom?.map((o) => (
        <div key={o.sha}>
          <div className="trace-step">
            <span className="trace-dot t-cherry">
              <IconArrowBackUp size={12} aria-hidden />
            </span>
            <div>
              <b>Cherry-picked from </b>
              <a className="mono" href={o.webUrl} target="_blank" rel="noopener noreferrer">
                {short(o.sha)}
              </a>
              {o.missing ? (
                <span className="dim"> · not found in this project</span>
              ) : (
                <>
                  {o.title && <> “{o.title}”</>}
                  <span className="dim">
                    {o.branches && o.branches.length > 0 && <> · on {o.branches.join(", ")}</>}
                    {o.mr && <> · originally via </>}
                  </span>
                  {o.mr && (
                    <a className="chip chip-mr" href={o.mr.webUrl} target="_blank" rel="noopener noreferrer">
                      !{o.mr.iid}
                    </a>
                  )}{" "}
                  {journey(o.sha)}
                </>
              )}
            </div>
          </div>
          {follow === o.sha && <TraceView project={project} sha={o.sha} now={now} />}
        </div>
      ))}

      <div className="trace-step">
        <span className={`trace-dot ${mr ? "t-mr" : "t-push"}`}>{mr ? <IconGitMerge size={12} aria-hidden /> : <IconUpload size={12} aria-hidden />}</span>
        {mr ? (
          <div>
            <b>Came in via </b>
            <a className="chip chip-mr" href={mr.webUrl} target="_blank" rel="noopener noreferrer">
              !{mr.iid}
            </a>{" "}
            {mr.title}
            <span className="dim">
              {" "}
              · {mr.sourceBranch} → {mr.targetBranch}
              {mr.author && <> · opened by {who(mr.author)}</>}
              {mr.mergedBy && <> · merged by {who(mr.mergedBy)}</>}
              {mr.how && <> · {mr.how === "fast-forward" ? "fast-forwarded" : mr.how === "squash" ? "squashed" : "merge commit"}</>}
            </span>
            {mr.tries.length > 0 && (
              <div className="mr-tries trace-tries">
                <span className="dim">merge request tries:</span>
                {mr.more ? <span className="dim">+{mr.more} earlier →</span> : null}
                {mr.tries.map((t, i) => {
                  const f = t.failure;
                  const where = f?.child?.stage ? `${f.child.stage} › ${f.child.job}` : f?.stage ? `${f.stage} › ${f.job}` : "failed";
                  const ok = t.status === "success" || t.status === "success-with-warnings";
                  const tone = t.status === "failed" ? "bad" : ok ? "good" : "other";
                  return (
                    <span key={t.id} className="mr-try-wrap">
                      {i > 0 && <span className="dim">→</span>}
                      <a className={`mr-try mr-try-${tone}`} href={t.webUrl} target="_blank" rel="noopener noreferrer">
                        <span className="mono">#{t.id}</span> {t.status === "failed" ? where : ok ? "passed" : t.status}
                      </a>
                    </span>
                  );
                })}
              </div>
            )}
          </div>
        ) : (
          <div>
            <b>Pushed directly</b>
            <span className="dim">
              {pushedBy && <> by {pushedBy}</>} · no merge request
            </span>
          </div>
        )}
      </div>

      <div className="trace-step">
        <span className="trace-dot t-land">
          <IconArrowMerge size={12} aria-hidden />
        </span>
        <div>
          <b>Pipelines on {short(tr.commit.sha)}</b>
          {tr.runs.length === 0 &&
            (ranIn ? (
              <span className="dim">
                {" "}
                · none of its own: it came in with others and ran in{" "}
                <a className="mono" href={ranIn.webUrl} target="_blank" rel="noopener noreferrer">
                  #{ranIn.id}
                </a>{" "}
                <StatusBadge status={ranIn.status} />
              </span>
            ) : (
              <span className="dim"> · none of its own (it may have come in with later commits, which ran instead)</span>
            ))}
          {tr.runs.map((n) => (
            <Tree key={n.id} n={n} root />
          ))}
        </div>
      </div>

      {tr.tags.length > 0 && (
        <div className="trace-step">
          <span className="trace-dot t-tag">
            <IconTag size={12} aria-hidden />
          </span>
          <div>
            {tr.tags.map((t) => (
              <div key={t.name}>
                <b>In tag </b>
                <span className="mono">{t.name}</span>
                {t.run ? <Tree n={t.run} root /> : <span className="dim"> · no pipeline</span>}
              </div>
            ))}
          </div>
        </div>
      )}
      {tr.cherryTo && tr.cherryTo.length > 0 && (
        <div className="trace-step">
          <span className="trace-dot t-cherry">
            <IconArrowForwardUp size={12} aria-hidden />
          </span>
          <div>
            <b>Cherry-picked into</b>
            {tr.cherryTo.map((c) => (
              <div key={c.sha}>
                <span className="mono">{c.branch}</span> <span className="dim">as</span>{" "}
                <a className="mono" href={c.webUrl} target="_blank" rel="noopener noreferrer">
                  {short(c.sha)}
                </a>
                {c.at && <span className="dim"> · {timeAgo(c.at, now)}</span>} {journey(c.sha)}
                {follow === c.sha && <TraceView project={project} sha={c.sha} now={now} />}
              </div>
            ))}
          </div>
        </div>
      )}
      {tr.notes?.map((n) => (
        <div key={n} className="warn-text small">
          {n}
        </div>
      ))}
    </div>
  );
}

// Tree shows a pipeline and, nested, the pipelines it started.
function Tree({ n, root }: { n: TraceNode; root?: boolean }) {
  return (
    <div className={root ? "tree-root" : "tree-kid"}>
      <span className="tree-line">
        {!root && <IconCornerDownRight size={12} className="dim" aria-hidden />}
        {n.triggerJob && <span className="mono">{n.triggerJob}</span>}
        {n.triggerJob && <span className="dim">→</span>}
        {n.crossProject && <span className="dim">{n.project}</span>}
        {n.limited ? (
          <span className="dim">{n.id ? `#${n.id}` : "not started"}</span>
        ) : (
          <a className="mono" href={n.webUrl} target="_blank" rel="noopener noreferrer">
            #{n.id}
          </a>
        )}
        {root && n.source && <span className="dim">{n.source === "push" ? "push" : n.source.replace(/_/g, " ")}</span>}
        <StatusBadge status={n.status} />
        {n.failedStages && n.failedStages.length > 0 && <span className="error-text small">failed in {n.failedStages.join(", ")}</span>}
      </span>
      {n.children?.map((k) => (
        <Tree key={`${k.id}-${k.triggerJob ?? ""}`} n={k} />
      ))}
    </div>
  );
}
