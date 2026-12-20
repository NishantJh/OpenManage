import { Globe, Plus } from "lucide-react";
import type { CatalogSection, DeviceSettings, PendingSectionOp } from "../types";
import { Button, Callout, Card, EmptyState, StatusPill } from "../components/ui";
import SettingsPackageCard from "../components/SettingsPackageCard";
import FocusReadRow from "./FocusReadRow";
import SectionList from "./SectionList";

// Dynamic DNS focus view (Internet > Dynamic DNS, Option C): install on the left, entries on
// the right. When the package is installed, the left card explains the page and the right
// card holds the editable entries.
export default function DdnsFocusView({
  settings,
  deviceName,
  role,
  simple,
  busy,
  onReload,
  reloading,
  section,
  sectionOps,
  onQueueOp,
  onRemoveQueuedOp,
}: {
  settings: DeviceSettings;
  deviceName: string;
  role: string;
  simple: boolean;
  busy: boolean;
  onReload: () => void | Promise<void>;
  reloading?: boolean;
  section: CatalogSection | null;
  sectionOps: PendingSectionOp[];
  onQueueOp: (op: PendingSectionOp) => void;
  onRemoveQueuedOp: (id: string) => void;
}) {
  const installed = Boolean(settings.packages.ddns);
  const entries = (settings.packages.ddns?.sections ?? []).filter(
    (s) => s.type === "service",
  ).length;
  const empty = (
    <EmptyState
      icon={<Globe size={22} aria-hidden="true" />}
      title={
        <>
          <b>No entries yet</b>
          <br />
          <span className="muted">
            {installed
              ? "Add a domain to keep it pointed at your home IP address."
              : "Add a domain after the package is installed."}
          </span>
        </>
      }
    />
  );

  return (
    <div className="ui-page-stack ddns-focus">
      <FocusReadRow settings={settings} onReload={onReload} disabled={reloading || busy} />
      <div className="ui-grid-2 ddns-focus-grid">
        {!installed ? (
          <SettingsPackageCard
            page="ddns"
            deviceId={settings.device_id}
            deviceName={deviceName}
            isAdmin={role === "admin"}
            onInstalled={() => void onReload()}
            title="Install Dynamic DNS"
            className="ddns-install-card"
          />
        ) : (
          <Card
            className="ddns-info-card"
            icon={<Globe size={17} aria-hidden="true" />}
            tone="violet"
            title="Dynamic DNS"
            subtitle="Keep a domain name pointed at your changing home IP address."
            action={
              <StatusPill tone={entries > 0 ? "ok" : "mute"}>
                {entries} {entries === 1 ? "entry" : "entries"}
              </StatusPill>
            }
          >
            <p className="muted">
              Each entry updates one domain when your internet address changes. The provider
              password is never shown or typed here.
            </p>
            <Callout tone="info">
              Set the account password in Device secrets (Settings &gt; System). It is sealed and
              never shown again.
            </Callout>
          </Card>
        )}
        {installed && section ? (
          <SectionList
            section={section}
            settings={settings}
            simple={simple}
            role={role}
            busy={busy}
            sectionOps={sectionOps}
            onQueueOp={onQueueOp}
            onRemoveQueuedOp={onRemoveQueuedOp}
            titleOverride="Entries"
            subtitleOverride="Domains that follow your home IP address."
            addLabel="Add entry"
            emptyState={empty}
            className="ddns-entries-card"
          />
        ) : (
          <Card
            className="ddns-entries-card"
            icon={<Globe size={17} aria-hidden="true" />}
            tone="cyan"
            title="Entries"
            subtitle="Domains that follow your home IP address."
            action={
              <Button size="sm" variant="secondary" icon={<Plus size={14} />} disabled>
                Add entry
              </Button>
            }
          >
            {empty}
          </Card>
        )}
      </div>
    </div>
  );
}
