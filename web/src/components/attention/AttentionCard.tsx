import { attentionPath } from "../../attentionTarget";
import { useState } from "react";
import { useWifiRepair } from "./WifiRepair";
import { Bell, CircleCheck, Info, TriangleAlert } from "lucide-react";
import { apiJSON } from "../../api";
import { navigate } from "../../nav";
import { turnOnMonitoring } from "../TrackingOff";
import { can } from "../../permissions";
import { STATE_REFRESHED_EVENT } from "../../stateRefresh";
import type { AttentionItem, AttentionSeverity, AttentionView, Device, Role } from "../../types";
import {
  Button,
  Callout,
  Card,
  Disclosure,
  EmptyState,
  ListRow,
  Skeleton,
  StatusPill,
  fullTime,
} from "../ui";
import type { Load } from "./useAttention";
import { ConnectionAskActions } from "../ConnectionAskCard";

// Setup items that are one switch: turn it on right here.
const SETUP_SWITCH: Record<string, Parameters<typeof turnOnMonitoring>[0]> = {
  "setup:monitoring": { enabled: true },
  "setup:snapshots": { snapshots_enabled: true },
  "setup:tracking": { client_tracking_enabled: true },
};

const severityLabel: Record<AttentionSeverity, string> = {
  problem: "Problem",
  warning: "Warning",
  note: "Note",
};
const severityPill: Record<AttentionSeverity, "bad" | "warn" | "info"> = {
  problem: "bad",
  warning: "warn",
  note: "info",
};

