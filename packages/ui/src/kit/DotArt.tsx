// Kit (kit.orevbajohn.me, by John Orevba): dot matrix illustrations, used here under the Kit licence.
// A slim player: the original DotArt without the Kit site's theme store, sounds and flat pieces.
// It follows our light and dark appearance and draws in our accent blue.
import { useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { paintFrame, windowOf, Stipple, type DotOpts, type DotStyle, type Illustration, type Mode, type Theme } from "./dots";

/** light or dark, from the app's data-theme or the system */
function useMode(): Mode {
  const get = () => {
    const t = document.documentElement.dataset.theme;
    if (t === "light" || t === "dark") return t;
    return matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
  };
  return useSyncExternalStore(
    (cb) => {
      const mo = new MutationObserver(cb);
      mo.observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme", "class"] });
      const mq = matchMedia("(prefers-color-scheme: dark)");
      mq.addEventListener("change", cb);
      return () => (mo.disconnect(), mq.removeEventListener("change", cb));
    },
    get,
    () => "light",
  );
}

/** our accent as dots: a deep blue on light pages, a lighter one on dark */
const OURS: Record<Mode, Theme> = {
  light: { name: "Ours", a: "#2f6fe4", b: "#5b8cf0", bg: "#ffffff" },
  dark: { name: "Ours", a: "#7da2ff", b: "#a9c0ff", bg: "#0e0f11" },
};

/** mode: draw for a light or dark surface regardless of the page theme (a dark card on a light page) */
export function DotArt({ ill, hover, fit = 1, maxPitch = 6, look = "stipple", mode }: { ill: Illustration; hover?: boolean; fit?: number; maxPitch?: number; look?: DotStyle; mode?: Mode }) {
  const page = useMode();
  const md = mode ?? page;
  const theme = useMemo(() => OURS[md], [md]);
  const box = useRef<HTMLDivElement>(null);
  const cv = useRef<HTMLCanvasElement>(null);
  const [pitch, setPitch] = useState(4);
  const [over, setOver] = useState(false);
  const seen = useRef(true);
  const h = useRef(0);
  const want = hover ?? over;
  const st = useRef<Stipple | null>(null);
  const wantRef = useRef(want);
  wantRef.current = want;
  const stage = false;

  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    const b = windowOf(ill, look, stage);
    const size = () => { if (el.clientWidth && el.clientHeight) setPitch(Math.max(1, Math.min(maxPitch, (el.clientWidth * fit) / b.w, (el.clientHeight * fit) / b.h))); };
    size();
    const ro = new ResizeObserver(size);
    ro.observe(el);
    const io = new IntersectionObserver(([e]) => { seen.current = e.isIntersecting; }, { rootMargin: "100px" });
    io.observe(el);
    return () => { ro.disconnect(); io.disconnect(); };
  }, [ill, fit, maxPitch, look]);

  useEffect(() => {
    const c = cv.current;
    if (!c) return;
    const dpr = Math.min(2, window.devicePixelRatio || 1);
    const opts: DotOpts = {};
    if (look === "stipple") return runStipple(c, ill, theme, pitch, dpr, seen, ill.kind, h, wantRef, st, stage, opts);
    const win = windowOf(ill, look, stage);
    const W = win.w * pitch, H = win.h * pitch;
    c.width = Math.round(W * dpr); c.height = Math.round(H * dpr);
    c.style.width = `${W}px`; c.style.height = `${H}px`; c.style.margin = "0";
    const ctx = c.getContext("2d")!;
    const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
    let raf = 0, last = performance.now(), t = 0;
    const frame = (now: number) => {
      const dt = Math.min(0.05, (now - last) / 1000); last = now;
      raf = requestAnimationFrame(frame);
      if (!seen.current) return;
      const target = wantRef.current ? 1 : 0;
      h.current += (target - h.current) * (1 - Math.exp(-dt * 7));
      if (ill.kind === "loop" || target === 1) t += dt;
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      ctx.clearRect(0, 0, W, H);
      paintFrame(ctx, ill, still ? (ill.period ?? 3) * 0.3 : t, h.current, theme, pitch, look, dpr, md, stage, opts);
    };
    raf = requestAnimationFrame(frame);
    return () => cancelAnimationFrame(raf);
  }, [ill, theme, pitch, look, md]);

  return (
    <div ref={box} className="flex size-full items-center justify-center" onPointerEnter={(e) => e.pointerType !== "touch" && setOver(true)}
      onPointerMove={(e) => { const c = cv.current; if (c && st.current && e.pointerType !== "touch") st.current.point(e.clientX, e.clientY, c.getBoundingClientRect()); }}
      onPointerDown={(e) => { const c = cv.current; if (c && st.current && e.pointerType !== "touch" && e.button === 0) st.current.down(e.clientX, e.clientY, c.getBoundingClientRect()); }}
      onPointerUp={() => st.current?.up()}
      onPointerLeave={() => { setOver(false); st.current?.leave(); }}>
      <canvas ref={cv} aria-hidden="true" />
    </div>
  );
}

