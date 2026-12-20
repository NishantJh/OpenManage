import type { DeviceSettings, DeviceSettingsSection } from "../types";

function opt(section: DeviceSettingsSection | undefined, name: string): string {
  return section?.options.find((o) => o.name === name)?.value ?? "";
}

export type Ipv6Summary = {
  wan6: string;
  reqaddress: string;
  reqprefix: string;
  ip6prefix: string;
  ula: string;
};

// ipv6Summary reads the stored WAN6 and ULA values for the IPv6 focus view. The delegated
// prefix is only known when the device stores it; otherwise the view says the provider assigns it.
export function ipv6Summary(settings: DeviceSettings): Ipv6Summary {
  const nets = (settings.packages.network?.sections ?? []).filter((s) => s.type === "interface");
  const wan6 = nets.find(
    (s) =>
      s.name === "wan6" || s.options.some((o) => o.name === "reqaddress" || o.name === "reqprefix"),
  );
  const globals = nets.find((s) => s.name === "globals");
  return {
    wan6: wan6?.name ?? "",
    reqaddress: opt(wan6, "reqaddress"),
    reqprefix: opt(wan6, "reqprefix"),
    ip6prefix: opt(wan6, "ip6prefix"),
    ula: opt(globals, "ula_prefix"),
  };
}
