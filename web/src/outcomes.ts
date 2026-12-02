// Plain-language outcomes for changes that restart a radio. The notice says what the user
// will feel; the technical string stays behind the "Technical details" disclosure.
export type Outcome = { notice: string; technical: string };

function joinNames(names: string[]): string {
  const unique = [...new Set(names.map((n) => n.trim()).filter(Boolean))];
  if (unique.length === 0) return "the access points in this change";
  if (unique.length === 1) return unique[0];
  if (unique.length === 2) return unique[0] + " and " + unique[1];
  return unique.slice(0, -1).join(", ") + " and " + unique[unique.length - 1];
}

export function radioRestartOutcome(apNames: string[], seconds = 20): Outcome {
  const names = [...new Set(apNames.map((n) => n.trim()).filter(Boolean))];
  const where = joinNames(apNames);
  const each = names.length > 1 ? " each" : "";
  return {
    notice: `Phones and laptops on ${where} drop Wi-Fi for about ${seconds} seconds${each}, then reconnect.`,
    technical:
      "Each radio restarts and applies its new settings. Access points are changed one at a time, read back over a fresh connection, and rolled back automatically within 60 seconds if the device stops responding.",
  };
}

export function roamingOutcome(ssid: string, apCount: number): Outcome {
  const network = ssid.trim() || "this network";
  const where =
    apCount === 1
      ? "the access point"
      : apCount > 1
        ? `${apCount} access points`
        : "the access points";
  return {
    notice: `Phones and laptops on ${network} drop Wi-Fi for about 20 seconds while ${where} restart, then reconnect.`,
    technical:
      "The roaming profile sets 802.11r (fast roaming), 802.11k (neighbour reports) and 802.11v (steering) where the access point supports it. Each device is changed one at a time, read back over a fresh connection, and rolled back automatically within 60 seconds if it stops responding.",
  };
}

export const glossary: Record<"VLAN" | "DHCP" | "DFS" | "802.11r" | "802.11k" | "802.11v", string> =
  {
    VLAN: "A separate logical network on the same cables. Devices on different VLANs cannot reach each other unless a firewall rule allows it.",
    DHCP: "The service that gives devices an address on the network when they connect.",
    DFS: "Channels shared with radar. A Wi-Fi access point must leave the channel when it detects radar, which drops its clients briefly. Some countries have no radar rules in the device's regulatory database, so DFS channels cannot be used there.",
    "802.11r":
      "Fast roaming. A device can move to the next access point without repeating the full sign-in.",
    "802.11k":
      "Neighbour reports. The access point tells a device which other access points are nearby, so it can choose a better one.",
    "802.11v":
      "Network steering. The network can suggest that a device move to a stronger access point.",
  };
