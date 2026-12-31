import { IntegrationsSettings } from './Integrations';
import { BusinessSettings } from './Business';
import { MoveSite } from './Transfer';
import { AuditLogSettings } from './AuditLog';
import { AIConnections } from "./AIApps";
import { Block, Card } from "../components/Block";
import { SharedCards } from "../components/sharecards/SharedCards";
import { motion } from "motion/react";
import { Loading } from '../components/Loading'
import { useEffect, useRef, useState } from "react";
import {
  ArrowRight,
  Upload,
  Building2,
  Download,
  KeyRound,
  Lock,
  LogOut,
  Mail,
  RefreshCw,
  Trash2,
  User,
  UserPlus,
  Users,
  Sparkles,
  Server,
  HardDrive,
  ShieldOff,
  Blocks,
  Briefcase,
  ScrollText,
  ShieldCheck,
  Image as ImageIcon,
} from "lucide-react";
import { StoreCopy } from "../components/StoreCopy";
import { Shields } from "../components/Shields";
import { PrivacyKit } from "../components/PrivacyKit";
import { PageHead, Panel, Setting, SettingsShell, type NavGroup } from "../components/SettingsKit";
import { ServerSettings } from "./ServerSettings";
import { Avatar, Button, buttonClass } from "@platform/ui/components/primitives";
import { Input, Switch } from "@platform/ui/components/controls";
import {
  ActionMenu,
  CheckBox,
  CopyButton,
  PillSelect,
} from "@platform/ui/components/product";
import {
  api,
  del,
  patch,
  useResource,
  put,
  ApiError,
  type Me,
  type Project,
} from "../lib/api";
import { setParams, useLocation } from "../lib/router";
import { DataTable } from "../components/DataTable";
import { create as createPasskey, passkeysPossible } from "../lib/passkey";
import { Callout, Dialog, Field, RadioCard } from "../components/Dialog";
import { EmptyState } from "../components/EmptyState";
import { ErrorNote, FormError } from "../components/ErrorNote";
import { refreshSetup, useSetup } from "../lib/setup";
import { navigate } from "../lib/router";

/* ─────────────────────────────────────────────────────────
 * SETTINGS (PRD 17.2, 17.3, 17.5)
 *   account   your name, your password, the places you are signed in
 *   members   who is in the organisation, their role there and on
 *             each project; invitations (emailed, or a link to copy)
 *   keys      personal and service keys: made in a dialog, shown
 *             once in a second one, revoked from the row's menu
 *   project   name, timezone, what members get by default, and the
 *             write keys (rotate with an overlap, or revoke)
 * Same page shape as People: title left, the switch right, one
 * centred column, the shared table, our dialogs.
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const;
const ago = (iso?: string | null) => {
  if (!iso) return "Never";
  const s = (Date.now() - Date.parse(iso)) / 1000;
  if (s < 60) return "Just now";
  if (s < 3600) return `${Math.floor(s / 60)} min ago`;
  if (s < 86400) return `${Math.floor(s / 3600)} h ago`;
  const d = Math.floor(s / 86400);
  return d === 1 ? "Yesterday" : `${d} days ago`;
};
const day = (iso?: string | null) =>
  iso
    ? new Intl.DateTimeFormat("en-GB", {
        day: "numeric",
        month: "short",
        year: "numeric",
      }).format(new Date(iso))
    : "";

export function SettingsPage({
  project,
  me,
  onChanged,
}: {
  project: Project;
  me: Me;
  onChanged: () => void;
}) {
  const { search } = useLocation();
  // owners and admins of this project's organisation (or the install's admin) read its audit log
  const runsOrg = me.user.admin || me.organisations.some((o) => o.id === project.orgId && (o.role === "owner" || o.role === "admin"));
  const t = new URLSearchParams(search).get("tab");
  const tab =
    t === "emails" || t === "members" || t === "keys" || t === "project" || t === "ai" || t === "copy" || t === "shields" || t === "privacy" || t === "integrations" || t === "business" || t === "cards" || (t === "audit" && runsOrg) || (t === "server" && me.user.admin) ? t : "account";
  const HEAD: Record<string, [string, string]> = {
    account: ["Account", "Your name and how you sign in."],
    emails: ["Emails", `What Clearlook emails you about ${project.name}.`],
    members: ["Members", "Who is in and what they can do."],
    project: ["Project", `Settings for ${project.name}.`],
    keys: ["API keys", "For the API, the CLI and scripts."],
    copy: ["Your copy", "Your data, in storage you own."],
    integrations: ["Integrations", "Everything this project connects to, in one place."],
    business: ["Business", "What the AI should know about this business."],
    audit: ["Audit log", "Who did what in this organisation."],
    shields: ["Excluded traffic", "Visits left out of every count."],
    privacy: ["Privacy", "An opt-out link and a privacy notice for your site."],
    cards: ["Shared cards", "Pictures of your numbers, made to post."],
    ai: ["AI", "Ask your analytics from AI apps."],
    server: ["Server", "Disk, sign-ups, backups and reports."],
  };
  const groups: NavGroup[] = [
    { label: "You", items: [{ id: "account", label: "Account", icon: <User /> }, { id: "emails", label: "Emails", icon: <Mail /> }] },
    {
      label: "Workspace",
      items: [
        { id: "members", label: "Members", icon: <Users /> },
        { id: "project", label: "Project", icon: <Building2 /> },
        { id: "keys", label: "API keys", icon: <KeyRound /> },
        ...(runsOrg ? [{ id: "audit", label: "Audit log", icon: <ScrollText /> }] : []),
      ],
    },
    {
      label: "Data and apps",
      items: [
        { id: "business", label: "Business", icon: <Briefcase /> },
        { id: "integrations", label: "Integrations", icon: <Blocks /> },
        { id: "shields", label: "Excluded traffic", icon: <ShieldOff /> },
        { id: "privacy", label: "Privacy", icon: <ShieldCheck /> },
        ...(project.role === "admin" ? [{ id: "cards", label: "Shared cards", icon: <ImageIcon /> }] : []),
        { id: "copy", label: "Your copy", icon: <HardDrive /> },
        { id: "ai", label: "AI", icon: <Sparkles /> },
      ],
    },
    ...(me.user.admin ? [{ label: "Install", items: [{ id: "server", label: "Server", icon: <Server /> }] }] : []),
  ];
  return (
    <SettingsShell groups={groups} active={tab} onPick={(v) => setParams({ tab: v === "account" ? null : v })}>
      <motion.div
        key={tab}
        className="flex flex-col gap-8"
        initial={{ opacity: 0, y: 6, filter: "blur(3px)" }}
        animate={{ opacity: 1, y: 0, filter: "blur(0px)" }}
        transition={{ duration: 0.3, ease: EASE }}
      >
        <PageHead title={HEAD[tab][0]}>{HEAD[tab][1]}</PageHead>
        {/* every panel sits 24px under the one before; this takes the first one's back */}
        <div className="-mt-6">
        {tab === "account" && <Account me={me} onChanged={onChanged} />}
        {tab === "emails" && <CheckupPrefs project={project} me={me} />}
        {tab === "server" && <ServerSettings />}
        {tab === "members" && <Members project={project} me={me} onChanged={onChanged} />}
        {tab === "keys" && <Keys project={project} me={me} />}
        {tab === "project" && <ProjectSettings project={project} onChanged={onChanged} />}
        {tab === "copy" && <StoreCopy project={project} />}
        {tab === "shields" && <Shields project={project} />}
        {tab === "privacy" && <PrivacyKit project={project} />}
        {tab === "integrations" && <IntegrationsSettings project={project} />}
        {tab === "business" && <BusinessSettings project={project} />}
        {tab === "cards" && <SharedCards project={project} onChanged={onChanged} />}
        {tab === "audit" && runsOrg && <AuditLogSettings orgId={project.orgId} tz={project.timezone} />}
        {tab === "ai" && (
          <>
            <AIConnections projectId={project.id} canEdit={project.role !== "viewer"} />
            {me.user.admin && <AISettings />}
          </>
        )}
        </div>
      </motion.div>
    </SettingsShell>
  );
}

/* ── the weekly check-up and big-news emails, per person and project (Databuddy PRD PI-6) ── */
function CheckupPrefs({ project, me }: { project: Project; me: Me }) {
  const r = useResource<{ weekly: boolean; big: boolean; tracking: boolean; email_ready: boolean }>(`/api/projects/${project.id}/checkup`);
  const set = async (k: "weekly" | "big" | "tracking", v: boolean) => {
    await put(`/api/projects/${project.id}/checkup`, { [k]: v });
    r.reload();
  };
  if (!r.data) return null;
  if (!r.data.email_ready)
    return (
      <div className="mt-6">
        <EmptyState size="inline" art="envelope" title="Email isn't set up yet" body={me.user.admin ? "Add a mail server under Install › Server, then choose what Clearlook sends you here." : "Ask whoever runs this Clearlook server to set up email."} />
      </div>
    );
  return (
    <Panel>
      <Setting title="Weekly check-up" help={`Mondays at 8:00 (${project.timezone}): what changed and why.`}>
        <Switch checked={r.data.weekly} onChange={(e) => set("weekly", e.target.checked)} aria-label="Weekly check-up" />
      </Setting>
      <Setting title="Something big" help="When an hour looks very unusual. At most two a day.">
        <Switch checked={r.data.big} onChange={(e) => set("big", e.target.checked)} aria-label="Something big" />
      </Setting>
      <Setting title="Tracking problems" help="When visits stop arriving, or are refused from an address. At most one a day.">
        <Switch checked={r.data.tracking} onChange={(e) => set("tracking", e.target.checked)} aria-label="Tracking problems" />
      </Setting>
    </Panel>
  );
}

function useAction<T>(fn: () => Promise<T>) {
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<ApiError | null>(null);
  const [ok, setOk] = useState(false);
  const run = async () => {
    setBusy(true);
    setErr(null);
    setOk(false);
    try {
      await fn();
      setOk(true);
    } catch (e) {
      setErr(e as ApiError);
    } finally {
      setBusy(false);
    }
  };
  return { busy, err, ok, run };
}

/* ── passkeys: sign in with Touch ID, Face ID, Windows Hello or a security key ── */

type PasskeyRow = { id: number; name: string; created_at: string; last_used_at: string };

export function Passkeys() {
  const r = useResource<{ passkeys: PasskeyRow[]; unavailable: string }>("/api/auth/passkeys");
  const add = useAction(async () => {
    const { options, ticket } = await api<{ options: { publicKey: unknown }; ticket: string }>("/api/auth/passkeys/options", {});
    const credential = await createPasskey(options);
    if (!credential) return;
    await api("/api/auth/passkeys", { ticket, credential, name: deviceName() });
    r.reload();
  });
  const [err, setErr] = useState<ApiError | null>(null);
  const possible = passkeysPossible() && !r.data?.unavailable;
  return (
    <Block
      title="Passkeys"
      help="Optional. Sign in with your fingerprint, face or screen lock instead of a code."
      action={
        possible && (
          <Button leading={<KeyRound />} onClick={add.run} disabled={add.busy}>
            {add.busy ? "Waiting for your device" : "Add a passkey"}
          </Button>
        )
      }
    >
      {r.data && !r.data.passkeys.length ? (
        <EmptyState
          size="inline"
          art="fingerprint"
          title="No passkeys yet"
          body={possible ? "Add one to sign in with your fingerprint, face or screen lock." : r.data.unavailable || "This browser cannot make passkeys."}
        />
      ) : (
        r.data && (
          <DataTable
            caption="Passkeys"
            rows={r.data.passkeys}
            rowKey={(p) => String(p.id)}
            columns={[
              { key: "n", label: "Passkey", width: "1.6fr", cell: (p) => <span className="flex items-center gap-2 text-fg-1"><KeyRound className="size-4 text-fg-3" />{p.name}</span> },
              { key: "c", label: "Added", cell: (p) => <span className="text-fg-3">{ago(p.created_at)}</span> },
              { key: "l", label: "Last used", cell: (p) => <span className="text-fg-3">{p.last_used_at ? ago(p.last_used_at) : "Not yet"}</span> },
              {
                key: "x",
                label: "",
                width: "88px",
                cell: (p) => (
                  <Button
                    size="sm"
                    onClick={async () => {
                      setErr(null);
                      try {
                        await del(`/api/auth/passkeys/${p.id}`);
                        r.reload();
                      } catch (e) {
                        setErr(e as ApiError);
                      }
                    }}
                  >
                    Remove
                  </Button>
                ),
              },
            ]}
          />
        )
      )}
      <FormError error={add.err || err} />
    </Block>
  );
}

/* ── an authenticator app: the second step after a password or an email code (security PRD 4.1) ── */

type MfaState = { totp: boolean; totp_since: string; passkeys: number; recovery_left: number; required: boolean; this_session: boolean };

