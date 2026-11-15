import { useEffect, useState } from "react";
import { apiJSON } from "../api";
import type { DayScore } from "../types";
import { Callout, DataTable, Disclosure } from "./ui";

const dayLabel = (s: string) =>
  new Date(s).toLocaleDateString(undefined, { weekday: "short", month: "short", day: "numeric" });
const dot = (n: number) => n.toFixed(1);

// Read-only test score: one row per day from stored client-hours, roams and reconnect drops.
// It is here to watch real data for a week before any trial changes how the home is scored.
export default function WifiScore() {
  const [rows, setRows] = useState<DayScore[] | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    let live = true;
    apiJSON<DayScore[]>(
      "/api/wifi/score?days=14",
      "GET",
      undefined,
      "Could not load the Wi-Fi score",
    )
      .then((r) => {
        if (live) setRows(r);
      })
      .catch((e) => {
        if (live) setError(e instanceof Error ? e.message : "Could not load the Wi-Fi score");
      });
    return () => {
      live = false;
    };
  }, []);
  const ready = rows?.filter((r) => r.enough).length ?? 0;
  return (
    <Disclosure title="Wi-Fi score (test)" count={rows?.length}>
      {error && <Callout tone="warn">{error}</Callout>}
      <p className="muted">
        A whole-home score from the hourly signal history and roaming events. It needs 50
        client-hours in a day before it is shown; days with less data stay blank.
      </p>
      <DataTable
        rows={rows ?? []}
        rowKey={(r) => r.day}
        empty={rows ? "No signal history in the last 14 days." : "Loading the score."}
        columns={[
          { key: "day", label: "Day", render: (r) => dayLabel(r.day) },
          {
            key: "hours",
            label: "Client hours",
            className: "num",
            render: (r) => Math.round(r.client_hours),
          },
          {
            key: "bad",
            label: "Bad hours",
            className: "num",
            render: (r) => (r.enough ? dot(r.bad_hours_pct) + "%" : "—"),
          },
          {
            key: "ping",
            label: "Ping-pong / 100 h",
            className: "num",
            render: (r) => (r.enough ? dot(r.ping_pong_per_100) : "—"),
          },
          {
            key: "drops",
            label: "Drops / 100 h",
            className: "num",
            render: (r) => (r.enough ? dot(r.drops_per_100) : "—"),
          },
          {
            key: "score",
            label: "Score",
            className: "num",
            render: (r) => (r.enough ? dot(r.score) : "—"),
          },
        ]}
      />
      <small className="muted">
        {rows ? ready + " of the last 14 days have enough data. " : ""}Score = bad-hours % + 0.5 ×
        ping-pong + 0.5 × drops per 100 client-hours. Read-only; nothing is changed.
      </small>
    </Disclosure>
  );
}
