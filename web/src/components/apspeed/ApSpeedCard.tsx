import { useEffect, useState } from "react";
import { Gauge } from "lucide-react";
import type { ApSpeedResult, ApSpeedState, Device, Role } from "../../types";
import { Button, Callout, Card, Checkbox, Select, StatusPill, TextInput } from "../ui";
import { useOptionalUIPrefs } from "../../useUIPrefs";
import {
  AP_SPEED_COPY,
  NeedsInstallError,
  canRunApSpeed,
  fetchApSpeed,
  linkLabel,
  mbps,
  newestFirst,
  postApSpeedInstall,
  postApSpeedRun,
  speedPeers,
  verdictText,
  verdictTone,
} from "./apSpeedHelpers";

export type ApSpeedCardProps = {
  role: Role;
  device: Device;
  devices: Device[];
  initialState?: ApSpeedState | null;
  initialResult?: ApSpeedResult | null;
  initialInstallId?: string;
};

// AP-to-AP speed test card. Hidden while the server gate is closed (the route answers 404).
export default function ApSpeedCard({
  role,
  device,
  devices,
  initialState,
  initialResult = null,
  initialInstallId = "",
}: ApSpeedCardProps) {
  const prefs = useOptionalUIPrefs();
  const simple = Boolean(prefs?.simple);
  const [state, setState] = useState<ApSpeedState | null>(initialState ?? null);
  const [peerId, setPeerId] = useState("");
  const [ack, setAck] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<ApSpeedResult | null>(initialResult);
  const [installId, setInstallId] = useState(initialInstallId);
  const [typed, setTyped] = useState("");
  const allowed = canRunApSpeed(role, device, devices);
  const peers = speedPeers(device, devices);

  useEffect(() => {
    if (initialState !== undefined || !allowed) return;
    const c = new AbortController();
    void fetchApSpeed(device.id, c.signal)
      .then((s) => !c.signal.aborted && setState(s))
      .catch(() => !c.signal.aborted && setState(null));
    return () => c.abort();
  }, [device.id, allowed, initialState]);

  if (!allowed || !state?.enabled) return null;

  const chosen = peers.find((p) => p.id === peerId) ?? null;
  const installTarget = devices.find((d) => d.id === installId) ?? null;

  async function run() {
    if (!chosen) return;
    setBusy(true);
    setError("");
    setResult(null);
    try {
      setResult(await postApSpeedRun(device.id, chosen.id));
      setAck(false);
      setState(await fetchApSpeed(device.id));
    } catch (e) {
      if (e instanceof NeedsInstallError) setInstallId(e.needsInstall[0] ?? "");
      else setError(e instanceof Error ? e.message : "The speed test did not finish");
    } finally {
      setBusy(false);
    }
  }

  async function install() {
    if (!installTarget) return;
    setBusy(true);
    setError("");
    try {
      await postApSpeedInstall(installTarget.id, simple ? installTarget.name : typed);
      setInstallId("");
      setTyped("");
      setState(await fetchApSpeed(device.id));
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not install the test tool");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card
      collapsible={{ id: "ap-speed" }}
      focusId="ap-speed"
      className="ap-speed-card"
      icon={<Gauge size={16} aria-hidden="true" />}
      tone="violet"
      title={AP_SPEED_COPY.title}
      subtitle={`${AP_SPEED_COPY.subtitle} · from ${device.name}`}
    >
      <p>{AP_SPEED_COPY.body}</p>
      {error && <Callout tone="error">{error}</Callout>}

      {installTarget ? (
        <div className="ap-speed-install">
          <Callout
            tone="info"
            title={
              simple
                ? `${installTarget.name} needs a small test tool`
                : `Install the test tool on ${installTarget.name}?`
            }
          >
            {simple ? (
              <p>
                {AP_SPEED_COPY.firstTime} OpenManage adds it once, if there is room, and nothing
                else changes.
              </p>
            ) : (
              <p>
                {AP_SPEED_COPY.firstTime} It adds the small package <code>iperf3</code> from the
                device&apos;s own software list. Nothing else changes.
              </p>
            )}
          </Callout>
          {!simple && (
            <TextInput
              label="Type the device name to confirm"
              value={typed}
              onChange={setTyped}
              placeholder={installTarget.name}
            />
          )}
          <div className="ap-speed-actions">
            <Button
              variant="primary"
              busy={busy}
              disabled={busy || (!simple && typed.trim() !== installTarget.name)}
              onClick={() => void install()}
            >
              Install and continue
            </Button>
            <Button variant="secondary" disabled={busy} onClick={() => setInstallId("")}>
              Cancel
            </Button>
          </div>
        </div>
      ) : (
        <div className="ap-speed-form">
          <Select
            label="Test against"
            value={peerId}
            onChange={setPeerId}
            options={[
              { value: "", label: "Pick a device" },
              ...peers.map((p) => ({ value: p.id, label: p.name })),
            ]}
          />
          <Checkbox
            checked={ack}
            onChange={setAck}
            label="I understand the link is busy for about 20 seconds"
          />
          <div className="ap-speed-actions">
            <Button
              variant="primary"
              busy={busy}
              disabled={busy || !chosen || !ack}
              onClick={() => void run()}
            >
              {busy ? "Testing…" : "Run speed test"}
            </Button>
          </div>
          {!state.installed && <p className="muted">{AP_SPEED_COPY.firstTime}</p>}
        </div>
      )}

      {result && (
        <div className="ap-speed-result" role="status">
          <StatusPill tone={verdictTone(result.verdict)}>{verdictText(result.verdict)}</StatusPill>
          <p>
            <b>{mbps(result.down_mbps)} Mbit/s</b> down · <b>{mbps(result.up_mbps)} Mbit/s</b> up to{" "}
            {result.peer_name} ({linkLabel(result.link)})
          </p>
          {!simple && <p className="muted">Resent packets: {result.retransmits}</p>}
        </div>
      )}

      {state.results.length > 0 && (
        <ul className="ap-speed-history" aria-label="Earlier speed tests">
          {newestFirst(state.results).map((r) => (
            <li key={r.peer_id}>
              <span>{r.peer_name || "Device"}</span>
              <span className="muted">{linkLabel(r.link)}</span>
              <span>
                {mbps(r.down_mbps)} / {mbps(r.up_mbps)} Mbit/s
              </span>
              {!simple && <span className="muted">{r.retransmits} resent</span>}
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}
