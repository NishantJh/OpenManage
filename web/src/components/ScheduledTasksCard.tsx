import { useEffect, useState } from "react";
import { Clock, Pencil, Plus, Trash2 } from "lucide-react";
import { apiJSON } from "../api";
import { readDevice, useReadOnOpen } from "../liveRead";
import type {
  CronChange,
  CronKind,
  CronTask,
  DeviceService,
  DeviceStatusSnapshot,
  DeviceTasks,
} from "../types";
import {
  Button,
  Callout,
  Card,
  Checkbox,
  DataTable,
  Field,
  Modal,
  Select,
  StatusPill,
  TextArea,
  TextInput,
  timeAgo,
  useConfirm,
  Loading,
} from "./ui";
import {
  buildCron,
  defaultSchedule,
  describeCron,
  parseCron,
  scheduleProblem,
  weekdayNames,
  type Frequency,
  type ScheduleForm,
} from "../settings/cronBuilder";

const notRead = (t: DeviceTasks | null) => !t || t.read_at.startsWith("0001");

function describeTask(t: CronTask): string {
  switch (t.kind) {
    case "service":
      return `${t.action ? t.action[0].toUpperCase() + t.action.slice(1) : "Run"} the ${t.name} service`;
    case "script":
      return `Run the script ${t.path}`;
    case "reboot":
      return "Restart the device";
    default:
      return t.command;
  }
}

type FormState = {
  id: string;
  label: string;
  kind: CronKind;
  name: string;
  action: string;
  path: string;
  command: string;
  schedule: ScheduleForm;
};

function emptyForm(): FormState {
  return {
    id: "",
    label: "",
    kind: "service",
    name: "",
    action: "restart",
    path: "",
    command: "",
    schedule: { ...defaultSchedule },
  };
}

function formFrom(t: CronTask): FormState {
  return {
    id: t.id,
    label: t.label,
    kind: t.kind,
    name: t.name ?? "",
    action: t.action || "restart",
    path: t.path ?? "",
    command: t.kind === "custom" ? t.command : "",
    schedule: parseCron(t.schedule),
  };
}

