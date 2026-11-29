import { AnimatePresence, motion } from "motion/react";
import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import {
  ChevronsUpDown,
  KeyRound,
  LogOut,
  Settings,
  Sparkles,
  Users,
} from "lucide-react";
import { Avatar } from "@platform/ui/components/primitives";
import { api, type Me } from "./lib/api";
import { navigate } from "./lib/router";

/* ─────────────────────────────────────────────────────────
 * USER MENU: the avatar at the top right
 *   who you are, then your settings, members and keys, then
 *   sign out (red, under a hairline). Opens like every menu:
 *   0.22s from 0.97 out of a short blur; Esc or a click outside
 *   closes it.
 * ───────────────────────────────────────────────────────── */

/** variant "row": the sidebar's account row (name and email), opening upward from its left edge */
export function UserMenu({
  me,
  projectId,
  onSignedOut,
  variant = "avatar",
  compact = false,
}: {
  me: Me;
  projectId: number;
  onSignedOut: () => void;
  variant?: "avatar" | "row";
  compact?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const btn = useRef<HTMLButtonElement>(null);
  const card = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<{
    right?: number;
    top?: number;
    left?: number;
    bottom?: number;
  }>({ right: 12, top: 56 });
  const name = me.user.name || me.user.email;
  useEffect(() => {
    if (!open) return;
    const down = (e: PointerEvent) =>
      !btn.current?.contains(e.target as Node) &&
      !card.current?.contains(e.target as Node) &&
      setOpen(false);
    const key = (e: KeyboardEvent) =>
      e.key === "Escape" && (setOpen(false), btn.current?.focus());
    addEventListener("pointerdown", down);
    addEventListener("keydown", key);
    return () => (
      removeEventListener("pointerdown", down),
      removeEventListener("keydown", key)
    );
  }, [open]);
  const go = (tab: string) => (
    setOpen(false),
    navigate(`/p/${projectId}/settings${tab ? `?tab=${tab}` : ""}`)
  );
  const items = [
    {
      id: "account",
      label: "Your account",
      icon: <Settings />,
      run: () => go(""),
    },
    {
      id: "members",
      label: "Members",
      icon: <Users />,
      run: () => go("members"),
    },
    {
      id: "keys",
      label: "API keys",
      icon: <KeyRound />,
      run: () => go("keys"),
    },
    {
      id: "tour",
      label: "Take the tour",
      icon: <Sparkles />,
      run: () => (setOpen(false), dispatchEvent(new Event("app:tour"))),
    },
  ];
  return (
    <>
      <button
        ref={btn}
        aria-label={`Account: ${name}`}
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => {
          const r = btn.current!.getBoundingClientRect();
          setPos(
            variant === "row"
              ? { left: r.left, bottom: innerHeight - r.top + 6 }
              : { right: Math.max(8, innerWidth - r.right), top: r.bottom + 6 },
          );
          setOpen(!open);
        }}
        className={
          variant === "row"
            ? `press flex h-12 w-full items-center gap-2.5 rounded-[10px] text-left outline-offset-2 hover-fine:bg-hover ${compact ? "justify-center px-0" : "px-2"}`
            : "press rounded-full outline-offset-2"
        }
      >
        <Avatar name={name} size="lg" />
        {variant === "row" && !compact && (
          <>
            <span className="min-w-0 flex-1">
              <span className="block truncate text-md text-fg-1">
                {me.user.name || "Your account"}
              </span>
              <span className="block truncate text-sm text-fg-3">
                {me.user.email}
              </span>
            </span>
            <ChevronsUpDown
              className="size-3.5 shrink-0 text-fg-4"
              aria-hidden
            />
          </>
        )}
      </button>
      {createPortal(
        <AnimatePresence>
          {open && (
            <motion.div
              ref={card}
              role="menu"
              initial={{ opacity: 0, scale: 0.97, y: -4, filter: "blur(3px)" }}
              animate={{
                opacity: 1,
                scale: 1,
                y: 0,
                filter: "blur(0px)",
                transition: { duration: 0.22, ease: [0.32, 0.72, 0, 1] },
              }}
              exit={{ opacity: 0, scale: 0.98, transition: { duration: 0.12 } }}
              style={{
                ...pos,
                transformOrigin:
                  variant === "row" ? "bottom left" : "top right",
              }}
              className="fixed z-[100] w-[248px] rounded-[12px] bg-raised p-1 shadow-[0_0_0_1px_var(--line),0_12px_32px_-8px_oklch(from_var(--shadow-ink)_l_c_h/0.22),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.1)]"
            >
              <div className="flex items-center gap-2.5 px-2.5 pt-2 pb-2.5">
                <Avatar name={name} size="lg" />
                <div className="min-w-0">
                  <div className="truncate text-md text-fg-1">
                    {me.user.name || "No name yet"}
                  </div>
                  <div className="truncate text-sm text-fg-3">
                    {me.user.email}
                  </div>
                </div>
              </div>
              <div className="mx-2 mb-1 h-px bg-line" />
              {items.map((i) => (
                <button
                  key={i.id}
                  role="menuitem"
                  onClick={i.run}
                  className="flex h-9 w-full items-center gap-2.5 rounded-[8px] px-2.5 text-left text-md text-fg-1 hover-fine:bg-hover [&_svg]:size-4 [&_svg]:text-fg-3"
                >
                  {i.icon}
                  {i.label}
                </button>
              ))}
              <div className="mx-2 my-1 h-px bg-line" />
              <button
                role="menuitem"
                onClick={async () => {
                  await api("/api/auth/logout", {}).catch(() => {});
                  setOpen(false);
                  onSignedOut();
                }}
                className="flex h-9 w-full items-center gap-2.5 rounded-[8px] px-2.5 text-left text-md text-danger-text hover-fine:bg-[color-mix(in_oklab,var(--danger)_9%,var(--raised))] [&_svg]:size-4"
              >
                <LogOut />
                Sign out
              </button>
            </motion.div>
          )}
        </AnimatePresence>,
        document.body,
      )}
    </>
  );
}
