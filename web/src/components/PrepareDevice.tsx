import { useEffect, useState } from "react";
import { Check, Copy } from "lucide-react";
import { apiJSON } from "../api";
import {
  Button,
  Callout,
  Disclosure,
  Field,
  FlowShell,
  Segmented,
  Select,
  Tabs,
  TextInput,
} from "./ui";
import { DeviceArt } from "./ui/DeviceArt";

// "Prepare a new device" (OB0b, docs/one-button-setup.md 6.1 path A). A brand-new OpenWrt device
// must get its own address before it joins the live network. OpenManage cannot log in yet, so the
// person runs one line, or pastes lines in the device web page. This flow only shows text the
// server built and then asks the device to answer; it writes to nothing.

export type FirstContactPlan = {
  role: string;
  address: string;
  netmask: string;
  gateway?: string;
  subnet: string;
  subnets: string[];
  needs_command: boolean;
  ssh_command?: string;
  block?: string;
  undo_command: string;
  luci_paths: { version: string; steps: string[]; verified: boolean }[];
  pc_warning: boolean;
  notes: string[];
};
type CheckStep = { key: string; label: string; ok: boolean; reason?: string };

export function CopyBlock({ text, label }: { text: string; label: string }) {
  const [copied, setCopied] = useState(false);
  async function copy() {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  }
  return (
    <div className="copy-block">
      <pre aria-label={label}>{text}</pre>
      <Button icon={copied ? <Check size={15} /> : <Copy size={15} />} onClick={copy}>
        {copied ? "Copied" : "Copy"}
      </Button>
    </div>
  );
}

