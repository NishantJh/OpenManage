import { Button, Callout, Checkbox, TextInput, shortTime } from "./ui";
import { startPoll } from "../useApi";
import { useEffect, useRef, useState } from "react";
import { Wifi } from "lucide-react";
import { apiJSON } from "../api";
import { normalizeWifiPreview } from "./wifiPreviewShape";
import type {
  Device,
  FirmwareInventory,
  WifiPackagePreview,
  WifiPackageUpgrade as Upgrade,
} from "../types";

const kib = (kb: number) =>
  kb < 1024 ? kb + " KiB" : (kb / 1024).toFixed(kb < 10240 ? 1 : 0) + " MiB";
const tag: Record<string, string> = { ok: "OK", warning: "CHECK", failed: "FAILED" };
const label: Record<string, string> = {
  running: "WORKING",
  done: "DONE",
  failed: "FAILED",
  rolled_back: "RESTORED THE OLD PACKAGE",
  cancelled: "CANCELLED",
};
const msg = (e: unknown, f: string) => (e instanceof Error ? e.message : f);

// R1b: replace the basic Wi-Fi package with the full one (needed for 802.11v) on one access
// point. Checking is read-only. Starting needs the device name, an apply-now tick and an
// acknowledgement that Wi-Fi restarts. If the swap or the Wi-Fi check fails, the previous
// package is put back from files saved on the device before anything changed.
export default function WifiPackageUpgrade({
  device,
  onChanged,
  simple = false,
}: {
  device: Device;
  onChanged: () => void;
  simple?: boolean;
}) {
  const [preview, setPreview] = useState<WifiPackagePreview | null>(null),
    [jobs, setJobs] = useState<Upgrade[]>([]),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [hiddenJob, setHiddenJob] = useState<number | null>(null),
    [noRadio, setNoRadio] = useState(false);
  const [typed, setTyped] = useState(""),
    [applyNow, setApplyNow] = useState(false),
    [ack, setAck] = useState(false),
    [extraAck, setExtraAck] = useState(false);
  const current = useRef(device.id),
    wasRunning = useRef(false),
    job = jobs[0] ?? null,
    running = job?.status === "running";
  async function loadJobs() {
    const id = device.id;
    try {
      const d = await apiJSON<Upgrade[]>(
        "/api/devices/" + id + "/wifi-package-upgrades",
        "GET",
        undefined,
        "Could not load the upgrade history",
      );
      if (current.current === id) setJobs(d);
    } catch (e) {
      if (current.current === id) setError(msg(e, "Could not load the upgrade history"));
    }
  }
  useEffect(() => {
    current.current = device.id;
    setPreview(null);
    setJobs([]);
    setError("");
    setTyped("");
    setApplyNow(false);
    setAck(false);
    setExtraAck(false);
    void loadJobs();
  }, [device.id]);
  // The stored inventory says whether there is any radio; without one there is no card.
  useEffect(() => {
    let live = true;
    apiJSON<{ inventory: FirmwareInventory | null }>(
      "/api/devices/" + device.id + "/firmware-inventory",
      "GET",
      undefined,
      "",
    )
      .then((d) => live && setNoRadio(Boolean(d.inventory?.manifest.no_radios)))
      .catch(() => live && setNoRadio(false));
    return () => {
      live = false;
    };
  }, [device]);
  useEffect(() => {
    if (!running) return;
    return startPoll(() => void loadJobs(), 3000);
  }, [running, device.id]);
  useEffect(() => {
    if (wasRunning.current && !running) {
      setPreview(null);
      onChanged();
    }
    wasRunning.current = running;
  }, [running]);
  async function check() {
    const id = device.id;
    // A fresh check starts a fresh picture: an old "Last upgrade: done" line must not sit above it.
    if (!running) setHiddenJob(job?.id ?? null);
    setBusy(true);
    setError("");
    try {
      const p = await apiJSON<WifiPackagePreview>(
        "/api/devices/" + id + "/wifi-package",
        "GET",
        undefined,
        "Could not check the device",
      );
      if (current.current === id) setPreview(normalizeWifiPreview(p));
    } catch (e) {
      if (current.current === id) setError(msg(e, "Could not check the device"));
    } finally {
      if (current.current === id) setBusy(false);
    }
  }
  async function start() {
    const id = device.id;
    setBusy(true);
    setError("");
    try {
      await apiJSON(
        "/api/devices/" + id + "/wifi-package-upgrades",
        "POST",
        {
          confirm_name: typed,
          apply_now: simple || applyNow,
          acknowledge_wifi_restart: ack,
          acknowledge_extra_packages: extraAck,
          auto: simple,
        },
        "Could not start the upgrade",
      );
      setTyped("");
      setApplyNow(false);
      setAck(false);
      setExtraAck(false);
      await loadJobs();
    } catch (e) {
      if (current.current === id) setError(msg(e, "Could not start the upgrade"));
    } finally {
      if (current.current === id) setBusy(false);
    }
  }
  async function cancel() {
    if (!job) return;
    setBusy(true);
    setError("");
    try {
      await apiJSON(
        "/api/devices/" + device.id + "/wifi-package-upgrades/" + job.id + "/cancel",
        "POST",
        undefined,
        "Could not cancel",
      );
      await loadJobs();
    } catch (e) {
      setError(msg(e, "Could not cancel"));
    } finally {
      setBusy(false);
    }
  }
  const canStart =
    !!preview &&
    preview.eligible &&
    !preview.full &&
    (simple ||
      (typed === device.name && applyNow && (!preview?.also_upgraded?.length || extraAck))) &&
    ack &&
    !busy &&
    !running;
  if (noRadio && !job) return null;
  return (
    <div className="upgrade-job wifi-package">
      <div className="section-head">
        <div>
          <h2>
            <Wifi size={16} /> Full Wi-Fi package
          </h2>
          <p>
            Some features, such as 802.11v client steering, need the full Wi-Fi package. OpenManage
            can replace the basic one on this access point when there is room. It saves the current
            package first and puts it back if anything goes wrong.
          </p>
        </div>
        <Button variant="secondary" disabled={busy || running} onClick={() => check()}>
          {preview ? "Check again" : "Check this device"}
        </Button>
      </div>
      {error && (
        <Callout tone="error" className="backup-message">
          {error}
        </Callout>
      )}
      {preview?.no_radios && !preview.full && (
        <Callout tone="info" className="backup-message">
          This device has no Wi-Fi radio, so there is no Wi-Fi software to change.
        </Callout>
      )}
      {preview && (!preview.no_radios || preview.full) && (
        <div className="table-card">
          <div className="table-meta">
            <span>
              ● &nbsp;{" "}
              {preview.full ? (
                <>
                  Already on <b>{preview.current_package}</b>
                </>
              ) : (
                <>
                  Current: <b>{preview.current_package || "none found"}</b>{" "}
                  {preview.current_version}
                </>
              )}
            </span>
            {!preview.full && preview.target_package && (
              <span>Upgrade to {preview.target_package}</span>
            )}
          </div>
          <div className="upgrade-body">
            {preview.full ? (
              <p>This access point already has a full Wi-Fi package. Nothing to do.</p>
            ) : (
              <>
                {simple ? (
                  <p>
                    {preview.eligible
                      ? "There is enough free space. The old software is saved first and put back if anything goes wrong."
                      : "Not enough free space or another check failed, so nothing will be changed."}
                  </p>
                ) : (
                  <p>
                    Free flash: <b>{kib(preview.overlay_free_kb)}</b> of{" "}
                    {kib(preview.overlay_total_kb)} · Free temporary space:{" "}
                    <b>{kib(preview.tmp_free_kb)}</b>. At least {kib(preview.min_flash_kb)} of flash
                    and {kib(preview.min_tmp_kb)} of temporary space are needed to start. The exact
                    need is measured after the packages are downloaded: the new and old sets,
                    counted three times for their installed size, plus a margin.
                  </p>
                )}
                {!simple && (
                  <ul className="check-list">
                    {preview.checks.map((c, i) => (
                      <li key={i} className={"check-" + c.status}>
                        <b>{tag[c.status] ?? c.status}</b> {c.name}: {c.detail}
                      </li>
                    ))}
                  </ul>
                )}
                {preview.eligible ? (
                  <>
                    <p>
                      <b>What happens:</b> the new package and the installed one are downloaded and
                      checked on the device, then swapped in one step from those files. Wi-Fi
                      restarts for a short time and clients reconnect. If Wi-Fi does not come back
                      with BSS transition support, the old package is reinstalled automatically.
                    </p>
                    {!simple && (
                      <div className="snapshot-controls">
                        <TextInput
                          ariaLabel="Device name"
                          placeholder={"Type " + device.name + " to confirm"}
                          value={typed}
                          onChange={setTyped}
                        />
                      </div>
                    )}
                    {preview.also_upgraded.length > 0 && (
                      <Callout tone="warn">
                        This also upgrades {preview.also_upgraded.length} other{" "}
                        {preview.also_upgraded.length === 1 ? "package" : "packages"} the new Wi-Fi
                        package needs:{" "}
                        {preview.also_upgraded
                          .map((p) => p.name + (p.to ? " " + p.to : ""))
                          .join(", ")}
                        .
                      </Callout>
                    )}
                    {!simple && (
                      <Checkbox
                        checked={applyNow}
                        onChange={setApplyNow}
                        label="Apply now: replace the package now, with a 60 second automatic rollback."
                      />
                    )}
                    {!simple && preview.also_upgraded.length > 0 && (
                      <Checkbox
                        checked={extraAck}
                        onChange={setExtraAck}
                        label="I know other packages are upgraded too."
                      />
                    )}
                    <Checkbox
                      checked={ack}
                      onChange={setAck}
                      label={
                        simple
                          ? "Wi-Fi restarts for a short time and devices reconnect. Go ahead."
                          : "I understand Wi-Fi restarts on this device and its clients reconnect."
                      }
                    />
                    <div className="snapshot-controls">
                      <Button variant="primary" disabled={!canStart} onClick={() => start()}>
                        Upgrade to full Wi-Fi package
                      </Button>
                    </div>
                  </>
                ) : (
                  <Callout tone="info">
                    Not offered for this access point until the failed checks above are resolved.
                  </Callout>
                )}
              </>
            )}
          </div>
        </div>
      )}
      {job && (running || job.id !== hiddenJob) && (
        <div className="table-card upgrade-status">
          <div className="table-meta">
            <span>
              ● &nbsp; Last upgrade &nbsp;{" "}
              <b className={"job-" + job.status}>{label[job.status] ?? job.status}</b>
            </span>
            {job.finished_at && <span>{shortTime(job.finished_at)}</span>}
          </div>
          <div className="upgrade-body">
            {running && (
              <p>
                <b>{job.step || "Working"}</b>
                {job.swap_started_at
                  ? " · the swap has started and can no longer be cancelled"
                  : ""}
              </p>
            )}
            {running && (
              <p className="muted">
                Downloading takes a few minutes. After the swap starts, Wi-Fi can take up to about 3
                minutes to settle. You can leave this page; the result stays here.
              </p>
            )}
            {job.detail && <p>{job.detail}</p>}
            {job.old_package && (
              <p>
                {job.old_package} {job.old_version} → {job.new_package}
              </p>
            )}
            {(job.checks ?? []).length > 0 && (
              <ul className="check-list">
                {(job.checks ?? []).map((c, i) => (
                  <li key={i} className={"check-" + c.status}>
                    <b>{tag[c.status] ?? c.status}</b> {c.name}: {c.detail}
                  </li>
                ))}
              </ul>
            )}
            {running && !job.swap_started_at && (
              <div className="snapshot-controls">
                <Button
                  busy={job.cancel_requested}
                  variant="secondary"
                  disabled={busy || job.cancel_requested}
                  onClick={() => cancel()}
                >
                  {job.cancel_requested ? "Cancelling…" : "Cancel (nothing changed yet)"}
                </Button>
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
