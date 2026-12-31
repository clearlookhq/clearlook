import { AnimatePresence, motion, useReducedMotion } from "motion/react";
import { createPortal } from "react-dom";
import {
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { Check, ChevronDown, ChevronRight, ChevronsUpDown, Copy, MoreHorizontal, Plus, Search, XCircle } from "lucide-react";
import { geoOrthographic, geoPath, geoGraticule10 } from "d3-geo";
import { feature, mesh } from "topojson-client";
import type { Topology, GeometryCollection } from "topojson-specification";
import countries from "world-atlas/countries-110m.json";
import { cn } from "./cn";
import { buttonClass } from "./primitives";

/* ─────────────────────────────────────────────────────────
 * PRODUCT PATTERNS (Visitors reference, in our language)
 * Centred column, no sidebar, a dark dock for navigation,
 * pill selects, inline stats, filled grey rows.
 * ───────────────────────────────────────────────────────── */

/* ── Bottom nav: the dock with icons only ───────────────── */

export function BottomNav({
  items,
  value,
  onChange,
  live,
  className,
}: {
  items: { id: string; label: string; icon: ReactNode }[];
  value: string;
  onChange: (id: string) => void;
  /** live count, shown with the globe in accent */
  live?: { id: string; label: string; icon: ReactNode; count: number };
  className?: string;
}) {
  const all = live ? [...items, live] : items;
  return (
    <nav
      aria-label="Main"
      className={cn(
        "grain grain-strong inline-flex items-center gap-0.5 rounded-full bg-inverse p-1",
        "shadow-[0_0_0_1px_oklch(0_0_0/0.5),inset_0_1px_0_oklch(1_0_0/0.07),0_12px_28px_-10px_oklch(0_0_0/0.5)]",
        className,
      )}
    >
      {all.map((t) => {
        const on = t.id === value;
        const isLive = live && t.id === live.id;
        return (
          <button type="button"
            key={t.id}
            aria-label={t.label}
            title={t.label}
            aria-current={on ? "page" : undefined}
            onClick={() => onChange(t.id)}
            className={cn(
              "press relative flex h-9 min-w-9 items-center justify-center gap-1 rounded-full px-2 [&_svg]:size-[19px] [&_svg]:stroke-[1.5]",
              isLive
                ? "text-inverse-accent"
                : on
                  ? "text-inverse-fg"
                  : "text-inverse-fg-2 hover-fine:text-inverse-fg",
            )}
          >
            {on && (
              <motion.span
                layoutId="bottom-nav-on"
                className="absolute inset-0 rounded-full bg-inverse-hover shadow-[inset_0_1px_0_oklch(1_0_0/0.06)]"
                transition={{ type: "spring", duration: 0.3, bounce: 0 }}
              />
            )}
            <span className="relative flex">{t.icon}</span>
            {isLive && (
              <span className="tabular relative text-base font-medium">
                {live!.count}
              </span>
            )}
          </button>
        );
      })}
    </nav>
  );
}

/* ── Pill select ("Today ⇕") and round icon button ──────── */

/* ─────────────────────────────────────────────────────────
 * PILL SELECT + MENU
 * Our own dropdown, never the OS one. A white popover with a
 * fine ring and a soft shadow, grey group labels, hairline
 * dividers, 36px rows, a check on the chosen one.
 *
 *   open    scale 0.97 → 1, y −4 → 0, blur 4 → 0, from the trigger's corner
 *   close   faster, accelerating away
 *   keys    ↑ ↓ move · Enter / Space pick · Esc close · Home / End
 * ───────────────────────────────────────────────────────── */

export type SelectOption<T extends string> = {
  id: T;
  label: string;
  group?: string;
  hint?: string;
  /** drawn before the label; the tick then moves to the far end */
  icon?: ReactNode;
};

export function PillSelect<T extends string>({
  value,
  options,
  onChange,
  icon,
  label,
  align = "start",
  size = "md",
  variant = "pill",
  footer,
  placeholder,
  title,
}: {
  value: T;
  options: SelectOption<T>[];
  onChange: (v: T) => void;
  icon?: ReactNode;
  label: string;
  align?: "start" | "end";
  /** 'sm' for dense rows: 28px, smaller text */
  size?: "sm" | "md";
  /** 'field' is the form control: full width, like an input, menu as wide as it */
  variant?: "pill" | "field";
  /** a line under the options, e.g. "Need more? Upgrade" */
  footer?: ReactNode;
  /** shown, quieter, while the value matches no option (nothing picked yet) */
  placeholder?: string;
  /** tooltip on the trigger, e.g. a raw name a developer may need */
  title?: string;
}) {
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(0);
  const wrap = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const id = useId();
  const current = options.find((o) => o.id === value);
  // the menu lives on the top layer (a portal), placed against the trigger, so no
  // scrolling or clipped parent can crop it; it flips above when there is no room below
  const [pos, setPos] = useState<{
    left?: number;
    right?: number;
    top?: number;
    bottom?: number;
    maxH: number;
    up: boolean;
    width?: number;
  } | null>(null);
  const place = () => {
    const t = trigger.current?.getBoundingClientRect();
    if (!t) return;
    const gap = 6;
    const below = innerHeight - t.bottom - gap - 8;
    const above = t.top - gap - 8;
    const up = below < 240 && above > below;
    setPos({
      ...(align === "start"
        ? { left: Math.max(8, t.left) }
        : { right: Math.max(8, innerWidth - t.right) }),
      ...(up ? { bottom: innerHeight - t.top + gap } : { top: t.bottom + gap }),
      maxH: Math.min(420, up ? above : below),
      up,
      width: variant === "field" ? t.width : undefined,
    });
  };

  const openMenu = () => {
    place();
    setActive(
      Math.max(
        0,
        options.findIndex((o) => o.id === value),
      ),
    );
    setOpen(true);
  };
  const close = (refocus = true) => {
    setOpen(false);
    if (refocus) trigger.current?.focus();
  };
  const choose = (i: number) => {
    const o = options[i];
    if (o) onChange(o.id);
    close();
  };

  useEffect(() => {
    if (!open) return;
    requestAnimationFrame(() => {
      list.current?.focus();
      list.current
        ?.querySelector('[aria-selected="true"]')
        ?.scrollIntoView({ block: "nearest" });
    });
    const onDown = (e: PointerEvent) => {
      const t = e.target as Node;
      if (!wrap.current?.contains(t) && !list.current?.contains(t))
        close(false);
    };
    // follow the trigger when anything scrolls or the window resizes
    const follow = () => place();
    addEventListener("pointerdown", onDown);
    addEventListener("scroll", follow, true);
    addEventListener("resize", follow);
    return () => {
      removeEventListener("pointerdown", onDown);
      removeEventListener("scroll", follow, true);
      removeEventListener("resize", follow);
    };
  }, [open]);

  const onKey = (e: React.KeyboardEvent) => {
    if (e.key === "ArrowDown")
      (e.preventDefault(),
        setActive((a) => Math.min(options.length - 1, a + 1)));
    else if (e.key === "ArrowUp")
      (e.preventDefault(), setActive((a) => Math.max(0, a - 1)));
    else if (e.key === "Home") (e.preventDefault(), setActive(0));
    else if (e.key === "End")
      (e.preventDefault(), setActive(options.length - 1));
    else if (e.key === "Enter" || e.key === " ")
      (e.preventDefault(), choose(active));
    else if (e.key === "Escape" || e.key === "Tab")
      (e.preventDefault(), close());
  };

  // group consecutive options under their label
  const groups: {
    name?: string;
    items: { o: SelectOption<T>; i: number }[];
  }[] = [];
  options.forEach((o, i) => {
    const last = groups[groups.length - 1];
    if (last && last.name === o.group) last.items.push({ o, i });
    else groups.push({ name: o.group, items: [{ o, i }] });
  });

  return (
    <div ref={wrap} className={cn("relative", variant === "field" ? "flex w-full" : "inline-flex")}>
      <button
        ref={trigger}
        type="button"
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-label={`${label}: ${current?.label ?? placeholder ?? ""}`}
        title={title}
        onClick={() => (open ? close() : openMenu())}
        onKeyDown={(e) => {
          if (!open && (e.key === "ArrowDown" || e.key === "ArrowUp"))
            (e.preventDefault(), openMenu());
        }}
        className={cn(
          variant === "field"
            ? cn(
                "flex h-10 w-full items-center gap-2.5 rounded-[8px] px-3 text-left text-md text-fg-1 transition-[box-shadow,background-color] duration-[var(--dur-1)]",
                open
                  ? "bg-[color-mix(in_oklab,var(--accent)_5%,var(--raised))] shadow-[inset_0_0_0_1px_var(--accent),0_0_0_3px_oklch(from_var(--accent)_l_c_h/0.14)]"
                  : "bg-raised shadow-[inset_0_0_0_1px_var(--neutral-6),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.05)] hover-fine:shadow-[inset_0_0_0_1px_var(--neutral-7),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.05)]",
              )
            : cn(
                "press inline-flex max-w-full items-center gap-1.5 bg-raised font-medium text-fg-1 shadow-control transition-colors duration-[var(--dur-1)]",
                size === "sm" ? "h-7 rounded-[7px] pr-2 pl-2.5 text-sm" : "h-8 rounded-[8px] pr-2.5 pl-3 text-base",
                open ? "bg-hover" : "hover-fine:bg-hover",
              ),
        )}
      >
        {icon && <span className="flex text-fg-3 [&_svg]:size-4">{icon}</span>}
        <span className={cn("truncate", variant === "field" && "flex-1")}>
          {current?.label ?? (placeholder && <span className="font-normal text-fg-3">{placeholder}</span>)}
          {variant === "field" && current?.hint && <span className="ml-2 text-fg-4">{current.hint}</span>}
        </span>
        {variant === "field" ? (
          <ChevronDown className={cn("size-4 shrink-0 text-fg-3 transition-transform duration-200", open && "rotate-180")} strokeWidth={1.75} />
        ) : (
          <ChevronsUpDown className="size-3.5 shrink-0 text-fg-3" strokeWidth={1.75} />
        )}
      </button>

      {createPortal(
        <AnimatePresence>
          {open && pos && (
            <motion.div
              ref={list}
              role="listbox"
              id={id}
              tabIndex={-1}
              aria-label={label}
              aria-activedescendant={`${id}-${active}`}
              onKeyDown={onKey}
              initial={{
                opacity: 0,
                scale: 0.97,
                y: pos.up ? 4 : -4,
                filter: "blur(4px)",
              }}
              animate={{
                opacity: 1,
                scale: 1,
                y: 0,
                filter: "blur(0px)",
                transition: { duration: 0.26, ease: [0.32, 0.72, 0, 1] },
              }}
              exit={{
                opacity: 0,
                scale: 0.98,
                y: pos.up ? 2 : -2,
                filter: "blur(2px)",
                transition: { duration: 0.14, ease: [0.4, 0, 1, 1] },
              }}
              style={{
                left: pos.left,
                right: pos.right,
                top: pos.top,
                bottom: pos.bottom,
                maxHeight: pos.maxH,
                width: pos.width,
                transformOrigin: `${pos.up ? "bottom" : "top"} ${align === "start" ? "left" : "right"}`,
              }}
              className={cn(
                "fixed z-[100] min-w-[220px] overflow-y-auto overscroll-contain rounded-[14px] bg-raised p-1.5 outline-none [scrollbar-width:thin]",
                "shadow-[0_0_0_1px_var(--line),0_12px_32px_-8px_oklch(from_var(--shadow-ink)_l_c_h/0.2),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.1)]",
              )}
            >
              {groups.map((g, gi) => (
                <div key={gi} role="group" aria-label={g.name}>
                  {gi > 0 && <div className="mx-2.5 my-1.5 h-px bg-line" />}
                  {g.name && (
                    <div className="px-2.5 pt-1.5 pb-1 text-sm text-fg-3">
                      {g.name}
                    </div>
                  )}
                  {g.items.map(({ o, i }) => {
                    const chosen = o.id === value;
                    return (
                      <div
                        key={o.id}
                        id={`${id}-${i}`}
                        role="option"
                        aria-selected={chosen}
                        onPointerMove={() => setActive(i)}
                        onClick={() => choose(i)}
                        className={cn(
                          "flex h-9 cursor-default items-center gap-2.5 rounded-[8px] px-2.5 text-md transition-colors duration-[var(--dur-1)]",
                          i === active ? "bg-surface text-fg-1" : "text-fg-2",
                        )}
                      >
                        {o.icon && <span className={cn("flex shrink-0 [&_svg]:size-4", chosen || i === active ? "text-fg-1" : "text-fg-3")}>{o.icon}</span>}
                        <Check
                          className={cn(
                            "size-4 shrink-0 text-fg-2 transition-opacity",
                            o.icon && "order-last ml-auto",
                            chosen ? "opacity-100" : "opacity-0",
                          )}
                          strokeWidth={2.25}
                        />
                        <span className="whitespace-nowrap">{o.label}</span>
                        {o.hint && (
                          <span className="tabular text-fg-4">{o.hint}</span>
                        )}
                      </div>
                    );
                  })}
                </div>
              ))}
              {footer && (
                <div className="-mx-1.5 -mb-1.5 mt-1.5 border-t border-line bg-[var(--neutral-2)] px-4 py-2.5 text-sm text-fg-3">
                  {footer}
                </div>
              )}
            </motion.div>
          )}
        </AnimatePresence>,
        document.body,
      )}
    </div>
  );
}

/* ─────────────────────────────────────────────────────────
 * FILTER MENU (CheckMenu): our filter picker, two panes
 *   trigger   "Filters" with a blue count; a blue ring while open
 *   left      the kinds of filter (one per group) on a grey rail;
 *             a blue tick beside each kind that has a choice, the
 *             open kind on a white pill with a chevron
 *   right     a search box, then the open kind's choices on a grey
 *             card: blue checkboxes, counts in grey after the label
 *             (one group only: the right pane alone)
 *   groups marked `one` keep a single tick; the rest add up
 *   keys      type to search, arrows move, Enter or Space ticks,
 *             Esc closes
 *   motion    opens 0.26s from 0.97 and 4px out of a blur; ticks
 *             pop from 0.6 with no bounce
 * ───────────────────────────────────────────────────────── */

export type CheckOption = { id: string; label: string; group?: string; hint?: string; /** only one per group */ one?: boolean };

/** our checkbox: blue fill and a white tick when on, a hairline square when off */
export function CheckBox({ on }: { on: boolean }) {
  return (
    <span
      aria-hidden
      className={cn(
        "flex size-4 shrink-0 items-center justify-center rounded-[4.5px] transition-[background-color,box-shadow] duration-150",
        on ? "bg-accent shadow-[inset_0_0_0_1px_oklch(from_var(--accent)_calc(l-0.08)_c_h)] group-hover:brightness-105" : "bg-raised shadow-[inset_0_0_0_1px_var(--neutral-7)] group-hover:shadow-[inset_0_0_0_1px_var(--neutral-9)]",
      )}
    >
      <AnimatePresence initial={false}>
        {on && (
          <motion.span initial={{ scale: 0.6, opacity: 0 }} animate={{ scale: 1, opacity: 1 }} exit={{ scale: 0.6, opacity: 0 }} transition={{ type: "spring", duration: 0.25, bounce: 0 }} className="flex">
            <Check className="size-3 text-white" strokeWidth={3} />
          </motion.span>
        )}
      </AnimatePresence>
    </span>
  );
}

export function CheckMenu({
  label,
  icon,
  options,
  value,
  onChange,
  align = "end",
  placeholder = "Search",
  groupIcons = {},
  openSignal = 0,
}: {
  label: string;
  icon?: ReactNode;
  options: CheckOption[];
  value: string[];
  onChange: (v: string[]) => void;
  align?: "start" | "end";
  placeholder?: string;
  groupIcons?: Record<string, ReactNode>;
  /** change it to open the menu from elsewhere (the ⊕ beside the chips) */
  openSignal?: number;
}) {
  const [open, setOpen] = useState(false);
  const [q, setQ] = useState("");
  const [active, setActive] = useState(0);
  const groupNames = [...new Set(options.map((o) => o.group ?? ""))];
  const [kind, setKind] = useState(groupNames[0] ?? "");
  const two = groupNames.length > 1;
  const wrap = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const card = useRef<HTMLDivElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const id = useId();
  const [pos, setPos] = useState<{ left?: number; right?: number; top?: number; bottom?: number; maxH: number; up: boolean } | null>(null);
  const place = () => {
    const t = trigger.current?.getBoundingClientRect();
    if (!t) return;
    const gap = 6;
    const below = innerHeight - t.bottom - gap - 8;
    const above = t.top - gap - 8;
    const up = below < 300 && above > below;
    setPos({
      ...(align === "start" ? { left: Math.max(8, t.left) } : { right: Math.max(8, innerWidth - t.right) }),
      ...(up ? { bottom: innerHeight - t.top + gap } : { top: t.bottom + gap }),
      maxH: Math.min(440, up ? above : below),
      up,
    });
  };
  // searching looks across every kind; otherwise the open kind
  const shown = q.trim()
    ? options.filter((o) => `${o.label} ${o.group ?? ""}`.toLowerCase().includes(q.trim().toLowerCase()))
    : options.filter((o) => (o.group ?? "") === kind);
  const close = (refocus = true) => {
    setOpen(false);
    setQ("");
    if (refocus) trigger.current?.focus();
  };
  const toggle = (o: CheckOption) => {
    const on = value.includes(o.id);
    if (on) return onChange(value.filter((v) => v !== o.id));
    const same = o.one ? options.filter((x) => x.group === o.group).map((x) => x.id) : [];
    onChange([...value.filter((v) => !same.includes(v)), o.id]);
  };
  useEffect(() => {
    if (!open) return;
    if (!groupNames.includes(kind)) setKind(groupNames[0] ?? "");
    requestAnimationFrame(() => input.current?.focus());
    const onDown = (e: PointerEvent) => {
      const t = e.target as Node;
      if (!wrap.current?.contains(t) && !card.current?.contains(t)) close(false);
    };
    const follow = () => place();
    addEventListener("pointerdown", onDown);
    addEventListener("scroll", follow, true);
    addEventListener("resize", follow);
    return () => {
      removeEventListener("pointerdown", onDown);
      removeEventListener("scroll", follow, true);
      removeEventListener("resize", follow);
    };
  }, [open]);
  useEffect(() => setActive(0), [q, kind]);
  useEffect(() => {
    if (openSignal) (place(), setOpen(true));
  }, [openSignal]);
  useEffect(() => {
    card.current?.querySelector(`[data-i="${active}"]`)?.scrollIntoView({ block: "nearest" });
  }, [active]);
  const onKey = (e: React.KeyboardEvent) => {
    if (e.key === "ArrowDown") (e.preventDefault(), setActive((a) => Math.min(shown.length - 1, a + 1)));
    else if (e.key === "ArrowUp") (e.preventDefault(), setActive((a) => Math.max(0, a - 1)));
    else if (e.key === "Enter" || (e.key === " " && !q)) (e.preventDefault(), shown[active] && toggle(shown[active]));
    else if (e.key === "Escape" || e.key === "Tab") (e.preventDefault(), close());
  };
  const n = value.length;
  const onIn = (g: string) => options.some((o) => (o.group ?? "") === g && value.includes(o.id));
  const sections: { name: string; items: { o: CheckOption; i: number }[] }[] = [];
  shown.forEach((o, i) => {
    const last = sections[sections.length - 1];
    const g = o.group ?? "";
    if (last && last.name === g) last.items.push({ o, i });
    else sections.push({ name: g, items: [{ o, i }] });
  });
  return (
    <div ref={wrap} className="relative inline-flex">
      <button
        ref={trigger}
        type="button"
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-label={n ? `${label}, ${n} on` : label}
        onClick={() => (open ? close() : (place(), setOpen(true)))}
        className={cn(
          "press inline-flex h-8 items-center gap-1.5 rounded-[8px] bg-raised pr-1.5 pl-2.5 text-base text-fg-1 transition-[box-shadow,background-color] duration-[var(--dur-1)]",
          open ? "shadow-[inset_0_0_0_1px_var(--accent),0_0_0_3px_oklch(from_var(--accent)_l_c_h/0.16)]" : "shadow-control hover-fine:bg-hover",
          !n && "pr-2.5",
        )}
      >
        {icon && <span className="flex text-fg-3 [&_svg]:size-4">{icon}</span>}
        {label}
        {n > 0 && (
          <motion.span
            key={n}
            initial={{ scale: 0.6, opacity: 0 }}
            animate={{ scale: 1, opacity: 1 }}
            transition={{ type: "spring", duration: 0.3, bounce: 0 }}
            className="tabular flex h-5 min-w-5 items-center justify-center rounded-[5px] bg-accent-soft px-1 text-sm text-accent-text"
          >
            {n}
          </motion.span>
        )}
      </button>
      {createPortal(
        <AnimatePresence>
          {open && pos && (
            <motion.div
              ref={card}
              role="dialog"
              aria-label={label}
              onKeyDown={onKey}
              initial={{ opacity: 0, scale: 0.97, y: pos.up ? 4 : -4, filter: "blur(4px)" }}
              animate={{ opacity: 1, scale: 1, y: 0, filter: "blur(0px)", transition: { duration: 0.26, ease: [0.32, 0.72, 0, 1] } }}
              exit={{ opacity: 0, scale: 0.98, y: pos.up ? 2 : -2, filter: "blur(2px)", transition: { duration: 0.14, ease: [0.4, 0, 1, 1] } }}
              style={{ left: pos.left, right: pos.right, top: pos.top, bottom: pos.bottom, height: Math.min(pos.maxH, 400), transformOrigin: `${pos.up ? "bottom" : "top"} ${align === "start" ? "left" : "right"}` }}
              className={cn(
                "fixed z-[100] flex overflow-hidden rounded-[14px] bg-raised outline-none",
                two ? "w-[min(540px,calc(100vw-16px))]" : "w-[300px]",
                "shadow-[0_0_0_1px_var(--line),0_16px_40px_-12px_oklch(from_var(--shadow-ink)_l_c_h/0.24),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.1)]",
              )}
            >
              {two && (
                <nav aria-label="Kinds of filter" className="flex w-[196px] shrink-0 flex-col gap-0.5 border-r border-line bg-[var(--neutral-2)] p-1.5">
                  {groupNames.map((g) => {
                    const on = kind === g && !q;
                    return (
                      <button
                        key={g}
                        type="button"
                        onClick={() => (setKind(g), setQ(""), input.current?.focus())}
                        className={cn(
                          "flex h-9 items-center gap-2 rounded-[8px] px-2 text-left text-md transition-colors duration-[var(--dur-1)]",
                          on ? "bg-raised text-fg-1 shadow-[0_0_0_1px_var(--line),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]" : "text-fg-2 hover-fine:bg-[var(--neutral-3)]",
                        )}
                      >
                        <span className="flex size-4 shrink-0 items-center justify-center text-fg-3 [&_svg]:size-4">
                          {onIn(g) ? <Check className="size-4 text-accent-text" strokeWidth={2.25} /> : groupIcons[g]}
                        </span>
                        <span className="min-w-0 flex-1 truncate">{g}</span>
                        {on && <ChevronRight className="size-4 shrink-0 text-fg-3" />}
                      </button>
                    );
                  })}
                </nav>
              )}
              <div className="flex min-w-0 flex-1 flex-col p-2">
                <label className="flex h-9 shrink-0 items-center gap-2 rounded-[8px] bg-raised px-2.5 text-md shadow-[inset_0_0_0_1px_var(--neutral-6)] focus-within:shadow-[inset_0_0_0_1px_var(--focus),0_0_0_3px_oklch(from_var(--focus)_l_c_h/0.16)]">
                  <Search className="size-4 shrink-0 text-fg-4" />
                  <input
                    ref={input}
                    value={q}
                    onChange={(e) => setQ(e.target.value)}
                    placeholder={placeholder}
                    aria-label={`Search ${label.toLowerCase()}`}
                    aria-controls={id}
                    aria-activedescendant={shown.length ? `${id}-${active}` : undefined}
                    className="min-w-0 flex-1 bg-transparent text-fg-1 outline-none placeholder:text-fg-4"
                  />
                </label>
                <div id={id} role="listbox" aria-multiselectable="true" aria-label={label} className="mt-2 min-h-0 flex-1 overflow-y-auto overscroll-contain [scrollbar-width:thin]">
                  {!shown.length && <div className="px-2.5 py-3 text-md text-fg-4">Nothing matches.</div>}
                  {sections.map((g) => {
                    const ids = options.filter((o) => (o.group ?? "") === g.name).map((o) => o.id);
                    const any = value.some((v) => ids.includes(v));
                    return (
                    <div key={g.name} role="group" aria-label={g.name} className="mb-2">
                      {g.name && (
                        <div className="mx-1 mb-1 flex h-8 items-center justify-between border-b border-line">
                          <span className="text-sm text-fg-3">{g.name}</span>
                          {any && (
                            <button type="button" onClick={() => onChange(value.filter((v) => !ids.includes(v)))} className="text-sm text-fg-2 underline decoration-[var(--neutral-7)] underline-offset-[3px] hover-fine:text-fg-1">
                              Reset
                            </button>
                          )}
                        </div>
                      )}
                      {g.items.map(({ o, i }) => {
                        const on = value.includes(o.id);
                        return (
                          <div
                            key={o.id}
                            id={`${id}-${i}`}
                            data-i={i}
                            role="option"
                            aria-selected={on}
                            onPointerMove={() => setActive(i)}
                            onClick={() => toggle(o)}
                            className={cn(
                              "flex h-9 cursor-default items-center gap-2.5 rounded-[7px] px-2 text-md transition-colors duration-[var(--dur-1)]",
                              i === active ? "bg-[var(--neutral-2)]" : "",
                              on ? "text-fg-1" : "text-fg-2",
                            )}
                          >
                            <CheckBox on={on} />
                            <span className="min-w-0 truncate">{o.label}</span>
                            {o.hint && <span className="tabular text-sm text-fg-4">{o.hint}</span>}
                          </div>
                        );
                      })}
                    </div>
                    );
                  })}
                </div>
                {n > 0 && (
                  <div className="flex shrink-0 items-center justify-between border-t border-line px-1.5 pt-1.5">
                    <span className="text-sm text-fg-3">{n} on</span>
                    <button type="button" onClick={() => onChange([])} className="press rounded-[6px] px-1.5 py-1 text-sm text-fg-2 hover-fine:bg-hover hover-fine:text-fg-1">
                      Clear all
                    </button>
                  </div>
                )}
              </div>
            </motion.div>
          )}
        </AnimatePresence>,
        document.body,
      )}
    </div>
  );
}

/** what is on, as dashed blue chips ("Country: Nigeria"); ⊗ takes one off, ⊕ opens the menu, Clear filters empties it */
export function FilterChips({ items, onRemove, onClear, onAdd }: { items: { id: string; kind?: string; label: string }[]; onRemove: (id: string) => void; onClear?: () => void; onAdd?: () => void }) {
  if (!items.length) return null;
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      <AnimatePresence initial={false}>
        {items.map((c) => (
          <motion.span
            key={c.id}
            layout
            initial={{ opacity: 0, scale: 0.9, filter: "blur(2px)" }}
            animate={{ opacity: 1, scale: 1, filter: "blur(0px)" }}
            exit={{ opacity: 0, scale: 0.92, transition: { duration: 0.12 } }}
            transition={{ duration: 0.3, ease: [0.32, 0.72, 0, 1] }}
            className="inline-flex h-7 items-center gap-1.5 rounded-[8px] border border-dashed border-[color-mix(in_oklab,var(--accent)_45%,transparent)] bg-[color-mix(in_oklab,var(--accent)_4%,var(--raised))] pr-2.5 pl-1 text-sm"
          >
            <button type="button" aria-label={`Remove ${c.kind ? `${c.kind} ` : ""}${c.label}`} onClick={() => onRemove(c.id)} className="hit press flex size-5 items-center justify-center rounded-full text-accent-text/70 hover-fine:text-accent-text">
              <XCircle className="size-3.5" strokeWidth={2} />
            </button>
            {c.kind && <span className="text-accent-text/75">{c.kind}:</span>}
            <span className="max-w-[200px] truncate font-medium text-accent-text">{c.label}</span>
          </motion.span>
        ))}
      </AnimatePresence>
      {onAdd && (
        <button type="button" aria-label="Add a filter" onClick={onAdd} className="hit press flex size-7 items-center justify-center rounded-full border border-dashed border-[var(--neutral-7)] text-fg-3 hover-fine:text-fg-1">
          <Plus className="size-3.5" />
        </button>
      )}
      {onClear && (
        <button type="button" onClick={onClear} className="press ml-1 h-7 rounded-[7px] px-1.5 text-sm font-medium text-fg-1 hover-fine:bg-hover">
          Clear filters
        </button>
      )}
    </div>
  );
}

