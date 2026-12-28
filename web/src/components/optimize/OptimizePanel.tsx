import { LongJobProgress } from "../LongJob";
import { useEffect, useRef, useState } from "react";
import { RefreshCw, Sparkles } from "lucide-react";
import type { AdvisorFixItem, OptimizeItem, Role } from "../../types";
import { Button, Callout, Checkbox, Disclosure, Stepper, useConfirm } from "../ui";
import { useOptimizeRun } from "./useOptimizeRun";
import OptimizeResult from "./OptimizeResult";
import { setRoamingExcluded } from "../roamingExclude";

const stepText: Record<string, string> = {
  applying: "Applying",
  applied: "Applied",
  failed: "Failed",
  skipped: "Skipped",
  undone: "Undone",
  planned: "",
};
const stepState = (item: OptimizeItem): "done" | "current" | "next" =>
  item.status === "applied" || item.status === "undone"
    ? "done"
    : item.status === "applying"
      ? "current"
      : "next";

function ItemRow({
  item,
  checked,
  onChange,
  onExclude,
  disabled,
}: {
  item: OptimizeItem;
  checked: boolean;
  onChange: (next: boolean) => void;
  onExclude: (ssid: string) => void;
  disabled: boolean;
}) {
  return (
    <li className="optimize-item">
      <Checkbox
        checked={checked}
        onChange={onChange}
        disabled={disabled}
        label={item.title}
        help={item.notice}
      />
      {item.device_name || item.ssid ? (
        <small className="muted">{item.device_name || item.ssid}</small>
      ) : null}
      {item.kind === "roaming" && item.ssid ? (
        <Button
          variant="secondary"
          size="sm"
          disabled={disabled}
          onClick={() => onExclude(item.ssid as string)}
        >
          Never add roaming to {item.ssid}
        </Button>
      ) : null}
      {item.changes.length > 0 && (
        <Disclosure title="Exact changes" count={item.changes.length}>
          <ul className="optimize-changes">
            {item.changes.map((change, i) => (
              <li key={change.setting + i}>
                <span>{change.label}</span>
                <code>
                  {change.old_value || "not set"} → {change.new_value || "removed"}
                </code>
              </li>
            ))}
          </ul>
        </Disclosure>
      )}
    </li>
  );
}

const belongs = (item: OptimizeItem, only: AdvisorFixItem[]) =>
  only.some(
    (f) =>
      f.kind === item.kind &&
      (f.kind === "roaming" ? f.ssid === item.ssid : f.device_id === item.device_id),
  );