export function AuthenticatorApp({ note = true }: { note?: boolean } = {}) {
  const r = useResource<MfaState>("/api/auth/mfa");
  const [setup, setSetup] = useState<{ secret: string; qr: string } | null>(null);
  const [codes, setCodes] = useState<string[] | null>(null);
  const [code, setCode] = useState("");
  const [asking, setAsking] = useState<"off" | "new" | null>(null);
  const start = useAction(async () => setSetup(await api<{ secret: string; qr: string }>("/api/auth/mfa/totp/start", {})));
  const confirm = useAction(async () => {
    const out = await api<{ recovery_codes: string[] }>("/api/auth/mfa/totp/confirm", { code });
    setSetup(null);
    setCode("");
    setCodes(out.recovery_codes);
    r.reload();
  });
  const ask = useAction(async () => {
    if (asking === "off") await api("/api/auth/mfa/totp/off", { code });
    else setCodes((await api<{ recovery_codes: string[] }>("/api/auth/mfa/recovery", { code })).recovery_codes);
    setAsking(null);
    setCode("");
    r.reload();
  });
  const m = r.data;
  const sixDigits = (v: string) => setCode(v.replace(/\D/g, "").slice(0, 6));
  const download = (list: string[]) => {
    const a = document.createElement("a");
    a.href = URL.createObjectURL(new Blob([`Clearlook recovery codes\nEach works once, if you lose your authenticator app.\n\n${list.join("\n")}\n`], { type: "text/plain" }));
    a.download = "clearlook-recovery-codes.txt";
    a.click();
    URL.revokeObjectURL(a.href);
  };
  return (
    <Block
      title="Authenticator app"
      help="Optional. Once it's set up, signing in asks for a 6-digit code from an app like 1Password, Google Authenticator or Authy."
      action={
        m && !m.totp && !setup && !codes ? (
          <Button leading={<Lock />} onClick={start.run} disabled={start.busy}>
            Set up
          </Button>
        ) : undefined
      }
    >
      {note && m?.required && !m.totp && !m.passkeys && (
        <Callout tone="info">You look after real data here, so your account needs a second step. Add a passkey or set up an authenticator app.</Callout>
      )}
      {codes ? (
        <Card>
          <div className="flex flex-col gap-3">
            <p className="text-md text-fg-1">Save these recovery codes</p>
            <p className="text-sm text-pretty text-fg-3">If you lose your phone, each one signs you in once. They won't be shown again.</p>
            <ul className="grid grid-cols-2 gap-x-6 gap-y-1.5 rounded-[10px] bg-[var(--neutral-2)] p-4 font-mono text-md text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-5)]">
              {codes.map((c) => (
                <li key={c}>{c}</li>
              ))}
            </ul>
            <div className="flex flex-wrap gap-2">
              <CopyButton text={codes.join("\n")} label="Copy" />
              <Button leading={<Download />} onClick={() => download(codes)}>
                Download
              </Button>
              <Button variant="primary" onClick={() => setCodes(null)}>
                I've saved them
              </Button>
            </div>
          </div>
        </Card>
      ) : setup ? (
        <Card>
          <form
            className="flex flex-col gap-4 sm:flex-row sm:items-start"
            onSubmit={(e) => {
              e.preventDefault();
              confirm.run();
            }}
          >
            <img src={setup.qr} alt="QR code for your authenticator app" className="size-[152px] shrink-0 rounded-[8px] bg-white p-2 shadow-[0_0_0_1px_var(--neutral-5)]" />
            <div className="flex min-w-0 flex-1 flex-col gap-3">
              <p className="text-md text-fg-1">Scan this with your authenticator app</p>
              <p className="text-sm text-pretty text-fg-3">
                Or type this key: <span className="font-mono break-all text-fg-1 select-all">{setup.secret.replace(/(.{4})/g, "$1 ").trim()}</span>
              </p>
              <Field label="Then type the 6-digit code it shows">
                <Input value={code} onChange={(e) => sixDigits(e.target.value)} inputMode="numeric" autoComplete="one-time-code" placeholder="123456" className="max-w-[180px] font-mono tracking-[0.2em] tabular-nums" autoFocus />
              </Field>
              <div className="flex gap-2">
                <Button type="submit" variant="primary" disabled={code.length !== 6 || confirm.busy}>
                  {confirm.busy ? "Checking" : "Turn on"}
                </Button>
                <Button onClick={() => (setSetup(null), setCode(""))}>Cancel</Button>
              </div>
              <FormError error={confirm.err} />
            </div>
          </form>
        </Card>
      ) : m?.totp ? (
        <Card>
          <div className="flex flex-col gap-3">
            <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
              <span className="flex items-center gap-2 text-md text-fg-1">
                <span className="size-1.5 rounded-full bg-positive" aria-hidden />
                On since {ago(m.totp_since)}
              </span>
              <span className="text-sm text-fg-3">{m.recovery_left} recovery codes left</span>
              <span className="ml-auto flex gap-2">
                <Button size="sm" onClick={() => (setAsking("new"), setCode(""))}>
                  New recovery codes
                </Button>
                <Button size="sm" onClick={() => (setAsking("off"), setCode(""))}>
                  Turn off
                </Button>
              </span>
            </div>
            {asking && (
              <form
                className="flex flex-wrap items-end gap-2"
                onSubmit={(e) => {
                  e.preventDefault();
                  ask.run();
                }}
              >
                <Field label={asking === "off" ? "Type a code from your app to turn it off" : "Type a code from your app"}>
                  <Input value={code} onChange={(e) => (asking === "off" ? setCode(e.target.value.slice(0, 14)) : sixDigits(e.target.value))} inputMode="numeric" autoComplete="one-time-code" placeholder="123456" className="max-w-[180px] font-mono tracking-[0.2em] tabular-nums" autoFocus />
                </Field>
                <Button type="submit" variant={asking === "off" ? "danger" : "primary"} disabled={code.length < 6 || ask.busy}>
                  {asking === "off" ? "Turn off" : "Make new codes"}
                </Button>
                <Button onClick={() => setAsking(null)}>Cancel</Button>
              </form>
            )}
            <FormError error={ask.err} />
          </div>
        </Card>
      ) : null}
      <FormError error={start.err} />
    </Block>
  );
}

/** a passkey's name: the device it was made on */
const deviceName = () => {
  const ua = navigator.userAgent;
  const os = /iPhone/.test(ua) ? "iPhone" : /iPad/.test(ua) ? "iPad" : /Mac OS X/.test(ua) ? "Mac" : /Android/.test(ua) ? "Android" : /Windows/.test(ua) ? "Windows" : "This device";
  return os;
};

/* ── your account ────────────────────────────────────── */

type Session = {
  id: string;
  ip: string;
  user_agent: string;
  method: string;
  last_seen_at: string;
  created_at: string;
  current: boolean;
};
const device = (ua: string) => {
  const b = /Edg\//.test(ua)
    ? "Edge"
    : /Chrome\//.test(ua)
      ? "Chrome"
      : /Firefox\//.test(ua)
        ? "Firefox"
        : /Safari\//.test(ua)
          ? "Safari"
          : /curl\//.test(ua)
            ? "curl"
            : "A browser";
  const o = /Mac OS X/.test(ua)
    ? "macOS"
    : /Windows/.test(ua)
      ? "Windows"
      : /Android/.test(ua)
        ? "Android"
        : /iPhone|iPad/.test(ua)
          ? "iOS"
          : /Linux/.test(ua)
            ? "Linux"
            : "";
  return o ? `${b} on ${o}` : b;
};

function Account({ me, onChanged }: { me: Me; onChanged: () => void }) {
  const [name, setName] = useState(me.user.name ?? "");
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const sessions = useResource<{ sessions: Session[] }>("/api/auth/sessions");
  const saveName = useAction(async () => {
    await patch("/api/auth/me", { name });
    onChanged();
  });
  const savePw = useAction(async () => {
    await patch("/api/auth/me", { password: next, current });
    setCurrent("");
    setNext("");
    sessions.reload();
  });
  return (
    <div>
      <Block title="Profile" help="How your team sees you.">
        <Card>
          <div className="flex items-center gap-4">
            <Avatar name={me.user.name || me.user.email} size="xl" />
            <div className="min-w-0">
              <div className="truncate text-md text-fg-1">
                {me.user.name || "No name yet"}
              </div>
              <div className="truncate text-sm text-fg-3">{me.user.email}</div>
            </div>
          </div>
          <form
            className="mt-5 flex flex-wrap items-end gap-3"
            onSubmit={(e) => (e.preventDefault(), saveName.run())}
          >
            <div className="min-w-[240px] flex-1">
              <Field label="Name">
                <Input
                  inputSize="lg"
                  leading={<User />}
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                />
              </Field>
            </div>
            <Button
              type="submit"
              size="lg"
              disabled={saveName.busy || name === (me.user.name ?? "")}
            >
              {saveName.ok && name === (me.user.name ?? "") ? "Saved" : "Save"}
            </Button>
          </form>
          {saveName.err && <ErrorNote error={saveName.err} />}
        </Card>
      </Block>

      {me.user.hasPassword && (
        <Block title="Password" help="At least 12 characters.">
          <Card>
            <form
              className="grid gap-4 sm:grid-cols-2"
              onSubmit={(e) => (e.preventDefault(), savePw.run())}
            >
              <Field label="Current password">
                <Input
                  inputSize="lg"
                  type="password"
                  autoComplete="current-password"
                  leading={<Lock />}
                  value={current}
                  onChange={(e) => setCurrent(e.target.value)}
                />
              </Field>
              <Field label="New password">
                <Input
                  inputSize="lg"
                  type="password"
                  autoComplete="new-password"
                  leading={<Lock />}
                  value={next}
                  onChange={(e) => setNext(e.target.value)}
                />
              </Field>
              <div className="flex items-center gap-3 sm:col-span-2">
                <Button
                  type="submit"
                  variant="primary"
                  disabled={!current || next.length < 12 || savePw.busy}
                >
                  {savePw.busy ? "Saving" : "Change password"}
                </Button>
                {savePw.ok && (
                  <span className="text-sm text-positive-text">
                    Changed. Your other sessions are signed out.
                  </span>
                )}
              </div>
            </form>
            <FormError error={savePw.err} />
          </Card>
        </Block>
      )}

      <Passkeys />

      <AuthenticatorApp />

      <Block
        title="Where you are signed in"
        help="Sign out anywhere you don't recognise."
      >
        {sessions.data && (
          <DataTable
            caption="Sessions"
            rows={sessions.data.sessions}
            rowKey={(s) => s.id}
            columns={[
              {
                key: "d",
                label: "Device",
                width: "1.6fr",
                cell: (s) => (
                  <span className="flex items-center gap-2 text-fg-1">
                    {device(s.user_agent)}
                    {s.current && (
                      <span className="rounded-[5px] bg-accent-soft px-1.5 text-xs leading-5 text-accent-text">
                        This one
                      </span>
                    )}
                  </span>
                ),
              },
              {
                key: "i",
                label: "Address",
                cell: (s) => (
                  <span className="font-mono text-base text-fg-3">{s.ip}</span>
                ),
              },
              {
                key: "m",
                label: "Signed in with",
                cell: (s) => (
                  <span className="text-fg-3">
                    {s.method === "sso"
                      ? "SSO"
                      : s.method === "passkey"
                        ? "Passkey"
                        : s.method === "break_glass"
                          ? "Break-glass password"
                          : "Password"}
                  </span>
                ),
              },
              {
                key: "l",
                label: "Last active",
                cell: (s) => (
                  <span className="text-fg-3">{ago(s.last_seen_at)}</span>
                ),
              },
              {
                key: "x",
                label: "",
                width: "48px",
                cell: (s) =>
                  s.current ? null : (
                    <ActionMenu
                      label="Session actions"
                      actions={[
                        {
                          id: "out",
                          label: "Sign out this session",
                          icon: <LogOut />,
                          danger: true,
                          run: async () => (
                            await del(`/api/auth/sessions/${s.id}`),
                            sessions.reload()
                          ),
                        },
                      ]}
                    />
                  ),
              },
            ]}
          />
        )}
      </Block>

      <DeleteAccount me={me} />
    </div>
  );
}

/* ── delete your account: teams you alone belong to go with it (internal/admin/close.go) ── */

type CloseTeam = { id: number; name: string; outcome: "delete" | "leave" | "blocked"; sites: number; others: number };

