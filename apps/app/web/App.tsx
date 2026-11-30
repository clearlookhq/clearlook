import { SecondStep } from "./pages/SecondStep";
import { ASK_APPS, ASK_ON, askPrompt, openAsk, rememberedApp } from "./lib/askApp";
import { AskPanel, type AskTopic } from "./components/AskPanel";
import { useCallback, useEffect, useMemo, useState } from "react";
import { AnimatePresence, motion } from "motion/react";
import { Activity, BarChart3, Bell, Bug, Link2, Database, Globe2, LayoutGrid, Menu, Search, Users, Monitor, Moon, Sun, Clapperboard, Flame, ShieldCheck, ScrollText, Banknote, Earth, Bot, SearchCheck, Flag, KeyRound, Sparkles } from 'lucide-react'
import { Segmented } from "@platform/ui/components/navigation";
import {
  CommandMenu,
  useHotkey,
  type Command,
} from "@platform/ui/components/command";
import { Button, Kbd } from "@platform/ui/components/primitives";
import { Loading } from "./components/Loading";
import { useTheme, type Appearance } from "@platform/ui/theme/useTheme";
import { api, devSlow, type Me } from "./lib/api";
import { navigate, useLocation } from "./lib/router";
import { VercelInstallPage } from "./pages/Vercel";
import { EmptyState } from "./components/EmptyState";
import { Phone } from "./pages/Phone";
import { Shared } from "./pages/Shared";
import { LivePill } from "./Live";
import { WebPage } from "./pages/Web";
import { InsightsPage } from "./pages/Insights";
import { PeoplePage } from "./pages/People";
import { DataPage } from "./pages/Data";
import { Onboarding } from "./pages/Onboarding";
import { ConnectPage, SetupCard } from "./pages/Connect";
import { SetupChecklist } from "./components/SetupChecklist";
import { useSetup } from "./lib/setup";
import { ConsentPage, DevicePage } from "./pages/AIApps";
import { SiteConnectPage } from "./pages/SiteConnect";
import { AuthShell } from "./pages/Auth";
import { Field } from "./components/Dialog";
import { Input } from "@platform/ui/components/controls";
import { PENDING_KEY } from "./components/CloudflareSetup";
import { UsageBanner } from "./components/UsageBanner";
import { LegalPage, type LegalInfo } from "./pages/Legal";
import { InstallCheck } from "./pages/InstallCheck";
import { SecurityPage } from "./pages/Security";
import { EmailArt } from "./components/EmailArt";
import type { ArtKey } from "@platform/ui/kit/DotArt";
import { ClaimOwner, FirstSite, Join, Login, ResetPassword, Signup } from "./pages/Auth";
import { Sidebar, useSidebarCollapsed, type NavGroup } from "./Sidebar";
import { Tour, useTour } from "./components/Tour";
import { DashboardsPage } from "./pages/Dashboards";
import { SettingsPage } from "./pages/Settings";
import { UptimePage } from "./pages/Uptime";
import { AlertsPage } from "./pages/Alerts";
import { ErrorsPage } from "./pages/Errors";
import { LogsPage } from "./pages/Logs";
import { ReplaysPage, SharedReplay } from './pages/Replays'
import { HeatmapsPage } from './pages/Heatmaps'
import { LinksPage } from "./pages/Links";
import { RevenuePage } from "./pages/Revenue";
import { MapPage } from "./pages/Map";
import { AIAgentsPage } from "./pages/AIAgents";
import { SearchPage } from "./pages/Search";
import { TransferPage } from "./pages/Transfer";
import { FlagsPage } from "./pages/Flags";

/* The fixed top-level list (PP-05): one entry per area, in this order, never moved by a flag.
 * v0.1 is the website owner's kit (PRD 34.3): analytics screens and uptime. */
/** pages that read events: they show the setup card until the first one arrives */
const ANALYTICS = ["web", "replays", "heatmaps", "insights", "dashboards", "people", "data"] as const;

