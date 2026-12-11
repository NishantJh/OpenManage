import { useEffect, useState } from "react";
import { Radar, RefreshCw, Wifi } from "lucide-react";
import { apiJSON } from "../../api";
import type { MeshApplyResponse, MeshUndoResponse, MeshView, Role } from "../../types";
import {
  Button,
  Callout,
  Card,
  Checkbox,
  Field,
  RadioChoiceGroup,
  SecretOnceCard,
  Select,
  StatusPill,
  TextInput,
} from "../ui";
import AutoWpadSwap from "./AutoWpadSwap";
import MeshWpadCard from "./MeshWpadCard";
import { runWifiSwapJob } from "./wifiSwapJob";
import {
  canSubmitMeshApply,
  MESH_CHANNEL_OPTIONS,
  meshNodeLinkState,
  meshNodeSummary,
  meshNoPeerHelp,
} from "./meshHelpers";

// OB6 / OB6a: Guided "Link by Wi-Fi" card. Uses stored package/signal readiness,
// verifies wpad-mesh-* matches via MeshWpadCard, enforces cable-in + reconnect opt-in,
// applies WPA3 SAE mesh with a 5-minute rollback, and prompts to unplug after wireless peer proof.
export default function LinkByWifiCard({ role, simple = false }: { role: Role; simple?: boolean }) {
  const isAdmin = role === "admin";
  const [view, setView] = useState<MeshView | null>(null);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  // busyAction names the run that is in flight, so the Link and Undo buttons keep their own
  // labels instead of both showing "Applying SAE mesh…".
  const [busyAction, setBusyAction] = useState<"" | "apply" | "undo">("");
  const [error, setError] = useState("");
  const [selectedIDs, setSelectedIDs] = useState<string[]>([]);
  const [meshID, setMeshID] = useState("om-mesh");
  const [band, setBand] = useState<"5g" | "2g">("5g");
  const [channel, setChannel] = useState("36");
  const [cableConnected, setCableConnected] = useState(false);
  // MC1: "nocable" applies with every AP's own rollback timer armed; no cable tickbox.
  const [setupMode, setSetupMode] = useState<"cable" | "nocable">("cable");
  const [noCableIDs, setNoCableIDs] = useState<string[]>([]);
  const [typedMeshID, setTypedMeshID] = useState("");
  const [ackDisconnect, setAckDisconnect] = useState(false);
  const [result, setResult] = useState<MeshApplyResponse | null>(null);
  const [keySaved, setKeySaved] = useState(false);
  const [undoResult, setUndoResult] = useState<MeshUndoResponse | null>(null);
  const [scanning, setScanning] = useState(false);
  const [scanned, setScanned] = useState(false);

  async function load() {
    setLoading(true);
    setError("");
    try {
      const next = await apiJSON<MeshView>(
        "/api/network/mesh",
        "GET",
        undefined,
        "Could not load mesh readiness",
      );
      setView(next);
      setMeshID(next.mesh_id || "om-mesh");
      setBand(next.suggested_band === "2g" ? "2g" : "5g");
      setChannel(next.shared_channel || (next.suggested_band === "2g" ? "1" : "36"));
      setSelectedIDs((prev) => (prev.length > 0 ? prev : next.nodes.map((n) => n.device_id)));
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load mesh readiness");
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    void load();
  }, []);

  const check = canSubmitMeshApply({
    view,
    selectedIDs,
    meshID,
    cableConnected,
    ackDisconnect,
    ...(setupMode === "nocable" ? { noCableIDs, typedMeshID } : {}),
  });
  const noCable = setupMode === "nocable";

  // Scans from each ticked access point and stores the signal the no-cable check reads.
  async function checkSignal() {
    setScanning(true);
    setError("");
    try {
      const next = await apiJSON<MeshView>(
        "/api/network/mesh/precheck",
        "POST",
        { device_ids: selectedIDs },
        "Could not check the signal between the access points",
      );
      setView(next);
      setScanned(true);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not check the signal");
    } finally {
      setScanning(false);
    }
  }

  async function applyMesh() {
    setBusy(true);
    setBusyAction("apply");
    setError("");
    setResult(null);
    // A new run replaces the old result, so the previous "link was undone" callout must go.
    setUndoResult(null);
    setKeySaved(false);
    try {
      const res = await apiJSON<MeshApplyResponse>(
        "/api/network/mesh/apply",
        "POST",
        {
          device_ids: selectedIDs,
          mesh_id: meshID.trim(),
          band,
          channel,
          encryption: "sae",
          cable_connected: noCable ? false : cableConnected,
          acknowledge_disconnect: ackDisconnect,
          ...(noCable
            ? {
                no_cable_ids: noCableIDs.filter((id) => selectedIDs.includes(id)),
                confirm_no_cable: typedMeshID.trim(),
              }
            : {}),
        },
        "Could not apply wireless mesh",
      );
      setResult(res);
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not apply wireless mesh");
    } finally {
      setBusy(false);
      setBusyAction("");
    }
  }

  async function undoMesh() {
    if (!view) return;
    setBusy(true);
    setBusyAction("undo");
    setError("");
    setUndoResult(null);
    // Clear the old success text at once: the undo is running, so the page must not keep
    // showing "Wireless mesh linked…" while the devices are being restored.
    setResult(null);
    try {
      const res = await apiJSON<MeshUndoResponse>(
        "/api/network/mesh/undo",
        "POST",
        {
          device_ids: view.undoable_ids ?? [],
          cable_connected: cableConnected,
          acknowledge_disconnect: ackDisconnect,
        },
        "Could not undo the Wi-Fi link",
      );
      // The API returns after every device is verified, so show the result now and stop the
      // busy label before the slower readiness refresh.
      setUndoResult(res);
      setBusy(false);
      setBusyAction("");
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not undo the Wi-Fi link");
    } finally {
      setBusy(false);
      setBusyAction("");
    }
  }

  function toggleNode(id: string, on: boolean) {
    setSelectedIDs((prev) =>
      on ? (prev.includes(id) ? prev : [...prev, id]) : prev.filter((x) => x !== id),
    );
  }

  return (
    <Card
      collapsible={{ id: "mesh-link" }}
      icon={<Wifi size={16} aria-hidden="true" />}
      title="Link by Wi-Fi (WPA3 SAE mesh)"
      subtitle="Connect access points wirelessly using encrypted 802.11s SAE backhaul with a 5-minute safety rollback."
      action={
        <Button
          size="sm"
          icon={<RefreshCw size={14} className={loading ? "spin" : ""} />}
          onClick={() => void load()}
          disabled={loading || busy}
        >
          Refresh
        </Button>
      }
    >
      {error && <Callout tone="error">{error}</Callout>}
      {!view ? (
        <p className="muted">
          {loading
            ? "Checking access points for mesh readiness…"
            : "Use Refresh to check readiness."}
        </p>
      ) : (
        <div className="ui-stack">
          {(!simple || !view.wpad.ready) && view.wpad.nodes.length > 0 && (
            <MeshWpadCard
              view={view.wpad}
              simple={simple}
              onUpgrade={async (id, target) => {
                setError("");
                const problem = await runWifiSwapJob(id, target).catch((e) =>
                  e instanceof Error ? e.message : "Could not update the Wi-Fi software",
                );
                if (problem) setError(problem);
                else void load();
              }}
            />
          )}
          {simple && !view.wpad.ready && view.wpad.auto_swap && (
            <AutoWpadSwap wpad={view.wpad} onChanged={() => void load()} />
          )}

          {view.blockers.map((b) => (
            <Callout key={b} tone="warn">
              {b}
            </Callout>
          ))}
          {view.warnings.map((w) => (
            <Callout key={w} tone="info">
              {w}
            </Callout>
          ))}

          {view.nodes.length > 0 && (
            <div className="ui-stack">
              {view.nodes.map((n) => (
                <div key={n.device_id} className="ui-row-between">
                  <Checkbox
                    label={n.name}
                    checked={selectedIDs.includes(n.device_id)}
                    onChange={(on) => toggleNode(n.device_id, on)}
                    disabled={!isAdmin || busy}
                    help={!simple ? meshNodeSummary(n) : undefined}
                  />
                  <StatusPill tone={meshNodeLinkState(n).tone}>
                    {meshNodeLinkState(n).label}
                  </StatusPill>
                </div>
              ))}
            </div>
          )}

          {meshNoPeerHelp(view.nodes) && (
            <Callout tone="warn">{meshNoPeerHelp(view.nodes)}</Callout>
          )}

          <Field
            label="Mesh link ID"
            help="Plain link name shared between the access points (never broadcast as a home SSID)."
          >
            <TextInput
              value={meshID}
              onChange={setMeshID}
              disabled={!isAdmin || busy}
              placeholder="om-mesh"
            />
          </Field>

          {!simple && (
            <div className="ui-grid-2">
              <Field
                label="Backhaul band"
                help="5 GHz is fastest; use 2.4 GHz when signal is weaker than -65 dBm."
              >
                <Select
                  ariaLabel="Backhaul band"
                  value={band}
                  onChange={(v) => {
                    const nextBand = v === "2g" ? "2g" : "5g";
                    setBand(nextBand);
                    setChannel(nextBand === "2g" ? "1" : "36");
                  }}
                  disabled={!isAdmin || busy}
                  options={[
                    { value: "5g", label: "5 GHz (non-DFS)" },
                    { value: "2g", label: "2.4 GHz" },
                  ]}
                />
              </Field>
              <Field
                label="Shared channel"
                help="DFS channels are refused so radios come straight up without radar waits."
              >
                <Select
                  ariaLabel="Shared channel"
                  value={channel}
                  onChange={setChannel}
                  disabled={!isAdmin || busy}
                  options={MESH_CHANNEL_OPTIONS[band]}
                />
              </Field>
            </div>
          )}

          {isAdmin && (
            <>
              <RadioChoiceGroup
                legend="How do the access points reach the network during setup?"
                value={setupMode}
                onChange={setSetupMode}
                disabled={busy}
                options={[
                  {
                    value: "cable",
                    title: "Setup cable plugged in (safest)",
                    description: "Each access point keeps a cable in until the link is tested.",
                  },
                  {
                    value: "nocable",
                    title: "No cable",
                    description: "Some access points reach the network over Wi-Fi only.",
                  },
                ]}
              />
              {noCable ? (
                <div className="ui-stack">
                  {view.nodes
                    .filter((n) => selectedIDs.includes(n.device_id))
                    .map((n) => (
                      <Checkbox
                        key={n.device_id}
                        label={`${n.name} has no cable`}
                        checked={noCableIDs.includes(n.device_id)}
                        onChange={(on) =>
                          setNoCableIDs((prev) =>
                            on
                              ? [...prev.filter((x) => x !== n.device_id), n.device_id]
                              : prev.filter((x) => x !== n.device_id),
                          )
                        }
                        disabled={busy}
                      />
                    ))}
                  <div className="tools">
                    <Button
                      size="sm"
                      icon={<Radar size={14} className={scanning ? "spin" : ""} />}
                      busy={scanning}
                      disabled={scanning || busy || selectedIDs.length < 2}
                      onClick={() => void checkSignal()}
                    >
                      Check signal
                    </Button>
                    <small className="muted">
                      {scanned
                        ? "Signal stored. Link access points is allowed when the access points can hear each other."
                        : "Each ticked access point scans briefly. Required once before a no-cable link."}
                    </small>
                  </div>
                  <Callout tone="warn">
                    Without a cable, OpenManage can only reach these access points over the new
                    link. Each one undoes the change by itself after 5 minutes unless the link is
                    proven, with a mesh peer and traffic on every access point. If one fails, all go
                    back. Keep at least one access point cabled to the network.
                  </Callout>
                  <Field label={`Type ${meshID.trim() || "the mesh link ID"} to confirm`}>
                    <TextInput
                      value={typedMeshID}
                      onChange={setTypedMeshID}
                      disabled={busy}
                      ariaLabel="Type the mesh link ID to confirm"
                      autoComplete="off"
                    />
                  </Field>
                </div>
              ) : (
                <Checkbox
                  label="Ethernet setup cables are plugged in now"
                  checked={cableConnected}
                  onChange={setCableConnected}
                  disabled={busy}
                  help="Required during setup so OpenManage can roll back cleanly within 5 minutes if the link fails."
                />
              )}
              <Checkbox
                label="I understand the wired LAN pauses for about 30 seconds per access point and changing the shared Wi-Fi channel briefly reconnects clients. If the link fails, the old channel comes back and clients reconnect again."
                checked={ackDisconnect}
                onChange={setAckDisconnect}
                disabled={busy}
              />
              <div className="tools">
                <Button
                  variant="primary"
                  busy={busyAction === "apply"}
                  disabled={!check.ok || busy || loading}
                  onClick={() => void applyMesh()}
                >
                  {busyAction === "apply" ? "Applying SAE mesh…" : "Link access points"}
                </Button>
                {!check.ok && <small className="muted">{check.reason}</small>}
              </div>
            </>
          )}

          {isAdmin && (view.undoable_ids?.length ?? 0) > 0 && (
            <div className="ui-stack">
              <p className="muted">
                Put the access points back the way they were before the Wi-Fi link. Plug the setup
                cables in and tick both boxes above first.
              </p>
              <div className="tools">
                <Button
                  busy={busyAction === "undo"}
                  disabled={busy || loading || !cableConnected || !ackDisconnect}
                  onClick={() => void undoMesh()}
                >
                  {busyAction === "undo" ? "Undoing Wi-Fi link…" : "Undo Wi-Fi link"}
                </Button>
              </div>
            </div>
          )}

          {undoResult && (
            <div className="ui-stack">
              <Callout tone={undoResult.status === "applied" ? "ok" : "error"}>
                {undoResult.status === "applied"
                  ? "The Wi-Fi link was undone. The access points are back to their earlier settings."
                  : "Undo stopped. Nothing after the failed access point was changed; try again."}
              </Callout>
              {undoResult.nodes
                .filter((n) => n.status !== "applied")
                .map((n) => (
                  <small key={n.device_id} className="muted">
                    {n.name}: {n.detail}
                  </small>
                ))}
            </div>
          )}

          {result && (
            <div className="ui-stack">
              <Callout
                tone={
                  result.status === "applied"
                    ? result.no_cable || result.unplug_ready
                      ? "ok"
                      : "warn"
                    : "error"
                }
              >
                {result.status === "applied"
                  ? result.no_cable
                    ? "Wireless mesh linked without a cable. Every access point showed a mesh peer with traffic before it was confirmed."
                    : result.unplug_ready
                      ? "Wireless mesh peer verified with active frames. You can unplug the temporary Ethernet cable now."
                      : "No wireless peer yet. The link is set up but not working. Keep the cables in. Refresh to check again; if no peer shows within 5 minutes the access points restore their old settings by themselves, or use Undo Wi-Fi link to go back now."
                  : "Mesh apply stopped; rolled back."}
              </Callout>
              {result.status !== "applied" &&
                result.nodes
                  .filter((n) => n.detail)
                  .map((n) => (
                    <small key={n.device_id} className="muted">
                      {n.name}: {n.detail}
                    </small>
                  ))}
              {result.passphrase && !keySaved && (
                <SecretOnceCard
                  value={result.passphrase}
                  saved={keySaved}
                  onSaved={(ok) => {
                    if (ok) setKeySaved(true);
                  }}
                />
              )}
            </div>
          )}
        </div>
      )}
    </Card>
  );
}