function DeleteAccount({ me }: { me: Me }) {
  const [open, setOpen] = useState(false);
  const [email, setEmail] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<ApiError | null>(null);
  const info = useResource<{ teams: CloseTeam[]; fresh: boolean; operator: boolean }>(open ? "/api/auth/me/close" : null);
  const d = info.data;
  const blocked = d?.teams.filter((t) => t.outcome === "blocked") ?? [];
  const matches = email.trim().toLowerCase() === me.user.email.toLowerCase();
  const ready = !!d && d.fresh && !d.operator && blocked.length === 0 && matches;
  const close = () => (setOpen(false), setEmail(""), setErr(null));
  const go = async () => {
    setBusy(true);
    setErr(null);
    try {
      await api("/api/auth/me/close", { email });
      location.assign("/");
    } catch (e) {
      setErr(e as ApiError);
      setBusy(false);
    }
  };
  const signInAgain = async () => {
    await api("/api/auth/logout", {}).catch(() => {});
    location.reload();
  };
  const what = (t: CloseTeam) =>
    t.outcome === "delete"
      ? `Deleted, with ${t.sites === 1 ? "its site" : `its ${t.sites} sites`} and all their data`
      : t.outcome === "leave"
        ? "You leave it. It stays for the others"
        : "Make someone else an owner first";
  return (
    <Block
      title="Delete account"
      help="Your account goes, and so does any team where you are the only member."
      action={
        <Button variant="danger" leading={<Trash2 />} onClick={() => setOpen(true)}>
          Delete account
        </Button>
      }
    >
      <Dialog
        open={open}
        title="Delete your account"
        tone="danger"
        note="This can't be undone. Data leaves the live service within 30 days and backups within a further 30."
        onClose={close}
        footer={
          <>
            <Button onClick={close}>Cancel</Button>
            {d && !d.fresh && !d.operator ? (
              <Button variant="primary" data-autofocus onClick={signInAgain}>
                Sign in again
              </Button>
            ) : (
              <Button variant="danger" disabled={!ready || busy} onClick={go}>
                {busy ? "Deleting" : "Delete account"}
              </Button>
            )}
          </>
        }
      >
        {!d ? (
          <Loading />
        ) : (
          <>
            {!d.operator && d.teams.length > 0 && (
              <ul className="divide-y divide-[var(--line)] rounded-[10px] shadow-[inset_0_0_0_1px_var(--line)]">
                {d.teams.map((t) => (
                  <li key={t.id} className="flex items-baseline justify-between gap-4 px-3.5 py-2.5">
                    <span className="min-w-0 truncate text-md text-fg-1">{t.name}</span>
                    <span className={`shrink-0 text-sm ${t.outcome === "blocked" ? "text-danger-text" : "text-fg-3"}`}>{what(t)}</span>
                  </li>
                ))}
              </ul>
            )}
            {d.operator ? (
              <Callout tone="danger">You run this server, so your account can't be deleted here.</Callout>
            ) : !d.fresh ? (
              <Callout>For your safety, sign in again first. Then you have 15 minutes to delete your account.</Callout>
            ) : blocked.length > 0 ? (
              <Callout tone="danger">
                Make someone else an owner of {blocked.map((t) => t.name).join(", ")} in Members, or remove its other members.
              </Callout>
            ) : (
              <div className="mt-4">
                <Field label={`Type ${me.user.email} to confirm`}>
                  <Input inputSize="lg" type="email" autoComplete="off" leading={<Mail />} value={email} onChange={(e) => setEmail(e.target.value)} />
                </Field>
              </div>
            )}
            <FormError error={err} />
          </>
        )}
      </Dialog>
    </Block>
  );
}

/* ── members ─────────────────────────────────────────── */

type Member = {
  id: number;
  email: string;
  name: string | null;
  role: "owner" | "admin" | "member";
  last_login_at: string | null;
  login: string;
  /** how they signed in most recently: password, passkey, sso or phone; "" before any sign in */
  last_method?: string;
  passkey?: boolean;
  projects: Record<string, string>;
};

const METHOD: Record<string, string> = { password: "Password", passkey: "Passkey", sso: "SSO", phone: "Phone" };
/** the way a member signs in: the one they used last, else a passkey when they have one */
const signsInWith = (m: Member) =>
  METHOD[m.last_method ?? ""] ?? (m.passkey ? "Passkey" : m.login === "password and SSO" ? "Password and SSO" : METHOD[m.login] ?? m.login);
type Invite = {
  id: string;
  email: string;
  org_role: string;
  project_roles: Record<string, string>;
  expires_at: string;
};
type MembersData = {
  you: "owner" | "admin" | "member";
  members: Member[];
  invites: Invite[];
  projects: { id: number; name: string; defaultRole: string }[];
};
const ROLE_LABEL = { owner: "Owner", admin: "Admin", member: "Member" };
const ORG_ROLE_OPTIONS = [
  { id: "member", label: "Member", hint: "Projects they are given" },
  { id: "admin", label: "Admin", hint: "Members, projects, keys" },
  { id: "owner", label: "Owner", hint: "Everything" },
];
const PROJECT_ROLE_OPTIONS = [
  { id: "default", label: "Project default" },
  { id: "viewer", label: "Viewer", hint: "Reads" },
  { id: "editor", label: "Editor", hint: "Makes insights and dashboards" },
  { id: "admin", label: "Admin", hint: "Settings and keys" },
];

function RenameTeam({ open, project, onClose, onDone }: { open: boolean; project: Project; onClose: () => void; onDone: () => void }) {
  const [name, setName] = useState(project.org);
  const [err, setErr] = useState<ApiError | null>(null);
  useEffect(() => {
    if (open) (setName(project.org), setErr(null));
  }, [open, project.org]);
  const save = async () => {
    try {
      await patch(`/api/orgs/${project.orgId}`, { name });
      onDone();
    } catch (e) {
      setErr(e as ApiError);
    }
  };
  return (
    <Dialog
      open={open}
      title="Rename team"
      help="Your sites and people belong to it."
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>Cancel</Button>
          <Button variant="primary" disabled={!name.trim() || name === project.org} onClick={save}>Save</Button>
        </>
      }
    >
      <form onSubmit={(e) => (e.preventDefault(), name.trim() && save())}>
        <Field label="Team name">
          <Input inputSize="lg" value={name} onChange={(e) => setName(e.target.value)} autoComplete="off" />
        </Field>
        <FormError error={err} />
      </form>
    </Dialog>
  );
}

function Members({ project, me, onChanged }: { project: Project; me: Me; onChanged: () => void }) {
  const r = useResource<MembersData>(`/api/orgs/${project.orgId}/members`);
  const [renaming, setRenaming] = useState(false);
  const [inviting, setInviting] = useState(false);
  const [access, setAccess] = useState<Member | null>(null);
  const [removing, setRemoving] = useState<Member | null>(null);
  const [err, setErr] = useState<ApiError | null>(null);
  const d = r.data;
  const admin = d?.you === "owner" || d?.you === "admin";
  const setRole = async (m: Member, role: string) => {
    setErr(null);
    try {
      await patch(`/api/orgs/${project.orgId}/members/${m.id}`, { role });
      r.reload();
    } catch (e) {
      setErr(e as ApiError);
    }
  };
  const projectSummary = (m: Member) => {
    if (m.role !== "member") return "Every project, as admin";
    const set = Object.entries(m.projects);
    if (!set.length) return "Project defaults";
    return set
      .map(
        ([pid, role]) =>
          `${d?.projects.find((p) => p.id === Number(pid))?.name ?? pid}: ${role}`,
      )
      .join(", ");
  };
  return (
    <div>
      <RenameTeam open={renaming} project={project} onClose={() => setRenaming(false)} onDone={() => (setRenaming(false), onChanged())} />
      <Block
        title={`Team: ${project.org}`}
        help="Admins see every site; members see theirs."
        action={
          admin && (
            <span className="flex gap-2">
              <Button onClick={() => setRenaming(true)}>Rename team</Button>
              <Button
                variant="primary"
                leading={<UserPlus />}
                onClick={() => setInviting(true)}
              >
                Invite people
              </Button>
            </span>
          )
        }
      >
        {r.error && <ErrorNote error={r.error} />}
        <FormError error={err} />
        {d && (
          <DataTable
            caption="Members"
            maxHeight={100_000}
            rows={d.members}
            rowKey={(m) => String(m.id)}
            columns={[
              {
                key: "p",
                label: "Person",
                width: "2fr",
                cell: (m) => (
                  <span className="flex min-w-0 items-center gap-2.5">
                    <Avatar name={m.name || m.email} size="md" />
                    <span className="truncate text-fg-1">
                      {m.name || m.email}
                    </span>
                    {m.name && (
                      <span className="min-w-0 truncate text-fg-4">
                        {m.email}
                      </span>
                    )}
                    {m.id === me.user.id && (
                      <span className="shrink-0 rounded-[5px] bg-[var(--neutral-3)] px-1.5 text-xs leading-5 text-fg-3">
                        You
                      </span>
                    )}
                  </span>
                ),
              },
              {
                key: "r",
                label: "Role",
                cell: (m) =>
                  admin &&
                  m.id !== me.user.id &&
                  (m.role !== "owner" || d.you === "owner") ? (
                    <PillSelect
                      size="sm"
                      label={`Role for ${m.email}`}
                      value={m.role}
                      onChange={(v) => setRole(m, v)}
                      options={ORG_ROLE_OPTIONS.filter(
                        (o) => o.id !== "owner" || d.you === "owner",
                      )}
                    />
                  ) : (
                    <span className="text-fg-2">{ROLE_LABEL[m.role]}</span>
                  ),
              },
              {
                key: "a",
                label: "Projects",
                width: "1.4fr",
                cell: (m) => (
                  <span className="text-fg-3">{projectSummary(m)}</span>
                ),
              },
              {
                key: "l",
                label: "Signs in with",
                cell: (m) => (
                  <span className="text-fg-3">{signsInWith(m)}</span>
                ),
              },
              {
                key: "t",
                label: "Last active",
                cell: (m) => (
                  <span className="text-fg-3">{ago(m.last_login_at)}</span>
                ),
              },
              {
                key: "x",
                label: "",
                width: "48px",
                cell: (m) =>
                  admin && m.id !== me.user.id ? (
                    <ActionMenu
                      label={`Actions for ${m.email}`}
                      actions={[
                        ...(m.role === "member"
                          ? [
                              {
                                id: "access",
                                label: "Project access",
                                icon: <Building2 />,
                                run: () => setAccess(m),
                              },
                            ]
                          : []),
                        {
                          id: "remove",
                          label: "Remove from organisation",
                          icon: <Trash2 />,
                          danger: true,
                          run: () => setRemoving(m),
                        },
                      ]}
                    />
                  ) : null,
              },
            ]}
          />
        )}
      </Block>

      {d && admin && d.invites.length > 0 && (
        <Block title="Waiting to join" help="Invitations last 7 days.">
          <DataTable
            caption="Invitations"
            rows={d.invites}
            rowKey={(i) => i.id}
            columns={[
              {
                key: "e",
                label: "Email",
                width: "2fr",
                cell: (i) => <span className="text-fg-1">{i.email}</span>,
              },
              {
                key: "r",
                label: "Role",
                cell: (i) => (
                  <span className="text-fg-3">
                    {ROLE_LABEL[i.org_role as keyof typeof ROLE_LABEL] ??
                      i.org_role}
                  </span>
                ),
              },
              {
                key: "x",
                label: "Ends",
                cell: (i) => (
                  <span className="text-fg-3">{day(i.expires_at)}</span>
                ),
              },
              {
                key: "m",
                label: "",
                width: "48px",
                cell: (i) => (
                  <ActionMenu
                    label={`Actions for the invitation to ${i.email}`}
                    actions={[
                      {
                        id: "cancel",
                        label: "Cancel invitation",
                        icon: <Trash2 />,
                        danger: true,
                        run: async () => (
                          await del(
                            `/api/orgs/${project.orgId}/invites/${i.id}`,
                          ),
                          r.reload()
                        ),
                      },
                    ]}
                  />
                ),
              },
            ]}
          />
        </Block>
      )}

      {d && admin && (
        <SingleSignOn orgId={project.orgId} owner={d.you === "owner"} />
      )}

      {d && (
        <InviteDialog
          open={inviting}
          org={project.org}
          orgId={project.orgId}
          you={d.you}
          projects={d.projects}
          onClose={() => setInviting(false)}
          onDone={() => r.reload()}
        />
      )}
      {d && access && (
        <AccessDialog
          member={access}
          orgId={project.orgId}
          projects={d.projects}
          onClose={() => setAccess(null)}
          onDone={() => (setAccess(null), r.reload())}
        />
      )}
      <Dialog
        open={!!removing}
        title="Remove from organisation"
        tone="danger"
        note="They lose access right away."
        onClose={() => setRemoving(null)}
        footer={
          <>
            <Button onClick={() => setRemoving(null)}>Cancel</Button>
            <Button
              variant="danger"
              data-autofocus
              onClick={async () => {
                try {
                  await del(
                    `/api/orgs/${project.orgId}/members/${removing!.id}`,
                  );
                  r.reload();
                } catch (e) {
                  setErr(e as ApiError);
                }
                setRemoving(null);
              }}
            >
              Remove
            </Button>
          </>
        }
      >
        <p className="text-md text-fg-2">
          Remove{" "}
          <span className="font-medium text-fg-1">
            {removing?.name || removing?.email}
          </span>{" "}
          from {project.org}?
        </p>
      </Dialog>
      {admin && <ExportTeam orgId={project.orgId} />}
    </div>
  );
}