export const NAV = [
  { id: "web", label: "Web", icon: <Globe2 /> },
  { id: "map", label: "Map", icon: <Earth /> },
  { id: "revenue", label: "Revenue", icon: <Banknote /> },
  { id: "agents", label: "AI agents", icon: <Bot /> },
  { id: "search", label: "Search", icon: <SearchCheck /> },
  { id: "flags", label: "Feature flags", icon: <Flag /> },
  { id: 'replays', label: 'Replays', icon: <Clapperboard /> },
  { id: 'heatmaps', label: 'Heatmaps', icon: <Flame /> },
  { id: "uptime", label: "Uptime", icon: <Activity /> },
  { id: "errors", label: "Errors", icon: <Bug /> },
  { id: "logs", label: "Logs", icon: <ScrollText /> },
  { id: "security", label: "Security", icon: <ShieldCheck /> },
  { id: "links", label: "Links", icon: <Link2 /> },
  { id: "alerts", label: "Alerts", icon: <Bell /> },
  { id: "insights", label: "Insights", icon: <BarChart3 /> },
  { id: "dashboards", label: "Dashboards", icon: <LayoutGrid /> },
  { id: "people", label: "People", icon: <Users /> },
  { id: "data", label: "Data", icon: <Database /> },
] as const;
type Section = (typeof NAV)[number]["id"];

/** the sidebar's groups: what you read, what keeps the site up, and the tools */
const GROUPS: NavGroup[] = [
  {
    id: "analytics",
    label: "Analytics",
    items: ['web', "map", "revenue", "agents", "search", 'replays', 'heatmaps', 'insights', "dashboards", "people", "flags"],
  },
  {
    id: "monitoring",
    label: "Monitoring",
    items: ["uptime", "errors", "logs", "security", "alerts"],
  },
  { id: "tools", label: "Tools", items: ["links", "data"] },
];

type Boot = {
  setup: "organisation" | "owner" | null;
  needsLink?: boolean;
  linkOk?: boolean;
  wizard?: { address: boolean; email: boolean };
  legal?: LegalInfo;
};

/** a fresh install opened without the link printed in the terminal */
function SetupLinkNeeded() {
  const [code, setCode] = useState("");
  return (
    <AuthShell
      k="setup-link"
      art="key"
      title="Open the setup link"
      help={
        <>
          The server printed a one-time link when it started. Lost it? Run{" "}
          <code className="font-mono text-fg-2">platform setup-link</code>. On Railway, Render, Fly or a cloud template, paste the setup code from its variables instead.
        </>
      }
    >
      <form
        className="flex flex-col gap-4"
        onSubmit={(e) => (e.preventDefault(), code.trim() && location.assign(`/?setup=${encodeURIComponent(code.trim())}`))}
      >
        <Field label="Setup code" description="PLATFORM_SETUP_CODE in your host's variables.">
          <Input inputSize="lg" leading={<KeyRound />} value={code} onChange={(e) => setCode(e.target.value)} autoComplete="off" spellCheck={false} autoCapitalize="off" />
        </Field>
        <Button type="submit" variant="primary" size="lg" className="w-full" disabled={!code.trim()}>
          Continue
        </Button>
      </form>
    </AuthShell>
  );
}

/** sign in with the wizard's one-time link, then carry on where the wizard was */
function SetupContinue({
  token,
  onDone,
}: {
  token: string;
  onDone: () => void;
}) {
  const [state, setState] = useState<
    | {
        made: { projectId: number; writeKey: string };
        step: "email" | "connect";
      }
    | { error: string }
    | null
  >(null);
  useEffect(() => {
    api<{
      carry: {
        projectId: number;
        writeKey: string;
        step: "email" | "connect";
      } | null;
    }>("/api/auth/handoff", { t: token })
      .then((r) =>
        r.carry?.projectId
          ? setState({
              made: {
                projectId: r.carry.projectId,
                writeKey: r.carry.writeKey,
              },
              step: r.carry.step,
            })
          : onDone(),
      )
      .catch((e) => setState({ error: e.message }));
  }, [token, onDone]);
  if (!state)
    return (
      <Loading size="screen" label="Getting things ready" />
    );
  if ("error" in state)
    return (
      <Center>
        <div className="flex max-w-[420px] flex-col items-center gap-4 px-6 text-center">
          <p className="text-md text-fg-2">{state.error}</p>
          <Button variant="primary" onClick={onDone}>
            Sign in
          </Button>
        </div>
      </Center>
    );
  return (
    <Onboarding
      onDone={onDone}
      wizard={{ address: true, email: state.step === "email" }}
      resume={state}
    />
  );
}

