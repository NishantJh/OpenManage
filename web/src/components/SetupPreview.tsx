import { useEffect, useRef, useState } from "react";
import { Wand2, Wifi } from "lucide-react";
import { apiJSON } from "../api";
import { useOptionalNetworkState } from "../networkState";
import type { Device, MeshView } from "../types";
import { Button, Callout, Card, Checkbox, Field, FlowShell, SecretOnceCard, TextInput } from "./ui";
import { DeviceArt, artKind } from "./ui/DeviceArt";
import SetupUndo, { setupUndoOffered } from "./SetupUndo";
import {
  plainPlanValue as plainSwitchValue,
  planNeedsAck,
  planTouchesWifi,
} from "./setupPlainValue";
import WifiLinkFlow from "./mesh/WifiLinkFlow";
import { apHasNoCable, isMeshNode, wifiLinkGateOpen } from "./mesh/wifiLinkHelpers";
import { usePlain } from "../useUIPrefs";

// "Set up this access point" (OB1, OB2). Up to a few questions, then the plan OpenManage would
// make, item by item, each with a reason and a tick. The preview is built on the server from what
// is STORED. Apply sends the answers and the unticked keys, never plan items: the server rebuilds
// the plan from the live device and applies it in stages through the settings engine. No password
// field exists: the Wi-Fi password is generated on the server and shown once here.

export type SetupItem = {
  key: string;
  group: string;
  label: string;
  before: string;
  after: string;
  reason: string;
  sealed?: boolean;
};
type Line = { label: string; reason: string };
export type SetupStage = { name: string; status: string; detail: string };
export type SetupRun = {
  id: number;
  status: "applying" | "done" | "partial" | "failed";
  detail: string;
  stages: SetupStage[];
  // Filled by GET /setup-runs: what Undo may still put back (see SetupUndo).
  undo_ids?: number[];
  can_undo?: boolean;
  undone?: boolean;
  created_at?: string;
};

// What to tell the person about a run that is over.
export function runHeadline(run: SetupRun): { tone: "ok" | "warn" | "error"; text: string } {
  if (run.status === "done") return { tone: "ok", text: "The access point is set up." };
  if (run.status === "partial")
    return { tone: "warn", text: "Set up, but a last check found a difference." };
  return { tone: "error", text: "Setup stopped. Steps before the failed one stay applied." };
}
export type SetupPlanView = {
  plan: {
    role: string;
    mode: "fresh" | "adopt";
    items: SetupItem[];
    skipped: Line[];
    needs: string[];
    blocked: string[];
    notes: string[];
    kept: Line[];
  };
  conflicts: string[];
  // What the other access points agree on (OB2). The server sends Go field names.
  profile?: {
    SSIDs?: string[];
    Country?: string;
    Encryption?: string;
    Roaming11r?: boolean;
  };
};

// "Next access point": the stored configs of the other access points already give the country and
// Wi-Fi name, so only this device's name is asked.
export function nextApProfile(v: SetupPlanView | null) {
  const p = v?.profile;
  if (!p?.Country) return null;
  return { country: p.Country, ssids: p.SSIDs ?? [] };
}

// The plan's "needs" codes in plain words, with what to do about each.
const NEEDS_TEXT: Record<string, string> = {
  ssid: "A Wi-Fi name. This device has no Wi-Fi network yet. Go back and type the name your devices will see.",
  country: "A country code. Go back and type it, like GB or US.",
  name: "A name for this device. Go back and type one.",
  address: "An address for this device.",
  router: "Your router's address. Go back and type it.",
};
export function needsText(code: string): string {
  return NEEDS_TEXT[code] ?? code;
}

// The Wi-Fi password is only real once the Wi-Fi step has been applied. Before that, or after a
// failure there, the one shown at apply time was never set on the device.
export function passwordApplied(run: SetupRun | null): boolean {
  return Boolean(run?.stages.some((st) => st.name === "Wi-Fi networks" && st.status === "applied"));
}

export function failedStage(run: SetupRun | null): SetupStage | undefined {
  return run?.stages.find((st) => st.status === "failed");
}

