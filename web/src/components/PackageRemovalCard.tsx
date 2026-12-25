import { useCallback, useEffect, useState } from "react";
import { startPoll } from "../useApi";
import { PackageMinus } from "lucide-react";
import { apiJSON } from "../api";
import type { PackageRemovalJob, Role } from "../types";
import { askAdminPassword } from "./AdminPasswordPrompt";
import {
  Button,
  Callout,
  Card,
  Checkbox,
  DataTable,
  Disclosure,
  Field,
  ListRow,
  Modal,
  Stepper,
  StatusPill,
  TextInput,
  timeAgo,
  Loading,
} from "./ui";

const stepIndex = (step: string) =>
  step.startsWith("removing") ? 1 : step.startsWith("verifying") ? 2 : 0;
const resultPill = (s: PackageRemovalJob["status"]) =>
  s === "done" ? (
    <StatusPill tone="ok">Removed</StatusPill>
  ) : s === "failed" ? (
    <StatusPill tone="bad">Failed</StatusPill>
  ) : (
    <StatusPill tone="info">Running</StatusPill>
  );

// Firmware step 5c screen: remove one package you installed. The server only allows packages
// marked user-installed, never protected ones, and asks for the package name, the device name,
// an acknowledgement and the administrator's password.
export default function PackageRemovalCard({
  deviceId,
  deviceName,
  role,
  packages,
  onRemoved,
}: {
  deviceId: string;
  deviceName: string;
  role: Role;
  packages: { name: string; version: string }[];
  onRemoved: () => void;
}) {
  const isAdmin = role === "admin";
  const [jobs, setJobs] = useState<PackageRemovalJob[]>([]);
  const [target, setTarget] = useState<string | null>(null);
  const running = jobs.some((j) => j.status === "running");

  const load = useCallback(async () => {
    try {
      setJobs(
        await apiJSON<PackageRemovalJob[]>(
          "/api/devices/" + deviceId + "/package-removals",
          "GET",
          undefined,
          "Could not load recent removals",
        ),
      );
    } catch {
      /* the list is a convenience; the card still works */
    }
  }, [deviceId]);
  useEffect(() => {
    setJobs([]);
    void load();
  }, [load]);
  useEffect(() => {
    if (!running) return;
    return startPoll(() => void load(), 2000);
  }, [running, load]);

  const runningName = jobs.find((j) => j.status === "running")?.name;
  return (
    <Card
      icon={<PackageMinus size={16} />}
      tone="orange"
      title="Software you installed"
      subtitle="Packages added after the firmware. You can remove them one at a time. Packages that came with the firmware are never offered."
    >
      <div className="ui-stack">
        {packages.length === 0 ? (
          <p className="muted">
            Nothing to remove. Everything on this device came with the firmware.
          </p>
        ) : (
          packages.map((p) => (
            <ListRow
              key={p.name}
              icon={<PackageMinus size={16} />}
              tone="orange"
              title={p.name}
              subtitle={p.version ? <code>{p.version}</code> : undefined}
              action={
                runningName === p.name ? (
                  <StatusPill tone="info">
                    <Loading label="Removing…" />
                  </StatusPill>
                ) : isAdmin ? (
                  <Button size="sm" disabled={running} onClick={() => setTarget(p.name)}>
                    Remove
                  </Button>
                ) : undefined
              }
            />
          ))
        )}
        {!isAdmin && packages.length > 0 && (
          <p className="muted">An administrator can remove packages.</p>
        )}
        {jobs.length > 0 && (
          <Disclosure title="Recent removals" count={jobs.length}>
            <DataTable<PackageRemovalJob>
              ariaLabel="Recent package removals"
              rowKey={(j) => j.id}
              rows={jobs}
              columns={[
                { key: "name", label: "Package", render: (j) => <code>{j.name}</code> },
                { key: "status", label: "Result", render: (j) => resultPill(j.status) },
                {
                  key: "when",
                  label: "When",
                  render: (j) => timeAgo(j.finished_at ?? j.created_at),
                },
                { key: "detail", label: "Detail", render: (j) => j.detail || "" },
              ]}
            />
          </Disclosure>
        )}
      </div>
      {target && (
        <RemoveDialog
          deviceId={deviceId}
          deviceName={deviceName}
          pkg={target}
          onClose={() => setTarget(null)}
          onFinished={() => {
            void load();
            onRemoved();
          }}
        />
      )}
    </Card>
  );
}

