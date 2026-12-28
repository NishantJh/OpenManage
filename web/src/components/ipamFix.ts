import type { IpamConflict, IpamFixOption } from "../types";
import type { ReservationDraft } from "./IpamReservations";

// Plain words for the guided fix the server planned (cmd/openmanage/ipam_fix.go). The server
// decides the cause and which reservation changes can work; this file only names them.
export type FixText = { title: string; cause: string; nothing?: string };

const wait = "Nothing to fix. This warning goes away by itself.";

export function fixText(c: IpamConflict): FixText | null {
  const f = c.fix;
  if (!f) return null;
  const ip = c.ip ?? "",
    n = (c.mac_hints ?? []).length,
    names = c.ips?.length ?? 2;
  switch (f.cause) {
    case "private_only":
      return {
        title: `${ip} was claimed by random private addresses`,
        cause:
          "Phones and laptops hide behind a random private address that changes. Most likely one device changed address and left an old lease behind.",
        nothing: "Nothing to fix. The old lease runs out by itself and this warning goes away.",
      };
    case "private_vs_stable":
      return {
        title: `${ip} is claimed by ${n} devices`,
        cause:
          "One of them uses a random private address, so it is probably a phone with an old lease. The other is a real device. Reserve the address for the real device and the phone gets a new one when it renews.",
      };
    case "same_maker":
      return {
        title: `${ip} is claimed by ${n} addresses from the same maker`,
        cause:
          "Same maker on both, so most likely one device connected by cable and Wi-Fi at the same time. One reservation for both ends the warning.",
      };
    case "different_devices":
      return {
        title: `${ip} is claimed by ${n} different devices`,
        cause:
          "Different makers, so two real devices want one address. Pick the one that should keep it. The other gets a new address when it renews.",
      };
    case "two_links":
      return {
        title: `${ip}: one device on two connections`,
        cause:
          "This device is connected twice to the same network, usually by cable and Wi-Fi. Both connections answer for this address, so it looks like two devices. Renewing leases does not change that.",
        nothing:
          "To end it, turn off one connection on the device, for example its Wi-Fi. Leaving it as it is does no harm in most networks.",
      };
    case "moving":
      return {
        title: `${ip}: one device is about to move`,
        cause: "One of these devices has its own reserved address and moves there when it renews.",
        nothing: wait,
      };
    case "reserved_other":
      return {
        title: `${ip} is reserved, but another device is using it`,
        cause:
          "The router gives this address only to the reserved device. The other device gets a new address when it renews, usually within a day. If it is still here after that, it has a fixed address set on the device itself: change it there.",
      };
    case "two_entries":
      return {
        title: `${ip} has two reservations`,
        cause:
          "Two reservations name this address for different devices. Only one can have it. Pick the one to keep; the other reservation is removed.",
      };
    case "mac_two_entries":
      return {
        title: "One device has two reservations",
        cause:
          "The same device is reserved for two addresses. The router can only use one. Pick the address to keep; the other reservation is removed.",
      };
    case "name_moving":
      return {
        title: `One name on ${names} addresses`,
        cause:
          "This device has a reserved address but still holds its old one. It moves to the reserved address when it renews, or when you reconnect it.",
        nothing: wait,
      };
    case "name_other_mac":
      return {
        title: `One name on ${names} addresses`,
        cause:
          "The name has a reserved address, but the device now shows up with a different MAC, so the router gave it another address. This happens when a phone changes its private address, or a device switches between cable and Wi-Fi.",
      };
    case "name_two_leases":
      return {
        title: `One name on ${names} addresses`,
        cause:
          "Usually one device holding two leases, for example on cable and Wi-Fi, or after it changed address. The old lease runs out by itself. If these are two real devices, give one its own name.",
      };
    default:
      return {
        title: `One name on ${names} addresses`,
        cause:
          "Two addresses show the same name. If these are two real devices, give one its own name.",
      };
  }
}

export function optionLabel(o: IpamFixOption, cause: string): string {
  const who = (o.mac_hints ?? []).join(" and "),
    now = o.lease ? " (has the lease now)" : o.live ? " (here now)" : "";
  switch (o.action) {
    case "reserve":
      return cause === "same_maker"
        ? `Keep ${o.ip} for both (one device)`
        : `Keep ${o.ip} for ${who}${now}`;
    case "give":
      return `Give ${o.ip} to the device using it now (${who})`;
    case "merge":
      return `Same device: add its new MAC, so it moves back to ${o.ip}`;
    case "rename":
      return `Give ${o.ip} its own name`;
    default:
      return o.other_ip
        ? `Keep ${o.ip}${now}, remove the reservation for ${o.other_ip}`
        : `Keep ${o.ip} for ${who}${now}`;
  }
}

// The reservation form draft an option opens. Nothing is sent until Preview.
export function optionDraft(o: IpamFixOption): ReservationDraft {
  return {
    op: o.op,
    deviceId: o.device_id,
    section: o.section,
    targetIP: o.target_ip,
    targetMAC: o.target_mac,
    targetName: o.target_name,
    ip: o.op === "remove" ? (o.other_ip ?? o.ip ?? "") : (o.ip ?? ""),
    name: o.name ?? "",
    macs: "",
    fromIP: o.from_ip,
    fromPrefixes: o.from_ip_prefixes,
    addMacs: o.add_macs,
    needName: o.action === "rename",
  };
}
