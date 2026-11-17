import { useState } from "react";
import { Wand2 } from "lucide-react";
import { apiJSON } from "../api";
import type { Device } from "../types";
import { Button, Callout, Card, Checkbox, Field, FlowShell, TextInput } from "./ui";
import { DeviceArt, artKind } from "./ui/DeviceArt";

// "Set up this access point" (OB1, preview only). Up to a few questions, then the plan OpenManage
// would make, item by item, each with a reason and a tick. The plan is built on the server from
// what is STORED; this card sends answers only (no password field exists) and changes nothing on
// the device. Applying stays off until lab proof (docs/one-button-setup.md, lab gate).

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

export function groupItems(items: SetupItem[]): [string, SetupItem[]][] {
  const out: [string, SetupItem[]][] = [];
  for (const it of items) {
    const g = out.find(([name]) => name === it.group);
    if (g) g[1].push(it);
    else out.push([it.group, [it]]);
  }
  return out;
}

export default function SetupPreview({ device }: { device: Device }) {
  const [open, setOpen] = useState(false);
  const [step, setStep] = useState(1);
  const [country, setCountry] = useState("");
  const [ssid, setSsid] = useState("");
  const [name, setName] = useState(device.name);
  const [view, setView] = useState<SetupPlanView | null>(null);
  const [known, setKnown] = useState<SetupPlanView | null>(null);
  const [off, setOff] = useState<Record<string, boolean>>({});
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const noun = device.role === "router" ? "router" : "access point";

  const next = nextApProfile(known);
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
    } catch {
      setKnown(null);
    }
  }
  async function preview() {
    setBusy(true);
    setError("");
    try {
      const v = await ask({
        country: next ? next.country : country.trim().toUpperCase(),
        ssid: next ? (next.ssids[0] ?? "") : ssid.trim(),
        name: name.trim(),
        address: device.address,
      });
      setView(v);
      setOff({});
      setStep(2);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not build the plan.");
    } finally {
      setBusy(false);
    }
  }
  const kept = view ? view.plan.items.filter((i) => !off[i.key]).length : 0;
  return (
    <>
      <Card
        icon={<Wand2 size={17} />}
        tone="violet"
        title={"Set up this " + noun}
        subtitle="See the best settings for it, with a reason for each. Nothing is changed."
        action={
          <Button size="sm" onClick={() => void openCard()}>
            See the plan
          </Button>
        }
      >
        <p className="muted">
          OpenManage uses what it has already read from the device. Read the device first if you
          have not.
        </p>
      </Card>
      {open && (
        <FlowShell
          eyebrow="SET UP"
          title={"Set up this " + noun}
          subtitle={device.name}
          art={<DeviceArt kind={artKind(device.role, device.model)} size={72} />}
          steps={["A few questions", "The plan"]}
          footer="Nothing changes on the device. This only shows the plan."
          step={step}
          dirty={step > 1 || Boolean(country || ssid)}
          onClose={() => setOpen(false)}
        >
          {step === 1 && (
            <>
              {next ? (
                <Callout tone="info" title="Copying your network">
                  Country {next.country}
                  {next.ssids.length > 0 && ", Wi-Fi " + next.ssids.join(", ")}, taken from your
                  other access points. Their settings and passwords are not touched.
                </Callout>
              ) : (
                <>
                  <Field
                    label="Country code"
                    help="Two letters, like GB or US. It sets the legal Wi-Fi power and channels."
                  >
                    <TextInput value={country} onChange={setCountry} placeholder="GB" />
                  </Field>
                  <Field
                    label="Wi-Fi name"
                    help="Leave empty to keep the one it has. The Wi-Fi password is never asked here."
                  >
                    <TextInput value={ssid} onChange={setSsid} />
                  </Field>
                </>
              )}
              <Field label="Name of this device" help="Used as its name on the network.">
                <TextInput value={name} onChange={setName} />
              </Field>
              {error && <Callout tone="warn">{error}</Callout>}
              <div className="modal-actions">
                <Button onClick={() => setOpen(false)}>Cancel</Button>
                <Button variant="primary" busy={busy} onClick={() => void preview()}>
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
                <Callout tone="info" title="Still needed">
                  {view.plan.needs.join(" ")}
                </Callout>
              )}
              {view.conflicts.map((c) => (
                <Callout key={c} tone="warn">
                  {c}
                </Callout>
              ))}
              <p className="muted">
                {view.plan.mode === "adopt"
                  ? "This device is already set up, so its Wi-Fi is kept."
                  : "This device is new."}{" "}
                {kept} of {view.plan.items.length} changes ticked.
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
                          {it.label}: <b>{it.sealed ? "asked when applying" : it.after}</b>
                          {it.before && !it.sealed && (
                            <span className="muted"> (now {it.before})</span>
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
                  Phones move between access points faster when all of them use fast roaming. That
                  is a separate choice for your other access points and is not changed here.
                </Callout>
              )}
              {view.plan.notes.map((n) => (
                <p key={n} className="muted">
                  {n}
                </p>
              ))}
              <Callout tone="info" title="Applying is not turned on yet">
                OpenManage shows what it would do, but does not change devices this way until it has
                been proved on a test device.
              </Callout>
              <div className="modal-actions">
                <Button onClick={() => setStep(1)}>Back</Button>
                <Button variant="primary" disabled title="Not turned on yet">
                  Apply {kept} changes
                </Button>
              </div>
            </>
          )}
        </FlowShell>
      )}
    </>
  );
}
