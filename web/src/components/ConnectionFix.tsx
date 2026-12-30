import { useState } from "react";
import type { ConnectionLink, NetworkDevice, NetworkSwitch } from "../types";
import { saveConnectionLink } from "../connectionsApi";
import { Button, Field, Select, TextInput } from "./ui";

// One small form for "where is this plugged in?", shared by the topology page and, later, the
// ask cards (docs/connections.md section 6). It only collects the answer; setLink is the single
// store writer behind the API. Parent, both ports and cable/Wi-Fi, nothing else.

export type FixChild = { kind: "device" | "switch"; id: string; name: string };

function portOptions(ports: string[], current: string) {
  const list = ports.filter(Boolean);
  if (current && !list.includes(current)) list.unshift(current);
  return list;
}

function portField(
  label: string,
  help: string,
  value: string,
  options: string[],
  disabled: boolean,
  onChange: (v: string) => void,
) {
  const choices = portOptions(options, value);
  return (
    <Field label={label} help={help}>
      {choices.length ? (
        <Select
          value={choices.includes(value) ? value : ""}
          disabled={disabled}
          ariaLabel={label}
          onChange={onChange}
          options={[
            { value: "", label: "Not sure" },
            ...choices.map((p) => ({ value: p, label: p })),
          ]}
        />
      ) : (
        <TextInput
          value={value}
          maxLength={64}
          disabled={disabled}
          ariaLabel={label}
          placeholder="e.g. port 4"
          onChange={onChange}
        />
      )}
    </Field>
  );
}

