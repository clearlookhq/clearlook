import { useState, type FormEvent, type ReactNode } from "react";
import { AnimatePresence, motion, useReducedMotion } from "motion/react";
import {
  Activity,
  Check,
  ChevronDown,
  FileJson,
  LayoutList,
  Lightbulb,
  Link2,
  RotateCcw,
  Smartphone,
  Stethoscope,
  X,
} from "lucide-react";
import { Button } from "@platform/ui/components/primitives";

/* ─────────────────────────────────────────────────────────
 * LINK DOCTOR (Deep Links PRD A7, DL-39), in the app and on clearlook.dev
 *   ask       the link, and what happened in their words; three rows of
 *             chips write the words for people who'd rather tap
 *   read      the words said back ("On an iPhone, from Instagram: it
 *             opened the website"), so a wrong reading is seen at once
 *   answer    one cause, how sure, and the fix
 *   receipts  what the answer rests on: the replayed tap, the files,
 *             the app's setup, the taps; the rest folded under it
 *   also      other things worth a look, one line each, open on a tap
 * ───────────────────────────────────────────────────────── */

export type Receipt = {
  kind: "link" | "replay" | "file" | "app" | "screens" | "events";
  title: string;
  saw: string;
  ok: boolean;
};
export type Finding = {
  id: string;
  cause: string;
  fix: string;
  sure: boolean;
  expected: boolean;
  receipts: number[];
};
export type Diagnosis = {
  link: string;
  read: {
    device: string;
    from: string;
    symptom: string;
    installed: string;
    summary: string;
  };
  answer: Finding;
  also: Finding[];
  receipts: Receipt[];
  public: boolean;
};

const EASE = [0.32, 0.72, 0, 1] as const;
const RIM =
  "rounded-[14px] bg-raised shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.04),0_16px_32px_-20px_oklch(from_var(--shadow-ink)_l_c_h/0.25)]";

const PHONES = [
  ["iPhone", "on iPhone"],
  ["Android", "on Android"],
  ["Computer", "on a computer"],
] as const;
const PLACES = [
  ["Instagram", "tapped in Instagram"],
  ["TikTok", "tapped in TikTok"],
  ["WhatsApp", "tapped in WhatsApp"],
  ["Browser", "tapped in the browser"],
] as const;
const HAPPENED = [
  ["Opened the website", "it opened the website, not the app"],
  ["Went to the store", "it went to the store though the app is installed"],
  ["Wrong screen", "the app opened on the home screen, not the right one"],
  ["Not found", "it said the link does not exist"],
  ["Wrong preview", "the preview was wrong"],
] as const;

const KIND: Record<Receipt["kind"], { icon: typeof Link2; word: string }> = {
  link: { icon: Link2, word: "Link" },
  replay: { icon: RotateCcw, word: "Replay" },
  file: { icon: FileJson, word: "File" },
  app: { icon: Smartphone, word: "App" },
  screens: { icon: LayoutList, word: "Screens" },
  events: { icon: Activity, word: "Taps" },
};

function tone(f: Finding) {
  if (f.id === "works")
    return { word: "Nothing wrong found", color: "oklch(0.6 0.15 155)" };
  if (f.expected)
    return { word: "Working as designed", color: "oklch(0.62 0.14 250)" };
  if (f.sure) return { word: "Found", color: "oklch(0.58 0.21 25)" };
  return { word: "Most likely", color: "oklch(0.68 0.15 70)" };
}

function Chips<T extends readonly (readonly [string, string])[]>({
  label,
  items,
  value,
  onPick,
}: {
  label: string;
  items: T;
  value: string;
  onPick: (v: string) => void;
}) {
  return (
    <div
      role="group"
      aria-label={label}
      className="flex flex-col gap-1.5 sm:flex-row sm:items-center"
    >
      <span className="shrink-0 text-sm text-fg-3 sm:w-[72px]">{label}</span>
      <span className="flex flex-wrap gap-1.5">
        {items.map(([name]) => {
          const on = value === name;
          return (
            <button
              key={name}
              type="button"
              aria-pressed={on}
              onClick={() => onPick(on ? "" : name)}
              className={`press h-8 rounded-full px-3 text-sm whitespace-nowrap transition-[background-color,color,box-shadow] duration-150 ${on ? "bg-raised text-fg-1 shadow-[0_0_0_1px_var(--neutral-6),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.08)]" : "text-fg-3 shadow-[inset_0_0_0_1px_var(--neutral-5)] hover-fine:text-fg-1"}`}
            >
              {name}
            </button>
          );
        })}
      </span>
    </div>
  );
}

