import { useEffect, useState } from "react";
import { Radar, Upload } from "lucide-react";
import { apiJSON } from "../api";
import { notAvailableReason, useFeatureGates } from "../featureGates";
import type { Device } from "../types";
import {
  BrandBadge,
  Button,
  Callout,
  Card,
  DataTable,
  Segmented,
  Select,
  Skeleton,
  TextArea,
  TextInput,
} from "./ui";

export type SweepAddress = {
  ip: string;
  mac?: string;
  mac_hint?: string;
  vendor?: string;
  private?: boolean;
  name?: string;
};
type Sweep = { subnet: string; addresses: SweepAddress[] };

/** The maker column: the maker, or why there is none. */
export const sweepMaker = (a: SweepAddress) =>
  a.vendor || (a.private ? "Private Wi-Fi address" : "Unknown");
type Imported = { count: number; imported_at: string | null; source: string };

// One sweep hit: the address, then the imported name and masked MAC when known.
export function sweepLabel(a: { ip: string; name?: string; mac_hint?: string }): string {
  const detail = [a.name, a.mac_hint].filter(Boolean).join(", ");
  return detail ? `${a.ip} (${detail})` : a.ip;
}

// AO3 and AO7 for AP-only homes: a one-click ping sweep from an access point and an optional
// lease import. Both are read-only on the network and shown to the admin only.
export default function IpamApOnlyTools() {
  const gates = useFeatureGates();
  const on = gates?.ap_only ?? false;
  const [aps, setAPs] = useState<Device[]>([]);
  const [ap, setAP] = useState("");
  const [subnet, setSubnet] = useState("");
  const [sweep, setSweep] = useState<Sweep | null>(null);
  const [format, setFormat] = useState("openwrt");
  const [text, setText] = useState("");
  const [imported, setImported] = useState<Imported | null>(null);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  useEffect(() => {
    if (!on) return;
    apiJSON<Device[]>("/api/devices", "GET", undefined, "Could not load devices")
      .then((d) => setAPs(d.filter((x) => x.role === "access_point")))
      .catch(() => {});
    apiJSON<Imported>("/api/ipam/leases/import", "GET", undefined, "Could not load imports")
      .then(setImported)
      .catch(() => {});
  }, [on]);

  async function run() {
    setBusy("sweep");
    setError("");
    try {
      setSweep(
        await apiJSON<Sweep>(
          "/api/ipam/sweep",
          "POST",
          { device_id: ap, subnet: subnet.trim() },
          "Could not run the sweep",
        ),
      );
    } catch (e) {
      setSweep(null);
      setError(e instanceof Error ? e.message : "Could not run the sweep");
    } finally {
      setBusy("");
    }
  }
  async function doImport() {
    setBusy("import");
    setError("");
    setNotice("");
    try {
      const r = await apiJSON<{ imported: number; skipped: unknown[] | number }>(
        "/api/ipam/leases/import",
        "POST",
        { format, text },
        "Could not import",
      );
      setNotice(`Imported ${r.imported} leases.`);
      setText("");
      setImported(
        await apiJSON<Imported>(
          "/api/ipam/leases/import",
          "GET",
          undefined,
          "Could not load imports",
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not import");
    } finally {
      setBusy("");
    }
  }

  const na = (what: string) => (
    <Callout tone="info" title="Not available yet">
      {notAvailableReason(what)}
    </Callout>
  );
  return (
    <>
      <Card
        icon={<Radar size={16} />}
        title="Find devices (ping sweep)"
        tone="pink"
        subtitle="One click: an access point pings its own home network once and lists who answers. Read-only, nothing is stored."
      >
        {!gates ? (
          <Skeleton rows={2} />
        ) : !on ? (
          na("The ping sweep")
        ) : (
          <div className="ui-stack">
            <div className="ui-controls-row">
              <Select
                label="From access point"
                value={ap}
                onChange={(id) => {
                  setAP(id);
                  // Prefill the access point's own /24 from the address it is managed at.
                  const m = /^(\d{1,3}\.\d{1,3}\.\d{1,3})\.\d{1,3}$/.exec(
                    aps.find((d) => d.id === id)?.address ?? "",
                  );
                  if (m) setSubnet(m[1] + ".0/24");
                }}
                options={[
                  { value: "", label: "Choose an access point" },
                  ...aps.map((d) => ({ value: d.id, label: d.name })),
                ]}
              />
              <TextInput
                label="Its own network (private /24)"
                placeholder="192.168.1.0/24"
                value={subnet}
                onChange={setSubnet}
              />
            </div>
            <Button
              variant="secondary"
              disabled={!ap || !subnet.trim()}
              busy={busy === "sweep"}
              onClick={() => void run()}
            >
              Run sweep
            </Button>
            {sweep && (
              <div className="sweep-result">
                <p className="muted">
                  {sweep.addresses.length} {sweep.addresses.length === 1 ? "address" : "addresses"}{" "}
                  answered on {sweep.subnet}.
                </p>
                <DataTable<SweepAddress>
                  ariaLabel="Devices that answered the sweep"
                  rowKey={(a) => a.ip}
                  rows={sweep.addresses}
                  empty="Nothing answered."
                  columns={[
                    {
                      key: "ip",
                      label: "Address",
                      className: "sweep-ip",
                      render: (a) => <code>{a.ip}</code>,
                    },
                    {
                      key: "mac",
                      label: "MAC",
                      className: "sweep-mac",
                      render: (a) => <code>{a.mac ?? a.mac_hint ?? "—"}</code>,
                    },
                    { key: "name", label: "Name", render: (a) => a.name || "—" },
                    {
                      key: "vendor",
                      label: "Maker",
                      render: (a) => (
                        <span className="ui-client-name">
                          <BrandBadge vendor={a.vendor} size={16} />
                          {sweepMaker(a)}
                        </span>
                      ),
                    },
                  ]}
                />
              </div>
            )}
          </div>
        )}
      </Card>
      <Card
        icon={<Upload size={16} />}
        title="Import leases from your router"
        tone="pink"
        subtitle="Optional. Paste the lease list from a router OpenManage does not manage to show names in Addresses. Names only, and only for devices already seen on your network (run the sweep first); nothing is changed on any device."
      >
        {!gates ? (
          <Skeleton rows={2} />
        ) : !on ? (
          na("Lease import")
        ) : (
          <div className="ui-stack">
            <Segmented
              label="Format"
              value={format}
              onChange={setFormat}
              options={[
                { value: "openwrt", label: "OpenWrt" },
                { value: "dnsmasq", label: "dnsmasq" },
                { value: "isc", label: "ISC dhcpd" },
              ]}
            />
            <TextArea
              label="Lease list"
              rows={6}
              placeholder="Paste the lease file here (up to 4 MB)"
              value={text}
              onChange={setText}
            />
            <Button
              variant="secondary"
              disabled={!text.trim()}
              busy={busy === "import"}
              onClick={() => void doImport()}
            >
              Import leases
            </Button>
            {imported && imported.count > 0 && (
              <p className="muted">
                {imported.count} leases imported
                {imported.imported_at
                  ? " on " + new Date(imported.imported_at).toLocaleString()
                  : ""}
                . A new import replaces them.
              </p>
            )}
            {notice && <div className="notice">{notice}</div>}
          </div>
        )}
      </Card>
      {error && <Callout tone="error">{error}</Callout>}
    </>
  );
}
