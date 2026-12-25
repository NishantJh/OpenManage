import { useEffect, useState } from "react";
import { apiJSON } from "../api";
import { readDevice, useReadOnOpen } from "../liveRead";
import type { DeviceService, DeviceStatusSnapshot, DeviceTasks } from "../types";
import {
  Button,
  Callout,
  Card,
  Checkbox,
  DataTable,
  Field,
  Modal,
  StatusPill,
  TextArea,
  TextInput,
  timeAgo,
  useConfirm,
  Loading,
} from "./ui";

// StartupCard is Settings > Startup (LuCI System > Startup): which services start at boot, and
// the local startup script (/etc/rc.local) that runs once at the end of every boot. Expert only.
export default function StartupCard({
  deviceId,
  deviceName,
  role,
}: {
  deviceId: string;
  deviceName: string;
  role: string;
}) {
  const base = "/api/devices/" + encodeURIComponent(deviceId);
  const admin = role === "admin";
  const [services, setServices] = useState<DeviceService[]>([]);
  const [tasks, setTasks] = useState<DeviceTasks | null>(null);
  const [readAt, setReadAt] = useState("");
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [editor, setEditor] = useState<{ text: string; hash: string } | null>(null);
  const { confirm, dialog } = useConfirm();

  // Both stored copies must load before the age check decides on a live read.
  const [storedFor, setStoredFor] = useState("");
  useEffect(() => {
    let live = true;
    const services = apiJSON<DeviceStatusSnapshot>(
      base + "/status",
      "GET",
      undefined,
      "Could not load services",
    )
      .then((d) => {
        if (!live) return;
        setServices(d.services ?? []);
        setReadAt(d.read_at);
      })
      .catch(() => live && setServices([]));
    const script = apiJSON<DeviceTasks>(
      base + "/tasks",
      "GET",
      undefined,
      "Could not load the startup script",
    )
      .then((d) => live && setTasks(d))
      .catch(() => live && setTasks(null));
    void Promise.all([services, script]).then(() => live && setStoredFor(base));
    return () => {
      live = false;
    };
  }, [base]);

  async function readAll() {
    setBusy("read");
    setError("");
    try {
      const [st, tk] = await Promise.all([
        readDevice<DeviceStatusSnapshot>(base + "/status/read", "Could not read the device"),
        readDevice<DeviceTasks>(base + "/tasks/read", "Could not read the startup script"),
      ]);
      setServices(st.services ?? []);
      setReadAt(st.read_at);
      setTasks(tk);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not read the device");
    } finally {
      setBusy("");
    }
  }

  // The older of the two stored copies decides.
  const oldest = readAt && tasks && readAt < tasks.read_at ? readAt : tasks?.read_at;
  useReadOnOpen(base, storedFor === base, readAt ? oldest : undefined, role, readAll);

  async function toggle(s: DeviceService) {
    const action = s.enabled ? "disable" : "enable";
    if (action === "disable") {
      const ok = await confirm({
        title: `Turn off ${s.name} at boot?`,
        body: "It will not start the next time the device restarts. It keeps running until then.",
        confirmLabel: "Turn off",
        danger: true,
      });
      if (!ok) return;
    }
    setBusy(s.name);
    setError("");
    try {
      const out = await apiJSON<{ service: DeviceService | null }>(
        base + "/services",
        "POST",
        { name: s.name, action },
        `Could not ${action} ${s.name}`,
      );
      const next = out.service;
      if (next) setServices((list) => list.map((x) => (x.name === next.name ? next : x)));
    } catch (e) {
      setError(e instanceof Error ? e.message : `Could not ${action} ${s.name}`);
    } finally {
      setBusy("");
    }
  }

  async function openEditor() {
    setBusy("edit");
    setError("");
    try {
      const out = await apiJSON<{ exists: boolean; content: string; hash: string }>(
        base + "/tasks/startup/read",
        "POST",
        {},
        "Could not read the startup script",
      );
      setEditor({ text: out.exists ? out.content : DEFAULT_RC_LOCAL, hash: out.hash });
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not read the startup script");
    } finally {
      setBusy("");
    }
  }

  const startup = tasks?.startup;
  return (
    <>
      {dialog}
      <Card
        title="Services at boot"
        subtitle="Programs the device starts every time it powers on."
        action={
          <Button
            busy={busy === "read"}
            size="sm"
            variant="secondary"
            disabled={busy !== ""}
            onClick={() => readAll()}
          >
            {busy === "read" ? "Reading…" : "Read now"}
          </Button>
        }
      >
        {error && <Callout tone="warn">{error}</Callout>}
        {services.length === 0 ? (
          <p className="empty-line">
            {busy === "read" ? (
              <Loading label="Reading the services…" />
            ) : (
              "No services read yet. Press Read now."
            )}
          </p>
        ) : (
          <>
            {readAt && !readAt.startsWith("0001") && (
              <p className="field-help">
                Last read {timeAgo(readAt)}. Start, stop and restart are in Status, under Services.
              </p>
            )}
            <DataTable
              ariaLabel="Services at boot"
              columns={[
                { key: "name", label: "Service" },
                {
                  key: "enabled",
                  label: "At boot",
                  render: (r: DeviceService) => (
                    <StatusPill tone={r.enabled ? "ok" : "mute"}>
                      {r.enabled ? "Starts" : "Off"}
                    </StatusPill>
                  ),
                },
                ...(admin
                  ? [
                      {
                        key: "actions",
                        label: "",
                        render: (r: DeviceService) =>
                          r.locked || (r.name === "firewall" && r.enabled) ? (
                            <small>Kept on so the device stays reachable</small>
                          ) : (
                            <Button
                              busy={r.enabled}
                              size="sm"
                              variant="secondary"
                              disabled={busy !== ""}
                              onClick={() => toggle(r)}
                            >
                              {busy === r.name
                                ? r.enabled
                                  ? "Turning off…"
                                  : "Turning on…"
                                : r.enabled
                                  ? "Turn off at boot"
                                  : "Start at boot"}
                            </Button>
                          ),
                      },
                    ]
                  : []),
              ]}
              rows={services}
              rowKey={(r) => r.name}
            />
          </>
        )}
      </Card>
      <Card
        title="Startup script"
        subtitle="Commands the device runs once at the end of every boot (/etc/rc.local)."
        action={
          admin ? (
            <Button
              busy={busy === "edit"}
              size="sm"
              variant="primary"
              disabled={busy !== ""}
              onClick={() => openEditor()}
            >
              {busy === "edit" ? "Reading…" : "Edit script"}
            </Button>
          ) : undefined
        }
      >
        {!startup || startup.hash === "" ? (
          <p className="empty-line">
            {tasks && !tasks.read_at.startsWith("0001") ? (
              "This device has no startup script yet. Edit script creates one."
            ) : busy === "read" ? (
              <Loading label="Reading the script…" />
            ) : (
              "Not read yet. Press Read now."
            )}
          </p>
        ) : (
          <p className="field-help">
            {startup.size} bytes. Last read {timeAgo(tasks!.read_at)}. Commands run as root, after
            all services have started.
          </p>
        )}
      </Card>
      {editor && (
        <StartupEditor
          base={base}
          deviceName={deviceName}
          initial={editor}
          onClose={() => setEditor(null)}
          onSaved={(t) => {
            setTasks(t);
            setEditor(null);
          }}
        />
      )}
    </>
  );
}

