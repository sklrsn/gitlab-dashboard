import { useCallback, useEffect, useRef, useState } from "react";
import { IconAlertTriangle, IconBan, IconUsers } from "@tabler/icons-react";
import { api, type AbuserView, type Visitor, type VisitorsReport } from "./api";
import { abuseText } from "./AbuseBanner";
import { Fold } from "./Fold";
import { fullTime, timeAgo } from "./format";
import { windowOptions } from "./GroupedView";

const POLL = 30_000;

type Props = { window: string; refreshKey: number; now: number };

// VisitorsPanel lists the addresses that used the dashboard: open tabs,
// reloads and request rate, with heavy users first, so they can be limited
// at the reverse proxy. Kept in server memory since the last restart.
export function VisitorsPanel({ window, refreshKey, now }: Props) {
  const [rep, setRep] = useState<VisitorsReport>();
  const [error, setError] = useState("");
  const gen = useRef(0);

  const load = useCallback(
    async (g: number) => {
      try {
        const r = await api.visitors(window);
        if (g !== gen.current) return;
        setRep(r);
        setError("");
      } catch (e) {
        if (g === gen.current) setError((e as Error).message);
      }
    },
    [window],
  );

  useEffect(() => {
    load(++gen.current);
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
  const summary = rep ? (
    <>
      · {rep.addresses} address{rep.addresses === 1 ? "" : "es"}
      {rep.heavy > 0 && (
        <>
          {" "}
          · <span className="error-text">{rep.heavy} heavy</span>
        </>
      )}
      {rep.blocked > 0 && (
        <>
          {" "}
          · <span className="error-text">{rep.blocked} abusive</span>
        </>
      )}{" "}
      · counting since restart {timeAgo(rep.since, now)}
    </>
  ) : error ? (
    "· unavailable"
  ) : (
    "· counting…"
  );

  return (
    <Fold icon={<IconUsers size={17} className="vis-icon" aria-hidden />} title="Visitors" badge={<span className="beta">Beta</span>} summary={summary}>
      {error && !rep && (
        <div className="fails-empty error-text">
          <IconAlertTriangle size={14} aria-hidden /> Visitors unavailable: {error}
        </div>
      )}
      {rep && (
        <>
          <div className="vis-stats">
            <div className="vis-stat">
              <span className="retry-label">Requests / min now</span>
              <span className="retry-num">{Math.round(rep.reqPerMin)}</span>
            </div>
            <div className="vis-stat">
              <span className="retry-label">From the busiest address</span>
              <span className={`retry-num${rep.heaviestPct >= 50 && rep.addresses > 1 ? " bad" : ""}`}>{rep.heaviestPct}%</span>
            </div>
            <div className="vis-stat" title="The dashboard reuses GitLab answers across viewers, so most requests never reach GitLab.">
              <span className="retry-label">GitLab calls / min</span>
              <span className="retry-num">{rep.gitlabPerMin}</span>
            </div>
          </div>
          <div className="vis-row vis-cols" aria-hidden>
            <span>Host · address</span>
            <span>Browser</span>
            <span className="num" title="Tabs heard from in the last minute or so. A closed tab drops out within about a minute.">
              Tabs
            </span>
            <span className="num">Reloads 5m</span>
            <span className="num">Last seen</span>
            <span />
          </div>
          {rep.visitors.length === 0 && <div className="fails-empty">No visitors in the {rangeLabel} since the last restart.</div>}
          {rep.visitors.map((v) => (
            <VisitorRow key={v.address} v={v} now={now} maxTabs={rep.maxTabs} maxReloads={rep.maxReloads} />
          ))}
          {rep.abusers.length > 0 && (
            <>
              <div className="abusers-head">
                <IconBan size={15} className="tone-text-failed" aria-hidden />
                <b>Abusers</b>
                <span className="dim small">
                  · more than {plural(rep.maxTabs, "tab")} or {rep.maxReqPerMin} requests a minute for 15 minutes, or more than {rep.maxReloads} reloads in 5 minutes
                </span>
              </div>
              <div className="ab-row vis-cols" aria-hidden>
                <span>Host · address</span>
                <span className="num">Episodes</span>
                <span className="num">Peak</span>
                <span className="num">Last</span>
                <span />
              </div>
              {rep.abusers.map((a) => (
                <AbuserRow key={a.address} a={a} now={now} />
              ))}
            </>
          )}
          <div className="fails-foot">
            Heavy: more than {plural(rep.maxTabs, "tab")} open, or more than {rep.maxReloads} reloads in 5 minutes.
          </div>
        </>
      )}
    </Fold>
  );
}

function AbuserRow({ a, now }: { a: AbuserView; now: number }) {
  const shortHost = a.host?.split(".")[0];
  return (
    <div className="ab-row">
      <span className="vis-who" title={a.host ? `${a.host} · ${a.address}` : a.address}>
        {shortHost ? <b>{shortHost}</b> : null}
        {a.you && <b className="vis-you">(you)</b>}
        <span className={`mono${shortHost ? " dim" : ""}`}>{a.address}</span>
        <span className="dim small">{a.reason}</span>
      </span>
      <span className="num">{a.episodes}</span>
      <span className="num vis-bad">{abuseText(a)}</span>
      <span className="num dim" title={`First abusive ${fullTime(a.first)}`}>
        {timeAgo(a.last, now)}
      </span>
      <span className="vis-flag">
        {a.blocked ? (
          <span className="pill-bad" title={a.until ? `Until ${fullTime(a.until)}` : undefined}>
            in block list
          </span>
        ) : a.never ? (
          <span className="dim small">whitelisted</span>
        ) : (
          <span className="dim small">block expired</span>
        )}
      </span>
    </div>
  );
}

function plural(n: number, word: string) {
  return `${n} ${word}${n === 1 ? "" : "s"}`;
}

function VisitorRow({ v, now, maxTabs, maxReloads }: { v: Visitor; now: number; maxTabs: number; maxReloads: number }) {
  const shortHost = v.host?.split(".")[0];
  const idle = v.tabs === 0 && v.reqPerMin === 0;
  return (
    <div className={`vis-row${v.heavy ? " vis-heavy" : ""}`}>
      <span className="vis-who" title={v.host ? `${v.host} · ${v.address}` : v.address}>
        {shortHost ? <b>{shortHost}</b> : null}
        {v.you && <b className="vis-you">(you)</b>}
        <span className={`mono${shortHost ? " dim" : ""}`}>{v.address}</span>
        {!shortHost && <span className="dim small">no name</span>}
      </span>
      <span className="dim">{v.browser}</span>
      <span className={`num${v.tabs > maxTabs ? " vis-bad" : ""}`}>{v.tabs}</span>
      <span className={`num${v.reloads > maxReloads ? " vis-bad" : ""}`}>{v.reloads}</span>
      <span className="num dim" title={`First seen ${fullTime(v.firstSeen)}, ${v.requests} requests in all`}>
        {timeAgo(v.lastSeen, now)}
      </span>
      <span className="vis-flag">
        {v.heavy ? <span className="pill-bad">heavy</span> : idle ? <span className="dim small">idle</span> : <span className="pill-ok">normal</span>}
      </span>
    </div>
  );
}
