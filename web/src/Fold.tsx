import { useState, type ReactNode } from "react";
import { IconChevronDown, IconChevronRight } from "@tabler/icons-react";

type Props = { icon: ReactNode; title: string; badge?: ReactNode; summary?: ReactNode; label?: string; children: ReactNode };

// Fold is a section that starts folded for everyone: just a header with a
// one-line summary. Its body mounts only when opened, so nothing in it loads
// until then.
export function Fold({ icon, title, badge, summary, label, children }: Props) {
  const [open, setOpen] = useState(false);
  return (
    <section className={`fails fold${open ? " open" : ""}`} aria-label={label ?? title}>
      <button className="fold-head" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
        {open ? <IconChevronDown size={16} aria-hidden /> : <IconChevronRight size={16} aria-hidden />}
        {icon}
        <span className="fails-title">{title}</span>
        {badge}
        {summary && <span className="dim small fold-sum">{summary}</span>}
      </button>
      {open && <div className="fold-body">{children}</div>}
    </section>
  );
}
