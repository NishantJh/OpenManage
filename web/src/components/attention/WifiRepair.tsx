import { useState } from "react";
import { apiJSON } from "../../api";
import { navigate } from "../../nav";
import { STATE_REFRESHED_EVENT } from "../../stateRefresh";
import type { AttentionItem, Role } from "../../types";
import { Button, Loading, Modal } from "../ui";

type Preview = { known: boolean; clients: string[] };
type Step =
  | { phase: "reading" }
  | { phase: "confirm"; preview: Preview }
  | { phase: "running" }
  | { phase: "done"; text: string };

function who({ known, clients }: Preview) {
  if (!known) return "Could not tell who is connected. Anyone on this radio drops for a minute.";
  if (clients.length === 0) return "No one is connected on this radio.";
  return `These drop for a minute: ${clients.join(", ")}.`;
}

// Repair for a Wi-Fi alert: restart that one radio, after saying who it disconnects.
export function useWifiRepair(role: Role) {
  const [item, setItem] = useState<AttentionItem | null>(null);
  const [step, setStep] = useState<Step>({ phase: "reading" });
  const path = () => `/api/devices/${item?.devices?.[0]?.id}/wifi-repair`;

  async function start(next: AttentionItem) {
    const id = next.devices?.[0]?.id;
    if (role === "readonly") {
      navigate(next.action.path);
      return;
    }
    setItem(next);
    setStep({ phase: "reading" });
    let preview: Preview = { known: false, clients: [] };
    try {
      preview = await apiJSON<Preview>(
        `/api/devices/${id}/wifi-repair?radio=${encodeURIComponent(next.action.radio ?? "")}`,
      );
    } catch {
      /* unknown: the dialog says so */
    }
    setStep({ phase: "confirm", preview });
  }

  async function run() {
    setStep({ phase: "running" });
    let text: string;
    try {
      const result = await apiJSON<{ detail: string }>(path(), "POST", {
        radio: item?.action.radio,
      });
      text = result.detail;
    } catch (e) {
      text = e instanceof Error ? e.message : "The repair could not run.";
    }
    setStep({ phase: "done", text });
    window.dispatchEvent(new Event(STATE_REFRESHED_EVENT));
  }

  const dialog = item ? (
    <Modal confirm title={`Repair: ${item.title}`} onClose={() => setItem(null)}>
      <div className="ui-stack">
        {step.phase === "reading" && <Loading label="Checking who is connected" />}
        {step.phase === "confirm" && (
          <>
            <p>This restarts only this radio. No setting changes.</p>
            <p>{who(step.preview)}</p>
          </>
        )}
        {step.phase === "running" && (
          <Loading label="Restarting the radio. This takes about a minute" />
        )}
        {step.phase === "done" && <p role="status">{step.text}</p>}
        <div className="ui-confirm-actions">
          <Button onClick={() => setItem(null)}>
            {step.phase === "confirm" ? "Cancel" : "Close"}
          </Button>
          {(step.phase === "confirm" || step.phase === "running") && (
            <Button variant="primary" busy={step.phase === "running"} onClick={() => run()}>
              Restart radio
            </Button>
          )}
        </div>
      </div>
    </Modal>
  ) : null;

  return { start, dialog };
}
