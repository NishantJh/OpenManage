import { useEffect, useRef, useState } from "react";
import { apiFetch, apiJSON } from "../../api";
import type { Device, FloorPlan, Role } from "../../types";
import {
  MeshBackhaulCard,
  MeshDoneCard,
  MeshHandoffView,
  MeshJoinCard,
  MeshPartnerCard,
  MeshPlanCard,
} from "./AddWizardMeshCards";
import {
  availablePartnerAPs,
  buildMeshPlanRequest,
  isMeshGroupList,
  isMeshStepVisible,
  resumeCommitFromPending,
  roomNamesFromFloorPlan,
  stepsForBackhaul,
  type MeshGroupCommitResponse,
  type MeshGroupList,
  type MeshGroupPlan,
  type MeshGroupStep,
} from "./meshGroupTypes";

export type MeshStepPhase = "join" | "backhaul" | "partner" | "plan" | "done" | "handoff";

export default function AddWizardMeshStep({
  device,
  cablePresent = false,
  role = "admin",
  simple = true,
  finishLabel = "Finish",
  initialList,
  initialPhase,
  initialSelection,
  initialBackhaul,
  initialPlan = null,
  initialCommit = null,
  initialDevices,
  initialRoomNames,
  onStepsChange,
  onActiveStepChange,
  onSkip,
  onComplete,
}: {
  device: Device;
  cablePresent?: boolean;
  role?: Role;
  simple?: boolean;
  finishLabel?: string;
  initialList?: MeshGroupList | null;
  initialPhase?: MeshStepPhase;
  initialSelection?: string;
  initialBackhaul?: "wired" | "wifi";
  initialPlan?: MeshGroupPlan | null;
  initialCommit?: MeshGroupCommitResponse | null;
  initialDevices?: Device[];
  initialRoomNames?: Record<string, string>;
  onStepsChange?: (steps: MeshGroupStep[]) => void;
  onActiveStepChange?: (handoffIndex: number | null) => void;
  onSkip: () => void;
  onComplete: () => void;
}) {
  const [list, setList] = useState<MeshGroupList | null>(initialList ?? null);
  const [gateChecked, setGateChecked] = useState(initialList !== undefined);
  const [devices, setDevices] = useState<Device[]>(initialDevices ?? []);
  const [roomNames, setRoomNames] = useState<Record<string, string>>(initialRoomNames ?? {});

  const resumed = initialCommit ?? resumeCommitFromPending(initialList ?? null, device.id);
  const [phase, setPhase] = useState<MeshStepPhase>(initialPhase ?? (resumed ? "done" : "join"));
  const [selection, setSelection] = useState<string>(initialSelection ?? "none");
  const [backhaul, setBackhaul] = useState<"wired" | "wifi">(initialBackhaul ?? "wired");
  const [partnerId, setPartnerId] = useState<string>("");
  const [groupName, setGroupName] = useState<string>(initialList?.default_name || "Home Wi-Fi");
  const [plan, setPlan] = useState<MeshGroupPlan | null>(initialPlan);
  const [commitResult, setCommitResult] = useState<MeshGroupCommitResponse | null>(resumed);
  const [handoffIndex, setHandoffIndex] = useState<number>(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const wrapRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const main = wrapRef.current?.closest(".ui-flow-main");
    if (main && typeof main.scrollTo === "function") main.scrollTo({ top: 0 });
  }, [phase, handoffIndex]);

  useEffect(() => {
    if (initialList !== undefined) {
      setList(initialList);
      setGateChecked(true);
      const pending = resumeCommitFromPending(initialList, device.id);
      if (pending && !initialPhase) {
        setCommitResult(pending);
        setPhase("done");
        const firstBh = pending.steps.some((s) => s.step === "link_by_wifi") ? "wifi" : "wired";
        setBackhaul(firstBh);
        onStepsChange?.(pending.steps);
      }
      return;
    }
    let alive = true;
    void apiFetch("/api/network/mesh-groups")
      .then(async (r) => {
        if (!alive) return;
        if (!r.ok) {
          setList(null);
          setGateChecked(true);
          return;
        }
        const data: unknown = await r.json().catch(() => null);
        if (!alive) return;
        if (!isMeshGroupList(data)) {
          setList(null);
          setGateChecked(true);
          return;
        }
        setList(data);
        setGroupName((prev) => prev || data.default_name || "Home Wi-Fi");
        const pending = resumeCommitFromPending(data, device.id);
        if (pending) {
          setCommitResult(pending);
          setPhase("done");
          const firstBh = pending.steps.some((s) => s.step === "link_by_wifi") ? "wifi" : "wired";
          setBackhaul(firstBh);
          onStepsChange?.(pending.steps);
        }
        setGateChecked(true);
      })
      .catch(() => {
        if (alive) {
          setList(null);
          setGateChecked(true);
        }
      });
    return () => {
      alive = false;
    };
  }, [device.id, initialList, initialPhase]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (initialDevices) return;
    let alive = true;
    void apiJSON<Device[]>("/api/devices", "GET", undefined, "Could not load devices")
      .then((d) => {
        if (!alive) return;
        setDevices(Array.isArray(d) ? d : []);
      })
      .catch(() => {});
    void apiJSON<FloorPlan>("/api/floor-plan", "GET", undefined, "Could not load floor plan")
      .then((fp) => {
        if (alive) setRoomNames(roomNamesFromFloorPlan(fp));
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [initialDevices]);

  const partners = availablePartnerAPs(devices, device.id, roomNames, list?.node_ids);
  useEffect(() => {
    if (!partnerId && partners.length > 0) setPartnerId(partners[0].id);
  }, [partnerId, partners]);

  if (!gateChecked || !isMeshStepVisible(list) || !list) {
    return null;
  }

  function updateChosenSteps(nextSelection: string, nextBackhaul: "wired" | "wifi") {
    if (nextSelection === "none") onStepsChange?.([]);
    else onStepsChange?.(stepsForBackhaul(nextBackhaul));
  }

  async function requestPlan(nextBackhaul = backhaul) {
    setBusy(true);
    setError("");
    setPlan(null);
    setPhase("plan");
    try {
      const req = buildMeshPlanRequest({
        deviceId: device.id,
        selection,
        backhaul: nextBackhaul,
        partnerId,
        groupName,
        defaultName: list?.default_name || "Home Wi-Fi",
      });
      const res = await apiJSON<MeshGroupPlan>(
        "/api/network/mesh-groups/plan",
        "POST",
        req,
        "Could not build the mesh plan",
      );
      setPlan(res);
      onStepsChange?.(res.steps);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not build the mesh plan");
    } finally {
      setBusy(false);
    }
  }

  async function commitPlan() {
    if (!plan || !plan.ready || plan.blockers.length > 0) return;
    setBusy(true);
    setError("");
    try {
      const res = await apiJSON<MeshGroupCommitResponse>(
        "/api/network/mesh-groups/commit",
        "POST",
        { ...plan, ack: true },
        "Could not save the mesh group",
      );
      setCommitResult(res);
      setPhase("done");
      onStepsChange?.(res.steps);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save the mesh group");
    } finally {
      setBusy(false);
    }
  }

  let content = null;
  if (phase === "join") {
    content = (
      <MeshJoinCard
        list={list}
        selection={selection}
        cablePresent={cablePresent}
        onSelect={(val) => {
          setSelection(val);
          updateChosenSteps(val, backhaul);
        }}
        onSkip={() => {
          onStepsChange?.([]);
          onSkip();
        }}
        onContinue={() => {
          if (selection === "none") {
            onStepsChange?.([]);
            onSkip();
            return;
          }
          updateChosenSteps(selection, backhaul);
          setPhase("backhaul");
        }}
      />
    );
  } else if (phase === "backhaul") {
    const pickedGroup = list.groups.find((g) => g.id === selection);
    const groupLabel =
      selection === "new" ? "Starting a new mesh." : `Joining ${pickedGroup?.name ?? "mesh"}.`;
    content = (
      <MeshBackhaulCard
        groupLabel={groupLabel}
        backhaul={backhaul}
        cablePresent={cablePresent}
        busy={busy}
        primaryLabel={selection === "new" ? "Continue" : "See the plan"}
        onChange={(nextBh) => {
          setBackhaul(nextBh);
          updateChosenSteps(selection, nextBh);
        }}
        onBack={() => setPhase("join")}
        onContinue={() => {
          if (selection === "new") setPhase("partner");
          else void requestPlan(backhaul);
        }}
      />
    );
  } else if (phase === "partner") {
    content = (
      <MeshPartnerCard
        partners={partners}
        partnerId={partnerId}
        groupName={groupName}
        defaultName={list.default_name || "Home Wi-Fi"}
        busy={busy}
        onPartnerChange={setPartnerId}
        onGroupNameChange={setGroupName}
        onBack={() => setPhase("backhaul")}
        onContinue={() => void requestPlan(backhaul)}
      />
    );
  } else if (phase === "plan") {
    const pickedGroup = list.groups.find((g) => g.id === selection);
    content = (
      <MeshPlanCard
        plan={plan}
        groupName={selection === "new" ? groupName : (pickedGroup?.name ?? groupName)}
        backhaul={backhaul}
        simple={simple}
        loading={busy && !plan}
        busy={busy}
        error={error}
        onRetry={() => void requestPlan(backhaul)}
        onBack={() => setPhase(selection === "new" ? "partner" : "backhaul")}
        onCommit={() => void commitPlan()}
      />
    );
  } else if (phase === "done" && commitResult) {
    content = (
      <MeshDoneCard
        deviceName={device.name}
        commitResult={commitResult}
        backhaul={backhaul}
        nextIndex={handoffIndex}
        onFinishLater={() => {
          onActiveStepChange?.(null);
          onComplete();
        }}
        onStartStep={(idx) => {
          setHandoffIndex(idx);
          setPhase("handoff");
          onActiveStepChange?.(idx);
        }}
      />
    );
  } else if (phase === "handoff" && commitResult) {
    content = (
      <MeshHandoffView
        device={device}
        steps={commitResult.steps}
        stepIndex={handoffIndex}
        role={role}
        simple={simple}
        finishLabel={finishLabel}
        onBackToSummary={() => {
          setPhase("done");
          onActiveStepChange?.(null);
        }}
        onNextStep={() => {
          const next = handoffIndex + 1;
          if (next < commitResult.steps.length) {
            setHandoffIndex(next);
            onActiveStepChange?.(next);
          } else {
            onActiveStepChange?.(null);
            onComplete();
          }
        }}
        onFinish={() => {
          onActiveStepChange?.(null);
          onComplete();
        }}
      />
    );
  }

  if (!content) return null;
  return <div ref={wrapRef}>{content}</div>;
}
