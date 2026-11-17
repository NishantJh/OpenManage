import { useCallback, useEffect, useState } from "react";
import { Eraser } from "lucide-react";
import { apiJSON } from "../api";
import { useNetworkState } from "../networkState";
import { STATE_REFRESHED_EVENT } from "../stateRefresh";
import type { Role, TidyItem } from "../types";
import { Button, Callout, Card } from "./ui";

// One leftover at a time: a choice you made that points at something that is gone
// (docs/device-data.md S11). Nothing is removed until you click.
export default function TidyUpCard({ role }: { role: Role }) {
  const { version } = useNetworkState();
  const [next, setNext] = useState<TidyItem | null>(null);
  const [count, setCount] = useState(0);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState("");

  const load = useCallback(async () => {
    if (role !== "admin") return;
    try {
      const j = await apiJSON<{ count: number; next: TidyItem | null }>(
        "/api/tidy-up",
        "GET",
        undefined,
        "Could not load the tidy-up list",
      );
      setNext(j.next);
      setCount(j.count);
    } catch {
      setNext(null);
    }
  }, [role]);

  useEffect(() => {
    void load();
  }, [load, version]);

  async function answer(choice: "keep" | "remove") {
    if (!next) return;
    setBusy(choice);
    setError("");
    try {
      await apiJSON(
        "/api/tidy-up/answer",
        "POST",
        { kind: next.kind, key: next.key, choice },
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
      icon={<Eraser size={16} />}
      tone="amber"
      title={next.title}
      subtitle={count > 1 ? "1 of " + count + " leftovers." : "Nothing changes until you choose."}
    >
      {error && <Callout tone="warn" title={error} />}
      <p>{next.detail}</p>
      <div className="ui-inline-actions">
        <Button
          variant="primary"
          busy={busy === "keep"}
          disabled={busy !== ""}
          onClick={() => void answer("keep")}
        >
          Keep it
        </Button>
        <Button
          busy={busy === "remove"}
          disabled={busy !== ""}
          onClick={() => void answer("remove")}
        >
          {next.remove_label}
        </Button>
      </div>
    </Card>
  );
}