/* ── export everything (PRD 34.4.5, RP-30): one zip, made in the background, kept 7 days ── */

type TeamExport = { id: string; status: "running" | "done" | "failed"; bytes: number; error: string; created_at: string; by: string };

function ExportTeam({ orgId }: { orgId: number }) {
  const r = useResource<{ exports: TeamExport[] }>(`/api/orgs/${orgId}/exports`);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<ApiError | null>(null);
  const list = r.data?.exports ?? [];
  const running = list.some((x) => x.status === "running");
  useEffect(() => {
    if (!running) return;
    const t = setInterval(() => r.reload(), 2000);
    return () => clearInterval(t);
  }, [running, r]);
  const start = async () => {
    setBusy(true);
    setErr(null);
    try {
      await api(`/api/orgs/${orgId}/exports`, {});
      r.reload();
    } catch (e) {
      setErr(e as ApiError);
    } finally {
      setBusy(false);
    }
  };
  const size = (b: number) => (b > 1 << 30 ? `${(b / (1 << 30)).toFixed(1)} GB` : b > 1 << 20 ? `${(b / (1 << 20)).toFixed(1)} MB` : `${Math.max(1, Math.round(b / 1024))} KB`);
  const when = (iso: string) => new Date(iso).toLocaleString("en-GB", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
  return (
    <Block
      title="Export everything"
      help="One zip of all your data, kept 7 days."
      action={
        <Button leading={<Download />} onClick={start} disabled={busy || running}>
          {running ? "Making the export" : busy ? "Starting" : "Export my data"}
        </Button>
      }
    >
      <FormError error={err} />
      {list.length > 0 && (
        <DataTable
          caption="Exports"
          rows={list}
          rowKey={(x) => x.id}
          columns={[
            { key: "w", label: "Made", width: "1.4fr", cell: (x) => <span className="tabular text-fg-1">{when(x.created_at)}{x.by && <span className="text-fg-3"> · {x.by}</span>}</span> },
            {
              key: "s",
              label: "Status",
              width: "1fr",
              cell: (x) =>
                x.status === "running" ? <span className="text-fg-2">Making it</span> : x.status === "failed" ? <span className="text-danger-text">{x.error || "Failed"}</span> : <span className="tabular text-fg-3">{size(x.bytes)}</span>,
            },
            {
              key: "d",
              label: "",
              width: "128px",
              cell: (x) =>
                x.status === "done" && (
                  <span className="flex justify-end">
                    <a href={`/api/orgs/${orgId}/exports/${x.id}/download`} className={buttonClass({ size: 'sm', leading: true })}>
                      <Download /> Download
                    </a>
                  </span>
                ),
            },
          ]}
        />
      )}
    </Block>
  );
}

function InviteDialog({
  open,
  org,
  orgId,
  you,
  projects,
  onClose,
  onDone,
}: {
  open: boolean;
  org: string;
  orgId: number;
  you: string;
  projects: { id: number; name: string; defaultRole: string }[];
  onClose: () => void;
  onDone: () => void;
}) {
  const [email, setEmail] = useState("");
  const [role, setRole] = useState("member");
  const [roles, setRoles] = useState<Record<number, string>>({});
  const [sent, setSent] = useState<{ link: string; emailed: boolean } | null>(
    null,
  );
  const [err, setErr] = useState<ApiError | null>(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (open)
      (setEmail(""),
        setRole("member"),
        setRoles({}),
        setSent(null),
        setErr(null));
  }, [open]);
  const send = async () => {
    setBusy(true);
    setErr(null);
    try {
      const pr = Object.fromEntries(
        Object.entries(roles).filter(([, v]) => v !== "default"),
      );
      const r = await api<{ link: string; emailed: boolean }>(
        `/api/orgs/${orgId}/invites`,
        { email, role, project_roles: pr },
      );
      setSent(r);
      onDone();
    } catch (e) {
      setErr(e as ApiError);
    } finally {
      setBusy(false);
    }
  };
  if (sent)
    return (
      <Dialog
        open={open}
        title="Invitation ready"
        help={
          sent.emailed
            ? `We emailed ${email}. You can also send them this link.`
            : `Email is not set up on this server, so send ${email} this link yourself.`
        }
        onClose={onClose}
        footer={
          <Button variant="primary" onClick={onClose}>
            Done
          </Button>
        }
      >
        <div className="rounded-[8px] bg-[var(--neutral-2)] px-3 py-2.5 font-mono text-sm break-all text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-5)]">
          {sent.link}
        </div>
        <div className="mt-3">
          <CopyButton text={sent.link} label="Copy link" />
        </div>
        <Callout>The link works for 7 days and only once.</Callout>
      </Dialog>
    );
  return (
    <Dialog
      open={open}
      title={`Invite to ${org}`}
      help="They get a link to join."
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button
            variant="primary"
            leading={<Mail />}
            disabled={!email || busy}
            onClick={send}
          >
            {busy ? "Inviting" : "Send invitation"}
          </Button>
        </>
      }
    >
      <form
        className="flex flex-col gap-5"
        onSubmit={(e) => (e.preventDefault(), email && send())}
      >
        <Field label="Email">
          <Input
            inputSize="lg"
            type="email"
            leading={<Mail />}
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            placeholder="ada@company.com"
          />
        </Field>
        <div className="flex flex-col">
          <span className="text-md font-medium text-fg-1">
            Organisation role
          </span>
          <span className="mt-0.5 text-sm text-fg-3">
            Admins and owners see every project.
          </span>
          <div className="mt-2">
            <PillSelect
              variant="field"
              label="Organisation role"
              value={role}
              onChange={setRole}
              options={ORG_ROLE_OPTIONS.filter(
                (o) => o.id !== "owner" || you === "owner",
              )}
            />
          </div>
        </div>
        {role === "member" && (
          <div className="flex flex-col">
            <span className="text-md font-medium text-fg-1">Projects</span>
            <span className="mt-0.5 text-sm text-fg-3">
              Leave a project on its default to give them whatever members get
              there.
            </span>
            <div className="mt-2 flex flex-col gap-2">
              {projects.map((p) => (
                <div
                  key={p.id}
                  className="flex items-center justify-between gap-3 rounded-[8px] px-3 py-2 shadow-[inset_0_0_0_1px_var(--neutral-6)]"
                >
                  <span className="min-w-0 truncate text-md text-fg-1">
                    {p.name}
                  </span>
                  <PillSelect
                    size="sm"
                    align="end"
                    label={`Role on ${p.name}`}
                    value={roles[p.id] ?? "default"}
                    onChange={(v) => setRoles({ ...roles, [p.id]: v })}
                    options={PROJECT_ROLE_OPTIONS.map((o) =>
                      o.id === "default"
                        ? { ...o, label: `Default (${p.defaultRole})` }
                        : o,
                    )}
                  />
                </div>
              ))}
            </div>
          </div>
        )}
        <FormError error={err} />
      </form>
    </Dialog>
  );
}

function AccessDialog({
  member,
  orgId,
  projects,
  onClose,
  onDone,
}: {
  member: Member;
  orgId: number;
  projects: { id: number; name: string; defaultRole: string }[];
  onClose: () => void;
  onDone: () => void;
}) {
  const [roles, setRoles] = useState<Record<number, string>>(() =>
    Object.fromEntries(
      projects.map((p) => [p.id, member.projects[p.id] ?? "default"]),
    ),
  );
  const [busy, setBusy] = useState(false);
  return (
    <Dialog
      open
      title="Project access"
      help={`What ${member.name || member.email} can do on each project.`}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button
            variant="primary"
            disabled={busy}
            onClick={async () => {
              setBusy(true);
              await patch(`/api/orgs/${orgId}/members/${member.id}`, {
                project_roles: Object.fromEntries(
                  Object.entries(roles).map(([k, v]) => [
                    k,
                    v === "default" ? null : v,
                  ]),
                ),
              });
              setBusy(false);
              onDone();
            }}
          >
            Save
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-2">
        {projects.map((p) => (
          <div
            key={p.id}
            className="flex items-center justify-between gap-3 rounded-[8px] px-3 py-2 shadow-[inset_0_0_0_1px_var(--neutral-6)]"
          >
            <span className="min-w-0 truncate text-md text-fg-1">{p.name}</span>
            <PillSelect
              size="sm"
              align="end"
              label={`Role on ${p.name}`}
              value={roles[p.id]}
              onChange={(v) => setRoles({ ...roles, [p.id]: v })}
              options={PROJECT_ROLE_OPTIONS.map((o) =>
                o.id === "default"
                  ? { ...o, label: `Default (${p.defaultRole})` }
                  : o,
              )}
            />
          </div>
        ))}
      </div>
    </Dialog>
  );
}

/* ── API keys ────────────────────────────────────────── */

type Key = {
  id: number;
  kind: "personal" | "service";
  name: string;
  prefix: string;
  scopes: string[];
  project_ids: number[] | null;
  organisation_id: string | null;
  expires_at: string | null;
  last_used_at: string | null;
  created_at: string;
  creator: string | null;
  creator_email: string | null;
};
const SCOPE_TEXT: Record<string, string> = {
  "events:write": "Send events",
  "query:read": "Ask questions (query)",
  "query:sql": "Run SQL (AI apps)",
  "insights:read": "Read insights",
  "insights:write": "Make and change insights",
  "dashboards:read": "Read dashboards",
  "dashboards:write": "Make and change dashboards",
  "users:read": "Read people",
  "users:delete": "Erase people",
  "exports:read": "Download exports",
  "exports:write": "Start exports",
  "imports:write": "Run importers",
  "releases:write": "Record releases (for CI)",
  "audit:read": "Read the audit log",
  "members:write": "Manage members",
  "settings:write": "Change settings",
};
const READ = ["query:read", "insights:read", "dashboards:read", "users:read"];

function Keys({ project, me }: { project: Project; me: Me }) {
  const r = useResource<{ keys: Key[]; scopes: string[] }>("/api/keys");
  const [making, setMaking] = useState(false);
  const [made, setMade] = useState<string | null>(null);
  const [revoking, setRevoking] = useState<Key | null>(null);
  const orgAdmin = me.organisations.some(
    (o) => o.id === project.orgId && (o.role === "owner" || o.role === "admin"),
  );
  const canMake = project.role !== "viewer";
  const names = new Map(me.projects.map((p) => [p.id, p.name]));
  const table = (rows: Key[], caption: string) => (
    <DataTable
      caption={caption}
      maxHeight={100_000}
      rows={rows}
      rowKey={(k) => String(k.id)}
      columns={[
        {
          key: "n",
          label: "Name",
          width: "1.4fr",
          cell: (k) => <span className="text-fg-1">{k.name}</span>,
        },
        {
          key: "p",
          label: "Key",
          cell: (k) => (
            <span className="font-mono text-base text-fg-3">{k.prefix}…</span>
          ),
        },
        {
          key: "s",
          label: "Can",
          width: "1.6fr",
          cell: (k) => (
            <span className="text-fg-3">
              {k.scopes.length > 2
                ? `${SCOPE_TEXT[k.scopes[0]] ?? k.scopes[0]} and ${k.scopes.length - 1} more`
                : k.scopes.map((s) => SCOPE_TEXT[s] ?? s).join(", ")}
            </span>
          ),
        },
        {
          key: "w",
          label: "Projects",
          cell: (k) => (
            <span className="text-fg-3">
              {k.project_ids
                ? k.project_ids.map((p) => names.get(p) ?? p).join(", ")
                : "All yours"}
            </span>
          ),
        },
        {
          key: "u",
          label: "Last used",
          cell: (k) => <span className="text-fg-3">{ago(k.last_used_at)}</span>,
        },
        {
          key: "x",
          label: "",
          width: "48px",
          cell: (k) => (
            <ActionMenu
              label={`Actions for ${k.name}`}
              actions={[
                {
                  id: "revoke",
                  label: "Revoke key",
                  icon: <Trash2 />,
                  danger: true,
                  run: () => setRevoking(k),
                },
              ]}
            />
          ),
        },
      ]}
    />
  );
  const personal = r.data?.keys.filter((k) => k.kind === "personal") ?? [];
  const service = r.data?.keys.filter((k) => k.kind === "service") ?? [];
  return (
    <div>
      <Block
        title="Personal keys"
        help={
          <>
            Act as you, limited to what you tick. Send as{" "}
            <code className="font-mono text-fg-1">Bearer pat_…</code>
          </>
        }
        action={
          canMake && (
            <Button
              variant="primary"
              leading={<KeyRound />}
              onClick={() => setMaking(true)}
            >
              New key
            </Button>
          )
        }
      >
        {!canMake && (
          <Callout>
            Viewers cannot make secret keys. Ask an admin for editor access.
          </Callout>
        )}
        {r.data && !personal.length && (
          <EmptyState
            size="inline"
            art="key"
            title="No personal keys"
            body="For scripts and AI tools."
          />
        )}
        {personal.length > 0 && table(personal, "Personal keys")}
      </Block>
      {orgAdmin && (
        <Block
          title="Service keys"
          help="For backends and CI. They outlive any one person."
        >
          {r.data && !service.length && (
            <EmptyState
              size="inline"
              art="key"
              title="No service keys"
              body="For backends and CI."
            />
          )}
          {service.length > 0 && table(service, "Service keys")}
        </Block>
      )}
      <NewKey
        open={making}
        orgId={project.orgId}
        orgAdmin={orgAdmin}
        projects={me.projects.filter((p) => p.orgId === project.orgId)}
        onClose={() => setMaking(false)}
        onMade={(k) => (setMaking(false), setMade(k), r.reload())}
      />
      <Dialog
        open={!!made}
        title="Copy your key now"
        help="It is shown only this once."
        tone="danger"
        note="Keep it out of code you publish."
        onClose={() => setMade(null)}
        footer={
          <Button variant="primary" onClick={() => setMade(null)}>
            I have copied it
          </Button>
        }
      >
        <div className="rounded-[8px] bg-[var(--neutral-2)] px-3 py-2.5 font-mono text-sm break-all text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-5)]">
          {made}
        </div>
        <div className="mt-3">
          <CopyButton text={made ?? ""} label="Copy key" />
        </div>
      </Dialog>
      <Dialog
        open={!!revoking}
        title="Revoke key"
        tone="danger"
        note="Anything using it stops within a minute."
        onClose={() => setRevoking(null)}
        footer={
          <>
            <Button onClick={() => setRevoking(null)}>Cancel</Button>
            <Button
              variant="danger"
              data-autofocus
              onClick={async () => (
                await del(`/api/keys/${revoking!.id}`),
                setRevoking(null),
                r.reload()
              )}
            >
              Revoke
            </Button>
          </>
        }
      >
        <p className="text-md text-fg-2">
          Revoke <span className="font-medium text-fg-1">{revoking?.name}</span>
          ?
        </p>
      </Dialog>
    </div>
  );
}