// What the plan says about the networks already on the device.
export function modeLine(plan: SetupPlanView["plan"]): string {
  if (plan.mode === "fresh") return "This device is new.";
  if (plan.kept.some((k) => k.label.startsWith("Wi-Fi networks already")))
    return "This device is already set up, so its Wi-Fi is kept.";
  return "This device already has settings, so only what is missing is added.";
}

function isReadFirst(e: unknown) {
  return e instanceof Error && e.message.toLowerCase().includes("read this device first");
}

export function stageWord(status: string): string {
  switch (status) {
    case "applied":
      return "done";
    case "applying":
      return "working";
    case "failed":
      return "failed";
    case "skipped":
      return "not needed";
    default:
      return "waiting";
  }
}

const securityWords: Record<string, string> = {
  psk2: "WPA2 password",
  "psk2+ccmp": "WPA2 password (AES)",
  "psk-mixed": "WPA2/WPA3 password",
  sae: "WPA3 password",
  "sae-mixed": "WPA2/WPA3 password",
  owe: "Open encrypted (OWE)",
  none: "Open (no password)",
};

const widthWords: Record<string, string> = {
  HT20: "20 MHz",
  HT40: "40 MHz",
  VHT20: "20 MHz",
  VHT40: "40 MHz",
  VHT80: "80 MHz",
  VHT160: "160 MHz",
  HE20: "20 MHz (Wi-Fi 6)",
  HE40: "40 MHz (Wi-Fi 6)",
  HE80: "80 MHz (Wi-Fi 6)",
  HE160: "160 MHz (Wi-Fi 6)",
};

// plainPlanValue turns a UCI value into the words a person reads in Simple mode. Expert keeps
// the raw value.
export function plainPlanValue(key: string, value: string): string {
  if (key.endsWith(".disabled")) return value === "1" ? "Off" : "On";
  if (key.endsWith(".encryption")) return securityWords[value] ?? value;
  if (key.endsWith(".htmode")) return widthWords[value] ?? value;
  if (
    (key.endsWith(".ra") || key.endsWith(".dhcpv6") || key.endsWith(".ndp")) &&
    value === "disabled"
  )
    return "Off";
  return plainSwitchValue(key, value);
}

export function groupItems(items: SetupItem[]): [string, SetupItem[]][] {
  const out: [string, SetupItem[]][] = [];
  for (const it of items) {
    const g = out.find(([name]) => name === it.group);
    if (g) g[1].push(it);
    else out.push([it.group, [it]]);
  }
  return out;
}

