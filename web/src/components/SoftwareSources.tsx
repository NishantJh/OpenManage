import "./software.css";
import { startPoll } from "../useApi";
import { askAdminPassword } from "./AdminPasswordPrompt";
import { useEffect, useRef, useState } from "react";
import {
  Cpu,
  ExternalLink,
  Download,
  FileCheck2,
  PackageCheck,
  PackagePlus,
  RotateCcw,
  Trash2,
} from "lucide-react";
import FeedInstallCard from "./FeedInstallCard";
import ReloadOnStateChange from "./ReloadOnStateChange";
import { apiFetch, apiJSON } from "../api";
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
  Card,
  Checkbox,
  DataTable,
  Field,
  FileInput,
  Modal,
  RefreshButton,
  Select,
  TextInput,
  installStatusLabel,
  shortTime,
  useConfirm,
  useToast,
} from "./ui";

const kib = (b: number) =>
  b < 1024 * 1024 ? (b / 1024).toFixed(1) + " KiB" : (b / 1024 / 1024).toFixed(1) + " MiB";
const msg = (e: unknown, fallback: string) => (e instanceof Error ? e.message : fallback);
// "owner/repo · tag" for a GitHub release link; the full link stays in the tooltip.
const shortOrigin = (origin: string) => {
  const m = /^https:\/\/github\.com\/([^/]+\/[^/]+)\/releases\/download\/([^/]+)\//.exec(origin);
  return m ? m[1] + " · " + m[2] : origin;
};
// Where an action's outcome is shown: next to the control that started it.
type Place = "add" | "review" | "install" | "reinstall" | number;
type RowNote = { tone: "info" | "ok" | "error"; text: string; url?: string; tag?: string };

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
    [failed, setFailed] = useState<{ place: Place; text: string } | null>(null),
    [busy, setBusy] = useState(false),
    [working, setWorking] = useState("");
  const toast = useToast();
  const { confirm: ask, dialog } = useConfirm();
  const [link, setLink] = useState(""),
    [review, setReview] = useState<PackageSource | null>(null),
    [typedHash, setTypedHash] = useState("");
  const [notes, setNotes] = useState<Record<number, RowNote>>({});
  const [deviceId, setDeviceId] = useState(""),
    [installs, setInstalls] = useState<PackageInstall[]>([]),
    [reinstalls, setReinstalls] = useState<PackageReinstall[]>([]),
    [batches, setBatches] = useState<PackageReinstallBatch[]>([]),
    [all, setAll] = useState(false);
  const [pick, setPick] = useState<PackageSource | null>(null),
    [typedName, setTypedName] = useState(""),
    [scriptsOk, setScriptsOk] = useState(false);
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
  async function run(place: Place, label: string, fn: () => Promise<void>, fail: string) {
    setBusy(true);
    setWorking(label);
    setError("");
    setFailed(null);
    if (typeof place === "number")
      setNotes(({ [place]: _, ...rest }) => rest as Record<number, RowNote>);
    try {
      await fn();
    } catch (e) {
      const text = msg(e, fail);
      if (typeof place === "number") setNotes((n) => ({ ...n, [place]: { tone: "error", text } }));
      else setFailed({ place, text });
    } finally {
      setBusy(false);
      setWorking("");
    }
  }
  const failure = (place: Place) =>
    failed?.place === place ? <Callout tone="error">{failed.text}</Callout> : null;
  const reviewRef = useRef<HTMLDivElement>(null);
  // The review appears above the buttons that open it, so bring it into view.
  useEffect(() => {
    if (review) reviewRef.current?.scrollIntoView({ behavior: "smooth", block: "start" });
  }, [review?.id]);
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
    void run(
      "add",
      "upload",
      async () => {
        await register(
          fetchUpload(form).then(async (res) => {
            const d = await res.json();
            if (!res.ok) throw Error(d.error || "Could not register the package");
            return d as PackageSource;
          }),
        );
        setFilePick(null);
      },
      "Could not register the package",
    );
  };
  const addLink = (url: string, place: Place = "add") =>
    void run(
      place,
      place === "add" ? "link" : "download:" + place,
      async () => {
        await register(
          apiJSON<PackageSource>(
            "/api/package-sources",
            "POST",
            { url },
            "Could not register the package",
          ),
        );
        setLink("");
      },
      "Could not register the package",
    );
  const confirm = () =>
    review &&
    void run(
      "review",
      "confirm",
      async () => {
        const pw = await askAdminPassword("Confirming a package lets it run as root on devices.");
        if (!pw) return;
        await apiJSON(
          "/api/package-sources/" + review.id + "/confirm",
          "POST",
          { sha256: typedHash.trim(), admin_password: pw },
          "Could not confirm the package",
        );
        toast(review.name + " " + review.version + " is confirmed and can be installed.", "ok");
        setReview(null);
        await loadSources();
      },
      "Could not confirm the package",
    );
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
    const place = review?.id === s.id ? "review" : s.id;
    void run(
      place,
      "delete:" + s.id,
      async () => {
        await apiJSON(
          "/api/package-sources/" + s.id,
          "DELETE",
          undefined,
          "Could not delete the package source",
        );
        if (review?.id === s.id) setReview(null);
        await loadSources();
      },
      "Could not delete the package source",
    );
  };
  const check = (s: PackageSource) =>
    void run(
      s.id,
      "check:" + s.id,
      async () => {
        const c = await apiJSON<PackageUpdateCheck>(
          "/api/package-sources/" + s.id + "/check-update",
          "POST",
          undefined,
          "Could not check for an update",
        );
        setNotes((n) => ({
          ...n,
          [s.id]:
            c.status === "newer"
              ? {
                  tone: "info",
                  text: "Newer release " + c.tag + " is available.",
                  url: c.url,
                  tag: c.tag,
                }
              : { tone: "ok", text: "This is the latest release (" + c.tag + ")." },
        }));
      },
      "Could not check for an update",
    );
  const install = () =>
    pick &&
    device &&
    void run(
      "install",
      "install",
      async () => {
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
        toast("Installing " + pick.name + " on " + device.name + ".", "info");
        closeInstall();
        await loadDevice();
        installsRef.current?.scrollIntoView({ behavior: "smooth", block: "nearest" });
      },
      "Could not start the install",
    );
  const installsRef = useRef<HTMLDivElement>(null);
  const openInstall = (s: PackageSource) => {
    setFailed(null);
    setAll(false);
    setPick(s);
    setTypedName("");
    setScriptsOk(false);
  };
  const closeInstall = () => {
    setPick(null);
    setTypedName("");
    setScriptsOk(false);
  };
  if (!canRead) return null;
  const pending = sources.filter((s) => s.status === "pending" && s.id !== review?.id),
    confirmed = sources.filter((s) => s.status === "confirmed");
  const fitting = reinstalls.filter((r) => r.source_id != null),
    lastBatch = batches[0];
  const reinstallAll = () =>
    device &&
    void run(
      "reinstall",
      "reinstall",
      async () => {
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
      },
      "Could not start the reinstall",
    );
  return (
    <div className="package-sources">
      <ReloadOnStateChange onChange={() => void loadDevice()} />
      {admin && (
        <FeedInstallCard
          devices={enrolled}
          deviceId={deviceId}
          onDevice={setDeviceId}
          onInstalled={() => void loadDevice()}
        />
      )}
      <p className="muted">
        Packages that are not in the official feeds, such as LuCI themes. Nothing is installed until
        an administrator confirms the file and types the device name.
      </p>
      {error && (
        <Callout tone="error" className="backup-message">
          {error}
        </Callout>
      )}
      {admin && (
        <Card
          icon={<PackagePlus size={16} aria-hidden="true" />}
          title="Add a package"
          subtitle=".ipk or .apk, up to 32 MiB"
          tone="blue"
        >
          <div className="upgrade-body">
            <div className="snapshot-controls">
              <FileInput
                label={filePick ? filePick.name : "Choose a package file"}
                accept=".ipk,.apk"
                onFile={setFilePick}
              />
              <Button
                variant="secondary"
                busy={working === "upload"}
                disabled={busy || !filePick}
                onClick={upload}
              >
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
                busy={working === "link"}
                disabled={busy || !link.trim()}
                onClick={() => addLink(link.trim())}
              >
                <Download size={15} /> Download for review
              </Button>
            </div>
            {failure("add")}
          </div>
        </Card>
      )}
      {review && (
        <div ref={reviewRef}>
          <Card
            className="review-card"
            icon={<FileCheck2 size={16} aria-hidden="true" />}
            title={"Review " + review.name + " " + review.version}
            subtitle="pending, expires after an hour"
            tone="amber"
          >
            <div className="upgrade-body">
              <p>{review.info?.description || "No description."}</p>
              <p>
                {(review.format || "").toUpperCase()} · {review.arch} · {kib(review.size)} · from{" "}
                <code>{review.origin}</code>
              </p>
              <p>
                Depends on:{" "}
                {(review.info?.depends ?? []).length
                  ? (review.info?.depends ?? []).map((d) => <code key={d}>{d} </code>)
                  : "nothing listed"}
              </p>
              <p>
                SHA-256 <code>{review.sha256}</code>
              </p>
              {review.info.scripts.length > 0 ? (
                <Callout tone="warn" className="plan-warnings">
                  <div>
                    Install scripts run as root on every device this is installed on. Read them
                    first.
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
                    busy={working === "confirm"}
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
              {failure("review")}
            </div>
          </Card>
        </div>
      )}
      {admin && pending.length > 0 && (
        <p className="firmware-read">
          {pending.length} more package{pending.length > 1 ? "s" : ""} waiting for review:{" "}
          {pending.map((s) => (
            <Button
              variant="secondary"
              key={s.id}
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
      <Card
        icon={<PackageCheck size={16} aria-hidden="true" />}
        title={"Confirmed packages (" + confirmed.length + ")"}
        tone="blue"
        action={<RefreshButton onRefresh={loadSources} />}
      >
        {confirmed.length === 0 ? (
          <p className="empty-line">None yet.{admin ? " Add a package above." : ""}</p>
        ) : (
          <DataTable<(typeof confirmed)[number]>
            ariaLabel="Confirmed packages"
            rowKey={(s) => s.id}
            rows={confirmed}
            columns={[
              {
                key: "pkg",
                label: "Package",
                className: "pkg-name",
                render: (s) => (
                  <>
                    <b>{s.name}</b>
                    <small>
                      <span className="pkg-version">{s.version}</span> · {s.format} · {s.arch}
                    </small>
                  </>
                ),
              },
              {
                key: "from",
                label: "From",
                render: (s) =>
                  s.origin.startsWith("https://") ? (
                    <a href={s.origin} title={s.origin} target="_blank" rel="noreferrer">
                      {shortOrigin(s.origin)} <ExternalLink size={12} aria-hidden="true" />
                    </a>
                  ) : (
                    s.origin
                  ),
              },
              ...(admin
                ? [
                    {
                      key: "actions",
                      label: "",
                      className: "pkg-actions",
                      render: (s: (typeof confirmed)[number]) => (
                        <div className="pkg-buttons">
                          {s.origin.startsWith("https://github.com/") && (
                            <Button
                              variant="secondary"
                              busy={working === "check:" + s.id}
                              disabled={busy}
                              onClick={() => check(s)}
                            >
                              {working === "check:" + s.id ? "Checking…" : "Check for update"}
                            </Button>
                          )}
                          <Button
                            variant="secondary"
                            disabled={busy || !device}
                            title={device ? undefined : "Enroll a device first"}
                            onClick={() => openInstall(s)}
                          >
                            Install…
                          </Button>
                          <Button
                            variant="secondary"
                            className="row-action"
                            ariaLabel={"Delete " + s.name}
                            busy={working === "delete:" + s.id}
                            disabled={busy}
                            onClick={() => remove(s)}
                          >
                            <Trash2 size={14} />
                          </Button>
                        </div>
                      ),
                    },
                  ]
                : []),
            ]}
            rowExtra={(s) => {
              const note = notes[s.id];
              if (!note) return null;
              return (
                <tr className="pkg-note">
                  <td colSpan={admin ? 3 : 2}>
                    <Callout tone={note.tone}>
                      <span role="status">{note.text}</span>
                      {note.url && (
                        <Button
                          variant="secondary"
                          size="sm"
                          busy={working === "download:" + s.id}
                          disabled={busy}
                          onClick={() => addLink(note.url!, s.id)}
                        >
                          Download {note.tag} for review
                        </Button>
                      )}
                    </Callout>
                  </td>
                </tr>
              );
            }}
          />
        )}
      </Card>
      <Card
        className="software-gap"
        icon={<Cpu size={16} aria-hidden="true" />}
        tone="blue"
        title="On a device"
        subtitle="Installs from the sources above, and third-party packages that need reinstalling after a flash."
        action={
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
        }
      >
        {lastBatch ? (
          <p className="empty-line">
            <b>Last reinstall:</b>{" "}
            <span
              className={"job-" + (lastBatch.status === "stopped" ? "failed" : lastBatch.status)}
            >
              {installStatusLabel(lastBatch.status)}
            </span>{" "}
            · {lastBatch.completed} of {lastBatch.source_ids.length} installed ·{" "}
            {shortTime(lastBatch.created_at)}
            {lastBatch.detail && " · " + lastBatch.detail}
          </p>
        ) : (
          <p className="empty-line">
            {device
              ? "Showing installs and reinstalls for " + device.name + "."
              : "Enroll a device to manage extra packages on it."}
          </p>
        )}
      </Card>
      {pick && device && (
        <Modal
          title={"Install " + pick.name + " " + pick.version}
          onClose={busy ? undefined : closeInstall}
        >
          <Field label="Device">
            <Select
              ariaLabel="Device to install on"
              value={deviceId}
              disabled={busy}
              onChange={(id) => {
                setDeviceId(id);
                setTypedName("");
                setScriptsOk(false);
                setFailed(null);
              }}
              options={enrolled.map((d) => ({ value: d.id, label: d.name }))}
            />
          </Field>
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
          <Field label="Device name" help={"Type " + device.name + " to confirm."}>
            <TextInput placeholder={device.name} value={typedName} onChange={setTypedName} />
          </Field>
          {running && (
            <Callout tone="info">
              Another install is running on this device. Wait for it to end.
            </Callout>
          )}
          {failure("install")}
          <div className="modal-actions">
            <Button variant="secondary" disabled={busy} onClick={closeInstall}>
              Cancel
            </Button>
            <Button
              variant="primary"
              busy={working === "install"}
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
          </div>
        </Modal>
      )}
      {device && reinstalls.length > 0 && (
        <Card
          icon={<RotateCcw size={16} aria-hidden="true" />}
          tone="amber"
          title={"Needs reinstalling (" + reinstalls.length + ")"}
          subtitle="Nothing is reinstalled automatically."
          action={
            admin && fitting.length > 1 && !all ? (
              <Button
                variant="primary"
                size="sm"
                disabled={busy || running}
                onClick={() => {
                  setAll(true);
                  setFailed(null);
                  setTypedName("");
                  setScriptsOk(false);
                }}
              >
                Reinstall all ({fitting.length})…
              </Button>
            ) : undefined
          }
        >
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
                      onClick={() => openInstall(src)}
                    >
                      Install…
                    </Button>
                  ) : null;
                },
              },
            ]}
          />
        </Card>
      )}
      {all && device && (
        <div ref={(el) => el?.scrollIntoView({ block: "nearest" })}>
          <Card
            icon={<RotateCcw size={16} aria-hidden="true" />}
            tone="blue"
            title={"Reinstall " + fitting.length + " packages on " + device.name}
          >
            <div className="upgrade-body">
              <p>
                They are installed one after another, each with the same checks and hash
                verification as a single install. It stops at the first one that fails. Nothing is
                reinstalled until you confirm here.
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
                  busy={working === "reinstall"}
                  disabled={busy || running || typedName !== device.name || !scriptsOk}
                  onClick={reinstallAll}
                >
                  Reinstall all
                </Button>
                <Button variant="secondary" onClick={() => setAll(false)}>
                  Cancel
                </Button>
              </div>
              {failure("reinstall")}
            </div>
          </Card>
        </div>
      )}
      <div ref={installsRef}>
        <Card
          icon={<PackageCheck size={16} aria-hidden="true" />}
          tone="slate"
          title={"Installs on " + (device?.name ?? "this device") + " (" + installs.length + ")"}
        >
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
                      {installStatusLabel(i.status, i.step)}
                    </span>{" "}
                    · {shortTime(i.created_at)}
                    {i.detail && " · " + i.detail}
                  </p>
                  {i.status !== "running" && i.checks.length > 0 && (
                    <ul className="check-list">
                      {i.checks.map((c) => (
                        <li key={c.name}>
                          <span className={"drift-tag check-" + c.status}>
                            {installStatusLabel(c.status)}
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
        </Card>
      </div>
      {dialog}
    </div>
  );
}

function fetchUpload(form: FormData) {
  return apiFetch("/api/package-sources", "POST", form);
}
