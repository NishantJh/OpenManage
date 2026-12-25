import { AlertTriangle, Copy } from "lucide-react";
import { useEffect, useState } from "react";
import { apiFetch } from "../api";
import type { RadiusStatus } from "../types";
import { Callout, Checkbox, Field, TextInput } from "./ui";

const quote = (s: string) => "'" + s.replace(/'/g, "'\\''") + "'";
// wideModal fits the commands on screen; long dialogs scroll inside the overlay.
export const wideModal = {
  width: "min(680px,100%)",
  maxHeight: "calc(100vh - 36px)",
  overflowY: "auto",
} as const;
const ipv4 = /^\d{1,3}(\.\d{1,3}){3}$/;
const privateIPv4 = /^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)\d{1,3}\.\d{1,3}(\.\d{1,3})?$/;

// apCommands switch the AP's existing access-point networks (all of them, or only the
// named SSIDs) to WPA2-Enterprise checked by OpenManage. Nothing new is created.
export function apCommands(o: { server: string; port: string; secret: string; ssids: string[] }) {
  const only = o.ssids.length
    ? [
        `  case "$(uci -q get wireless.$s.ssid)" in ${o.ssids.map(quote).join("|")}) ;; *) continue ;; esac`,
      ]
    : [];
  return [
    `for s in $(uci show wireless | sed -n 's/^wireless\\.\\([^.=]*\\)=wifi-iface$/\\1/p'); do`,
    `  [ "$(uci -q get wireless.$s.mode)" = ap ] || continue`,
    ...only,
    `  uci set wireless.$s.encryption='wpa2'`,
    `  uci set wireless.$s.auth_server=${quote(o.server)}`,
    `  uci set wireless.$s.auth_port=${quote(o.port)}`,
    `  uci set wireless.$s.auth_secret=${quote(o.secret)}`,
    `  echo "RADIUS on: $(uci -q get wireless.$s.ssid)"`,
    "done",
    "uci commit wireless",
    "wifi reload",
  ].join("\n");
}
export const checkCommand =
  "(opkg list-installed 2>/dev/null; apk list --installed 2>/dev/null) | grep wpad";
export const backupCommand = "cp /etc/config/wireless /root/wireless.before-radius";
export const undoCommands = "cp /root/wireless.before-radius /etc/config/wireless\nwifi reload";

function Block({ label, text }: { label: string; text: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <div style={{ position: "relative", marginBottom: 12 }}>
      <pre
        aria-label={label}
        style={{
          margin: 0,
          padding: "10px 12px",
          paddingRight: 70,
          background: "var(--gray-05)",
          border: "1px solid var(--gray-65)",
          borderRadius: 7,
          fontSize: "var(--fs-label)",
          lineHeight: 1.6,
          color: "var(--gray-134)",
          overflowX: "auto",
          whiteSpace: "pre",
        }}
      >
        {text}
      </pre>
      <button
        type="button"
        className="secondary"
        style={{ position: "absolute", top: 6, right: 6, padding: "5px 8px" }}
        onClick={() => {
          void navigator.clipboard.writeText(text).then(
            () => setCopied(true),
            () => setCopied(false),
          );
        }}
      >
        <Copy size={13} /> {copied ? "Copied" : "Copy"}
      </button>
    </div>
  );
}

