import { useCallback, useEffect, useRef, useState } from "react";
import { apiJSON } from "../../api";
import { useOptionalNetworkState } from "../../networkState";
import type { Device, HealthResponse, MeshApplyResponse, MeshPreview, MeshView } from "../../types";
import { FlowShell } from "../ui";
import { DeviceArt, artKind } from "../ui/DeviceArt";
import { WifiLinkStep1, WifiLinkStep2, WifiLinkStep3, type Step3Phase } from "./WifiLinkSteps";
import {
  buildMeshPreviewPayload,
  candidateParentNodes,
  classifyLinkSignal,
  isVerifyReachable,
  resolveRollbackSeconds,
} from "./wifiLinkHelpers";

export type WifiLinkFlowProps = {
  device: Device;
  initialMeshView?: MeshView | null;
  initialStep?: 1 | 2 | 3;
  initialPreview?: MeshPreview | null;
  initialStep3?: Step3Phase;
  onClose: () => void;
  onChanged?: () => void;
};

// OB6 guided "Link by Wi-Fi" flow inside FlowShell:
// 1. Pre-check (5 GHz first, 2.4 GHz fallback, refuse when both too weak)
// 2. Plan preview (parent, shared channel, sealed key, STP in Details, disconnect tick)
// 3. Apply + "Unplug the cable now" 5-minute countdown -> "Checking the new link" -> Keep / restored
export default function WifiLinkFlow({
  device,
  initialMeshView = null,
  initialStep = 1,
  initialPreview = null,
  initialStep3,
  onClose,
  onChanged,
}: WifiLinkFlowProps) {
  const netClients = useOptionalNetworkState()?.state?.clients ?? [];
  const [step, setStep] = useState<1 | 2 | 3>(initialStep);
  const [view, setView] = useState<MeshView | null>(initialMeshView);
  const [parentId, setParentId] = useState(() => {
    const candidates = candidateParentNodes(device.id, initialMeshView);
    return candidates[0]?.device_id ?? "";
  });
  const [band, setBand] = useState<"5g" | "2g">(
    initialMeshView?.suggested_band === "2g" ? "2g" : "5g",
  );
  const [channel, setChannel] = useState(
    initialMeshView?.shared_channel || (initialMeshView?.suggested_band === "2g" ? "1" : "36"),
  );
  const [meshId, setMeshId] = useState(initialMeshView?.mesh_id || "om-mesh");

  const [checking, setChecking] = useState(false);
  const [checkedOnce, setCheckedOnce] = useState(false);
  const [checkError, setCheckError] = useState("");

  const [previewBusy, setPreviewBusy] = useState(false);
  const [preview, setPreview] = useState<MeshPreview | null>(initialPreview);
  const [cableConnected, setCableConnected] = useState(false);
  const [ackDisconnect, setAckDisconnect] = useState(false);
  const [applyError, setApplyError] = useState("");
  const [applyBusy, setApplyBusy] = useState(false);
  const [step3, setStep3] = useState<Step3Phase>(initialStep3 ?? { phase: "applying" });

  const headingRef = useRef<HTMLHeadingElement>(null);
  const mountedRef = useRef(true);
  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  useEffect(() => {
    headingRef.current?.focus();
  }, [step, step3.phase]);

  useEffect(() => {
    if (initialMeshView) return;
    let live = true;
    void apiJSON<MeshView>(
      "/api/network/mesh",
      "GET",
      undefined,
      "Could not load Wi-Fi link readiness",
    )
      .then((next) => {
        if (!live) return;
        setView(next);
        const candidates = candidateParentNodes(device.id, next);
        setParentId((cur) => cur || candidates[0]?.device_id || "");
        const nextBand = next.suggested_band === "2g" ? "2g" : "5g";
        setBand(nextBand);
        setChannel(next.shared_channel || (nextBand === "2g" ? "1" : "36"));
        setMeshId(next.mesh_id || "om-mesh");
      })
      .catch((e) => {
        if (live) setCheckError(e instanceof Error ? e.message : "Could not load readiness");
      });
    return () => {
      live = false;
    };
  }, [device.id, initialMeshView]);

  const parents = candidateParentNodes(device.id, view);
  const selectedParent = parents.find((p) => p.device_id === parentId) ?? parents[0];
  const activeParentId = selectedParent?.device_id ?? "";
  const verdict = classifyLinkSignal(view, device.id, activeParentId);

  async function runPrecheck() {
    if (!activeParentId) return;
    setChecking(true);
    setCheckError("");
    try {
      const next = await apiJSON<MeshView>(
        "/api/network/mesh/precheck",
        "POST",
        { device_ids: [activeParentId, device.id] },
        "Could not run signal check",
      );
      if (!mountedRef.current) return;
      setView(next);
      setCheckedOnce(true);
      const nextBand = next.suggested_band === "2g" ? "2g" : "5g";
      setBand(nextBand);
      setChannel(next.shared_channel || (nextBand === "2g" ? "1" : "36"));
      setMeshId(next.mesh_id || "om-mesh");
    } catch (e) {
      if (mountedRef.current) {
        setCheckError(e instanceof Error ? e.message : "Could not run signal check");
      }
    } finally {
      if (mountedRef.current) setChecking(false);
    }
  }

  async function loadPreview(nextBand: "5g" | "2g", nextChannel: string, nextMeshId: string) {
    if (!activeParentId) return;
    setPreviewBusy(true);
    setCheckError("");
    setApplyError("");
    try {
      const p = await apiJSON<MeshPreview>(
        "/api/network/mesh/preview",
        "POST",
        buildMeshPreviewPayload({
          deviceIds: [activeParentId, device.id],
          meshId: nextMeshId,
          band: nextBand,
          channel: nextChannel,
        }),
        "Could not build Wi-Fi link plan",
      );
      if (!mountedRef.current) return;
      setPreview(p);
      setChannel(p.channel || nextChannel);
      setMeshId(p.mesh_id || nextMeshId);
      setStep(2);
    } catch (e) {
      const msg = e instanceof Error ? e.message : "Could not build Wi-Fi link plan";
      if (mountedRef.current) {
        if (step === 1) setCheckError(msg);
        else setApplyError(msg);
      }
    } finally {
      if (mountedRef.current) setPreviewBusy(false);
    }
  }

  const verifyNewLink = useCallback(async () => {
    setStep3({ phase: "checking" });
    try {
      const [health, mesh] = await Promise.all([
        apiJSON<HealthResponse>(
          `/api/devices/${encodeURIComponent(device.id)}/health-check`,
          "POST",
          undefined,
          "Could not reach the access point over the Wi-Fi link",
        ),
        apiJSON<MeshView>(
          "/api/network/mesh",
          "GET",
          undefined,
          "Could not read link status",
        ).catch(() => null),
      ]);
      if (!mountedRef.current) return;
      if (mesh) setView(mesh);
      if (isVerifyReachable(health, mesh)) {
        setStep3({ phase: "verified" });
      } else {
        setStep3({
          phase: "restored",
          reason: `${device.name} did not answer steadily on the new Wi-Fi link.`,
        });
      }
    } catch {
      if (!mountedRef.current) return;
      setStep3({
        phase: "restored",
        reason: `${device.name} was not reachable over the new Wi-Fi link.`,
      });
    }
  }, [device.id, device.name]);

  useEffect(() => {
    if (step !== 3 || step3.phase !== "countdown") return;
    if (step3.secondsLeft <= 0) {
      void verifyNewLink();
      return;
    }
    const id = window.setInterval(() => {
      setStep3((cur) => {
        if (cur.phase !== "countdown") return cur;
        if (cur.secondsLeft <= 1) return { ...cur, secondsLeft: 0 };
        return { ...cur, secondsLeft: cur.secondsLeft - 1 };
      });
    }, 1000);
    return () => window.clearInterval(id);
  }, [step, step3, verifyNewLink]);

  async function applyLink() {
    if (!activeParentId) return;
    setApplyBusy(true);
    setApplyError("");
    setStep3({ phase: "applying" });
    setStep(3);
    try {
      const res = await apiJSON<MeshApplyResponse>(
        "/api/network/mesh/apply",
        "POST",
        {
          device_ids: [activeParentId, device.id],
          mesh_id: meshId.trim() || "om-mesh",
          band,
          channel,
          encryption: "sae",
          cable_connected: cableConnected,
          acknowledge_disconnect: ackDisconnect,
        },
        "Could not apply the Wi-Fi link",
      );
      if (!mountedRef.current) return;
      if (res.status === "applied" && res.unplug_ready) {
        const total = resolveRollbackSeconds(preview);
        setStep3({ phase: "countdown", secondsLeft: total, totalSeconds: total });
      } else {
        setStep3({
          phase: "restored",
          reason: "The wireless link did not come up with verified peers.",
          nodeResults: res.nodes,
        });
      }
    } catch (e) {
      if (!mountedRef.current) return;
      setStep3({
        phase: "restored",
        reason: e instanceof Error ? e.message : "The wireless link could not be applied.",
      });
    } finally {
      if (mountedRef.current) setApplyBusy(false);
    }
  }

  return (
    <FlowShell
      eyebrow="WI-FI LINK"
      title="Link by Wi-Fi"
      subtitle={device.name}
      art={<DeviceArt kind={artKind(device.role, device.model)} size={72} />}
      steps={["Check signal", "Review plan", "Unplug & verify"]}
      step={step}
      dirty={step > 1 && step3.phase !== "verified" && step3.phase !== "restored"}
      footer={
        step < 3
          ? "Nothing changes until you apply. A 5-minute safety rollback protects your wired connection."
          : "Do not unplug early until prompted; failed links restore the wired setup automatically."
      }
      onClose={onClose}
    >
      {step === 1 && (
        <WifiLinkStep1
          headingRef={headingRef}
          device={device}
          view={view}
          parents={parents}
          parentId={activeParentId}
          onSelectParent={(id) => {
            setParentId(id);
            const nextVerdict = classifyLinkSignal(view, device.id, id);
            if (nextVerdict.status === "fallback_2g") {
              setBand("2g");
              setChannel("1");
            } else if (nextVerdict.status === "ok_5g") {
              setBand("5g");
              setChannel(
                view?.suggested_band === "5g" && view.shared_channel ? view.shared_channel : "36",
              );
            }
          }}
          band={band}
          onSelectBand={(b) => {
            setBand(b);
            setChannel(b === "2g" ? "1" : "36");
          }}
          verdict={verdict}
          checking={checking}
          checkedOnce={checkedOnce}
          checkError={checkError}
          previewBusy={previewBusy}
          onRunPrecheck={() => void runPrecheck()}
          onPreview={() => void loadPreview(band, channel, meshId)}
          onClose={onClose}
        />
      )}

      {step === 2 && preview && (
        <WifiLinkStep2
          headingRef={headingRef}
          device={device}
          parentId={activeParentId}
          parentName={selectedParent?.name ?? "Parent access point"}
          preview={preview}
          band={band}
          channel={channel}
          onChangeChannel={(ch) => {
            setChannel(ch);
            void loadPreview(band, ch, meshId);
          }}
          meshId={meshId}
          onChangeMeshId={setMeshId}
          cableConnected={cableConnected}
          onCableChange={setCableConnected}
          ackDisconnect={ackDisconnect}
          onAckDisconnectChange={setAckDisconnect}
          clients={netClients}
          error={applyError}
          busy={previewBusy || applyBusy}
          onBack={() => setStep(1)}
          onApply={() => void applyLink()}
        />
      )}

      {step === 3 && (
        <WifiLinkStep3
          headingRef={headingRef}
          device={device}
          state={step3}
          onCheckNow={() => void verifyNewLink()}
          onKeep={() => {
            onChanged?.();
            onClose();
          }}
          onBack={() => setStep(2)}
          onClose={onClose}
        />
      )}
    </FlowShell>
  );
}
