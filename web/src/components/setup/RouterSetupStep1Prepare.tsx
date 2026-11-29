import { useState } from "react";
import type { Device, IpamView } from "../../types";
import { Button, Callout, CheckButton, CopyBlock, Disclosure, Select, SubSteps } from "../ui";
import type { FirstContactPlan } from "../PrepareDevice";
import { ipamRouterSummary } from "./routerSetupHelpers";

export default function RouterSetupStep1Prepare({
  devices,
  selectedDevice,
  onSelectDeviceId,
  ipam,
  firstContact,
  loading,
  error,
  onReloadPlan,
  onCheckFirstContact,
  checkedOk,
  onAddRouter,
  onContinue,
  onCancel,
}: {
  devices: Device[];
  selectedDevice: Device | null;
  onSelectDeviceId: (id: string) => void;
  ipam: IpamView | null;
  firstContact: FirstContactPlan | null;
  loading: boolean;
  error: string;
  onReloadPlan: () => void;
  onCheckFirstContact: () => Promise<void>;
  checkedOk: boolean;
  onAddRouter: (address: string) => void;
  onContinue: () => void;
  onCancel: () => void;
}) {
  const routers = devices.filter((d) => d.role === "router");
  const [version, setVersion] = useState("24.10");
  const summary = ipamRouterSummary(ipam, firstContact, selectedDevice);
  const luci =
    firstContact?.luci_paths?.find((p) => p.version === version) ?? firstContact?.luci_paths?.[0];
  const copyTabs = [
    ...(firstContact?.ssh_command
      ? [{ key: "command", label: "Command", text: firstContact.ssh_command }]
      : []),
    ...(firstContact?.block
      ? [{ key: "luci", label: "Lines to paste", text: firstContact.block }]
      : []),
  ];

  return (
    <div className="router-setup-step">
      <dl className="router-setup-facts">
        <div>
          <dt>Role</dt>
          <dd>Main router</dd>
        </div>
        <div>
          <dt>Planned address (IPAM)</dt>
          <dd className="mono">{summary.address}</dd>
        </div>
        <div>
          <dt>Home subnet</dt>
          <dd className="mono">{summary.subnet}</dd>
        </div>
        {summary.pool && (
          <div>
            <dt>DHCP range</dt>
            <dd className="mono">{summary.pool}</dd>
          </div>
        )}
      </dl>

      {routers.length > 1 && (
        <Select
          label="Router to set up"
          value={selectedDevice?.id ?? ""}
          onChange={onSelectDeviceId}
          options={routers.map((r) => ({ value: r.id, label: `${r.name} (${r.address})` }))}
        />
      )}

      {error && (
        <Callout tone="warn">
          <p>{error}</p>
          <Button size="sm" onClick={onReloadPlan}>
            Retry
          </Button>
        </Callout>
      )}

      {firstContact?.pc_warning && (
        <Callout tone="warn" title="Leave your home network while cabling directly">
          Your home network already uses 192.168.1.x. Disconnect Wi-Fi or unplug your home cable on
          this PC while it is cabled directly to the new router.
        </Callout>
      )}

      {firstContact && !firstContact.needs_command && firstContact.notes.length > 0 && (
        <Callout tone="info" title="Address plan note">
          {firstContact.notes[0]}
        </Callout>
      )}

      {firstContact && (
        <div className="router-setup-box">
          <h3>Prepare the router</h3>
          <p className="muted">
            {selectedDevice
              ? "Use these server steps only if the router still needs its planned IPAM address."
              : "Cable this PC directly to the new router first, then follow one of these server steps."}
          </p>
          {copyTabs.length > 0 && <CopyBlock tabs={copyTabs} />}
          {firstContact.luci_paths && firstContact.luci_paths.length > 0 && (
            <Disclosure title="In the device web page (LuCI path)">
              <Select
                label="OpenWrt version"
                value={luci?.version ?? version}
                onChange={setVersion}
                options={firstContact.luci_paths.map((p) => ({
                  value: p.version,
                  label: p.version,
                }))}
              />
              {luci && !luci.verified && (
                <Callout tone="info">
                  Click path for {luci.version} has not been verified on hardware yet.
                </Callout>
              )}
              {luci && (
                <SubSteps
                  steps={luci.steps.map((s) => ({
                    label: s,
                    state: "todo",
                  }))}
                />
              )}
            </Disclosure>
          )}
          {firstContact.undo_command && (
            <Disclosure title="Prepared it earlier and changed your mind?">
              <CopyBlock
                tabs={[{ key: "undo", label: "Undo command", text: firstContact.undo_command }]}
              />
            </Disclosure>
          )}
        </div>
      )}

      {!selectedDevice && firstContact && (
        <div className="router-setup-check-row">
          <CheckButton
            label={loading ? "Preparing..." : "Check device answers"}
            onCheck={onCheckFirstContact}
          />
        </div>
      )}

      <div className="modal-actions">
        <Button onClick={onCancel}>Cancel</Button>
        {selectedDevice ? (
          <Button variant="primary" busy={loading} onClick={onContinue}>
            Check router
          </Button>
        ) : (
          <Button
            variant="primary"
            busy={loading}
            disabled={!firstContact || (Boolean(firstContact.needs_command) && !checkedOk)}
            onClick={() => onAddRouter(summary.address)}
          >
            Add this router
          </Button>
        )}
      </div>
    </div>
  );
}
