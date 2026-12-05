import { useState } from "react";
import { Undo2 } from "lucide-react";
import { apiJSON } from "../api";
import type { ConfigChangeBatchRecord } from "../types";
import { Button, Callout, Field, Modal, TextInput } from "./ui";

// Undo for a finished "Set up this access point" run. It puts back, newest first, every settings
// batch the run applied, with the same engine as Settings history (backup, timed rollback, read-back).
export type UndoableRun = {
  id: number;
  status: string;
  stages: { name: string; status: string }[];
  undo_ids?: number[];
  can_undo?: boolean;
  undone?: boolean;
};

export type SetupUndoOutcome = { ok: boolean; done: number; total: number; text: string };

type StepState = "waiting" | "working" | "done" | "failed";

// Undo is offered when the server says the newest batch can still go back.
export function setupUndoOffered(run: UndoableRun | null | undefined): boolean {
  return Boolean(
    run && run.status !== "applying" && run.can_undo && (run.undo_ids?.length ?? 0) > 0,
  );
}

// Setup moved the address when its address stage applied; the engine then wants the typed name.
export function setupUndoNeedsName(run: UndoableRun): boolean {
  return run.stages.some((s) => /address|internet/i.test(s.name) && s.status === "applied");
}

export function undoOutcomeText(status: string, detail: string): string {
  if (status === "applied") return detail;
  return (status === "rolled_back" ? "Rolled back: " : "Not applied: ") + detail;
}

export default function SetupUndo({
  deviceId,
  deviceName,
  run,
  onFinished,
  size = "md",
  startOpen = false,
  onDismiss,
}: {
  deviceId: string;
  deviceName: string;
  run: UndoableRun;
  onFinished?: (o: SetupUndoOutcome) => void;
  size?: "sm" | "md";
  // startOpen + onDismiss: the parent owns the dialog (Activity rows re-render while it runs).
  startOpen?: boolean;
  onDismiss?: () => void;
}) {
  const ids = run.undo_ids ?? [];
  const [open, setOpen] = useState(startOpen);
  const [typed, setTyped] = useState("");
  const [running, setRunning] = useState(false);
  const [steps, setSteps] = useState<StepState[]>([]);
  const [outcome, setOutcome] = useState<SetupUndoOutcome | null>(null);
  const needsName = setupUndoNeedsName(run);
  const base = "/api/devices/" + encodeURIComponent(deviceId) + "/config-change-batches/";

  async function waitSettled(id: number): Promise<ConfigChangeBatchRecord | null> {
    for (let i = 0; i < 100; i++) {
      await new Promise((r) => setTimeout(r, 3000));
      const list = await apiJSON<ConfigChangeBatchRecord[]>(
        base.slice(0, -1),
        "GET",
        undefined,
        "Could not read the undo result",
      );
      const hit = list.find((b) => b.id === id);
      if (hit && hit.status !== "applying") return hit;
    }
    return null;
  }

  async function start() {
    setRunning(true);
    setOutcome(null);
    const st: StepState[] = ids.map(() => "waiting");
    setSteps([...st]);
    let done = 0;
    let result: SetupUndoOutcome | null = null;
    for (let i = 0; i < ids.length; i++) {
      st[i] = "working";
      setSteps([...st]);
      try {
        const preview = await apiJSON<ConfigChangeBatchRecord>(
          base + ids[i] + "/undo",
          "POST",
          { acknowledge_disruption: true, setup_run: run.id },
          "Could not prepare the undo",
        );
        let data = await apiJSON<ConfigChangeBatchRecord>(
          base + preview.id + "/apply",
          "POST",
          { confirm_name: needsName ? typed : deviceName },
          "Could not undo the setup",
        );
        if (data.status === "applying") data = (await waitSettled(preview.id)) ?? data;
        if (data.status !== "applied") {
          st[i] = "failed";
          result = {
            ok: false,
            done,
            total: ids.length,
            text:
              undoOutcomeText(data.status, data.detail) +
              " The device was left as it was before this step.",
          };
          break;
        }
        st[i] = "done";
        done++;
      } catch (e) {
        st[i] = "failed";
        result = {
          ok: false,
          done,
          total: ids.length,
          text: e instanceof Error ? e.message : "Could not undo the setup",
        };
        break;
      }
      setSteps([...st]);
    }
    setSteps([...st]);
    result ??= {
      ok: true,
      done,
      total: ids.length,
      text: "Setup undone. The device is back as it was before.",
    };
    setOutcome(result);
    setRunning(false);
  }

  function close() {
    if (running) return;
    // The parent refreshes only now: it may drop this button once the run is undone, and the
    // dialog (with its result) must stay until the person has read it.
    if (outcome) onFinished?.(outcome);
    setOpen(false);
    setOutcome(null);
    setSteps([]);
    setTyped("");
    onDismiss?.();
  }

  return (
    <>
      {!startOpen && (
        <Button size={size} variant="secondary" onClick={() => setOpen(true)}>
          <Undo2 size={14} aria-hidden="true" /> Undo setup
        </Button>
      )}
      {open && (
        <Modal confirm title="Undo this setup?" subtitle={deviceName} onClose={close}>
          {!running && !outcome && (
            <>
              <p>
                This puts back what setup changed: radios, country, Wi-Fi networks, name and
                address. Wi-Fi restarts and devices reconnect.
              </p>
              <p className="muted">
                Installed packages and the device password stay. If the device does not confirm a
                step, it rolls that step back by itself.
              </p>
              {needsName && (
                <Field label="Type the device name to confirm" help={deviceName}>
                  <TextInput value={typed} onChange={setTyped} />
                </Field>
              )}
              <div className="modal-actions">
                <Button onClick={close}>Keep setup</Button>
                <Button
                  variant="primary"
                  disabled={needsName && typed !== deviceName}
                  onClick={() => void start()}
                >
                  Undo setup
                </Button>
              </div>
            </>
          )}
          {(running || outcome) && (
            <>
              <ol className="setup-stages" aria-live="polite">
                {steps.map((s, i) => (
                  <li key={i}>
                    <b>
                      Step {i + 1} of {steps.length}
                    </b>
                    :{" "}
                    {s === "waiting"
                      ? "waiting"
                      : s === "working"
                        ? "undoing…"
                        : s === "done"
                          ? "undone"
                          : "failed"}
                  </li>
                ))}
              </ol>
              {outcome && <Callout tone={outcome.ok ? "ok" : "error"}>{outcome.text}</Callout>}
              {outcome && (
                <div className="modal-actions">
                  <Button variant="primary" onClick={close}>
                    Close
                  </Button>
                </div>
              )}
            </>
          )}
        </Modal>
      )}
    </>
  );
}
