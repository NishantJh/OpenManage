import { useCallback, useEffect, useRef, useState } from "react";
import { apiFetch, apiJSON } from "../../api";
import type { ChatDestination, GuestPassCreated, GuestWifiGroup, GuestWifiGroups } from "../../types";

export type SharePhase = "network" | "choice" | "qr" | "send" | "done";
export type Load<T> =
  | { phase: "loading" }
  | { phase: "error"; message: string }
  | { phase: "ready"; data: T };

export const shareExpiries = [
  { value: "24h", label: "1 day" },
  { value: "168h", label: "7 days" },
  { value: "720h", label: "30 days" },
];

// One flow, one device write at most: a personal pass reloads the guest radio, so it needs
// the acknowledgement. Shared-password codes never touch a device.
export function useShareGuest() {
  const [groups, setGroups] = useState<Load<GuestWifiGroups>>({ phase: "loading" });
  const [phase, setPhase] = useState<SharePhase>("network");
  const [group, setGroup] = useState<GuestWifiGroup | null>(null);
  const [mode, setMode] = useState<"shared" | "personal">("shared");
  const [expiry, setExpiry] = useState("24h");
  const [ack, setAck] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [pass, setPass] = useState<GuestPassCreated | null>(null);
  const [qr, setQr] = useState<string | null>(null);
  const [dests, setDests] = useState<Load<ChatDestination[]> | null>(null);
  const [destID, setDestID] = useState("");
  const [includeText, setIncludeText] = useState(false);
  const [sent, setSent] = useState("");
  const [sentBusy, setSentBusy] = useState(false);
  const qrRef = useRef<string | null>(null);

  const dropQR = useCallback(() => {
    if (qrRef.current) URL.revokeObjectURL(qrRef.current);
    qrRef.current = null;
    setQr(null);
  }, []);

  useEffect(() => () => { if (qrRef.current) URL.revokeObjectURL(qrRef.current); }, []);

  const load = useCallback(async () => {
    setGroups({ phase: "loading" });
    try {
      setGroups({ phase: "ready", data: await apiJSON<GuestWifiGroups>("/api/guest-wifi", "GET", undefined, "Could not load guest networks") });
    } catch (e) {
      setGroups({ phase: "error", message: e instanceof Error ? e.message : "Could not load guest networks" });
    }
  }, []);

  useEffect(() => { void load(); }, [load]);

  const reset = useCallback(() => {
    dropQR();
    setPhase("network"); setGroup(null); setMode("shared"); setExpiry("24h");
    setAck(false); setError(""); setPass(null); setDests(null); setDestID("");
    setIncludeText(false); setSent("");
  }, [dropQR]);

  const choose = useCallback((next: GuestWifiGroup) => {
    dropQR();
    setGroup(next); setError(""); setPass(null); setMode("shared"); setAck(false); setPhase("choice");
  }, [dropQR]);

  const qrPath = useCallback((created: GuestPassCreated | null) => {
    if (!group) return null;
    if (mode === "personal") {
      return created ? `/api/devices/${created.device_id}/guest-pass-keys/${created.id}/qr.svg` : null;
    }
    return group.qr_device_id && group.qr_section
      ? `/api/devices/${group.qr_device_id}/guest-wifi/${group.qr_section}/qr.svg`
      : null;
  }, [group, mode]);

  const loadQR = useCallback(async (created: GuestPassCreated | null) => {
    const path = qrPath(created);
    if (!path) throw Error("This network cannot show a QR code.");
    const r = await apiFetch(path);
    if (!r.ok) {
      let message = "Could not make the QR code";
      try { message = (await r.json()).error || message; } catch { /* keep default */ }
      throw Error(message);
    }
    const url = URL.createObjectURL(await r.blob());
    dropQR();
    qrRef.current = url;
    setQr(url);
  }, [dropQR, qrPath]);

  const create = useCallback(async () => {
    if (!group) return;
    setBusy(true); setError("");
    let created: GuestPassCreated | null = pass;
    try {
      if (mode === "personal" && !created) {
        if (!ack) throw Error("Confirm the guest Wi-Fi restart first.");
        const deviceID = group.qr_device_id ?? group.devices[0]?.device_id;
        const section = group.qr_section ?? group.devices[0]?.section;
        created = await apiJSON<GuestPassCreated>(`/api/devices/${deviceID}/guest-pass-keys`, "POST",
          { section, lifetime: expiry }, "Could not create the guest pass");
        setPass(created);
      }
      await loadQR(created);
      setPhase("qr");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not prepare the code");
    } finally {
      setBusy(false);
    }
  }, [ack, expiry, group, loadQR, mode, pass]);

  const openSend = useCallback(async () => {
    setError(""); setSent(""); setDests({ phase: "loading" }); setPhase("send");
    try {
      const list = await apiJSON<ChatDestination[]>("/api/chat-destinations", "GET", undefined, "Could not load chat destinations");
      setDests({ phase: "ready", data: list.filter(d => !d.disabled) });
    } catch (e) {
      setDests({ phase: "error", message: e instanceof Error ? e.message : "Could not load chat destinations" });
    }
  }, []);

  const send = useCallback(async () => {
    if (!group || !destID) return;
    setSentBusy(true); setError("");
    try {
      const path = mode === "personal" && pass
        ? `/api/devices/${pass.device_id}/guest-pass-keys/${pass.id}/send`
        : `/api/devices/${group.qr_device_id}/guest-wifi/${group.qr_section}/send`;
      await apiJSON(path, "POST", {
        destination_id: destID, confirm_passphrase_leaves_network: true, include_passphrase_text: includeText,
      }, "Could not send the QR code");
      setSent("Sent. The code is in that chat.");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not send the QR code");
    } finally {
      setSentBusy(false);
    }
  }, [destID, group, includeText, mode, pass]);

  const download = useCallback(() => {
    if (!qr || !group) return;
    const a = document.createElement("a");
    a.href = qr;
    a.download = "guest-wifi-" + (group.ssid || "guest").replace(/[^a-z0-9]+/gi, "-").toLowerCase() + ".svg";
    a.click();
  }, [group, qr]);

  const remove = useCallback(async () => {
    if (!pass) return;
    setBusy(true); setError("");
    try {
      await apiJSON(`/api/devices/${pass.device_id}/guest-pass-keys/${pass.id}`, "DELETE", undefined, "Could not remove the guest pass");
      reset();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not remove the guest pass");
    } finally {
      setBusy(false);
    }
  }, [pass, reset]);

  return {
    groups, phase, setPhase, group, mode, setMode, expiry, setExpiry, ack, setAck,
    busy, error, pass, qr, dests, destID, setDestID, includeText, setIncludeText,
    sent, sentBusy, load, reset, choose, create, openSend, send, download, remove,
  };
}
