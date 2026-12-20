import { useState } from "react";
import { Cable, HelpCircle, Server, Wifi } from "lucide-react";
import { navigate } from "../nav";
import type { IpamHolder } from "../types";
import { BrandBadge, Button, timeAgo } from "./ui";
import DeviceDetailDrawer from "./clients/DeviceDetailDrawer";

const kindIcon = { wifi: Wifi, wired: Cable, managed: Server, unknown: HelpCircle } as const;
const kindText = {
  wifi: "Wi-Fi",
  wired: "Cable",
  managed: "Managed by OpenManage",
  unknown: "Not placed yet",
} as const;

// "Who is that?" for an address finding: what each device behind the address is and where it
// connects, from data the app already stores (no new poll). Shared by every finding card
// (conflicts, DHCP check). Shows nothing when the app knows nothing more than the address.
export default function IpamHolders({
  holders,
  simple = false,
  isAdmin = false,
}: {
  holders?: IpamHolder[];
  simple?: boolean;
  isAdmin?: boolean;
}) {
  const [open, setOpen] = useState<IpamHolder | null>(null);
  if (!holders || holders.length === 0) return null;
  return (
    <div className="ipam-holders" aria-label="Devices at this address">
      <p className="muted">{holders.length === 1 ? "The device" : "The devices"}</p>
      <ul>
        {holders.map((h, i) => {
          const Icon = kindIcon[h.kind] ?? HelpCircle;
          const title = h.name || h.guess || "Unknown device";
          return (
            <li key={h.ip + (h.mac_hint ?? "") + i} className="ipam-holder">
              <Icon size={16} aria-hidden="true" />
              <span className="ipam-holder-body">
                <b>
                  {title} <BrandBadge vendor={h.vendor} size={16} />
                </b>
                {h.name && h.guess && <span className="muted"> · {h.guess}</span>}
                <span className="muted">
                  {" · "}
                  {h.ip}
                  {h.mac_hint ? " · " + h.mac_hint : ""}
                </span>
                <span className="ipam-holder-where">
                  {h.where ??
                    (h.kind === "unknown"
                      ? "No stored place yet. Check the device itself."
                      : kindText[h.kind])}
                  {h.last_seen &&
                    (h.connected ? " · connected now" : " · last seen " + timeAgo(h.last_seen))}
                </span>
              </span>
              {h.client_id && (
                <Button size="sm" variant="secondary" onClick={() => setOpen(h)}>
                  Details
                </Button>
              )}
              {isAdmin && h.device_id && (
                <Button
                  size="sm"
                  variant="secondary"
                  onClick={() => navigate("/devices/" + encodeURIComponent(h.device_id ?? ""))}
                >
                  Open
                </Button>
              )}
            </li>
          );
        })}
      </ul>
      {open?.client_id && (
        <DeviceDetailDrawer
          clientId={open.client_id}
          label={open.name || open.guess || open.ip}
          vendor={open.vendor}
          simple={simple}
          isAdmin={isAdmin}
          onClose={() => setOpen(null)}
        />
      )}
    </div>
  );
}
