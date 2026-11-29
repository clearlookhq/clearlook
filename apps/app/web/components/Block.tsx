import type { ReactNode } from 'react'

/* a settings section (SettingsKit's look): a soft grey panel, its title and one short line on the
 * grey, and ONE white surface inside. Each child is a row of that surface, split by hairlines;
 * tables sit flat in it at any depth (no second rounded body, no second outline: the surface is
 * already the card), and a row holding a table loses its padding so the table runs edge to edge.
 * Radii nest: 14 outside = 10 inside + 4 padding. */
export function Block({
  title,
  help,
  children,
  action,
}: {
  title: string;
  help?: ReactNode;
  children: ReactNode;
  action?: ReactNode;
}) {
  return (
    <section aria-label={title} className="mt-6 rounded-[14px] bg-[color-mix(in_oklab,var(--neutral-3)_65%,var(--panel))] p-1">
      <div className="flex flex-wrap items-center justify-between gap-3 px-4 pt-3 pb-2.5">
        <div className="min-w-0">
          <h2 className="text-md font-medium text-balance text-fg-1">{title}</h2>
          {help && <p className="mt-0.5 max-w-[560px] text-sm text-pretty text-fg-3">{help}</p>}
        </div>
        {action}
      </div>
      <div className="flex flex-col divide-y divide-[var(--neutral-4)] overflow-hidden rounded-[10px] bg-raised shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.04)] [&>*]:px-5 [&>*]:py-4 [&>ul]:p-0 [&>*:has([role=table])]:p-0 [&_[role=table]]:rounded-none [&_[role=table]]:bg-transparent [&_[role=table]]:p-0 [&_[role=table]_[role=rowgroup]]:rounded-none [&_[role=table]_[role=rowgroup]]:bg-transparent [&_[role=table]_[role=rowgroup]]:shadow-[inset_0_1px_0_var(--neutral-4)] [&_[role=table]_[role=row]]:px-5">
        {children}
      </div>
    </section>
  );
}

/** a row of a Block's surface (kept so older sections read the same) */
export function Card({ children, className = '' }: { children: ReactNode; className?: string }) {
  return <div data-card className={className}>{children}</div>;
}
