import "./software.css";
import { startPoll } from "../useApi";
import { askAdminPassword } from "./AdminPasswordPrompt";
import { useEffect, useRef, useState } from "react";
import { Download, PackagePlus, Trash2 } from "lucide-react";
import ReloadOnStateChange from "./ReloadOnStateChange";
import { apiJSON, csrfToken } from "../api";
import type {
  Device,
  PackageInstall,
  PackageReinstall,
  PackageReinstallBatch,
  PackageSource,
  PackageUpdateCheck,
  Role,
} from "../types";
import {
  Button,
  Callout,
  Checkbox,
  DataTable,
  Field,
  FileInput,
  RefreshButton,
  Select,
  TextInput,
  shortTime,
  useAutoClear,
  useConfirm,
} from "./ui";

const kib = (b: number) =>
  b < 1024 * 1024 ? (b / 1024).toFixed(1) + " KiB" : (b / 1024 / 1024).toFixed(1) + " MiB";
const msg = (e: unknown, fallback: string) => (e instanceof Error ? e.message : fallback);

// Third-party packages such as LuCI themes. An administrator registers a file (upload or a
// GitHub release link), reviews what it contains and its install scripts, and confirms by
// repeating its SHA-256. Only then can it be installed on a device, by typing the device name.
// Updates are looked for only when the check button is pressed, and a newer file is registered
// as a new source that goes through the same review.
export default function SoftwareSources({ devices, role }: { devices: Device[]; role: Role }) {
  const admin = role === "admin",
    canRead = admin || role === "operator",
    enrolled = devices.filter((d) => d.status !== "unknown");
  const [sources, setSources] = useState<PackageSource[]>([]),
    [error, setError] = useState(""),
    [notice, setNotice] = useState(""),
    [busy, setBusy] = useState(false);
  const { confirm: ask, dialog } = useConfirm();
  const [link, setLink] = useState(""),
    [review, setReview] = useState<PackageSource | null>(null),
    [typedHash, setTypedHash] = useState("");
  const [updates, setUpdates] = useState<Record<number, PackageUpdateCheck>>({});
  const [deviceId, setDeviceId] = useState(""),
    [installs, setInstalls] = useState<PackageInstall[]>([]),
    [reinstalls, setReinstalls] = useState<PackageReinstall[]>([]),
    [batches, setBatches] = useState<PackageReinstallBatch[]>([]),
    [all, setAll] = useState(false);
  const [pick, setPick] = useState<PackageSource | null>(null),
    [typedName, setTypedName] = useState(""),
    [scriptsOk, setScriptsOk] = useState(false);
  useAutoClear(Boolean(notice), () => setNotice(""));
  const [filePick, setFilePick] = useState<File | null>(null),
    current = useRef(""),
    device = enrolled.find((d) => d.id === deviceId) ?? null,
    running =
      installs.some((i) => i.status === "running") || batches.some((b) => b.status === "running");
  useEffect(() => {
    if (!device && enrolled.length) setDeviceId(enrolled[0].id);
  }, [enrolled.map((d) => d.id).join()]);
  async function loadSources() {
    if (!canRead) return;
    try {
      setSources(
        await apiJSON<PackageSource[]>(
          "/api/package-sources",
          "GET",
          undefined,
          "Could not load package sources",
        ),
      );
    } catch (e) {
      setError(msg(e, "Could not load package sources"));
    }
  }
  useEffect(() => {
    void loadSources();
  }, [canRead]);
  async function loadDevice() {
    if (!deviceId || !canRead) return;
    const id = deviceId;
    const [i, r, b] = await Promise.allSettled([
      apiJSON<PackageInstall[]>(
        "/api/devices/" + id + "/package-installs",
        "GET",
        undefined,
        "Could not load installs",
      ),
      apiJSON<PackageReinstall[]>(
        "/api/devices/" + id + "/package-reinstalls",
        "GET",
        undefined,
        "Could not load the reinstall list",
      ),
      apiJSON<PackageReinstallBatch[]>(
        "/api/devices/" + id + "/package-reinstall-batches",
        "GET",
        undefined,
        "Could not load the reinstall history",
      ),
    ]);
    if (current.current !== id) return;
    if (i.status === "fulfilled") setInstalls(i.value);
    if (r.status === "fulfilled") setReinstalls(r.value);
    if (b.status === "fulfilled") setBatches(b.value);
    const bad = [i, r, b].find((x) => x.status === "rejected");
    if (bad && bad.status === "rejected")
      setError(msg(bad.reason, "Could not load this device's packages"));
  }
  useEffect(() => {
    current.current = deviceId;
    setInstalls([]);
    setReinstalls([]);
    setBatches([]);
    setAll(false);
    setPick(null);
    setTypedName("");
    setScriptsOk(false);
    void loadDevice();
  }, [deviceId]);
  // While a job runs it is read every 3 seconds. Otherwise the list is read when the stored
  // device state moves (a flash finishing elsewhere changes the reinstall list).
  useEffect(() => {
    if (!running) return;
    return startPoll(() => void loadDevice(), 3000);
  }, [running, deviceId]);
  async function run(fn: () => Promise<void>, fail: string) {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await fn();
    } catch (e) {
      setError(msg(e, fail));
    } finally {
      setBusy(false);
    }
  }
  const register = async (p: Promise<PackageSource>) => {
    setReview(await p);
    setTypedHash("");
    await loadSources();
  };
  const upload = () => {
    const f = filePick;
    if (!f) return;
    const form = new FormData();
    form.append("file", f);
    void run(async () => {
      await register(
        fetchUpload(form).then(async (res) => {
          const d = await res.json();
          if (!res.ok) throw Error(d.error || "Could not register the package");
          return d as PackageSource;
        }),
      );
      setFilePick(null);
    }, "Could not register the package");
  };
  const addLink = (url: string) =>
    void run(async () => {
      await register(
        apiJSON<PackageSource>(
          "/api/package-sources",
          "POST",
          { url },
          "Could not register the package",
        ),
      );
      setLink("");
    }, "Could not register the package");
  const confirm = () =>
    review &&
    void run(async () => {
      const pw = await askAdminPassword("Confirming a package lets it run as root on devices.");
      if (!pw) return;
      await apiJSON(
        "/api/package-sources/" + review.id + "/confirm",
        "POST",
        { sha256: typedHash.trim(), admin_password: pw },
        "Could not confirm the package",
      );
      setNotice(review.name + " " + review.version + " is confirmed and can be installed.");
      setReview(null);
      await loadSources();
    }, "Could not confirm the package");
  const remove = async (s: PackageSource) => {
    if (
      !(await ask({
        title: "Delete package source?",
        body:
          "Delete " +
          s.name +
          " " +
          s.version +
          " from the registered sources? Packages already on devices stay installed.",
        confirmLabel: "Delete source",
        danger: true,
      }))
    )
      return;
    void run(async () => {
      await apiJSON(
        "/api/package-sources/" + s.id,
        "DELETE",
        undefined,
        "Could not delete the package source",
      );
      if (review?.id === s.id) setReview(null);
      await loadSources();
    }, "Could not delete the package source");
  };
  const check = (s: PackageSource) =>
    void run(async () => {
      const c = await apiJSON<PackageUpdateCheck>(
        "/api/package-sources/" + s.id + "/check-update",
        "POST",
        undefined,
        "Could not check for an update",
      );
      setUpdates((u) => ({ ...u, [s.id]: c }));
    }, "Could not check for an update");
  const install = () =>
    pick &&
    device &&
    void run(async () => {
      const pw = await askAdminPassword(
        "Installing " + pick.name + " runs it as root on " + device.name + ".",
      );
      if (!pw) return;
      await apiJSON(
        "/api/devices/" + device.id + "/package-installs",
        "POST",
        {
          source_id: pick.id,
          confirm_name: typedName,
          acknowledge_scripts: scriptsOk || pick.info.scripts.length === 0,
          admin_password: pw,
        },
        "Could not start the install",
      );
      setPick(null);
      setTypedName("");
      setScriptsOk(false);
      await loadDevice();
    }, "Could not start the install");
  if (!canRead) return null;
  const pending = sources.filter((s) => s.status === "pending" && s.id !== review?.id),
    confirmed = sources.filter((s) => s.status === "confirmed");
  const fitting = reinstalls.filter((r) => r.source_id != null),
    lastBatch = batches[0];
  const reinstallAll = () =>
    device &&
    void run(async () => {
      await apiJSON(
        "/api/devices/" + device.id + "/package-reinstall-batches",
        "POST",
        {
          source_ids: fitting.map((r) => r.source_id),
          confirm_name: typedName,
          acknowledge_scripts: scriptsOk,
        },
        "Could not start the reinstall",
      );
      setAll(false);
      setTypedName("");
      setScriptsOk(false);
      await loadDevice();
    }, "Could not start the reinstall");
  return (
    <div className="package-sources">
      <ReloadOnStateChange onChange={() => void loadDevice()} />
      <p className="muted">
        Packages that are not in the official feeds, such as LuCI themes. Nothing is installed until
        an administrator confirms the file and types the device name.
      </p>
      {error && (
        <Callout tone="error" className="backup-message">
          {error}
        </Callout>
      )}
      {notice && (
        <Callout tone="info" className="backup-message">
          {notice}
        </Callout>
      )}
      {admin && (
        <div className="table-card">
          <div className="table-meta">
            <span>● &nbsp; Add a package</span>
            <span>.ipk or .apk, up to 32 MiB</span>
          </div>
          <div className="upgrade-body">
            <div className="snapshot-controls">
              <FileInput
                label={filePick ? filePick.name : "Choose a package file"}
                accept=".ipk,.apk"
                onFile={setFilePick}
              />
              <Button variant="secondary" disabled={busy || !filePick} onClick={upload}>
                <PackagePlus size={15} /> Upload
              </Button>
            </div>
            <div className="snapshot-controls ui-controls-row">
              <Field label="GitHub release link">
                <TextInput
                  placeholder="https://github.com/owner/repo/releases/download/tag/file.apk"
                  value={link}
                  onChange={setLink}
                />
              </Field>
              <Button
                variant="secondary"
                disabled={busy || !link.trim()}
                onClick={() => addLink(link.trim())}
              >
                <Download size={15} /> Download for review
              </Button>
            </div>
          </div>
        </div>
      )}
      {review && (
        <div className="table-card review-card">
          <div className="table-meta">
            <span>
              ● &nbsp; Review {review.name} {review.version}
            </span>
            <span>pending, expires after an hour</span>
          </div>
          <div className="upgrade-body">
            <p>{review.info.description || "No description."}</p>
            <p>
              {review.format.toUpperCase()} · {review.arch} · {kib(review.size)} · from{" "}
              <code>{review.origin}</code>
            </p>
            <p>
              Depends on:{" "}
              {review.info.depends.length
                ? review.info.depends.map((d) => <code key={d}>{d} </code>)
                : "nothing listed"}
            </p>
            <p>
              SHA-256 <code>{review.sha256}</code>
            </p>
            {review.info.scripts.length > 0 ? (
              <Callout tone="warn" className="plan-warnings">
                <div>
                  Install scripts run as root on every device this is installed on. Read them first.
                  {review.info.scripts.map((s) => (
                    <div key={s.name}>
                      <b>{s.name}</b>
                      <pre>{s.body}</pre>
                    </div>
                  ))}
                </div>
              </Callout>
            ) : (
              <p>This package has no install scripts.</p>
            )}
            {admin ? (
              <div className="snapshot-controls ui-controls-row">
                <Field label="Repeat the SHA-256 to confirm">
                  <TextInput
                    placeholder="Paste the hash above"
                    value={typedHash}
                    onChange={setTypedHash}
                  />
                </Field>
                <Button
                  variant="primary"
                  disabled={busy || typedHash.trim().toLowerCase() !== review.sha256}
                  onClick={confirm}
                >
                  Confirm package
                </Button>
                <Button variant="secondary" disabled={busy} onClick={() => remove(review)}>
                  Discard
                </Button>
              </div>
            ) : (
              <p className="empty-line">Only an administrator can confirm.</p>
            )}
          </div>
        </div>
      )}
      {admin && pending.length > 0 && (
        <p className="firmware-read">
          {pending.length} more package{pending.length > 1 ? "s" : ""} waiting for review:{" "}
          {pending.map((s) => (
            <Button
              variant="secondary"
              key={s.id}
              className="secondary"
              onClick={() => {
                setReview(s);
                setTypedHash("");
              }}
            >
              {s.name} {s.version}
            </Button>
          ))}
        </p>
      )}
      <div className="table-card">
        <div className="table-meta">
          <span>
            ● &nbsp; Confirmed packages &nbsp; <b>{confirmed.length}</b>
          </span>
          <RefreshButton onRefresh={loadSources} />
        </div>
        {confirmed.length === 0 ? (
          <p className="empty-line">None yet.{admin ? " Add a package above." : ""}</p>
        ) : (
          <DataTable<(typeof confirmed)[number]>
            rowKey={(s) => s.id}
            rows={confirmed}
            columns={[
              { key: "pkg", label: "Package", render: (s) => s.name },
              { key: "version", label: "Version", render: (s) => <code>{s.version}</code> },
              { key: "type", label: "Type", render: (s) => s.format + " · " + s.arch },
              {
                key: "from",
                label: "From",
                render: (s) => {
                  const u = updates[s.id];
                  return (
                    <>
                      <small>{s.origin}</small>
                      {u && (
                        <small>
                          {u.status === "up_to_date"
                            ? "This is the latest release (" + u.tag + ")."
                            : "Newer release " + u.tag + " is available."}
                        </small>
                      )}
                    </>
                  );
                },
              },
              ...(admin
                ? [
                    {
                      key: "actions",
                      label: "",
                      render: (s: (typeof confirmed)[number]) => {
                        const u = updates[s.id];
                        return (
                          <>
                            {u?.status === "newer" && u.url && (
                              <Button
                                variant="secondary"
                                disabled={busy}
                                onClick={() => addLink(u.url!)}
                              >
                                Download {u.tag} for review
                              </Button>
                            )}{" "}
                            {s.origin.startsWith("https://github.com/") && (
                              <Button variant="secondary" disabled={busy} onClick={() => check(s)}>
                                Check for update
                              </Button>
                            )}{" "}
                            <Button
                              variant="secondary"
                              disabled={busy || !device}
                              onClick={() => {
                                setPick(s);
                                setTypedName("");
                                setScriptsOk(false);
                              }}
                            >
                              Install…
                            </Button>{" "}
                            <Button
                              variant="secondary"
                              className="row-action"
                              ariaLabel={"Delete " + s.name}
                              disabled={busy}
                              onClick={() => remove(s)}
                            >
                              <Trash2 size={14} />
                            </Button>
                          </>
                        );
                      },
                    },
                  ]
                : []),
            ]}
          />
        )}
      </div>
      <div className="section-head software-gap">
        <div>
          <h2>On a device</h2>
          <p>
            Installs from the sources above, and third-party packages that need reinstalling after a
            flash.
          </p>
        </div>
        <div className="tools">
          <Select
            ariaLabel="Device"
            value={deviceId}
            onChange={setDeviceId}
            disabled={!enrolled.length}
            options={enrolled.map((d) => ({ value: d.id, label: d.name }))}
          />
          <RefreshButton onRefresh={loadDevice} disabled={!deviceId} />
        </div>
      </div>
      {pick && device && (
        <div className="table-card">
          <div className="table-meta">
            <span>
              ● &nbsp; Install {pick.name} {pick.version} on {device.name}
            </span>
          </div>
          <div className="upgrade-body">
            <p>
              The device is checked first (format, architecture, free space, and that nothing it
              already has would be replaced). The file's hash is verified on the device before it is
              installed.
            </p>
            {pick.info.scripts.length > 0 && (
              <Checkbox
                checked={scriptsOk}
                onChange={setScriptsOk}
                label={"I read the install scripts. They run as root on " + device.name + "."}
              />
            )}
            <div className="ui-controls-row">
              <Field label="Device name" help={"Type " + device.name + " to confirm."}>
                <TextInput placeholder={device.name} value={typedName} onChange={setTypedName} />
              </Field>
              <Button
                variant="primary"
                disabled={
                  busy ||
                  running ||
                  typedName !== device.name ||
                  (pick.info.scripts.length > 0 && !scriptsOk)
                }
                onClick={install}
              >
                Install
              </Button>
              <Button variant="secondary" onClick={() => setPick(null)}>
                Cancel
              </Button>
            </div>
          </div>
        </div>
      )}
      {all && device && (
        <div className="table-card">
          <div className="table-meta">
            <span>
              ● &nbsp; Reinstall {fitting.length} packages on {device.name}
            </span>
          </div>
          <div className="upgrade-body">
            <p>
              They are installed one after another, each with the same checks and hash verification
              as a single install. It stops at the first one that fails. Nothing is reinstalled
              until you confirm here.
            </p>
            <ul className="check-list">
              {fitting.map((r) => {
                const src = confirmed.find((s) => s.id === r.source_id);
                return (
                  <li key={r.name}>
                    <b>{r.name}</b> {src && <code>{src.version}</code>}
                  </li>
                );
              })}
            </ul>
            <Checkbox
              checked={scriptsOk}
              onChange={setScriptsOk}
              label={
                "I understand that install scripts in these packages run as root on " +
                device.name +
                "."
              }
            />
            <div className="ui-controls-row">
              <Field label="Device name" help={"Type " + device.name + " to confirm."}>
                <TextInput placeholder={device.name} value={typedName} onChange={setTypedName} />
              </Field>
              <Button
                variant="primary"
                disabled={busy || running || typedName !== device.name || !scriptsOk}
                onClick={reinstallAll}
              >
                Reinstall all
              </Button>
              <Button variant="secondary" onClick={() => setAll(false)}>
                Cancel
              </Button>
            </div>
          </div>
        </div>
      )}
      {lastBatch && (
        <p className="empty-line">
          <b>Last reinstall:</b>{" "}
          <span className={"job-" + (lastBatch.status === "stopped" ? "failed" : lastBatch.status)}>
            {lastBatch.status.toUpperCase()}
          </span>{" "}
          · {lastBatch.completed} of {lastBatch.source_ids.length} installed ·{" "}
          {shortTime(lastBatch.created_at)}
          {lastBatch.detail && " · " + lastBatch.detail}
        </p>
      )}
      {reinstalls.length > 0 && (
        <div className="table-card">
          <div className="table-meta">
            <span>
              ● &nbsp; Needs reinstalling &nbsp; <b>{reinstalls.length}</b>
            </span>
            <span>nothing is reinstalled automatically</span>
          </div>
          {admin && fitting.length > 1 && !all && (
            <div className="upgrade-body">
              <Button
                variant="primary"
                disabled={busy || running}
                onClick={() => {
                  setAll(true);
                  setPick(null);
                  setTypedName("");
                  setScriptsOk(false);
                }}
              >
                Reinstall all ({fitting.length})…
              </Button>
            </div>
          )}
          <DataTable<(typeof reinstalls)[number]>
            rowKey={(r) => r.name}
            rows={reinstalls}
            columns={[
              { key: "pkg", label: "Package", render: (r) => r.name },
              {
                key: "src",
                label: "Confirmed source",
                render: (r) => {
                  const src = confirmed.find((s) => s.id === r.source_id);
                  return src ? (
                    <>
                      {src.name} <code>{src.version}</code>
                    </>
                  ) : (
                    <small>{r.reason || "No confirmed source fits this device."}</small>
                  );
                },
              },
              {
                key: "actions",
                label: "",
                render: (r) => {
                  const src = confirmed.find((s) => s.id === r.source_id);
                  return admin && src ? (
                    <Button
                      variant="secondary"
                      disabled={busy || running}
                      onClick={() => {
                        setPick(src);
                        setTypedName("");
                        setScriptsOk(false);
                      }}
                    >
                      Install…
                    </Button>
                  ) : null;
                },
              },
            ]}
          />
        </div>
      )}
      <div className="table-card">
        <div className="table-meta">
          <span>
            ● &nbsp; Installs on {device?.name ?? "this device"} &nbsp; <b>{installs.length}</b>
          </span>
        </div>
        {installs.length === 0 ? (
          <p className="empty-line">No packages installed from a source yet.</p>
        ) : (
          <div className="upgrade-body">
            {installs.map((i) => (
              <div key={i.id}>
                <p>
                  <b>
                    {i.name} {i.version}
                  </b>{" "}
                  ·{" "}
                  <span className={"job-" + i.status}>
                    {i.status === "running"
                      ? (i.step || "working").toUpperCase()
                      : i.status.toUpperCase()}
                  </span>{" "}
                  · {shortTime(i.created_at)}
                  {i.detail && " · " + i.detail}
                </p>
                {i.status !== "running" && i.checks.length > 0 && (
                  <ul className="check-list">
                    {i.checks.map((c) => (
                      <li key={c.name}>
                        <span className={"drift-tag check-" + c.status}>
                          {c.status.toUpperCase()}
                        </span>{" "}
                        <b>{c.name}</b> {c.detail}
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            ))}
          </div>
        )}
      </div>
      {dialog}
    </div>
  );
}

function fetchUpload(form: FormData) {
  return fetch("/api/package-sources", {
    method: "POST",
    headers: { "X-CSRF-Token": csrfToken() },
    body: form,
  });
}
