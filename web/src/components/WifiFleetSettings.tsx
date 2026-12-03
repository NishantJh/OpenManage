import { useCallback, useEffect, useState } from "react";
import { Wifi } from "lucide-react";
import { apiJSON } from "../api";
import type { Device, SharedEntry, WifiSharedNetwork } from "../types";
import { Button, Callout, Card, Field, Select, TextInput } from "./ui";

const bandLabel: Record<string, string> = { "2g": "2.4 GHz", "5g": "5 GHz", "6g": "6 GHz" };
const optionLabel: Record<string, string> = {
  ieee80211w: "Protected management frames (802.11w)",
  country: "Country code",
  htmode: "Channel width",
  roaming: "Roaming helpers",
};
const pmfLabel: Record<string, string> = { "0": "Off", "1": "Optional", "2": "Required" };
const widths = ["HT20", "HT40", "VHT20", "VHT40", "VHT80", "HE20", "HE40", "HE80"];

function keyFor(n: WifiSharedNetwork, option: string) {
  const b64 = btoa(unescape(encodeURIComponent(n.ssid)))
    .replace(/=+$/, "")
    .replace(/\+/g, "-")
    .replace(/\//g, "_");
  return `wifi:${b64}:${n.band}:${option}`;
}
function keyOption(key: string) {
  return key.split(":").pop() ?? "";
}
function keySSID(key: string) {
  const part = key.split(":")[1] ?? "";
  try {
    return decodeURIComponent(escape(atob(part.replace(/-/g, "+").replace(/_/g, "/"))));
  } catch {
    return "";
  }
}

export default function WifiFleetSettings({
  devices,
  onChanged,
}: {
  devices: Device[];
  onChanged?: () => void;
}) {
  const [networks, setNetworks] = useState<WifiSharedNetwork[]>([]),
    [entries, setEntries] = useState<SharedEntry[]>([]);
  const [key, setKey] = useState(""),
    [option, setOption] = useState("ieee80211w"),
    [scope, setScope] = useState("all"),
    [value, setValue] = useState("1");
  const [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const load = useCallback(async () => {
    try {
      const d = await apiJSON<{ networks: WifiSharedNetwork[]; entries: SharedEntry[] }>(
        "/api/shared-settings/wifi",
        "GET",
        undefined,
        "Could not load Wi-Fi shared settings",
      );
      setNetworks(d.networks);
      setEntries(d.entries);
      setKey((k) => k || d.networks[0]?.key || "");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load Wi-Fi shared settings");
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);
  const network = networks.find((n) => n.key === key);
  const selectedKey = network ? keyFor(network, option) : "";
  const scopeBody = (s: string) =>
    s === "all"
      ? { scope_kind: "all", scope_ref: "" }
      : s === "router" || s === "ap"
        ? { scope_kind: "role", scope_ref: s }
        : { scope_kind: "device", scope_ref: s };
  const scopeName = (e: SharedEntry) =>
    e.scope_kind === "all"
      ? "All devices"
      : e.scope_kind === "role"
        ? e.scope_ref === "router"
          ? "Router"
          : "Access points"
        : (devices.find((d) => d.id === e.scope_ref)?.name ?? "One device");
  const entryLabel = (e: SharedEntry) => {
    const opt = keyOption(e.key);
    return keySSID(e.key) + " " + optionLabel[opt];
  };
  async function call(fn: () => Promise<unknown>, fallback: string) {
    setBusy(true);
    setError("");
    try {
      await fn();
      await load();
      onChanged?.();
    } catch (e) {
      setError(e instanceof Error ? e.message : fallback);
    } finally {
      setBusy(false);
    }
  }
  const save = () =>
    call(
      () =>
        apiJSON(
          "/api/shared-settings",
          "PUT",
          { key: selectedKey, ...scopeBody(scope), value },
          "Could not save the Wi-Fi setting",
        ),
      "Could not save the Wi-Fi setting",
    );
  const remove = (e: SharedEntry) =>
    call(
      () =>
        apiJSON(
          "/api/shared-settings",
          "DELETE",
          { key: e.key, scope_kind: e.scope_kind, scope_ref: e.scope_ref },
          "Could not remove the Wi-Fi setting",
        ),
      "Could not remove the Wi-Fi setting",
    );
  function changeOption(next: string) {
    setOption(next);
    setValue(
      next === "ieee80211w"
        ? "1"
        : next === "country"
          ? "US"
          : next === "roaming"
            ? "1"
            : widths[0],
    );
  }
  return (
    <Card
      collapsible={{ id: "wifi-fleet" }}
      icon={<Wifi size={16} />}
      tone="violet"
      title="Wi-Fi shared settings"
      subtitle="802.11w, country code, channel width or roaming helpers for one network and band, mapped to each device's own radio sections."
    >
      {error && <Callout tone="error">{error}</Callout>}
      {networks.length === 0 ? (
        <p className="muted">
          No Wi-Fi network is known from the saved snapshots yet. Capture a device snapshot first.
        </p>
      ) : (
        <>
          <div className="ui-controls-row">
            <Select
              label="Network"
              value={key}
              onChange={setKey}
              disabled={busy}
              options={networks.map((n) => ({
                value: n.key,
                label: n.ssid + " (" + (bandLabel[n.band] ?? n.band) + ")",
              }))}
            />
            <Select
              label="Setting"
              value={option}
              onChange={changeOption}
              disabled={busy}
              options={[
                { value: "ieee80211w", label: "Protected frames (802.11w)" },
                { value: "country", label: "Country code" },
                { value: "htmode", label: "Channel width" },
                { value: "roaming", label: "Roaming helpers" },
              ]}
            />
            <Select
              label="Applies to"
              value={scope}
              onChange={setScope}
              disabled={busy}
              options={[
                { value: "all", label: "All devices" },
                { value: "router", label: "Router only" },
                { value: "ap", label: "Access points only" },
                ...devices.map((d) => ({ value: d.id, label: d.name + " only" })),
              ]}
            />
            {option === "ieee80211w" ? (
              <Select
                label="802.11w mode"
                value={value}
                onChange={setValue}
                disabled={busy}
                options={[
                  { value: "0", label: "Off" },
                  { value: "1", label: "Optional" },
                  { value: "2", label: "Required" },
                ]}
              />
            ) : option === "country" ? (
              <Field label="Country code">
                <TextInput
                  maxLength={2}
                  value={value}
                  onChange={(v) => setValue(v.toUpperCase())}
                  disabled={busy}
                />
              </Field>
            ) : option === "roaming" ? (
              <Select
                label="Roaming helpers"
                value={value}
                onChange={setValue}
                disabled={busy}
                options={[
                  { value: "1", label: "On" },
                  { value: "0", label: "Off" },
                ]}
              />
            ) : (
              <Select
                label="Channel width"
                value={value}
                onChange={setValue}
                disabled={busy}
                options={widths.map((w) => ({ value: w, label: w }))}
              />
            )}
            <Button variant="primary" onClick={() => void save()} disabled={busy || !network}>
              Save Wi-Fi setting
            </Button>
          </div>
          <small>
            Wi-Fi changes restart the radios and disconnect clients. Older clients may not reconnect
            when 802.11w is Required.
          </small>
          {entries.length > 0 && (
            <ul>
              {entries.map((e) => (
                <li key={e.key + e.scope_kind + e.scope_ref}>
                  {entryLabel(e)} ({scopeName(e)}):{" "}
                  <span className="config-value">
                    {option === "ieee80211w" ? (pmfLabel[e.value] ?? e.value) : e.value}
                  </span>{" "}
                  <Button variant="secondary" onClick={() => void remove(e)} disabled={busy}>
                    Remove
                  </Button>
                </li>
              ))}
            </ul>
          )}
        </>
      )}
    </Card>
  );
}