export function ConnectionFixForm({
  child,
  childPorts,
  devices,
  switches,
  current,
  onCancel,
  onSaved,
}: {
  child: FixChild;
  childPorts: string[];
  devices: NetworkDevice[];
  switches: NetworkSwitch[];
  current?: ConnectionLink | null;
  onCancel: () => void;
  onSaved: (previous: ConnectionLink | null) => void;
}) {
  const parents = [
    ...devices.map((d) => ({ value: "device:" + d.device_id, label: d.device_name })),
    ...switches.map((s) => ({ value: "switch:" + s.id, label: "Switch · " + s.name })),
    { value: "internet", label: "The internet" },
  ].filter(
    (o) =>
      !(child.kind === "device" && o.value === "device:" + child.id) &&
      !(child.kind === "switch" && o.value === "switch:" + child.id),
  );
  const startParent = current
    ? current.parent_kind === "internet"
      ? "internet"
      : current.parent_kind + ":" + current.parent_id
    : (parents[0]?.value ?? "internet");
  const [parent, setParent] = useState(
    parents.some((p) => p.value === startParent) ? startParent : "internet",
  );
  const [childPort, setChildPort] = useState(current?.child_port ?? "");
  const [parentPort, setParentPort] = useState(current?.parent_port ?? "");
  const [medium, setMedium] = useState<ConnectionLink["medium"]>(
    current?.medium === "wifi_backhaul" ? "wifi_backhaul" : "cable",
  );
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [initial] = useState({ parent, parentPort, childPort, medium });

  const [parentKind, parentID] = parent === "internet" ? ["internet", ""] : parent.split(":");
  const parentDevice = devices.find((d) => parentKind === "device" && d.device_id === parentID);
  const parentSwitch = switches.find((s) => parentKind === "switch" && s.id === parentID);
  const parentPorts = parentDevice
    ? parentDevice.ports.map((p) => p.name)
    : parentSwitch
      ? portChoices(parentSwitch.port_count)
      : [];

  // Saving an unconfirmed guess unchanged still confirms it, so only a confirmed answer greys.
  const unchanged =
    current?.state === "confirmed" &&
    parent === initial.parent &&
    parentPort === initial.parentPort &&
    childPort === initial.childPort &&
    medium === initial.medium;
  async function save() {
    setBusy(true);
    setError("");
    try {
      await saveConnectionLink({
        child_kind: child.kind,
        child_id: child.id,
        child_port: childPort.trim(),
        parent_kind: parentKind as ConnectionLink["parent_kind"],
        parent_id: parentID,
        parent_port: parentPort.trim(),
        medium,
      });
      onSaved(current?.state === "confirmed" ? current : null);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save the connection");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="topo-fix" role="group" aria-label={"Where " + child.name + " is plugged in"}>
      <div className="ui-controls-row">
        <Field label="Plugged into">
          <Select
            value={parent}
            disabled={busy}
            ariaLabel="Plugged into"
            onChange={(v) => {
              setParent(v);
              setParentPort("");
            }}
            options={parents}
          />
        </Field>
        {portField(
          "Port on " + (parentDevice?.device_name ?? parentSwitch?.name ?? "the internet"),
          "The far end of the cable.",
          parentPort,
          parentPorts,
          busy,
          setParentPort,
        )}
        {portField(
          "Port on " + child.name,
          "The near end of the cable.",
          childPort,
          childPorts,
          busy,
          setChildPort,
        )}
        <Field label="Connection">
          <Select
            value={medium}
            disabled={busy}
            ariaLabel="Connection"
            onChange={(v) => setMedium(v as ConnectionLink["medium"])}
            options={[
              { value: "cable", label: "Cable" },
              { value: "wifi_backhaul", label: "Wi-Fi backhaul" },
            ]}
          />
        </Field>
      </div>
      <p className="topo-fix-note">
        Saved as "You set this". OpenManage keeps checking, but never changes your answer on its
        own.
      </p>
      {error && <small className="error-text">{error}</small>}
      <div className="row-actions">
        <Button size="sm" variant="primary" busy={busy} disabled={unchanged} onClick={() => save()}>
          Save
        </Button>
        <Button size="sm" variant="ghost" disabled={busy} onClick={onCancel}>
          Cancel
        </Button>
      </div>
    </div>
  );
}

function portChoices(count: number) {
  return Array.from({ length: Math.max(0, count) }, (_, i) => "port " + (i + 1));
}

// Add an unmanaged switch in the middle of one link: name it, then the caller creates it and
// re-points the child and the new switch. No switch is configured or contacted.
export function AddSwitchForm({
  childName,
  onCancel,
  onAdd,
}: {
  childName: string;
  onCancel: () => void;
  onAdd: (name: string, ports: number) => void | Promise<void>;
}) {
  const [name, setName] = useState("");
  const [ports, setPorts] = useState("");
  const [busy, setBusy] = useState(false);
  async function add() {
    setBusy(true);
    try {
      await onAdd(name.trim(), Number(ports) || 0);
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="topo-fix" role="group" aria-label={"Add a switch between " + childName}>
      <div className="ui-controls-row">
        <Field label="New switch name" help="A name you will recognise, e.g. Hall switch.">
          <TextInput
            value={name}
            maxLength={64}
            autoFocus
            disabled={busy}
            ariaLabel="New switch name"
            placeholder="e.g. Hall switch"
            onChange={setName}
          />
        </Field>
        <Field label="Ports" help="Optional. Leave empty if you do not know.">
          <TextInput
            value={ports}
            inputMode="numeric"
            maxLength={3}
            disabled={busy}
            ariaLabel="Ports"
            placeholder="e.g. 8"
            onChange={(v) => setPorts(v.replace(/\D/g, ""))}
          />
        </Field>
      </div>
      <p className="topo-fix-note">
        {childName} moves under this switch. OpenManage never reads or configures it.
      </p>
      <div className="row-actions">
        <Button
          size="sm"
          variant="primary"
          busy={busy}
          disabled={!name.trim()}
          onClick={() => add()}
        >
          Save switch
        </Button>
        <Button size="sm" variant="ghost" disabled={busy} onClick={onCancel}>
          Cancel
        </Button>
      </div>
    </div>
  );
}
