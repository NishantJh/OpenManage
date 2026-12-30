import { useEffect, useState } from "react";
import { Cable, Check } from "lucide-react";
import { apiJSON } from "../api";
import type { Device, NetworkSwitch } from "../types";
import { useSharedUsage } from "../networkState";
import { Loading, Button, Callout, Card, Field, Select, TextInput, useAutoClear } from "./ui";

type Wiring = {
  port_count: number;
  uplink_kind: "auto" | "router" | "switch";
  uplink_name: string;
  uplink_port: string;
  local_port: string;
};

// Optional wiring metadata: the physical port count for the Usage cards and where the uplink
// goes (router or a switch OpenManage does not inventory). Auto means use the topology when
// it points at another enrolled device.
export default function DeviceWiringCard({
  device,
  onSaved,
  bare = false,
}: {
  device: Device;
  onSaved?: () => void;
  // bare: no card around it, for use inside the Ports card (UX6).
  bare?: boolean;
}) {
  const [wiring, setWiring] = useState<Wiring>({
    port_count: 0,
    uplink_kind: "auto",
    uplink_name: "",
    uplink_port: "",
    local_port: "",
  });
  // What OpenManage holds now; null until it was read.
  const [stored, setStored] = useState<Wiring | null>(null);
  const [ports, setPorts] = useState<string[]>([]),
    [switches, setSwitches] = useState<NetworkSwitch[]>([]),
    [otherPort, setOtherPort] = useState(false);
  const [loading, setLoading] = useState(true),
    [busy, setBusy] = useState(false),
    [message, setMessage] = useState(""),
    [error, setError] = useState("");
  useAutoClear(Boolean(message), () => setMessage(""));
  useEffect(() => {
    let live = true;
    setLoading(true);
    setError("");
    apiJSON<Wiring>(
      "/api/devices/" + encodeURIComponent(device.id) + "/wiring",
      "GET",
      undefined,
      "Could not load the wiring",
    )
      .then((w) => {
        if (live) {
          setWiring(w);
          setStored(w);
        }
      })
      .catch((e) => {
        if (live) setError(e instanceof Error ? e.message : "Could not load the wiring");
      })
      .finally(() => {
        if (live) setLoading(false);
      });
    return () => {
      live = false;
    };
  }, [device.id]);
  const sharedUsage = useSharedUsage();
  useEffect(() => {
    let live = true;
    apiJSON<NetworkSwitch[]>(
      "/api/network/switches",
      "GET",
      undefined,
      "Could not load the switch list",
    )
      .then((list) => {
        if (live) setSwitches(list);
      })
      .catch(() => {
        // The switch list is a convenience for the picker; a read failure keeps the wiring usable.
      });
    return () => {
      live = false;
    };
  }, []);
  useEffect(() => {
    if (!sharedUsage) return;
    setPorts(
      sharedUsage.interfaces
        .filter((i) => i.device_id === device.id && (i.kind === "port" || i.kind === "wan"))
        .map((i) => i.name),
    );
  }, [sharedUsage, device.id]);
  const portOptions = [
    { value: "", label: device.role === "router" ? "Not set" : "Use the LAN bridge" },
    ...ports.map((p) => ({ value: p, label: p })),
    { value: "__other", label: "Other…" },
  ];
  const portValue =
    otherPort || (wiring.local_port && !ports.includes(wiring.local_port))
      ? "__other"
      : wiring.local_port;
  const portField = (label: string, help: string) => (
    <Field label={label} help={help}>
      <Select
        value={portValue}
        disabled={busy}
        onChange={(v) => {
          if (v === "__other") {
            setOtherPort(true);
          } else {
            setOtherPort(false);
            setWiring((w) => ({ ...w, local_port: v }));
          }
        }}
        options={portOptions}
      />
      {portValue === "__other" && (
        <TextInput
          value={wiring.local_port}
          maxLength={64}
          placeholder="e.g. eth1"
          ariaLabel="Port name"
          disabled={busy}
          onChange={(v) => setWiring((w) => ({ ...w, local_port: v }))}
        />
      )}
    </Field>
  );
  async function save() {
    if (device.role !== "router" && wiring.uplink_kind === "switch" && !wiring.uplink_name.trim()) {
      setError("Pick a switch from the list, or add one on Connections first.");
      return;
    }
    setBusy(true);
    setError("");
    setMessage("");
    try {
      const body =
        device.role === "router"
          ? { ...wiring, uplink_kind: "auto" as const, uplink_name: "", uplink_port: "" }
          : wiring;
      const saved = await apiJSON<Wiring>(
        "/api/devices/" + encodeURIComponent(device.id) + "/wiring",
        "PUT",
        body,
        "Could not save the wiring",
      );
      setWiring(saved);
      setStored(saved);
      setMessage("Wiring saved. Usage and the network picture use it now.");
      onSaved?.();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save the wiring");
    } finally {
      setBusy(false);
    }
  }
  const content = (
    <>
      {error && <Callout tone="error">{error}</Callout>}
      {message && (
        <Callout tone="ok" icon={<Check size={16} />}>
          {message}
        </Callout>
      )}
      {loading ? (
        <p className="muted">
          <Loading label="Reading wiring…" />
        </p>
      ) : (
        <>
          <div className="wiring-grid">
            <Field label="Physical ports" help="Auto shows only the ports OpenManage can read.">
              <Select
                value={String(wiring.port_count)}
                disabled={busy}
                onChange={(v) => setWiring((w) => ({ ...w, port_count: Number(v) || 0 }))}
                options={[
                  { value: "0", label: "Auto (readable ports only)" },
                  ...Array.from({ length: 52 }, (_, i) => ({
                    value: String(i + 1),
                    label: String(i + 1),
                  })),
                ]}
              />
            </Field>
            {device.role === "router" ? (
              <>
                <p className="muted wiring-note">
                  This router is the top of your network. Its WAN goes to the internet; record which
                  local port carries it.
                </p>
                {portField(
                  "Uplink port",
                  "Shown on the Usage card so the internet port is easy to find.",
                )}
              </>
            ) : (
              <>
                <Field
                  label="Uplink goes to"
                  help="The far end is not guessed; Usage labels the uplink from this."
                >
                  <Select
                    value={wiring.uplink_kind}
                    disabled={busy}
                    onChange={(v) =>
                      setWiring((w) => ({ ...w, uplink_kind: v as Wiring["uplink_kind"] }))
                    }
                    options={[
                      { value: "auto", label: "Auto (use topology)" },
                      { value: "router", label: "Router" },
                      { value: "switch", label: "Switch" },
                    ]}
                  />
                </Field>
                {portField("LAN uplink port", "Optional. Leave unset to use the LAN bridge.")}
                {wiring.uplink_kind === "switch" && (
                  <Field
                    label="Switch"
                    help="Only switches you recorded on Connections appear here, so a typo cannot invent one."
                  >
                    <Select
                      value={wiring.uplink_name}
                      disabled={busy}
                      onChange={(v) => setWiring((w) => ({ ...w, uplink_name: v }))}
                      options={[
                        {
                          value: "",
                          label: switches.length ? "Pick a switch…" : "No switches recorded yet",
                        },
                        ...switches.map((s) => ({ value: s.name, label: s.name })),
                        ...(wiring.uplink_name &&
                        !switches.some((s) => s.name === wiring.uplink_name)
                          ? [
                              {
                                value: wiring.uplink_name,
                                label: wiring.uplink_name + " (not in the list)",
                              },
                            ]
                          : []),
                      ]}
                    />
                  </Field>
                )}
                {wiring.uplink_kind === "switch" && (
                  <Field label="Switch port">
                    <TextInput
                      value={wiring.uplink_port}
                      maxLength={64}
                      placeholder="e.g. port 4"
                      disabled={busy}
                      onChange={(v) => setWiring((w) => ({ ...w, uplink_port: v }))}
                    />
                  </Field>
                )}
              </>
            )}
          </div>
          <div className="tools">
            <Button
              busy={busy}
              size="sm"
              onClick={() => save()}
              disabled={busy || JSON.stringify(wiring) === JSON.stringify(stored)}
            >
              {busy ? "Saving…" : "Save wiring"}
            </Button>
          </div>
        </>
      )}
    </>
  );
  return bare ? (
    <div className="wiring-bare">{content}</div>
  ) : (
    <Card
      icon={<Cable size={16} />}
      tone="cyan"
      title="Wiring"
      subtitle="Optional: the physical port count and where this device's uplink goes."
    >
      {content}
    </Card>
  );
}
