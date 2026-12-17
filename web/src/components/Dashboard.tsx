import { useEffect, useState } from "react";
import { navigate } from "../nav";
import type { Device, Role } from "../types";
import AppShell from "../dashboard/AppShell";
import PageRouter from "../dashboard/PageRouter";
import { useDevices } from "../dashboard/useDevices";
import { useAttention } from "./attention/useAttention";
import { useAudit } from "../dashboard/useAudit";
import { useMonitoring } from "../dashboard/useMonitoring";
import { useHealthCheck } from "../dashboard/useHealthCheck";
import { useEnrollment } from "../dashboard/useEnrollment";
import { useAddDevice } from "../dashboard/useAddDevice";
import { useRemoveDevice } from "../dashboard/useRemoveDevice";
import HealthModal from "./HealthModal";
import HostKeyModal from "./HostKeyModal";
import EnrollModal from "./EnrollModal";
import AddApWizard from "./AddApWizard";
import RadiusSetupSteps, { wideModal } from "./RadiusSetupSteps";
import AddDeviceModal from "./AddDeviceModal";
import PrepareDevice from "./PrepareDevice";
import ConfigDriftModal from "./ConfigDriftModal";
import PasswordModal from "./PasswordModal";
import { ApiTokensModal, TwoStepModal } from "./AccountSecurity";
import AdminPasswordPrompt from "./AdminPasswordPrompt";
import { Button, Callout, Modal, useAutoClear, useDialog } from "./ui";
import { UIPrefsProvider, useUIPrefs } from "../useUIPrefs";
import ReloadOnStateChange from "./ReloadOnStateChange";
import RouterSetupFlow from "./setup/RouterSetupFlow";
import { useRouterSetupUnlocked } from "./setup/routerSetupGate";