// ScheduledTasksCard is Settings > Scheduled tasks (LuCI System > Scheduled Tasks). Simple mode
// builds a task from a service action, a script found on the device, or a restart. Expert mode
// adds a custom command and a text editor for the whole list.
export default function ScheduledTasksCard({
  deviceId,
  deviceName,
  role,
  simple,
}: {
  deviceId: string;
  deviceName: string;
  role: string;
  simple: boolean;
}) {
  const base = "/api/devices/" + encodeURIComponent(deviceId);
  const admin = role === "admin";
  const [tasks, setTasks] = useState<DeviceTasks | null>(null);
  const [services, setServices] = useState<DeviceService[]>([]);
  const [busy, setBusy] = useState(false);
  const [storedFor, setStoredFor] = useState("");
  const [error, setError] = useState("");
  const [form, setForm] = useState<FormState | null>(null);
  const [rawText, setRawText] = useState<{ text: string; hash: string } | null>(null);
  const { confirm, dialog } = useConfirm();

  useEffect(() => {
    let live = true;
    apiJSON<DeviceTasks>(base + "/tasks", "GET", undefined, "Could not load scheduled tasks")
      .then((d) => live && setTasks(d))
      .catch(() => live && setTasks(null))
      .finally(() => live && setStoredFor(base));
    apiJSON<DeviceStatusSnapshot>(base + "/status", "GET", undefined, "Could not load services")
      .then((d) => live && setServices(d.services ?? []))
      .catch(() => live && setServices([]));
    return () => {
      live = false;
    };
  }, [base]);

  async function readLive(): Promise<DeviceTasks | null> {
    setBusy(true);
    setError("");
    try {
      // The Add-task form offers services, so read them in the same press; a failure here
      // only leaves the service list as it was.
      const [t, st] = await Promise.all([
        readDevice<DeviceTasks>(base + "/tasks/read", "Could not read the device"),
        readDevice<DeviceStatusSnapshot>(base + "/status/read", "Could not read services").catch(
          () => null,
        ),
      ]);
      setTasks(t);
      if (st) setServices(st.services ?? []);
      return t;
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not read the device");
      return null;
    } finally {
      setBusy(false);
    }
  }

  useReadOnOpen(base, storedFor === base, tasks?.read_at, role, readLive);

  async function edit(t: CronTask) {
    // The stored list masks secrets, so an edit starts from a fresh read of the device.
    const live = await readLive();
    const fresh = live?.cron.find((x) => x.id === t.id);
    if (live && !fresh) setError("That task changed on the device. The list was refreshed.");
    if (fresh) setForm(formFrom(fresh));
  }

  async function remove(t: CronTask) {
    const ok = await confirm({
      title: "Remove this task?",
      body: `${describeCron(t.schedule)}: ${t.label || describeTask(t)}. It stops running. The list is backed up on the device first.`,
      confirmLabel: "Remove",
      danger: true,
    });
    if (!ok) return;
    setBusy(true);
    setError("");
    try {
      setTasks(
        await apiJSON<DeviceTasks>(
          base + "/tasks/cron",
          "POST",
          { op: "delete", id: t.id } satisfies CronChange,
          "Could not remove the task",
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not remove the task");
    } finally {
      setBusy(false);
    }
  }

  async function openRaw() {
    const live = await readLive();
    if (live) setRawText({ text: live.cron_raw ?? "", hash: live.cron_hash ?? "" });
  }

  const svc = tasks?.cron_service;
  const rows = tasks?.cron ?? [];
  return (
    <>
      {dialog}
      <Card
        title="Scheduled tasks"
        subtitle="Things the device does by itself at a set time. Times are the device's clock."
        action={
          <span className="row-actions">
            <Button
              busy={busy}
              size="sm"
              variant="secondary"
              disabled={busy}
              onClick={() => readLive()}
            >
              {busy ? "Reading…" : "Read now"}
            </Button>
            {admin && (
              <Button
                size="sm"
                variant="primary"
                icon={<Plus size={15} />}
                disabled={busy || notRead(tasks)}
                onClick={() => setForm(emptyForm())}
              >
                Add a task
              </Button>
            )}
          </span>
        }
      >
        {error && <Callout tone="warn">{error}</Callout>}
        {notRead(tasks) ? (
          <p className="empty-line">
            {busy ? (
              <Loading label="Reading what this device runs on a schedule…" />
            ) : (
              "Nothing read yet. Read now shows what this device runs on a schedule."
            )}
          </p>
        ) : (
          <>
            <p className="field-help">
              Last read {timeAgo(tasks!.read_at)}.{svc?.clock ? ` Device clock: ${svc.clock}.` : ""}{" "}
              {svc &&
                !svc.present &&
                "This device has no task scheduler (cron), so tasks cannot run."}
              {svc?.present &&
                !svc.running &&
                " The scheduler is stopped. Saving a task turns it on."}
            </p>
            <DataTable
              ariaLabel="Scheduled tasks"
              columns={[
                {
                  key: "schedule",
                  label: "When",
                  render: (r: CronTask) => (
                    <span>
                      {describeCron(r.schedule)}
                      {!simple && (
                        <small>
                          {" "}
                          <code>{r.schedule}</code>
                        </small>
                      )}
                    </span>
                  ),
                },
                {
                  key: "command",
                  label: "What it does",
                  render: (r: CronTask) => (
                    <span>
                      {r.label ? <b>{r.label}</b> : null}
                      {r.label ? <br /> : null}
                      {r.kind === "custom" && !r.managed_by ? (
                        <code>{r.command}</code>
                      ) : r.managed_by ? (
                        "Wi-Fi schedule switch"
                      ) : (
                        describeTask(r)
                      )}
                    </span>
                  ),
                },
                ...(admin
                  ? [
                      {
                        key: "actions",
                        label: "",
                        render: (r: CronTask) =>
                          r.managed_by ? (
                            <StatusPill tone="mute">Managed by {r.managed_by}</StatusPill>
                          ) : (
                            <span className="row-actions">
                              <Button
                                size="sm"
                                variant="secondary"
                                icon={<Pencil size={14} />}
                                disabled={busy}
                                onClick={() => edit(r)}
                              >
                                Edit
                              </Button>
                              <Button
                                size="sm"
                                variant="secondary"
                                icon={<Trash2 size={14} />}
                                disabled={busy}
                                onClick={() => remove(r)}
                              >
                                Remove
                              </Button>
                            </span>
                          ),
                      },
                    ]
                  : []),
              ]}
              rows={rows}
              rowKey={(r) => r.id}
              empty="No tasks yet. Add one to restart a service, run a script or restart the device on a schedule."
            />
            {!simple && admin && (
              <p>
                <Button size="sm" variant="secondary" disabled={busy} onClick={() => openRaw()}>
                  Edit the whole list as text
                </Button>
              </p>
            )}
          </>
        )}
      </Card>
      {form && (
        <TaskModal
          base={base}
          deviceName={deviceName}
          simple={simple}
          initial={form}
          services={services}
          scripts={tasks?.scripts ?? []}
          clock={svc?.clock ?? ""}
          onClose={() => setForm(null)}
          onSaved={(t) => {
            setTasks(t);
            setForm(null);
          }}
        />
      )}
      {rawText && (
        <RawModal
          base={base}
          deviceName={deviceName}
          initial={rawText}
          onClose={() => setRawText(null)}
          onSaved={(t) => {
            setTasks(t);
            setRawText(null);
          }}
        />
      )}
    </>
  );
}

const freqOptions: { value: Frequency; label: string }[] = [
  { value: "minutes", label: "Every few minutes" },
  { value: "hourly", label: "Every hour" },
  { value: "daily", label: "Every day" },
  { value: "weekly", label: "On certain days of the week" },
  { value: "monthly", label: "Once a month" },
  { value: "custom", label: "Custom (five-part schedule)" },
];

function TaskModal({
  base,
  deviceName,
  simple,
  initial,
  services,
  scripts,
  clock,
  onClose,
  onSaved,
}: {
  base: string;
  deviceName: string;
  simple: boolean;
  initial: FormState;
  services: DeviceService[];
  scripts: string[];
  clock: string;
  onClose: () => void;
  onSaved: (t: DeviceTasks) => void;
}) {
  const [f, setF] = useState<FormState>(initial);
  const [typed, setTyped] = useState("");
  const [ack, setAck] = useState(false);
  const [needAck, setNeedAck] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const isNew = !initial.id;
  const sched = f.schedule;
  const cron = buildCron(sched);
  const customProblem = sched.freq === "custom" ? scheduleProblem(sched.custom) : "";
  const kinds: { value: CronKind; label: string }[] = [
    { value: "service", label: "Restart or start a service" },
    { value: "script", label: "Run a script on the device" },
    { value: "reboot", label: "Restart the device" },
    ...(!simple || f.kind === "custom"
      ? [{ value: "custom" as CronKind, label: "Run a custom command" }]
      : []),
  ];
  const serviceOptions = services.filter(
    (s) => !s.locked || f.action === "start" || f.action === "reload",
  );
  const set = (p: Partial<FormState>) => setF((x) => ({ ...x, ...p }));
  const setSched = (p: Partial<ScheduleForm>) =>
    setF((x) => ({ ...x, schedule: { ...x.schedule, ...p } }));
  const custom = f.kind === "custom";
  const ready =
    !customProblem &&
    (f.kind === "service"
      ? f.name !== ""
      : f.kind === "script"
        ? f.path !== ""
        : f.kind === "custom"
          ? f.command.trim() !== ""
          : true) &&
    (!custom || typed === deviceName) &&
    (!needAck || ack);

  async function save() {
    setBusy(true);
    setError("");
    const body: CronChange = {
      op: isNew ? "add" : "update",
      id: initial.id || undefined,
      schedule: cron,
      kind: f.kind,
      name: f.kind === "service" ? f.name : undefined,
      action: f.kind === "service" ? f.action : undefined,
      path: f.kind === "script" ? f.path : undefined,
      command: custom ? f.command : undefined,
      label: f.label,
      confirm_name: custom ? typed : undefined,
      ack_risks: ack,
    };
    try {
      onSaved(
        await apiJSON<DeviceTasks>(base + "/tasks/cron", "POST", body, "Could not save the task"),
      );
    } catch (e) {
      if ((e as { status?: number }).status === 422) setNeedAck(true);
      setError(e instanceof Error ? e.message : "Could not save the task");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Modal
      title={isNew ? "Add a scheduled task" : "Edit this task"}
      subtitle="The device keeps a copy of the old list, so a failed change is undone."
      onClose={onClose}
      wide
    >
      <form
        className="acct-sec"
        onSubmit={(e) => {
          e.preventDefault();
          if (ready && !busy) void save();
        }}
      >
        <Field label="Name (optional)" help="Shown in this list. Letters, numbers and spaces.">
          <TextInput value={f.label} onChange={(v) => set({ label: v })} maxLength={60} />
        </Field>
        <Select
          label="What should it do?"
          value={f.kind}
          onChange={(v) => set({ kind: v })}
          options={kinds}
        />
        {f.kind === "service" && (
          <>
            <Select
              label="Service"
              value={f.name}
              onChange={(v) => set({ name: v })}
              options={[
                {
                  value: "",
                  label: services.length
                    ? "Choose a service"
                    : "No services read yet. Press Read now.",
                },
                ...serviceOptions.map((s) => ({ value: s.name, label: s.name })),
              ]}
            />
            <Select
              label="Action"
              value={f.action}
              onChange={(v) => set({ action: v })}
              options={[
                { value: "restart", label: "Restart" },
                { value: "start", label: "Start" },
                { value: "stop", label: "Stop" },
                { value: "reload", label: "Reload its settings" },
              ]}
              help="Network, SSH and the firewall cannot be stopped from here, so a task cannot lock you out."
            />
          </>
        )}
        {f.kind === "script" && (
          <Select
            label="Script"
            value={f.path}
            onChange={(v) => set({ path: v })}
            options={[
              { value: "", label: scripts.length ? "Choose a script" : "No scripts found" },
              ...scripts.map((p) => ({ value: p, label: p })),
            ]}
            help="Executable files in /root, /usr/local/bin, /etc/scripts and /opt. Put a script there and press Read now to see it."
          />
        )}
        {f.kind === "reboot" && (
          <Callout tone="warn">
            The device goes offline for a few minutes each time this runs.
          </Callout>
        )}
        {custom && (
          <Field label="Command" help="One line, run as root. It cannot contain #.">
            <TextInput value={f.command} onChange={(v) => set({ command: v })} maxLength={400} />
          </Field>
        )}
        <Select
          label="How often?"
          value={sched.freq}
          onChange={(v) => setSched({ freq: v })}
          options={freqOptions.filter(
            (o) => o.value !== "custom" || !simple || sched.freq === "custom",
          )}
        />
        {sched.freq === "minutes" && (
          <Field label="Every how many minutes (1 to 59)">
            <TextInput
              type="number"
              min={1}
              max={59}
              value={String(sched.every)}
              onChange={(v) => setSched({ every: Number(v) || 1 })}
            />
          </Field>
        )}
        {sched.freq === "hourly" && (
          <Field label="Minutes past the hour (0 to 59)">
            <TextInput
              type="number"
              min={0}
              max={59}
              value={String(sched.minute)}
              onChange={(v) => setSched({ minute: Number(v) || 0 })}
            />
          </Field>
        )}
        {(sched.freq === "daily" || sched.freq === "weekly" || sched.freq === "monthly") && (
          <Field label="At what time?">
            <TextInput type="time" value={sched.time} onChange={(v) => setSched({ time: v })} />
          </Field>
        )}
        {sched.freq === "weekly" && (
          <div className="ui-field">
            <span className="ui-field-label">On which days?</span>
            <div className="row-actions">
              {weekdayNames.map((n, i) => (
                <Checkbox
                  key={n}
                  label={n.slice(0, 3)}
                  checked={sched.days.includes(i)}
                  onChange={(on) =>
                    setSched({ days: on ? [...sched.days, i] : sched.days.filter((d) => d !== i) })
                  }
                />
              ))}
            </div>
          </div>
        )}
        {sched.freq === "monthly" && (
          <Field label="On which day of the month (1 to 28)">
            <TextInput
              type="number"
              min={1}
              max={28}
              value={String(sched.dom)}
              onChange={(v) => setSched({ dom: Number(v) || 1 })}
            />
          </Field>
        )}
        {sched.freq === "custom" && (
          <Field
            label="Schedule"
            help="Minute, hour, day, month, weekday. Example: 0 9-17 * * 1-5 is every hour from 9 to 17 on weekdays."
          >
            <TextInput
              value={sched.custom}
              onChange={(v) => setSched({ custom: v })}
              invalid={Boolean(customProblem)}
            />
          </Field>
        )}
        {customProblem && <Callout tone="warn">{customProblem}</Callout>}
        {!customProblem && (
          <p className="field-help">
            <Clock size={13} /> {describeCron(cron)}
            {clock ? ` (device clock now ${clock})` : ""}. {!simple && <code>{cron}</code>}
          </p>
        )}
        {custom && (
          <Field
            label={
              <>
                Type <code>{deviceName}</code> to confirm
              </>
            }
          >
            <TextInput value={typed} onChange={setTyped} autoComplete="off" />
          </Field>
        )}
        {needAck && (
          <Checkbox
            checked={ack}
            onChange={setAck}
            label="I understand this could lock me out of the device"
          />
        )}
        {error && <Callout tone="warn">{error}</Callout>}
        <div className="modal-actions">
          <Button variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button busy={busy} variant="primary" type="submit" disabled={busy || !ready}>
            {busy ? "Saving…" : isNew ? "Add task" : "Save task"}
          </Button>
        </div>
      </form>
    </Modal>
  );
}

function RawModal({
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
  async function save() {
    setBusy(true);
    setError("");
    try {
      onSaved(
        await apiJSON<DeviceTasks>(
          base + "/tasks/cron",
          "POST",
          {
            op: "raw",
            raw: text,
            expect_hash: initial.hash,
            confirm_name: typed,
            ack_risks: ack,
          } satisfies CronChange,
          "Could not save the list",
        ),
      );
    } catch (e) {
      if ((e as { status?: number }).status === 422) setNeedAck(true);
      setError(e instanceof Error ? e.message : "Could not save the list");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Modal
      title="Edit the task list as text"
      subtitle="One task per line: minute hour day month weekday command. Lines starting with # are notes."
      onClose={onClose}
      wide
    >
      <form
        className="acct-sec"
        onSubmit={(e) => {
          e.preventDefault();
          if (typed === deviceName && (!needAck || ack) && !busy) void save();
        }}
      >
        <TextArea
          ariaLabel="Task list"
          value={text}
          onChange={setText}
          rows={12}
          spellCheck={false}
        />
        <p className="field-help">
          The device checks that this is the same list you read. The old list is kept on the device
          and put back if the new one is not saved correctly. Lines for the Wi-Fi schedule are kept
          as they are; leave them in.
        </p>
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
            label="I understand this could lock me out of the device"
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
            disabled={busy || typed !== deviceName || (needAck && !ack)}
          >
            {busy ? "Saving…" : "Save list"}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