/* ─────────────────────────────────────────────────────────
 * ACTION MENU: the ⋯ on a row
 *   a small light card; items with an icon; a destructive item
 *   is red, and turns a soft red when pointed at; a hairline
 *   splits the destructive ones from the rest
 * ───────────────────────────────────────────────────────── */

export type Action = { id: string; label: string; icon?: ReactNode; danger?: boolean; run: () => void };

/** text: show a labelled button (icon and words) instead of the "…" trigger */
export function ActionMenu({ label, actions, text, icon }: { label: string; actions: Action[]; text?: string; icon?: ReactNode }) {
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(-1);
  const trigger = useRef<HTMLButtonElement>(null);
  const card = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<{ right: number; top?: number; bottom?: number } | null>(null);
  const place = () => {
    const t = trigger.current?.getBoundingClientRect();
    if (!t) return;
    const up = innerHeight - t.bottom < 200;
    setPos({ right: Math.max(8, innerWidth - t.right), ...(up ? { bottom: innerHeight - t.top + 4 } : { top: t.bottom + 4 }) });
  };
  useEffect(() => {
    if (!open) return;
    requestAnimationFrame(() => card.current?.focus());
    const onDown = (e: PointerEvent) => {
      const t = e.target as Node;
      if (!trigger.current?.contains(t) && !card.current?.contains(t)) setOpen(false);
    };
    const follow = () => place();
    addEventListener("pointerdown", onDown);
    addEventListener("scroll", follow, true);
    return () => {
      removeEventListener("pointerdown", onDown);
      removeEventListener("scroll", follow, true);
    };
  }, [open]);
  const run = (a?: Action) => {
    if (!a) return;
    setOpen(false);
    a.run();
  };
  const firstDanger = actions.findIndex((a) => a.danger);
  return (
    <>
      <button
        ref={trigger}
        type="button"
        aria-label={label}
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={(e) => (e.stopPropagation(), place(), setOpen(!open), setActive(-1))}
        onKeyDown={(e) => e.stopPropagation()}
        className={cn(
          text
            ? "press flex h-7 items-center gap-1.5 rounded-[7px] bg-raised px-2.5 text-sm font-medium text-fg-1 shadow-control hover-fine:bg-hover [&_svg]:size-3.5 [&_svg]:text-fg-3"
            : "hit press flex size-7 items-center justify-center rounded-[7px] text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1",
          open && "bg-hover text-fg-1",
        )}
      >
        {text ? (
          <>
            {icon}
            {text}
          </>
        ) : (
          <MoreHorizontal className="size-4" />
        )}
      </button>
      {createPortal(
        <AnimatePresence>
          {open && pos && (
            <motion.div
              ref={card}
              role="menu"
              aria-label={label}
              tabIndex={-1}
              onClick={(e) => e.stopPropagation()}
              onKeyDown={(e) => {
                if (e.key === "ArrowDown") (e.preventDefault(), setActive((a) => Math.min(actions.length - 1, a + 1)));
                else if (e.key === "ArrowUp") (e.preventDefault(), setActive((a) => Math.max(0, a - 1)));
                else if (e.key === "Enter") (e.preventDefault(), run(actions[active]));
                else if (e.key === "Escape" || e.key === "Tab") (e.preventDefault(), setOpen(false), trigger.current?.focus());
              }}
              initial={{ opacity: 0, scale: 0.97, y: -4, filter: "blur(3px)" }}
              animate={{ opacity: 1, scale: 1, y: 0, filter: "blur(0px)", transition: { duration: 0.22, ease: [0.32, 0.72, 0, 1] } }}
              exit={{ opacity: 0, scale: 0.98, transition: { duration: 0.12 } }}
              style={{ right: pos.right, top: pos.top, bottom: pos.bottom, transformOrigin: "top right" }}
              className="fixed z-[100] min-w-[188px] rounded-[12px] bg-raised p-1 outline-none shadow-[0_0_0_1px_var(--line),0_12px_32px_-8px_oklch(from_var(--shadow-ink)_l_c_h/0.22),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.1)]"
            >
              {actions.map((a, i) => (
                <div key={a.id}>
                  {i === firstDanger && i > 0 && <div className="mx-2 my-1 h-px bg-line" />}
                  <button
                    type="button"
                    role="menuitem"
                    onPointerMove={() => setActive(i)}
                    onClick={() => run(a)}
                    className={cn(
                      "flex h-9 w-full items-center gap-2.5 rounded-[8px] px-2.5 text-left text-md transition-colors duration-[var(--dur-1)] [&_svg]:size-4",
                      a.danger
                        ? cn("text-danger-text", i === active && "bg-[color-mix(in_oklab,var(--danger)_9%,var(--raised))]")
                        : cn("text-fg-1", i === active && "bg-[var(--neutral-2)]"),
                    )}
                  >
                    {a.icon && <span className={cn("flex", a.danger ? "text-danger-text" : "text-fg-3")}>{a.icon}</span>}
                    {a.label}
                  </button>
                </div>
              ))}
            </motion.div>
          )}
        </AnimatePresence>,
        document.body,
      )}
    </>
  );
}

