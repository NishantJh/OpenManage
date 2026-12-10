import { useCallback, useEffect, useRef, useState } from "react";
import { apiJSON } from "../../api";
import type {
  BackupResult,
  Device,
  DeviceBackup,
  DeviceCapabilities,
  DeviceSettings,
  IpamView,
  RouterSetupApplyResponse,
  RouterSetupProbe,
  SetupRunRecord,
  TriageRun,
} from "../../types";
import { FlowShell } from "../ui";
import { DeviceArt } from "../ui/DeviceArt";
import type { FirstContactPlan } from "../PrepareDevice";
import type { SetupPlanView } from "../SetupPreview";
import RouterSetupStep1Prepare from "./RouterSetupStep1Prepare";
import RouterSetupStep2Probe from "./RouterSetupStep2Probe";
import RouterSetupStep3Internet from "./RouterSetupStep3Internet";
import RouterSetupStep4Network from "./RouterSetupStep4Network";
import RouterSetupStep5Preview from "./RouterSetupStep5Preview";
import RouterSetupStep6Apply from "./RouterSetupStep6Apply";
import RouterSetupStep7Result from "./RouterSetupStep7Result";
import {
  ROUTER_SETUP_STEPS,
  browserTimezoneGuess,
  buildRouterPlanAnswers,
  deviceHasRadios,
  existingRouterSsids,
  findRestorableBackup,
  findRouterCandidate,
  resumeRouterSetupStep,
  secretStageActive,
  setupFailedAtInternet,
  type WanCheckState,
} from "./routerSetupHelpers";

