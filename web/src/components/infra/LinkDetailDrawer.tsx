import { AlertTriangle, RefreshCw } from "lucide-react";
import {
  describeLink,
  formatSpeedWords,
  summarizeSpeedChange,
  type LinkFact,
} from "../../linkLabel";
import { describeLinkEvent } from "../../infraModel";
import { navigate } from "../../nav";
import type { ConnectionLink } from "../../types";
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
  Loading,
} from "../ui";
import { useLinkEvents } from "./useLinkEvents";
import { usePlain } from "../../useUIPrefs";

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
  canEdit = false,
  onFixLink,
  onClose,
}: {
  target: LinkDetailTarget;
  canEdit?: boolean;
  onFixLink?: () => void;
  onClose: () => void;
}) {
  const plain = usePlain();
  const phone = useMediaQuery(PHONE_QUERY);
  const { events, loading, error, reload } = useLinkEvents([
    target.deviceId,
    target.parentDeviceId ?? "",
  ]);

  const d = describeLink(target.linkFact, plain);
  const src = sourceBadge(target.connectionLink);
  const isWifiBackhaul = target.linkFact.medium === "wifi_backhaul";
  const samePort = (evPort: string, want?: string) =>
    !want || evPort.toLowerCase() === want.toLowerCase();
  const matched = events
    .filter((ev) => {
      if (isWifiBackhaul) {
        return ev.device_id === target.deviceId && ev.port === "wifi_backhaul";
      }
      if (ev.port === "wifi_backhaul") return false;
      if (ev.device_id === target.deviceId) return samePort(ev.port, target.childPort);
      if (target.parentDeviceId && ev.device_id === target.parentDeviceId)
        return samePort(ev.port, target.parentPort);
      return false;
    })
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
        {target.connectionLink && (
          <div>
            <dt>Confidence</dt>
            <dd>{target.connectionLink.confidence}%</dd>
          </div>
        )}
      </dl>
      <div>
        <div className="ui-subhead">Recent link changes</div>
        {!loading && !error && summarizeSpeedChange(matched) && (
          <p className="muted">{summarizeSpeedChange(matched)}</p>
        )}
        {error && (
          <Callout tone="error" icon={<AlertTriangle size={15} />}>
            <span>{error}</span>
            <Button variant="secondary" size="sm" onClick={reload}>
              <RefreshCw size={14} /> Retry
            </Button>
          </Callout>
        )}
        {loading && !error && (
          <p className="muted">
            <Loading label="Reading recent link changes…" />
          </p>
        )}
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