// Owns the app-wide state (devices, audit, checks, notice and the device dialogs) and hands it to
// AppShell (chrome) and PageRouter (the current page).
export default function Dashboard({
  username,
  role,
  onLogout,
}: {
  username: string;
  role: Role;
  onLogout: () => void;
}) {
  const [query, setQuery] = useState(""),
    [notice, setNotice] = useState(""),
    [showWizard, setShowWizard] = useState(false),
    [wizardDevice, setWizardDevice] = useState<Device | null>(null),
    [wizardRole, setWizardRole] = useState<"access_point" | "router">("access_point"),
    [wizardAddress, setWizardAddress] = useState(""),
    [configDevice, setConfigDevice] = useState<Device | null>(null),
    [changingPassword, setChangingPassword] = useState(false),
    [twoStepOpen, setTwoStepOpen] = useState(false),
    [tokensOpen, setTokensOpen] = useState(false),
    [routerSetupOpen, setRouterSetupOpen] = useState(false),
    [routerSetupDevice, setRouterSetupDevice] = useState<Device | null>(null),
    [wizardFromRouterSetup, setWizardFromRouterSetup] = useState(false);
  const routerSetupUnlocked = useRouterSetupUnlocked(role);
  const uiPrefs = useUIPrefs();
  useAutoClear(Boolean(notice), () => setNotice(""), 9000);
  // A failed Simple/Expert save used to surface on the Settings page's toggle; the toggle is
  // gone (the top bar owns the switch), so the save error rides the app-wide notice line.
  // The switch itself still snaps back to the saved value.
  useEffect(() => {
    if (uiPrefs.error) setNotice(uiPrefs.error);
  }, [uiPrefs.error]);
  const { devices, setDevices, loading, error, load, setWifiAbsent } = useDevices(setNotice);
  const { audit, auditLoading, auditError, loadAudit } = useAudit();
  const {
    monitoring,
    setMonitoring,
    monitorError,
    monitorHistory,
    savedSettings,
    setSavedSettings,
    loadMonitoring,
  } = useMonitoring();
  const shared = { setDevices, loadAudit, setNotice };
  const attention = useAttention();
  const health = useHealthCheck({ ...shared, load });
  const enrollment = useEnrollment(shared);
  const addDevice = useAddDevice(shared);
  const removal = useRemoveDevice(shared);
  const clearSetupRouterParam = () => {
    if (typeof window === "undefined") return;
    const u = new URL(window.location.href);
    if (!u.searchParams.has("setup-router")) return;
    u.searchParams.delete("setup-router");
    window.history.replaceState(null, "", u.pathname + u.search + u.hash);
  };
  useEffect(() => {
    void loadAudit();
    void loadMonitoring();
  }, []);
  useEffect(() => {
    if (loading || role !== "admin" || !routerSetupUnlocked || typeof window === "undefined")
      return;
    const u = new URL(window.location.href);
    const param = u.searchParams.get("setup-router");
    if (!param) return;
    if (param === "new") {
      clearSetupRouterParam();
      setRouterSetupDevice(null);
      setRouterSetupOpen(true);
      return;
    }
    const target = devices.find((d) => d.id === param && d.role === "router");
    clearSetupRouterParam();
    if (target) {
      setRouterSetupDevice(target);
      setRouterSetupOpen(true);
    }
  }, [loading, role, routerSetupUnlocked, devices]);
  const filtered = devices.filter((d) =>
    [d.name, d.address, d.model, d.firmware].join(" ").toLowerCase().includes(query.toLowerCase()),
  );
  // The bell shows the same number as the Needs you card on Home: the server's attention feed.
  // The sidebar reuses it: Devices counts devices with attention items, Updates counts firmware ones ready.
  const attentionItems =
    attention.state.phase === "ready"
      ? attention.state.data.items.filter((i) => i.source !== "setup")
      : [];
  const needsYou = attentionItems.length;
  // The Devices badge counts devices, not items: one device can raise several items.
  // Some items name a device without its id (advisor items), so a name resolves to a known id first.
  const idByName = new Map(devices.map((d) => [d.name, d.id]));
  const devicesNeedYou = new Set(
    attentionItems.flatMap((i) =>
      (i.devices ?? []).map((d) => d.id ?? idByName.get(d.name) ?? "name:" + d.name),
    ),
  ).size;
  const updatesReady = attentionItems.filter((i) => i.source === "firmware").length;
  const openWizard = (
    d: Device | null,
    defaultRole: "access_point" | "router" = "access_point",
    defaultAddress = "",
  ) => {
    setWizardDevice(d);
    setWizardRole(defaultRole);
    setWizardAddress(defaultAddress);
    setShowWizard(true);
  };
  const reviewChanges = (d: Device) => {
    setNotice("");
    setConfigDevice(d);
  };
  const { healthDevice, healthResult, healthDetails, healthBusy, runHealthCheck } = health;
  const { enrollingDevice, openEnrollment } = enrollment;
  const { radiusShown, setRadiusShown, showAdd, setShowAdd } = addDevice;
  const radiusDialogRef = useDialog<HTMLDivElement>(
    () => setRadiusShown(null),
    Boolean(radiusShown),
  );
  const [showPrepare, setShowPrepare] = useState(false);
  const { backupAsk, setBackupAsk, remove } = removal;
  return (
    <UIPrefsProvider value={uiPrefs}>
      <ReloadOnStateChange
        onChange={() => {
          void load(true);
          void loadMonitoring();
          void attention.reload();
        }}
      />
      <AppShell
        username={username}
        role={role}
        devices={devices}
        needsYou={needsYou}
        devicesNeedYou={devicesNeedYou}
        updatesReady={updatesReady}
        simple={uiPrefs.simple}
        onSimpleChange={(next) => void uiPrefs.setSimple(next)}
        simpleBusy={uiPrefs.busy}
        onLogout={onLogout}
        onChangePassword={() => setChangingPassword(true)}
        onTwoStep={() => setTwoStepOpen(true)}
        onApiTokens={() => setTokensOpen(true)}
        onAddDevice={() => openWizard(null)}
        onAddRouter={() => openWizard(null, "router")}
        overlays={
          <>
            {healthDevice && (
              <HealthModal
                healthDevice={healthDevice}
                healthResult={healthResult}
                healthBusy={healthBusy}
                net={health.netResult}
                netBusy={health.netBusy}
                netFailed={health.netFailed}
                simple={uiPrefs.simple}
                onClose={() => {
                  health.setHealthDevice(null);
                  health.setHealthResult(null);
                }}
                onRunAgain={() => void runHealthCheck(healthDevice)}
              />
            )}
            {health.hostKeyDevice && (
              <HostKeyModal
                device={health.hostKeyDevice}
                onClose={() => health.setHostKeyDevice(null)}
                onAccepted={() => {
                  const d = health.hostKeyDevice;
                  health.setHostKeyDevice(null);
                  if (d) void runHealthCheck(d);
                }}
                onReconnect={() => {
                  const d = health.hostKeyDevice;
                  health.setHostKeyDevice(null);
                  if (d) openEnrollment(d);
                }}
              />
            )}
            {enrollingDevice && (
              <EnrollModal
                enrollingDevice={enrollingDevice}
                enrollForm={enrollment.enrollForm}
                setEnrollForm={enrollment.setEnrollForm}
                enrollError={enrollment.enrollError}
                enrollSaving={enrollment.enrollSaving}
                enroll={enrollment.enroll}
                closeEnrollment={enrollment.closeEnrollment}
              />
            )}
            {configDevice && (
              <ConfigDriftModal
                device={configDevice}
                onClose={() => setConfigDevice(null)}
                onChanged={() => {
                  void load(true);
                  void loadAudit();
                }}
              />
            )}
            {backupAsk && (
              <Modal
                title="Delete backups too?"
                subtitle={backupAsk.d.name}
                onClose={() => setBackupAsk(null)}
              >
                <p>{backupAsk.msg}.</p>
                {backupAsk.error && <Callout tone="error">{backupAsk.error}</Callout>}
                <div className="tools">
                  <Button variant="danger" onClick={() => void remove(backupAsk.d, true)}>
                    Delete device and backups
                  </Button>
                  <Button variant="ghost" onClick={() => setBackupAsk(null)}>
                    Cancel
                  </Button>
                </div>
              </Modal>
            )}
            <AdminPasswordPrompt />
            {twoStepOpen && (
              <TwoStepModal
                onClose={() => setTwoStepOpen(false)}
                onDone={(text) => {
                  setTwoStepOpen(false);
                  setNotice(text);
                }}
              />
            )}
            {tokensOpen && <ApiTokensModal onClose={() => setTokensOpen(false)} />}
            {changingPassword && (
              <PasswordModal
                target={null}
                onClose={() => setChangingPassword(false)}
                onDone={(text) => {
                  setChangingPassword(false);
                  setNotice(text);
                  if (role === "admin") void loadAudit();
                }}
              />
            )}
            {showWizard && (
              <AddApWizard
                existing={wizardDevice}
                defaultRole={wizardRole}
                defaultAddress={wizardAddress}
                devices={devices}
                onPrepareAp={() => {
                  setShowWizard(false);
                  setShowPrepare(true);
                }}
                role={role}
                simple={uiPrefs.simple}
                onClose={() => {
                  setShowWizard(false);
                  setWizardFromRouterSetup(false);
                }}
                onAdvanced={() => {
                  setShowWizard(false);
                  if (wizardDevice) openEnrollment(wizardDevice);
                  else setShowAdd(true);
                }}
                onAdded={(d) => {
                  setShowWizard(false);
                  setDevices((prev) =>
                    prev.some((x) => x.id === d.id)
                      ? prev.map((x) => (x.id === d.id ? d : x))
                      : [d, ...prev],
                  );
                  void loadAudit();
                  void runHealthCheck(d);
                  if (wizardFromRouterSetup && d.role === "router" && routerSetupUnlocked) {
                    setWizardFromRouterSetup(false);
                    setRouterSetupDevice(d);
                    setRouterSetupOpen(true);
                  }
                  setNotice(
                    (wizardDevice ? "Set up " : "Added ") +
                      d.name +
                      ". Key installed and connection verified.",
                  );
                }}
              />
            )}
            {radiusShown && (
              <div
                className="overlay"
                onMouseDown={(e) => {
                  if (e.target === e.currentTarget) setRadiusShown(null);
                }}
              >
                <div
                  ref={radiusDialogRef}
                  className="modal"
                  style={wideModal}
                  role="dialog"
                  aria-modal="true"
                  aria-label={`RADIUS secret for ${radiusShown.device.name}`}
                  tabIndex={-1}
                >
                  <div className="modal-head">
                    <div>
                      <div className="eyebrow">WI-FI</div>
                      <h2>RADIUS secret for {radiusShown.device.name}</h2>
                      <p>Set up RADIUS on the device with the steps below.</p>
                    </div>
                  </div>
                  <RadiusSetupSteps
                    deviceName={radiusShown.device.name}
                    deviceAddress={radiusShown.device.address}
                    secret={radiusShown.secret}
                  />
                  <div className="modal-actions">
                    <Button variant="primary" onClick={() => setRadiusShown(null)}>
                      I have saved it
                    </Button>
                  </div>
                </div>
              </div>
            )}
            {showPrepare && (
              <PrepareDevice
                onClose={() => setShowPrepare(false)}
                onAdopted={(d) => {
                  setShowPrepare(false);
                  setDevices((prev) =>
                    prev.some((x) => x.id === d.id)
                      ? prev.map((x) => (x.id === d.id ? d : x))
                      : [d, ...prev],
                  );
                  void loadAudit();
                  void runHealthCheck(d);
                  navigate("/devices/" + d.id);
                  setNotice(
                    "Added " + d.name + ". Key installed and ready for access point setup.",
                  );
                }}
                onReady={(address, role) => {
                  setShowPrepare(false);
                  addDevice.setForm({ ...addDevice.form, address, role });
                  setShowAdd(true);
                }}
              />
            )}
            {showAdd && (
              <AddDeviceModal
                form={addDevice.form}
                setForm={addDevice.setForm}
                saving={addDevice.saving}
                error={addDevice.addError}
                add={addDevice.add}
                onClose={() => setShowAdd(false)}
              />
            )}
            {role === "admin" && routerSetupUnlocked && routerSetupOpen && (
              <RouterSetupFlow
                devices={devices}
                initialDevice={routerSetupDevice}
                simple={uiPrefs.simple}
                onClose={() => {
                  clearSetupRouterParam();
                  setRouterSetupOpen(false);
                }}
                onNeedAddRouter={(addr) => {
                  setRouterSetupOpen(false);
                  setWizardFromRouterSetup(true);
                  openWizard(null, "router", addr);
                }}
                onChanged={() => {
                  void load(true);
                  void loadAudit();
                }}
              />
            )}
          </>
        }
      >
        <PageRouter
          username={username}
          role={role}
          simple={uiPrefs.simple}
          onSimpleChange={(next) => void uiPrefs.setSimple(next)}
          devices={devices}
          filtered={filtered}
          loading={loading}
          error={error}
          query={query}
          onQuery={setQuery}
          notice={notice}
          onDismissNotice={() => setNotice("")}
          onRetryLoad={() => void load()}
          onRefreshDevices={() => {
            setNotice("");
            return load();
          }}
          onAdd={() => openWizard(null)}
          onAddRouter={(address) => openWizard(null, "router", address ?? "")}
          onPrepare={() => setShowPrepare(true)}
          onEnroll={(d) => {
            if (d.has_key) {
              openEnrollment(d);
              return;
            }
            setNotice("");
            openWizard(d);
          }}
          onHealthCheck={(d) => void runHealthCheck(d)}
          onRemove={(d) => void remove(d)}
          attention={attention}
          onReviewChanges={reviewChanges}
          onSetWifiAbsent={(d, a) => void setWifiAbsent(d, a)}
          healthBusy={healthBusy}
          healthDetails={healthDetails}
          savedSettings={savedSettings}
          onSettingsSaved={(s) => {
            setSavedSettings(s);
            setMonitoring(Boolean(s.enabled));
            void loadMonitoring();
            void loadAudit();
          }}
          monitoring={monitoring}
          monitorError={monitorError}
          monitorHistory={monitorHistory}
          onReloadMonitoring={() => void loadMonitoring()}
          audit={audit}
          auditLoading={auditLoading}
          auditError={auditError}
          routerSetupUnlocked={routerSetupUnlocked}
          onSetupRouter={(d) => {
            setRouterSetupDevice(d);
            setRouterSetupOpen(true);
          }}
          onChanged={() => void loadAudit()}
        />
      </AppShell>
    </UIPrefsProvider>
  );
}
