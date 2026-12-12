import { useCallback, useEffect, useState } from "react";
import { AlertTriangle, RefreshCw, ShieldBan } from "lucide-react";
import type { Device, DeviceSettings } from "../../types";
import { apiJSON } from "../../api";
import { Button, Callout, Card, DataTable, EmptyState, StatusPill } from "../ui";

type BlockedRow = {
  id: string;
  source: string;
  kind: "IP set" | "Firewall rule";
  target: string;
  detail: string;
};

function opt(section: { options: { name: string; value?: string }[] }, name: string): string {
  return section.options.find((o) => o.name === name)?.value?.trim() ?? "";
}

export function extractBlockedClients(settings: DeviceSettings | null): BlockedRow[] {
  if (!settings) return [];
  const sections = settings.packages.firewall?.sections ?? [];
  const rows: BlockedRow[] = [];
  for (const s of sections) {
    if (s.type === "ipset") {
      const name = opt(s, "name") || s.name;
      const match = opt(s, "match") || "address";
      const entries = opt(s, "entry")
        .split(/[\s,]+/)
        .map((v) => v.trim())
        .filter(Boolean);
      if (entries.length === 0) {
        rows.push({
          id: `ipset:${s.name}`,
          source: name,
          kind: "IP set",
          target: "(empty set)",
          detail: match,
        });
      } else {
        for (const entry of entries) {
          rows.push({
            id: `ipset:${s.name}:${entry}`,
            source: name,
            kind: "IP set",
            target: entry,
            detail: match,
          });
        }
      }
    } else if (s.type === "rule") {
      const action = opt(s, "target").toUpperCase();
      if (action !== "DROP" && action !== "REJECT") continue;
      const client = opt(s, "src_mac") || opt(s, "src_ip") || opt(s, "ipset");
      if (!client) continue;
      rows.push({
        id: `rule:${s.name}`,
        source: opt(s, "name") || s.name,
        kind: "Firewall rule",
        target: client,
        detail: action,
      });
    }
  }
  return rows;
}

export default function BlockedClientsTab({
  router,
  onOpenFirewall,
}: {
  router: Device;
  onOpenFirewall: () => void;
}) {
  const [settings, setSettings] = useState<DeviceSettings | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const data = await apiJSON<DeviceSettings>(
        "/api/devices/" + encodeURIComponent(router.id) + "/settings",
        "GET",
        undefined,
        "Could not read firewall rules",
      );
      setSettings(data);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not read firewall rules");
    } finally {
      setLoading(false);
    }
  }, [router.id]);

  useEffect(() => {
    void load();
  }, [load]);

  const rows = extractBlockedClients(settings);

  return (
    <Card
      icon={<ShieldBan size={16} />}
      tone="teal"
      title="Blocked clients"
      subtitle={`IP sets and client block rules stored for ${router.name}.`}
      action={
        <Button variant="secondary" size="sm" onClick={onOpenFirewall}>
          Manage in Firewall
        </Button>
      }
    >
      {error && (
        <Callout tone="error" icon={<AlertTriangle size={15} />}>
          <span>{error}</span>
          <Button variant="secondary" size="sm" onClick={() => void load()}>
            <RefreshCw size={15} /> Retry
          </Button>
        </Callout>
      )}
      {loading && !error && <p className="muted">Reading firewall rules…</p>}
      {!loading && !error && rows.length === 0 && (
        <EmptyState
          tone="teal"
          title="No blocked clients yet. Client block rules and IP sets from Firewall appear here."
          action={
            <Button variant="secondary" size="sm" onClick={onOpenFirewall}>
              Open Firewall
            </Button>
          }
        />
      )}
      {!loading && !error && rows.length > 0 && (
        <DataTable
          rows={rows}
          rowKey={(r) => r.id}
          empty="No blocked clients."
          columns={[
            { key: "source", label: "Rule or set", render: (r) => r.source },
            {
              key: "kind",
              label: "Type",
              render: (r) => <StatusPill tone="info">{r.kind}</StatusPill>,
            },
            { key: "target", label: "Client / entry", render: (r) => <code>{r.target}</code> },
            { key: "detail", label: "Match / action", render: (r) => r.detail },
            {
              key: "action",
              label: "Unblock",
              render: () => (
                <Button variant="ghost" size="sm" onClick={onOpenFirewall}>
                  Edit in Firewall
                </Button>
              ),
            },
          ]}
        />
      )}
    </Card>
  );
}
