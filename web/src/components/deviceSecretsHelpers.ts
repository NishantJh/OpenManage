import type { DeviceSettings } from "../types";

// Secret options the server lets a user replace (cmd/openmanage secret_change.go
// secretOptionPolicy). Wi-Fi passphrases (key, sae_password) have their own card with
// a generator; RADIUS secrets stay disabled. The server re-checks every choice.
export type SecretTarget = {
  key: string;
  config: string;
  section: string;
  option: string;
  label: string;
  needsPassword: boolean;
  disconnects: boolean;
};

const optionLabels: Record<string, string> = {
  "network.password": "Internet login password",
  "network.private_key": "WireGuard private key",
  "network.preshared_key": "WireGuard preshared key",
  "ddns.password": "Dynamic DNS password",
  "uhttpd.key": "Web server certificate key",
  "snmpd.community": "SNMP community",
  "wireless.r0kh": "Fast roaming key (R0KH)",
  "wireless.r1kh": "Fast roaming key (R1KH)",
};

export function secretNeedsPassword(config: string, option: string): boolean {
  return (
    ["r0kh", "r1kh", "private_key", "preshared_key"].includes(option) ||
    (config === "uhttpd" && option === "key")
  );
}

export function secretDisconnects(config: string): boolean {
  return config === "wireless" || config === "network";
}

export function listSecretTargets(settings: DeviceSettings | null | undefined): SecretTarget[] {
  const out: SecretTarget[] = [];
  const pkgs = settings?.packages ?? {};
  for (const config of ["network", "wireless", "ddns", "uhttpd", "snmpd"]) {
    for (const s of pkgs[config]?.sections ?? []) {
      if (s.name.startsWith("@") || !s.name) continue;
      const has = (n: string) => s.options.some((o) => o.name === n);
      // A tunnel made in the app has no key yet; offer the key card for it too.
      const missingWgKey =
        config === "network" &&
        s.type === "interface" &&
        hasProto(s, "wireguard") &&
        !has("private_key");
      const opts = missingWgKey ? [...s.options, { name: "private_key", value: "" }] : s.options;
      for (const o of opts) {
        const id = config + "." + o.name;
        const label = optionLabels[id];
        if (!label) continue;
        if (config === "network") {
          if (o.name === "password" && !(s.type === "interface" && hasProto(s, "pppoe"))) continue;
          if (o.name === "private_key" && !(s.type === "interface" && hasProto(s, "wireguard")))
            continue;
          if (o.name === "preshared_key" && !s.type.startsWith("wireguard_")) continue;
        }
        if (config === "ddns" && !(s.type === "service" && o.name === "password")) continue;
        if (config === "uhttpd" && s.type !== "uhttpd") continue;
        if (config === "wireless" && (s.type !== "wifi-iface" || has("wpa_psk_file"))) continue;
        if (o.name.startsWith("r") && o.name.endsWith("kh") && (o.value ?? "").includes("\n"))
          continue;
        out.push({
          key: [config, s.name, o.name].join("|"),
          config,
          section: s.name,
          option: o.name,
          label: label + " · " + s.name,
          needsPassword: secretNeedsPassword(config, o.name),
          disconnects: secretDisconnects(config),
        });
      }
    }
  }
  return out;
}

function hasProto(s: { options: { name: string; value?: string }[] }, proto: string): boolean {
  return s.options.some((o) => o.name === "proto" && o.value === proto);
}

export function validSecretInput(config: string, option: string, v: string): boolean {
  if (config === "wireless" && (option === "key" || option === "sae_password")) {
    return v.length >= 8 && v.length <= 63 && isPrintable(v);
  }
  return v.length > 0 && v.length <= 512 && isPrintable(v);
}

function isPrintable(v: string): boolean {
  for (let i = 0; i < v.length; i++) {
    const c = v.charCodeAt(i);
    if (c < 0x20 || c > 0x7e) return false;
  }
  return true;
}