export default function SetupPreview({
  device,
  compact = false,
  inline = false,
  onDone,
  meshView: meshViewProp,
  hasCableLink,
  onOpenWifiLink,
  initialOpen = false,
  initialStep = 1,
  initialRun = null,
}: {
  device: Device;
  compact?: boolean;
  inline?: boolean;
  onDone?: () => void;
  meshView?: MeshView | null;
  hasCableLink?: boolean;
  onOpenWifiLink?: () => void;
  initialOpen?: boolean;
  initialStep?: number;
  initialRun?: SetupRun | null;
}) {
  const plain = usePlain();
  const netLinks = useOptionalNetworkState()?.state?.links;
  const [open, setOpen] = useState(inline || initialOpen);
  const [step, setStep] = useState(initialStep);
  const [country, setCountry] = useState("");
  const [ssid, setSsid] = useState("");
  const [name, setName] = useState(device.name);
  const [view, setView] = useState<SetupPlanView | null>(null);
  const [known, setKnown] = useState<SetupPlanView | null>(null);
  const [off, setOff] = useState<Record<string, boolean>>({});
  const [error, setError] = useState("");
  // The server plans from what it has stored; before the first read it says so, and a button
  // here reads the device (the same read as Devices > Refresh) instead of sending the person away.
  const [needsRead, setNeedsRead] = useState(false);
  const [busy, setBusy] = useState(false);
  const [ack, setAck] = useState(false);
  const [run, setRun] = useState<SetupRun | null>(initialRun);
  const [password, setPassword] = useState("");
  const [saved, setSaved] = useState(false);
  const [router, setRouter] = useState("");
  const [fetchedMeshView, setFetchedMeshView] = useState<MeshView | null>(null);
  const [wifiLinkOpen, setWifiLinkOpen] = useState(false);
  const answers = useRef<Record<string, string>>({});
  const noun = device.role === "router" ? "router" : "access point";
  const effectiveMeshView = meshViewProp !== undefined ? meshViewProp : fetchedMeshView;
  const showNoCableLinkCard =
    isMeshNode(device, effectiveMeshView) &&
    wifiLinkGateOpen(effectiveMeshView) &&
    apHasNoCable(device.id, netLinks, effectiveMeshView, hasCableLink);

  useEffect(() => {
    if (!open || meshViewProp !== undefined) return;
    let live = true;
    void apiJSON<MeshView>(
      "/api/network/mesh",
      "GET",
      undefined,
      "Could not load Wi-Fi link readiness",
    )
      .then((mv) => {
        if (live) setFetchedMeshView(mv);
      })
      .catch(() => {});
    return () => {
      live = false;
    };
  }, [open, device.role, meshViewProp]);

  const next = nextApProfile(known);
  // The first look with no answers says "ssid" is still needed when the device has no named,
  // switched-on Wi-Fi network (a fresh access point ships with its networks off).
  const noWifiYet = Boolean(known?.plan.needs.includes("ssid"));
  function ask(answers: Record<string, string>) {
    return apiJSON<SetupPlanView>(
      "/api/devices/" + device.id + "/setup-plan",
      "POST",
      answers,
      "Could not build the plan",
    );
  }
  async function openCard() {
    setOpen(true);
    setStep(1);
    if (device.role === "router") return;
    try {
      // A first look with no answers: only to learn what the other access points agree on.
      setKnown(await ask({ name: device.name, address: device.address }));
    } catch (e) {
      setKnown(null);
      if (isReadFirst(e)) setNeedsRead(true);
    }
  }
  async function readDevice() {
    setBusy(true);
    setError("");
    try {
      await apiJSON(
        "/api/devices/" + device.id + "/refresh",
        "POST",
        {},
        "Could not read the device",
      );
      setNeedsRead(false);
      await openCard();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not read the device.");
    } finally {
      setBusy(false);
    }
  }
  useEffect(() => {
    if (!inline) return;
    void openCard();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [inline, device.id]);
  async function preview() {
    setBusy(true);
    setError("");
    try {
      answers.current = {
        country: next ? next.country : country.trim().toUpperCase(),
        ssid: ssid.trim() || (next?.ssids[0] ?? ""),
        name: name.trim(),
        address: device.address,
        ...(router.trim() ? { gateway_dns: router.trim() } : {}),
      };
      const v = await ask(answers.current);
      setView(v);
      setOff({});
      setStep(2);
    } catch (e) {
      if (isReadFirst(e)) setNeedsRead(true);
      setError(e instanceof Error ? e.message : "Could not build the plan.");
    } finally {
      setBusy(false);
    }
  }
  async function apply() {
    setBusy(true);
    setError("");
    try {
      const r = await apiJSON<{ run: SetupRun; passphrase?: string }>(
        "/api/devices/" + device.id + "/setup-apply",
        "POST",
        {
          ...answers.current,
          skip: Object.keys(off).filter((k) => off[k]),
          // The checkbox is hidden when only the name changes; the server still wants the flag.
          acknowledge_disruption: ack || !planNeedsAck(view?.plan.items ?? [], off),
        },
        "Could not start the setup",
      );
      setPassword(r.passphrase ?? "");
      setSaved(false);
      setRun(r.run);
      setStep(3);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not start the setup.");
    } finally {
      setBusy(false);
    }
  }
  // The latest run with its Undo state: read on mount (device page card) and again when a run ends.
  const [lastRun, setLastRun] = useState<SetupRun | null>(null);
  const [justUndone, setJustUndone] = useState(false);
  const [closeNote, setCloseNote] = useState(false);
  function loadLastRun(wantId?: number) {
    void apiJSON<SetupRun[]>(
      "/api/devices/" + device.id + "/setup-runs",
      "GET",
      undefined,
      "Could not read the setup",
    )
      .then((runs) => {
        setLastRun(runs.find((x) => x.status !== "applying") ?? null);
        const mine = wantId ? runs.find((x) => x.id === wantId) : undefined;
        if (mine) setRun(mine);
      })
      .catch(() => undefined);
  }
  useEffect(() => {
    loadLastRun();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [device.id]);
  const runEnded = run && run.status !== "applying" ? run.id : 0;
  const runHasUndoInfo = run?.can_undo !== undefined;
  useEffect(() => {
    if (runEnded && !runHasUndoInfo) loadLastRun(runEnded);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [runEnded, runHasUndoInfo]);
  // Follow the run until it ends. The server keeps going if this window is closed.
  useEffect(() => {
    if (!run || run.status !== "applying") return;
    let alive = true;
    const t = setInterval(() => {
      void apiJSON<SetupRun[]>(
        "/api/devices/" + device.id + "/setup-runs",
        "GET",
        undefined,
        "Could not read the setup",
      )
        .then((runs) => {
          if (!alive) return;
          const mine = runs.find((x) => x.id === run.id);
          if (mine) setRun(mine);
        })
        .catch(() => undefined);
    }, 2000);
    return () => {
      alive = false;
      clearInterval(t);
    };
  }, [run, device.id]);
  const needsRouter = Boolean(view?.plan.needs.includes("router"));
  const kept = view ? view.plan.items.filter((i) => !off[i.key]).length : 0;
  const stepsBody = (
    <>
      {step === 1 && (
        <>
          {next ? (
            <Callout tone="info" title="Copying your network">
              Country {next.country}
              {next.ssids.length > 0 && ", Wi-Fi " + next.ssids.join(", ")}, taken from your other
              access points. Their settings and passwords are not touched.
            </Callout>
          ) : (
            <Field
              label="Country code"
              help="Two letters, like GB or US. It sets the legal Wi-Fi power and channels."
            >
              <TextInput value={country} onChange={setCountry} placeholder="GB" />
            </Field>
          )}
          {(!next || noWifiYet) && (
            <Field
              label="Wi-Fi name"
              help={
                noWifiYet
                  ? "This device has no Wi-Fi network yet. Type the name your devices will see. The password is made for you."
                  : "Leave empty to keep the one it has. The Wi-Fi password is never asked here."
              }
            >
              <TextInput value={ssid} onChange={setSsid} placeholder={next?.ssids[0] ?? ""} />
            </Field>
          )}
          <Field label="Name of this device" help="Used as its name on the network.">
            <TextInput value={name} onChange={setName} />
          </Field>
          {known?.plan.needs.includes("router") && (
            <Field
              label="Router address"
              help="No router is known yet. This access point uses it as gateway and for names."
            >
              <TextInput value={router} onChange={setRouter} placeholder="192.168.1.1" />
            </Field>
          )}
          {needsRead ? (
            <Callout tone="info" title="Read this device first">
              <p>OpenManage plans from what it has stored, and it has not read this device yet.</p>
              <Button size="sm" variant="primary" busy={busy} onClick={() => readDevice()}>
                Read this device now
              </Button>
            </Callout>
          ) : (
            error && <Callout tone="warn">{error}</Callout>
          )}
          <div className="modal-actions">
            <Button
              onClick={() => {
                setOpen(false);
                onDone?.();
              }}
            >
              Cancel
            </Button>
            <Button variant="primary" busy={busy} onClick={() => preview()}>
              See the plan
            </Button>
          </div>
        </>
      )}
      {step === 2 && view && (
        <>
          {view.plan.blocked.map((b) => (
            <Callout key={b} tone="error">
              {b}
            </Callout>
          ))}
          {view.plan.needs.length > 0 && (
            <Callout tone="warn" title="Still needed before you can apply">
              <ul>
                {view.plan.needs.map((n) => (
                  <li key={n}>{needsText(n)}</li>
                ))}
              </ul>
            </Callout>
          )}
          {view.conflicts.map((c) => (
            <Callout key={c} tone="warn">
              {c}
            </Callout>
          ))}
          <p className="muted">
            {modeLine(view.plan)} {kept} of {view.plan.items.length} changes ticked.
          </p>
          {groupItems(view.plan.items).map(([group, items]) => (
            <section key={group} className="setup-group">
              <h3>{group}</h3>
              {items.map((it) => (
                <Checkbox
                  key={it.key}
                  checked={!off[it.key]}
                  onChange={(v) => setOff({ ...off, [it.key]: !v })}
                  label={
                    <span>
                      {it.label}:{" "}
                      <b>
                        {it.sealed
                          ? "asked when applying"
                          : plain
                            ? plainPlanValue(it.key, it.after)
                            : it.after}
                      </b>
                      {it.before && !it.sealed && (
                        <span className="muted">
                          {it.before === it.after
                            ? " (unchanged)"
                            : plain
                              ? ` (was ${plainPlanValue(it.key, it.before)})`
                              : ` (now ${it.before})`}
                        </span>
                      )}
                    </span>
                  }
                  help={it.reason}
                />
              ))}
            </section>
          ))}
          {next && !view.profile?.Roaming11r && (
            <Callout tone="info" title="Fast roaming">
              Phones move between access points faster when all of them use fast roaming. That is a
              separate choice for your other access points and is not changed here.
            </Callout>
          )}
          {view.plan.notes.map((n) => (
            <p key={n} className="muted">
              {n}
            </p>
          ))}
          {needsRouter && (
            <Callout tone="warn" title="Router address needed">
              Go back and type your router's address.
            </Callout>
          )}
          {planTouchesWifi(view.plan.items, off) && (
            <Callout tone="warn" title="Wi-Fi restarts">
              Phones and computers on this access point's Wi-Fi reconnect once. A new password is
              made for each new network and shown to you once.
            </Callout>
          )}
          {planNeedsAck(view.plan.items, off) && (
            <Checkbox
              checked={ack}
              onChange={setAck}
              label={
                planTouchesWifi(view.plan.items, off)
                  ? "I understand the Wi-Fi restarts and devices reconnect"
                  : "I understand the network restarts briefly and devices reconnect"
              }
            />
          )}
          {error && <Callout tone="error">{error}</Callout>}
          <div className="modal-actions">
            <Button onClick={() => setStep(1)}>Back</Button>
            <Button
              variant="primary"
              busy={busy}
              disabled={
                (planNeedsAck(view.plan.items, off) && !ack) ||
                kept === 0 ||
                view.plan.blocked.length > 0 ||
                view.plan.needs.length > 0
              }
              onClick={() => apply()}
            >
              Apply {kept} changes
            </Button>
          </div>
        </>
      )}
      {step === 3 && run && (
        <>
          {run.status !== "applying" && !run.undone && (
            <Callout tone={runHeadline(run).tone}>
              {runHeadline(run).text}
              {run.status !== "done" && " " + run.detail}
            </Callout>
          )}
          <ol className="setup-stages">
            {run.stages.map((st) => (
              <li key={st.name}>
                <b>{st.name}</b>: {stageWord(st.status)}
                {st.detail && <span className="muted"> ({st.detail})</span>}
              </li>
            ))}
          </ol>
          {closeNote && !saved && password && passwordApplied(run) && (
            <Callout tone="warn" title="Save the Wi-Fi password first">
              It is shown once and OpenManage does not keep it. Tick that you saved it, then close.
            </Callout>
          )}
          {setupUndoOffered(run) && (
            <Callout tone="info" title="Not what you wanted?">
              <p>Undo puts the device back as it was before this setup.</p>
              <SetupUndo
                deviceId={device.id}
                deviceName={device.name}
                run={run}
                onFinished={() => loadLastRun(run.id)}
              />
            </Callout>
          )}
          {run.undone && (
            <Callout tone="ok" title="Setup undone">
              The device is back as it was before this setup. The Wi-Fi password made for it is
              gone.
            </Callout>
          )}
          {password && passwordApplied(run) && !run.undone && (
            <>
              <h3>Wi-Fi password</h3>
              <p className="muted">
                Shown once. OpenManage does not keep it. Save it before you close this.
              </p>
              <SecretOnceCard value={password} saved={saved} onSaved={setSaved} />
            </>
          )}
          {password && run.status !== "applying" && !run.undone && !passwordApplied(run) && (
            <Callout tone="warn" title="No Wi-Fi password was set">
              The Wi-Fi step did not finish, so the password made for this run was not put on the
              device and is discarded. A new one is made when you try again.
              {failedStage(run) && (
                <>
                  {" "}
                  Failed step: <b>{failedStage(run)?.name}</b>
                  {failedStage(run)?.detail ? " (" + failedStage(run)?.detail + ")" : ""}.
                </>
              )}
            </Callout>
          )}
          {(run.status === "done" || run.status === "partial") && showNoCableLinkCard && (
            <Card
              icon={<Wifi size={16} aria-hidden="true" />}
              tone="violet"
              title="This access point has no cable. Link it by Wi-Fi?"
              subtitle="Use a cable if you can — wired links are faster and steadier."
              action={
                <Button
                  size="sm"
                  disabled={Boolean(password && passwordApplied(run) && !run.undone && !saved)}
                  onClick={() => {
                    setOpen(false);
                    setRun(null);
                    setPassword("");
                    if (onOpenWifiLink) onOpenWifiLink();
                    else setWifiLinkOpen(true);
                  }}
                >
                  Link by Wi-Fi
                </Button>
              }
            >
              <p className="muted">
                If no Ethernet cable reaches this spot, use a temporary setup cable to link{" "}
                {device.name} wirelessly.
              </p>
            </Card>
          )}
          <div className="modal-actions">
            {(run.status === "failed" || run.status === "partial") && (
              <Button
                onClick={() => {
                  setRun(null);
                  setPassword("");
                  setSaved(false);
                  setStep(1);
                }}
              >
                Back to the questions
              </Button>
            )}
            <Button
              variant="primary"
              disabled={Boolean(password && passwordApplied(run) && !run.undone && !saved)}
              onClick={() => {
                setOpen(false);
                setRun(null);
                setPassword("");
                loadLastRun();
                onDone?.();
              }}
            >
              Done
            </Button>
          </div>
        </>
      )}
    </>
  );

  if (inline) {
    return <div className="mesh-handoff-inline">{stepsBody}</div>;
  }

  return (
    <>
      <Card
        icon={<Wand2 size={17} />}
        tone="violet"
        title={"Set up this " + noun}
        subtitle={
          compact
            ? "Uses what was already read."
            : "See the best settings for it, with a reason for each, then apply them."
        }
        action={
          <Button size="sm" onClick={() => openCard()}>
            See the plan
          </Button>
        }
      >
        {!open && lastRun && setupUndoOffered(lastRun) && (
          <div className="ui-inline-actions">
            <span className="muted">Last setup can be undone.</span>
            <SetupUndo
              deviceId={device.id}
              deviceName={device.name}
              run={lastRun}
              size="sm"
              onFinished={(o) => {
                if (o.ok) setJustUndone(true);
                loadLastRun();
              }}
            />
          </div>
        )}
        {!open && justUndone && !setupUndoOffered(lastRun) && (
          <Callout tone="ok">Setup undone. The device is back as it was.</Callout>
        )}
        <p className="muted">
          {compact
            ? "Nothing changes until you press Apply."
            : "OpenManage uses what it has already read from the device. Read the device first if you have not. Nothing changes until you press Apply."}
        </p>
      </Card>
      {open && (
        <FlowShell
          eyebrow="SET UP"
          title={"Set up this " + noun}
          subtitle={device.name}
          art={<DeviceArt kind={artKind(device.role, device.model)} size={72} />}
          steps={["A few questions", "The plan", "Applying"]}
          footer={
            step < 3
              ? "Nothing changes on the device until you press Apply."
              : run?.undone
                ? "The setup was undone. You can close this."
                : "You can close this once the password is saved. The setup keeps running on the server."
          }
          step={step}
          dirty={step < 3 && (step > 1 || Boolean(country || ssid))}
          onClose={() => {
            if (password && passwordApplied(run) && !run?.undone && !saved) {
              // The password is shown once; do not lose it. Say why the window stays open.
              setCloseNote(true);
              return;
            }
            setOpen(false);
            setRun(null);
            setPassword("");
            loadLastRun();
          }}
        >
          {stepsBody}
        </FlowShell>
      )}
      {wifiLinkOpen && !onOpenWifiLink && (
        <WifiLinkFlow
          device={device}
          initialMeshView={effectiveMeshView}
          onClose={() => setWifiLinkOpen(false)}
        />
      )}
    </>
  );
}