/** the stipple loop: re-sample the scene only when it changes, move the springs every frame they
 *  are live, and paint only when something moved */
function runStipple(c: HTMLCanvasElement, ill: Illustration, theme: Theme, pitch: number, dpr: number, seen: { current: boolean }, kind: Illustration["kind"],
  h: { current: number }, want: { current: boolean }, ref: { current: Stipple | null }, stage = false, opts: DotOpts = {}) {
  const s = new Stipple(ill, theme, pitch, dpr, true, stage, opts);
  ref.current = s;
  c.width = s.W; c.height = s.H;
  // the canvas is bigger than the art by the room dots can be pulled into; that room hangs outside the layout box
  c.style.width = `${s.W / dpr}px`; c.style.height = `${s.H / dpr}px`;
  c.style.margin = `${-s.padY / dpr}px ${-s.padX / dpr}px`;
  const ctx = c.getContext("2d")!;
  const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
  if (still) s.leave();
  let raf = 0, last = performance.now(), t = 0, toned = -1, live = false, since = 1;
  const TONE = 1 / 30;
  const frame = (now: number) => {
    const dt = Math.min(0.033, (now - last) / 1000); last = now;
    raf = requestAnimationFrame(frame);
    // out of sight: nothing to do until it comes back
    if (!seen.current && toned >= 0) return;
    since += dt;
    const target = want.current ? 1 : 0;
    h.current += (target - h.current) * (1 - Math.exp(-dt * 7));
    if (Math.abs(target - h.current) < 0.002) h.current = target;
    const playing = !still && (kind === "loop" || target === 1);
    if (playing) t += dt;
    let dirty = false;
    // the scene is sampled at 30 frames a second (a dot matrix reads as smooth there); the springs
    // that follow the pointer still move every frame
    if (((playing || h.current !== toned) && since >= TONE) || toned < 0) { since = 0; s.setTone(still ? (ill.period ?? 3) * 0.3 : t, still ? Math.round(h.current) : h.current); toned = h.current; dirty = true; }
    if (!still && (s.active || live)) { s.step(dt); dirty = true; }
    live = s.active;
    if (dirty) s.draw(ctx);
  };
  raf = requestAnimationFrame(frame);
  return () => { cancelAnimationFrame(raf); if (ref.current === s) ref.current = null; };
}


/* ── the pieces we use, loaded the first time they are shown ── */

const mods = import.meta.glob<Record<string, Illustration>>("./ills/*.ts");
const ready = new Map<string, Illustration>();
export type ArtKey = "dashboard" | "chart" | "linechart" | "addtile" | "people" | "noresults" | "org" | "duplicate" | "funnel" | "streak" | "activity" | "invite" | "key" | "fingerprint" | "radar" | "report" | "envelope" | "notfound" | "error500" | "satellite" | "members" | "search" | "lock" | "kpi" | "segment" | "shredder" | "loading" | "hourglass" | "broken";

export function useArt(k: ArtKey): Illustration | null {
  const [ill, setIll] = useState<Illustration | null>(() => ready.get(k) ?? null);
  useEffect(() => {
    if (ready.has(k)) return setIll(ready.get(k)!);
    let alive = true;
    mods[`./ills/${k}.ts`]?.().then((m) => {
      const x = m[k];
      if (x) ready.set(k, x);
      if (alive) setIll(x ?? null);
    });
    return () => { alive = false; };
  }, [k]);
  return ill;
}
