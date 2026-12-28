import { useEffect, useState } from "react";
import { apiJSON } from "../../api";
import { Disclosure, ListRow, StatusPill, timeAgo } from "../ui";

export type SteerEntry = {
  at: string;
  access_point: string;
  decision: "accepted" | "refused" | "no_answer" | "failed" | "skipped" | "on_5ghz";
  reason?: string;
  signal_dbm?: number;
};

const words: Record<SteerEntry["decision"], [string, "ok" | "warn" | "info" | "mute"]> = {
  accepted: ["Agreed to move", "ok"],
  on_5ghz: ["On 5 GHz or faster", "ok"],
  refused: ["Said no", "warn"],
  no_answer: ["Did not answer", "info"],
  failed: ["Could not ask", "warn"],
  skipped: ["Not asked", "mute"],
};

// SteerHistory lists what OpenManage did about moving this device to 5 GHz, and why.
export default function SteerHistory({ clientId }: { clientId: string }) {
  const [entries, setEntries] = useState<SteerEntry[] | null>(null);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    let alive = true;
    setFailed(false);
    apiJSON<{ entries: SteerEntry[] }>(
      `/api/wifi-clients/${encodeURIComponent(clientId)}/steering`,
      "GET",
      undefined,
      "Could not load 5 GHz history",
    )
      .then((res) => alive && setEntries(res.entries))
      .catch(() => alive && setFailed(true));
    return () => {
      alive = false;
    };
  }, [clientId]);

  if (failed) return <p className="hint">Could not load 5 GHz history.</p>;
  if (!entries) return null;
  return (
    <Disclosure title="Moves to 5 GHz" count={entries.length}>
      {entries.length === 0 ? (
        <p className="hint">Nothing yet. This needs band steering in Wi-Fi &gt; Roaming.</p>
      ) : (
        <div className="ui-stack">
          {entries.map((e, i) => {
            const [label, tone] = words[e.decision] ?? ["Unknown", "mute"];
            const parts = [timeAgo(e.at), e.access_point];
            if (e.signal_dbm != null) parts.push(`${e.signal_dbm} dBm`);
            return (
              <ListRow
                key={`${e.at}:${i}`}
                title={e.reason ? e.reason[0].toUpperCase() + e.reason.slice(1) : label}
                subtitle={parts.join(" · ")}
                action={e.reason ? <StatusPill tone={tone}>{label}</StatusPill> : undefined}
              />
            );
          })}
        </div>
      )}
    </Disclosure>
  );
}
