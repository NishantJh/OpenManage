import { LifeBuoy, Sun } from "lucide-react";
import type { AttentionItem, Device, RouterKind, WifiQualityWord } from "../types";
import { Button } from "./ui";
import { NetworkPicture } from "./NetworkPicture";
import type { InternetState } from "./internetHealth";

// The top card of Home: one sentence on how the network is, the one fact line, the next thing to
// do, and a picture. All numbers come from lists Home already holds.

export function heroVerdict(
  devices: Pick<Device, "role" | "status">[],
  needs: number,
  internet: InternetState | null = "unknown",
): { text: string; calm: boolean } {
  const offline = devices.filter((d) => d.status === "offline");
  if (devices.some((d) => d.role === "router" && d.status === "offline"))
    return { text: "Your main router is not answering.", calm: false };
  const down = internet === "down";
  if (needs > 0)
    return {
      text:
        (down ? "Your internet is down. " : "Your network is up. ") +
        needs +
        (needs === 1 ? " thing needs you." : " things need you."),
      calm: false,
    };
  if (down) return { text: "Your internet is down.", calm: false };
  if (offline.length > 0)
    return {
      text:
        offline.length +
        (offline.length === 1 ? " device is not answering." : " devices are not answering."),
      calm: false,
    };
  // A device that was never reached says nothing about the network, so it is not "working".
  const unchecked = devices.filter((d) => d.status === "unknown").length;
  if (unchecked > 0)
    return {
      text:
        unchecked +
        (unchecked === 1 ? " device has not been checked." : " devices have not been checked."),
      calm: false,
    };
  return { text: "Everything is working.", calm: true };
}

export default function HomeHero({
  devices,
  clientsNow,
  clientsBy,
  items,
  loading,
  greeting,
  apOnly = false,
  routerKind = "unknown",
  wifiQualityWord = null,
  internet = "unknown",
  onFix,
  onChecks,
  onTroubleshoot,
}: {
  devices: Device[];
  clientsNow: number | null;
  clientsBy: Record<string, number>;
  items: AttentionItem[];
  loading: boolean;
  greeting?: string;
  apOnly?: boolean;
  routerKind?: RouterKind;
  wifiQualityWord?: WifiQualityWord | null;
  /** null: this person may not read the line history. */
  internet?: InternetState | null;
  onFix: (first: AttentionItem) => void;
  onChecks: () => void;
  onTroubleshoot?: () => void;
}) {
  const v = heroVerdict(devices, items.length, internet);
  const online = devices.filter((d) => d.status === "online").length;
  return (
    <section
      className={"home-hero" + (v.calm && !loading ? " calm" : "")}
      aria-label="Network summary"
    >
      <div className="home-hero-text">
        <h1 className="sr-only">Home</h1>
        {greeting && (
          <div className="home-hero-eye">
            <Sun size={16} /> {greeting}
          </div>
        )}
        <h2>
          {loading
            ? "Checking your network."
            : v.text.split(/(?<=\.) /).map((part) => <span key={part}>{part}</span>)}
        </h2>
        <p>
          {online} of {devices.length} devices online
          {clientsNow !== null &&
            ", " +
              (clientsNow === 1 ? "1 phone or laptop" : clientsNow + " phones and laptops") +
              " connected"}
          {wifiQualityWord && ` · Wi-Fi: ${wifiQualityWord}`}
        </p>
        <div className="home-hero-actions">
          {items.length > 0 ? (
            <Button variant="primary" onClick={() => onFix(items[0])}>
              Fix the first one
            </Button>
          ) : (
            <Button variant="primary" onClick={onChecks}>
              See what was checked
            </Button>
          )}
          {onTroubleshoot && (
            <Button icon={<LifeBuoy size={16} />} onClick={onTroubleshoot}>
              Something's wrong?
            </Button>
          )}
        </div>
      </div>
      <NetworkPicture
        devices={devices}
        clientsBy={clientsBy}
        apOnly={apOnly}
        routerKind={routerKind}
        internet={internet}
      />
    </section>
  );
}
