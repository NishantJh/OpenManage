import { useEffect, useRef, useState } from "react";
import { apiJSON } from "../../api";
import type { PathRound } from "../../types";
import { Button, Callout, DataTable, Loading } from "../ui";
import TargetForm from "./TargetForm";
import { PATH_ROUNDS, addRound, lossText, msText, type PathRow } from "./netTools";

export default function PathTest({ deviceId }: { deviceId: string }) {
  const [target, setTarget] = useState("");
  const [rows, setRows] = useState<PathRow[]>([]);
  const [round, setRound] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const stop = useRef(false);

  // Leaving the page ends the series after the round in flight.
  useEffect(() => () => void (stop.current = true), []);

  async function run() {
    stop.current = false;
    setBusy(true);
    setError("");
    setRows([]);
    setRound(0);
    try {
      for (let i = 1; i <= PATH_ROUNDS && !stop.current; i++) {
        const next = await apiJSON<PathRound>(
          `/api/devices/${encodeURIComponent(deviceId)}/path-test`,
          "POST",
          { target: target.trim() },
          "Could not run the path test",
        );
        setRows((r) => addRound(r, next));
        setRound(i);
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not run the path test");
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <TargetForm
        target={target}
        onTarget={setTarget}
        placeholder="1.1.1.1"
        busy={busy}
        label="Start"
        busyWord="Testing"
        onRun={run}
      >
        {busy && (
          <Button
            variant="secondary"
            onClick={() => {
              stop.current = true;
            }}
          >
            Stop
          </Button>
        )}
      </TargetForm>
      {error && <Callout tone="warn">{error}</Callout>}
      {busy && (
        <Loading
          label={`Round ${Math.min(round + 1, PATH_ROUNDS)} of ${PATH_ROUNDS}: probing every hop to ${target.trim()}…`}
        />
      )}
      {!busy && round > 0 && (
        <p className="field-help" role="status">
          {round} of {PATH_ROUNDS} rounds done
        </p>
      )}
      {round > 0 && (
        <>
          <DataTable
            ariaLabel="Path to the address"
            rows={rows}
            rowKey={(r) => r.key}
            columns={[
              { key: "hop", label: "Hop", render: (r) => <b>{r.hop}</b> },
              {
                key: "addr",
                label: "Address",
                render: (r) => r.addr || (r.key === "dest" ? target.trim() : "No reply"),
              },
              { key: "loss", label: "Loss", className: "num", render: lossText },
              {
                key: "avg",
                label: "Average",
                className: "num",
                render: (r) => msText(r.rtts, "avg"),
              },
              {
                key: "max",
                label: "Worst",
                className: "num",
                render: (r) => msText(r.rtts, "max"),
              },
            ]}
          />
          <p className="field-help">
            Loss at one hop that does not carry on to the destination is normal: routers answer
            these probes last. Trouble starts at the first hop whose loss or delay stays high all
            the way down.
          </p>
        </>
      )}
    </>
  );
}
