import { useEffect, useRef, useState } from "react";
import { apiJSON } from "../../api";
import type { DeviceCapabilities, DeviceToolResult } from "../../types";
import { Button, Callout, Card, Chips, Loading, TextInput } from "../ui";
import MtuTest from "../diagnostics/MtuTest";
import PathTest from "../diagnostics/PathTest";
import PortCheck from "../diagnostics/PortCheck";

type Tool = "ping" | "traceroute" | "host" | "path" | "port" | "mtu";

// Tools with their own form and result; the rest share the plain one below.
const ownForm = { path: PathTest, port: PortCheck, mtu: MtuTest };

const tools: { key: Tool; label: string; help: string; placeholder: string }[] = [
  {
    key: "ping",
    label: "Ping",
    help: "Send four small packets and show whether the address answers.",
    placeholder: "1.1.1.1",
  },
  {
    key: "traceroute",
    label: "Traceroute",
    help: "Show the path packets take to an address.",
    placeholder: "1.1.1.1",
  },
  {
    key: "host",
    label: "Name lookup",
    help: "Ask the router's DNS for an address.",
    placeholder: "openwrt.org",
  },
  {
    key: "path",
    label: "Path test",
    help: "Repeat probes to every hop for about a minute to find where loss or delay starts.",
    placeholder: "1.1.1.1",
  },
  {
    key: "port",
    label: "Port check",
    help: "Try a TCP connection from this device to an address and port. Nothing is sent.",
    placeholder: "192.168.1.10",
  },
  {
    key: "mtu",
    label: "Packet size",
    help: "Find the largest packet (MTU) that reaches an address, to spot lines where pages half load. IPv4 only.",
    placeholder: "1.1.1.1",
  },
];

export default function ToolsTab({ deviceId }: { deviceId: string }) {
  const [tool, setTool] = useState<Tool>("ping");
  const [target, setTarget] = useState("");
  const [result, setResult] = useState<DeviceToolResult | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [locateError, setLocateError] = useState("");
  const [caps, setCaps] = useState<DeviceCapabilities | null>(null);
  const [locating, setLocating] = useState(false);
  const locateTimer = useRef<number | null>(null);

  const base = "/api/devices/" + encodeURIComponent(deviceId);
  const current = tools.find((t) => t.key === tool)!;
  const Own = tool in ownForm ? ownForm[tool as keyof typeof ownForm] : null;

  useEffect(() => {
    let live = true;
    apiJSON<DeviceCapabilities>(
      base + "/capabilities",
      "GET",
      undefined,
      "Could not load capabilities",
    )
      .then((data) => live && setCaps(data))
      .catch(() => live && setCaps(null));
    return () => {
      live = false;
      if (locateTimer.current) window.clearTimeout(locateTimer.current);
    };
  }, [deviceId]);

  async function run() {
    setBusy(true);
    setError("");
    try {
      setResult(
        await apiJSON<DeviceToolResult>(
          base + "/tools",
          "POST",
          { tool, target },
          "Could not run the diagnostic",
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not run the diagnostic");
    } finally {
      setBusy(false);
    }
  }

  async function locate(stop: boolean) {
    setLocateError("");
    try {
      await apiJSON<{ led: string }>(
        base + "/locate",
        "POST",
        { stop },
        "Could not reach the status light",
      );
      setLocating(!stop);
      if (locateTimer.current) window.clearTimeout(locateTimer.current);
      if (!stop) {
        locateTimer.current = window.setTimeout(() => setLocating(false), 31000);
      }
    } catch (e) {
      setLocateError(e instanceof Error ? e.message : "Could not reach the status light");
    }
  }

  return (
    <>
      <Card
        title="Diagnostics"
        subtitle="Typed checks, fixed on the server. Every target is audited and rate limited."
      >
        <Chips
          items={tools.map((t) => ({ key: t.key, label: t.label }))}
          value={tool}
          onChange={setTool}
        />
        <p className="field-help">{current.help}</p>
        {Own ? (
          <Own key={tool} deviceId={deviceId} />
        ) : (
          <>
            <div className="status-log-controls">
              <TextInput
                ariaLabel="Address or host name"
                value={target}
                onChange={setTarget}
                placeholder={current.placeholder}
              />
              <Button
                busy={busy}
                variant="primary"
                disabled={busy || target.trim() === ""}
                onClick={run}
              >
                {busy ? "Running…" : "Run"}
              </Button>
            </div>
            {busy && (
              <Loading label={`${current.label} to ${target.trim()} is running on the device…`} />
            )}
            {error && <Callout tone="warn">{error}</Callout>}
            {result && (
              <>
                <p className="field-help">
                  {result.tool} {result.target}
                </p>
                <pre className="status-pre">{result.output || "No output."}</pre>
              </>
            )}
          </>
        )}
      </Card>
      {caps?.locate_led ? (
        <Card
          title="Find this device"
          subtitle="Blinks the device's status light for 30 seconds so you can tell it apart."
        >
          <div className="tools">
            <Button variant="secondary" onClick={() => locate(locating)}>
              {locating ? "Stop blinking" : "Blink the light"}
            </Button>
          </div>
          {locateError && <Callout tone="warn">{locateError}</Callout>}
          <p className="field-help">The device restores the light by itself after 30 seconds.</p>
        </Card>
      ) : (
        <Card title="Find this device" subtitle="This device has no stored status light yet.">
          <p className="empty-line">
            Refresh the device once so OpenManage can read its lights, then try again.
          </p>
        </Card>
      )}
    </>
  );
}
