import type { ReactNode } from "react";
import type { IpamAddress } from "../types";
import { BrandBadge, ClientTypeIcon } from "./ui";

export type DeviceMarks = { vendor?: string; type?: string };

// Marks for a log or proposal row, which stores an address and a MAC hint but no maker. The
// row at that address wins while its hint matches. Otherwise the hint alone gives the maker,
// only when every row with that hint agrees.
export function marksFor(rows: IpamAddress[], ip?: string, hint?: string): DeviceMarks {
  const hints = (a: IpamAddress) => a.mac_hints ?? [a.mac_hint];
  const at = rows.find((a) => a.ip === ip && (!hint || hints(a).includes(hint)));
  if (at) return { vendor: at.vendor, type: at.type };
  if (!hint) return {};
  const makers = new Set(rows.filter((a) => hints(a).includes(hint)).map((a) => a.vendor));
  const [vendor] = makers;
  return makers.size === 1 && vendor ? { vendor } : {};
}

// A device's name in a list: type icon, name, maker logo, as on the Clients page. Further
// lines go in `extra`, so the logo stays beside the name.
export default function DeviceName({
  vendor,
  type,
  children,
  extra,
}: DeviceMarks & { children?: ReactNode; extra?: ReactNode }) {
  return (
    <div className="client-cell">
      <ClientTypeIcon type={type} />
      <div>
        {children} <BrandBadge vendor={vendor} />
        {extra}
      </div>
    </div>
  );
}
