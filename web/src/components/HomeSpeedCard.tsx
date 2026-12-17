import { useEffect, useState } from "react";
import { Gauge } from "lucide-react";
import type { Device, NetworkState, Role, SqmSpeedTest } from "../types";
import { Button, Callout, Card } from "./ui";
import { timeAgo } from "./ui/time";
import {
  eligibleSqmRouter,
  fetchSqmState,
  formatSpeedMbps,
  postSqmSpeedTest,
} from "./sqm/sqmHelpers";

// Home speed card: shows the last speed test and runs a fresh one on request. The test is
// the same one smooth internet uses (POST /api/devices/{id}/sqm/speedtest). It runs from
// the OpenManage server, so the result is the server's path to the Internet.
export default function HomeSpeedCard({
  role,
  devices,
  networkState,
  simple,
}: {
  role: Role;
  devices: Device[];
  networkState?: NetworkState | null;
  simple: boolean;
}) {
  const router = eligibleSqmRouter(role, devices, networkState);
  const [last, setLast] = useState<SqmSpeedTest | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const routerId = router?.id;

  useEffect(() => {
    if (!routerId) return;
    const c = new AbortController();
    void fetchSqmState(routerId, c.signal)
      .then((s) => {
        if (!c.signal.aborted && s.speed) setLast(s.speed);
      })
      .catch(() => {});
    return () => c.abort();
  }, [routerId]);

  if (!router) return null;

  async function run() {
    if (!router || busy) return;
    setBusy(true);
    setError("");
    try {
      const r = await postSqmSpeedTest(router.id, false);
      setLast(r.speed);
    } catch (e) {
      setError(e instanceof Error ? e.message : "The speed test did not finish");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card
      className="home-speed-card"
      icon={<Gauge size={16} aria-hidden="true" />}
      tone="cyan"
      title="Internet speed"
      subtitle={
        simple
          ? "Check how fast your Internet is right now."
          : `Measured from the OpenManage server through ${router.name}.`
      }
      action={
        <Button variant="primary" onClick={run} disabled={busy}>
          {busy ? "Testing… about 20 s" : last ? "Test again" : "Test speed"}
        </Button>
      }
    >
      {error && <Callout tone="error">{error}</Callout>}
      {busy && <progress className="sqm-progress" aria-label="Speed test progress" max={100} />}
      {last ? (
        <>
          <div className="home-speed-figures">
            <div>
              <span className="home-speed-num">{formatSpeedMbps(last.down_mbps)}</span>
              <span className="muted"> download</span>
            </div>
            <div>
              <span className="home-speed-num">{formatSpeedMbps(last.up_mbps)}</span>
              <span className="muted"> upload</span>
            </div>
            {last.idle_ms > 0 && (
              <div>
                <span className="home-speed-num">{last.idle_ms} ms</span>
                <span className="muted"> delay</span>
              </div>
            )}
          </div>
          <p className="muted">
            Tested {timeAgo(last.tested_at)}
            {!simple && last.host ? ` · host ${last.host}` : ""}
            {last.shaped ? " · smooth internet was on, so this reads its limit" : ""}
          </p>
        </>
      ) : (
        !busy && <p className="muted">No test yet. Press Test speed.</p>
      )}
    </Card>
  );
}