export default function RouterSetupFlow({
  devices,
  initialDevice,
  simple,
  onClose,
  onNeedAddRouter,
  onChanged,
}: {
  devices: Device[];
  initialDevice: Device | null;
  simple: boolean;
  onClose: () => void;
  onNeedAddRouter: (address: string) => void;
  onChanged: () => void;
}) {
  const [selectedId, setSelectedId] = useState(
    () => initialDevice?.id ?? findRouterCandidate(devices)?.id ?? "",
  );
  const selectedDevice = devices.find((d) => d.id === selectedId) ?? initialDevice ?? null;

  const [step, setStep] = useState(() => (initialDevice ? 2 : 1));
  const [ipam, setIpam] = useState<IpamView | null>(null);
  const [firstContact, setFirstContact] = useState<FirstContactPlan | null>(null);
  const [prepLoading, setPrepLoading] = useState(false);
  const [prepError, setPrepError] = useState("");
  const [fcCheckedOk, setFcCheckedOk] = useState(false);

  const [probe, setProbe] = useState<RouterSetupProbe | null>(null);
  const [settings, setSettings] = useState<DeviceSettings | null>(null);
  const [caps, setCaps] = useState<DeviceCapabilities | null>(null);
  const [probeBusy, setProbeBusy] = useState(false);
  const [probeError, setProbeError] = useState("");
  const [needsRead, setNeedsRead] = useState(false);
  const [backupBusy, setBackupBusy] = useState(false);

  const [wanType, setWanType] = useState<"dhcp" | "pppoe" | "static">("dhcp");
  const [wanUsername, setWanUsername] = useState("");
  const [wanPassword, setWanPassword] = useState("");

  const zoneGuess = useRef(browserTimezoneGuess());
  const [deviceName, setDeviceName] = useState(selectedDevice?.name ?? "");
  const [address, setAddress] = useState(selectedDevice?.address ?? "192.168.1.1");
  const [lanNetmask, setLanNetmask] = useState("255.255.255.0");
  const [dhcpStart, setDhcpStart] = useState("100");
  const [dhcpLimit, setDhcpLimit] = useState("150");
  const [zoneName, setZoneName] = useState(zoneGuess.current.zoneName);
  const [posixTz, setPosixTz] = useState(zoneGuess.current.timezone);
  const [country, setCountry] = useState("");
  const [ssid, setSsid] = useState("");
  const [wifiPassphrase, setWifiPassphrase] = useState("");
  const [sqmChosen, setSqmChosen] = useState(false);

  const [planView, setPlanView] = useState<SetupPlanView | null>(null);
  const [planBusy, setPlanBusy] = useState(false);
  const [planError, setPlanError] = useState("");
  const [off, setOff] = useState<Record<string, boolean>>({});
  const [ackDisruption, setAckDisruption] = useState(false);
  const [confirmName, setConfirmName] = useState("");
  const [applyBusy, setApplyBusy] = useState(false);
  const [applyError, setApplyError] = useState("");

  const [run, setRun] = useState<SetupRunRecord | null>(null);
  const [devicePassword, setDevicePassword] = useState("");
  const [devicePwSaved, setDevicePwSaved] = useState(false);
  const [wifiPwOnce, setWifiPwOnce] = useState("");
  const [wifiPwSaved, setWifiPwSaved] = useState(false);

  const [wanCheck, setWanCheck] = useState<WanCheckState>({ phase: "idle" });
  const [restoreLookupBusy, setRestoreLookupBusy] = useState(false);
  const [restoreError, setRestoreError] = useState("");
  const [restoreTarget, setRestoreTarget] = useState<DeviceBackup | null>(null);
  const [restoreStartedMsg, setRestoreStartedMsg] = useState("");

  const alive = useRef(true);
  useEffect(() => {
    alive.current = true;
    return () => {
      alive.current = false;
    };
  }, []);

  // Keep shareable non-secret route param synced while open so browser reloads resume.
  useEffect(() => {
    if (typeof window === "undefined") return;
    const url = new URL(window.location.href);
    if (selectedDevice) url.searchParams.set("setup-router", selectedDevice.id);
    else url.searchParams.set("setup-router", "new");
    window.history.replaceState(null, "", url.pathname + url.search + url.hash);
  }, [selectedDevice?.id]);

  const loadPrepare = useCallback(async () => {
    setPrepLoading(true);
    setPrepError("");
    try {
      const ipamRes = await apiJSON<IpamView>(
        "/api/ipam",
        "GET",
        undefined,
        "Could not load address plan",
      ).catch(() => null);
      const sub = ipamRes?.subnets?.find((s) => s.router_address || s.cidr);
      let fcRes: FirstContactPlan;
      try {
        fcRes = await apiJSON<FirstContactPlan>(
          "/api/first-contact/plan",
          "POST",
          sub
            ? {
                role: "router",
                subnet: sub.cidr || undefined,
                address: sub.router_address || undefined,
              }
            : { role: "router" },
          "Could not load prepare steps",
        );
      } catch {
        fcRes = await apiJSON<FirstContactPlan>(
          "/api/first-contact/plan",
          "POST",
          { role: "router" },
          "Could not load prepare steps",
        );
      }
      if (!alive.current) return;
      setIpam(ipamRes);
      setFirstContact(fcRes);
    } catch (e) {
      if (alive.current) setPrepError(e instanceof Error ? e.message : "Could not prepare.");
    } finally {
      if (alive.current) setPrepLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadPrepare();
  }, [loadPrepare]);

  const runProbe = useCallback(async (dev: Device): Promise<{ ok: boolean; reason?: string }> => {
    setProbeBusy(true);
    setProbeError("");
    setNeedsRead(false);
    try {
      const p = await apiJSON<RouterSetupProbe>(
        `/api/devices/${encodeURIComponent(dev.id)}/router-setup-probe`,
        "POST",
        {},
        "Could not probe the router",
      );
      const [s, c] = await Promise.all([
        apiJSON<DeviceSettings>(
          `/api/devices/${encodeURIComponent(dev.id)}/settings`,
          "GET",
          undefined,
          "Could not load device settings",
        ).catch(() => null),
        apiJSON<DeviceCapabilities>(
          `/api/devices/${encodeURIComponent(dev.id)}/capabilities`,
          "GET",
          undefined,
          "Could not load device capabilities",
        ).catch(() => null),
      ]);
      if (!alive.current) return { ok: false };
      setProbe(p);
      setSettings(s);
      setCaps(c);
      setWanType(p.wan_type === "pppoe" || p.wan_type === "static" ? p.wan_type : "dhcp");
      setWanUsername(p.wan_username ?? "");
      setDeviceName(dev.name);
      setAddress(p.suggested_address || p.lan_address || dev.address);
      setLanNetmask(p.suggested_netmask || p.lan_netmask || "255.255.255.0");
      setDhcpStart(p.suggested_dhcp_start || p.dhcp_start || "100");
      setDhcpLimit(p.suggested_dhcp_limit || p.dhcp_limit || "150");
      if (!p.first_contact || p.wan_type === "" || p.blocked.length > 0) {
        return {
          ok: false,
          reason: p.blocked[0] || p.first_contact_detail || "One or more router checks failed.",
        };
      }
      return { ok: true };
    } catch (e) {
      const msg = e instanceof Error ? e.message : "Could not probe the router";
      if (alive.current) {
        setProbeError(msg);
        if (msg.toLowerCase().includes("read this device first")) setNeedsRead(true);
      }
      return { ok: false, reason: msg };
    } finally {
      if (alive.current) setProbeBusy(false);
    }
  }, []);

  const runInternetCheck = useCallback(async () => {
    setWanCheck({ phase: "running", run: null });
    try {
      const started = await apiJSON<TriageRun>(
        "/api/triage/runbooks/internet_down/run",
        "POST",
        {},
        "Could not start internet check",
      );
      if (!alive.current) return;
      setWanCheck(
        started.status === "running"
          ? { phase: "running", run: started }
          : { phase: "done", run: started },
      );
    } catch (e) {
      if (alive.current) {
        setWanCheck({
          phase: "error",
          message: e instanceof Error ? e.message : "Could not check the internet connection",
        });
      }
    }
  }, []);

  // Resume from server-recorded setup_runs on mount/device change so reload keeps step.
  useEffect(() => {
    if (!selectedDevice) return;
    let cancelled = false;
    setDeviceName(selectedDevice.name);
    void (async () => {
      try {
        const runs = await apiJSON<SetupRunRecord[]>(
          `/api/devices/${encodeURIComponent(selectedDevice.id)}/setup-runs`,
          "GET",
          undefined,
          "Could not read setup runs",
        );
        if (cancelled || !alive.current) return;
        const resumed = resumeRouterSetupStep(runs);
        if (resumed.run && resumed.step >= 6) {
          setRun(resumed.run);
          setStep(resumed.step);
          if (resumed.step === 7 && setupFailedAtInternet(resumed.run)) void runInternetCheck();
          return;
        }
      } catch {
        /* ignore and continue normal probe */
      }
      if (!cancelled && alive.current) void runProbe(selectedDevice);
    })();
    return () => {
      cancelled = true;
    };
  }, [selectedDevice?.id, runProbe, runInternetCheck]);

  // Poll setup-runs while applying.
  useEffect(() => {
    if (!selectedDevice || !run || run.status !== "applying") return;
    const timer = window.setInterval(() => {
      void apiJSON<SetupRunRecord[]>(
        `/api/devices/${encodeURIComponent(selectedDevice.id)}/setup-runs`,
        "GET",
        undefined,
        "Could not read setup status",
      )
        .then((runs) => {
          const found = runs.find((x) => x.id === run.id);
          if (found && alive.current) setRun(found);
        })
        .catch(() => undefined);
    }, 2000);
    return () => window.clearInterval(timer);
  }, [selectedDevice?.id, run]);

  // Poll triage run during internet check on Card 7.
  const wanRunId = wanCheck.phase === "running" ? wanCheck.run?.id : undefined;
  useEffect(() => {
    if (!wanRunId) return;
    const timer = window.setInterval(() => {
      void apiJSON<TriageRun>(
        `/api/triage/runs/${encodeURIComponent(wanRunId)}`,
        "GET",
        undefined,
        "Could not read internet check",
      )
        .then((next) => {
          if (!alive.current) return;
          setWanCheck(
            next.status === "running"
              ? { phase: "running", run: next }
              : { phase: "done", run: next },
          );
        })
        .catch((e) => {
          if (alive.current) {
            setWanCheck({
              phase: "error",
              message: e instanceof Error ? e.message : "Could not read internet check",
            });
          }
        });
    }, 700);
    return () => window.clearInterval(timer);
  }, [wanRunId]);

  const hasRadios = deviceHasRadios(settings, caps, selectedDevice);
  const existingSsids = existingRouterSsids(settings);
  const adoptHasWifi = probe?.mode === "adopt" && existingSsids.length > 0;

  async function refreshAndReprobe() {
    if (!selectedDevice) return;
    setProbeBusy(true);
    try {
      await apiJSON(
        `/api/devices/${encodeURIComponent(selectedDevice.id)}/refresh`,
        "POST",
        {},
        "Could not read the device",
      );
      await runProbe(selectedDevice);
      onChanged();
    } catch (e) {
      if (alive.current) setProbeError(e instanceof Error ? e.message : "Could not read device");
      if (alive.current) setProbeBusy(false);
    }
  }

  async function takeBackupNow() {
    if (!selectedDevice) return;
    setBackupBusy(true);
    try {
      await apiJSON<BackupResult>(
        `/api/devices/${encodeURIComponent(selectedDevice.id)}/backups`,
        "POST",
        undefined,
        "Could not back up this router",
      );
      await runProbe(selectedDevice);
      onChanged();
    } catch (e) {
      const msg = e instanceof Error ? e.message : "Backup failed";
      if (alive.current) {
        setProbeError(msg);
        setApplyError(msg);
      }
    } finally {
      if (alive.current) setBackupBusy(false);
    }
  }

  async function previewPlan() {
    if (!selectedDevice) return;
    setPlanBusy(true);
    setPlanError("");
    try {
      const answers = buildRouterPlanAnswers({
        wanType,
        wanUsername,
        address,
        lanNetmask,
        dhcpStart,
        dhcpLimit,
        name: deviceName,
        country,
        ssid,
        hasRadios,
        adoptHasWifi,
        timezone: posixTz,
        zoneName,
        sqmChosen,
      });
      const res = await apiJSON<SetupPlanView>(
        `/api/devices/${encodeURIComponent(selectedDevice.id)}/setup-plan`,
        "POST",
        answers,
        "Could not build the setup preview",
      );
      if (!alive.current) return;
      setPlanView(res);
      setOff({});
      setApplyError("");
      setStep(5);
    } catch (e) {
      if (alive.current) setPlanError(e instanceof Error ? e.message : "Could not build preview");
    } finally {
      if (alive.current) setPlanBusy(false);
    }
  }

  async function startApply() {
    if (!selectedDevice) return;
    const ppPass = wanPassword;
    const wPass = wifiPassphrase;
    setWanPassword("");
    setWifiPassphrase("");
    setApplyBusy(true);
    setApplyError("");
    try {
      const answers = buildRouterPlanAnswers({
        wanType,
        wanUsername,
        address,
        lanNetmask,
        dhcpStart,
        dhcpLimit,
        name: deviceName,
        country,
        ssid,
        hasRadios,
        adoptHasWifi,
        timezone: posixTz,
        zoneName,
        sqmChosen,
      });
      const res = await apiJSON<RouterSetupApplyResponse>(
        `/api/devices/${encodeURIComponent(selectedDevice.id)}/setup-apply`,
        "POST",
        {
          ...answers,
          skip: Object.keys(off).filter((k) => off[k]),
          passphrase: wPass,
          wan_password: ppPass,
          confirm_name: confirmName,
          acknowledge_disruption: ackDisruption,
        },
        "Could not start router setup",
      );
      if (!alive.current) return;
      setDevicePassword(res.device_password ?? "");
      setDevicePwSaved(false);
      setWifiPwOnce(res.passphrase ?? "");
      setWifiPwSaved(false);
      setRun(res.run);
      setStep(6);
      onChanged();
    } catch (e) {
      if (alive.current) setApplyError(e instanceof Error ? e.message : "Could not start setup");
    } finally {
      if (alive.current) setApplyBusy(false);
    }
  }

  async function openRestoreForOldSettings() {
    if (!selectedDevice) return;
    setRestoreLookupBusy(true);
    setRestoreError("");
    try {
      const list = await apiJSON<DeviceBackup[]>(
        `/api/devices/${encodeURIComponent(selectedDevice.id)}/backups`,
        "GET",
        undefined,
        "Could not load backups",
      );
      if (!alive.current) return;
      const target = findRestorableBackup(list, run);
      if (!target) {
        setRestoreError("No restorable backup was found for this device. Check Backups first.");
      } else {
        setRestoreTarget(target);
      }
    } catch (e) {
      if (alive.current) setRestoreError(e instanceof Error ? e.message : "Could not load backups");
    } finally {
      if (alive.current) setRestoreLookupBusy(false);
    }
  }

  const mustSaveSecrets =
    (secretStageActive(run, "Device password", devicePassword) && !devicePwSaved) ||
    (secretStageActive(run, "Wi-Fi networks", wifiPwOnce) && !wifiPwSaved);

  function closeFlow() {
    if (mustSaveSecrets) return;
    setWanPassword("");
    setWifiPassphrase("");
    setDevicePassword("");
    setWifiPwOnce("");
    if (typeof window !== "undefined") {
      const url = new URL(window.location.href);
      url.searchParams.delete("setup-router");
      window.history.replaceState(null, "", url.pathname + url.search + url.hash);
    }
    onClose();
  }

  return (
    <FlowShell
      eyebrow="ROUTER SETUP"
      title="Set up this router"
      subtitle={selectedDevice ? selectedDevice.name : "New OpenWrt router"}
      art={<DeviceArt kind="router" size={72} />}
      steps={ROUTER_SETUP_STEPS}
      step={step}
      dirty={step > 1 && step < 7}
      footer={
        step < 6
          ? "Nothing is written to your router until you confirm the preview."
          : step === 6
            ? "Keep this window open until you have saved any shown-once passwords."
            : "Your router settings are saved. You can review or restore them from Backups anytime."
      }
      onClose={mustSaveSecrets ? undefined : closeFlow}
    >
      {step === 1 && (
        <RouterSetupStep1Prepare
          devices={devices}
          selectedDevice={selectedDevice}
          onSelectDeviceId={(id) => {
            setSelectedId(id);
            setProbe(null);
            setRun(null);
          }}
          ipam={ipam}
          firstContact={firstContact}
          loading={prepLoading}
          error={prepError}
          onReloadPlan={() => void loadPrepare()}
          onCheckFirstContact={async () => {
            const addr = firstContact?.address ?? "192.168.1.1";
            const check = await apiJSON<{ ok: boolean; steps: { ok: boolean; reason?: string }[] }>(
              "/api/first-contact/check",
              "POST",
              { address: addr },
              "Device check failed",
            );
            setFcCheckedOk(check.ok);
            if (!check.ok) {
              throw new Error(check.steps.find((s) => !s.ok)?.reason || "Device did not answer");
            }
          }}
          checkedOk={fcCheckedOk}
          onAddRouter={onNeedAddRouter}
          onContinue={() => {
            setStep(2);
            if (selectedDevice && !probe) void runProbe(selectedDevice);
          }}
          onCancel={closeFlow}
        />
      )}
      {step === 2 && selectedDevice && (
        <RouterSetupStep2Probe
          device={selectedDevice}
          probe={probe}
          settings={settings}
          busy={probeBusy}
          error={probeError}
          needsRead={needsRead}
          onReadDevice={refreshAndReprobe}
          onBackupNow={takeBackupNow}
          backupBusy={backupBusy}
          onReprobe={async () => {
            // Read the device live first: the probe only uses what is stored.
            await apiJSON(
              `/api/devices/${encodeURIComponent(selectedDevice.id)}/refresh`,
              "POST",
              {},
              "Could not read the device",
            );
            const res = await runProbe(selectedDevice);
            onChanged();
            if (!res.ok) throw new Error(res.reason || "Router checks failed");
          }}
          onBack={() => setStep(1)}
          onNext={() => setStep(3)}
        />
      )}
      {step === 3 && (
        <RouterSetupStep3Internet
          detectedWan={probe?.wan_type ?? ""}
          wanType={wanType}
          onWanTypeChange={setWanType}
          wanUsername={wanUsername}
          onWanUsernameChange={setWanUsername}
          wanPassword={wanPassword}
          onWanPasswordChange={setWanPassword}
          hasStoredSecretWarning={wanType === "pppoe" && step === 3 && Boolean(run)}
          onBack={() => setStep(2)}
          onNext={() => setStep(4)}
        />
      )}
      {step === 4 && (
        <RouterSetupStep4Network
          simple={simple}
          hasRadios={hasRadios}
          adoptHasWifi={adoptHasWifi}
          existingSsids={existingSsids}
          deviceName={deviceName}
          onDeviceNameChange={setDeviceName}
          address={address}
          onAddressChange={setAddress}
          lanNetmask={lanNetmask}
          onLanNetmaskChange={setLanNetmask}
          dhcpStart={dhcpStart}
          onDhcpStartChange={setDhcpStart}
          dhcpLimit={dhcpLimit}
          onDhcpLimitChange={setDhcpLimit}
          zoneName={zoneName}
          onTimezonePick={(z, p) => {
            setZoneName(z);
            setPosixTz(p);
          }}
          country={country}
          onCountryChange={setCountry}
          ssid={ssid}
          onSsidChange={setSsid}
          wifiPassphrase={wifiPassphrase}
          onWifiPassphraseChange={setWifiPassphrase}
          sqmChosen={sqmChosen}
          onSqmChosenChange={setSqmChosen}
          busy={planBusy}
          error={planError}
          onBack={() => setStep(3)}
          onPreview={() => void previewPlan()}
        />
      )}
      {step === 5 && selectedDevice && (
        <RouterSetupStep5Preview
          device={selectedDevice}
          simple={simple}
          probe={probe}
          view={planView}
          off={off}
          onToggleItem={(key, include) => setOff((prev) => ({ ...prev, [key]: !include }))}
          ackDisruption={ackDisruption}
          onAckDisruptionChange={setAckDisruption}
          confirmName={confirmName}
          onConfirmNameChange={setConfirmName}
          backupBusy={backupBusy}
          onBackupNow={takeBackupNow}
          applyBusy={applyBusy}
          applyError={applyError}
          onBack={() => setStep(4)}
          onApply={() => void startApply()}
        />
      )}
      {step === 6 && (
        <RouterSetupStep6Apply
          run={run}
          devicePassword={devicePassword}
          devicePwSaved={devicePwSaved}
          onDevicePwSaved={setDevicePwSaved}
          wifiPassphraseOnce={wifiPwOnce}
          wifiPwSaved={wifiPwSaved}
          onWifiPwSaved={setWifiPwSaved}
          onContinue={() => {
            setStep(7);
            if (setupFailedAtInternet(run)) void runInternetCheck();
          }}
        />
      )}
      {step === 7 && selectedDevice && (
        <RouterSetupStep7Result
          device={selectedDevice}
          run={run}
          wanCheck={wanCheck}
          restoreLookupBusy={restoreLookupBusy}
          restoreError={restoreError}
          restoreTarget={restoreTarget}
          restoreStartedMsg={restoreStartedMsg}
          onClearRestoreTarget={() => setRestoreTarget(null)}
          onRestoreStarted={(msg) => {
            setRestoreTarget(null);
            setRestoreStartedMsg(msg);
            onChanged();
          }}
          onCheckInternet={() => void runInternetCheck()}
          onCheckLogin={() => setStep(3)}
          onStartRestore={() => void openRestoreForOldSettings()}
          onStartOver={() => {
            setRun(null);
            setPlanView(null);
            setConfirmName("");
            setAckDisruption(false);
            setStep(1);
          }}
          onDone={closeFlow}
        />
      )}
    </FlowShell>
  );
}
