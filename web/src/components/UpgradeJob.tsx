import { askAdminPassword } from "./AdminPasswordPrompt";
import { startPoll } from "../useApi";
import {
  Button,
  Callout,
  Card,
  Checkbox,
  TextInput,
  installStatusLabel,
  shortTime,
  upgradeStatusLabel,
} from "./ui";
import { useEffect, useRef, useState } from "react";
import { AlertTriangle, Check, Download, Rocket, ListChecks } from "lucide-react";
import { apiJSON } from "../api";
import { sentence } from "./mesh/wifiSwapJob";
import type { FirmwarePlan, FirmwareUpgrade, Role } from "../types";

const open = (s: string) =>
  s === "preparing" || s === "ready" || s === "flashing" || s === "verifying";
const mib = (b: number) => (b / 1024 / 1024).toFixed(1) + " MiB";

// Which of the plain steps the device is at: 2 get ready, 3 update, 4 finished.
function stepAt(status: string | null, sameVersion: boolean) {
  const live = status === "ready" || status === "flashing" || status === "verifying",
    fresh = status === null || status === "stopped" || status === "preparing" || !sameVersion;
  return fresh && !live ? 2 : live ? 3 : status === "done" ? 4 : 3;
}

// Where this device is in the three plain steps: choose, get ready, update.
function Steps({ status, sameVersion }: { status: string | null; sameVersion: boolean }) {
  // Only a clean "done" counts as finished. Anything unclear stays on the current step.
  const fresh = status === null || status === "stopped" || status === "preparing" || !sameVersion;
  const at = stepAt(status, sameVersion),
    warn = !fresh && (status === "needs_attention" || status === "done_with_warnings");
  const items = [
    { n: 1, t: "Choose", d: "Pick the release above", i: <ListChecks size={16} /> },
    { n: 2, t: "Get ready", d: "Build, back up, copy to the device", i: <Download size={16} /> },
    {
      n: 3,
      t: "Update",
      d: warn ? "Needs a look: see the result below" : "Install and restart the device",
      i: warn ? <AlertTriangle size={16} /> : <Rocket size={16} />,
    },
  ];
  return (
    <ol className="update-steps" aria-label="Update steps">
      {items.map((x) => {
        const state = x.n < at ? "done" : x.n === at ? "current" : "todo";
        return (
          <li
            key={x.n}
            className={"update-step " + state + (warn && x.n === 3 ? " warn" : "")}
            aria-current={state === "current" ? "step" : undefined}
          >
            <span className="update-step-icon">{state === "done" ? <Check size={16} /> : x.i}</span>
            <span>
              <b>
                {x.n}. {x.t}
              </b>
              <small>{x.d}</small>
            </span>
          </li>
        );
      })}
    </ol>
  );
}

