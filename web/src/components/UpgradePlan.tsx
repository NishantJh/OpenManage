import { useEffect, useRef, useState } from "react";
import { CloudDownload, Package } from "lucide-react";
import { apiJSON } from "../api";
import UpgradeJob from "./UpgradeJob";
import { LongJobProgress } from "./LongJob";
import type {
  FirmwareInventory,
  FirmwarePlan,
  FirmwareRelease,
  FirmwareSettings,
  Role,
} from "../types";
import {
  Button,
  Callout,
  FeatureOff,
  Card,
  Chevron,
  Disclosure,
  Field,
  Select,
  TextInput,
  Loading,
} from "./ui";
import { releaseChoices, releaseWarning } from "./releaseChoices";

function Names({
  title,
  items,
  empty,
  note,
}: {
  title: string;
  items: string[];
  empty: string;
  note?: string;
}) {
  return (
    <div className="table-card firmware-list">
      <div className="table-meta">
        <span>
          ● &nbsp; {title} &nbsp; <b>{items.length}</b>
        </span>
        {note && <span>{note}</span>}
      </div>
      <div className="firmware-items">
        {items.length ? (
          items.map((i) => <code key={i}>{i}</code>)
        ) : (
          <p className="empty-line">{empty}</p>
        )}
      </div>
    </div>
  );
}

// Picks the newest final release, or the installed one when nothing newer exists.
function defaultRelease(releases: FirmwareRelease[], current: string) {
  return releases.find((r) => !r.snapshot && !r.release_candidate)?.version ?? current;
}