export function RoundButton({
  label,
  children,
  onClick,
}: {
  label: string;
  children: ReactNode;
  onClick?: () => void;
}) {
  return (
    <button type="button"
      aria-label={label}
      title={label}
      onClick={onClick}
      className="press flex size-8 items-center justify-center rounded-full bg-raised text-fg-2 shadow-control hover-fine:bg-hover [&_svg]:size-4"
    >
      {children}
    </button>
  );
}

/* ── Text tabs: no underline, ink when on ───────────────── */

export function TextTabs({
  items,
  value,
  onChange,
}: {
  items: { id: string; label: string; menu?: boolean }[];
  value: string;
  onChange: (id: string) => void;
}) {
  return (
    <div role="tablist" className="flex items-center gap-3">
      {items.map((t) => (
        <button type="button"
          key={t.id}
          role="tab"
          aria-selected={t.id === value}
          onClick={() => onChange(t.id)}
          className={cn(
            "hit inline-flex items-center gap-1 text-base transition-colors duration-[var(--dur-1)]",
            t.id === value ? "text-fg-1" : "text-fg-4 hover-fine:text-fg-2",
          )}
        >
          {t.label}
          {t.menu && (
            <span className="flex size-4 items-center justify-center rounded-full bg-surface shadow-xs">
              <ChevronDown className="size-3" />
            </span>
          )}
        </button>
      ))}
    </div>
  );
}

