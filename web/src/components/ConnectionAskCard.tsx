import { useEffect, useState } from "react";
import { Cable } from "lucide-react";
import { apiJSON } from "../api";
import { STATE_REFRESHED_EVENT } from "../stateRefresh";
import type { ConnectionAsk, ConnectionAsksView, Role } from "../types";
import { Button, Callout, Card, Field, Select } from "./ui";

// One connection question at a time (C5, docs/connections.md section 3). The recommended
// answer is the primary button, "I don't know" snoozes it for seven days for this user, and
// every other answer writes a confirmed link through the server's setLink. Admins answer;
// everyone else can read the question.
export function ConnectionAskActions({
  ask,
  role,
  onAnswered,
}: {
  ask: ConnectionAsk;
  role: Role;
  onAnswered: () => void;
}) {
  const portOption = ask.options.find((o) => o.id === "port");
  const [port, setPort] = useState(portOption?.parent_port ?? "1");
  const [choice, setChoice] = useState(ask.recommended);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  useEffect(() => {
    setPort(portOption?.parent_port ?? "1");
    setChoice(ask.recommended);
  }, [ask.key, ask.recommended, portOption?.parent_port]);
  async function answer(option: string) {
    setBusy(option);
    setError("");
    try {
      await apiJSON(
        "/api/connections/asks/" + encodeURIComponent(ask.key) + "/answer",
        "POST",
        option === "port" ? { option, port } : { option },
        "Could not save the answer",
      );
      window.dispatchEvent(new Event(STATE_REFRESHED_EVENT));
      onAnswered();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save the answer");
    } finally {
      setBusy("");
    }
  }
  if (role !== "admin") {
    return <p className="muted">An administrator can answer this question.</p>;
  }
  const plain = ask.options.filter((o) => o.id !== "dont_know" && o.id !== "port");
  return (
    <div className="ui-stack">
      {error && <Callout tone="warn">{error}</Callout>}
      {portOption ? (
        <div className="ui-controls-row">
          <Field label="Port on the switch" help="Pick the port the cable is in.">
            <Select
              value={port}
              disabled={busy !== ""}
              onChange={setPort}
              options={Array.from({ length: Math.max(1, portOption.ports ?? 1) }, (_, i) => ({
                value: String(i + 1),
                label: String(i + 1),
              }))}
            />
          </Field>
          <div className="ui-inline-actions">
            <Button
              size="sm"
              variant="primary"
              busy={busy === "port"}
              onClick={() => void answer("port")}
            >
              {portOption.label}
            </Button>
          </div>
        </div>
      ) : ask.kind === "shared_switch" ? (
        <div className="ui-controls-row">
          <Field label="Which switch is there?" help="Or create the suggested new one.">
            <Select
              value={choice}
              disabled={busy !== ""}
              onChange={setChoice}
              options={plain.map((o) => ({ value: o.id, label: o.label }))}
            />
          </Field>
          <div className="ui-inline-actions">
            <Button
              size="sm"
              variant="primary"
              busy={busy === choice}
              onClick={() => void answer(choice)}
            >
              Save
            </Button>
          </div>
        </div>
      ) : (
        <div className="ui-inline-actions">
          {plain.map((o) => (
            <Button
              key={o.id}
              size="sm"
              variant={o.id === ask.recommended ? "primary" : "secondary"}
              busy={busy === o.id}
              onClick={() => void answer(o.id)}
            >
              {o.label}
            </Button>
          ))}
        </div>
      )}
      <div className="ui-inline-actions">
        <Button
          size="sm"
          variant="ghost"
          busy={busy === "dont_know"}
          onClick={() => void answer("dont_know")}
        >
          I don't know
        </Button>
        <span className="muted">Hidden for 7 days.</span>
      </div>
    </div>
  );
}

export default function ConnectionAskCard({ role }: { role: Role }) {
  const [view, setView] = useState<ConnectionAsksView | null>(null);
  const [error, setError] = useState("");
  async function load() {
    try {
      setView(
        await apiJSON<ConnectionAsksView>(
          "/api/connections/asks",
          "GET",
          undefined,
          "Could not load the wiring questions",
        ),
      );
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load the wiring questions");
    }
  }
  useEffect(() => {
    void load();
  }, []);
  if (error) {
    return (
      <Callout tone="warn" title="Could not load the wiring questions">
        {error}
      </Callout>
    );
  }
  if (!view?.ask) return null;
  const ask = view.ask;
  return (
    <Card
      icon={<Cable size={18} />}
      tone="teal"
      title="One question about your wiring"
      subtitle={
        view.total > 1
          ? `Question 1 of ${view.total}. One at a time.`
          : "Answer it, or say you don't know and it waits seven days."
      }
      focusId={ask.key}
    >
      <div className="ui-stack">
        <b>{ask.title}</b>
        <p className="muted">{ask.detail}</p>
        <ConnectionAskActions ask={ask} role={role} onAnswered={() => void load()} />
      </div>
    </Card>
  );
}
