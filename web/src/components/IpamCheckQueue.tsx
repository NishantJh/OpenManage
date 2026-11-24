import { useEffect, useState } from "react";
import { apiJSON } from "../api";
import type { IpamConflict, PoolSuggestion } from "../types";
import { Button, Callout } from "./ui";
import DhcpCheckCard, { type DhcpCard } from "./DhcpCheck";
import { PoolCard } from "./IpamPoolSuggest";
import IpamConflictFix from "./IpamConflictFix";
import type { ReservationDraft } from "./IpamReservations";

export type QueueItem = {
  id: string;
  source: "conflict" | "dhcp" | "pool";
  severity: "problem" | "warning" | "advice";
  title: string;
  message: string;
  device_id?: string;
  conflict?: IpamConflict;
  card?: DhcpCard;
  pool?: PoolSuggestion;
};

const label = { problem: "Problem", warning: "Check", advice: "Advice" } as const;

// "Check my addresses": the one list of address problems (conflicts, DHCP check, pool advice),
// worst first, shown one card at a time. The server orders it (GET /api/ipam/queue). Nothing
// changes until the person presses Apply on a card; Skip and Later change nothing.
export default function IpamCheckQueue({
  isAdmin,
  reloadKey,
  onDone,
  onReserve,
}: {
  isAdmin: boolean;
  reloadKey: unknown;
  onDone: () => void;
  onReserve: (d: ReservationDraft) => void;
}) {
  const [items, setItems] = useState<QueueItem[] | null>(null),
    [error, setError] = useState("");
  const [open, setOpen] = useState(false),
    [queue, setQueue] = useState<QueueItem[]>([]),
    [fixed, setFixed] = useState(0),
    [skipped, setSkipped] = useState(0);
  useEffect(() => {
    if (open) return; // keep the running queue stable; reload when it closes
    apiJSON<{ items: QueueItem[] }>(
      "/api/ipam/queue",
      "GET",
      undefined,
      "Could not check the addresses",
    )
      .then((d) => {
        setItems(d.items);
        setError("");
      })
      .catch((e) => setError(e instanceof Error ? e.message : "Could not check the addresses"));
  }, [reloadKey, open]);
  const count = items?.length ?? 0;
  const cur = queue[0];
  const start = () => {
    setQueue(items ?? []);
    setFixed(0);
    setSkipped(0);
    setOpen(true);
  };
  const next = (wasFixed: boolean) => {
    if (wasFixed) setFixed((x) => x + 1);
    else setSkipped((x) => x + 1);
    setQueue(queue.slice(1));
  };
  const later = () => setQueue([...queue.slice(1), queue[0]]);
  const close = () => {
    setOpen(false);
    onDone();
  };
  return (
    <div className="ipam-check-queue">
      <div className="section-head ipam-gap-6">
        <div>
          <h2>
            Check my addresses
            {count > 0 && <span className="ipam-source ipam-count">{count}</span>}
          </h2>
          <p>
            Conflicts, DHCP settings and pool advice in one list, worst first. One at a time.
            Nothing changes until you press Apply, and every change can roll back.
          </p>
        </div>
        {open ? (
          <Button variant="secondary" onClick={close}>
            Close
          </Button>
        ) : (
          count > 0 && (
            <Button variant="primary" onClick={start}>
              Check my addresses
            </Button>
          )
        )}
      </div>
      {error && <Callout tone="error">{error}</Callout>}
      {!open && items && count === 0 && <Callout tone="ok">All good. Nothing to check.</Callout>}
      {open && !cur && (
        <Callout tone="ok">
          <b>{fixed + skipped === 0 ? "Looks tidy." : "All done."}</b> {fixed} fixed, {skipped}{" "}
          skipped.
        </Callout>
      )}
      {open && cur && (
        <div className="ipam-reservation">
          <p className="muted">
            {queue.length} left · {label[cur.severity]}
          </p>
          {cur.source === "conflict" && cur.conflict && (
            <>
              <Callout tone={cur.severity === "problem" ? "error" : "warn"} title={cur.title}>
                {cur.message +
                  (cur.conflict.mac_hints?.length
                    ? " (" + cur.conflict.mac_hints.join(", ") + ")"
                    : "")}
              </Callout>
              {isAdmin && cur.conflict.fix && (
                <IpamConflictFix
                  key={cur.id}
                  conflict={cur.conflict}
                  onDraft={(d) => {
                    setOpen(false);
                    onReserve(d);
                  }}
                  onClose={() => next(false)}
                />
              )}
              <div className="tools">
                {!(isAdmin && cur.conflict.fix) && (
                  <Button variant="secondary" onClick={() => next(false)}>
                    Skip
                  </Button>
                )}
                <Button variant="secondary" disabled={queue.length < 2} onClick={later}>
                  Later
                </Button>
              </div>
            </>
          )}
          {cur.source === "dhcp" && cur.card && cur.device_id && (
            <DhcpCheckCard
              key={cur.id}
              card={cur.card}
              deviceId={cur.device_id}
              canLater={queue.length > 1}
              onNext={(f) => next(f)}
              onLater={later}
              onApplied={() => undefined}
            />
          )}
          {cur.source === "pool" && cur.pool && (
            <PoolCard
              key={cur.id}
              s={cur.pool}
              isAdmin={isAdmin}
              onDone={() => undefined}
              onNext={next}
            />
          )}
        </div>
      )}
    </div>
  );
}
