import { useEffect, useState } from "react";
import { AlertTriangle, RefreshCw } from "lucide-react";
import { apiJSON } from "../../api";
import { describeLink, formatSpeedWords, type LinkFact } from "../../linkLabel";
import { describeLinkEvent } from "../../infraModel";
import { navigate } from "../../nav";
import type { ConnectionLink, LinkEvent } from "../../types";
import {
  BottomSheet,
  Button,
  Callout,
  Drawer,
  PHONE_QUERY,
  PortIcon,
  StatusPill,
  timeAgo,
  useMediaQuery,
} from "../ui";

export type LinkDetailTarget = {
  deviceId: string;
  deviceName: string;
  parentName: string;
  parentDeviceId?: string;
  parentPort?: string;
  childPort?: string;
  linkFact: LinkFact;
  connectionLink?: ConnectionLink;
};

let cachedEvents: { at: number; items: LinkEvent[] } | null = null;
const CACHE_TTL_MS = 30_000;

export function clearLinkEventsCache() {
  cachedEvents = null;
}

function sourceBadge(link?: ConnectionLink): {
  label: string;
  tone: "ok" | "info" | "warn" | "mute";
} {
  if (!link) return { label: "Unknown", tone: "mute" };
  if (link.state === "confirmed") return { label: "You set this", tone: "ok" };
  if (link.state === "conflict") return { label: "Needs review", tone: "warn" };
  if (link.state === "inferred") return { label: "Found by device", tone: "info" };
  return { label: "Unknown", tone: "mute" };
}

export default function LinkDetailDrawer({
  target,
  simple = false,
  canEdit = false,
  onFixLink,
  onClose,
}: {
  target: LinkDetailTarget;
  simple?: boolean;
  canEdit?: boolean;
  onFixLink?: () => void;
  onClose: () => void;
}) {
  const phone = useMediaQuery(PHONE_QUERY);
  const [events, setEvents] = useState<LinkEvent[]>(() =>
    cachedEvents && Date.now() - cachedEvents.at < CACHE_TTL_MS ? cachedEvents.items : [],
  );
  const [loading, setLoading] = useState(
    () => !(cachedEvents && Date.now() - cachedEvents.at < CACHE_TTL_MS),
  );
  const [error, setError] = useState("");
  const [reloadTick, setReloadTick] = useState(0);

  useEffect(() => {
    if (reloadTick === 0 && cachedEvents && Date.now() - cachedEvents.at < CACHE_TTL_MS) {
      setEvents(cachedEvents.items);
      setLoading(false);
      return;
    }
    let alive = true;
    setLoading(true);
    setError("");
    apiJSON<{ events?: LinkEvent[] } | LinkEvent[]>(
      "/api/network/link-events?limit=25",
      "GET",
      undefined,
      "Could not load link changes",
    )
      .then((res) => {
        if (!alive) return;
        const list = Array.isArray(res) ? res : (res?.events ?? []);
        cachedEvents = { at: Date.now(), items: list };
        setEvents(list);
      })
      .catch((e) => {
        if (alive) setError(e instanceof Error ? e.message : "Could not load link changes");
      })
      .finally(() => {
        if (alive) setLoading(false);
      });
    return () => {
      alive = false;
    };
  }, [reloadTick]);

  const d = describeLink(target.linkFact, simple);
  const src = sourceBadge(target.connectionLink);
  const matched = events
    .filter(
      (ev) =>
        ev.device_id === target.deviceId ||
        (target.parentDeviceId &&
          ev.device_id === target.parentDeviceId &&
          (!target.parentPort || ev.port.toLowerCase() === target.parentPort.toLowerCase())),
    )
    .slice(0, 5);

  const actions = (
    <div className="tools">
      <Button
        variant="primary"
        size="sm"
        onClick={() => {
          onClose();
          navigate("/devices/" + target.deviceId);
        }}
      >
        Open device
      </Button>
      {canEdit && onFixLink && (
        <Button
          variant="secondary"
          size="sm"
          onClick={() => {
            onClose();
            onFixLink();
          }}
        >
          Fix link
        </Button>
      )}
    </div>
  );

  const body = (
    <div className="ui-page-stack">
      <div className="ib-drawer-summary">
        <PortIcon kind={d.iconKind} size={18} />
        <b>{d.label}</b>
        <StatusPill tone={src.tone}>{src.label}</StatusPill>
        {d.slow && <StatusPill tone="warn">Slow</StatusPill>}
      </div>
      {d.slow && (
        <Callout tone="warn" icon={<AlertTriangle size={15} />}>
          {d.slowReason}
        </Callout>
      )}
      <dl className="ib-drawer-facts">
        <div>
          <dt>From</dt>
          <dd>
            {target.parentName}
            {target.parentPort && (
              <>
                {" · "}
                <code>{target.parentPort}</code>
              </>
            )}
          </dd>
        </div>
        <div>
          <dt>To</dt>
          <dd>
            {target.deviceName}
            {target.childPort && (
              <>
                {" · "}
                <code>{target.childPort}</code>
              </>
            )}
          </dd>
        </div>
        <div>
          <dt>Medium</dt>
          <dd>{d.isWifi ? "Wi-Fi backhaul" : "Cable"}</dd>
        </div>
        <div>
          <dt>Speed now</dt>
          <dd>{formatSpeedWords(target.linkFact.speedMbps) || "Unknown"}</dd>
        </div>
        <div>
          <dt>Speed capable</dt>
          <dd>{formatSpeedWords(target.linkFact.capableMbps) || "Unknown"}</dd>
        </div>
        <div>
          <dt>Hops from router</dt>
          <dd>{d.hopBadge || "Unknown"}</dd>
        </div>
        {!simple && target.connectionLink && (
          <div>
            <dt>Confidence</dt>
            <dd>{target.connectionLink.confidence}%</dd>
          </div>
        )}
      </dl>
      <div>
        <div className="ui-subhead">Recent link changes</div>
        {error && (
          <Callout tone="error" icon={<AlertTriangle size={15} />}>
            <span>{error}</span>
            <Button variant="secondary" size="sm" onClick={() => setReloadTick((n) => n + 1)}>
              <RefreshCw size={14} /> Retry
            </Button>
          </Callout>
        )}
        {loading && !error && <p className="muted">Reading recent link changes…</p>}
        {!loading && !error && matched.length === 0 && (
          <p className="muted">No link changes recorded for this connection yet.</p>
        )}
        {!loading && !error && matched.length > 0 && (
          <ul className="plain-list ib-drawer-events">
            {matched.map((ev, idx) => (
              <li key={`${ev.device_id}:${ev.port}:${ev.at}:${idx}`}>
                <span>{describeLinkEvent(ev)}</span>
                <small className="muted">{timeAgo(ev.at)}</small>
              </li>
            ))}
          </ul>
        )}
      </div>
      {phone && actions}
    </div>
  );

  if (phone) {
    return (
      <BottomSheet title={`${target.deviceName} link`} onClose={onClose}>
        {body}
      </BottomSheet>
    );
  }
  return (
    <Drawer title={`${target.deviceName} link`} onClose={onClose} footer={actions}>
      {body}
    </Drawer>
  );
}