function NewKey({
  open,
  orgId,
  orgAdmin,
  projects,
  onClose,
  onMade,
}: {
  open: boolean;
  orgId: number;
  orgAdmin: boolean;
  projects: Project[];
  onClose: () => void;
  onMade: (key: string) => void;
}) {
  const [kind, setKind] = useState<"personal" | "service">("personal");
  const [name, setName] = useState("");
  const [scopes, setScopes] = useState<string[]>(READ);
  const [picked, setPicked] = useState<number[]>([]);
  const [expires, setExpires] = useState("90");
  const [err, setErr] = useState<ApiError | null>(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (open)
      (setKind("personal"),
        setName(""),
        setScopes(READ),
        setPicked([]),
        setExpires("90"),
        setErr(null));
  }, [open]);
  const toggle = (s: string) =>
    setScopes(
      scopes.includes(s) ? scopes.filter((x) => x !== s) : [...scopes, s],
    );
  const make = async () => {
    setBusy(true);
    setErr(null);
    try {
      const r = await api<{ key: string }>("/api/keys", {
        kind,
        name,
        scopes,
        project_ids: picked,
        org_id: orgId,
        expires_days: expires === "never" ? undefined : Number(expires),
      });
      onMade(r.key);
    } catch (e) {
      setErr(e as ApiError);
    } finally {
      setBusy(false);
    }
  };
  const groups: [string, string[]][] = [
    [
      "Read",
      [
        "query:read",
        "query:sql",
        "insights:read",
        "dashboards:read",
        "users:read",
        "exports:read",
        "audit:read",
      ],
    ],
    [
      "Change",
      [
        "events:write",
        "insights:write",
        "dashboards:write",
        "exports:write",
        "imports:write",
        "releases:write",
        "users:delete",
      ],
    ],
    ["Administer", ["members:write", "settings:write"]],
  ];
  return (
    <Dialog
      open={open}
      title="New API key"
      help="Give it only what it needs."
      onClose={onClose}
      width={540}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button
            variant="primary"
            leading={<KeyRound />}
            disabled={!name.trim() || !scopes.length || busy}
            onClick={make}
          >
            {busy ? "Making" : "Make key"}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-5">
        {orgAdmin && (
          <div
            role="radiogroup"
            aria-label="Kind of key"
            className="grid grid-cols-2 gap-2"
          >
            <RadioCard
              on={kind === "personal"}
              title="Personal"
              detail="Acts as you"
              onClick={() => setKind("personal")}
            />
            <RadioCard
              on={kind === "service"}
              title="Service"
              detail="Belongs to the organisation"
              onClick={() => setKind("service")}
            />
          </div>
        )}
        <Field label="Name" description="What uses it, so you know later.">
          <Input
            inputSize="lg"
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="Nightly export script"
          />
        </Field>
        <div className="flex flex-col">
          <span className="text-md font-medium text-fg-1">What it can do</span>
          <div className="mt-2 flex flex-col gap-3">
            {groups.map(([g, list]) => (
              <div key={g} className="rounded-[10px] bg-[var(--neutral-2)] p-1">
                <div className="px-2 pt-1 pb-0.5 text-sm text-fg-3">{g}</div>
                <div className="grid sm:grid-cols-2">
                  {list.map((s) => (
                    <button
                      key={s}
                      type="button"
                      role="checkbox"
                      aria-checked={scopes.includes(s)}
                      onClick={() => toggle(s)}
                      className="flex h-9 items-center gap-2.5 rounded-[7px] px-2 text-left text-md text-fg-1 hover-fine:bg-raised"
                    >
                      <CheckBox on={scopes.includes(s)} />
                      {SCOPE_TEXT[s]}
                    </button>
                  ))}
                </div>
              </div>
            ))}
          </div>
        </div>
        <div className="flex flex-col">
          <span className="text-md font-medium text-fg-1">Projects</span>
          <span className="mt-0.5 text-sm text-fg-3">
            Tick none for every project{" "}
            {kind === "personal" ? "you can open" : "in the organisation"}.
          </span>
          <div className="mt-2 flex flex-wrap gap-1.5">
            {projects.map((p) => {
              const on = picked.includes(p.id);
              return (
                <button
                  key={p.id}
                  type="button"
                  role="checkbox"
                  aria-checked={on}
                  onClick={() =>
                    setPicked(
                      on ? picked.filter((x) => x !== p.id) : [...picked, p.id],
                    )
                  }
                  className="flex h-8 items-center gap-2 rounded-[8px] px-2.5 text-md text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-6)] hover-fine:bg-hover"
                >
                  <CheckBox on={on} />
                  {p.name}
                </button>
              );
            })}
          </div>
        </div>
        <div className="flex flex-col">
          <span className="text-md font-medium text-fg-1">Expires</span>
          <div className="mt-2">
            <PillSelect
              variant="field"
              label="Expires"
              value={expires}
              onChange={setExpires}
              options={[
                { id: "30", label: "In 30 days" },
                { id: "90", label: "In 90 days" },
                { id: "365", label: "In a year" },
                { id: "never", label: "Never" },
              ]}
            />
          </div>
        </div>
        <FormError error={err} />
      </div>
    </Dialog>
  );
}

/* ── project ─────────────────────────────────────────── */

type WriteKey = {
  id: number;
  name: string | null;
  prefix: string;
  allowed_origins: string[] | null;
  allowed_ips?: string[] | null;
  expires_at: string | null;
  last_used_at: string | null;
  created_at: string;
};

/* ── import history (PRD 9.13): GA4 and Plausible exports, days before your own data only ── */

type HistoryImport = { id: string; source: string; file_name: string; from: string; to: string; cutover: string; rows: number; skipped: number; tables: string[]; created_at: string; status: "running" | "done" | "failed"; error: string; kind: "daily" | "events" | "links"; duplicates: number };

/* the tools history comes from, and where each one's export is */
const IMPORT_SOURCES = [
  { id: "ga4", label: "Google Analytics", what: "Daily totals", accept: ".zip,.csv", how: "In GA4: Explore, Free form. Add Date and one breakdown (Page path, Session source / medium, Country or Device category) with Total users, Sessions, Views and Bounce rate. Export each as CSV and upload one, or a zip of several." },
  { id: "plausible", label: "Plausible", what: "Daily totals", accept: ".zip,.csv", how: "In Plausible: Site settings › Imports & Exports › Export." },
  { id: "posthog", label: "PostHog", what: "Every event", accept: ".json,.jsonl,.ndjson,.gz,.zip,.csv", how: "Export events from PostHog as JSON lines or CSV." },
  { id: "mixpanel", label: "Mixpanel", what: "Every event", accept: ".json,.jsonl,.ndjson,.gz,.zip", how: "Use Mixpanel's Raw Event Export." },
  { id: "amplitude", label: "Amplitude", what: "Every event", accept: ".zip,.gz,.json,.jsonl", how: "Upload the zip from Amplitude's Export API." },
  { id: "bitly", label: "Bitly", what: "Short links", accept: ".csv", how: "In Bitly: Links › Export as CSV." },
  { id: "dub", label: "Dub", what: "Short links", accept: ".csv", how: "In Dub: Links › Export as CSV." },
];
const sourceLabel = (id: string) => IMPORT_SOURCES.find((x) => x.id === id)?.label ?? (id === "auto" ? "Events" : id);

function ImportHistory({ project }: { project: Project }) {
  const r = useResource<{ imports: HistoryImport[] }>(`/api/projects/${project.id}/imports`);
  const [source, setSource] = useState("posthog");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<ApiError | null>(null);
  const [note, setNote] = useState<string | null>(null);
  const [removing, setRemoving] = useState<HistoryImport | null>(null);
  const input = useRef<HTMLInputElement>(null);
  const src = IMPORT_SOURCES.find((x) => x.id === source)!;
  const list = r.data?.imports ?? [];
  const running = list.some((x) => x.status === "running");
  useEffect(() => {
    if (!running) return;
    const t = setInterval(() => r.reload(), 2000);
    return () => clearInterval(t);
  }, [running, r]);
  const day = (d: string) => (d ? new Date(d + "T00:00:00Z").toLocaleDateString("en-GB", { day: "numeric", month: "short", year: "numeric", timeZone: "UTC" }) : "");
  const upload = async (f: File) => {
    setBusy(true);
    setErr(null);
    setNote(null);
    try {
      const body = new FormData();
      body.append("file", f);
      body.append("source", source);
      const res = await fetch(`/api/projects/${project.id}/imports`, { method: "POST", body });
      const j = await res.json();
      if (!res.ok) throw new ApiError(j.code ?? "error", j.message ?? "The file could not be imported.");
      if (source === "plausible" || source === "ga4")
        setNote(`Added ${day(j.from)} to ${day(j.to)}.${j.left_out ? ` Days from ${day(j.cutover)} on were left out: your own data covers them.` : ""}${j.skipped ? ` ${j.skipped} rows could not be read.` : ""}`);
      r.reload();
    } catch (e) {
      setErr(e as ApiError);
    } finally {
      setBusy(false);
      if (input.current) input.current.value = "";
    }
  };
  const status = (x: HistoryImport) => {
    if (x.status === "running") return <span className="text-fg-2">Importing, {x.rows.toLocaleString()} so far</span>;
    if (x.status === "failed") return <span className="text-danger-text">{x.error || "Failed"}</span>;
    const bits = [];
    if (x.duplicates) bits.push(`${x.duplicates.toLocaleString()} already here`);
    if (x.skipped) bits.push(`${x.skipped.toLocaleString()} could not be read`);
    if (x.error) bits.push(x.error);
    return <span className="text-fg-3">{bits.join(". ") || "Done"}</span>;
  };
  return (
    <Block title="Import history" help="Bring history and links from other tools.">
      <div className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <PillSelect label="Import from" value={source} onChange={(v) => (setSource(v), setNote(null), setErr(null))} options={IMPORT_SOURCES.map((x) => ({ id: x.id, label: x.label }))} />
          <span className="text-sm text-fg-3">{src.what}</span>
          <span className="flex-1" />
          <input ref={input} type="file" accept={src.accept} hidden onChange={(e) => e.target.files?.[0] && upload(e.target.files[0])} />
          <Button leading={<Upload />} onClick={() => input.current?.click()} disabled={busy || project.role !== "admin"}>
            {busy ? "Uploading" : `Upload ${src.label} export`}
          </Button>
        </div>
        <p className="text-sm text-pretty text-fg-3">
          {src.how}
          {src.what === "Every event" ? " Only days before your own data are added." : ""}
        </p>
      </div>
      {r.data && !list.length && <EmptyState size="inline" art="report" title="Nothing imported" body="Imports show here with what they added." />}
      {list.length > 0 && (
        <div className="mt-4">
          <DataTable
            caption="Imports"
            rows={list}
            rowKey={(x) => x.id}
            columns={[
              { key: "f", label: "From", width: "1.3fr", cell: (x) => <span className="text-fg-1">{sourceLabel(x.source)} <span className="text-fg-3">· {x.file_name}</span></span> },
              {
                key: "d",
                label: "Added",
                width: "1.3fr",
                cell: (x) => (
                  <span className="tabular text-fg-2">
                    {x.kind === "links" ? `${x.rows.toLocaleString()} links` : x.from ? `${x.rows.toLocaleString()} ${x.kind === "events" ? "events" : "rows"}, ${day(x.from)} to ${day(x.to)}` : `${x.rows.toLocaleString()} ${x.kind === "events" ? "events" : "rows"}`}
                  </span>
                ),
              },
              { key: "s", label: "Status", width: "1.6fr", cell: status },
              {
                key: "x",
                label: "",
                width: "128px",
                cell: (x) => (
                  <span className="flex items-center justify-end gap-1">
                    {x.kind === "links" && x.status === "done" && (
                      <a href={`/api/projects/${project.id}/imports/${x.id}/links.csv`} aria-label="Download old and new addresses" title="Old and new addresses" className="hit press flex size-8 items-center justify-center rounded-[7px] text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
                        <Download className="size-4" />
                      </a>
                    )}
                    {project.role === "admin" && x.status !== "running" && (
                      <Button size="sm" onClick={() => setRemoving(x)}>
                        Remove
                      </Button>
                    )}
                  </span>
                ),
              },
            ]}
          />
        </div>
      )}
      {note && <p className="mt-3 text-md text-fg-2">{note}</p>}
      <FormError error={err} />
      <Dialog
        open={!!removing}
        title={`Remove this ${removing ? sourceLabel(removing.source) : ""} import?`}
        help={removing?.kind === "links" ? `The ${removing.rows.toLocaleString()} links it made are deleted, and their names held for 30 days.` : `The ${removing?.rows.toLocaleString()} ${removing?.kind === "events" ? "events" : "rows"} it added are deleted. Your own data is not touched.`}
        onClose={() => setRemoving(null)}
        footer={
          <>
            <span className="flex-1" />
            <Button variant="ghost" onClick={() => setRemoving(null)}>
              Cancel
            </Button>
            <Button
              variant="danger"
              onClick={async () => {
                const x = removing!;
                setRemoving(null);
                try {
                  await del(`/api/projects/${project.id}/imports/${x.id}`);
                } catch (e) {
                  setErr(e as ApiError);
                }
                r.reload();
              }}
            >
              Remove
            </Button>
          </>
        }
      >
        <span />
      </Dialog>
    </Block>
  );
}

