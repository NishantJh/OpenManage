import { useEffect, useState } from "react";
import { apiJSON } from "../api";
import type { CatalogSection, ClientUsageView, DeviceSettings, PendingSectionOp } from "../types";
import { Button, Callout, Card, FieldRow, Select, TextInput } from "../components/ui";

function validPort(v: string): boolean {
  const n = Number(v);
  return /^\d+$/.test(v) && n >= 1 && n <= 65535;
}

// The Simple-mode card for L18: open a port for one device, queued in the same basket
// as every other settings change, so it goes through preview, rollback and Undo.
export default function OpenPortCard({
  section,
  deviceId,
  settings,
  role,
  busy,
  onQueueOp,
}: {
  section: CatalogSection | null;
  deviceId: string;
  settings: DeviceSettings;
  role: string;
  busy: boolean;
  onQueueOp: (op: PendingSectionOp) => void;
}) {
  const [clients, setClients] = useState<{ name: string; ip: string }[]>([]);
  const [name, setName] = useState("");
  const [client, setClient] = useState("");
  const [manualIP, setManualIP] = useState("");
  const [port, setPort] = useState("");
  const [proto, setProto] = useState("tcp");
  const [error, setError] = useState("");

  useEffect(() => {
    let live = true;
    apiJSON<ClientUsageView>(
      "/api/usage/clients?hours=24",
      "GET",
      undefined,
      "Could not load devices",
    )
      .then((view) => {
        if (!live) return;
        setClients(
          view.clients
            .filter((c) => c.ip)
            .map((c) => ({ name: c.name || c.ip || c.id, ip: c.ip as string })),
        );
      })
      .catch(() => {
        if (live) setClients([]);
      });
    return () => {
      live = false;
    };
  }, [deviceId]);

  const canEdit = role === "admin" && !busy;
  const zoneNames = (settings.packages.firewall?.sections ?? [])
    .filter((s) => s.type === "zone")
    .map((s) => s.options.find((o) => o.name === "name")?.value ?? "")
    .filter((z) => z !== "");
  const [srcZone, setSrcZone] = useState("");
  const [destZone, setDestZone] = useState("");
  const defaultSrc = srcZone || zoneNames.find((z) => /wan/i.test(z)) || zoneNames[0] || "wan";
  const defaultDest =
    destZone || zoneNames.find((z) => /lan/i.test(z)) || zoneNames[1] || zoneNames[0] || "lan";

  function add() {
    if (!section) {
      setError("This device has no port forward settings to change.");
      return;
    }
    const destination = manualIP.trim() || client;
    if (!name.trim()) {
      setError("Give this port forward a name.");
      return;
    }
    if (!destination) {
      setError("Pick the device that should receive the traffic.");
      return;
    }
    if (!/^\d{1,3}(\.\d{1,3}){3}$/.test(destination)) {
      setError("Enter the receiving device as an IPv4 address.");
      return;
    }
    if (!validPort(port)) {
      setError("Enter a port number between 1 and 65535.");
      return;
    }
    onQueueOp({
      id: `add:${section.package}.${section.type}:${Date.now()}:${Math.random().toString(36).slice(2, 6)}`,
      op: "add_section",
      config: section.package,
      section_type: section.type,
      values: {
        name: name.trim(),
        proto,
        src: defaultSrc,
        src_dport: port,
        dest: defaultDest,
        dest_ip: destination,
        dest_port: port,
        enabled: "1",
      },
      summary: `Open port ${port} to ${name.trim()}`,
    });
    setName("");
    setPort("");
    setManualIP("");
    setError("");
  }

  return (
    <Card
      title="Open a port"
      subtitle="Choose the device, port and protocol. OpenManage previews the change before applying it."
    >
      <FieldRow
        label="What is it for?"
        help="A short name, for example Game server or Camera."
        render={({ controlId, describedBy }) => (
          <TextInput
            id={controlId}
            ariaLabel="What is it for?"
            ariaDescribedBy={describedBy}
            value={name}
            onChange={setName}
            placeholder="Game server"
          />
        )}
      />
      <FieldRow
        label="Device"
        help="The device that receives the traffic."
        render={({ controlId, describedBy }) => (
          <Select
            id={controlId}
            ariaLabel="Device"
            ariaDescribedBy={describedBy}
            value={client}
            onChange={setClient}
            options={
              clients.length > 0
                ? [
                    { value: "", label: "Pick a device" },
                    ...clients.map((c) => ({ value: c.ip, label: `${c.name} (${c.ip})` })),
                  ]
                : [{ value: "", label: "No devices seen yet" }]
            }
          />
        )}
      />
      <FieldRow
        label="Or type the address"
        help="For a device that does not show in the list, such as a wired NAS or printer."
        render={({ controlId, describedBy }) => (
          <TextInput
            id={controlId}
            ariaLabel="Or type the address"
            ariaDescribedBy={describedBy}
            value={manualIP}
            onChange={setManualIP}
            placeholder="192.168.1.50"
          />
        )}
      />
      <FieldRow
        label="Comes from"
        help="Usually the internet (WAN)."
        render={({ controlId, describedBy }) => (
          <Select
            id={controlId}
            ariaLabel="Comes from"
            ariaDescribedBy={describedBy}
            value={defaultSrc}
            onChange={setSrcZone}
            options={(zoneNames.length > 0 ? zoneNames : ["wan", "lan"]).map((z) => ({
              value: z,
              label: z,
            }))}
          />
        )}
      />
      <FieldRow
        label="Goes to"
        help="Usually your home network (LAN)."
        render={({ controlId, describedBy }) => (
          <Select
            id={controlId}
            ariaLabel="Goes to"
            ariaDescribedBy={describedBy}
            value={defaultDest}
            onChange={setDestZone}
            options={(zoneNames.length > 0 ? zoneNames : ["wan", "lan"]).map((z) => ({
              value: z,
              label: z,
            }))}
          />
        )}
      />
      <FieldRow
        label="Port"
        help="The port the service listens on, for example 25565 for a game server."
        render={({ controlId, describedBy }) => (
          <TextInput
            id={controlId}
            ariaLabel="Port"
            ariaDescribedBy={describedBy}
            type="number"
            value={port}
            onChange={setPort}
            placeholder="25565"
          />
        )}
      />
      <FieldRow
        label="Protocol"
        help="Most game servers and cameras use TCP."
        render={({ controlId, describedBy }) => (
          <Select
            id={controlId}
            ariaLabel="Protocol"
            ariaDescribedBy={describedBy}
            value={proto}
            onChange={setProto}
            options={[
              { value: "tcp", label: "TCP" },
              { value: "udp", label: "UDP" },
              { value: "tcp udp", label: "TCP and UDP" },
            ]}
          />
        )}
      />
      {error && <Callout tone="warn">{error}</Callout>}
      <div className="tools">
        <Button variant="primary" disabled={!canEdit} onClick={add}>
          Add to basket
        </Button>
      </div>
      <p className="empty-line">Nothing changes until you review the basket and apply it.</p>
    </Card>
  );
}
