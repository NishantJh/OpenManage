import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { QrCode, EyeOff, AlertTriangle, KeyRound, Send } from "lucide-react";
import { apiFetch, apiJSON } from "../api";
import GuestPassPreview, { type GuestPassReadyTarget } from "./GuestPassPreview";
import GuestPassKeys from "./GuestPassKeys";
import { devicesByRadio } from "./guest/guestWifiGroups";
import type { ChatDestination, Device, GuestWifiGroup, GuestWifiGroups } from "../types";
import {
  Button,
  Callout,
  Card,
  Checkbox,
  EmptyState,
  Field,
  Modal,
  SecretReveal,
  Select,
  StatusPill,
  shortTime,
  Loading,
} from "./ui";
import { navigate } from "../nav";

async function loadWifiKey(deviceID: string, section: string): Promise<string> {
  const r = await apiJSON<{ key: string }>(
    "/api/devices/" + deviceID + "/wifi/" + encodeURIComponent(section) + "/reveal",
    "POST",
    {},
    "Could not read the password",
  );
  return r.key;
}

// Shows one join-Wi-Fi QR per guest network, merged from every device that carries it.
// Nothing is sent to a device. The image is held only as a blob URL in memory while shown;
// the passphrase is inside the image and is never displayed as text.
export default function GuestWifiQR({
  devices,
  role,
  refreshKey = 0,
}: {
  devices: Device[];
  role: string;
  refreshKey?: number;
}) {
  const [data, setData] = useState<GuestWifiGroups | null>(null),
    [loading, setLoading] = useState(true),
    [error, setError] = useState("");
  const [shown, setShown] = useState<{ key: string; url: string } | null>(null),
    [busy, setBusy] = useState(""),
    [pick, setPick] = useState("");
  const [readyPassTargets, setReadyPassTargets] = useState<GuestPassReadyTarget[]>([]);
  const [passRefreshKey, setPassRefreshKey] = useState(0);
  const [sendTarget, setSendTarget] = useState<{
      group: GuestWifiGroup;
      deviceID: string;
      section: string;
      deviceName: string;
    } | null>(null),
    [dests, setDests] = useState<ChatDestination[] | null>(null),
    [destID, setDestID] = useState(""),
    [confirmLeaves, setConfirmLeaves] = useState(false),
    [withText, setWithText] = useState(false),
    [sending, setSending] = useState(false),
    [sendError, setSendError] = useState(""),
    [sendDone, setSendDone] = useState("");

  useEffect(() => {
    let live = true;
    setLoading(true);
    setError("");
    setShown(null);
    apiJSON<GuestWifiGroups>("/api/guest-wifi", "GET", undefined, "Could not load guest networks")
      .then((d) => {
        if (live) setData(d);
      })
      .catch((e) => {
        if (live) setError(e instanceof Error ? e.message : "Could not load guest networks");
      })
      .finally(() => {
        if (live) setLoading(false);
      });
    return () => {
      live = false;
    };
  }, [devices.map((d) => d.id).join(), refreshKey]);

  const groups = data?.groups ?? [];
  const representative = (g: GuestWifiGroup) =>
    g.devices.find((d) => d.device_id === g.qr_device_id && d.section === g.qr_section) ??
    g.devices[0];

  useEffect(() => {
    const url = shown?.url;
    return () => {
      if (url) URL.revokeObjectURL(url);
    };
  }, [shown]);

  async function show(g: GuestWifiGroup) {
    if (!g.uniform || !g.qr_device_id || !g.qr_section) return;
    setShown(null);
    setBusy(g.key);
    setError("");
    try {
      const r = await apiFetch(
        "/api/devices/" +
          encodeURIComponent(g.qr_device_id) +
          "/guest-wifi/" +
          encodeURIComponent(g.qr_section) +
          "/qr.svg",
      );
      if (!r.ok) {
        let m = "Could not make the QR code";
        try {
          m = (await r.json()).error || m;
        } catch {
          /* keep default */
        }
        throw Error(m);
      }
      const blob = await r.blob();
      setShown({ key: g.key, url: URL.createObjectURL(blob) });
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not make the QR code");
    } finally {
      setBusy("");
    }
  }

  async function openSend(g: GuestWifiGroup) {
    const member = representative(g);
    if (!member) return;
    setSendTarget({
      group: g,
      deviceID: member.device_id,
      section: member.section,
      deviceName: member.device_name,
    });
    setDests(null);
    setDestID("");
    setConfirmLeaves(false);
    setWithText(false);
    setSendError("");
    setSendDone("");
    try {
      const list = await apiJSON<ChatDestination[]>(
        "/api/chat-destinations",
        "GET",
        undefined,
        "Could not load chat destinations",
      );
      setDests(list.filter((d) => !d.disabled && (d.kind === "telegram" || d.kind === "discord")));
    } catch (e) {
      setDests([]);
      setSendError(e instanceof Error ? e.message : "Could not load chat destinations");
    }
  }
  function closeSend() {
    setSendTarget(null);
    setConfirmLeaves(false);
    setWithText(false);
  }
  async function doSend(ev: FormEvent) {
    ev.preventDefault();
    if (!sendTarget || !destID || !confirmLeaves) return;
    setSending(true);
    setSendError("");
    try {
      await apiJSON(
        "/api/devices/" +
          encodeURIComponent(sendTarget.deviceID) +
          "/guest-wifi/" +
          encodeURIComponent(sendTarget.section) +
          "/send",
        "POST",
        {
          destination_id: destID,
          confirm_passphrase_leaves_network: true,
          include_passphrase_text: withText,
        },
        "Could not send the QR code",
      );
      setSendDone("Sent. The QR code is now in that chat.");
      setConfirmLeaves(false);
    } catch (e) {
      setSendError(e instanceof Error ? e.message : "Could not send the QR code");
    } finally {
      setSending(false);
    }
  }

  const chosen = groups.find((g) => g.key === pick) ?? groups[0],
    shownGroups = groups.length > 1 && chosen ? [chosen] : groups;
  const passDevice = chosen?.qr_device_id ?? chosen?.devices[0]?.device_id;
  const keyDevices = chosen
    ? [...new Map(chosen.devices.map((d) => [d.device_id, d.device_name])).entries()]
    : [];
  return (
    <>
      <Card
        className="guest-wifi-qr"
        icon={<QrCode size={16} aria-hidden="true" />}
        tone="amber"
        title="Guest Wi-Fi QR"
        subtitle="Show a code visitors can scan to join your guest Wi-Fi, or send it to a chat."
      >
        <Callout tone="info" icon={<AlertTriangle size={16} aria-hidden="true" />}>
          Anyone who scans this code gets the Wi-Fi password.
        </Callout>
        {groups.length > 1 && (
          <Select
            label="Guest network"
            value={chosen?.key ?? ""}
            onChange={setPick}
            options={groups.map((g) => ({ value: g.key, label: g.ssid || "(no name)" }))}
          />
        )}
        {data?.note && <Callout tone="info">{data.note}</Callout>}
        {error && <Callout tone="error">{error}</Callout>}
        {loading && <p className="guest-wifi-empty">Reading guest networks from your devices.</p>}
        {!loading && groups.length === 0 && (
          <EmptyState
            picture="guest"
            title={
              <>
                No guest network found. A guest network is a Wi-Fi name that starts with{" "}
                <code>guest...</code> in the device's saved snapshot.
              </>
            }
            action={<Button onClick={() => navigate("/wifi")}>Open Wi-Fi</Button>}
          />
        )}
        {shownGroups.map((g) => {
          const member = representative(g),
            shownHere = shown?.key === g.key;
          const byDevice = devicesByRadio(g.devices);
          const deviceCount = byDevice.size;
          return (
            <div className="guest-network" key={g.key}>
              <div className="guest-network-head">
                <div>
                  <b>{g.ssid || "(no name)"}</b>
                  <small>
                    {g.network} · {g.security}
                    {g.hidden ? " · hidden" : ""}
                    {g.disabled ? " · turned off" : ""}
                  </small>
                </div>
                <StatusPill tone={g.uniform ? "ok" : "warn"}>
                  {deviceCount} {deviceCount === 1 ? "device" : "devices"}
                </StatusPill>
              </div>
              {deviceCount > 1 && (
                <p className="guest-network-coverage">
                  {g.uniform ? "One code works on " : "Devices: "}
                  {[...byDevice.values()]
                    .map(
                      (d) =>
                        d.name + " (" + d.radios + (d.radios === 1 ? " radio" : " radios") + ")",
                    )
                    .join(", ")}
                  .
                </p>
              )}
              {g.note && <Callout tone="info">{g.note}</Callout>}
              {!g.uniform ? (
                <Callout tone="info">
                  A single QR code cannot be made until this guest network is the same on every
                  device.
                </Callout>
              ) : !member?.qr_supported ? (
                <Callout tone="info">
                  {member?.qr_unsupported_reason || "A QR code is not available for this network."}
                </Callout>
              ) : shownHere ? (
                <div className="guest-qr-result">
                  <img
                    src={shown.url}
                    alt={"Wi-Fi QR code for " + g.ssid}
                    width={256}
                    height={256}
                  />
                  <Button
                    variant="secondary"
                    icon={<EyeOff size={14} />}
                    onClick={() => setShown(null)}
                  >
                    Hide QR
                  </Button>
                </div>
              ) : (
                <div className="tools">
                  <Button
                    busy={busy === g.key}
                    variant="primary"
                    icon={<QrCode size={14} />}
                    disabled={busy !== ""}
                    onClick={() => show(g)}
                  >
                    {busy === g.key ? "Making…" : "Show QR"}
                  </Button>
                  <Button variant="secondary" icon={<Send size={14} />} onClick={() => openSend(g)}>
                    Send to chat
                  </Button>
                </div>
              )}
              {role === "admin" &&
                member &&
                g.uniform &&
                member.qr_supported &&
                !["none", "owe"].includes(g.security) && (
                  <SecretReveal
                    label="Guest password"
                    load={() => loadWifiKey(member.device_id, member.section)}
                    resetKey={member.device_id + "|" + member.section}
                  />
                )}
              {member && g.uniform && (
                <small className="guest-network-from">
                  Read from {member.device_name}'s latest stored snapshot
                  {member.snapshot_captured_at ? (
                    <> ({shortTime(member.snapshot_captured_at)})</>
                  ) : null}
                  . If the guest Wi-Fi changed since, capture a new snapshot first.
                </small>
              )}
            </div>
          );
        })}
      </Card>
      {(passDevice || keyDevices.length > 0) && (
        <Card
          icon={<KeyRound size={16} aria-hidden="true" />}
          tone="amber"
          title="Temporary guest passes"
          subtitle="Time-limited visitor keys for this guest network."
        >
          {(keyDevices.length > 0 || passDevice) && (
            <GuestPassPreview
              devices={
                keyDevices.length > 0
                  ? keyDevices.map(([id, name]) => ({ id, name }))
                  : passDevice
                    ? [{ id: passDevice, name: "this device" }]
                    : []
              }
              refreshKey={refreshKey}
              onReadyTargets={setReadyPassTargets}
              onEnabled={() => setPassRefreshKey((k) => k + 1)}
            />
          )}
          {keyDevices.length > 0 && (
            <GuestPassKeys
              devices={keyDevices}
              readyTargets={readyPassTargets}
              refreshKey={refreshKey + passRefreshKey}
            />
          )}
        </Card>
      )}
      {sendTarget && (
        <Modal
          title="Send to chat"
          subtitle={
            <>
              Sends the join QR code for <b>{sendTarget.group.ssid}</b> from{" "}
              <b>{sendTarget.deviceName}</b> as a picture.
            </>
          }
          onClose={closeSend}
        >
          <form onSubmit={doSend}>
            {dests === null ? (
              <small>
                <Loading />
              </small>
            ) : dests.length === 0 ? (
              <Callout tone="info">
                {role === "admin"
                  ? "Add a chat destination in Settings (Notifications)."
                  : "No chat destination is set up. Ask an administrator."}
              </Callout>
            ) : (
              <Field label="Send to">
                <Select
                  value={destID}
                  onChange={setDestID}
                  options={[
                    { value: "", label: "Choose a chat" },
                    ...dests.map((d) => ({
                      value: String(d.id),
                      label:
                        d.label + " (" + (d.kind === "telegram" ? "Telegram" : "Discord") + ")",
                    })),
                  ]}
                />
              </Field>
            )}
            <Callout tone="info" icon={<AlertTriangle size={16} />}>
              The chat service (Telegram/Discord) will store this Wi-Fi password. Anyone in that
              chat can join your guest network.
            </Callout>
            <Checkbox
              checked={confirmLeaves}
              onChange={setConfirmLeaves}
              label="I understand the Wi-Fi password leaves my network"
            />
            <Checkbox
              checked={withText}
              onChange={setWithText}
              label="Also send the password as text"
            />
            {sendError && <Callout tone="error">{sendError}</Callout>}
            {sendDone && <Callout tone="info">{sendDone}</Callout>}
            <div className="modal-actions">
              <Button variant="secondary" onClick={closeSend}>
                {sendDone ? "Close" : "Cancel"}
              </Button>
              <Button
                busy={sending}
                variant="primary"
                type="submit"
                disabled={sending || !destID || !confirmLeaves}
              >
                {sending ? (
                  "Sending…"
                ) : (
                  <>
                    <Send size={15} /> Send
                  </>
                )}
              </Button>
            </div>
          </form>
        </Modal>
      )}
    </>
  );
}
