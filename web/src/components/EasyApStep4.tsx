import type {
  Device,
  FirstContactFindFallback,
  FirstContactFoundDevice,
  FirstContactPlan,
} from "../types";
import { useEffect, useState } from "react";
import { apiJSON } from "../api";
import {
  adoptedDeviceName,
  extractOmApHostname,
  formatFoundSentence,
  formatKeepAddressLine,
  foundDeviceName,
} from "./firstContactHelpers";
import { Button, Callout, CopyBlock, Field, TextInput } from "./ui";
import { ACCESS_WORDS } from "./deviceAccessWords";
import { SecretOnceCard } from "./ui/SecretOnceCard";
import { DeviceArt, artKind } from "./ui/DeviceArt";

export type CheckStep = { key: string; label: string; ok: boolean; reason?: string };

// A factory-fresh device has an empty root password: offer to set a strong one, shown once.
function RootPasswordPrompt({ deviceId }: { deviceId: string }) {
  const [state, setState] = useState<"checking" | "none" | "needed" | "failed" | "done">(
    "checking",
  );
  const [password, setPassword] = useState("");
  const [saved, setSaved] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  const [tries, setTries] = useState(0);
  const [damaged, setDamaged] = useState(false);
  useEffect(() => {
    let live = true;
    apiJSON<{ password_set: boolean; password_file_damaged?: boolean }>(
      "/api/first-contact/root-password",
      "POST",
      { device_id: deviceId },
      "Could not check the device password.",
    )
      .then((r) => {
        if (!live) return;
        setDamaged(!!r.password_file_damaged);
        setState(r.password_set ? "none" : "needed");
      })
      .catch(() => live && setState("failed"));
    return () => {
      live = false;
    };
  }, [deviceId, tries]);

  async function setIt() {
    setBusy(true);
    setErr("");
    try {
      const r = await apiJSON<{ password_set: boolean; password?: string; warning?: string }>(
        "/api/first-contact/root-password",
        "POST",
        { device_id: deviceId, set: true },
        "Could not set the device password.",
      );
      if (r.password) setPassword(r.password);
      if (r.warning) setErr(r.warning);
      setState("done");
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Could not set the device password.");
    } finally {
      setBusy(false);
    }
  }

  if (state === "failed") {
    return (
      <Callout tone="warn" title="Could not check the device password">
        <p>
          A new device may still have no password. Check again, or set one in the device web page
          (System, then Administration).
        </p>
        <Button
          variant="secondary"
          onClick={() => {
            setState("checking");
            setTries((n) => n + 1);
          }}
        >
          Check again
        </Button>
      </Callout>
    );
  }
  if (state === "needed" && damaged) {
    return (
      <Callout tone="warn" title={ACCESS_WORDS.damagedTitle}>
        <p>{ACCESS_WORDS.damagedText} OpenManage shows it once and never stores it.</p>
        {err && <p>{err}</p>}
        <Button variant="primary" busy={busy} onClick={() => void setIt()}>
          Make a new password
        </Button>
      </Callout>
    );
  }
  if (state === "needed") {
    return (
      <Callout tone="warn" title="This device has no password yet">
        <p>
          A new OpenWrt device lets anyone on your network sign in to its web page. Set a password
          now. OpenManage makes a strong one and shows it once. It never stores it. Management keeps
          using its key.
        </p>
        {err && <p>{err}</p>}
        <Button variant="primary" busy={busy} onClick={() => void setIt()}>
          Set a password for me
        </Button>
      </Callout>
    );
  }
  if (state === "done" && password) {
    return (
      <Callout tone="ok" title="Device password set. Save it now">
        <p>
          Use it with the user name <code>root</code> on the device web page. It is not shown again.
        </p>
        {err && <p>{err}</p>}
        <SecretOnceCard value={password} saved={saved} onSaved={setSaved} />
      </Callout>
    );
  }
  return null;
}

