import { useEffect, useMemo, useRef, useState } from "react";
import { Rocket } from "lucide-react";
import { startPoll } from "../useApi";
import { apiJSON } from "../api";
import type {
  Device,
  FirmwareHardwareQualification,
  FirmwarePlan,
  FirmwareRelease,
  FirmwareRollout,
  FirmwareRolloutQualificationStatus,
  FirmwareSettings,
  Role,
} from "../types";
import UpgradeJob from "./UpgradeJob";
import {
  Button,
  Callout,
  FeatureOff,
  Card,
  Checkbox,
  Field,
  RefreshButton,
  Select,
  StatusPill,
  TextArea,
  TextInput,
  rolloutStatusLabel,
  shortDate,
  useAutoClear,
  Loading,
} from "./ui";

const requiredChecks = [
  ["image_hash_verified", "Image hash verified"],
  ["pre_flash_backup_verified", "Pre-flash backup verified"],
  ["sysupgrade_test_passed", "Sysupgrade test passed"],
  ["post_reboot_reachable", "Device reachable after reboot"],
  ["post_reboot_inventory_verified", "Post-reboot inventory verified"],
  ["management_access_verified", "Management access verified"],
] as const;
const emptyPlan: FirmwarePlan = {
  version: "",
  version_code: "",
  kernel: "",
  target: "",
  profile: "",
  profile_title: "",
  package_manager: "opkg",
  packages: [],
  kept: [],
  renamed: [],
  dropped: [],
  unavailable: [],
  removed_defaults: [],
  blockers: [],
  warnings: [],
};
const activeStatuses = ["awaiting_canary", "canary_running", "awaiting_batch", "batch_running"];
const stableRelease = (r: FirmwareRelease) => !r.snapshot && !r.release_candidate;
const defaultRelease = (releases: FirmwareRelease[]) => releases.find(stableRelease)?.version ?? "";
const short = (value: string) =>
  value.length > 18 ? value.slice(0, 10) + "…" + value.slice(-6) : value;

type QualificationDraft = {
  board_name: string;
  model: string;
  source_release: string;
  target_release: string;
  tested_on: string;
  physical_hardware: boolean;
  upgrade_checks: string[];
  upgrade_outcome: string;
  recovery_method: string;
  recovery_outcome: string;
  evidence_reference: string;
  notes: string;
};