/* ── path cleaning (PRD 9.10): /orders/123 and /orders/456 as /orders/:id ── */

type PathRule = { pattern: string; alias: string };

function PathCleaning({ project }: { project: Project }) {
  const r = useResource<{ rules: PathRule[] }>(`/api/projects/${project.id}/path-rules`);
  const canEdit = project.role !== "viewer";
  const [rules, setRules] = useState<PathRule[] | null>(null);
  const [tryPath, setTryPath] = useState("/orders/123");
  const list = rules ?? r.data?.rules ?? [];
  const dirty = rules !== null && JSON.stringify(rules) !== JSON.stringify(r.data?.rules ?? []);
  const save = useAction(async () => {
    await put(`/api/projects/${project.id}/path-rules`, { rules: list });
    setRules(null);
    r.reload();
  });
  const set = (i: number, k: keyof PathRule, v: string) =>
    setRules(list.map((x, j) => (j === i ? { ...x, [k]: v } : x)));
  // the same rule the server uses: the first pattern that matches the whole path
  const shown = (() => {
    for (const x of list) {
      try {
        if (x.pattern && new RegExp(`^(?:${x.pattern})$`).test(tryPath)) return x.alias || tryPath;
      } catch {
        return null;
      }
    }
    return tryPath;
  })();
  return (
    <Block
      title="Path cleaning"
      help="Group pages that differ only by an id."
    >
      <Card>
        {r.data && list.length === 0 && (
          <EmptyState
            size="inline"
            art="segment"
            title="No rules yet"
            body="For example, /orders/123 as /orders/:id."
          />
        )}
        {list.length > 0 && (
          <ol className="flex flex-col gap-2">
            {list.map((x, i) => (
              <li key={i} className="grid grid-cols-[minmax(0,1fr)_16px_minmax(0,1fr)_32px] items-center gap-2">
                <Input
                  value={x.pattern}
                  onChange={(e) => set(i, "pattern", e.target.value)}
                  placeholder="/orders/\\d+"
                  className="font-mono"
                  disabled={!canEdit}
                  aria-label={`Rule ${i + 1} pattern`}
                  spellCheck={false}
                />
                <ArrowRight className="size-4 text-fg-4" aria-hidden />
                <Input
                  value={x.alias}
                  onChange={(e) => set(i, "alias", e.target.value)}
                  placeholder="/orders/:id"
                  className="font-mono"
                  disabled={!canEdit}
                  aria-label={`Rule ${i + 1} shows as`}
                  spellCheck={false}
                />
                {canEdit && (
                  <button
                    type="button"
                    onClick={() => setRules(list.filter((_, j) => j !== i))}
                    aria-label={`Remove rule ${i + 1}`}
                    className="press flex size-8 items-center justify-center rounded-[8px] text-fg-3 hover-fine:bg-[var(--neutral-3)] hover-fine:text-fg-1"
                  >
                    <Trash2 className="size-4" />
                  </button>
                )}
              </li>
            ))}
          </ol>
        )}
        {canEdit && (
          <div className="mt-3 flex flex-wrap items-center gap-2">
            <Button
              size="sm"
              onClick={() => setRules([...list, { pattern: "", alias: "" }])}
              disabled={list.length >= 50}
            >
              Add a rule
            </Button>
            {dirty && (
              <Button size="sm" variant="primary" onClick={save.run} disabled={save.busy}>
                {save.busy ? "Saving" : "Save rules"}
              </Button>
            )}
          </div>
        )}
        {list.length > 0 && (
          <div className="mt-4 flex flex-wrap items-center gap-2 border-t border-[var(--neutral-5)] pt-4 text-md">
            <span className="text-fg-3">Try a path</span>
            <Input value={tryPath} onChange={(e) => setTryPath(e.target.value)} className="w-48 font-mono" aria-label="Try a path" spellCheck={false} />
            <span className="text-fg-3">shows as</span>
            <span className="font-mono text-fg-1">{shown ?? "a pattern above is not valid"}</span>
          </div>
        )}
        {save.err && <ErrorNote error={save.err} />}
      </Card>
    </Block>
  );
}

const ZONES = ["UTC", "Africa/Lagos", "Africa/Accra", "Africa/Nairobi", "Africa/Johannesburg", "Africa/Cairo", "Europe/London", "Europe/Berlin", "Europe/Paris", "America/New_York", "America/Chicago", "America/Denver", "America/Los_Angeles", "America/Sao_Paulo", "Asia/Dubai", "Asia/Kolkata", "Asia/Singapore", "Asia/Tokyo", "Australia/Sydney"];
const CURRENCIES = ["USD", "EUR", "GBP", "NGN", "GHS", "KES", "ZAR", "EGP", "INR", "CAD", "AUD", "BRL", "JPY", "AED"];

