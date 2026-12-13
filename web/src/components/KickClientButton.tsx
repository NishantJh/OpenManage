import { useState } from "react";
import { apiJSON } from "../api";
import { useNetworkState } from "../networkState";
import type { Role } from "../types";
import { Button, useConfirm, useToast } from "./ui";

// Kick off Wi-Fi: disconnects one connected client now. Always an explicit click plus a
// confirm; never automatic. The client may rejoin at once, so the confirm says so.
export default function KickClientButton({
  clientId,
  label,
  connected,
  role,
}: {
  clientId: string;
  label: string;
  connected: boolean;
  role: Role;
}) {
  const [busy, setBusy] = useState(false);
  const { confirm, dialog } = useConfirm();
  const toast = useToast();
  const { refresh } = useNetworkState();
  if (!connected || role === "readonly") return null;
  async function kick() {
    const ok = await confirm({
      title: "Disconnect " + label + "?",
      body: "This device is kicked off Wi-Fi now. Nothing else changes. It can rejoin at once with its saved password.",
      confirmLabel: "Disconnect",
      danger: true,
    });
    if (!ok) return;
    setBusy(true);
    try {
      await apiJSON<{ kicked: boolean }>(
        "/api/wifi-clients/" + encodeURIComponent(clientId) + "/kick",
        "POST",
        { ban_seconds: 0 },
        "Could not disconnect this device",
      );
      toast(
        label.charAt(0).toUpperCase() +
          label.slice(1) +
          " was disconnected. It may rejoin in a moment.",
        "ok",
      );
      window.setTimeout(() => void refresh(), 4000);
    } catch (e) {
      toast(e instanceof Error ? e.message : "Could not disconnect this device", "bad");
    } finally {
      setBusy(false);
    }
  }
  return (
    <>
      <Button
        size="sm"
        variant="ghost"
        busy={busy}
        ariaLabel={"Disconnect " + label + " from Wi-Fi"}
        onClick={() => void kick()}
      >
        Disconnect
      </Button>
      {dialog}
    </>
  );
}
