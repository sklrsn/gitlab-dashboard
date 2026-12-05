import { useEffect, useState } from "react";
import { IconAlertOctagon } from "@tabler/icons-react";
import { api, type AbuserView } from "./api";

const POLL = 30_000;

// abuseText gives the peak that matches why the address was last abusive.
export const abuseText = (a: AbuserView) =>
  a.reason.includes("tabs open")
    ? `${a.peakTabs} tabs · ${a.peakReloads} reloads/5m`
    : a.reason.includes("requests a minute")
      ? `${Math.round(a.peakReqPerMin)} requests/min`
      : a.reason.includes("reloads")
        ? `${a.peakReloads} reloads/5m`
        : a.reason;

// untilText says when a block runs out: "until 14:05", "until tomorrow 14:05"
// or "until 6 Dec 14:05".
export function untilText(until?: string, now = Date.now()): string {
  if (!until) return "";
  const d = new Date(until);
  const time = d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  const day = (t: number) => new Date(t).toDateString();
  if (day(d.getTime()) === day(now)) return `until ${time}`;
  if (day(d.getTime()) === day(now + 24 * 3600 * 1000)) return `until tomorrow ${time}`;
  return `until ${d.toLocaleDateString([], { day: "numeric", month: "short" })} ${time}`;
}

// AbuseBanner names, at the top of the page for everyone, the addresses in
// the block list. blocking says whether the list is actually used to block.
export function AbuseBanner({ blocking }: { blocking: boolean }) {
  const [list, setList] = useState<AbuserView[]>([]);
  useEffect(() => {
    let alive = true;
    const load = () =>
      api
        .abusers()
        .then((l) => alive && setList(l))
        .catch(() => {});
    load();
    const t = setInterval(() => !document.hidden && load(), POLL);
    return () => {
      alive = false;
      clearInterval(t);
    };
  }, []);
  if (list.length === 0) return null;
  return (
    <div className="abuse-banner" role="alert">
      <IconAlertOctagon size={22} className="abuse-icon" aria-hidden />
      <div>
        {blocking ? (
          <>
            <b>Blocked for heavy dashboard use</b>
            <div className="abuse-sub">Too many reloads, or too many open tabs or requests for 15 minutes or more. Each block lifts at the time shown.</div>
          </>
        ) : (
          <>
            <b>Heavy dashboard use: {list.length === 1 ? "this address" : "these addresses"} may be blocked</b>
            <div className="abuse-sub">
              Too many reloads, or too many open tabs or requests for 15 minutes or more. Close extra tabs and stop reloading.
            </div>
          </>
        )}
        <div className="abuse-list">
          {list.map((a) => (
            <span key={a.address} className="abuse-who" title={a.reason}>
              {a.host && <b>{a.host.split(".")[0]}</b>}
              {a.you && <b>(you)</b>}
              <span className="mono">{a.address}</span>
              <span className="abuse-chip">{abuseText(a)}</span>
              {blocking && a.until && (
                <span className="abuse-until" title={new Date(a.until).toLocaleString()}>
                  · {untilText(a.until)}
                </span>
              )}
            </span>
          ))}
        </div>
      </div>
    </div>
  );
}