const DEFAULT_RC_LOCAL =
  "# Put your custom commands here that should be executed once\n# the system init finished. By default this file does nothing.\n\nexit 0\n";

function StartupEditor({
  base,
  deviceName,
  initial,
  onClose,
  onSaved,
}: {
  base: string;
  deviceName: string;
  initial: { text: string; hash: string };
  onClose: () => void;
  onSaved: (t: DeviceTasks) => void;
}) {
  const [text, setText] = useState(initial.text);
  const [typed, setTyped] = useState("");
  const [ack, setAck] = useState(false);
  const [needAck, setNeedAck] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const changed = text !== initial.text;
  async function save() {
    setBusy(true);
    setError("");
    try {
      const out = await apiJSON<{ tasks: DeviceTasks }>(
        base + "/tasks/startup",
        "POST",
        { content: text, expect_hash: initial.hash, confirm_name: typed, ack_risks: ack },
        "Could not save the startup script",
      );
      onSaved(out.tasks);
    } catch (e) {
      if ((e as { status?: number }).status === 422) setNeedAck(true);
      setError(e instanceof Error ? e.message : "Could not save the startup script");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Modal
      title="Edit the startup script"
      subtitle="Runs as root at the end of every boot."
      onClose={onClose}
      wide
    >
      <form
        className="acct-sec"
        onSubmit={(e) => {
          e.preventDefault();
          if (changed && typed === deviceName && (!needAck || ack) && !busy) void save();
        }}
      >
        <Callout tone="warn">
          A command here that never finishes stops the device finishing its start-up. End
          long-running commands with <code>&amp;</code> to run them in the background. The device
          checks the script's syntax first and keeps the old one as a backup. It first runs at the
          next restart.
        </Callout>
        <TextArea
          ariaLabel="Startup script"
          value={text}
          onChange={setText}
          rows={14}
          spellCheck={false}
        />
        <Field
          label={
            <>
              Type <code>{deviceName}</code> to confirm
            </>
          }
        >
          <TextInput value={typed} onChange={setTyped} autoComplete="off" />
        </Field>
        {needAck && (
          <Checkbox
            checked={ack}
            onChange={setAck}
            label="I understand this could stop the device starting or lock me out"
          />
        )}
        {error && <Callout tone="warn">{error}</Callout>}
        <div className="modal-actions">
          <Button variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button
            busy={busy}
            variant="primary"
            type="submit"
            disabled={busy || !changed || typed !== deviceName || (needAck && !ack)}
          >
            {busy ? "Saving…" : "Save script"}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