function RemoveDialog({
  deviceId,
  deviceName,
  pkg,
  onClose,
  onFinished,
}: {
  deviceId: string;
  deviceName: string;
  pkg: string;
  onClose: () => void;
  onFinished: () => void;
}) {
  const [typedPkg, setTypedPkg] = useState(""),
    [typedName, setTypedName] = useState(""),
    [ack, setAck] = useState(false);
  const [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [job, setJob] = useState<PackageRemovalJob | null>(null);
  const ready = typedPkg === pkg && typedName === deviceName && ack;

  async function start() {
    const password = await askAdminPassword(
      "Removing " + pkg + " runs its removal script as root on " + deviceName + ".",
    );
    if (!password) return;
    setBusy(true);
    setError("");
    try {
      setJob(
        await apiJSON<PackageRemovalJob>(
          "/api/devices/" + deviceId + "/package-removals",
          "POST",
          {
            package_name: pkg,
            confirm_package_name: typedPkg,
            confirm_name: typedName,
            apply_now: true,
            acknowledge_scripts: ack,
            admin_password: password,
          },
          "Could not start the removal",
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not start the removal");
    } finally {
      setBusy(false);
    }
  }

  const jobId = job?.id,
    jobStatus = job?.status;
  useEffect(() => {
    if (jobId === undefined || jobStatus !== "running") return;
    let live = true;
    const stop = startPoll(() => {
      apiJSON<PackageRemovalJob[]>(
        "/api/devices/" + deviceId + "/package-removals",
        "GET",
        undefined,
        "Could not read the removal",
      )
        .then((list) => {
          const j = list.find((x) => x.id === jobId);
          if (live && j) {
            setJob(j);
            if (j.status !== "running") onFinished();
          }
        })
        .catch(() => {
          /* try again on the next tick */
        });
    }, 2000);
    return () => {
      live = false;
      stop();
    };
  }, [jobId, jobStatus, deviceId]);

  const title = "Remove " + pkg + " from " + deviceName + "?";
  if (job) {
    const at = stepIndex(job.step);
    return (
      <Modal title={title} onClose={onClose}>
        <div className="ui-stack">
          {job.status === "running" && (
            <>
              <Stepper
                steps={["Checking the device", "Removing", "Checking the result"].map(
                  (label, i) => ({
                    label,
                    state:
                      i < at
                        ? ("done" as const)
                        : i === at
                          ? ("current" as const)
                          : ("next" as const),
                  }),
                )}
              />
              <p className="muted">
                You can close this. The removal keeps going and the card shows the result.
              </p>
            </>
          )}
          {job.status === "done" && (
            <Callout tone="ok">
              {pkg} is gone from {deviceName}.
            </Callout>
          )}
          {job.status === "failed" && (
            <Callout tone="error" title="The removal failed">
              {job.detail && <p>{job.detail}</p>}
              {job.checks
                .filter((c) => c.status === "failed")
                .map((c) => (
                  <p key={c.name}>
                    {c.name}: {c.detail}
                  </p>
                ))}
            </Callout>
          )}
          <div className="ui-confirm-actions">
            <Button variant={job.status === "running" ? "ghost" : "primary"} onClick={onClose}>
              Close
            </Button>
          </div>
        </div>
      </Modal>
    );
  }
  return (
    <Modal title={title} onClose={onClose}>
      <div className="ui-stack">
        <Callout tone="warn">
          This removes <b>{pkg}</b> from <b>{deviceName}</b> now. Its removal script runs as root on
          the device. There is no undo: to get it back, install it again from Extra packages.
          Settings it added may stay on the device.
        </Callout>
        <p className="muted">
          If another package still needs it, nothing is removed and we tell you which one.
        </p>
        <Field label="Type the package name to confirm" htmlFor="rm-pkg">
          <TextInput
            id="rm-pkg"
            value={typedPkg}
            onChange={setTypedPkg}
            placeholder={pkg}
            autoComplete="off"
          />
        </Field>
        <Field label="Type the device name to confirm" htmlFor="rm-dev">
          <TextInput
            id="rm-dev"
            value={typedName}
            onChange={setTypedName}
            placeholder={deviceName}
            autoComplete="off"
          />
        </Field>
        <Checkbox
          checked={ack}
          onChange={setAck}
          label={"I understand its removal script runs as root on " + deviceName + "."}
        />
        {error && <Callout tone="error">{error}</Callout>}
        <div className="ui-confirm-actions">
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="danger" busy={busy} disabled={!ready} onClick={() => start()}>
            Remove package
          </Button>
        </div>
      </div>
    </Modal>
  );
}