/* ── Inline stat with a soft change chip ────────────────── */

export function InlineStat({
  label,
  value,
  change,
  series,
  active,
  onClick,
}: {
  label: string;
  value: string;
  change?: { text: string; tone: "up" | "flat" | "down" };
  /** colour dot when this stat is a chart series */
  series?: string;
  active?: boolean;
  onClick?: () => void;
}) {
  return (
    <button type="button"
      onClick={onClick}
      className={cn(
        "group flex flex-col items-start gap-0.5 text-left",
        !onClick && "pointer-events-none",
      )}
    >
      <span
        className={cn(
          "flex items-center gap-1.5 text-md transition-colors",
          active ? "text-fg-2" : "text-fg-3 group-hover:text-fg-2",
        )}
      >
        {label}
        {series && (
          <span
            className="size-2 rounded-full transition-opacity"
            style={{ background: series, opacity: active ? 1 : 0.35 }}
          />
        )}
      </span>
      <span className="tabular text-lg text-fg-1">{value}</span>
      {change && (
        <span
          className={cn(
            "tabular mt-0.5 rounded-2xs px-1 text-2xs leading-4 font-medium",
            change.tone === "up" && "bg-positive-soft text-positive-text",
            change.tone === "flat" && "bg-forecast-soft text-forecast-text",
            change.tone === "down" && "bg-danger-soft text-danger-text",
          )}
        >
          {change.text}
        </span>
      )}
    </button>
  );
}

