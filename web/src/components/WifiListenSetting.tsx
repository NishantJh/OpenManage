import { useEffect, useState } from "react";
import { apiJSON } from "../api";
import { Callout, Card, Toggle } from "./ui";

export default function WifiListenSetting() {
  const [on, setOn] = useState<boolean | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    apiJSON<{ automatic: boolean }>("/api/wifi-listen/settings")
      .then((s) => setOn(s.automatic))
      .catch(() => setError("Could not load the neighbour check setting."));
  }, []);

  async function change(next: boolean) {
    setError("");
    try {
      await apiJSON("/api/wifi-listen/settings", "PUT", { automatic: next });
      setOn(next);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save the neighbour check setting.");
    }
  }

  return (
    <Card
      title="Access points check each other"
      subtitle="At night, a radio with no one on it listens for the others. You are warned if one goes unheard."
    >
      {on !== null && <Toggle label="Listen for each other" checked={on} onChange={change} />}
      {error && <Callout tone="warn">{error}</Callout>}
    </Card>
  );
}