function ReceiptRow({ r, i }: { r: Receipt; i: number }) {
  const K = KIND[r.kind] ?? KIND.link;
  return (
    <motion.li
      initial={{ opacity: 0, y: 4 }}
      animate={{ opacity: 1, y: 0 }}
      transition={{
        duration: 0.3,
        ease: EASE,
        delay: 0.12 + Math.min(i, 8) * 0.04,
      }}
      className="flex gap-3 border-b border-[var(--neutral-4)] py-3 last:border-b-0"
    >
      <span className="relative mt-0.5 flex size-7 shrink-0 items-center justify-center rounded-[8px] bg-[var(--neutral-2)] text-fg-3 shadow-[inset_0_0_0_1px_var(--neutral-4)]">
        <K.icon className="size-3.5" aria-hidden />
        <span
          aria-label={r.ok ? "fine" : "a problem"}
          style={{
            background: r.ok ? "oklch(0.6 0.15 155)" : "oklch(0.58 0.21 25)",
          }}
          className="absolute -right-1 -bottom-1 flex size-3.5 items-center justify-center rounded-full text-white shadow-[0_0_0_2px_var(--bg-raised,white)]"
        >
          {r.ok ? (
            <Check className="size-2.5" strokeWidth={3.5} />
          ) : (
            <X className="size-2.5" strokeWidth={3.5} />
          )}
        </span>
      </span>
      <span className="min-w-0">
        <span className="block text-sm text-fg-3">
          <span className="text-fg-4">{K.word} · </span>
          {r.title}
        </span>
        <span className="block text-md text-pretty break-words text-fg-1">
          {r.saw}
        </span>
      </span>
    </motion.li>
  );
}

function Other({ f, receipts }: { f: Finding; receipts: Receipt[] }) {
  const [open, setOpen] = useState(false);
  const t = tone(f);
  return (
    <li className="border-b border-[var(--neutral-4)] last:border-b-0">
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        className="flex w-full items-start gap-3 py-3 text-left"
      >
        <span
          style={{ background: t.color }}
          className="mt-[7px] size-2 shrink-0 rounded-full"
          aria-hidden
        />
        <span className="min-w-0 flex-1 text-md text-pretty text-fg-1">
          {f.cause}
        </span>
        <ChevronDown
          className={`mt-1 size-4 shrink-0 text-fg-3 transition-transform duration-200 ${open ? "rotate-180" : ""}`}
          aria-hidden
        />
      </button>
      <AnimatePresence initial={false}>
        {open && (
          <motion.div
            initial={{ height: 0, opacity: 0 }}
            animate={{ height: "auto", opacity: 1 }}
            exit={{ height: 0, opacity: 0 }}
            transition={{ duration: 0.22, ease: EASE }}
            className="overflow-hidden"
          >
            <div className="pb-3 pl-5">
              <p className="text-sm text-pretty text-fg-3">
                <span className="text-fg-1">{t.word}. </span>
                {f.fix}
              </p>
              {f.receipts.some(
                (i) => receipts[i] && !f.fix.includes(receipts[i].saw),
              ) && (
                <ul className="mt-2 flex flex-col gap-1">
                  {f.receipts
                    .filter(
                      (i) => receipts[i] && !f.fix.includes(receipts[i].saw),
                    )
                    .map((i) => (
                      <li key={i} className="text-sm text-fg-3">
                        {receipts[i].title}:{" "}
                        <span className="text-fg-2">{receipts[i].saw}</span>
                      </li>
                    ))}
                </ul>
              )}
            </div>
          </motion.div>
        )}
      </AnimatePresence>
    </li>
  );
}

