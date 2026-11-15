import { useCallback, useEffect, useState } from "react";
import { HelpCircle } from "lucide-react";
import { apiFetch, apiJSON } from "../api";
import { useNetworkState } from "../networkState";
import { STATE_REFRESHED_EVENT } from "../stateRefresh";
import type { ClaimQuestion, Role } from "../types";
import { Button, Callout, Card } from "./ui";

// One question at a time when what you told OpenManage and what a device reports disagree
// (docs/device-data.md S10). Your answer decides: nothing changes until you choose, and nothing
// is written to a device.
export default function ClaimCheckCard({ role }: { role: Role }) {
  const { version } = useNetworkState();
  const [next, setNext] = useState<ClaimQuestion | null>(null);
  const [count, setCount] = useState(0);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState("");

  const load = useCallback(async () => {
    if (role !== "admin") return;
    try {
      const r = await apiFetch("/api/claim-checks");
      if (!r.ok) throw Error();
      const j = (await r.json()) as { count: number; next: ClaimQuestion | null };
      setNext(j.next);
      setCount(j.count);
    } catch {
      setNext(null);
    }
  }, [role]);

  useEffect(() => {
    void load();
  }, [load, version]);

  async function answer(choice: "mine" | "devices") {
    if (!next) return;
    setBusy(choice);
    setError("");
    try {
      await apiJSON(
        "/api/claim-checks/answer",
        "POST",
        {
          device_id: next.device_id,
          kind: next.kind,
          signature: next.signature,
          choice,
        },
        "Could not save your answer",
      );
      window.dispatchEvent(new Event(STATE_REFRESHED_EVENT));
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save your answer.");
      await load();
    } finally {
      setBusy("");
    }
  }

  if (role !== "admin" || !next) return null;
  return (
    <Card
      icon={<HelpCircle size={16} />}
      tone="amber"
      title={next.title}
      subtitle={
        count > 1 ? "1 of " + count + " questions. Your answer decides." : "Your answer decides."
      }
    >
      {error && <Callout tone="warn" title={error} />}
      <p>
        <strong>You said:</strong> {next.mine}
        <br />
        <strong>The device shows:</strong> {next.seen}
      </p>
      <div className="ui-inline-actions">
        <Button
          variant="primary"
          busy={busy === "mine"}
          disabled={busy !== ""}
          onClick={() => void answer("mine")}
        >
          Keep what I said
        </Button>
        <Button
          busy={busy === "devices"}
          disabled={busy !== ""}
          onClick={() => void answer("devices")}
        >
          {next.use_label}
        </Button>
      </div>
    </Card>
  );
}
