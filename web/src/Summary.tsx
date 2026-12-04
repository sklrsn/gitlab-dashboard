import { useCallback, useEffect, useRef, useState } from "react";
import {
  IconAlertTriangle,
  IconBan,
  IconCheck,
  IconChevronDown,
  IconChevronRight,
  IconList,
  IconLoader2,
  IconX,
  type Icon,
} from "@tabler/icons-react";
import { api, type Scope, type StageFailures, type Summary } from "./api";
import { StageDetail } from "./StageJobs";
import { Fold } from "./Fold";
import { fullTime, timeAgo } from "./format";
import { windowOptions } from "./GroupedView";

const POLL = 30_000;
const TOP = 5;

type Props = {
  scope: Scope;
  window: string;
  gitRef: string;
  status: string;
  onStatus: (status: string) => void;
  refreshKey: number;
  now: number;
};

type Tile = { key: string; label: string; icon: Icon; tone: string; status?: string; count: (s: Summary) => number };

const tiles: Tile[] = [
  { key: "all", label: "Pipelines", icon: IconList, tone: "all", status: "", count: (s) => s.pipelines },
  { key: "passed", label: "Passed", icon: IconCheck, tone: "success", status: "success", count: (s) => s.passed },
  { key: "failed", label: "Failed", icon: IconX, tone: "failed", status: "failed", count: (s) => s.failed },
  { key: "canceled", label: "Canceled", icon: IconBan, tone: "neutral", status: "canceled", count: (s) => s.canceled },
  // Several statuses; GitLab filters by one at a time, so this tile doesn't filter.
  { key: "other", label: "Running / other", icon: IconLoader2, tone: "running", count: (s) => s.other },
];

const pct = (n: number, of: number) => (of ? `${Math.round((100 * n) / of)}%` : "–");

