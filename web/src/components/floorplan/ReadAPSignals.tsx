import { useState } from "react";
import { Button, Checkbox } from "../ui";
import { apiJSON } from "../../api";

export type APReadResult = { device_id: string; status: "ok" | "busy" | "failed"; heard: number };

// One plain line per access point after a read.
export function readResultText(r: APReadResult): string {
  if (r.status === "busy") return "Skipped: devices are connected to its radio.";
  if (r.status === "failed") return "Could not read it.";
  return r.heard === 1 ? "Heard 1 other access point." : `Heard ${r.heard} other access points.`;
}

// Expert Walls card (WD4b): ask the placed access points which other access points they hear.
// Passive by default; the box opts in to a short active scan, which the server skips on any radio with devices connected.
export default function ReadAPSignals({
  placed,
  nameOf,
  canEdit,
  onDone,
}: {
  placed: number;
  nameOf: (id: string) => string;
  canEdit: boolean;
  onDone: () => void;
}) {
  const [scan, setScan] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [results, setResults] = useState<APReadResult[] | null>(null);
  const few = placed < 2;
  async function run() {
    setBusy(true);
    setError("");
    try {
      const out = await apiJSON<{ results: APReadResult[] }>(
        "/api/floor-plan/reach/readings",
        "POST",
        { scan },
        "Could not read the access points",
      );
      setResults(out.results);
      onDone();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not read the access points");
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="fp-read-signals">
      <b>Read access point signals</b>
      <p className="fp-note">
        Each access point lists the others it can hear. The estimate uses this to match your walls.
      </p>
      <Checkbox
        checked={scan}
        onChange={setScan}
        disabled={!canEdit || busy}
        label="Also scan for a fresh list"
        help="Skips any radio that has devices connected. Nobody is disconnected."
      />
      <Button
        busy={busy}
        variant="secondary"
        onClick={() => run()}
        disabled={!canEdit || few || busy}
      >
        {busy ? "Reading…" : "Read AP signals"}
      </Button>
      {busy && (
        <p className="fp-note" role="status">
          Reading one access point at a time. This can take a few minutes.
        </p>
      )}
      {few && <p className="fp-note">Place at least two access points on the map first.</p>}
      {error && (
        <p className="fp-note" role="alert">
          {error}
        </p>
      )}
      {results && (
        <ul className="fp-read-results" aria-label="Read results">
          {results.map((r) => (
            <li key={r.device_id} data-status={r.status}>
              <b>{nameOf(r.device_id)}</b>
              <span>{readResultText(r)}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