export default function AttentionCard({
  state,
  role,
  devices,
  onReload,
  onDismiss,
  onRestore,
  onReviewChanges,
}: {
  state: Load<AttentionView>;
  role: Role;
  devices: Device[];
  onReload: () => Promise<void>;
  onDismiss: (key: string, days: number) => Promise<void>;
  onRestore: (key: string) => Promise<void>;
  onReviewChanges: (d: Device) => void;
}) {
  const [busyKey, setBusyKey] = useState("");
  const [actionError, setActionError] = useState("");
  const [retrying, setRetrying] = useState(false);
  const [retryNote, setRetryNote] = useState("");
  const [justHidden, setJustHidden] = useState<{ key: string; title: string } | null>(null);
  const repair = useWifiRepair(role);

  // Retry re-runs the checks on the server, shows it is working, then says what happened.
  async function retry() {
    setRetrying(true);
    setRetryNote("");
    try {
      await onReload();
      setRetryNote("Checked again just now.");
    } catch (e) {
      setRetryNote(e instanceof Error ? e.message : "Could not check again");
    } finally {
      setRetrying(false);
    }
  }

  if (state.phase === "loading") {
    return (
      <Card
        icon={<Bell size={16} />}
        tone="red"
        title="Needs you"
        subtitle="Checking your network."
      >
        <Skeleton rows={3} label="Loading attention items" />
      </Card>
    );
  }

  if (state.phase === "error") {
    return (
      <Card
        icon={<Bell size={16} />}
        tone="red"
        title="Needs you"
        subtitle="Could not check your network."
      >
        <Callout
          tone="warn"
          icon={<TriangleAlert size={15} />}
          title="Could not load attention items"
        >
          <span>{state.message}</span>
          <div className="ui-inline-actions">
            <Button size="sm" busy={retrying} onClick={() => retry()}>
              Retry
            </Button>
          </div>
        </Callout>
      </Card>
    );
  }

  const view = state.data;
  const setupItems = view.items.filter((i) => i.source === "setup");
  const items = view.items.filter((i) => i.source !== "setup");
  const canDismiss = role !== "readonly";

  function openItem(item: AttentionItem) {
    if (item.source === "drift" && item.devices?.[0]?.id) {
      const dev = devices.find((d) => d.id === item.devices?.[0]?.id);
      if (dev) {
        onReviewChanges(dev);
        return;
      }
    }
    if (item.action.kind === "repair") {
      void repair.start(item);
      return;
    }
    navigate(item.action.kind === "navigate" ? attentionPath(item) : item.action.path);
  }

  async function turnOn(item: AttentionItem) {
    setBusyKey(item.key);
    setActionError("");
    try {
      await turnOnMonitoring(SETUP_SWITCH[item.key]);
      window.dispatchEvent(new Event(STATE_REFRESHED_EVENT));
      await onReload();
    } catch (e) {
      setActionError(e instanceof Error ? e.message : "Could not turn it on");
    } finally {
      setBusyKey("");
    }
  }

  async function handleDismiss(item: AttentionItem) {
    setBusyKey(item.key);
    setActionError("");
    try {
      await onDismiss(item.key, 7);
      setJustHidden({ key: item.key, title: item.title });
    } catch (e) {
      setActionError(e instanceof Error ? e.message : "Could not hide this item");
    } finally {
      setBusyKey("");
    }
  }

  async function handleKeep(item: AttentionItem) {
    const id = item.devices?.[0]?.id;
    if (!id) return;
    setBusyKey(item.key);
    setActionError("");
    try {
      await apiJSON("/api/devices/" + id + "/changes/keep", "POST", undefined, "Could not keep");
      window.dispatchEvent(new Event(STATE_REFRESHED_EVENT));
      onReload();
    } catch (e) {
      setActionError(e instanceof Error ? e.message : "Could not keep the changes");
    } finally {
      setBusyKey("");
    }
  }

  async function handleRestore(key: string) {
    setBusyKey(key);
    setActionError("");
    try {
      await onRestore(key);
      setJustHidden((prev) => (prev?.key === key ? null : prev));
    } catch (e) {
      setActionError(e instanceof Error ? e.message : "Could not restore this item");
    } finally {
      setBusyKey("");
    }
  }

  return (
    <Card
      icon={<Bell size={16} />}
      tone="red"
      title={
        <>Needs you {items.length > 0 && <StatusPill tone="bad">{items.length}</StatusPill>}</>
      }
      subtitle={
        items.length > 0
          ? "Fix these first"
          : setupItems.length > 0
            ? "No device problems right now"
            : "Nothing needs you"
      }
    >
      {repair.dialog}
      <div className="ui-stack">
        {view.unavailable && view.unavailable.length > 0 && (
          <Callout tone="warn" icon={<TriangleAlert size={15} />}>
            <div className="ui-stack">
              <span>Some checks could not run: {view.unavailable.join(", ")}.</span>
              {(view.unavailable_reasons ?? []).map((r) => (
                <span key={r.source} data-testid={"check-reason-" + r.source}>
                  <strong>{r.label}:</strong> {r.reason}
                </span>
              ))}
            </div>
            <div className="ui-inline-actions">
              <Button size="sm" busy={retrying} onClick={() => retry()}>
                {retrying ? "Checking" : "Retry"}
              </Button>
              {retryNote && <span role="status">{retryNote}</span>}
            </div>
          </Callout>
        )}

        {retryNote && !(view.unavailable && view.unavailable.length > 0) && (
          <Callout tone="info" icon={<Info size={15} />}>
            <span role="status">
              {retryNote === "Checked again just now."
                ? "Checked again just now. All checks ran."
                : retryNote}
            </span>
          </Callout>
        )}

        {actionError && (
          <Callout tone="warn" icon={<TriangleAlert size={15} />}>
            {actionError}
          </Callout>
        )}

        {justHidden && (
          <Callout tone="info" icon={<Info size={15} />}>
            <span>Hidden for 7 days: {justHidden.title}.</span>
            {canDismiss && (
              <div className="ui-inline-actions">
                <Button
                  size="sm"
                  busy={busyKey === justHidden.key}
                  onClick={() => handleRestore(justHidden.key)}
                >
                  Restore
                </Button>
              </div>
            )}
          </Callout>
        )}

        {setupItems.length > 0 && (
          <Callout tone="info" icon={<Info size={15} />} title="Can't check everything yet">
            <div className="ui-stack">
              {setupItems.map((item) => (
                <ListRow
                  key={item.key}
                  title={item.title}
                  subtitle={item.detail}
                  action={
                    SETUP_SWITCH[item.key] && can("update_monitoring_settings") ? (
                      <Button size="sm" busy={busyKey === item.key} onClick={() => turnOn(item)}>
                        Turn on
                      </Button>
                    ) : (
                      <Button size="sm" onClick={() => openItem(item)}>
                        {item.action.label ?? "Open"}
                      </Button>
                    )
                  }
                />
              ))}
            </div>
          </Callout>
        )}

        {items.length === 0 && setupItems.length === 0 && (
          <EmptyState
            picture="success"
            tone="green"
            title="Nothing needs you right now."
            action={<Button onClick={() => navigate("/checks")}>Open checks</Button>}
          />
        )}

        {items.length === 0 && setupItems.length > 0 && (
          <ListRow
            icon={<CircleCheck size={18} />}
            tone="green"
            title="All clear"
            subtitle="Nothing else needs your attention right now."
          />
        )}

        {items.length > 0 && (
          <div
            className="ui-scroll-list"
            tabIndex={0}
            role="region"
            aria-label="Things that need you"
          >
            {items.map((item) =>
              item.source === "connections" && item.ask ? (
                <div key={item.key} className="ui-stack">
                  <ListRow
                    title={
                      <span className="ui-cluster">
                        <StatusPill tone={severityPill[item.severity]}>
                          {severityLabel[item.severity]}
                        </StatusPill>
                        <span className="attn-title">{item.title}</span>
                      </span>
                    }
                    subtitle={item.detail}
                  />
                  <ConnectionAskActions ask={item.ask} role={role} onAnswered={onReload} />
                  <div className="ui-inline-actions">
                    <Button size="sm" variant="ghost" onClick={() => openItem(item)}>
                      Open on Connections
                    </Button>
                  </div>
                </div>
              ) : (
                <ListRow
                  key={item.key}
                  title={
                    <span className="ui-cluster">
                      <StatusPill tone={severityPill[item.severity]}>
                        {severityLabel[item.severity]}
                      </StatusPill>
                      <span className="attn-title">{item.title}</span>
                    </span>
                  }
                  subtitle={item.detail}
                  action={
                    <div className="ui-cluster">
                      {item.dismissible && canDismiss && (
                        <Button
                          size="sm"
                          variant="ghost"
                          busy={busyKey === item.key}
                          onClick={() => handleDismiss(item)}
                        >
                          Hide for 7 days
                        </Button>
                      )}
                      {item.source === "drift" && role === "admin" && (
                        <Button
                          size="sm"
                          busy={busyKey === item.key}
                          onClick={() => handleKeep(item)}
                        >
                          Keep it
                        </Button>
                      )}
                      <Button
                        size="sm"
                        variant={item.source === "drift" ? "primary" : "secondary"}
                        onClick={() => openItem(item)}
                      >
                        {item.action.label ?? "Open"}
                      </Button>
                    </div>
                  }
                />
              ),
            )}
          </div>
        )}

        {view.dismissed.length > 0 && (
          <Disclosure title="Hidden" count={view.dismissed.length}>
            {view.dismissed.map((item) => (
              <ListRow
                key={item.key}
                title={item.title}
                subtitle={`Hidden until ${fullTime(item.dismissed_until)}`}
                action={
                  canDismiss ? (
                    <Button
                      size="sm"
                      busy={busyKey === item.key}
                      onClick={() => handleRestore(item.key)}
                    >
                      Restore
                    </Button>
                  ) : undefined
                }
              />
            ))}
          </Disclosure>
        )}
      </div>
    </Card>
  );
}
