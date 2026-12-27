import { useState } from "react";
import { apiJSON } from "../api";
import type { RadiusStatus } from "../types";
import { Button, Callout, CopyBlock, FeatureOff, useConfirm } from "./ui";

const port = (status: RadiusStatus) => status.listen_addr.split(":").pop() || "1812";

// The part of turning Wi-Fi sign-in on that the app cannot do itself, for this install.
export function portStep(status: RadiusStatus, host: string): { text: string; command: string } {
  const p = port(status);
  if (status.install === "docker") {
    const ip = status.server_address || (/^\d+\.\d+\.\d+\.\d+$/.test(host) ? host : "192.168.1.10");
    return {
      text: `Docker install: access points cannot reach it until the port is published. In compose.yaml, under app, ports, add this line (your server's LAN address), then run: docker compose up -d`,
      command: `      - "${ip}:${p}:${p}/udp"`,
    };
  }
  if (status.install?.startsWith("windows"))
    return {
      text: "Windows install: allow the port through the firewall. Run once in an administrator terminal.",
      command: `netsh advfirewall firewall add rule name="OpenManage Wi-Fi sign-in" dir=in action=allow protocol=UDP localport=${p} profile=private`,
    };
  return {
    text: "Allow this port from your access points in the server's firewall. With ufw:",
    command: `sudo ufw allow ${p}/udp`,
  };
}

// Off card, or the on state with its switch and the port step.
export default function RadiusSwitch({
  status,
  onChanged,
}: {
  status: RadiusStatus;
  onChanged: () => Promise<void> | void;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const { confirm, dialog } = useConfirm();
  async function set(enabled: boolean) {
    const ok = await confirm(
      enabled
        ? {
            title: "Turn on Wi-Fi sign-in?",
            body: "OpenManage starts listening on UDP 1812 on this server. Your Wi-Fi is not changed. Never forward this port from the internet.",
            confirmLabel: "Turn on",
          }
        : {
            title: "Turn off Wi-Fi sign-in?",
            body: "Access points set up to check Wi-Fi users here will stop letting people join. Users and secrets are kept.",
            confirmLabel: "Turn off",
            danger: true,
          },
    );
    if (!ok) return;
    setBusy(true);
    setError("");
    try {
      await apiJSON("/api/radius/enabled", "PUT", { enabled }, "Could not change Wi-Fi sign-in");
      await onChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not change Wi-Fi sign-in");
    } finally {
      setBusy(false);
    }
  }
  const failed = error && <Callout tone="error">{error}</Callout>;
  if (!status.enabled)
    return (
      <>
        <FeatureOff
          title="Wi-Fi sign-in is off"
          does="Each person joins Wi-Fi with their own username and password, so you can remove one person without changing anyone else's. Your Wi-Fi stays as it is until you set an access point up for it."
          needs={
            status.key_ready === false
              ? "Needs an encryption key first: set OPENMANAGE_ENCRYPTION_KEY on the server and restart it."
              : status.install === "docker"
                ? "Needs an access point with full wpad, and one line in compose.yaml (shown after you turn it on)."
                : "Needs an access point with full wpad, and UDP 1812 open on this server."
          }
          turnOn={status.key_ready !== false && { busy, onClick: () => void set(true) }}
        >
          {failed}
        </FeatureOff>
        {dialog}
      </>
    );
  const step = portStep(status, window.location.hostname);
  return (
    <>
      <Callout tone="ok">
        <span>
          Wi-Fi sign-in is on, listening on UDP <b>{status.listen_addr}</b>.
          {status.dropped_packets > 0 && ` Ignored packets since start: ${status.dropped_packets}.`}
          {status.env_managed && " Set by OPENMANAGE_RADIUS_LISTEN on the server."}
        </span>
        {!status.env_managed && (
          <Button size="sm" busy={busy} disabled={busy} onClick={() => set(false)}>
            Turn off
          </Button>
        )}
      </Callout>
      {failed}
      <p>{step.text}</p>
      <CopyBlock tabs={[{ key: "step", label: "the port step", text: step.command }]} />
      {dialog}
    </>
  );
}