export function LinkDoctor({
  ask,
  initialLink = "",
  placeholder = "https://go.yourapp.com/abc",
  after,
}: {
  ask: (link: string, said: string) => Promise<Diagnosis>;
  initialLink?: string;
  placeholder?: string;
  after?: ReactNode;
}) {
  const [link, setLink] = useState(initialLink);
  const [said, setSaid] = useState("");
  const [phone, setPhone] = useState("");
  const [place, setPlace] = useState("");
  const [what, setWhat] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [d, setD] = useState<Diagnosis | null>(null);
  const [more, setMore] = useState(false);
  const reduce = useReducedMotion();

  // the chips write the sentence; typing after that is theirs
  const write = (p: string, pl: string, w: string) => {
    const bits = [
      PHONES.find((x) => x[0] === p)?.[1],
      PLACES.find((x) => x[0] === pl)?.[1],
      HAPPENED.find((x) => x[0] === w)?.[1],
    ].filter(Boolean);
    const s = bits.join(", ");
    setSaid(s ? s[0].toUpperCase() + s.slice(1) + "." : "");
  };

  async function go(e: FormEvent) {
    e.preventDefault();
    if (!link.trim()) {
      setError("Paste the link that went wrong.");
      return;
    }
    setBusy(true);
    setError("");
    try {
      setD(await ask(link.trim(), said.trim()));
      setMore(false);
    } catch (x) {
      setError(
        (x as { message?: string }).message ??
          "The doctor could not answer. Try again.",
      );
    } finally {
      setBusy(false);
    }
  }

  const used = d ? new Set(d.answer.receipts) : new Set<number>();
  const first = d
    ? d.answer.receipts.map((i) => ({ r: d.receipts[i], i })).filter((x) => x.r)
    : [];
  const rest = d
    ? d.receipts.map((r, i) => ({ r, i })).filter((x) => !used.has(x.i))
    : [];
  const t = d ? tone(d.answer) : null;

  return (
    <div className="flex flex-col gap-4">
      <div className="rounded-[16px] bg-[var(--neutral-3)] p-[3px]">
        <form
          onSubmit={go}
          className={`${RIM} flex flex-col gap-4 px-5 pt-5 pb-5`}
        >
          <div className="flex items-start gap-3">
            <span className="flex size-9 shrink-0 items-center justify-center rounded-[10px] bg-[var(--neutral-2)] text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-4)]">
              <Stethoscope className="size-4" aria-hidden />
            </span>
            <div className="min-w-0">
              <h2 className="text-md font-medium text-fg-1">Link doctor</h2>
              <p className="text-sm text-pretty text-fg-3">
                Paste a link and say what happened. We replay the tap and show
                everything we checked.
              </p>
            </div>
          </div>
          <label className="flex flex-col gap-1.5">
            <span className="text-sm text-fg-2">The link</span>
            <input
              value={link}
              onChange={(e) => setLink(e.target.value)}
              placeholder={placeholder}
              inputMode="url"
              autoComplete="off"
              spellCheck={false}
              className="h-10 rounded-[10px] bg-[var(--neutral-2)] px-3 font-mono text-[16px] text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-5)] outline-none placeholder:text-fg-4 focus-visible:shadow-[inset_0_0_0_1.5px_var(--accent-9,var(--neutral-8))] sm:text-md"
            />
          </label>
          <div className="flex flex-col gap-2">
            <Chips
              label="Phone"
              items={PHONES}
              value={phone}
              onPick={(v) => (setPhone(v), write(v, place, what))}
            />
            <Chips
              label="Tapped in"
              items={PLACES}
              value={place}
              onPick={(v) => (setPlace(v), write(phone, v, what))}
            />
            <Chips
              label="It"
              items={HAPPENED}
              value={what}
              onPick={(v) => (setWhat(v), write(phone, place, v))}
            />
          </div>
          <label className="flex flex-col gap-1.5">
            <span className="text-sm text-fg-2">What happened</span>
            <textarea
              value={said}
              onChange={(e) => setSaid(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter" && (e.metaKey || e.ctrlKey))
                  e.currentTarget.form?.requestSubmit();
              }}
              rows={2}
              placeholder="Opened the website in Instagram on iPhone, not the app."
              className="resize-none rounded-[10px] bg-[var(--neutral-2)] px-3 py-2.5 text-[16px] leading-6 text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-5)] outline-none placeholder:text-fg-4 focus-visible:shadow-[inset_0_0_0_1.5px_var(--accent-9,var(--neutral-8))] sm:text-md"
            />
          </label>
          <div className="flex flex-wrap items-center justify-between gap-3">
            <span
              role="status"
              className="min-h-5 text-sm text-pretty"
              style={{ color: error ? "oklch(0.58 0.21 25)" : undefined }}
            >
              {error}
            </span>
            <Button type="submit" variant="primary" disabled={busy}>
              {busy ? "Checking…" : d ? "Check again" : "Diagnose"}
            </Button>
          </div>
        </form>
      </div>

      <AnimatePresence mode="wait" initial={false}>
        {d && t && (
          <motion.section
            key={d.link + d.answer.id + d.read.summary}
            aria-label="Diagnosis"
            initial={reduce ? { opacity: 0 } : { opacity: 0, y: 8 }}
            animate={{ opacity: 1, y: 0 }}
            exit={{ opacity: 0, y: -4 }}
            transition={{ duration: 0.32, ease: EASE }}
            className="rounded-[16px] bg-[var(--neutral-3)] p-[3px]"
          >
            <article className={`${RIM} overflow-hidden`}>
              <div className="px-5 pt-5 pb-4">
                <p className="text-sm text-pretty text-fg-3">
                  We read: <span className="text-fg-2">{d.read.summary}</span>
                </p>
                <div className="mt-3 flex items-center gap-2">
                  <span
                    style={{ background: t.color }}
                    className="size-2 rounded-full"
                    aria-hidden
                  />
                  <span
                    className="text-sm font-medium"
                    style={{ color: t.color }}
                  >
                    {t.word}
                  </span>
                </div>
                <h3 className="mt-1.5 text-lg leading-7 font-medium tracking-[-0.01em] text-balance text-fg-1">
                  {d.answer.cause}
                </h3>
                <div className="mt-4 flex gap-3 rounded-[10px] bg-[var(--neutral-2)] p-3.5 shadow-[inset_0_0_0_1px_var(--neutral-4)]">
                  <Lightbulb
                    className="mt-0.5 size-4 shrink-0 text-fg-2"
                    aria-hidden
                  />
                  <div className="min-w-0">
                    <div className="text-sm font-medium text-fg-1">The fix</div>
                    <p className="text-md text-pretty break-words text-fg-2">
                      {d.answer.fix}
                    </p>
                  </div>
                </div>
              </div>
              <div className="border-t border-[var(--neutral-4)] px-5 pt-4 pb-2">
                <div className="text-sm font-medium text-fg-1">Receipts</div>
                <div className="text-sm text-fg-3">
                  What this answer rests on.
                </div>
                <ul className="mt-1">
                  {first.map((x, n) => (
                    <ReceiptRow key={x.i} r={x.r} i={n} />
                  ))}
                </ul>
                {rest.length > 0 && (
                  <>
                    <button
                      type="button"
                      aria-expanded={more}
                      onClick={() => setMore(!more)}
                      className="press flex h-10 items-center gap-1.5 text-sm text-fg-3 hover-fine:text-fg-1"
                    >
                      <ChevronDown
                        className={`size-4 transition-transform duration-200 ${more ? "rotate-180" : ""}`}
                        aria-hidden
                      />
                      {more
                        ? "Hide the rest"
                        : `Everything else we checked (${rest.length})`}
                    </button>
                    <AnimatePresence initial={false}>
                      {more && (
                        <motion.ul
                          initial={{ height: 0, opacity: 0 }}
                          animate={{ height: "auto", opacity: 1 }}
                          exit={{ height: 0, opacity: 0 }}
                          transition={{ duration: 0.25, ease: EASE }}
                          className="overflow-hidden"
                        >
                          {rest.map((x, n) => (
                            <ReceiptRow key={x.i} r={x.r} i={n} />
                          ))}
                        </motion.ul>
                      )}
                    </AnimatePresence>
                  </>
                )}
              </div>
              {d.also.length > 0 && (
                <div className="border-t border-[var(--neutral-4)] px-5 pt-4 pb-2">
                  <div className="text-sm font-medium text-fg-1">
                    Also worth a look
                  </div>
                  <ul className="mt-1">
                    {d.also.slice(0, 4).map((f) => (
                      <Other key={f.id} f={f} receipts={d.receipts} />
                    ))}
                  </ul>
                </div>
              )}
              {after}
            </article>
          </motion.section>
        )}
      </AnimatePresence>
    </div>
  );
}
