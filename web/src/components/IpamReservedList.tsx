import { MoreHorizontal } from "lucide-react";
import type { IpamAddress } from "../types";
import type { ReservationDraft } from "./IpamReservations";
import { Card, DataTable, Menu, StatusPill, timeAgo } from "./ui";
import DeviceName from "./DeviceName";
import { hostSlug } from "./ipamMac";

// Every address the router keeps for one device. Without `onReserve` the list is read-only.
export default function IpamReservedList({
  addresses,
  onReserve,
}: {
  addresses: IpamAddress[];
  onReserve?: (draft: ReservationDraft) => void;
}) {
  const rows = addresses.filter(isReserved);
  const draft = (a: IpamAddress, op: "edit" | "remove"): ReservationDraft => ({
    op,
    deviceId: a.reservation_device_id!,
    targetIP: a.ip,
    ip: a.ip,
    name: op === "edit" ? hostSlug(a.hostname) || (a.name_suggestion ?? "") : "",
    macs: "",
  });
  return (
    <Card
      tone="blue"
      title="Reserved addresses"
      subtitle="Each of these devices always gets the same address."
    >
      <DataTable
        rowKey={(a) => a.ip}
        rows={rows}
        empty="No reservations yet. Reserve an address so a printer, camera or server never moves."
        columns={[
          { key: "ip", label: "IP address", render: (a) => <code>{a.ip}</code> },
          {
            key: "name",
            label: "Name",
            render: (a) => (
              <DeviceName vendor={a.vendor} type={a.type}>
                {a.label || a.hostname || <span className="muted">No name</span>}
              </DeviceName>
            ),
          },
          {
            key: "mac",
            label: "MAC",
            render: (a) => (
              <code className="ipam-mac">
                {(a.macs?.length ? a.macs : (a.mac_hints ?? [a.mac_hint]))
                  .filter(Boolean)
                  .join(", ") || "–"}
              </code>
            ),
          },
          {
            key: "seen",
            label: "Last seen",
            render: (a) =>
              a.last_seen ? (
                timeAgo(a.last_seen)
              ) : (
                <StatusPill tone="mute" dot={false}>
                  Not seen live
                </StatusPill>
              ),
          },
          ...(onReserve
            ? [
                {
                  key: "actions",
                  label: "",
                  render: (a: IpamAddress) =>
                    a.reservation_device_id ? (
                      <Menu
                        ariaLabel={"Actions for " + a.ip}
                        label=""
                        icon={<MoreHorizontal size={16} />}
                        items={[
                          {
                            label: "Edit reservation",
                            onSelect: () => onReserve(draft(a, "edit")),
                          },
                          {
                            label: "Remove reservation",
                            onSelect: () => onReserve(draft(a, "remove")),
                          },
                        ]}
                      />
                    ) : null,
                },
              ]
            : []),
        ]}
      />
    </Card>
  );
}

export const isReserved = (a: IpamAddress) =>
  Boolean(a.reservation_device_id) || a.sources.includes("reservation");