/* ── Filled rows (Pages / Sources / session events) ─────── */

export function FillRow({
  icon,
  label,
  value,
  share = 1,
  onClick,
  children,
}: {
  icon?: ReactNode;
  label: ReactNode;
  value?: ReactNode;
  /** 0..1, how much of the row the fill covers */
  share?: number;
  onClick?: () => void;
  children?: ReactNode;
}) {
  return (
    <div className="relative overflow-hidden rounded-lg">
      <motion.span
        className="absolute inset-y-0 left-0 origin-left rounded-lg bg-surface"
        style={{ width: `${Math.max(share, 0.04) * 100}%` }}
        initial={{ scaleX: 0 }}
        animate={{ scaleX: 1 }}
        transition={{ type: "spring", duration: 0.6, bounce: 0 }}
      />
      <button type="button"
        onClick={onClick}
        className="relative flex h-10 w-full items-center gap-2.5 rounded-lg px-3 text-left text-md text-fg-1 transition-colors duration-[var(--dur-1)] hover-fine:bg-hover"
      >
        {icon && (
          <span className="flex shrink-0 text-fg-4 [&_svg]:size-[18px] [&_svg]:stroke-[1.5]">
            {icon}
          </span>
        )}
        <span className="min-w-0 flex-1 truncate">{label}</span>
        {value !== undefined && (
          <span className="tabular text-fg-3">{value}</span>
        )}
      </button>
      {children}
    </div>
  );
}