export default function EasyApStep4({
  plan,
  simple,
  found,
  selectedMac,
  onSelectMac,
  fallbackMode,
  scannedSubnet = "",
  reAdoptOffer = null,
  onReAdopt,
  onDismissReAdopt,
  subnetInput = "",
  onSubnetInputChange,
  onSubmitSubnet,
  onSwitchToTypeAddress,
  findBusy = false,
  adopted,
  adoptBusy,
  manualAddress,
  onManualAddressChange,
  manualAsked,
  check,
  checkBusy,
  error,
  onAdopt,
  onRejectOne,
  onRejectAll,
  onManualCheck,
  onManualReady,
  onBackToSearch,
  onFinishAdopted,
}: {
  plan: FirstContactPlan;
  simple: boolean;
  found: FirstContactFoundDevice[];
  selectedMac: string;
  onSelectMac: (mac: string) => void;
  fallbackMode: FirstContactFindFallback | null;
  scannedSubnet?: string;
  reAdoptOffer?: FirstContactFoundDevice | null;
  onReAdopt?: (d: FirstContactFoundDevice) => void;
  onDismissReAdopt?: () => void;
  subnetInput?: string;
  onSubnetInputChange?: (subnet: string) => void;
  onSubmitSubnet?: () => void;
  onSwitchToTypeAddress?: () => void;
  findBusy?: boolean;
  adopted: { device: Device; found?: FirstContactFoundDevice; warning?: string } | null;
  adoptBusy: boolean;
  manualAddress: string;
  onManualAddressChange: (addr: string) => void;
  manualAsked: boolean;
  check: { ok: boolean; steps: CheckStep[] } | null;
  checkBusy: boolean;
  error: string;
  onAdopt: (d: FirstContactFoundDevice) => void;
  onRejectOne: (mac: string) => void;
  onRejectAll: (macs: string[]) => void;
  onManualCheck: () => void;
  onManualReady: () => void;
  onBackToSearch: () => void;
  onFinishAdopted: () => void;
}) {
  if (adopted) {
    const keepLine = formatKeepAddressLine(adopted.device, adopted.found);
    const name = adoptedDeviceName(adopted, plan);
    return (
      <div className="ui-stack">
        <h3 className="easy-step-title">Access point added</h3>
        <Callout tone="ok" title={name}>
          {name} at <code>{adopted.device.address}</code> is enrolled and ready for access point
          setup.
        </Callout>

        <RootPasswordPrompt deviceId={adopted.device.id} />

        {adopted.warning && (
          <Callout tone="warn" title="Setup key check">
            {adopted.warning}
          </Callout>
        )}

        {!simple && (
          <div className="easy-keep-address">
            <h4>Keep this address</h4>
            <p className="muted">
              Optional: reserve this MAC in your main router's DHCP settings so it keeps the same IP
              address.
            </p>
            <CopyBlock tabs={[{ key: "keep", label: "Keep this address", text: keepLine }]} />
          </div>
        )}

        <div className="modal-actions">
          <Button variant="primary" onClick={onFinishAdopted}>
            Continue to AP setup
          </Button>
        </div>
      </div>
    );
  }

  if (fallbackMode === "need_subnet") {
    return (
      <>
        <h3 className="easy-step-title">Tell us your network range</h3>
        {scannedSubnet && (
          <Callout tone="info" title={`Nothing answered in ${scannedSubnet}`}>
            That was only a guess from your known devices. The new device may be on another range,
            for example if your router uses 192.168.2.x or 10.0.0.x.
          </Callout>
        )}
        <Field
          label="What network range does the new device use? (for example, 192.168.2.0/24)"
          help={
            scannedSubnet
              ? "Look at your router's device list or its LAN settings. OpenManage searches from the computer it runs on, so that computer must reach this range."
              : "OpenManage could not detect your router's address range automatically."
          }
        >
          <TextInput
            value={subnetInput}
            onChange={(v) => onSubnetInputChange?.(v)}
            placeholder="192.168.1.0/24"
            maxLength={32}
          />
        </Field>
        {onSwitchToTypeAddress && (
          <div className="easy-subnet-alt">
            <Button variant="link" linkTone="primary" onClick={onSwitchToTypeAddress}>
              Type the device's address instead
            </Button>
          </div>
        )}
        {error && <Callout tone="warn">{error}</Callout>}
        <div className="modal-actions">
          <Button onClick={onBackToSearch}>Back</Button>
          <Button
            variant="primary"
            busy={findBusy}
            disabled={!subnetInput.trim()}
            onClick={() => onSubmitSubnet?.()}
          >
            Search that network
          </Button>
        </div>
      </>
    );
  }

  if (fallbackMode === "type_address") {
    const apHostname = extractOmApHostname(plan);
    return (
      <>
        <h3 className="easy-step-title">Find it in your router's list</h3>
        <p>
          Find it by name <code>{apHostname}</code> in your router's device list, then type its
          address.
        </p>
        <Field
          label="Access point address"
          help="Enter the IPv4 address your router gave this device."
        >
          <TextInput
            value={manualAddress}
            onChange={onManualAddressChange}
            placeholder="192.168.1.37"
            maxLength={45}
          />
        </Field>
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
          <Button onClick={onBackToSearch}>Back</Button>
          <Button
            variant="secondary"
            busy={checkBusy}
            disabled={!manualAddress.trim()}
            onClick={onManualCheck}
          >
            {manualAsked ? "Check again" : "Check"}
          </Button>
          <Button variant="primary" disabled={!check?.ok} onClick={onManualReady}>
            Add this device
          </Button>
        </div>
      </>
    );
  }

  if (found.length === 1) {
    const d = found[0];
    return (
      <>
        <h3 className="easy-step-title">Found a new device</h3>
        <p className="easy-found-lead">{formatFoundSentence(d)}</p>
        <div className="easy-found-card">
          <DeviceArt kind={artKind("access_point", d.model)} state="online" size={56} />
          <dl className="ui-dl">
            <div>
              <dt>Model</dt>
              <dd>{d.model || "OpenWrt access point"}</dd>
            </div>
            <div>
              <dt>Name</dt>
              <dd>
                <code>{foundDeviceName(d, plan)}</code>
              </dd>
            </div>
            <div>
              <dt>Address</dt>
              <dd>
                <code>{d.address}</code>
              </dd>
            </div>
            <div>
              <dt>MAC</dt>
              <dd>
                <code>{d.mac}</code>
              </dd>
            </div>
            {!simple && d.host_key_fingerprint && (
              <div>
                <dt>Host key</dt>
                <dd>
                  <code>{d.host_key_fingerprint}</code>
                </dd>
              </div>
            )}
          </dl>
        </div>
        {reAdoptOffer && (
          <Callout tone="warn" title="This device is already in OpenManage">
            <p>
              It has the same hardware address as a device you manage, so it was probably factory
              reset. Reconnect it to the old record to keep its name, backups and history.
            </p>
            <div className="modal-actions">
              <Button onClick={() => onDismissReAdopt?.()}>Cancel</Button>
              <Button variant="primary" busy={adoptBusy} onClick={() => onReAdopt?.(reAdoptOffer)}>
                Reconnect and keep backups
              </Button>
            </div>
          </Callout>
        )}
        {error && <Callout tone="warn">{error}</Callout>}
        <div className="modal-actions">
          <Button disabled={adoptBusy} onClick={() => onRejectOne(d.mac)}>
            This is not mine
          </Button>
          <Button variant="primary" busy={adoptBusy} onClick={() => onAdopt(d)}>
            Add it
          </Button>
        </div>
      </>
    );
  }

  if (found.length > 1) {
    return (
      <>
        <h3 className="easy-step-title">Choose your new access point</h3>
        <p className="muted">
          More than one prepared device answered. Pick yours, then tap Add it.
        </p>
        <div className="easy-found-list">
          {found.map((d) => {
            const picked = selectedMac === d.mac;
            return (
              <div key={d.mac} className={"easy-found-card" + (picked ? " selected" : "")}>
                <DeviceArt kind={artKind("access_point", d.model)} state="online" size={48} />
                <div className="easy-found-meta">
                  <b>{d.model || "OpenWrt access point"}</b>
                  <span className="muted">
                    {foundDeviceName(d, plan)} · <code>{d.address}</code> · <code>{d.mac}</code>
                  </span>
                  {!simple && d.host_key_fingerprint && (
                    <small className="muted">
                      <code>{d.host_key_fingerprint}</code>
                    </small>
                  )}
                </div>
                {picked ? (
                  <Button
                    variant="primary"
                    busy={adoptBusy}
                    ariaLabel={`Add it: ${d.hostname || d.address} (${d.mac})`}
                    onClick={() => onAdopt(d)}
                  >
                    Add it
                  </Button>
                ) : (
                  <Button
                    variant="secondary"
                    disabled={adoptBusy}
                    ariaLabel={`Choose ${d.hostname || d.address} (${d.mac})`}
                    onClick={() => onSelectMac(d.mac)}
                  >
                    Choose
                  </Button>
                )}
              </div>
            );
          })}
        </div>
        {reAdoptOffer && (
          <Callout tone="warn" title="This device is already in OpenManage">
            <p>
              It has the same hardware address as a device you manage, so it was probably factory
              reset. Reconnect it to the old record to keep its name, backups and history.
            </p>
            <div className="modal-actions">
              <Button onClick={() => onDismissReAdopt?.()}>Cancel</Button>
              <Button variant="primary" busy={adoptBusy} onClick={() => onReAdopt?.(reAdoptOffer)}>
                Reconnect and keep backups
              </Button>
            </div>
          </Callout>
        )}
        {error && <Callout tone="warn">{error}</Callout>}
        <div className="modal-actions">
          <Button disabled={adoptBusy} onClick={() => onRejectAll(found.map((d) => d.mac))}>
            None of these are mine
          </Button>
        </div>
      </>
    );
  }

  return (
    <>
      <h3 className="easy-step-title">No device selected</h3>
      <p className="muted">Return to the search step to look for your access point again.</p>
      <div className="modal-actions">
        <Button variant="primary" onClick={onBackToSearch}>
          Back to search
        </Button>
      </div>
    </>
  );
}
