import { useEffect, useState } from "react";
import { apiJSON } from "../../api";
import type { StatusSettings } from "../../types";
import { Callout, Card, Checkbox } from "../ui";

// The one global choice behind the Status tab's Logs sub-view: routes, counters and
// processes are open to operators, logs are not until an administrator opens them here.
export default function StatusLogsCard() {
  const [open, setOpen] = useState(false);
  const [loaded, setLoaded] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    let live = true;
    apiJSON<StatusSettings>("/api/status/settings", "GET", undefined, "Could not load this setting")
      .then((data) => {
        if (!live) return;
        setOpen(data.logs_for_operators);
        setLoaded(true);
      })
      .catch((e) => {
        if (!live) return;
        setError(e instanceof Error ? e.message : "Could not load this setting");
        setLoaded(true);
      });
    return () => {
      live = false;
    };
  }, []);

  async function change(next: boolean) {
    setOpen(next);
    setError("");
    try {
      const saved = await apiJSON<StatusSettings>(
        "/api/status/settings",
        "PUT",
        { logs_for_operators: next },
        "Could not save this setting",
      );
      setOpen(saved.logs_for_operators);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save this setting");
      setOpen(!next);
    }
  }

  return (
    <Card
      title="Operator status and logs"
      subtitle="Operators can always see routes, connections, counters and processes."
    >
      {loaded && (
        <Checkbox
          checked={open}
          onChange={change}
          label="Let operators read system and kernel logs on the Status tab"
        />
      )}
      {error && <Callout tone="warn">{error}</Callout>}
    </Card>
  );
}