export default function FirmwareRollouts({
  devices,
  role,
  onChanged,
}: {
  devices: Device[];
  role: Role;
  onChanged: () => void;
}) {
  const canAdmin = role === "admin",
    canRead = role === "admin" || role === "operator";
  const enrolled = useMemo(
    () => devices.filter((d) => d.status !== "unknown" && d.has_key),
    [devices],
  );
  const [rollouts, setRollouts] = useState<FirmwareRollout[]>([]);
  const [selectedID, setSelectedID] = useState<number | null>(null);
  const [detail, setDetail] = useState<FirmwareRollout | null>(null);
  const [qualification, setQualification] = useState<FirmwareRolloutQualificationStatus | null>(
    null,
  );
  const [releases, setReleases] = useState<FirmwareRelease[]>([]);
  const [buildServerOff, setBuildServerOff] = useState(false);
  const [loading, setLoading] = useState(false),
    [busy, setBusy] = useState(false);
  const [error, setError] = useState(""),
    [notice, setNotice] = useState("");
  useAutoClear(Boolean(notice), () => setNotice(""));
  const [showCreate, setShowCreate] = useState(false);
  const [version, setVersion] = useState(""),
    [canaryID, setCanaryID] = useState("");
  const [assignments, setAssignments] = useState<Record<string, number>>({});
  const [maxConcurrent, setMaxConcurrent] = useState("2");
  const [pauseReason, setPauseReason] = useState("Paused by administrator");
  const [gapIndex, setGapIndex] = useState(0);
  const [qualificationDraft, setQualificationDraft] = useState<QualificationDraft>({
    board_name: "",
    model: "",
    source_release: "",
    target_release: "",
    tested_on: new Date().toISOString().slice(0, 10),
    physical_hardware: false,
    upgrade_checks: [],
    upgrade_outcome: "passed",
    recovery_method: "failsafe",
    recovery_outcome: "passed",
    evidence_reference: "",
    notes: "",
  });

  async function loadRollouts() {
    try {
      const data = await apiJSON<FirmwareRollout[]>(
        "/api/firmware/rollouts",
        "GET",
        undefined,
        "Could not load update plans",
      );
      setRollouts(data);
      setSelectedID((current) => current ?? data[0]?.id ?? null);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load update plans");
    }
  }
  const detailSeq = useRef(0);
  async function loadDetail(id: number) {
    const seq = ++detailSeq.current;
    try {
      const [campaign, qualificationStatus] = await Promise.all([
        apiJSON<FirmwareRollout>(
          "/api/firmware/rollouts/" + id,
          "GET",
          undefined,
          "Could not load the update plan",
        ),
        apiJSON<FirmwareRolloutQualificationStatus>(
          "/api/firmware/rollouts/" + id + "/qualification-status",
          "GET",
          undefined,
          "Could not load hardware qualification status",
        ),
      ]);
      if (seq !== detailSeq.current) return;
      setDetail(campaign);
      setQualification(qualificationStatus);
    } catch (e) {
      if (seq !== detailSeq.current) return;
      setError(e instanceof Error ? e.message : "Could not load the selected update plan");
    }
  }
  const [turningOn, setTurningOn] = useState(false);
  const [settingsTick, setSettingsTick] = useState(0);
  async function turnOnBuildServer() {
    setTurningOn(true);
    setError("");
    try {
      const cur = await apiJSON<FirmwareSettings>("/api/firmware/settings", "GET");
      await apiJSON(
        "/api/firmware/settings",
        "PUT",
        { build_server_enabled: true, build_server_url: cur.build_server_url },
        "Could not turn on the build server",
      );
      setSettingsTick((n) => n + 1);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not turn on the build server");
    } finally {
      setTurningOn(false);
    }
  }
  useEffect(() => {
    if (!canRead) return;
    let live = true;
    setLoading(true);
    // The releases endpoint answers 409 while the build server is off, so read the existing
    // firmware settings first and skip that call. The rollout list itself does not need it.
    void Promise.all([
      loadRollouts(),
      apiJSON<FirmwareSettings>(
        "/api/firmware/settings",
        "GET",
        undefined,
        "Could not load firmware settings",
      )
        .then((settings) => {
          if (!live) return;
          setBuildServerOff(!settings.build_server_enabled);
          if (!settings.build_server_enabled) return;
          return apiJSON<{ releases: FirmwareRelease[] }>(
            "/api/firmware/releases",
            "GET",
            undefined,
            "Could not load releases",
          )
            .then((d) => {
              if (!live) return;
              setReleases(d.releases);
              setVersion((v) => v || defaultRelease(d.releases));
            })
            .catch((e) => {
              if (live) setError(e instanceof Error ? e.message : "Could not load releases");
            });
        })
        .catch((e) => {
          if (live) setError(e instanceof Error ? e.message : "Could not load firmware settings");
        }),
    ]).finally(() => {
      if (live) setLoading(false);
    });
    return () => {
      live = false;
    };
  }, [canRead, settingsTick]);
  useEffect(() => {
    if (selectedID !== null) {
      setDetail(null);
      setQualification(null);
      void loadDetail(selectedID);
    } else {
      detailSeq.current++;
      setDetail(null);
      setQualification(null);
    }
  }, [selectedID]);
  useEffect(() => {
    if (!detail || !activeStatuses.includes(detail.status)) return;
    return startPoll(() => {
      void loadDetail(detail.id);
      void loadRollouts();
    }, 5000);
  }, [detail?.id, detail?.status]);
  useEffect(() => {
    const gap = qualification?.missing[gapIndex];
    if (!gap) return;
    setQualificationDraft((d) => ({
      ...d,
      board_name: gap.board_name,
      model: gap.model,
      source_release: gap.source_release,
      target_release: gap.target_release,
      physical_hardware: false,
      upgrade_checks: [],
      upgrade_outcome: "passed",
      recovery_method: "failsafe",
      recovery_outcome: "passed",
      evidence_reference: "",
      notes: "",
    }));
  }, [qualification?.missing, gapIndex]);

  function updateDraft<K extends keyof QualificationDraft>(key: K, value: QualificationDraft[K]) {
    setQualificationDraft((d) => ({ ...d, [key]: value }));
  }
  async function refresh(id = selectedID) {
    await loadRollouts();
    if (id !== null) await loadDetail(id);
    onChanged();
  }
  async function createDraft() {
    if (!canaryID) {
      setError("Choose which device to update first.");
      return;
    }
    const selected = Object.entries(assignments).filter(([id]) => id !== canaryID);
    const highest = Math.max(0, ...selected.map(([, batch]) => batch));
    const batches: string[][] = [];
    for (let batch = 1; batch <= highest; batch++) {
      const members = selected.filter(([, assigned]) => assigned === batch).map(([id]) => id);
      if (!members.length) {
        setError("Batch numbers must be consecutive with no empty batches.");
        return;
      }
      batches.push(members);
    }
    const body = {
      version,
      canary_device_id: canaryID,
      batches,
      max_concurrent_flashes: Number(maxConcurrent),
    };
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const created = await apiJSON<FirmwareRollout>(
        "/api/firmware/rollouts",
        "POST",
        body,
        "Could not create the update plan",
      );
      setSelectedID(created.id);
      setDetail(created);
      setShowCreate(false);
      setAssignments({});
      try {
        await apiJSON<FirmwareRollout>(
          "/api/firmware/rollouts/" + created.id + "/preview",
          "POST",
          undefined,
          "Could not check the plan",
        );
        await loadDetail(created.id);
        setNotice("Plan created and checked. Look it over before you start.");
      } catch (e) {
        setError(e instanceof Error ? e.message : "Could not check the plan");
        await loadDetail(created.id);
      }
      await loadRollouts();
      onChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not create the update plan");
    } finally {
      setBusy(false);
    }
  }
  async function action(path: string, body?: unknown, success?: string) {
    if (!detail) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await apiJSON(
        "/api/firmware/rollouts/" + detail.id + path,
        "POST",
        body,
        "Update plan action failed",
      );
      await refresh(detail.id);
      if (success) setNotice(success);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Update plan action failed");
      await loadDetail(detail.id);
    } finally {
      setBusy(false);
    }
  }
  async function prepareDevice(deviceID: string) {
    if (!detail) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await apiJSON(
        "/api/firmware/rollouts/" + detail.id + "/devices/" + deviceID + "/prepare",
        "POST",
        undefined,
        "Could not get the device ready",
      );
      await refresh(detail.id);
      setNotice(
        "Device preparation started. The existing upgrade job will show progress and the individual flash confirmation.",
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not get the device ready");
      await loadDetail(detail.id);
    } finally {
      setBusy(false);
    }
  }
  async function recordQualification() {
    if (!detail || !qualificationDraft.evidence_reference.trim()) {
      setError("Say where the proof is.");
      return;
    }
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await apiJSON<FirmwareHardwareQualification>(
        "/api/firmware/hardware-qualifications",
        "POST",
        qualificationDraft,
        "Could not save the test record",
      );
      await loadDetail(detail.id);
      onChanged();
      setNotice("Test record saved.");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save the test record");
    } finally {
      setBusy(false);
    }
  }
  const selected = detail;
  // Plain reason the Create plan button is off, so the user knows the next step.
  const createBlockReason = !enrolled.length
    ? "Add devices before making an update plan."
    : buildServerOff
      ? "No releases to choose: turn on the build server first."
      : !version
        ? "No stable release is available yet. Refresh, or check the firmware settings."
        : !canaryID
          ? "Choose the device to update first."
          : "";
  const canStart = Boolean(
    canAdmin && selected?.status === "previewed" && qualification?.qualified,
  );
  const canAdvance = Boolean(canAdmin && selected?.status === "awaiting_batch");
  const canPause = Boolean(canAdmin && selected && activeStatuses.includes(selected.status));
  const canResume = Boolean(canAdmin && selected?.status === "paused");
  const selectedDevices = selected?.devices ?? [];
  const canCancel = Boolean(
    canAdmin &&
    selected &&
    !selectedDevices.some((d) => d.upgrade_id || (d.requeued_count ?? 0) > 0) &&
    selected.status !== "complete" &&
    selected.status !== "cancelled",
  );
  const canPreview = Boolean(canAdmin && selected?.status === "draft");
  const currentBatchLabel =
    selected?.current_batch === 0 ? "First device" : "Group " + (selected?.current_batch ?? 0);

  if (!canRead) return null;
  return (
    <section className="firmware-rollouts ui-stack">
      {buildServerOff && (
        <FeatureOff
          title="Build server is off"
          does="Lists releases and builds update images. Only the device model and current release are sent to the build server."
          needs={canAdmin ? undefined : "Ask an administrator to turn it on."}
          turnOn={canAdmin && { busy: turningOn, onClick: () => void turnOnBuildServer() }}
        />
      )}
      <Card
        icon={<Rocket size={16} aria-hidden="true" />}
        tone="orange"
        title="Update several devices"
        subtitle="Update one device first. If it works, update the rest in small groups. Nothing starts until you say so."
        action={
          <div className="tools">
            {canAdmin && !buildServerOff && (
              <Button
                variant={showCreate ? "secondary" : "primary"}
                onClick={() => setShowCreate((v) => !v)}
              >
                {showCreate ? "Close" : "New update plan"}
              </Button>
            )}
            <RefreshButton onRefresh={() => refresh()} disabled={loading || busy} />
          </div>
        }
      >
        {showCreate && canAdmin ? (
          <div className="rollout-create">
            <p className="muted">Making a plan does not change any device.</p>
            <div className="rollout-form-grid">
              <Select
                label="Target release"
                value={version}
                onChange={setVersion}
                options={releases
                  .filter(stableRelease)
                  .map((r) => ({ value: r.version, label: r.version + " · " + r.branch }))}
              />
              <Select
                label="Update this device first"
                value={canaryID}
                onChange={setCanaryID}
                options={[
                  { value: "", label: "Choose a device" },
                  ...enrolled.map((d) => ({
                    value: d.id,
                    label: d.name + " · " + (d.firmware || "release unknown"),
                  })),
                ]}
              />
              <Select
                label="Devices updated at the same time"
                value={maxConcurrent}
                onChange={setMaxConcurrent}
                options={[
                  { value: "1", label: "1 device" },
                  { value: "2", label: "2 devices (maximum)" },
                ]}
              />
            </div>
            <p className="firmware-read">
              Tick the other devices and put them in groups. The first device is updated alone,
              before any group.
            </p>
            <div className="rollout-device-select">
              {enrolled
                .filter((d) => d.id !== canaryID)
                .map((d) => (
                  <div className="rollout-device-row" key={d.id}>
                    <Checkbox
                      checked={assignments[d.id] !== undefined}
                      onChange={(checked) =>
                        setAssignments((old) => {
                          const next = { ...old };
                          if (checked) next[d.id] = 1;
                          else delete next[d.id];
                          return next;
                        })
                      }
                      label={
                        <>
                          <span>{d.name}</span>
                          <small>
                            {d.model || "Model unknown"} · {d.firmware || "Release unknown"} ·{" "}
                            {d.status}
                          </small>
                        </>
                      }
                    />
                    {assignments[d.id] !== undefined && (
                      <Select
                        ariaLabel={"Batch for " + d.name}
                        value={String(assignments[d.id])}
                        onChange={(v) => setAssignments((old) => ({ ...old, [d.id]: Number(v) }))}
                        options={[1, 2, 3, 4].map((n) => ({
                          value: String(n),
                          label: "Batch " + n,
                        }))}
                      />
                    )}
                  </div>
                ))}
              {!enrolled.length && (
                <p className="empty-line">Add devices before making an update plan.</p>
              )}
            </div>
            <div className="snapshot-controls">
              <Button
                busy={busy}
                variant="primary"
                disabled={busy || !version || !canaryID || !enrolled.length}
                onClick={() => createDraft()}
              >
                {busy ? "Creating…" : "Create plan"}
              </Button>
              {createBlockReason && <p className="muted">{createBlockReason}</p>}
            </div>
          </div>
        ) : (
          <p className="empty-line">Pick a plan below or create a new one.</p>
        )}
      </Card>
      {error ? (
        <Callout tone="error" className="backup-message">
          {error}
        </Callout>
      ) : notice ? (
        <Callout tone="info" className="backup-message">
          {notice}
        </Callout>
      ) : null}
      <div className="rollout-layout">
        <div className="table-card rollout-list">
          <div className="table-meta">
            <span>
              ● &nbsp; Update plans &nbsp; <b>{rollouts.length}</b>
            </span>
          </div>
          {loading ? (
            <p className="empty-line">
              <Loading label="Loading update plans…" />
            </p>
          ) : rollouts.length === 0 ? (
            <p className="empty-line">No update plans yet.</p>
          ) : (
            rollouts.map((r) => (
              <Button
                variant="secondary"
                key={r.id}
                className={"rollout-list-item" + (selectedID === r.id ? " selected" : "")}
                onClick={() => setSelectedID(r.id)}
              >
                <span>
                  <b>
                    #{r.id} · OpenWrt {r.version}
                  </b>
                  <small>
                    {r.devices.length} devices · {r.created_at ? shortDate(r.created_at) : ""}
                  </small>
                </span>
                <strong className={"rollout-status status-" + r.status}>
                  {rolloutStatusLabel(r.status)}
                </strong>
              </Button>
            ))
          )}
        </div>
        <div className="rollout-detail">
          {!selected && (
            <div className="table-card">
              <p className="empty-line">Choose an update plan or make a new one.</p>
            </div>
          )}
          {selected && (
            <>
              <div className="table-card rollout-overview">
                <div className="table-meta">
                  <span>
                    ● &nbsp; Update plan #{selected.id} · OpenWrt {selected.version}
                  </span>
                  <strong className={"rollout-status status-" + selected.status}>
                    {rolloutStatusLabel(selected.status)}
                  </strong>
                </div>
                <div className="rollout-facts">
                  <div>
                    <small>CURRENT STEP</small>
                    <b>{currentBatchLabel}</b>
                  </div>
                  <div>
                    <small>AT THE SAME TIME</small>
                    <b>up to {selected.max_concurrent_flashes}</b>
                  </div>
                  <div>
                    <small>DEVICES</small>
                    <b>{selectedDevices.length}</b>
                  </div>
                  <div>
                    <small>UPDATED FIRST</small>
                    <b>
                      {selectedDevices.find((d) => d.device_id === selected.canary_device_id)
                        ?.device_name ?? selected.canary_device_id}
                    </b>
                  </div>
                </div>
                {selected.pause_reason && (
                  <Callout tone="warn" className="backup-message">
                    <b>Paused:</b> {selected.pause_reason}
                    <p>
                      Do not retry a flash that may have been sent. Look at the device notes below.
                      Resume works only when no device may have been changed; a device whose update
                      never started goes back to the queue.
                    </p>
                  </Callout>
                )}
                <div className="snapshot-controls">
                  {canPreview && (
                    <Button
                      variant="primary"
                      disabled={busy}
                      onClick={() => action("/preview", undefined, "Plan checked.")}
                    >
                      Check plan
                    </Button>
                  )}
                  {canStart && (
                    <Button
                      variant="danger"
                      disabled={busy}
                      onClick={() =>
                        action("/start", undefined, "Plan started. Get the first device ready.")
                      }
                    >
                      Start plan
                    </Button>
                  )}
                  {canAdvance && (
                    <Button
                      variant="primary"
                      disabled={busy}
                      onClick={() => action("/advance", undefined, "Next group is ready.")}
                    >
                      Continue with next group
                    </Button>
                  )}
                  {canPause && (
                    <Button
                      variant="secondary"
                      disabled={busy}
                      onClick={() => action("/pause", { reason: pauseReason })}
                    >
                      Pause plan
                    </Button>
                  )}
                  {canResume && (
                    <Button
                      variant="primary"
                      disabled={busy}
                      onClick={() => action("/resume", undefined, "Plan resumed.")}
                    >
                      Resume plan
                    </Button>
                  )}
                  {canCancel && (
                    <Button
                      variant="secondary"
                      disabled={busy}
                      onClick={() =>
                        action("/cancel", undefined, "Plan cancelled. No device was changed.")
                      }
                    >
                      Cancel plan
                    </Button>
                  )}
                </div>
                {canPause && (
                  <Field label="Pause reason">
                    <TextInput value={pauseReason} maxLength={500} onChange={setPauseReason} />
                  </Field>
                )}
                {selected.status === "previewed" && qualification && !qualification.qualified && (
                  <p className="empty-line">
                    This plan cannot start until each kind of device has been tried on this
                    hardware.
                  </p>
                )}
              </div>
              {selected.status !== "draft" && (
                <div className="table-card rollout-qualification">
                  <div className="table-meta">
                    <span>● &nbsp; Tried on this hardware</span>
                    <StatusPill tone={qualification?.qualified ? "ok" : "warn"} dot={false}>
                      {qualification?.qualified ? "Tried on hardware" : "Not tried yet"}
                    </StatusPill>
                  </div>
                  {qualification && (
                    <p>
                      {qualification.matched.length} of {qualification.required_hardware} kinds of
                      device already tried.
                    </p>
                  )}
                  {qualification?.matched.map((q) => (
                    <div className="rollout-qualification-row" key={q.id}>
                      <b>
                        {q.board_name} · {q.model}
                      </b>
                      <span>
                        {q.source_release} → {q.target_release}
                      </span>
                      <small>
                        Tested {q.tested_on} · recovery: {q.recovery_method} · evidence:{" "}
                        {q.evidence_reference}
                      </small>
                    </div>
                  ))}
                  {qualification?.missing.map((gap, i) => (
                    <div
                      className="rollout-qualification-row missing"
                      key={gap.board_name + "|" + gap.model + "|" + gap.source_release}
                    >
                      <b>
                        Not tried yet · {gap.board_name} · {gap.model}
                      </b>
                      <span>
                        {gap.source_release} → {gap.target_release}
                      </span>
                      <small>
                        {gap.device_ids.length} device(s):{" "}
                        {gap.device_ids
                          .map(
                            (id) =>
                              selectedDevices.find((d) => d.device_id === id)?.device_name ??
                              short(id),
                          )
                          .join(", ")}
                      </small>
                      {canAdmin && (
                        <Button variant="secondary" onClick={() => setGapIndex(i)}>
                          Mark as tested
                        </Button>
                      )}
                    </div>
                  ))}
                  {canAdmin && qualification?.missing[gapIndex] && (
                    <div className="rollout-qualification-form">
                      <h3>Mark as tested</h3>
                      <p>
                        Only record a test you really did on this exact device. The record cannot be
                        edited later and needs a note of where the proof is.
                      </p>
                      <div className="rollout-form-grid">
                        <Field label="Board">
                          <TextInput
                            value={qualificationDraft.board_name}
                            readOnly
                            onChange={() => {}}
                          />
                        </Field>
                        <Field label="Model">
                          <TextInput
                            value={qualificationDraft.model}
                            readOnly
                            onChange={() => {}}
                          />
                        </Field>
                        <Field label="Source release">
                          <TextInput
                            value={qualificationDraft.source_release}
                            readOnly
                            onChange={() => {}}
                          />
                        </Field>
                        <Field label="Target release">
                          <TextInput
                            value={qualificationDraft.target_release}
                            readOnly
                            onChange={() => {}}
                          />
                        </Field>
                        <Field label="Tested on">
                          <TextInput
                            type="date"
                            value={qualificationDraft.tested_on}
                            onChange={(v) => updateDraft("tested_on", v)}
                          />
                        </Field>
                        <Select
                          label="Upgrade outcome"
                          value={qualificationDraft.upgrade_outcome}
                          onChange={(v) => updateDraft("upgrade_outcome", v)}
                          options={[
                            { value: "passed", label: "Passed" },
                            { value: "failed", label: "Failed" },
                          ]}
                        />
                        <Select
                          label="Recovery method"
                          value={qualificationDraft.recovery_method}
                          onChange={(v) => updateDraft("recovery_method", v)}
                          options={[
                            { value: "failsafe", label: "Failsafe" },
                            { value: "factory_reset", label: "Factory reset" },
                            { value: "serial_console", label: "Serial console" },
                            { value: "tftp", label: "TFTP" },
                            { value: "dual_image", label: "Dual image" },
                            { value: "not_exercised", label: "Not exercised" },
                          ]}
                        />
                        <Select
                          label="Recovery outcome"
                          value={qualificationDraft.recovery_outcome}
                          onChange={(v) => updateDraft("recovery_outcome", v)}
                          options={[
                            { value: "passed", label: "Passed" },
                            { value: "failed", label: "Failed" },
                          ]}
                        />
                      </div>
                      <Checkbox
                        checked={qualificationDraft.physical_hardware}
                        onChange={(v) => updateDraft("physical_hardware", v)}
                        label="I tested this exact board/model on physical hardware."
                      />
                      <div className="rollout-checks">
                        <b>Required upgrade checks</b>
                        {requiredChecks.map(([key, label]) => (
                          <Checkbox
                            key={key}
                            checked={qualificationDraft.upgrade_checks.includes(key)}
                            onChange={(checked) =>
                              updateDraft(
                                "upgrade_checks",
                                checked
                                  ? [...qualificationDraft.upgrade_checks, key]
                                  : qualificationDraft.upgrade_checks.filter((x) => x !== key),
                              )
                            }
                            label={label}
                          />
                        ))}
                      </div>
                      <Field label="Where is the proof?">
                        <TextInput
                          value={qualificationDraft.evidence_reference}
                          onChange={(v) => updateDraft("evidence_reference", v)}
                          placeholder="Lab run, ticket, report or test record"
                        />
                      </Field>
                      <TextArea
                        label="Notes"
                        value={qualificationDraft.notes}
                        onChange={(v) => updateDraft("notes", v)}
                        rows={2}
                      />
                      <div className="snapshot-controls">
                        <Button
                          variant="primary"
                          disabled={busy || !qualificationDraft.evidence_reference.trim()}
                          onClick={() => recordQualification()}
                        >
                          Save test record
                        </Button>
                      </div>
                    </div>
                  )}
                </div>
              )}
              <div className="table-card rollout-members">
                <div className="table-meta">
                  <span>● &nbsp; Order of devices</span>
                  <span>Now: {currentBatchLabel}</span>
                </div>
                {selectedDevices.map((member) => (
                  <article
                    className={
                      "rollout-member" +
                      (member.batch_number === selected.current_batch ? " current" : "")
                    }
                    key={member.device_id}
                  >
                    <div className="rollout-member-head">
                      <div>
                        <b>{member.device_name}</b>
                        <small>
                          {member.model} · {member.current_release} → {selected.version} ·{" "}
                          {member.board_name} / {member.target}
                        </small>
                      </div>
                      <div>
                        <span className="rollout-batch">
                          {member.batch_number === 0 ? "FIRST" : "GROUP " + member.batch_number}
                        </span>
                        <strong className={"rollout-status status-" + member.status}>
                          {rolloutStatusLabel(member.status)}
                        </strong>
                      </div>
                    </div>
                    {member.plan && (
                      <div className="rollout-plan-summary">
                        <span>
                          Plan fingerprint <code>{short(member.plan_digest ?? "")}</code>
                        </span>
                        <span>
                          Inventory <code>{short(member.inventory_digest)}</code>
                        </span>
                        <span>
                          Package list version <b>{member.desired_package_set_revision}</b>
                        </span>
                        <span>
                          {member.plan.packages.length} package entries ·{" "}
                          {member.plan.warnings.length} warnings · {member.plan.blockers.length}{" "}
                          blockers
                        </span>
                      </div>
                    )}
                    {member.guidance && (
                      <Callout tone="warn">
                        <b>What to do:</b> {member.guidance}
                      </Callout>
                    )}
                    {member.plan?.blockers.map((item) => (
                      <Callout tone="error" key={item}>
                        {item}
                      </Callout>
                    ))}
                    {member.plan?.warnings.map((item) => (
                      <Callout tone="warn" key={item}>
                        {item}
                      </Callout>
                    ))}
                    {canAdmin &&
                      member.status === "queued" &&
                      member.batch_number === selected.current_batch &&
                      ((member.batch_number === 0 && selected.status === "awaiting_canary") ||
                        (member.batch_number > 0 && selected.status === "batch_running")) && (
                        <div className="snapshot-controls">
                          <Button
                            variant="secondary"
                            disabled={busy}
                            onClick={() => prepareDevice(member.device_id)}
                          >
                            Get {member.device_name} ready
                          </Button>
                        </div>
                      )}
                    {member.upgrade_id !== undefined && member.upgrade_id !== null && (
                      <UpgradeJob
                        deviceId={member.device_id}
                        deviceName={member.device_name}
                        version={selected.version}
                        role={role}
                        plan={member.plan ?? emptyPlan}
                        campaignMode
                        upgradeId={member.upgrade_id}
                        campaignActive={activeStatuses.includes(selected.status)}
                      />
                    )}
                  </article>
                ))}
              </div>
            </>
          )}
        </div>
      </div>
    </section>
  );
}