export default function PrepareDevice({
  onClose,
  onReady,
}: {
  onClose: () => void;
  onReady: (address: string, role: "access_point" | "router") => void;
}) {
  const [step, setStep] = useState(1);
  const [role, setRole] = useState<"ap" | "router">("ap");
  const [address, setAddress] = useState("");
  const [gateway, setGateway] = useState("");
  const [subnet, setSubnet] = useState("");
  const [plan, setPlan] = useState<FirstContactPlan | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [way, setWay] = useState<"command" | "web">("command");
  const [version, setVersion] = useState("24.10");
  const [check, setCheck] = useState<{ ok: boolean; steps: CheckStep[] } | null>(null);
  const [asked, setAsked] = useState(false);

  function post<T>(path: string, body: unknown): Promise<T> {
    return apiJSON<T>(path, "POST", body, "Something went wrong. Try again.");
  }

  async function build() {
    setBusy(true);
    setError("");
    try {
      const p = await post<FirstContactPlan>("/api/first-contact/plan", {
        role,
        subnet: subnet || undefined,
        address: address || undefined,
        gateway: gateway || undefined,
      });
      setPlan(p);
      setAddress(p.address);
      if (!subnet && p.subnet) setSubnet(p.subnet);
      return p;
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not build the steps.");
      return null;
    } finally {
      setBusy(false);
    }
  }
  // Fill the address as soon as the role is known.
  useEffect(() => {
    setPlan(null);
    setAddress("");
    void (async () => {
      setBusy(true);
      setError("");
      try {
        const p = await post<FirstContactPlan>("/api/first-contact/plan", { role });
        setPlan(p);
        setAddress(p.address);
        setSubnet(p.subnet);
      } catch (e) {
        setError(e instanceof Error ? e.message : "Could not build the steps.");
      } finally {
        setBusy(false);
      }
    })();
    // post is stable in behaviour; only the role restarts the suggestion
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [role]);

  async function runCheck() {
    setBusy(true);
    setError("");
    try {
      setCheck(await post("/api/first-contact/check", { address: plan?.address ?? address }));
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not check.");
    } finally {
      setBusy(false);
    }
  }

  const luci = plan?.luci_paths.find((p) => p.version === version) ?? plan?.luci_paths[0];
  const skip = plan && !plan.needs_command;
  const steps = ["Questions", "Run it on the device", "Check"];
  return (
    <FlowShell
      eyebrow="NEW DEVICE"
      title="Prepare a new device"
      subtitle="Give a brand-new OpenWrt device its own address before it joins your network."
      art={<DeviceArt kind={role === "router" ? "router" : "ap-desk"} size={72} />}
      steps={steps}
      step={step}
      dirty={step > 1}
      onClose={onClose}
    >
      {step === 1 && (
        <>
          <Field label="What is it?">
            <Segmented
              label="Device kind"
              value={role}
              onChange={setRole}
              options={[
                { value: "ap", label: "Access point" },
                { value: "router", label: "Router" },
              ]}
            />
          </Field>
          {plan && plan.subnets.length > 1 && role === "ap" && (
            <Field label="Which network?">
              <Select
                value={subnet}
                onChange={(v) => {
                  setSubnet(v);
                  setAddress("");
                }}
                options={plan.subnets.map((s) => ({ value: s, label: s }))}
                ariaLabel="Network"
              />
            </Field>
          )}
          <Field
            label="Address for the new device"
            help={
              role === "ap"
                ? "Picked from your address plan: free, and outside the range your router hands out. Change it if you like."
                : "A fresh router stays at 192.168.1.1 unless you type another address."
            }
          >
            <TextInput value={address} onChange={setAddress} placeholder="192.168.1.20" />
          </Field>
          {role === "ap" && error && !plan && (
            <Field label="Your router's address" help="OpenManage does not know your network yet.">
              <TextInput value={gateway} onChange={setGateway} placeholder="192.168.1.1" />
            </Field>
          )}
          {error && <Callout tone="warn">{error}</Callout>}
          <div className="modal-actions">
            <Button onClick={onClose}>Cancel</Button>
            <Button
              variant="primary"
              busy={busy}
              disabled={!address}
              onClick={async () => {
                const p = await build();
                if (p) setStep(p.needs_command ? 2 : 3);
              }}
            >
              Next
            </Button>
          </div>
        </>
      )}
      {step === 2 && plan && (
        <>
          <Callout tone="info" title="Order">
            Connect the new device by cable to this PC only. Do not plug it into your network yet.
          </Callout>
          {plan.pc_warning && (
            <Callout tone="warn" title="Leave your home network first">
              Your home network uses the same range as a new device (192.168.1.x). Turn this PC's
              Wi-Fi off, or unplug its home cable, while it is cabled to the new device. Join your
              network again after step 4.
            </Callout>
          )}
          <Tabs
            label="How to run it"
            value={way}
            onChange={setWay}
            items={[
              { key: "command", label: "Command" },
              { key: "web", label: "In the device web page" },
            ]}
          />
          {way === "command" ? (
            <ol className="prep-steps">
              <li>Open a terminal on this PC (Windows: PowerShell. Mac and Linux: Terminal).</li>
              <li>
                Paste this one line and press Enter. If it asks to continue connecting, type yes. If
                it asks for a password, just press Enter: a new device has none.
                <CopyBlock text={plan.ssh_command ?? ""} label="Command" />
              </li>
              <li>Wait until the terminal says the connection closed.</li>
              <li>
                Unplug the device from this PC and plug it into your network. Wait two minutes.
              </li>
            </ol>
          ) : (
            <>
              <Field label="OpenWrt version on the device (shown at the bottom of its web page)">
                <Select
                  value={luci?.version ?? version}
                  onChange={setVersion}
                  options={plan.luci_paths.map((p) => ({ value: p.version, label: p.version }))}
                  ariaLabel="OpenWrt version"
                />
              </Field>
              {luci && !luci.verified && (
                <Callout tone="info">
                  This path has not been checked on a real {luci.version} device yet. If the menu
                  looks different, use the Command way.
                </Callout>
              )}
              <ol className="prep-steps">
                <li>
                  Copy these lines.
                  <CopyBlock text={plan.block ?? ""} label="Lines to paste" />
                </li>
                {luci?.steps.map((s) => (
                  <li key={s}>{s}</li>
                ))}
                <li>
                  Unplug the device from this PC and plug it into your network. Then open the same
                  box again, delete the lines you pasted, and click Submit.
                </li>
              </ol>
            </>
          )}
          <Disclosure title="Prepared it but changed your mind?">
            <p>
              This puts a device that was prepared but never added back to its factory address.
              Cable it to this PC only, then run:
            </p>
            <CopyBlock text={plan.undo_command} label="Undo command" />
          </Disclosure>
          <div className="modal-actions">
            <Button onClick={() => setStep(1)}>Back</Button>
            <Button variant="primary" onClick={() => setStep(3)}>
              I did this
            </Button>
          </div>
        </>
      )}
      {step === 3 && (
        <>
          {skip ? (
            <Callout tone="info" title="Nothing to run">
              {plan?.notes[0] ?? "This device can stay at its factory address."}
            </Callout>
          ) : (
            <p>
              Now OpenManage asks whether the device answers at <b>{plan?.address ?? address}</b>.
            </p>
          )}
          {check && (
            <ul className="prep-check">
              {check.steps.map((s) => (
                <li key={s.key} className={s.ok ? "ok" : "bad"}>
                  <b>{s.ok ? "Done: " : "Not yet: "}</b>
                  {s.label}
                  {!s.ok && s.reason && <div>{s.reason}</div>}
                </li>
              ))}
            </ul>
          )}
          {error && <Callout tone="warn">{error}</Callout>}
          <div className="modal-actions">
            <Button onClick={() => setStep(skip ? 1 : 2)}>Back</Button>
            {!skip && (
              <Button
                busy={busy}
                onClick={() => {
                  setAsked(true);
                  void runCheck();
                }}
              >
                {asked ? "Check again" : "Check"}
              </Button>
            )}
            <Button
              variant="primary"
              disabled={!skip && !check?.ok}
              onClick={() =>
                onReady(plan?.address ?? address, role === "router" ? "router" : "access_point")
              }
            >
              Add this device
            </Button>
          </div>
        </>
      )}
    </FlowShell>
  );
}
