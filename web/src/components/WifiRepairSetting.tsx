import { useEffect, useState } from "react";
import { apiJSON } from "../api";
import { Callout, Card, Toggle } from "./ui";

export default function WifiRepairSetting() {
  const [on, setOn] = useState<boolean | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    apiJSON<{ automatic: boolean }>("/api/wifi-repair/settings")
      .then((s) => setOn(s.automatic))
      .catch(() => setError("Could not load the repair setting."));
  }, []);

  async function change(next: boolean) {
    setError("");
    try {
      await apiJSON("/api/wifi-repair/settings", "PUT", { automatic: next });
      setOn(next);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save the repair setting.");
    }
  }

  return (
    <Card
      title="Repair a silent radio"
      subtitle="Restarts one radio that stopped broadcasting, only when no one is connected on it."
    >
      {on !== null && <Toggle label="Repair by itself" checked={on} onChange={change} />}
      {error && <Callout tone="warn">{error}</Callout>}
    </Card>
  );
}
