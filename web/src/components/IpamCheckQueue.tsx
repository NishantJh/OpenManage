import { macText } from "./ipamMac";
import { useEffect, useState } from "react";
import { apiJSON } from "../api";
import { can } from "../permissions";
import type { IpamConflict, PoolSuggestion } from "../types";
import { ListChecks } from "lucide-react";
import { Button, Callout, Card, shortDate } from "./ui";
import DhcpCheckCard, { type DhcpCard } from "./DhcpCheck";
import { PoolCard } from "./IpamPoolSuggest";
import IpamHolders from "./IpamHolders";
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
  skipped?: boolean;
  dismissed_until?: string;
};

const label = { problem: "Problem", warning: "Check", advice: "Advice" } as const;

// "Check my addresses": the one list of address problems (conflicts, DHCP check, pool advice),
// worst first, shown one card at a time. The server orders it (GET /api/ipam/queue). Nothing
// changes until the person presses Apply on a card. Skip hides one card for this user forever;
// Later hides it for seven days. Both are personal choices and change nothing on a device (P3).
export default function IpamCheckQueue({
  isAdmin,
  apOnly = false,
  noDhcpHost = false,
  reloadKey,
  onDone,
  onReserve,
}: {
  isAdmin: boolean;
  apOnly?: boolean;
  noDhcpHost?: boolean; // nothing marked as handing out addresses: DHCP was not checked
  reloadKey: unknown;
  onDone: () => void;
  onReserve: (d: ReservationDraft) => void;
}) {
  const [items, setItems] = useState<QueueItem[] | null>(null),
    [hidden, setHidden] = useState<QueueItem[]>([]),
    [error, setError] = useState("");
  const [open, setOpen] = useState(false),
    [queue, setQueue] = useState<QueueItem[]>([]),
    [fixed, setFixed] = useState(0),
    [skipped, setSkipped] = useState(0),
    [closed, setClosed] = useState(0),
    [showSkipped, setShowSkipped] = useState(false),
    [rev, setRev] = useState(0);
  useEffect(() => {
    if (open) return; // keep the running queue stable; reload when it closes
    apiJSON<{ items: QueueItem[]; skipped?: QueueItem[] }>(
      "/api/ipam/queue",
      "GET",
      undefined,
      "Could not check the addresses",
    )
      .then((d) => {
        setItems(d.items);
        setHidden(d.skipped ?? []);
        setError("");
      })
      .catch((e) => setError(e instanceof Error ? e.message : "Could not check the addresses"));
  }, [reloadKey, open, rev]);
  const count = items?.length ?? 0;
  const cur = queue[0];
  const canDismiss = can("dismiss_ipam_queue");
  // Read-only users cannot save a choice, but Skip and Later still move to the next card for
  // this visit, so nobody is stuck on a card they cannot act on.
  async function dismiss(item: QueueItem, mode: "skip" | "later") {
    if (!canDismiss) return;
    try {
      await apiJSON(
        "/api/ipam/queue/dismiss",
        "POST",
        { id: item.id, mode },
        "Could not save the choice",
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save the choice");
    }
  }
  async function restore(item: QueueItem) {
    if (!canDismiss) return;
    try {
      await apiJSON(
        "/api/ipam/queue/restore",
        "POST",
        { id: item.id },
        "Could not restore the item",
      );
      setRev((x) => x + 1);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not restore the item");
    }
  }
  const start = () => {
    setQueue(items ?? []);
    setFixed(0);
    setSkipped(0);
    setClosed(0);
    setOpen(true);
  };
  // reason "skip" and "later" save a choice (operators and admins only); "next" never does, so
  // a failed or rolled-back Apply is not hidden as a Skip.
  const advance = (wasFixed: boolean, reason: "skip" | "later" | "next") => {
    const item = queue[0];
    if (item && reason !== "next") void dismiss(item, reason);
    if (wasFixed) setFixed((x) => x + 1);
    else if (reason === "skip") setSkipped((x) => x + 1);
    else setClosed((x) => x + 1);
    setQueue(queue.slice(1));
  };
  const close = () => {
    setOpen(false);
    setRev((x) => x + 1);
    onDone();
  };
  const skipKind = (item: QueueItem) =>
    item.dismissed_until ? "Later until " + shortDate(item.dismissed_until) : "Skipped";
  return (
    <Card
      className="ipam-check-queue"
      icon={<ListChecks size={16} />}
      tone="pink"
      title={
        <>
          Check my addresses
          {count > 0 && <span className="ipam-count">{count}</span>}
        </>
      }
      subtitle="Conflicts, DHCP settings and pool advice in one list, worst first. One at a time. Nothing changes until you press Apply, and every change can roll back."
      action={
        open ? (
          <Button variant="secondary" onClick={close}>
            Close
          </Button>
        ) : (
          count > 0 && (
            <Button variant="primary" onClick={start}>
              Start checking
            </Button>
          )
        )
      }
    >
      {error && <Callout tone="error">{error}</Callout>}
      {!open &&
        items &&
        count === 0 &&
        (hidden.length > 0 ? (
          <Callout tone="ok">Nothing left to check. {hidden.length} hidden for you.</Callout>
        ) : (
          <Callout tone={noDhcpHost ? "warn" : "ok"}>
            {noDhcpHost
              ? "Not fully checked. No device is marked as handing out addresses (DHCP)."
              : "All good. Nothing to check."}
          </Callout>
        ))}
      {open && !cur && (
        <Callout tone="ok">
          <b>{fixed + skipped + closed === 0 ? "Looks tidy." : "All done."}</b> {fixed} fixed,{" "}
          {skipped} skipped, {closed} closed.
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
                    ? " (" + macText(cur.conflict.macs, cur.conflict.mac_hints) + ")"
                    : "")}
              </Callout>
              <IpamHolders holders={cur.conflict.holders} isAdmin={isAdmin} />
              {isAdmin && !apOnly && cur.conflict.fix && (
                <IpamConflictFix
                  key={cur.id}
                  conflict={cur.conflict}
                  onDraft={(d) => {
                    setOpen(false);
                    onReserve(d);
                  }}
                  onClose={() => advance(false, "next")}
                />
              )}
              <div className="tools">
                <Button variant="secondary" onClick={() => advance(false, "skip")}>
                  Skip
                </Button>
                <Button variant="secondary" onClick={() => advance(false, "later")}>
                  Later
                </Button>
              </div>
            </>
          )}
          {cur.source === "dhcp" && cur.card && cur.device_id && (
            <>
              <IpamHolders holders={cur.card.holders} isAdmin={isAdmin} />
              <DhcpCheckCard
                key={cur.id}
                card={cur.card}
                deviceId={cur.device_id}
                canLater={true}
                onNext={(f, reason) => advance(f, reason)}
                onLater={() => advance(false, "later")}
                onApplied={() => undefined}
              />
            </>
          )}
          {cur.source === "pool" && cur.pool && (
            <PoolCard
              key={cur.id}
              s={cur.pool}
              isAdmin={isAdmin}
              onDone={() => undefined}
              onNext={(f, reason) => advance(f, reason)}
            />
          )}{" "}
        </div>
      )}
      {hidden.length > 0 && !open && (
        <p>
          <Button variant="link" onClick={() => setShowSkipped((v) => !v)}>
            {showSkipped ? "Hide skipped" : `Show skipped (${hidden.length})`}
          </Button>
        </p>
      )}
      {showSkipped && hidden.length > 0 && (
        <div className="table-card">
          <p className="muted">
            Hidden for you only. Later items come back by themselves after seven days.
          </p>
          <ul>
            {hidden.map((item) => (
              <li key={item.id}>
                <span>
                  <b>{item.title}</b>
                  <span className="muted"> · {skipKind(item)}</span>
                </span>{" "}
                {canDismiss && (
                  <Button size="sm" variant="secondary" onClick={() => restore(item)}>
                    Show again
                  </Button>
                )}
              </li>
            ))}
          </ul>
        </div>
      )}
    </Card>
  );
}