// RadiusSetupSteps shows a new RADIUS shared secret with every step needed to use it on the AP.
export default function RadiusSetupSteps({
  deviceName,
  deviceAddress,
  secret,
}: {
  deviceName: string;
  deviceAddress: string;
  secret: string;
}) {
  const host = typeof location !== "undefined" ? location.hostname : "";
  const [server, setServer] = useState(ipv4.test(host) ? host : ""),
    [saved, setSaved] = useState(""),
    [saveNote, setSaveNote] = useState(""),
    [port, setPort] = useState("1812"),
    [networks, setNetworks] = useState(""),
    [understood, setUnderstood] = useState(false);
  // The address is saved once on the server and filled in for every device after that.
  useEffect(() => {
    apiFetch("/api/radius")
      .then((r) => (r.ok ? r.json() : null))
      .then((d: RadiusStatus | null) => {
        const p = String(d?.listen_addr ?? "")
          .split(":")
          .pop();
        if (p && /^\d+$/.test(p)) setPort(p);
        if (d?.server_address) {
          setServer(d.server_address);
          setSaved(d.server_address);
        } else if (privateIPv4.test(host)) void save(host);
      })
      .catch(() => {});
  }, []);
  // save stores the address once for all devices; a private IP the page was opened by is saved without asking.
  async function save(value = server) {
    if (!value || value === saved) return;
    if (!ipv4.test(value)) {
      setSaveNote("Enter the IP address, such as 192.168.1.10.");
      return;
    }
    try {
      const r = await apiFetch("/api/radius/settings", "PUT", { server_address: value });
      const d = await r.json().catch(() => ({}));
      if (r.ok) {
        setSaved(value);
        setSaveNote("Saved. Every device's steps use this address from now on.");
      } else setSaveNote(d.error || "Could not save the address.");
    } catch {
      setSaveNote("Could not save the address.");
    }
  }
  const ssids = networks
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean);
  const small = {
    fontSize: "var(--fs-label)",
    lineHeight: 1.6,
    color: "var(--gray-99)",
    fontWeight: 400,
  } as const;
  return (
    <div>
      <label>
        RADIUS shared secret
        <input
          readOnly
          value={secret}
          onFocus={(e) => e.currentTarget.select()}
          aria-label="RADIUS shared secret"
        />
        <small className="field-help">
          Shown only now. The commands below already contain it. If it is lost, rotate it on the
          Configuration page.
        </small>
      </label>
      <div className="ui-controls-row">
        <Field
          label="OpenManage LAN address"
          help={
            saveNote ||
            (saved && saved === server
              ? "Saved once for all devices."
              : "The LAN IP of the machine running OpenManage. Entered once, then saved for all devices.")
          }
        >
          <TextInput
            value={server}
            onChange={(v) => {
              setServer(v.trim());
              setSaveNote("");
            }}
            onBlur={() => void save(server)}
            placeholder="e.g. 192.168.1.10"
          />
        </Field>
        <Field label="RADIUS port">
          <TextInput value={port} onChange={(v) => setPort(v.trim())} />
        </Field>
      </div>
      <Field
        label="Wi-Fi networks to change"
        help="Leave empty for every Wi-Fi network the device broadcasts, or list network names separated by commas."
      >
        <TextInput
          value={networks}
          onChange={setNetworks}
          placeholder="All Wi-Fi networks on this device"
        />
      </Field>
      <Callout tone="warn" icon={<AlertTriangle size={16} />}>
        <span>
          <b>
            Every device on these networks disconnects as soon as step 5 runs, including the phone
            or laptop you are using.
          </b>{" "}
          The old Wi-Fi password stops working. To rejoin, each device needs a Wi-Fi user: on the
          iPhone, forget the network, install the setup profile and sign in. Devices that cannot
          sign in with a username, such as printers or smart plugs, stay off these networks. If
          anything goes wrong, the undo command below restores the old settings.
        </span>
      </Callout>
      <ol
        style={{
          paddingLeft: 18,
          margin: "0 0 6px",
          color: "var(--gray-124)",
          fontSize: "var(--fs-small)",
          lineHeight: 1.6,
        }}
      >
        <li>
          Sign in to {deviceName} over SSH from a computer on your network:
          <Block label="SSH command" text={"ssh root@" + deviceAddress} />
        </li>
        <li>
          Check that it can do WPA2-Enterprise. If this shows <code>wpad-basic-…</code>, install{" "}
          <code>wpad-mbedtls</code> first (System, Software in LuCI):
          <Block label="Check command" text={checkCommand} />
        </li>
        <li>
          Save its current Wi-Fi settings, so you can go back:
          <Block label="Backup command" text={backupCommand} />
        </li>
        <li>
          Before switching, prepare a phone so you can rejoin: in OpenManage open Wi-Fi, then
          Advanced: Wi-Fi sign-in (RADIUS), add a Wi-Fi user, then in the Server certificate card
          download the setup profile for {ssids.length ? "the network" : "your network's name"} and
          install it on the iPhone (Settings, General, VPN &amp; Device Management).
        </li>
        <li>
          Turn on RADIUS on {ssids.length ? "the listed networks" : "its existing Wi-Fi networks"}.
          Paste all lines at once; it prints each network it changed:
          <Checkbox
            checked={understood}
            onChange={setUnderstood}
            label={
              "I understand that every device on " +
              (ssids.length ? "these networks" : "this device's Wi-Fi networks") +
              " disconnects and can only rejoin with a Wi-Fi user. Devices without a username and password field, such as most smart-home devices, cannot rejoin."
            }
          />
          {understood && (
            <Block
              label="AP setup commands"
              text={apCommands({
                server: server || "<OpenManage LAN address>",
                port,
                secret,
                ssids,
              })}
            />
          )}
        </li>
        <li>
          On the iPhone, open Settings, Wi-Fi, tap ⓘ next to the network, choose Forget This
          Network, then join it again and sign in with the Wi-Fi user's password.
        </li>
      </ol>
      <p style={small}>To undo, put back the saved settings:</p>
      <Block label="Undo commands" text={undoCommands} />
    </div>
  );
}