// What upgrading one device to a chosen release would request. Read-only: it reads
// release metadata from the build server and changes nothing on the device.
export default function UpgradePlan({
  deviceId,
  deviceName,
  deviceRole,
  inventory,
  role,
  settings,
  onSettings,
  onStep,
}: {
  deviceId: string;
  deviceName: string;
  deviceRole?: string;
  inventory: FirmwareInventory;
  role: Role;
  settings: FirmwareSettings | null;
  onSettings: (s: FirmwareSettings) => void;
  // Reports 1 (choose) while no plan exists; once a plan exists UpgradeJob reports 2 to 4.
  onStep?: (step: number) => void;
}) {
  const [releases, setReleases] = useState<FirmwareRelease[]>([]),
    [version, setVersion] = useState(""),
    [plan, setPlan] = useState<FirmwarePlan | null>(null),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  useEffect(() => {
    if (!plan) onStep?.(1);
  }, [plan, onStep]);
  const current = inventory.manifest.release,
    canPlan = role === "admin" || role === "operator",
    enabled = Boolean(settings?.build_server_enabled),
    key = useRef("");
  const [url, setUrl] = useState(settings?.build_server_url ?? "");
  useEffect(() => {
    setUrl(settings?.build_server_url ?? "");
  }, [settings?.build_server_url]);
  useEffect(() => {
    if (!enabled || !canPlan) return;
    setError("");
    apiJSON<{ releases: FirmwareRelease[] }>(
      "/api/firmware/releases",
      "GET",
      undefined,
      "Could not list releases",
    )
      .then((d) => {
        setReleases(d.releases);
        setVersion((v) =>
          v && d.releases.some((r) => r.version === v) ? v : defaultRelease(d.releases, current),
        );
      })
      .catch((e) => {
        setReleases([]);
        setVersion("");
        setPlan(null);
        setError(e instanceof Error ? e.message : "Could not list releases");
      });
  }, [enabled, canPlan, deviceId, settings?.build_server_url]);
  useEffect(() => {
    if (!version || !enabled || !canPlan) return;
    const k = deviceId + "|" + version + "|" + inventory.id + "|" + settings?.build_server_url;
    key.current = k;
    setBusy(true);
    setError("");
    setPlan(null);
    apiJSON<{ plan: FirmwarePlan }>(
      "/api/devices/" + deviceId + "/firmware-plan?version=" + encodeURIComponent(version),
      "GET",
      undefined,
      "Could not prepare the upgrade plan",
    )
      .then((d) => {
        if (key.current === k) setPlan(d.plan);
      })
      .catch((e) => {
        if (key.current === k)
          setError(e instanceof Error ? e.message : "Could not prepare the upgrade plan");
      })
      .finally(() => {
        if (key.current === k) setBusy(false);
      });
  }, [version, deviceId, inventory.id, enabled, settings?.build_server_url]);
  async function turnOn() {
    setBusy(true);
    setError("");
    try {
      onSettings(
        await apiJSON<FirmwareSettings>(
          "/api/firmware/settings",
          "PUT",
          { build_server_enabled: true, build_server_url: settings?.build_server_url },
          "Could not turn on the build server",
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not turn on the build server");
    } finally {
      setBusy(false);
    }
  }
  async function turnOff() {
    setBusy(true);
    setError("");
    try {
      onSettings(
        await apiJSON<FirmwareSettings>(
          "/api/firmware/settings",
          "PUT",
          { build_server_enabled: false, build_server_url: settings?.build_server_url },
          "Could not turn off the build server",
        ),
      );
      setPlan(null);
      setReleases([]);
      setVersion("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not turn off the build server");
    } finally {
      setBusy(false);
    }
  }
  async function saveURL() {
    setBusy(true);
    setError("");
    try {
      onSettings(
        await apiJSON<FirmwareSettings>(
          "/api/firmware/settings",
          "PUT",
          { build_server_enabled: enabled, build_server_url: url.trim() },
          "Could not save the build server address",
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save the build server address");
    } finally {
      setBusy(false);
    }
  }
  const host = (() => {
    try {
      return new URL(settings?.build_server_url ?? "").host;
    } catch {
      return "the build server";
    }
  })();
  const addressForm = (
    <div className="ui-stack">
      <Field
        label="Build server address"
        help="https, or http to a private address. Leave empty for the official server."
      >
        <TextInput value={url} onChange={setUrl} ariaLabel="Build server address" />
      </Field>
      <Button
        variant="secondary"
        onClick={() => saveURL()}
        disabled={busy || url.trim() === (settings?.build_server_url ?? "")}
      >
        Save address
      </Button>
    </div>
  );
  return (
    <div className="upgrade-plan">
      <Card
        icon={<CloudDownload size={16} aria-hidden="true" />}
        tone="orange"
        title="Choose an update"
        subtitle="Pick a release to see what an update keeps, renames or leaves out. Nothing is built or installed yet."
        action={
          enabled && canPlan && releases.length > 0 ? (
            <div className="tools">
              <Select
                ariaLabel="Release"
                value={version}
                onChange={setVersion}
                options={releaseChoices(releases, current)}
              />
            </div>
          ) : undefined
        }
      >
        {!enabled ? (
          <FeatureOff
            title="Build server is off"
            does={
              <>
                Lists releases and builds update images. It sends this device&apos;s model and
                current release to <b>{host}</b>; nothing else leaves your network. Without it,
                Updates still shows each device&apos;s version and saved package list.
              </>
            }
            needs={
              role === "admin" ? "Needs internet access." : "Ask an administrator to turn it on."
            }
            turnOn={role === "admin" && { busy, onClick: () => void turnOn() }}
          >
            {role === "admin" && addressForm}
            {error && <Callout tone="error">{error}</Callout>}
          </FeatureOff>
        ) : !canPlan ? (
          <p className="empty-line">Operators and administrators can view upgrade plans.</p>
        ) : (
          <div className="ui-stack">
            {error ? (
              <Callout tone="error" className="backup-message">
                {error}
              </Callout>
            ) : /^http:/i.test(settings?.build_server_url ?? "") ? (
              <Callout tone="warn" className="plan-warnings">
                This build server uses plain http. Anyone on your network could swap the firmware
                image it sends. Use https unless it is your own server on a trusted network.
              </Callout>
            ) : null}
            {releaseWarning(releases, version, current) && (
              <Callout tone="warn" className="plan-warnings">
                {releaseWarning(releases, version, current)}
              </Callout>
            )}
            {enabled && canPlan && releases.length > 0 && !plan && !busy && (
              <p className="empty-line">
                Choose a release above to see what the update keeps, renames or leaves out.
              </p>
            )}
            {busy && !plan && (
              <p className="empty-line">
                <Loading label="Asking the build server…" />
              </p>
            )}
            {plan && (
              <>
                <div className="firmware-facts table-card">
                  <div>
                    <small>UPGRADE</small>
                    <b>
                      {current} → {plan.version}
                    </b>
                    <span>{plan.version_code || "revision not reported"}</span>
                  </div>
                  <div>
                    <small>IMAGE PROFILE</small>
                    <b>{plan.profile || "—"}</b>
                    <span>{plan.profile_title || "no matching image"}</span>
                  </div>
                  <div>
                    <small>PACKAGE MANAGER</small>
                    <b>{plan.package_manager}</b>
                    <span>{plan.kernel ? "kernel " + plan.kernel : ""}</span>
                  </div>
                </div>
                {plan.blockers.map((b) => (
                  <Callout key={b} tone="error" className="backup-message">
                    {b}
                  </Callout>
                ))}
                {plan.warnings.length > 0 && (
                  <Callout tone="warn" className="plan-warnings">
                    <ul>
                      {plan.warnings.map((w) => (
                        <li key={w}>{w}</li>
                      ))}
                    </ul>
                  </Callout>
                )}
                {plan.blockers.length === 0 && (
                  <details className="table-card plan-details">
                    <summary className="table-meta">
                      <span className="plan-details-title">
                        <Package size={15} /> Package details
                      </span>
                      <span className="plan-details-hint">
                        <span className="plan-details-copy">What is kept, renamed or left out</span>
                        <Chevron />
                      </span>
                    </summary>
                    <div className="firmware-grid">
                      <Names
                        title="Your packages in the new image"
                        items={plan.packages.filter((p) => !p.startsWith("-"))}
                        empty="None besides the release's defaults."
                        note="on top of the defaults"
                      />
                      <Names
                        title="Not in the official feeds"
                        items={plan.unavailable}
                        empty="None. Every package you added is available."
                        note="install again afterwards"
                      />
                      <Names
                        title="Defaults left out"
                        items={plan.removed_defaults}
                        empty="None."
                        note="you removed these"
                      />
                      {plan.renamed.length > 0 && (
                        <Names
                          title="Renamed in this release"
                          items={plan.renamed.map((r) => r.from + " → " + r.to)}
                          empty=""
                        />
                      )}
                      {plan.dropped.length > 0 && (
                        <Names title="Dropped in this release" items={plan.dropped} empty="" />
                      )}
                      {(plan.not_included ?? []).length > 0 && (
                        <Names
                          title="Installed but not in the new image"
                          items={plan.not_included ?? []}
                          empty=""
                          note="the build leaves these out"
                        />
                      )}
                    </div>
                  </details>
                )}
              </>
            )}
          </div>
        )}
        {enabled && role === "admin" && (
          <Disclosure title={"Build server: " + host} className="build-server-settings">
            <div className="ui-stack">
              {addressForm}
              <p>Turning it off stops release lists and new images. Nothing on a device changes.</p>
              <Button variant="secondary" onClick={() => turnOff()} disabled={busy}>
                Turn off the build server
              </Button>
            </div>
          </Disclosure>
        )}
      </Card>
      {!(enabled && canPlan && plan && plan.blockers.length === 0) && (
        // A running update stays visible without a plan, for example while the internet is
        // down because the router is restarting.
        <>
          <LongJobProgress kind="firmware_prepare" target={deviceId} liveOnly />
          <LongJobProgress kind="firmware_flash" target={deviceId} liveOnly />
        </>
      )}
      {enabled && canPlan && plan && plan.blockers.length === 0 && (
        <UpgradeJob
          deviceId={deviceId}
          deviceName={deviceName}
          deviceRole={deviceRole}
          version={plan.version}
          role={role}
          plan={plan}
          onStep={onStep}
        />
      )}
    </div>
  );
}