/* Expandable event row for the session timeline */
export function EventRow({
  icon,
  label,
  value,
  details,
}: {
  icon: ReactNode;
  label: string;
  value?: string;
  details?: [string, string][];
}) {
  const [open, setOpen] = useState(false);
  const can = !!details?.length;
  return (
    <div className="rounded-lg bg-surface">
      <button type="button"
        onClick={() => can && setOpen((o) => !o)}
        aria-expanded={can ? open : undefined}
        className={cn(
          "flex h-10 w-full items-center gap-2.5 px-3 text-left text-md text-fg-1",
          !can && "pointer-events-none",
        )}
      >
        <span className="flex text-fg-4 [&_svg]:size-[18px] [&_svg]:stroke-[1.5]">
          {icon}
        </span>
        <span className="flex-1 truncate">{label}</span>
        {value && <span className="tabular text-fg-4">{value}</span>}
        {can && (
          <ChevronDown
            className={cn(
              "size-4 text-fg-3 transition-transform duration-[var(--dur-2)] ease-[var(--ease-out)]",
              open && "rotate-180",
            )}
          />
        )}
      </button>
      <AnimatePresence initial={false}>
        {open && (
          <motion.div
            initial={{ height: 0, opacity: 0 }}
            animate={{ height: "auto", opacity: 1 }}
            exit={{ height: 0, opacity: 0 }}
            transition={{ type: "spring", duration: 0.3, bounce: 0 }}
            className="overflow-hidden"
          >
            <dl className="flex flex-col gap-1 px-3 pb-3 pl-10 text-sm">
              {details!.map(([k, v]) => (
                <div key={k} className="flex justify-between">
                  <dt className="text-fg-3">{k}</dt>
                  <dd className="text-fg-1">{v}</dd>
                </div>
              ))}
            </dl>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  );
}

/* ── Orb avatar: a stable gradient from the visitor's id ── */

function hash(s: string) {
  let h = 2166136261;
  for (let i = 0; i < s.length; i++)
    h = Math.imul(h ^ s.charCodeAt(i), 16777619);
  return h >>> 0;
}

export function Orb({
  seed,
  size = 20,
  className,
}: {
  seed: string;
  size?: number;
  className?: string;
}) {
  const h = hash(seed);
  const a = h % 360;
  const b = (a + 40 + ((h >> 9) % 80)) % 360;
  const x = 25 + ((h >> 4) % 50);
  const y = 25 + ((h >> 12) % 50);
  return (
    <span
      aria-hidden
      className={cn("inline-block shrink-0 rounded-full", className)}
      style={{
        width: size,
        height: size,
        background: `radial-gradient(circle at ${x}% ${y}%, oklch(0.86 0.15 ${b}), transparent 70%), linear-gradient(135deg, oklch(0.68 0.2 ${a}), oklch(0.6 0.2 ${(a + 330) % 360}))`,
        boxShadow: "inset 0 0 0 1px oklch(0 0 0 / 0.08)",
      }}
    />
  );
}

/* ── Source chip: favicon or arrow + label ──────────────── */

export function SourceChip({
  icon,
  label,
  muted,
}: {
  icon?: ReactNode;
  label: string;
  muted?: boolean;
}) {
  return (
    <span
      className={cn(
        "inline-flex h-7 items-center gap-1.5 rounded-full bg-raised pr-2.5 pl-2 text-sm shadow-xs",
        muted ? "text-fg-3" : "text-fg-1",
      )}
    >
      {icon && <span className="flex [&_svg]:size-3.5">{icon}</span>}
      {label}
    </span>
  );
}

/* ── Score ring ─────────────────────────────────────────── */

export function ScoreRing({
  score,
  size = 104,
}: {
  score: number | null;
  size?: number;
}) {
  const tone =
    score === null
      ? "var(--fg-4)"
      : score < 50
        ? "var(--danger)"
        : score < 90
          ? "var(--forecast)"
          : "var(--positive)";
  const r = 44;
  const C = 2 * Math.PI * r;
  return (
    <div className="relative" style={{ width: size, height: size }}>
      <svg viewBox="0 0 100 100" className="size-full -rotate-90" aria-hidden>
        <circle
          cx="50"
          cy="50"
          r={r}
          fill="none"
          stroke="var(--surface)"
          strokeWidth="8"
        />
        <circle
          cx="50"
          cy="50"
          r={r}
          fill="none"
          stroke="var(--line)"
          strokeWidth="8"
          opacity="0.6"
        />
        {score !== null && (
          <motion.circle
            cx="50"
            cy="50"
            r={r}
            fill="none"
            stroke={tone}
            strokeWidth="8"
            strokeLinecap="round"
            strokeDasharray={C}
            initial={{ strokeDashoffset: C }}
            animate={{ strokeDashoffset: C * (1 - score / 100) }}
            transition={{ type: "spring", duration: 1, bounce: 0, delay: 0.15 }}
          />
        )}
      </svg>
      <span className="tabular absolute inset-0 flex items-center justify-center text-3xl text-fg-1">
        {score ?? "·"}
      </span>
    </div>
  );
}

export function DotLegend({
  items,
}: {
  items: { color: string; label: string }[];
}) {
  return (
    <div className="flex flex-wrap gap-4 text-md text-fg-1">
      {items.map((i) => (
        <span
          key={i.label}
          className="tabular inline-flex items-center gap-1.5"
        >
          <span
            className="size-2 rounded-full"
            style={{ background: i.color }}
          />
          {i.label}
        </span>
      ))}
    </div>
  );
}

/** A term with a dotted underline that explains itself on hover */
export function Term({
  children,
  title,
}: {
  children: ReactNode;
  title: string;
}) {
  return (
    <abbr
      title={title}
      className="cursor-help text-md text-fg-1 no-underline decoration-fg-4 decoration-dotted underline-offset-4 [text-decoration-line:underline]"
    >
      {children}
    </abbr>
  );
}

/* ── Activity grid: one dot per day ─────────────────────── */

export function DotGrid({
  days,
  cols = 22,
}: {
  days: number[];
  cols?: number;
}) {
  return (
    <div
      className="grid gap-[5px]"
      style={{ gridTemplateColumns: `repeat(${cols}, 10px)` }}
    >
      {days.map((v, i) => (
        <motion.span
          key={i}
          className="size-2.5 rounded-full"
          style={
            v > 0
              ? {
                  background: "var(--accent)",
                  opacity: Math.min(1, 0.45 + v * 0.18),
                }
              : { boxShadow: "inset 0 0 0 1px var(--line-strong)" }
          }
          initial={{ opacity: 0, scale: 0.4 }}
          animate={{
            opacity: v > 0 ? Math.min(1, 0.45 + v * 0.18) : 1,
            scale: 1,
          }}
          transition={{ delay: Math.min(i * 0.003, 0.5), duration: 0.2 }}
        />
      ))}
    </div>
  );
}

/* ─────────────────────────────────────────────────────────
 * COPY: one look for every copy in the app
 *
 *    0ms   press scales the button to 0.96
 *    0ms   copy icon → scale 0.25, blur 4px, gone; check springs in, green
 *    0ms   label slides up and out, "Copied" slides up in (one grid cell,
 *          so the width never jumps); a soft green wash fills the button
 * 1600ms   all of it eases back
 *
 *   reduced motion: cross-fades only, no slide or blur
 *   useCopy()   the same state for a control that isn't a button
 *   CopyMark    the animated icon alone (menus, icon-only buttons)
 * ───────────────────────────────────────────────────────── */

const COPY_HOLD = 1600
const COPY_SPRING = { type: "spring", duration: 0.3, bounce: 0 } as const

/** copies text; done is true for 1.6 s after a copy that worked */
export function useCopy() {
  const [done, setDone] = useState(false);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  useEffect(() => () => clearTimeout(timer.current), []);
  const copy = async (text: string) => {
    let ok = false;
    try {
      await navigator.clipboard.writeText(text);
      ok = true;
    } catch {
      // older browsers and some embedded views: a hidden textarea and the old command
      const t = document.createElement("textarea");
      t.value = text;
      t.setAttribute("readonly", "");
      t.style.cssText = "position:fixed;opacity:0;pointer-events:none";
      document.body.appendChild(t);
      t.select();
      try {
        ok = document.execCommand("copy");
      } catch {
        ok = false;
      }
      t.remove();
    }
    if (!ok) return false;
    clearTimeout(timer.current);
    setDone(true);
    timer.current = setTimeout(() => setDone(false), COPY_HOLD);
    return true;
  };
  return { done, copy };
}

/** the copy icon that turns into a green check */
export function CopyMark({ done, className }: { done: boolean; className?: string }) {
  const still = useReducedMotion();
  const hidden = still ? { opacity: 0 } : { opacity: 0, scale: 0.25, filter: "blur(4px)" };
  const shown = still ? { opacity: 1 } : { opacity: 1, scale: 1, filter: "blur(0px)" };
  return (
    <span aria-hidden className={cn("relative inline-flex size-4 shrink-0", className)}>
      <AnimatePresence initial={false} mode="popLayout">
        <motion.span key={done ? "done" : "copy"} initial={hidden} animate={shown} exit={hidden} transition={COPY_SPRING} className="absolute inset-0 flex items-center justify-center">
          {done ? <Check className="size-full text-positive" strokeWidth={2.25} /> : <Copy className="size-full" strokeWidth={1.75} />}
        </motion.span>
      </AnimatePresence>
    </span>
  );
}

export function CopyButton({
  text,
  label = "Copy",
  doneLabel = "Copied",
  size = "md",
  variant = "secondary",
  square = false,
  className,
  onCopy,
}: {
  /** the text, or a function that makes it at the moment of the click */
  text: string | (() => string);
  label?: string;
  doneLabel?: string;
  size?: "sm" | "md" | "lg";
  variant?: "secondary" | "primary" | "ghost";
  /** icon only; label becomes its accessible name */
  square?: boolean;
  className?: string;
  onCopy?: () => void;
}) {
  const { done, copy } = useCopy();
  const still = useReducedMotion();
  const out = still ? { opacity: 0 } : { opacity: 0, y: -6, filter: "blur(2px)" };
  const below = still ? { opacity: 0 } : { opacity: 0, y: 6, filter: "blur(2px)" };
  const at = { opacity: 1, y: 0, filter: "blur(0px)" };
  return (
    <button
      type="button"
      aria-label={done ? doneLabel : label}
      title={square ? label : undefined}
      onClick={async () => {
        if (await copy(typeof text === "function" ? text() : text)) onCopy?.();
      }}
      className={buttonClass({
        variant,
        size,
        leading: !square,
        className: cn(
          "relative isolate overflow-hidden",
          square && (size === "sm" ? "w-7 !px-0" : size === "md" ? "w-8 !px-0" : "w-10 !px-0"),
          className,
        ),
      })}
    >
      {/* the green wash */}
      <motion.span
        aria-hidden
        className="pointer-events-none absolute inset-0 -z-10 bg-positive-soft"
        initial={false}
        animate={{ opacity: done ? 1 : 0 }}
        transition={{ duration: done ? 0.15 : 0.4, ease: [0.2, 0, 0, 1] }}
      />
      <CopyMark done={done} />
      {!square && (
        <span aria-hidden className="grid">
          <motion.span className="col-start-1 row-start-1" initial={false} animate={done ? out : at} transition={COPY_SPRING}>
            {label}
          </motion.span>
          <motion.span className="col-start-1 row-start-1 text-positive-text" initial={false} animate={done ? at : below} transition={COPY_SPRING}>
            {doneLabel}
          </motion.span>
        </span>
      )}
      <span className="sr-only" aria-live="polite">
        {done ? doneLabel : ""}
      </span>
    </button>
  );
}

/* ── Pulse: the "waiting" dot ───────────────────────────── */

export function Pulse() {
  return (
    <span className="relative flex size-11 items-center justify-center rounded-full bg-accent-soft-2">
      <span className="absolute inset-0 animate-ping rounded-full bg-accent-soft-2 [animation-duration:2s] motion-reduce:hidden" />
      <span className="relative size-3.5 rounded-full bg-accent" />
    </span>
  );
}

/* ── Globe: orthographic, grey land, slowly turning ─────── */

const topo = countries as unknown as Topology<{
  countries: GeometryCollection;
}>;
const land = feature(topo, topo.objects.countries);
const borders = mesh(topo, topo.objects.countries, (a, b) => a !== b);

export function Globe({
  size = 560,
  points = [],
  spin = true,
}: {
  size?: number;
  points?: { lon: number; lat: number; n?: number }[];
  spin?: boolean;
}) {
  const [rot, setRot] = useState(-20);
  useEffect(() => {
    if (!spin || window.matchMedia("(prefers-reduced-motion: reduce)").matches)
      return;
    let raf = 0;
    let last = performance.now();
    const tick = (t: number) => {
      setRot((r) => r + (t - last) * 0.004);
      last = t;
      raf = requestAnimationFrame(tick);
    };
    raf = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(raf);
  }, [spin]);
  const proj = useMemo(
    () =>
      geoOrthographic()
        .scale(size / 2 - 2)
        .translate([size / 2, size / 2])
        .clipAngle(90),
    [size],
  );
  proj.rotate([rot, -18]);
  const path = geoPath(proj);
  return (
    <svg
      viewBox={`0 0 ${size} ${size}`}
      className="block h-auto w-full max-w-full"
      role="img"
      aria-label="Globe of live visitors"
    >
      <circle
        cx={size / 2}
        cy={size / 2}
        r={size / 2 - 2}
        fill="var(--pressed)"
      />
      <path
        d={path(geoGraticule10()) ?? ""}
        fill="none"
        stroke="var(--line)"
        strokeWidth="0.5"
      />
      <path d={path(land) ?? ""} fill="var(--panel)" />
      <path
        d={path(borders) ?? ""}
        fill="none"
        stroke="var(--divider)"
        strokeWidth="0.6"
      />
      {points.map((p, i) => {
        const xy = proj([p.lon, p.lat]);
        // hide points on the far side
        const visible =
          xy && geoPath(proj)({ type: "Point", coordinates: [p.lon, p.lat] });
        if (!xy || !visible) return null;
        return (
          <g key={i} transform={`translate(${xy[0]},${xy[1]})`}>
            <circle
              r={8 + (p.n ?? 1) * 2}
              fill="var(--accent)"
              opacity="0.18"
            />
            <circle
              r="4"
              fill="var(--accent)"
              stroke="var(--panel)"
              strokeWidth="1.5"
            />
          </g>
        );
      })}
    </svg>
  );
}
