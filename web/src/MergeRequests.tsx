import { useCallback, useEffect, useRef, useState } from "react";
import { IconAlertTriangle, IconChevronDown, IconChevronRight, IconGitBranch, IconGitMerge, IconRepeat, IconUsers } from "@tabler/icons-react";
import { api, type MRAuthor, type MRBranch, type MRItem, type MRReport, type MRRetries, type MRUser, type PipelineFailure, type Scope } from "./api";
import { StatusBadge } from "./status";
import { Fold } from "./Fold";
import { fullTime, timeAgo } from "./format";
import { windowOptions } from "./GroupedView";

const POLL = 30_000;
const ITEMS = 10;

type Props = { scope: Scope; window: string; gitRef: string; refreshKey: number; now: number };

const pct = (n: number, of: number) => (of ? `${Math.round((100 * n) / of)}%` : "–");

// MergeRequestsPanel counts the merge requests that ran pipelines in the
// range, by target branch, passing or failing by their latest pipeline.
export function MergeRequestsPanel({ scope, window, gitRef, refreshKey, now }: Props) {
  const [rep, setRep] = useState<MRReport>();
  const [error, setError] = useState("");
  const [openTarget, setOpenTarget] = useState<string>();
  const gen = useRef(0);

  const load = useCallback(
    async (g: number) => {
      try {
        const r = await api.mergeRequests(scope, { window, ref: gitRef });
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
    setOpenTarget(undefined);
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
  const tiles = rep
    ? [
        { key: "all", label: "Merge requests", n: rep.mergeRequests, sub: `to ${rep.branches.length} branch${rep.branches.length === 1 ? "" : "es"}` },
        { key: "success", label: "Passing", n: rep.passing, sub: pct(rep.passing, rep.mergeRequests) },
        { key: "failed", label: "Failing", n: rep.failing, sub: pct(rep.failing, rep.mergeRequests) },
        { key: "running", label: "Running / other", n: rep.other, sub: pct(rep.other, rep.mergeRequests) },
      ]
    : [];

  const summary = rep ? (
    <>
      · {rep.mergeRequests} merge request{rep.mergeRequests === 1 ? "" : "s"}
      {rep.mergeRequests > 0 && (
        <>
          {" "}
          · <span className={rep.failing ? "error-text" : ""}>{rep.failing} failing</span> · {rep.neededRetries} needed retries
        </>
      )}
    </>
  ) : error ? (
    "· unavailable"
  ) : (
    "· counting…"
  );

  return (
    <Fold icon={<IconGitMerge size={17} className="mr-icon" aria-hidden />} title="Merge requests" summary={summary}>
      <div className="fold-tools">
        <span className="dim small">
          Merge requests that ran pipelines in the {rangeLabel}
          {gitRef && <>, from or into {gitRef}</>}.
        </span>
      </div>

      {error && !rep && (
        <div className="fails-empty error-text">
          <IconAlertTriangle size={14} aria-hidden /> Merge requests unavailable: {error}
        </div>
      )}
      {!rep && !error && <div className="fails-empty">Counting merge requests…</div>}

      {rep && rep.mergeRequests > 0 && (
        <>
          <div className="tiles mr-tiles">
            {tiles.map((t) => (
              <div key={t.key} className={`tile tile-${t.key === "all" ? "mr" : t.key}`}>
                <span className="tile-label">{t.label}</span>
                <span className="tile-num">{t.n}</span>
                <span className="tile-sub">{t.sub}</span>
              </div>
            ))}
          </div>
          {rep.passing > 0 && <RetriesBox scope={scope} window={window} gitRef={gitRef} rep={rep} now={now} />}
          <div className="mr-row mr-cols" aria-hidden>
            <span />
            <span>Target branch</span>
            <span className="col-bar">Failing of merge requests</span>
            <span className="num">MRs</span>
            <span className="num">Failing</span>
            <span className="num col-pipes">Pipelines</span>
            <span className="num col-retry">Fails before pass</span>
          </div>
          {rep.branches.map((b) => (
            <BranchRow
              key={b.target}
              b={b}
              open={openTarget === b.target}
              onToggle={() => setOpenTarget(openTarget === b.target ? undefined : b.target)}
              detail={<MRList scope={scope} window={window} gitRef={gitRef} b={b} now={now} />}
            />
          ))}
          {rep.capped && (
            <div className="fails-foot warn-text">
              This range holds more pipelines than the dashboard reads; merge requests are counted from pipelines since {fullTime(rep.since)}.
            </div>
          )}
          <div className="fails-foot">
            A merge request counts as failing when its latest pipeline in the range failed. Fails before pass counts the failed tries before a merge
            request's latest passing pipeline, averaged over those that needed retries. Only tries in the range count. Click a branch for its merge
            requests.
          </div>
        </>
      )}
      {rep && rep.mergeRequests === 0 && (
        <div className="fails-empty">
          No merge request pipelines in the {rangeLabel}
          {gitRef && <> from or into {gitRef}</>}.
        </div>
      )}
    </Fold>
  );
}

type RowProps = { b: MRBranch; open: boolean; onToggle: () => void; detail: React.ReactNode };

function BranchRow({ b, open, onToggle, detail }: RowProps) {
  const label = b.target || "unknown target";
  return (
    <>
      <div className="mr-row" onClick={onToggle}>
        <button
          className="chev"
          aria-expanded={open}
          aria-label={open ? `Hide merge requests into ${label}` : `Show merge requests into ${label}`}
          onClick={(e) => {
            e.stopPropagation();
            onToggle();
          }}
        >
          {open ? <IconChevronDown size={16} /> : <IconChevronRight size={16} />}
        </button>
        <span className={`mr-target job-name${b.target ? "" : " dim"}`} title={b.target ? undefined : "The merge request couldn't be read, so its target branch is unknown"}>
          <IconGitBranch size={13} className="dim" aria-hidden /> {label}
        </span>
        <div className="mr-track" aria-hidden title={`${b.failing} failing, ${b.passing} passing, ${b.other} other`}>
          <div className="mr-track-fail" style={{ width: pct(b.failing, b.mergeRequests) }} />
          <div className="mr-track-other" style={{ width: pct(b.other, b.mergeRequests) }} />
        </div>
        <span className="num mr-count">{b.mergeRequests}</span>
        <span className={`num ${b.failing ? "mr-failing" : "dim"}`}>{b.failing ? `${b.failing} · ${pct(b.failing, b.mergeRequests)}` : "0"}</span>
        <span className="num dim col-pipes" title={`${b.failedPipelines} of ${b.pipelines} pipelines failed`}>
          {b.pipelines}
        </span>
        <span
          className="num col-retry"
          title={b.neededRetries ? `${b.neededRetries} merge request(s) failed ${b.failsBeforePass} time(s) in all before passing` : "No merge request needed a retry"}
        >
          {b.neededRetries ? `avg ${(b.failsBeforePass / b.neededRetries).toFixed(1)}` : <span className="dim">–</span>}
        </span>
      </div>
      {open && detail}
    </>
  );
}

type ListProps = { scope: Scope; window: string; gitRef: string; b: MRBranch; now: number };

// MRList lists one target branch's merge requests and, for failing ones,
// where their latest pipeline failed (read when the branch opens).
// useWhy reads where the failed tries of these merge requests failed, one
// request per target branch (cached on the server).
function useWhy(scope: Scope, window: string, gitRef: string, items: MRItem[], targetOf: (it: MRItem) => string) {
  const [why, setWhy] = useState<Record<string, PipelineFailure>>();
  const withFails = items.filter((i) => i.tries.some((t) => t.status === "failed"));
  const targets = [...new Set(withFails.map(targetOf))].sort();
  const key = `${targets.join("\x1f")}|${withFails.flatMap((i) => i.tries.map((t) => t.id)).join(",")}`;
  useEffect(() => {
    if (!targets.length) return;
    const ctl = new AbortController();
    Promise.all(targets.map((target) => api.mrFailures(scope, { window, ref: gitRef, target }, ctl.signal).catch(() => ({}))))
      .then((maps) => setWhy(Object.assign({}, ...maps)))
      .catch(() => {}); // the stage names from the pipeline still show
    return () => ctl.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [scope, window, gitRef, key]);
  return why;
}

function MRList({ scope, window, gitRef, b, now }: ListProps) {
  const [all, setAll] = useState(false);
  const why = useWhy(scope, window, gitRef, b.items, () => b.target);

  const items = all ? b.items : b.items.slice(0, ITEMS);
  return (
    <div className="stage-detail mr-list">
      {items.map((it) => (
        <MRRow key={`${it.project}!${it.iid}`} it={it} why={why} showProject={scope.kind === "group"} now={now} />
      ))}
      {b.items.length > ITEMS && (
        <div className="jobs-note">
          {all ? `Showing all ${b.items.length}.` : `Showing ${ITEMS} of ${b.items.length}, failing first.`}{" "}
          <button className="link-btn" onClick={() => setAll((v) => !v)}>
            {all ? "Show fewer" : "Show all"}
          </button>
        </div>
      )}
    </div>
  );
}

function MRRow({ it, why, showProject, now }: { it: MRItem; why?: Record<string, PipelineFailure>; showProject: boolean; now: number }) {
  const title = it.title || `Merge request !${it.iid}`;
  return (
    <div className="mr-item">
      <span className="mr-main">
        <span className="mr-title-line">
          <a className="chip chip-mr" href={it.webUrl} target="_blank" rel="noopener noreferrer" title="Open the merge request">
            !{it.iid}
          </a>
          <a className="mr-title" href={it.webUrl} target="_blank" rel="noopener noreferrer">
            {title}
          </a>
          {it.sourceBranch && <span className="dim small">· {it.sourceBranch}</span>}
          {showProject && <span className="dim small">· {it.project}</span>}
        </span>
        <Tries it={it} why={why} />
      </span>
      <a href={it.latestUrl} target="_blank" rel="noopener noreferrer" title={`Latest pipeline #${it.latestId}`}>
        <StatusBadge status={it.status} />
      </a>
      <span className="dim small mr-runs">
        {it.runs} run{it.runs === 1 ? "" : "s"}
        {it.failed ? `, ${it.failed} failed` : ""}
      </span>
      <span className="dim small mr-age" title={fullTime(it.lastAt)}>
        {timeAgo(it.lastAt, now)}
      </span>
    </div>
  );
}

// Tries lists a merge request's tries, oldest first: where each failed try
// failed (the child pipeline's stage for a trigger job, once read) and the pass.
function Tries({ it, why }: { it: MRItem; why?: Record<string, PipelineFailure> }) {
  const lead =
    it.status === "failed"
      ? `failing, ${it.runs} tr${it.runs === 1 ? "y" : "ies"}:`
      : passed(it.status)
        ? it.failsBeforePass
          ? `failed ${it.failsBeforePass}× before passing:`
          : "passed first time"
        : `${it.runs} tr${it.runs === 1 ? "y" : "ies"}:`;
  const earlier = it.runs - it.tries.length;
  return (
    <span className="mr-tries">
      <span className="dim">{lead}</span>
      {earlier > 0 && <span className="dim">+{earlier} earlier →</span>}
      {it.tries.map((t, i) => {
        const w = why?.[String(t.id)];
        const where = w?.child?.stage
          ? `${w.child.stage} › ${w.child.job}`
          : w?.stage && !w.trigger
            ? `${w.stage} › ${w.job}`
            : t.failedStages?.join(", ") || "failed";
        const tip = w?.child?.stage
          ? `${w.stage} › ${w.job} → child #${w.child.leafId ?? w.child.childId} failed in ${w.child.stage} › ${w.child.job}`
          : undefined;
        const tone = t.status === "failed" ? "bad" : passed(t.status) ? "good" : "other";
        const text = t.status === "failed" ? where : passed(t.status) ? "passed" : t.status;
        return (
          <span key={t.id} className="mr-try-wrap">
            {i > 0 && <span className="dim">→</span>}
            <a className={`mr-try mr-try-${tone}`} href={t.webUrl} target="_blank" rel="noopener noreferrer" title={tip ?? `Pipeline #${t.id}: ${t.status}`}>
              <span className="mono">#{t.id}</span> {text}
            </a>
          </span>
        );
      })}
    </span>
  );
}

const passed = (s: string) => s === "success" || s === "success-with-warnings";

type RetriesProps = { scope: Scope; window: string; gitRef: string; rep: MRReport; now: number };

// RetriesBox: how merge requests got to passing, and the stages that failed on
// the way (a trigger stage counts as the child pipeline's failed stage).
function RetriesBox({ scope, window, gitRef, rep, now }: RetriesProps) {
  const [r, setR] = useState<MRRetries>();
  const version = `${rep.failsBeforePass}|${rep.pipelines}|${rep.neededRetries}`;
  useEffect(() => {
    const ctl = new AbortController();
    api
      .mrRetries(scope, { window, ref: gitRef }, ctl.signal)
      .then(setR)
      .catch(() => setR({ runs: 0, stages: [], partial: true }));
    return () => ctl.abort();
  }, [scope, window, gitRef, version]);

  const max = Math.max(1, ...(r?.stages.map((s) => s.count) ?? []));
  const stats = [
    { label: "Passed first time", n: String(rep.passedFirstTry) },
    { label: "Needed retries", n: String(rep.neededRetries), bad: rep.neededRetries > 0 },
    { label: "Failed tries before passing", n: String(rep.failsBeforePass) },
    { label: "Avg failures before passing", n: rep.neededRetries ? (rep.failsBeforePass / rep.neededRetries).toFixed(1) : "–" },
  ];
  return (
    <div className="retry-box">
      <div className="retry-head">
        <IconRepeat size={15} aria-hidden />
        <b>Failures before passing</b>
        <span className="dim">
          · {rep.passing} merge request{rep.passing === 1 ? "" : "s"} passing now
        </span>
      </div>
      <div className="retry-stats">
        {stats.map((s) => (
          <div key={s.label} className="retry-stat">
            <span className="retry-label">{s.label}</span>
            <span className={`retry-num${s.bad ? " bad" : ""}`}>{s.n}</span>
          </div>
        ))}
      </div>
      {rep.failsBeforePass > 0 && (
        <>
          <div className="retry-sub">Stages that failed before a merge request passed</div>
          {!r && <div className="retry-sub">Reading the failed tries…</div>}
          {r?.stages.map((s) => (
            <div key={s.name} className="child-stage">
              <span className="job-name">{s.name}</span>
              <div className="fail-track" aria-hidden>
                <div className="fail-fill" style={{ width: `${Math.round((100 * s.count) / max)}%` }} />
              </div>
              <span className="fail-count">{s.count}</span>
            </div>
          ))}
          {r?.partial && <div className="retry-sub warn-text">Some trigger stages couldn't be followed into their child pipelines, so they show as the parent's stage.</div>}
        </>
      )}
      {rep.authors.length > 0 && <ByAuthor scope={scope} window={window} gitRef={gitRef} rep={rep} now={now} />}
    </div>
  );
}

const TOP_AUTHORS = 5;

const userKey = (u?: MRUser) => u?.username ?? "";
const avg = (a: MRAuthor) => (a.neededRetries ? a.failsBeforePass / a.neededRetries : 0);

// ByAuthor: per merge request author, how their passing merge requests got
// there. Click a person for their merge requests and each try.
function ByAuthor({ scope, window, gitRef, rep, now }: RetriesProps) {
  const [sortBy, setSortBy] = useState<"total" | "avg">("total");
  const [open, setOpen] = useState<string>();
  const [all, setAll] = useState(false);
  const authors = [...rep.authors];
  if (sortBy === "avg") authors.sort((a, b) => avg(b) - avg(a) || b.failsBeforePass - a.failsBeforePass || userKey(a.user).localeCompare(userKey(b.user)));
  const shown = all ? authors : authors.slice(0, TOP_AUTHORS);
  const max = Math.max(1, ...authors.map((a) => a.failsBeforePass));
  return (
    <div className="by-author">
      <div className="by-author-head">
        <IconUsers size={15} aria-hidden />
        <b>By author</b>
        <span className="dim">· merge request author, passing merge requests</span>
        {authors.length > 1 && (
          <span className="seg" role="group" aria-label="Sort authors">
            <button className={sortBy === "total" ? "on" : ""} aria-pressed={sortBy === "total"} onClick={() => setSortBy("total")}>
              Most failed tries
            </button>
            <button className={sortBy === "avg" ? "on" : ""} aria-pressed={sortBy === "avg"} onClick={() => setSortBy("avg")}>
              Highest average
            </button>
          </span>
        )}
      </div>
      <div className="author-row author-cols" aria-hidden>
        <span />
        <span>Author</span>
        <span className="num">MRs</span>
        <span className="num">First time</span>
        <span className="num">Retried</span>
        <span className="col-bar">Failed tries before pass</span>
        <span className="num" />
        <span className="num">Avg</span>
      </div>
      {shown.map((a) => {
        const k = userKey(a.user);
        const isOpen = open === k;
        return (
          <div key={k}>
            <div className="author-row" onClick={() => setOpen(isOpen ? undefined : k)}>
              <button
                className="chev"
                aria-expanded={isOpen}
                aria-label={`${isOpen ? "Hide" : "Show"} merge requests by ${a.user?.name || a.user?.username || "unknown author"}`}
                onClick={(e) => {
                  e.stopPropagation();
                  setOpen(isOpen ? undefined : k);
                }}
              >
                {isOpen ? <IconChevronDown size={16} /> : <IconChevronRight size={16} />}
              </button>
              <span className="author-name" title={a.user ? `@${a.user.username}` : "The merge request couldn't be read"}>
                <Avatar u={a.user} />
                <span className={a.user ? "" : "dim"}>{a.user?.name || a.user?.username || "unknown author"}</span>
              </span>
              <span className="num">{a.passing}</span>
              <span className="num">{a.passedFirstTry}</span>
              <span className={`num${a.neededRetries ? " author-bad" : " dim"}`}>{a.neededRetries}</span>
              <div className="fail-track col-bar" aria-hidden>
                <div className="fail-fill" style={{ width: `${Math.round((100 * a.failsBeforePass) / max)}%` }} />
              </div>
              <span className={`num${a.failsBeforePass ? " author-total" : " dim"}`}>{a.failsBeforePass}</span>
              <span className="num">{a.neededRetries ? avg(a).toFixed(1) : <span className="dim">–</span>}</span>
            </div>
            {isOpen && <AuthorMRs scope={scope} window={window} gitRef={gitRef} rep={rep} author={k} now={now} />}
          </div>
        );
      })}
      {authors.length > TOP_AUTHORS && (
        <button className="link-btn fails-more" onClick={() => setAll((v) => !v)}>
          {all ? `Show top ${TOP_AUTHORS}` : `Show all ${authors.length}`}
        </button>
      )}
    </div>
  );
}

function AuthorMRs({ scope, window, gitRef, rep, author, now }: RetriesProps & { author: string }) {
  const targetOf = new Map<MRItem, string>();
  const items: MRItem[] = [];
  for (const b of rep.branches) {
    for (const it of b.items) {
      if (userKey(it.author) === author && passed(it.status)) {
        items.push(it);
        targetOf.set(it, b.target);
      }
    }
  }
  items.sort((a, b) => b.failsBeforePass - a.failsBeforePass || b.latestId - a.latestId);
  const why = useWhy(scope, window, gitRef, items, (it) => targetOf.get(it) ?? "");
  return (
    <div className="stage-detail mr-list author-mrs">
      {items.map((it) => (
        <MRRow key={`${it.project}!${it.iid}`} it={it} why={why} showProject={scope.kind === "group"} now={now} />
      ))}
    </div>
  );
}

const avatarTones = ["#fde2e4", "#dcfce7", "#dbeafe", "#ede9fe", "#fef3c7", "#cffafe"];
const avatarText = ["#9f1239", "#166534", "#1e40af", "#5b21b6", "#92400e", "#155e75"];

function Avatar({ u }: { u?: MRUser }) {
  if (u?.avatarUrl) return <img className="avatar" src={u.avatarUrl} alt="" />;
  const name = u?.name || u?.username || "?";
  const initials = name
    .split(/[\s._-]+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((w) => w[0]!.toUpperCase())
    .join("");
  let h = 0;
  for (const c of u?.username ?? "") h = (h * 31 + c.charCodeAt(0)) >>> 0;
  const i = h % avatarTones.length;
  return (
    <span className="avatar avatar-initials" style={{ background: avatarTones[i], color: avatarText[i] }} aria-hidden>
      {initials || "?"}
    </span>
  );
}