// Prepares, flashes and verifies one firmware upgrade. Preparing changes nothing on the
// device beyond one staged file; the flash only starts when an administrator types the
// device's name on a ready job.
export default function UpgradeJob({
  deviceId,
  deviceName,
  version,
  role,
  plan,
  deviceRole,
  campaignMode = false,
  campaignActive = true,
  upgradeId,
  onStep,
}: {
  deviceId: string;
  deviceName: string;
  version: string;
  role: Role;
  plan: FirmwarePlan;
  deviceRole?: string;
  campaignMode?: boolean;
  campaignActive?: boolean;
  upgradeId?: number;
  // When set, the page shows the steps itself (FlowShell) and this card does not repeat them.
  onStep?: (step: number) => void;
}) {
  const [jobs, setJobs] = useState<FirmwareUpgrade[]>([]),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [typed, setTyped] = useState(""),
    [seen, setSeen] = useState<string[]>([]);
  const canPrepare = campaignMode ? role === "admin" : role === "admin" || role === "operator",
    canFlash = role === "admin" && (!campaignMode || campaignActive),
    canAcknowledge = campaignMode ? role === "admin" : canPrepare,
    current = useRef(deviceId),
    job = (upgradeId !== undefined ? jobs.find((j) => j.id === upgradeId) : jobs[0]) ?? null,
    active = job !== null && open(job.status);
  const jobStatus = job ? job.status : null,
    jobSame = !job || job.version === version;
  useEffect(() => {
    if (!campaignMode) onStep?.(stepAt(jobStatus, jobSame));
  }, [jobStatus, jobSame, campaignMode, onStep]);
  async function load() {
    const id = deviceId;
    try {
      const d = await apiJSON<FirmwareUpgrade[]>(
        "/api/devices/" + id + "/firmware-upgrades",
        "GET",
        undefined,
        "Could not load the upgrade",
      );
      if (current.current === id) setJobs(d);
    } catch (e) {
      if (current.current === id)
        setError(e instanceof Error ? e.message : "Could not load the upgrade");
    }
  }
  useEffect(() => {
    current.current = deviceId;
    setJobs([]);
    setError("");
    setTyped("");
    setSeen([]);
    void load();
  }, [deviceId, upgradeId]);
  useEffect(() => {
    if (!active) return;
    return startPoll(() => void load(), 3000);
  }, [active, deviceId]);
  useEffect(() => {
    setTyped("");
    setSeen([]);
  }, [job?.id]);
  async function call(path: string, body?: unknown, fail = "Request failed") {
    const id = deviceId;
    setBusy(true);
    setError("");
    try {
      await apiJSON("/api/devices/" + id + "/firmware-upgrades" + path, "POST", body, fail);
      await load();
    } catch (e) {
      if (current.current === id) setError(e instanceof Error ? e.message : fail);
    } finally {
      if (current.current === id) setBusy(false);
    }
  }
  const jobWarnings: string[] = (() => {
    try {
      return job && job.plan ? ((job.plan as FirmwarePlan).warnings ?? []) : [];
    } catch {
      return [];
    }
  })();
  const allSeen = jobWarnings.every((w) => seen.includes(w)),
    nameOk = typed === deviceName;
  const unacked =
    job !== null &&
    (job.status === "done" ||
      job.status === "done_with_warnings" ||
      job.status === "needs_attention") &&
    !job.acknowledged_at;
  const checks = job?.result ?? [];
  return (
    <Card
      className="upgrade-job"
      icon={<Rocket size={16} aria-hidden="true" />}
      tone="orange"
      title={campaignMode ? "Update one device" : "Update this device"}
      subtitle="Getting ready builds the new software, takes a backup and copies it to the device. Nothing is installed until you confirm."
    >
      <div className="ui-stack">
        {!campaignMode && !onStep && (
          <Steps status={job ? job.status : null} sameVersion={!job || job.version === version} />
        )}
        {error && (
          <Callout tone="error" className="backup-message">
            {error}
          </Callout>
        )}
        {job && (
          <div className="table-card upgrade-status">
            <div className="table-meta">
              <span>
                ● &nbsp; OpenWrt {job.version} &nbsp;{" "}
                <b className={"job-" + job.status}>{upgradeStatusLabel(job.status)}</b>
              </span>
              {job.finished_at && <span>{shortTime(job.finished_at)}</span>}
            </div>
            <div className="upgrade-body">
              {(job.status === "preparing" ||
                job.status === "flashing" ||
                job.status === "verifying") && (
                <p>
                  <b>{job.step || "Working"}</b>
                  {job.detail && " · " + job.detail}
                </p>
              )}
              {job.status === "preparing" && job.step.startsWith("build") && (
                <p className="empty-line">
                  OpenManage keeps waiting, even if you close this page. A busy build server can
                  take hours. Nothing is installed until you confirm.
                </p>
              )}
              {(job.status === "flashing" || job.status === "verifying") && (
                <p className="empty-line">
                  The device restarts and is unreachable for a few minutes. This page updates by
                  itself. Do not unplug the device.
                </p>
              )}
              {job.status === "ready" && (
                <>
                  <p>
                    Image <code>{job.image_name}</code> · {mib(job.image_size)} · SHA-256{" "}
                    <code>{job.image_sha256.slice(0, 16)}…</code>
                  </p>
                  <Callout tone="warn" icon={<AlertTriangle size={16} />}>
                    {(job.plan as FirmwarePlan | null)?.no_radios
                      ? "Everything connected through this device is cut off for several minutes while it restarts."
                      : "All Wi-Fi clients lose their connection and the network is down for several minutes while the device restarts."}
                    {deviceRole === "router"
                      ? " This is the main router, so the internet for the whole home stops until it comes back."
                      : ""}
                  </Callout>
                  <p>
                    A backup was taken and is kept until you acknowledge the result.
                    {job.expires_at &&
                      " The staged image expires at " + shortTime(job.expires_at) + "."}
                  </p>
                  {job.plan && job.plan.packages.length > 0 && (
                    <details className="plan-details">
                      <summary>Final package list ({job.plan.packages.length})</summary>
                      <p>
                        <code>{job.plan.packages.join(" ")}</code>
                      </p>
                    </details>
                  )}
                  {jobWarnings.length > 0 && (
                    <Callout tone="warn" className="plan-warnings">
                      {jobWarnings.map((w) => (
                        <Checkbox
                          key={w}
                          checked={seen.includes(w)}
                          onChange={(checked) =>
                            setSeen((s) => (checked ? [...s, w] : s.filter((x) => x !== w)))
                          }
                          label={w}
                        />
                      ))}
                    </Callout>
                  )}
                  {canFlash ? (
                    <div className="snapshot-controls">
                      <TextInput
                        ariaLabel="Device name"
                        placeholder={"Type " + deviceName + " to confirm"}
                        value={typed}
                        onChange={setTyped}
                      />
                      <Button
                        variant="danger"
                        disabled={busy || !nameOk || !allSeen}
                        onClick={() =>
                          void askAdminPassword("Updating " + deviceName + " restarts it.").then(
                            (pw) => {
                              if (pw)
                                return call(
                                  "/" + job.id + "/flash",
                                  {
                                    confirm_name: typed,
                                    acknowledge_warnings: jobWarnings.length > 0 && allSeen,
                                    admin_password: pw,
                                  },
                                  "Could not start the update",
                                );
                            },
                          )
                        }
                      >
                        <Rocket size={15} /> Update {deviceName}
                      </Button>
                    </div>
                  ) : (
                    <p className="empty-line">
                      {campaignMode && !campaignActive
                        ? "The plan is paused, so updating is switched off."
                        : "Only an administrator can install the update."}
                    </p>
                  )}
                  {role === "admin" && (
                    <div className="snapshot-controls">
                      <Button
                        variant="secondary"
                        disabled={busy}
                        onClick={() =>
                          void call("/" + job.id + "/cancel", undefined, "Could not cancel")
                        }
                      >
                        Cancel update
                      </Button>
                    </div>
                  )}
                </>
              )}
              {job.status === "stopped" && (
                <p>{sentence(job.detail || "Stopped")} Nothing was installed.</p>
              )}
              {(job.status === "done" ||
                job.status === "done_with_warnings" ||
                job.status === "needs_attention") && (
                <>
                  <p>{job.detail}</p>
                  {checks.length > 0 && (
                    <ul className="check-list">
                      {checks.map((c) => (
                        <li key={c.name}>
                          <span className={"drift-tag check-" + c.status}>
                            {installStatusLabel(c.status)}
                          </span>{" "}
                          <b>{c.name}</b> {c.detail}
                        </li>
                      ))}
                    </ul>
                  )}
                  {unacked && canAcknowledge && (
                    <div className="snapshot-controls">
                      <Button
                        variant="secondary"
                        disabled={busy}
                        onClick={() =>
                          void call(
                            "/" + job.id + "/acknowledge",
                            undefined,
                            "Could not acknowledge",
                          )
                        }
                      >
                        Got it
                      </Button>
                    </div>
                  )}
                </>
              )}
              {job.status === "preparing" && canPrepare && (
                <div className="snapshot-controls">
                  <Button
                    variant="secondary"
                    disabled={busy}
                    onClick={() =>
                      void call("/" + job.id + "/cancel", undefined, "Could not cancel")
                    }
                  >
                    Cancel
                  </Button>
                </div>
              )}
            </div>
          </div>
        )}
        {!campaignMode &&
          !active &&
          !unacked &&
          (canPrepare ? (
            <div className="snapshot-controls">
              <Button
                variant="primary"
                disabled={busy || plan.blockers.length > 0}
                onClick={() => void call("", { version }, "Could not start preparing")}
              >
                {busy ? "Starting…" : "Get ready to update to " + version}
              </Button>
            </div>
          ) : (
            <p className="empty-line">Operators and administrators can get an update ready.</p>
          ))}
      </div>
    </Card>
  );
}