// SummaryPanel shows counts by outcome for the range, and where failed pipelines fail.
export function SummaryPanel({ scope, window, gitRef, status, onStatus, refreshKey, now }: Props) {
  const [sum, setSum] = useState<Summary>();
  const [error, setError] = useState("");
  const [view, setView] = useState<"stage" | "pipe">("stage");
  const [openKey, setOpenKey] = useState<string>();
  const [showAll, setShowAll] = useState(false);
  const gen = useRef(0);

  const load = useCallback(
    async (g: number) => {
      try {
        const s = await api.summary(scope, { window, ref: gitRef });
        if (g !== gen.current) return;
        setSum(s);
        setError("");
      } catch (e) {
        if (g === gen.current) setError((e as Error).message);
      }
    },
    [scope, window, gitRef],
  );

  useEffect(() => {
    const g = ++gen.current;
    setSum(undefined);
    setError("");
    setOpenKey(undefined);
    setShowAll(false);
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
  }, [sum, load]);

  const rangeLabel = windowOptions.find((w) => w.value === window)?.label.toLowerCase() ?? "range";

  if (error && !sum) {
    return (
      <div className="banner error">
        <IconAlertTriangle size={16} aria-hidden /> Counts unavailable: {error}
      </div>
    );
  }

  const rows = sum ? (view === "stage" ? sum.byStage : sum.byPipelineStage) : [];
  const shown = showAll ? rows : rows.slice(0, TOP);
  const max = Math.max(1, ...rows.map((r) => r.count));

  return (
    <section className="summary" aria-label="Pipeline counts">
      <div className="tiles">
        {tiles.map((t) => {
          const n = sum ? t.count(sum) : undefined;
          const sub = !sum
            ? " "
            : t.key === "all"
              ? sum.passed + sum.failed
                ? `${pct(sum.passed, sum.passed + sum.failed)} pass rate`
                : "no finished runs"
              : pct(n ?? 0, sum.pipelines);
          const I = t.icon;
          const body = (
            <>
              <span className="tile-label">
                <I size={14} className={`tone-text-${t.tone}`} aria-hidden /> {t.label}
              </span>
              <span className="tile-num">{n ?? "…"}</span>
              <span className="tile-sub">{sub}</span>
            </>
          );
          if (t.status === undefined) {
            return (
              <div key={t.key} className={`tile tile-${t.tone}`} title="Running, pending, manual, skipped, created or scheduled">
                {body}
              </div>
            );
          }
          const on = status === t.status;
          return (
            <button
              key={t.key}
              className={`tile tile-${t.tone}${on ? " on" : ""}`}
              aria-pressed={on}
              onClick={() => onStatus(on || t.key === "all" ? "" : t.status!)}
              title={t.key === "all" ? "Show every status" : `Show only ${t.label.toLowerCase()} pipelines`}
            >
              {body}
            </button>
          );
        })}
      </div>

      {sum && sum.pipelines > 0 && (
        <div className="stack" aria-hidden>
          <span className="tone-bg-success" style={{ width: pct(sum.passed, sum.pipelines) }} />
          <span className="tone-bg-failed" style={{ width: pct(sum.failed, sum.pipelines) }} />
          <span className="tone-bg-neutral" style={{ width: pct(sum.canceled, sum.pipelines) }} />
          <span className="tone-bg-running" style={{ width: pct(sum.other, sum.pipelines) }} />
        </div>
      )}
      {sum && (
        <div className="summary-note">
          Top-level pipelines in the {rangeLabel}
          {window === "100" && sum.since && <> (since {timeAgo(sum.since, now)})</>}
          {gitRef && <> on {gitRef}</>}. Child pipelines count under their parent; the status filter doesn't change these numbers.
          {sum.capped && (
            <span className="warn-text"> This range holds more pipelines than the dashboard reads; counts cover pipelines since {fullTime(sum.since)}.</span>
          )}
        </div>
      )}

      {sum && (
        <Fold
          icon={<IconAlertTriangle size={16} className="tone-text-failed" aria-hidden />}
          title="Where pipelines fail"
          summary={
            <>
              · {sum.failed} failed pipeline{sum.failed === 1 ? "" : "s"}
              {sum.byStage[0] && (
                <>
                  {" "}
                  · most in {sum.byStage[0].stage} ({sum.byStage[0].count})
                </>
              )}
            </>
          }
        >
          <div className="fold-tools">
            <span className="dim small">Stages that failed in the {rangeLabel}'s failed pipelines.</span>
            {rows.length > 0 && (
              <span className="seg" role="group" aria-label="Breakdown">
                <button className={view === "stage" ? "on" : ""} aria-pressed={view === "stage"} onClick={() => setView("stage")}>
                  By stage
                </button>
                <button className={view === "pipe" ? "on" : ""} aria-pressed={view === "pipe"} onClick={() => setView("pipe")}>
                  By pipeline · stage
                </button>
              </span>
            )}
          </div>
          {rows.length === 0 && <div className="fails-empty">No failed pipelines in this range.</div>}
          {shown.map((r) => (
            <FailRow
              key={r.key}
              r={r}
              max={max}
              failed={sum.failed}
              open={openKey === r.key}
              onToggle={() => setOpenKey(openKey === r.key ? undefined : r.key)}
              detail={<StageDetail scope={scope} window={window} gitRef={gitRef} r={r} showProject={scope.kind === "group"} now={now} />}
            />
          ))}
          {rows.length > TOP && (
            <button className="link-btn fails-more" onClick={() => setShowAll((s) => !s)}>
              {showAll ? "Show top 5" : `Show all ${rows.length}`}
            </button>
          )}
          {rows.length > 0 && <div className="fails-foot">A failed pipeline counts once for each stage that failed. Click a row to see its failed jobs.</div>}
        </Fold>
      )}
    </section>
  );
}

type FailRowProps = { r: StageFailures; max: number; failed: number; open: boolean; onToggle: () => void; detail: React.ReactNode };

function FailRow({ r, max, failed, open, onToggle, detail }: FailRowProps) {
  return (
    <>
      <div className="fail-row" onClick={onToggle}>
        <button
          className="chev"
          aria-expanded={open}
          aria-label={open ? `Hide failed jobs in ${r.stage}` : `Show failed jobs in ${r.stage}`}
          onClick={(e) => {
            e.stopPropagation();
            onToggle();
          }}
        >
          {open ? <IconChevronDown size={16} /> : <IconChevronRight size={16} />}
        </button>
        <div className="fail-label">
          <span className="fail-name">
            {r.pipeline && <span className="dim">{r.pipeline} › </span>}
            {r.stage}
          </span>
          {r.pipelines && r.pipelines.length > 0 && (
            <span className="fail-chips">
              {r.pipelines.slice(0, 4).map((p) => (
                <span key={p.name} className="mini-chip">
                  {p.name} {p.count}
                </span>
              ))}
              {r.pipelines.length > 4 && <span className="mini-chip">+{r.pipelines.length - 4}</span>}
            </span>
          )}
        </div>
        <div className="fail-track" aria-hidden>
          <div className="fail-fill" style={{ width: `${Math.round((100 * r.count) / max)}%` }} />
        </div>
        <div className="fail-count">{r.count}</div>
        <div className="fail-share">{pct(r.count, failed)} of fails</div>
      </div>
      {open && detail}
    </>
  );
}
