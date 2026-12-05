import type { FirstContactAddressMode, FirstContactPlan } from "../types";
import type { DisconnectPlan } from "./firstContactHelpers";
import { LuciStartupShots } from "./LuciStartupShots";
import { Button, Callout, CopyBlock, Disclosure, Field, Segmented, Select } from "./ui";

export function AddressModeChoice({
  addressMode,
  busy,
  onChange,
}: {
  addressMode: FirstContactAddressMode;
  busy?: boolean;
  onChange: (mode: FirstContactAddressMode) => void;
}) {
  return (
    <div className="easy-mode-box">
      <Field label="Address mode (ap_address_mode)">
        <Segmented
          label="Address mode"
          value={addressMode}
          onChange={(v) => {
            if (!busy) onChange(v);
          }}
          options={[
            { value: "follow", label: "Follow router (recommended)" },
            { value: "static", label: "Static address" },
          ]}
        />
      </Field>
      <ul className="easy-mode-notes muted">
        <li>
          <b>Follow router:</b> gets its address from your router and re-finds it automatically if
          it moves.
        </li>
        <li>
          <b>Static address:</b> assigns one fixed address and keeps the classic 3-step manual
          check.
        </li>
      </ul>
    </div>
  );
}

export default function EasyApStep1({
  plan,
  simple,
  addressMode,
  onAddressModeChange,
  disconnect,
  overlapAnswer,
  onOverlapAnswer,
  secondPortOk,
  onSecondPortChange,
  version,
  onVersionChange,
  onWayChange,
  busy,
  error,
  onClose,
  onNext,
}: {
  plan: FirstContactPlan;
  simple: boolean;
  addressMode: FirstContactAddressMode;
  onAddressModeChange: (mode: FirstContactAddressMode) => void;
  disconnect: DisconnectPlan;
  overlapAnswer: "yes" | "no" | null;
  onOverlapAnswer: (ans: "yes" | "no") => void;
  secondPortOk: boolean;
  onSecondPortChange: (ok: boolean) => void;
  version: string;
  onVersionChange: (v: string) => void;
  onWayChange: (way: "command" | "web") => void;
  busy: boolean;
  error: string;
  onClose: () => void;
  onNext: () => void;
}) {
  const luci = plan.luci_paths.find((p) => p.version === version) ?? plan.luci_paths[0];
  const technicalLines = plan.block ?? plan.ssh_command ?? "";

  return (
    <>
      <h3 className="easy-step-title">Copy this line</h3>
      {!simple && (
        <AddressModeChoice addressMode={addressMode} busy={busy} onChange={onAddressModeChange} />
      )}

      {disconnect.needsOverlapQuestion && (
        <fieldset className="easy-question">
          <legend className="ui-field-label">
            Is this PC on a 192.168.1.x network (Wi-Fi or cable)?
          </legend>
          <p className="ui-field-help">
            A brand-new device starts at 192.168.1.1, so the PC must not be on that same range at
            the same time. Check this PC's network address if you are not sure. OpenManage cannot
            see it, because OpenManage may run on another computer.
          </p>
          <div className="easy-choice-row">
            <Button
              variant="secondary"
              ariaPressed={overlapAnswer === "yes"}
              className={overlapAnswer === "yes" ? "easy-picked" : ""}
              onClick={() => onOverlapAnswer("yes")}
            >
              Yes
            </Button>
            <Button
              variant="secondary"
              ariaPressed={overlapAnswer === "no"}
              className={overlapAnswer === "no" ? "easy-picked" : ""}
              onClick={() => onOverlapAnswer("no")}
            >
              No
            </Button>
          </div>
        </fieldset>
      )}

      {disconnect.answered && disconnect.subnetOverlaps === false && (
        <Field
          label="Does this PC have a spare network port?"
          help="If yes, you can stay on your home network while using the spare port for the new device."
        >
          <Segmented
            label="Does this PC have a spare network port?"
            value={secondPortOk ? "yes" : "no"}
            onChange={(v) => onSecondPortChange(v === "yes")}
            options={[
              { value: "no", label: "No" },
              { value: "yes", label: "Yes" },
            ]}
          />
        </Field>
      )}

      {!disconnect.answered && (
        <Callout tone="info">Answer the question above to see the line for your network.</Callout>
      )}

      {disconnect.answered && (
        <>
          {disconnect.showDisconnectWarning && (
            <Callout tone="warn" title="You will leave your home network in the next step">
              {disconnect.subnetOverlaps
                ? "This PC is on 192.168.1.x, the same range as a brand-new device. Wait until Step 2 to disconnect (Wi-Fi off, home cable out) so you can copy this line first."
                : "If this PC has only one network port, or no Wi-Fi, it will leave your home network in Step 2 while it is cabled to the new device. Copy the line now. If OpenManage runs on another computer, this page cannot load new data until you reconnect in Step 3."}
            </Callout>
          )}

          <p className="muted">
            Copy this line now while this page is open. You will paste it into a terminal on this PC
            in the next step.
          </p>

          <CopyBlock
            tabs={[{ key: "command", label: "One line to copy", text: plan.ssh_command ?? "" }]}
          />

          <Disclosure
            title="No terminal?"
            onToggle={(open) => onWayChange(open ? "web" : "command")}
          >
            <div className="easy-disclosure-stack">
              <Field label="OpenWrt version on the device (shown at the bottom of its web page)">
                <Select
                  value={luci?.version ?? version}
                  onChange={onVersionChange}
                  options={plan.luci_paths.map((p) => ({ value: p.version, label: p.version }))}
                  ariaLabel="OpenWrt version"
                />
              </Field>
              {luci && !luci.verified && (
                <Callout tone="info">
                  This web path has not been checked on a real {luci.version} device yet. If the
                  menu looks different, use the copied line above.
                </Callout>
              )}
              <CopyBlock
                tabs={[{ key: "block", label: "Lines to paste", text: plan.block ?? "" }]}
              />
              <ol className="prep-steps">
                {luci?.steps.map((s) => (
                  <li key={s}>{s}</li>
                ))}
              </ol>
              <LuciStartupShots />
            </div>
          </Disclosure>

          {technicalLines && (
            <Disclosure title="Details">
              <div className="easy-disclosure-stack">
                <p className="muted">
                  These UCI lines disable the fresh device's DHCP server and IPv6 advertisements
                  (ra, dhcpv6, ndp), install this run's public SSH setup key in
                  /etc/dropbear/authorized_keys, and switch LAN to DHCP client (proto dhcp).
                </p>
                <pre className="ui-copy-text" tabIndex={0} role="region" aria-label="UCI lines">
                  {technicalLines}
                </pre>
              </div>
            </Disclosure>
          )}
        </>
      )}

      {error && <Callout tone="warn">{error}</Callout>}

      <div className="modal-actions">
        <Button onClick={onClose}>Cancel</Button>
        <Button
          variant="primary"
          busy={busy}
          disabled={!disconnect.answered || !plan.ssh_command}
          onClick={onNext}
        >
          Next
        </Button>
      </div>
    </>
  );
}
