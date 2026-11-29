import { useState } from "react";
import { Router } from "lucide-react";
import { apiJSON } from "../api";
import { AP_ONLY_REASON_ITEMS, AP_WORKS_SUMMARY, routerKindWords } from "../networkMode";
import type { Role, RouterFingerprint, RouterKind } from "../types";
import { Button, Callout, Card, Disclosure, Field, StatusPill, TextInput } from "./ui";

export const AP_ONLY_DISMISSED_KEY = "om_ap_only_home_dismissed";

function readDismissed(): boolean {
  try {
    return (
      typeof localStorage !== "undefined" && localStorage.getItem(AP_ONLY_DISMISSED_KEY) === "1"
    );
  } catch {
    return false;
  }
}

function saveDismissed() {
  try {
    if (typeof localStorage !== "undefined") localStorage.setItem(AP_ONLY_DISMISSED_KEY, "1");
  } catch {
    /* localStorage may be unavailable */
  }
}

function defaultGatewayGuess(devices: { address?: string }[]): string {
  const first = devices.find((d) => /^\d+\.\d+\.\d+\.\d+$/.test(d.address ?? ""))?.address;
  if (!first) return "192.168.1.1";
  const parts = first.split(".");
  return `${parts[0]}.${parts[1]}.${parts[2]}.1`;
}

export default function HomeApOnlyCard({
  role,
  simple = true,
  routerKind = "unknown",
  devices = [],
  onAddRouter,
  initialDismissed,
}: {
  role: Role;
  simple?: boolean;
  routerKind?: RouterKind;
  devices?: { address?: string }[];
  onAddRouter: (address?: string) => void;
  initialDismissed?: boolean;
}) {
  const [dismissed, setDismissed] = useState(() => initialDismissed ?? readDismissed());
  const [checkOpen, setCheckOpen] = useState(false);
  const [address, setAddress] = useState(() => defaultGatewayGuess(devices));
  const [checking, setChecking] = useState(false);
  const [checkError, setCheckError] = useState("");
  const [verdict, setVerdict] = useState<RouterFingerprint | null>(null);

  if (dismissed) return null;

  const canAdd = role !== "readonly";
  const canCheck = role === "admin";
  const effectiveKind: RouterKind = verdict?.kind ?? routerKind;

  async function runCheck() {
    const addr = address.trim();
    if (!addr) {
      setCheckError("Enter your main router's local IPv4 address.");
      return;
    }
    setChecking(true);
    setCheckError("");
    try {
      const res = await apiJSON<RouterFingerprint>(
        "/api/router/check",
        "POST",
        { address: addr },
        "Could not check that router address",
      );
      setVerdict(res);
    } catch (e) {
      setCheckError(e instanceof Error ? e.message : "Could not check that router address");
    } finally {
      setChecking(false);
    }
  }

  return (
    <Card
      className="home-ap-only-card"
      icon={<Router size={16} />}
      tone="gray"
      title="Your main router is not managed by OpenManage"
      subtitle="DHCP, DNS, and firewall tools stay off. Everything for your access points works."
      action={
        <div className="home-ap-only-head-actions">
          <StatusPill tone={effectiveKind === "openwrt" ? "info" : "mute"} dot={false}>
            {effectiveKind === "openwrt" ? "OpenWrt detected" : "Router not managed"}
          </StatusPill>
          <Button
            size="sm"
            variant="ghost"
            onClick={() => {
              saveDismissed();
              setDismissed(true);
            }}
          >
            OK
          </Button>
        </div>
      }
    >
      <p className="muted">{AP_WORKS_SUMMARY}</p>
      <div className="home-ap-only-status muted">{routerKindWords(effectiveKind)}</div>

      {(canAdd || canCheck) && (
        <div className="home-ap-only-actions">
          {canAdd && (
            <Button
              variant="secondary"
              onClick={() => onAddRouter(verdict?.kind === "openwrt" ? verdict.address : undefined)}
            >
              Add an OpenWrt router
            </Button>
          )}
          {canCheck && (
            <Button
              variant="secondary"
              ariaExpanded={checkOpen}
              onClick={() => setCheckOpen((open) => !open)}
            >
              Check my router
            </Button>
          )}
        </div>
      )}

      {canCheck && checkOpen && (
        <div className="home-ap-only-check">
          <p className="muted">
            Reads only the router web login page header and SSH banner once on click. No password or
            login is sent.
          </p>
          <div className="ui-controls-row">
            <Field label="Main router IP address" help="Private IPv4 only, e.g. 192.168.1.1.">
              <TextInput
                value={address}
                onChange={setAddress}
                placeholder="192.168.1.1"
                maxLength={45}
                disabled={checking}
              />
            </Field>
            <Button variant="secondary" busy={checking} onClick={() => void runCheck()}>
              Check now
            </Button>
          </div>
          {checkError && <Callout tone="error">{checkError}</Callout>}
          {verdict && (
            <Callout tone={verdict.kind === "openwrt" ? "ok" : "info"}>
              <div>
                <b>{verdict.label || routerKindWords(verdict.kind)}</b> ({verdict.address}).{" "}
                {verdict.kind === "openwrt"
                  ? "This router looks like OpenWrt and can be added to unlock DHCP, DNS, and firewall tools."
                  : verdict.kind === "other"
                    ? "OpenManage leaves non-OpenWrt routers unmanaged."
                    : "No OpenWrt LuCI web page answered on HTTP."}
              </div>
              {verdict.kind === "openwrt" && canAdd && (
                <Button size="sm" variant="secondary" onClick={() => onAddRouter(verdict.address)}>
                  Add OpenWrt router at {verdict.address}
                </Button>
              )}
            </Callout>
          )}
        </div>
      )}

      {simple ? (
        <Disclosure title="What changes without a managed router?">
          <p className="muted">
            OpenManage never logs into or modifies a router you did not add. Pages that need router
            control stay clearly marked and ready whenever you add an OpenWrt router later.
          </p>
        </Disclosure>
      ) : (
        <Disclosure title="Features needing an OpenWrt router" count={AP_ONLY_REASON_ITEMS.length}>
          <ul className="ap-only-reason-list">
            {AP_ONLY_REASON_ITEMS.map((item) => (
              <li key={item.id}>
                <b>{item.feature}:</b> {item.reason} (
                {item.requires === "dhcp" ? "needs managed DHCP" : "needs OpenWrt router"})
              </li>
            ))}
          </ul>
        </Disclosure>
      )}
    </Card>
  );
}