// One guided card: preview, tick individual changes, acknowledge the restart, apply on the
// server, watch each access point, and undo everything if needed.
export default function OptimizePanel({
  role,
  autoTrigger = 0,
  onAutoTriggered,
  onDone,
  only,
  onClose,
}: {
  role: Role;
  autoTrigger?: number;
  onAutoTriggered?: () => void;
  onDone?: () => void;
  // Set inside a finding's card: preview at once and show only that finding's changes.
  only?: AdvisorFixItem[];
  onClose?: () => void;
}) {
  const { state, preview, apply, undo, reload, reset, resume } = useOptimizeRun();
  const [selected, setSelected] = useState<Set<number>>(new Set());
  const [ack, setAck] = useState(false);
  const [undoBusy, setUndoBusy] = useState(false);
  const [excludeError, setExcludeError] = useState("");
  const { confirm, dialog } = useConfirm();
  const run = state.run;
  const inCard = !!only;
  const items = run ? (only ? run.items.filter((i) => belongs(i, only)) : run.items) : [];
  const busy = state.phase === "loading";
  const isAdmin = role === "admin";
  // Callers pass a new callback on every render. Keep the latest one in a ref so finishing a
  // run calls it once instead of re-running the effect and refreshing in a loop.
  const doneRef = useRef(onDone);
  doneRef.current = onDone;

  const started = useRef(false);
  useEffect(() => {
    if (started.current || !isAdmin) return;
    started.current = true;
    void resume().then((running) => {
      if (!running && inCard) void preview();
    });
  }, [isAdmin, inCard, resume, preview]);

  // A request from another tab starts a fresh plan, whatever the panel showed before.
  useEffect(() => {
    if (autoTrigger > 0 && isAdmin) {
      onAutoTriggered?.();
      if (run?.status !== "applying" && run?.status !== "undoing") void preview();
    }
  }, [autoTrigger]);

  useEffect(() => {
    // Inside a card the result stays where it is; the list reloads when the card is closed.
    if (!inCard && (run?.status === "applied" || run?.status === "undone")) {
      doneRef.current?.();
    }
  }, [run?.id, run?.status]);

  useEffect(() => {
    if (run?.status === "previewed") {
      setSelected(new Set(only ? items.map((i) => i.id) : []));
      setAck(false);
    }
  }, [run?.id, run?.status]);

  function toggle(id: number, next: boolean) {
    setSelected((prev) => {
      const copy = new Set(prev);
      if (next) copy.add(id);
      else copy.delete(id);
      return copy;
    });
  }

  // Remember the choice on the server, then plan again so the network drops out of the list.
  async function excludeNetwork(ssid: string) {
    try {
      await setRoamingExcluded(ssid, true);
    } catch (e) {
      setExcludeError(e instanceof Error ? e.message : "Could not save the choice");
      return;
    }
    setExcludeError("");
    reset();
    await preview();
  }

  async function applySelected() {
    if (!run || selected.size === 0) return;
    await apply(
      run.id,
      items.filter((i) => selected.has(i.id)).map((i) => i.id),
    );
  }

  async function undoAll() {
    if (!run) return;
    if (
      !(await confirm({
        title: "Undo all changes?",
        body: "Each changed access point restarts Wi-Fi again for about 20 seconds, one after another. Only changes made by this run are undone.",
        confirmLabel: "Undo all changes",
        danger: true,
      }))
    )
      return;
    setUndoBusy(true);
    try {
      await undo(run.id);
    } finally {
      setUndoBusy(false);
    }
  }

  // In a card only what concerns its own changes is shown: roaming warnings and the access
  // points skipped for its networks.
  const roaming = only?.filter((f) => f.kind === "roaming").map((f) => f.ssid) ?? [];
  const notes = !run
    ? []
    : !inCard || items.length === 0
      ? run.notes
      : roaming.length > 0
        ? run.notes.filter((n) => !n.startsWith("No roaming changes for"))
        : [];
  const skipped = !run
    ? []
    : !inCard || items.length === 0
      ? run.skipped
      : run.skipped.filter((k) => roaming.some((ssid) => ssid && k.item.includes(ssid)));
  const changed = run?.status === "applied" || run?.status === "partially_applied";
  function close() {
    reset();
    if (changed || run?.status === "undone") doneRef.current?.();
    onClose?.();
  }
  const applyLabel =
    selected.size === 0
      ? "Tick a change to apply"
      : selected.size === 1
        ? "Apply 1 change"
        : `Apply ${selected.size} changes`;

  return (
    <div className="optimize-panel">
      {!inCard && (
        <>
          {/* A plain header row, not a tinted card (audit P9): one sentence, then the tab's
          single primary action at its natural width. */}
          <div className="optimize-head">
            <p>
              Builds one plan on the server: the standard roaming helpers for each network, plus a
              clearer channel and a slightly lower transmit power where the advisor suggests it. You
              tick what to change, and each access point restarts Wi-Fi briefly, one at a time.
            </p>
            {!run && (
              <Button
                busy={state.phase === "loading"}
                variant="primary"
                onClick={() => preview()}
                disabled={!isAdmin || state.phase === "loading"}
                icon={<Sparkles size={14} />}
              >
                {state.phase === "loading" ? "Preparing…" : "Make my Wi-Fi better"}
              </Button>
            )}
          </div>
        </>
      )}
      {!isAdmin && (
        <Callout tone="info">
          An administrator can apply these changes; this view is read-only.
        </Callout>
      )}
      {state.phase === "error" && (
        <Callout tone="error">
          {state.message}
          {run && (
            <Button variant="secondary" size="sm" onClick={() => reload(run.id)}>
              Retry
            </Button>
          )}
        </Callout>
      )}
      {run?.status === "previewing" && (
        <Callout tone="info" icon={<RefreshCw size={14} className="spin" />}>
          Reading the access points and planning the changes. This can take a minute.
        </Callout>
      )}
      {run?.status === "expired" && (
        <>
          <Callout tone="warn">
            This preview expired before it was applied. Prepare it again.
          </Callout>
          <Button variant="secondary" onClick={reset}>
            Start over
          </Button>
        </>
      )}
      {run?.status === "failed" && run.items.length === 0 && (
        <>
          <Callout tone="error">{run.detail || "The preview could not be prepared."}</Callout>
          <Button variant="secondary" onClick={reset}>
            Start over
          </Button>
        </>
      )}
      {run?.status === "previewed" && (
        <>
          <div className="roaming-head">
            <b>{items.length === 0 ? "Preview complete" : "Ready to apply"}</b>{" "}
            <small>
              {items.length === 0
                ? "0 changes"
                : `${items.length} change${items.length === 1 ? "" : "s"} · tick the ones you want`}
            </small>
          </div>
          {items.length === 0 && (
            <Callout tone="info">
              {skipped.length > 0
                ? "No automatic changes could be made right now. See why below."
                : "Nothing needs changing right now."}
            </Callout>
          )}
          {items.length > 0 && (
            <ul className="optimize-list">
              {items.map((item) => (
                <ItemRow
                  key={item.id}
                  item={item}
                  checked={selected.has(item.id)}
                  onChange={(next) => toggle(item.id, next)}
                  onExclude={(ssid) => void excludeNetwork(ssid)}
                  disabled={!isAdmin}
                />
              ))}
            </ul>
          )}
          {excludeError && <Callout tone="error">{excludeError}</Callout>}
          {skipped.length > 0 &&
            (items.length === 0 ? (
              <ul className="advisor-also">
                {skipped.map((s, i) => (
                  <li key={i}>
                    <b>{s.device_name}</b> — {s.item}: {s.reason}
                  </li>
                ))}
              </ul>
            ) : (
              <Disclosure title={"Not changed (" + skipped.length + ")"}>
                <ul>
                  {skipped.map((s, i) => (
                    <li key={i}>
                      <b>{s.device_name}</b> — {s.item}: {s.reason}
                    </li>
                  ))}
                </ul>
              </Disclosure>
            ))}
          {notes.map((note) => (
            <Callout tone="info" key={note}>
              {note}
            </Callout>
          ))}
          {items.length > 0 && (
            <>
              <Checkbox
                checked={ack}
                onChange={setAck}
                disabled={!isAdmin}
                label="I understand the ticked access points drop Wi-Fi for about 20 seconds each, one after another (up to twice for an AP that also gets roaming changes)."
              />
              <div className="tools">
                <Button
                  busy={busy}
                  variant="primary"
                  onClick={() => applySelected()}
                  disabled={!isAdmin || busy || selected.size === 0 || !ack}
                >
                  {busy ? "Starting…" : applyLabel}
                </Button>
                <Button variant="secondary" onClick={close} disabled={busy}>
                  Cancel
                </Button>
              </div>
            </>
          )}
          {items.length === 0 && (
            <Button variant="secondary" onClick={close}>
              Close
            </Button>
          )}
        </>
      )}
      {(run?.status === "applying" || run?.status === "undoing") && (
        <>
          <Callout tone="info" icon={<RefreshCw size={14} className="spin" />}>
            {run.status === "applying"
              ? "Applying one access point at a time. You can close this page; it keeps running."
              : "Undoing one access point at a time."}
          </Callout>
          <LongJobProgress
            kind={run.status === "applying" ? "optimize_apply" : "optimize_undo"}
            active
            liveOnly
          />
          <Stepper
            steps={run.items
              .filter((i) => i.status !== "skipped")
              .map((item) => ({
                label: item.title + (stepText[item.status] ? " — " + stepText[item.status] : ""),
                state: stepState(item),
              }))}
          />
        </>
      )}
      {(run?.status === "applied" ||
        run?.status === "partially_applied" ||
        run?.status === "failed" ||
        run?.status === "undone") &&
        run.items.length > 0 && (
          <OptimizeResult
            run={run}
            onUndo={run.status !== "undone" && isAdmin ? () => void undoAll() : undefined}
            onClose={close}
            closeLabel={inCard ? "Done" : "Start over"}
            undoBusy={undoBusy}
          />
        )}
      {dialog}
    </div>
  );
}
