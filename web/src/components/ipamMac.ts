import type { IpamAddress } from "../types";

/** Full MACs when the server sent them (administrators), otherwise the masked hints. */
export const macText = (macs: string[] | undefined, hints: string[] | undefined) =>
  (macs?.length ? macs : (hints ?? [])).join(", ");

/** The full MAC of a masked hint at an address (administrators only); the hint otherwise. */
export function fullMacAt(addresses: IpamAddress[] | undefined, ip: string, hint: string) {
  const full = addresses
    ?.find((a) => a.ip === ip)
    ?.macs?.find((m) => m.slice(0, 8) === hint.slice(0, 8));
  return full ?? hint;
}