function ProjectSettings({
  project,
  onChanged,
}: {
  project: Project;
  onChanged: () => void;
}) {
  const admin = project.role === "admin";
  const members = useResource<MembersData>(
    `/api/orgs/${project.orgId}/members`,
  );
  const keys = useResource<{ keys: WriteKey[] }>(
    `/api/projects/${project.id}/keys`,
  );
  const [name, setName] = useState(project.name);
  const setup = useSetup(project.id);
  const [site, setSite] = useState<string | null>(null);
  const [tz, setTz] = useState(project.timezone);
  const [currency, setCurrency] = useState<string | null>(null);
  const siteNow = (setup?.site_url ?? "").replace(/^https?:\/\//, "");
  const currencyNow = setup?.currency ?? "USD";
  const [rotating, setRotating] = useState<WriteKey | null>(null);
  const [limiting, setLimiting] = useState<WriteKey | null>(null);
  const [overlap, setOverlap] = useState("7");
  const [newKey, setNewKey] = useState<string | null>(null);
  const def =
    members.data?.projects.find((p) => p.id === project.id)?.defaultRole ??
    "viewer";
  const dirty =
    name !== project.name ||
    tz !== project.timezone ||
    (site !== null && site !== siteNow) ||
    (currency !== null && currency !== currencyNow);
  const save = useAction(async () => {
    await patch(`/api/projects/${project.id}/settings`, {
      name,
      timezone: tz,
      ...(site !== null ? { site_url: site } : {}),
      ...(currency !== null ? { currency } : {}),
    });
    await refreshSetup(project.id);
    setSite(null);
    setCurrency(null);
    onChanged();
  });
  return (
    <div>
      <Block
        title="Project"
        help={admin ? undefined : "Only project admins can change these."}
      >
        <Card>
          <form
            className="flex flex-wrap items-end gap-3"
            onSubmit={(e) => (e.preventDefault(), save.run())}
          >
            <div className="min-w-[240px] flex-1">
              <Field label="Name">
                <Input
                  inputSize="lg"
                  value={name}
                  disabled={!admin}
                  onChange={(e) => setName(e.target.value)}
                />
              </Field>
            </div>
            <div className="min-w-[240px] flex-1">
              <Field label="Website">
                <Input
                  inputSize="lg"
                  value={site ?? siteNow}
                  disabled={!admin}
                  placeholder="yoursite.com"
                  inputMode="url"
                  autoCapitalize="none"
                  spellCheck={false}
                  onChange={(e) => setSite(e.target.value)}
                />
              </Field>
            </div>
            <div className="flex w-full flex-wrap items-end gap-3">
              <Field label="Time zone">
                <PillSelect
                  label="Time zone"
                  value={tz}
                  onChange={(v) => admin && setTz(v)}
                  options={[...new Set([tz, ...ZONES])].map((z) => ({ id: z, label: z.replace(/_/g, " ") }))}
                />
              </Field>
              <Field label="Currency">
                <PillSelect
                  label="Currency"
                  value={currency ?? currencyNow}
                  onChange={(v) => admin && setCurrency(v)}
                  options={CURRENCIES.map((c) => ({ id: c, label: c }))}
                />
              </Field>
              <span className="flex-1" />
              <Button type="button" size="lg" variant="ghost" onClick={() => navigate(`/p/${project.id}/connect`)}>
                Connect your site
              </Button>
              {admin && (
                <Button
                  type="submit"
                  size="lg"
                  disabled={save.busy || !dirty || !name.trim()}
                >
                  Save
                </Button>
              )}
            </div>
            <p className="w-full text-sm text-fg-4">
              Where each day starts, and the currency for revenue.
            </p>
          </form>
          <div className="mt-5 flex flex-wrap items-center justify-between gap-3 border-t border-[var(--neutral-5)] pt-5">
            <div>
              <div className="text-md font-medium text-fg-1">
                What members get here by default
              </div>
              <div className="text-sm text-fg-3">
                Unless they have their own role.
              </div>
            </div>
            {admin ? (
              <PillSelect
                align="end"
                label="Default role for members"
                value={def}
                onChange={async (v) => (
                  await patch(`/api/projects/${project.id}/settings`, {
                    default_member_role: v,
                  }),
                  members.reload()
                )}
                options={[
                  { id: "none", label: "No access" },
                  { id: "viewer", label: "Viewer" },
                  { id: "editor", label: "Editor" },
                ]}
              />
            ) : (
              <span className="text-md text-fg-2 capitalize">{def}</span>
            )}
          </div>
          {save.err && <ErrorNote error={save.err} />}
        </Card>
      </Block>

      <MoveSite project={project} />

      <PathCleaning project={project} />

      {admin && <ImportHistory project={project} />}

      <Block
        title="Write keys"
        help="The public key in your snippet. It can only send events."
        action={
          admin && (
            <Button
              leading={<KeyRound />}
              onClick={async () => {
                const r = await api<{ key: string }>(`/api/projects/${project.id}/keys`, { name: "Write key" });
                setNewKey(r.key);
                keys.reload();
              }}
            >
              New write key
            </Button>
          )
        }
      >
        {keys.data && !keys.data.keys.length && (
          <EmptyState size="inline" art="key" title="No write key" body="Make one to send events from your site." />
        )}
        {keys.data && keys.data.keys.length > 0 && (
          <DataTable
            caption="Write keys"
            rows={keys.data.keys}
            rowKey={(k) => String(k.id)}
            columns={[
              {
                key: "n",
                label: "Name",
                width: "1.2fr",
                cell: (k) => (
                  <span className="text-fg-1">
                    {k.name || "Write key"}
                    {(k.allowed_origins?.length || k.allowed_ips?.length) ? (
                      <span className="ml-2 text-sm text-fg-4">Limited</span>
                    ) : null}
                  </span>
                ),
              },
              {
                key: "p",
                label: "Key",
                cell: (k) => (
                  <span className="font-mono text-base text-fg-3">
                    {k.prefix}…
                  </span>
                ),
              },
              {
                key: "c",
                label: "Made",
                cell: (k) => (
                  <span className="text-fg-3">{day(k.created_at)}</span>
                ),
              },
              {
                key: "u",
                label: "Last used",
                cell: (k) => (
                  <span className="text-fg-3">{ago(k.last_used_at)}</span>
                ),
              },
              {
                key: "e",
                label: "Stops",
                cell: (k) => (
                  <span
                    className={k.expires_at ? "text-warning-text" : "text-fg-4"}
                  >
                    {k.expires_at ? day(k.expires_at) : "Never"}
                  </span>
                ),
              },
              {
                key: "x",
                label: "",
                width: "48px",
                cell: (k) =>
                  admin ? (
                    <ActionMenu
                      label={`Actions for ${k.prefix}`}
                      actions={[
                        ...(k.expires_at
                          ? []
                          : [
                              {
                                id: "rotate",
                                label: "Rotate",
                                icon: <RefreshCw />,
                                run: () => setRotating(k),
                              },
                            ]),
                        {
                          id: "limit",
                          label: "Limit where it works",
                          icon: <ShieldCheck />,
                          run: () => setLimiting(k),
                        },
                        {
                          id: "revoke",
                          label: "Revoke now",
                          icon: <Trash2 />,
                          danger: true,
                          run: async () => (
                            await del(
                              `/api/projects/${project.id}/keys/${k.id}`,
                            ),
                            keys.reload()
                          ),
                        },
                      ]}
                    />
                  ) : null,
              },
            ]}
          />
        )}
      </Block>

      {limiting && <KeyLimits project={project} k={limiting} onClose={() => (setLimiting(null), keys.reload())} />}
      <Dialog
        open={!!rotating}
        title="Rotate write key"
        help="The old key keeps working for the overlap."
        onClose={() => setRotating(null)}
        footer={
          <>
            <Button onClick={() => setRotating(null)}>Cancel</Button>
            <Button
              variant="primary"
              leading={<RefreshCw />}
              onClick={async () => {
                const r = await api<{ key: string }>(
                  `/api/projects/${project.id}/keys/${rotating!.id}/rotate`,
                  { overlap_days: Number(overlap) },
                );
                setRotating(null);
                setNewKey(r.key);
                keys.reload();
              }}
            >
              Rotate
            </Button>
          </>
        }
      >
        <Field label="Keep the old key working for">
          <PillSelect
            variant="field"
            label="Overlap"
            value={overlap}
            onChange={setOverlap}
            options={[
              { id: "0", label: "No overlap, stop it now" },
              { id: "1", label: "1 day" },
              { id: "7", label: "7 days" },
              { id: "30", label: "30 days" },
            ]}
          />
        </Field>
      </Dialog>
      <Dialog
        open={!!newKey}
        title="Your new write key"
        help="Shown only this once."
        onClose={() => setNewKey(null)}
        footer={
          <Button variant="primary" onClick={() => setNewKey(null)}>
            Done
          </Button>
        }
      >
        <div className="rounded-[8px] bg-[var(--neutral-2)] px-3 py-2.5 font-mono text-sm break-all text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-5)]">
          {newKey}
        </div>
        <div className="mt-3">
          <CopyButton text={newKey ?? ""} label="Copy key" />
        </div>
      </Dialog>
      {admin && <Erasures project={project} />}
      {members.loading && !members.data && <Loading size="inline" label="Loading members" />}
    </div>
  );
}

/* ── erasure (PRD 7.6, 18) ───────────────────────────────
 * The ledger as a table: who, how many ids that came to, and how far
 * it got (hidden at once, removed from disk overnight, then checked).
 * Erase by user id, device id or email; one per line for many.
 * ───────────────────────────────────────────────────────── */

type ErasureRow = {
  id: number;
  subject_kind: string;
  subject: string;
  status: string;
  ids: number;
  block_future: boolean;
  requested_by_name: string | null;
  created_at: string;
  verified_at: string | null;
};

const STAGE: Record<string, { label: string; tone: string }> = {
  received: { label: "Waiting", tone: "text-fg-3" },
  hidden: { label: "Hidden, removed tonight", tone: "text-fg-2" },
  purged: { label: "Checking", tone: "text-fg-2" },
  verified: { label: "Erased", tone: "text-positive-text" },
  failed: { label: "Rows left, retrying", tone: "text-danger-text" },
};

function Erasures({ project }: { project: Project }) {
  const list = useResource<{ requests: ErasureRow[] }>(
    `/api/projects/${project.id}/erasures`,
  );
  const [open, setOpen] = useState(false);
  const [kind, setKind] = useState("user_id");
  const [text, setText] = useState("");
  const [block, setBlock] = useState(true);
  const subjects = text
    .split(/[\n,]+/)
    .map((x) => x.trim())
    .filter(Boolean);
  const go = useAction(async () => {
    await api(`/api/projects/${project.id}/erasures`, {
      kind,
      subjects,
      block_future: block,
    });
    setOpen(false);
    setText("");
    list.reload();
  });
  const rows = list.data?.requests ?? [];
  return (
    <Block
      title="Erasure"
      help="Remove everything about a person."
      action={
        <Button leading={<Trash2 />} onClick={() => setOpen(true)}>
          Erase people
        </Button>
      }
    >
      {list.data && !rows.length ? (
        <EmptyState
          size="inline"
          art="shredder"
          title="Nobody erased"
          body="Requests and their proof show here."
        />
      ) : (
        <DataTable
          caption="Erasure requests"
          rows={rows}
          rowKey={(r) => String(r.id)}
          columns={[
            {
              key: "s",
              label: "Person",
              width: "1.6fr",
              cell: (r) => (
                <span className="truncate text-fg-1">{r.subject}</span>
              ),
            },
            {
              key: "i",
              label: "Ids",
              width: "64px",
              cell: (r) => <span className="tabular text-fg-3">{r.ids}</span>,
            },
            {
              key: "st",
              label: "Status",
              width: "1.2fr",
              cell: (r) => (
                <span className={STAGE[r.status]?.tone}>
                  {STAGE[r.status]?.label ?? r.status}
                </span>
              ),
            },
            {
              key: "b",
              label: "Asked by",
              cell: (r) => (
                <span className="truncate text-fg-3">
                  {r.requested_by_name ?? ""}
                </span>
              ),
            },
            {
              key: "c",
              label: "Asked",
              cell: (r) => (
                <span className="text-fg-3">{ago(r.created_at)}</span>
              ),
            },
            {
              key: "x",
              label: "",
              width: "48px",
              cell: (r) =>
                r.status === "verified" ? (
                  <ActionMenu
                    label={`Actions for ${r.subject}`}
                    actions={[
                      {
                        id: "cert",
                        label: "Download proof",
                        icon: <Download />,
                        run: () =>
                          void window.open(
                            `/api/projects/${project.id}/erasures/${r.id}/certificate`,
                          ),
                      },
                    ]}
                  />
                ) : null,
            },
          ]}
        />
      )}
      <Dialog
        open={open}
        title="Erase people"
        help="Hidden at once, removed from disk overnight."
        tone="danger"
        onClose={() => setOpen(false)}
        footer={
          <>
            <Button onClick={() => setOpen(false)}>Cancel</Button>
            <Button
              variant="danger"
              leading={<Trash2 />}
              disabled={!subjects.length || go.busy}
              onClick={go.run}
            >
              {subjects.length > 1
                ? `Erase ${subjects.length} people`
                : "Erase"}
            </Button>
          </>
        }
      >
        <div className="flex flex-col gap-4">
          <Field label="Find them by">
            <PillSelect
              variant="field"
              label="Find them by"
              value={kind}
              onChange={setKind}
              options={[
                { id: "user_id", label: "User id" },
                { id: "email", label: "Email" },
                { id: "device_id", label: "Device id" },
              ]}
            />
          </Field>
          <Field
            label={kind === "email" ? "Emails" : "Ids"}
            description="One per line."
          >
            <textarea
              value={text}
              onChange={(e) => setText(e.target.value)}
              rows={4}
              spellCheck={false}
              className="w-full resize-y rounded-[8px] bg-panel px-3 py-2 font-mono text-base text-fg-1 shadow-[0_0_0_1px_var(--neutral-6)] outline-none hover-fine:not-focus-visible:shadow-[0_0_0_1px_var(--neutral-8)] focus-visible:shadow-[0_0_0_1px_var(--accent),0_0_0_3px_oklch(from_var(--accent)_l_c_h/0.2)]"
            />
          </Field>
          <button
            type="button"
            role="checkbox"
            aria-checked={block}
            onClick={() => setBlock(!block)}
            className="group mt-1 flex cursor-pointer items-center gap-2.5 text-left text-md text-fg-1"
          >
            <CheckBox on={block} />
            Ignore their new events for 30 days
          </button>
          {go.err && <ErrorNote error={go.err} />}
        </div>
      </Dialog>
    </Block>
  );
}

/* ── single sign-on ──────────────────────────────────── */

type ProviderRow = {
  id: number;
  name: string;
  issuer: string;
  client_id: string;
  has_secret: boolean;
  domains: string[];
  default_role: string;
  role_rules: { claim: string; value: string; role: string }[];
  enabled: boolean;
};

function SingleSignOn({ orgId, owner }: { orgId: number; owner: boolean }) {
  const r = useResource<{
    providers: ProviderRow[];
    enforce: boolean;
    callback: string;
  }>(`/api/orgs/${orgId}/sso`);
  const [adding, setAdding] = useState(false);
  const [err, setErr] = useState<ApiError | null>(null);
  const live = r.data?.providers.filter((p) => p.enabled) ?? [];
  return (
    <Block
      title="Single sign-on"
      help="Okta, Entra ID, Google or any OIDC."
      action={
        <Button leading={<Lock />} onClick={() => setAdding(true)}>
          Add provider
        </Button>
      }
    >
      <FormError error={err} />
      {r.data && !live.length && (
        <EmptyState
          size="inline"
          art="fingerprint"
          title="No sign-in provider"
          body="Add one so your team signs in with it."
        />
      )}
      {live.length > 0 && (
        <DataTable
          caption="Sign-in providers"
          rows={live}
          rowKey={(p) => String(p.id)}
          columns={[
            {
              key: "n",
              label: "Provider",
              width: "1.2fr",
              cell: (p) => <span className="text-fg-1">{p.name}</span>,
            },
            {
              key: "i",
              label: "Issuer",
              width: "1.6fr",
              cell: (p) => (
                <span className="font-mono text-base text-fg-3">
                  {p.issuer.replace(/^https:\/\//, "")}
                </span>
              ),
            },
            {
              key: "d",
              label: "Email domains",
              cell: (p) => (
                <span className="text-fg-3">
                  {p.domains.join(", ") || "Any"}
                </span>
              ),
            },
            {
              key: "r",
              label: "New people join as",
              cell: (p) => (
                <span className="text-fg-3 capitalize">{p.default_role}</span>
              ),
            },
            {
              key: "x",
              label: "",
              width: "48px",
              cell: (p) => (
                <ActionMenu
                  label={`Actions for ${p.name}`}
                  actions={[
                    {
                      id: "off",
                      label: "Remove provider",
                      icon: <Trash2 />,
                      danger: true,
                      run: async () => {
                        try {
                          await del(`/api/orgs/${orgId}/sso/${p.id}`);
                          r.reload();
                        } catch (e) {
                          setErr(e as ApiError);
                        }
                      },
                    },
                  ]}
                />
              ),
            },
          ]}
        />
      )}
      {owner && live.length > 0 && r.data && (
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <div className="text-md font-medium text-fg-1">SSO only</div>
            <div className="text-sm text-fg-3">
              Turns off passwords for this organisation.
            </div>
          </div>
          <PillSelect
            align="end"
            label="SSO only"
            value={r.data.enforce ? "on" : "off"}
            onChange={async (v) => {
              setErr(null);
              try {
                await patch(`/api/orgs/${orgId}/sso`, { enforce: v === "on" });
                r.reload();
              } catch (e) {
                setErr(e as ApiError);
              }
            }}
            options={[
              { id: "off", label: "Passwords allowed" },
              { id: "on", label: "SSO only" },
            ]}
          />
        </div>
      )}
      {r.data && (
        <AddProvider
          open={adding}
          orgId={orgId}
          callback={r.data.callback}
          onClose={() => setAdding(false)}
          onDone={() => (setAdding(false), r.reload())}
        />
      )}
    </Block>
  );
}

function AddProvider({
  open,
  orgId,
  callback,
  onClose,
  onDone,
}: {
  open: boolean;
  orgId: number;
  callback: string;
  onClose: () => void;
  onDone: () => void;
}) {
  const [f, setF] = useState({
    name: "",
    issuer: "",
    client_id: "",
    client_secret: "",
    domains: "",
    default_role: "member",
    rules: "",
  });
  const [err, setErr] = useState<ApiError | null>(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (open)
      (setF({
        name: "",
        issuer: "",
        client_id: "",
        client_secret: "",
        domains: "",
        default_role: "member",
        rules: "",
      }),
        setErr(null));
  }, [open]);
  const set =
    (k: keyof typeof f) =>
    (e: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) =>
      setF({ ...f, [k]: e.target.value });
  const save = async () => {
    setBusy(true);
    setErr(null);
    try {
      // one rule a line: claim=value -> role, e.g. groups=analytics-admins -> admin
      const role_rules = f.rules
        .split("\n")
        .map((l) => /^\s*([^=]+)=(.+?)\s*->\s*(admin|member)\s*$/.exec(l))
        .filter(Boolean)
        .map((m) => ({
          claim: m![1].trim(),
          value: m![2].trim(),
          role: m![3],
        }));
      await api(`/api/orgs/${orgId}/sso`, {
        ...f,
        domains: f.domains.split(/[,\s]+/).filter(Boolean),
        role_rules,
      });
      onDone();
    } catch (e) {
      setErr(e as ApiError);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog
      open={open}
      title="Add a sign-in provider"
      help="Use this redirect address in your provider."
      onClose={onClose}
      width={540}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button
            variant="primary"
            disabled={!f.name || !f.issuer || !f.client_id || busy}
            onClick={save}
          >
            {busy ? "Checking" : "Add provider"}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-5">
        <div className="flex flex-col">
          <span className="text-md font-medium text-fg-1">
            Redirect address
          </span>
          <span className="mt-0.5 text-sm text-fg-3">
            Paste it into your provider's app settings.
          </span>
          <div className="mt-2 flex items-center gap-2">
            <code className="min-w-0 flex-1 truncate rounded-[8px] bg-[var(--neutral-2)] px-3 py-2 font-mono text-sm text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-5)]">
              {callback}
            </code>
            <CopyButton text={callback} label="Copy" />
          </div>
        </div>
        <Field
          label="Name"
          description="What people see on the sign-in screen."
        >
          <Input
            inputSize="lg"
            value={f.name}
            onChange={set("name")}
            placeholder="Okta"
          />
        </Field>
        <Field
          label="Issuer"
          description="Where the provider publishes its OpenID configuration."
        >
          <Input
            inputSize="lg"
            value={f.issuer}
            onChange={set("issuer")}
            placeholder="https://acme.okta.com"
          />
        </Field>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Client ID">
            <Input
              inputSize="lg"
              value={f.client_id}
              onChange={set("client_id")}
            />
          </Field>
          <Field label="Client secret" description="Stored encrypted.">
            <Input
              inputSize="lg"
              type="password"
              value={f.client_secret}
              onChange={set("client_secret")}
            />
          </Field>
        </div>
        <Field
          label="Email domains"
          description="People with these emails go to this provider from the sign-in screen."
        >
          <Input
            inputSize="lg"
            value={f.domains}
            onChange={set("domains")}
            placeholder="acme.com, acme.co.uk"
          />
        </Field>
        <div className="flex flex-col">
          <span className="text-md font-medium text-fg-1">
            New people join as
          </span>
          <div className="mt-2">
            <PillSelect
              variant="field"
              label="New people join as"
              value={f.default_role}
              onChange={(v) => setF({ ...f, default_role: v })}
              options={[
                {
                  id: "member",
                  label: "Member",
                  hint: "Projects they are given",
                },
                { id: "admin", label: "Admin", hint: "Every project" },
              ]}
            />
          </div>
        </div>
        <Field
          label="Group rules"
          description="Optional. One a line: claim=value -> role. For example groups=analytics-admins -> admin."
        >
          <textarea
            value={f.rules}
            onChange={set("rules")}
            rows={3}
            className="w-full resize-y rounded-[8px] bg-raised px-3 py-2.5 font-mono text-sm text-fg-1 shadow-control hover-fine:not-focus:shadow-[var(--shadow-control-hover)] transition-[box-shadow] duration-[var(--dur-1)] outline-none placeholder:text-fg-4"
            placeholder="groups=analytics-admins -> admin"
          />
        </Field>
        <FormError error={err} />
      </div>
    </Dialog>
  );
}

/* ── AI: the model behind "Ask" (instance admins) ───────── */

type AIConfig = { provider: "anthropic" | "openai"; base_url: string; model: string; has_key: boolean; from_env: boolean };

const AI_PRESETS: { id: string; label: string; provider: "anthropic" | "openai"; base: string; model: string; hint: string }[] = [
  { id: "anthropic", label: "Claude", provider: "anthropic", base: "", model: "claude-opus-5-5", hint: "Anthropic's own API. Paste a key from the Claude Console." },
  { id: "openai", label: "OpenAI", provider: "openai", base: "https://api.openai.com/v1", model: "", hint: "Name a model your OpenAI account can use." },
  { id: "ollama", label: "Ollama", provider: "openai", base: "http://localhost:11434/v1", model: "", hint: "A model running on this server. No key needed." },
  { id: "other", label: "Other", provider: "openai", base: "", model: "", hint: "Any OpenAI-compatible address: vLLM, LiteLLM or a gateway." },
];

function AISettings() {
  const r = useResource<AIConfig>("/api/instance/ai");
  const [preset, setPreset] = useState<string | null>(null);
  const [base, setBase] = useState("");
  const [model, setModel] = useState("");
  const [key, setKey] = useState("");
  const [err, setErr] = useState<ApiError | null>(null);
  const [busy, setBusy] = useState(false);
  const [test, setTest] = useState<{ ok: boolean; message: string } | null>(null);
  const c = r.data;
  const on = !!c && (c.provider === "anthropic" ? c.has_key && !!c.model : !!c.base_url && !!c.model);
  useEffect(() => {
    if (!c || preset) return;
    const p = c.provider === "anthropic" ? "anthropic" : c.base_url.includes("api.openai.com") ? "openai" : c.base_url.includes(":11434") ? "ollama" : c.base_url ? "other" : "anthropic";
    choose(p, c);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [c]);
  const choose = (id: string, from?: AIConfig) => {
    const p = AI_PRESETS.find((x) => x.id === id)!;
    setPreset(id);
    const same = from && (from.provider === p.provider) && (p.provider === "anthropic" || !p.base || from.base_url === p.base || id === "other");
    setBase(same && from ? from.base_url || p.base : p.base);
    setModel(same && from ? from.model || p.model : p.model);
    setKey("");
    setTest(null);
  };
  const p = AI_PRESETS.find((x) => x.id === preset) ?? AI_PRESETS[0];
  const save = async (off = false) => {
    setBusy(true);
    setErr(null);
    setTest(null);
    try {
      await put("/api/instance/ai", off ? { provider: "" } : { provider: p.provider, base_url: base, model, ...(key ? { api_key: key } : {}) });
      setKey("");
      r.reload();
    } catch (e) {
      setErr(e as ApiError);
    } finally {
      setBusy(false);
    }
  };
  const runTest = async () => {
    setTest(null);
    try {
      setTest(await api<{ ok: boolean; message: string }>("/api/instance/ai/test", {}));
    } catch (e) {
      setTest({ ok: false, message: (e as ApiError).message });
    }
  };
  // the model is the server's business, set in its environment; nobody pastes a key here
  if (!c || !c.from_env) return null;
  return (
    <div>
      <Block
        title="Model for Ask"
        help="Powers Ask. It sees event names and totals, never people."
      >
        <Card>
          {c.from_env ? (
            <p className="text-md text-fg-2">
              Set on the server with environment variables: <span className="font-mono text-sm">{c.provider === "anthropic" ? "Claude" : c.base_url}</span>, model{" "}
              <span className="font-mono text-sm">{c.model}</span>. Change it there.
            </p>
          ) : (
            <form className="flex flex-col gap-4" onSubmit={(e) => (e.preventDefault(), save())}>
              <div role="tablist" aria-label="Provider" className="-mx-2 -mt-1 flex gap-0.5 overflow-x-auto [scrollbar-width:none]">
                {AI_PRESETS.map((x) => (
                  <button key={x.id} role="tab" type="button" aria-selected={p.id === x.id} onClick={() => choose(x.id)}
                    className={`press h-8 shrink-0 rounded-[8px] px-2.5 text-md whitespace-nowrap transition-colors duration-150 ${p.id === x.id ? "bg-[var(--neutral-3)] text-fg-1" : "text-fg-3 hover-fine:text-fg-1"}`}>
                    {x.label}
                  </button>
                ))}
              </div>
              {p.provider === "openai" && (
                <Field label="Address">
                  <Input inputSize="lg" value={base} onChange={(e) => setBase(e.target.value)} placeholder="https://…/v1" autoComplete="off" spellCheck={false} />
                </Field>
              )}
              <Field label="Model">
                <Input inputSize="lg" value={model} onChange={(e) => setModel(e.target.value)} placeholder={p.provider === "anthropic" ? "claude-opus-5-5" : "The model's name"} autoComplete="off" spellCheck={false} />
              </Field>
              {p.id !== "ollama" && (
                <Field label="API key" hint={c.has_key && c.provider === p.provider ? "Saved. Paste a new one to replace it." : undefined}>
                  <Input inputSize="lg" type="password" value={key} onChange={(e) => setKey(e.target.value)} placeholder={c.has_key && c.provider === p.provider ? "••••••••" : "Paste the key"} autoComplete="off" />
                </Field>
              )}
              <FormError error={err} />
              <div className="flex flex-wrap items-center gap-2">
                <Button type="submit" variant="primary" disabled={busy || !model.trim() || (p.provider === "openai" && !base.trim())}>
                  {busy ? "Saving" : "Save"}
                </Button>
                {on && (
                  <Button type="button" onClick={runTest}>
                    Test
                  </Button>
                )}
                {on && (
                  <Button type="button" variant="ghost" onClick={() => save(true)}>
                    Switch AI off
                  </Button>
                )}
              </div>
            </form>
          )}
          {test && <p className={`mt-3 text-md ${test.ok ? "text-positive-text" : "text-danger-text"}`}>{test.message}</p>}
          {c.from_env && on && (
            <div className="mt-3">
              <Button onClick={runTest}>Test</Button>
            </div>
          )}
        </Card>
      </Block>
    </div>
  );
}

/** a write key's limits: the sites it may be used from, and the servers it may send from */
function KeyLimits({ project, k, onClose }: { project: Project; k: WriteKey; onClose: () => void }) {
  const [origins, setOrigins] = useState((k.allowed_origins ?? []).join("\n"));
  const [ips, setIps] = useState((k.allowed_ips ?? []).join("\n"));
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<ApiError | null>(null);
  const lines = (v: string) => v.split(/[\n,]/).map((x) => x.trim()).filter(Boolean);
  const save = async () => {
    setBusy(true);
    setErr(null);
    try {
      await patch(`/api/projects/${project.id}/keys/${k.id}`, { allowed_origins: lines(origins), allowed_ips: lines(ips) });
      onClose();
    } catch (e) {
      setErr(e as ApiError);
      setBusy(false);
    }
  };
  const area = "w-full rounded-[8px] bg-transparent px-3 py-2 font-mono text-sm text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-6)] outline-none hover-fine:not-focus:shadow-[inset_0_0_0_1px_var(--neutral-8)] focus:shadow-[inset_0_0_0_1px_var(--accent)]";
  return (
    <Dialog
      open
      width={520}
      title={`Limit ${k.name || "this key"}`}
      help="Empty means anywhere. Changes reach the server within a minute; refused events show under Settings › Integrations › Tracking."
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" disabled={busy} onClick={save}>
            {busy ? "Saving" : "Save"}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <Field label="Websites it works on" description="One per line. *.shop.example.com covers every subdomain; https://*.shop.example.com only over https.">
          <textarea value={origins} onChange={(e) => setOrigins(e.target.value)} rows={3} spellCheck={false} placeholder={"https://shop.example.com\n*.preview.shop.example.com"} className={area} />
        </Field>
        <Field label="Servers it accepts events from" description="For a key used from your own servers: addresses or ranges, like 203.0.113.7 or 203.0.113.0/24. Leave empty for a key in a website.">
          <textarea value={ips} onChange={(e) => setIps(e.target.value)} rows={2} spellCheck={false} placeholder="203.0.113.0/24" className={area} />
        </Field>
        <FormError error={err} />
      </div>
    </Dialog>
  );
}