export function App() {
  const theme = useTheme();
  const loc = useLocation();
  const [boot, setBoot] = useState<Boot | null>(null);
  const [me, setMe] = useState<Me | null | "out">(null);
  const [error, setError] = useState<string | null>(null);
  const [cmd, setCmd] = useState(false);
  // Ask (PRD AK-1): the panel by the theme switcher; "Ask about this" on a card opens it with that card
  const [askOpen, setAskOpen] = useState(false);
  const [askTopic, setAskTopic] = useState<AskTopic | null>(null);
  useEffect(() => {
    const on = (e: Event) => {
      setAskTopic((e as CustomEvent<AskTopic>).detail ?? null);
      setAskOpen(true);
    };
    window.addEventListener("clearlook:ask", on);
    return () => window.removeEventListener("clearlook:ask", on);
  }, []);
  const [collapsed, setCollapsed] = useSidebarCollapsed();
  const [drawer, setDrawer] = useState(false);
  useHotkey(
    "k",
    useCallback(() => setCmd((o) => !o), []),
  );
  const tour = useTour();

  // first: is the install set up; then: who is signed in, and what can they open
  const load = useCallback(() => {
    const setupToken = new URLSearchParams(location.search).get("setup");
    api<Boot>(
      `/api/bootstrap${setupToken ? `?setup=${encodeURIComponent(setupToken)}` : ""}`,
    )
      .then((b) => {
        setBoot(b);
        if (b.setup) return;
        return api<Me>("/api/auth/me")
          .then(setMe)
          .catch((e) =>
            e.code === "signed_out" ? setMe("out") : setError(e.message),
          );
      })
      .catch((e) => setError(e.message));
  }, []);
  useEffect(load, [load]);
  useEffect(() => {
    const out = () => setMe("out");
    addEventListener("app:signedout", out);
    return () => removeEventListener("app:signedout", out);
  }, []);
  // an admin of real data without a second step on this session gets one screen (security PRD 4.1)
  const [second, setSecond] = useState<string | null>(null);
  useEffect(() => {
    const on = (e: Event) => setSecond((e as CustomEvent<string>).detail);
    addEventListener("app:secondstep", on);
    return () => removeEventListener("app:secondstep", on);
  }, []);
  const projects = me && me !== "out" ? me.projects : null;

  const m = loc.path.match(/^\/p\/(\d+)(?:\/([a-z]+))?/);
  const project =
    projects?.find((p) => p.id === Number(m?.[1])) ?? projects?.[0] ?? null;
  // an address with a section we do not have is a 404, not a quiet jump to Web
  const section = (
    NAV.some((n) => n.id === m?.[2]) || m?.[2] === "settings" || m?.[2] === "connect"
      ? m![2]
      : m?.[2]
        ? "missing"
        : "web"
  ) as Section | "settings" | "connect" | "missing";

  useEffect(() => {
    // "/" or "/p/2": open that project's Web page
    if (project && (loc.path === "/" || m) && !m?.[2] && !location.search.includes("preview="))
      navigate(`/p/${project.id}/web`, true);
  }, [project, m?.[2], loc.path]);

  // a project that has never received an event shows one setup card on its analytics pages
  const setup = useSetup(project?.id ?? 0);
  const waiting =
    !!project && setup?.has_data === false && (ANALYTICS as readonly string[]).includes(section);

  // the tab says where you are: "Uptime · Lakr.app"
  useEffect(() => {
    if (!project) return;
    const label =
      NAV.find((n) => n.id === section)?.label ??
      { settings: "Settings", connect: "Connect your site", missing: "Not found" }[section as string] ??
      "Analytics";
    document.title = `${label} · ${project.name}`;
  }, [project, section]);

  const commands: Command[] = useMemo(
    () => [
      ...NAV.map((n) => ({
        id: n.id,
        group: "Pages",
        label: n.label,
        icon: n.icon,
        run: () => project && navigate(`/p/${project.id}/${n.id}`),
      })),
      ...(
        [
          ["a-ask", "Ask a question", <BarChart3 />, "insights?ask=1", "ai claude chatgpt question"],
          ["a-sql", "Run SQL", <Database />, "data?tab=sql", "query database"],
          ["a-connect", "Connect your site", <Globe2 />, "connect", "install tracking snippet script setup code wordpress shopify webflow add"],
          ["a-link", "New short link", <Link2 />, "links?new=1", "shorten url qr code"],
          ["a-watch", "Watch a site", <Activity />, "uptime?new=1", "monitor uptime downtime ssl domain check"],
          ["a-goal", "Add a goal", <Globe2 />, "web?goal=new", "conversion target"],
          ["a-invite", "Invite a teammate", <Users />, "settings?tab=members&invite=1", "member user team people add"],
          ["a-funnel", "Build a funnel", <BarChart3 />, "insights?kind=funnels", "conversion steps"],
          ["a-alert", "Set up alerts", <Activity />, "alerts", "notify slack email rules tell me when"],
          ["a-ai", "Connect an AI app", <BarChart3 />, "settings?tab=ai", "mcp claude chatgpt cursor"],
          ["a-import", "Import history", <Database />, "settings?tab=project", "posthog mixpanel amplitude plausible bitly dub migrate"],
        ] as const
      ).map(([id, label, icon, to, words]) => ({
        id,
        group: "Actions",
        label,
        keywords: words.split(" "),
        icon,
        run: () => project && navigate(`/p/${project.id}/${to}`),
      })),
      {
        id: "a-site",
        group: "Actions",
        label: "Add a website",
        keywords: ["new project", "site", "domain", "install"],
        icon: <Globe2 />,
        run: () => dispatchEvent(new Event("app:add-site")),
      },
      {
        id: "funnels",
        group: "Pages",
        crumbs: ["Insights"],
        label: "Funnels",
        icon: <BarChart3 />,
        run: () =>
          project && navigate(`/p/${project.id}/insights?kind=funnels`),
      },
      {
        id: "retention",
        group: "Pages",
        crumbs: ["Insights"],
        label: "Retention",
        icon: <BarChart3 />,
        run: () =>
          project && navigate(`/p/${project.id}/insights?kind=retention`),
      },
      {
        id: "accounts",
        group: "Pages",
        crumbs: ["People"],
        label: "Accounts",
        icon: <Users />,
        run: () => project && navigate(`/p/${project.id}/people?tab=accounts`),
      },
      {
        id: "saved",
        group: "Pages",
        crumbs: ["Dashboards"],
        label: "Saved insights",
        icon: <LayoutGrid />,
        run: () =>
          project && navigate(`/p/${project.id}/dashboards?tab=insights`),
      },
      {
        id: "light",
        group: "Appearance",
        label: "Light",
        icon: <Sun />,
        run: () => theme.setAppearance("light"),
      },
      {
        id: "dark",
        group: "Appearance",
        label: "Dark",
        icon: <Moon />,
        run: () => theme.setAppearance("dark"),
      },
      {
        id: "system",
        group: "Appearance",
        label: "Match system",
        icon: <Monitor />,
        run: () => theme.setAppearance("system"),
      },
    ],
    [project, theme.setAppearance],
  );

  // live search: people by id, email, name or property; dashboards and saved insights by name
  const find = useCallback(
    async (q: string): Promise<Command[]> => {
      if (!project) return [];
      const pid = project.id;
      const [people, boards, insights] = await Promise.all([
        api<{
          results: [{ id: string; props: string | null; identified: number }[]];
        }>(`/api/projects/${pid}/query`, { kind: "persons", search: q }).catch(
          () => ({ results: [[]] }),
        ),
        api<{
          dashboards: { id: number; name: string; description: string }[];
        }>(`/api/projects/${pid}/dashboards`).catch(() => ({ dashboards: [] })),
        api<{ insights: { id: number; name: string; kind: string }[] }>(
          `/api/projects/${pid}/insights`,
        ).catch(() => ({ insights: [] })),
      ]);
      const s = q.toLowerCase();
      const props = (x: string | null) => {
        try {
          return (x ? JSON.parse(x) : {}) as Record<string, unknown>;
        } catch {
          return {};
        }
      };
      // Ask (PRD AK-1): the question goes to the person's own AI app with this project filled in
      const ask: Command[] = ASK_ON && q.trim().length > 3
        ? [{
            id: "ask",
            group: "Ask",
            icon: <Sparkles />,
            label: `Ask “${q.trim()}”`,
            hint: `In ${ASK_APPS.find((a) => a.id === (rememberedApp() ?? "claude"))!.label}`,
            run: () => openAsk(rememberedApp() ?? "claude", askPrompt({ id: pid, name: project.name }, q)),
          }]
        : [];
      return [
        ...ask,
        ...people.results[0].slice(0, 5).map((p) => {
          const pr = props(p.props);
          return {
            id: `person-${p.id}`,
            group: "People",
            icon: <Users />,
            label: String(pr.name || pr.email || p.id),
            hint: String(pr.email ?? (pr.name ? p.id : "")),
            run: () =>
              navigate(`/p/${pid}/people/person/${encodeURIComponent(p.id)}`),
          };
        }),
        ...boards.dashboards
          .filter((d) => d.name.toLowerCase().includes(s))
          .slice(0, 5)
          .map((d) => ({
            id: `d-${d.id}`,
            group: "Dashboards",
            icon: <LayoutGrid />,
            crumbs: ["Dashboards"],
            label: d.name,
            hint: d.description,
            run: () => navigate(`/p/${pid}/dashboards/${d.id}`),
          })),
        ...insights.insights
          .filter((i) => i.name.toLowerCase().includes(s))
          .slice(0, 5)
          .map((i) => ({
            id: `i-${i.id}`,
            group: "Saved insights",
            icon: <BarChart3 />,
            crumbs: ["Insights"],
            label: i.name,
            hint:
              i.kind === "funnels"
                ? "Funnel"
                : i.kind === "retention"
                  ? "Retention"
                  : "Trend",
            run: () =>
              navigate(
                `/p/${pid}/insights?${i.kind === "trends" ? "" : `kind=${i.kind}&`}insight=${i.id}`,
              ),
          })),
      ];
    },
    [project],
  );

  // links from emails open these, signed in or not
  const params = new URLSearchParams(loc.search);
  if (loc.path === "/reset" && params.get("token"))
    return <ResetPassword token={params.get("token")!} onDone={load} />;
  // development only: look at the sign-in screens while signed in
  if (import.meta.env.DEV && params.get("preview") === "signin") return <Login onDone={load} />;
  if (import.meta.env.DEV && params.get("preview") === "signup") return <Signup onDone={load} />;
  // development only: look at first-run setup without resetting the install
  if (import.meta.env.DEV && params.get("preview") === "connect")
    return (
      <Onboarding
        onDone={() => navigate("/")}
        resume={{ made: { projectId: 1, writeKey: "pk_live_preview_key_0000" }, step: "connect" }}
      />
    );
  // development only: one Kit illustration on white, to capture as an email image
  if (import.meta.env.DEV && params.get("preview") === "email-art")
    return <EmailArt art={params.get("art") as ArtKey} />;
  if (import.meta.env.DEV && params.get("preview") === "onboarding")
    return (
      <Onboarding
        onDone={() => navigate("/")}
        wizard={{ address: true, email: true }}
      />
    );
  // after the wizard moved the install to its new address: a one-time link signs the owner in here
  // a shared recording (SR-30): no sign-in
  if (loc.path.startsWith("/r/")) return <SharedReplay token={decodeURIComponent(loc.path.slice("/r/".length).replace(/\/$/, ""))} />
  // a shared, read-only Web page: no sign-in
  if (loc.path.startsWith("/share/"))
    return (
      <Shared token={decodeURIComponent(loc.path.slice("/share/".length))} />
    );
  // the QR code from "Connect a phone": signs this phone in once and asks for notifications
  if (loc.path === "/phone" && params.get("t"))
    return <Phone token={params.get("t")!} />;
  if (loc.path === "/setup/continue" && params.get("t"))
    return (
      <SetupContinue
        token={params.get("t")!}
        onDone={() => (history.replaceState(null, "", "/"), load())}
      />
    );
  if (loc.path === "/join" && params.get("token"))
    return <Join token={params.get("token")!} onDone={load} />;

  if (error)
    return (
      <div className="flex min-h-dvh items-center justify-center bg-raised">
        <EmptyState
          art="satellite"
          title="Cannot reach the server"
          body={`${error} If you run this server, check that it is started.`}
        >
          <Button onClick={() => (setError(null), load())}>Try again</Button>
        </EmptyState>
      </div>
    );
  if (!boot)
    return (
      <Loading size="screen" label="Getting things ready" />
    );
  // the developer's no-login check (PRD 34.5.4)
  if (loc.path.startsWith("/install/")) return <InstallCheck token={decodeURIComponent(loc.path.slice("/install/".length))} />;
  // the terms, privacy notice and DPA: public, signed in or not
  if (loc.path === "/legal" || loc.path.startsWith("/legal/"))
    return <LegalPage doc={loc.path.split("/")[2] ?? "terms"} info={boot.legal ?? { shared: false, operator: "", contact: "", region: "" }} />;
  if (boot.setup && boot.needsLink && !boot.linkOk) return <SetupLinkNeeded />;
  if (boot.setup === "organisation")
    return (
      <Onboarding
        wizard={boot.wizard}
        onDone={() => {
          try {
            localStorage.setItem("tour.pending", "1");
          } catch {
            /* no tour then */
          }
          load();
        }}
      />
    );
  if (boot.setup === "owner") return <ClaimOwner onDone={load} />;
  if (me === "out" && loc.path === "/signup") return <Signup onDone={load} />;
  if (me === "out") return <Login onDone={(() => (setSecond(null), load())) as () => void} />;
  if (second)
    return (
      <SecondStep
        code={second}
        onDone={() => (setSecond(null), load())}
        onSignedOut={() => (setSecond(null), setMe("out"))}
      />
    );
  if (me && loc.path === "/signup") queueMicrotask(() => navigate("/", true));
  if (!me)
    return (
      <Loading size="screen" label="Getting things ready" />
    );
  // an AI app asking to connect (PRD 41.6): signed in first, then the consent screen
  if (loc.path === "/oauth/approve") return <ConsentPage search={loc.search} />;
  if (loc.path === "/device") return <DevicePage search={loc.search} />;
  // adding Clearlook from Vercel (go-to-market PRD 8.1): signed in first, then link projects
  if (loc.path === "/integrations/vercel") return <VercelInstallPage search={loc.search} />;
  if (loc.path === "/integrations/vercel-logs") return <VercelInstallPage search={loc.search} logsOnly />;
  // a site plugin (WordPress) asking for its key (PRD 34.3)
  if (loc.path === "/connect/site") return <SiteConnectPage search={loc.search} />;
  // a Cloudflare collector's "Connect to Clearlook" (PRD screen 4): the site being set up, with
  // the collector's address and code filled in
  if (loc.path === "/connect/cloudflare") {
    const q = new URLSearchParams(loc.search);
    let pid = project?.id;
    try {
      const pending = Number(localStorage.getItem(PENDING_KEY));
      if (pending && projects?.some((p) => p.id === pending)) pid = pending;
    } catch {
      /* the current site */
    }
    queueMicrotask(() =>
      navigate(pid ? `/p/${pid}/connect?mode=cloudflare&step=3&url=${encodeURIComponent(q.get("url") ?? "")}&code=${encodeURIComponent(q.get("code") ?? "")}` : "/"),
    );
    return <Loading size="screen" label="Opening your site" />;
  }
  // taking a site another organisation is giving you (DD-9)
  if (loc.path.startsWith("/transfer/")) return <TransferPage token={loc.path.slice(10)} />;
  if (loc.path === "/connect-ai") {
    queueMicrotask(() => navigate(project ? `/p/${project.id}/settings?tab=ai` : "/"));
    return <Loading size="screen" label="Opening AI settings" />;
  }
  // a team with no website yet (a new sign-up): its owner adds the first one (PRD 34.5, screen 3)
  const owns = me.organisations.find((o) => o.role === "owner" || o.role === "admin");
  if (!project && owns && me.projects.length === 0)
    return (
      <FirstSite
        orgId={owns.id}
        onDone={(pid) => location.assign(`/p/${pid}/connect`)}
      />
    );
  if (!project)
    return (
      <Center>
        <EmptyState
          art="lock"
          title="No projects for you yet"
          body="Ask an admin of your organisation to give you access."
        />
      </Center>
    );

  // setting up a site is onboarding: full screen, no sidebar or top bar (pages/Connect.tsx)
  if (section === "connect") return <ConnectPage project={project} />;

  return (
    <div className="flex min-h-dvh bg-panel">
      <a
        href="#main"
        className="sr-only focus:not-sr-only focus:fixed focus:top-3 focus:left-3 focus:z-50 focus:rounded-sm focus:bg-raised focus:px-3 focus:py-2 focus:shadow-md"
      >
        Skip to content
      </a>
      <aside
        className={`sticky top-0 z-30 hidden h-dvh shrink-0 border-r border-line bg-[color-mix(in_oklab,var(--chrome)_50%,var(--panel))] transition-[width] duration-200 ease-[cubic-bezier(0.32,0.72,0,1)] md:block ${collapsed ? "w-16" : "w-[248px]"}`}
      >
        <Sidebar
          project={project}
          me={me}
          items={NAV}
          groups={GROUPS}
          section={section}
          collapsed={collapsed}
          onCollapse={setCollapsed}
          onSignedOut={() => setMe("out")}
        />
      </aside>
      <AnimatePresence>
        {drawer && (
          <>
            <motion.div
              key="scrim"
              className="fixed inset-0 z-40 bg-[oklch(0_0_0/0.28)] md:hidden"
              initial={{ opacity: 0 }}
              animate={{ opacity: 1 }}
              exit={{ opacity: 0 }}
              onClick={() => setDrawer(false)}
            />
            <motion.aside
              key="drawer"
              className="fixed inset-y-0 left-0 z-50 w-[280px] border-r border-line bg-[color-mix(in_oklab,var(--chrome)_50%,var(--panel))] shadow-xl md:hidden"
              initial={{ x: -288 }}
              animate={{
                x: 0,
                transition: { duration: 0.3, ease: [0.32, 0.72, 0, 1] },
              }}
              exit={{
                x: -288,
                transition: { duration: 0.2, ease: [0.32, 0.72, 0, 1] },
              }}
            >
              <Sidebar
                project={project}
                me={me}
                items={NAV}
                groups={GROUPS}
                section={section}
                collapsed={false}
                onCollapse={() => {}}
                onSignedOut={() => setMe("out")}
                onNavigate={() => setDrawer(false)}
              />
            </motion.aside>
          </>
        )}
      </AnimatePresence>
      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-16 shrink-0 items-center gap-2 border-b border-line px-3 sm:px-6">
          <button
            onClick={() => setDrawer(true)}
            aria-label="Open the menu"
            className="press flex size-9 items-center justify-center rounded-[10px] text-fg-2 hover-fine:bg-hover md:hidden"
          >
            <Menu className="size-5" strokeWidth={1.5} />
          </button>
          <button
            onClick={() => setCmd(true)}
            aria-label="Search and commands"
            className="press flex h-9 min-w-0 flex-1 items-center gap-2.5 rounded-[10px] pr-1.5 pl-2.5 text-left text-md text-fg-3 hover-fine:bg-hover sm:max-w-[360px]"
          >
            <Search className="size-[18px] shrink-0" strokeWidth={1.5} />
            <span className="flex-1 truncate">Search for anything</span>
            <span className="hidden gap-1 sm:flex">
              <Kbd>⌘</Kbd>
              <Kbd>K</Kbd>
            </span>
          </button>
          <div className="flex-1 max-sm:hidden" />
          <LivePill projectId={project.id} />
          <Segmented
            className="hidden sm:inline-flex"
            value={theme.appearance}
            onChange={(v) => theme.setAppearance(v as Appearance)}
            items={[
              {
                id: "light",
                label: <Sun className="size-3.5" aria-label="Light" />,
              },
              {
                id: "system",
                label: (
                  <Monitor className="size-3.5" aria-label="Match system" />
                ),
              },
              {
                id: "dark",
                label: <Moon className="size-3.5" aria-label="Dark" />,
              },
            ]}
          />
          {ASK_ON && <button
            onClick={() => (setAskTopic(null), setAskOpen((v) => !v))}
            aria-label="Ask about your data"
            aria-expanded={askOpen}
            title="Ask"
            className={`press flex size-9 items-center justify-center rounded-[10px] transition-colors duration-150 ${askOpen ? "bg-[var(--neutral-3)] text-fg-1" : "text-fg-2 hover-fine:bg-hover hover-fine:text-fg-1"}`}
          >
            <Sparkles className="size-[18px]" strokeWidth={1.5} />
          </button>}
        </header>
        <main id="main" className="flex-1">
          <UsageBanner orgId={project.orgId} projectId={project.id} />
          {waiting ? (
            <SetupCard project={project} page={section} />
          ) : (
            <>
          {(["insights", "dashboards", "people", "data"] as string[]).includes(section) && <SetupChecklist key={project.id} project={project} />}
          {section === "web" && <WebPage project={project} />}
        {section === 'replays' && <ReplaysPage project={project} />}
        {section === 'heatmaps' && <HeatmapsPage project={project} />}
          {section === "uptime" && <UptimePage project={project} />}
          {section === "security" && <SecurityPage project={project} />}
          {section === "alerts" && <AlertsPage project={project} />}
          {section === "errors" && <ErrorsPage project={project} />}
          {section === "logs" && <LogsPage project={project} />}
          {section === "links" && <LinksPage project={project} admin={me.user.admin} />}
          {section === "revenue" && <RevenuePage project={project} />}
          {section === "map" && <MapPage project={project} />}
          {section === "agents" && <AIAgentsPage project={project} />}
          {section === "search" && <SearchPage project={project} />}
          {section === "flags" && <FlagsPage project={project} />}
          {section === "insights" && <InsightsPage project={project} />}
          {section === "data" && <DataPage project={project} />}
          {section === "dashboards" && <DashboardsPage project={project} />}
          {section === "people" && <PeoplePage project={project} />}
            </>
          )}

          {section === "settings" && (
            <SettingsPage project={project} me={me} onChanged={load} />
          )}
          {section === "missing" && (
            <div className="pt-16">
              <EmptyState
                art="notfound"
                title="Nothing here"
                body="This page does not exist, or it moved."
              >
                <Button onClick={() => navigate(`/p/${project.id}/web`)}>
                  Go to Web
                </Button>
              </EmptyState>
            </div>
          )}
        </main>
      </div>
      <AskPanel open={ASK_ON && askOpen} onClose={() => setAskOpen(false)} project={{ id: project.id, name: project.name }} page={section} topic={askTopic} />
      <Tour
        open={tour.open}
        onClose={tour.close}
        onGo={(p) => navigate(`/p/${project.id}/${p}`)}
      />
      <CommandMenu
        open={cmd}
        onClose={() => setCmd(false)}
        commands={commands}
        search={find}
      />
    </div>
  );
}

function Center({ children }: { children: React.ReactNode }) {
  return (
    <div className="flex min-h-dvh items-center justify-center p-6">
      {children}
    </div>
  );
}

/** Development only: says slow mode is on, and turns it off */
export function SlowBadge() {
  const ms = devSlow()
  if (!ms) return null
  return (
    <div className="fixed bottom-3 left-1/2 z-[200] flex -translate-x-1/2 items-center gap-2 rounded-full bg-[var(--neutral-12)] py-1 pr-1 pl-3 text-sm text-[var(--neutral-1)] shadow-lg">
      <span className="size-1.5 rounded-full bg-[oklch(0.8_0.15_85)]" aria-hidden />
      Slow mode: every request waits {(ms / 1000).toLocaleString()} s
      <a href="?slow=0" className="rounded-full bg-[oklch(1_0_0/0.14)] px-2.5 py-0.5 hover-fine:bg-[oklch(1_0_0/0.22)]">
        Turn off
      </a>
    </div>
  )
}
