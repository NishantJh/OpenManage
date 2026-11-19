import { useEffect, useState } from "react";
import { Cable, Check, RefreshCw } from "lucide-react";
import { apiJSON } from "../api";
import type { Device, UsageView } from "../types";
import { Button, Callout, Card, Field, Select, TextInput, useAutoClear } from "./ui";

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
  const [ports, setPorts] = useState<string[]>([]),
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
        if (live) setWiring(w);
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
  useEffect(() => {
    let live = true;
    apiJSON<UsageView>("/api/usage?hours=24", "GET", undefined, "Could not load ports")
      .then((u) => {
        if (live)
          setPorts(
            u.interfaces
              .filter((i) => i.device_id === device.id && (i.kind === "port" || i.kind === "wan"))
              .map((i) => i.name),
          );
      })
      .catch(() => {
        /* free text still works */
      });
    return () => {
      live = false;
    };
  }, [device.id]);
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
      setMessage("Wiring saved. The Usage cards and Network page use it now.");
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
          <RefreshCw size={14} /> Reading wiring…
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
                  <Field label="Switch name">
                    <TextInput
                      value={wiring.uplink_name}
                      maxLength={64}
                      placeholder="e.g. garage switch"
                      disabled={busy}
                      onChange={(v) => setWiring((w) => ({ ...w, uplink_name: v }))}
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
            <Button size="sm" onClick={() => void save()} disabled={busy}>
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
