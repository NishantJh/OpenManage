// Demo mode: replaces fetch for /api/* with in-memory mock data so the UI runs on GitHub Pages with no backend.
// Only imported when VITE_DEMO=1. Nothing here talks to a real device.
import fineTune from "./settings/fineTune.json";
import type * as T from "./types";
import { checkBody } from "./demoStrict";
import {
  stepsForBackhaul,
  type MeshGroupCommitResponse,
  type MeshGroupList,
  type MeshGroupPlan,
} from "./components/mesh/meshGroupTypes";
const now = () => new Date().toISOString();
const ago = (m: number) => new Date(Date.now() - m * 60000).toISOString();
const demoGeoCountries: T.GeoCountry[] = [
  { code: "US", name: "United States", lat: 39.8, lon: -98.6 },
  { code: "AU", name: "Australia", lat: -25.3, lon: 133.8 },
  { code: "JP", name: "Japan", lat: 36.2, lon: 138.3 },
  { code: "IE", name: "Ireland", lat: 53.4, lon: -8.2 },
  { code: "NL", name: "Netherlands", lat: 52.1, lon: 5.3 },
  { code: "DE", name: "Germany", lat: 51.2, lon: 10.5 },
  { code: "GB", name: "United Kingdom", lat: 54.0, lon: -2.0 },
  { code: "CN", name: "China", lat: 35.9, lon: 104.2 },
  { code: "RU", name: "Russia", lat: 61.5, lon: 105.3 },
  { code: "KP", name: "North Korea", lat: 40.3, lon: 127.5 },
];
const demoGeoByCode = new Map(demoGeoCountries.map((c) => [c.code, c]));
let demoGeoBlocks: T.GeoBlockEntry[] = [];
const demoGeoAttribution = "IP Geolocation by DB-IP";
const demoGeoAttributionURL = "https://db-ip.com";
const demoGeoSource = "2026-12";
function demoFlowCountry(code: string) {
  const c = demoGeoByCode.get(code);
  return c
    ? {
        country_code: c.code,
        country_name: c.name,
        country_lat: c.lat,
        country_lon: c.lon,
      }
    : {};
}
function demoCountriesFor(devices: T.UsageFlowDevice[]): T.UsageFlowCountry[] {
  const byCode = new Map<string, T.UsageFlowCountry>();
  for (const dev of devices) {
    for (const t of dev.top) {
      if (!t.country_code) continue;
      const cur = byCode.get(t.country_code) ?? {
        code: t.country_code,
        name: t.country_name ?? t.country_code,
        lat: t.country_lat ?? 0,
        lon: t.country_lon ?? 0,
        connections: 0,
        up_bytes: 0,
        down_bytes: 0,
        devices: [],
      };
      cur.connections += Math.max(1, t.count ?? 1);
      cur.up_bytes += t.up_bytes;
      cur.down_bytes += t.down_bytes;
      if (!cur.devices?.includes(dev.name)) cur.devices = [...(cur.devices ?? []), dev.name];
      byCode.set(t.country_code, cur);
    }
  }
  return [...byCode.values()].sort(
    (a, b) =>
      b.connections - a.connections ||
      b.down_bytes + b.up_bytes - (a.down_bytes + a.up_bytes) ||
      a.name.localeCompare(b.name),
  );
}
const demoOffloadStates: Record<string, T.DeviceOffloadState> = {
  d1: {
    device_id: "d1",
    device_name: "Main router",
    role: "router",
    offload: {
      known: true,
      chip: "mediatek,mt7986a",
      engines_present: ["flow_offload", "mtk_ppe", "mtk_wed"],
      engine_active: [],
      build_supports: ["flow_offload", "mtk_ppe", "mtk_wed"],
      flow_offloading: false,
      flow_offloading_hw: false,
      wifi_offload: false,
      sqm_active: false,
      read_at: ago(3),
    },
    recommendation: {
      wired: "recommend_on",
      wifi: "recommend_on",
      reason: "This chip can route wired traffic in hardware.",
      wifi_reason: "This chip can offload Wi-Fi traffic in hardware.",
      tradeoffs: [
        "Smart queue (SQM) stops shaping offloaded traffic.",
        "Per-device traffic counters read low because offloaded packets bypass software counters.",
        "Wi-Fi offload may disable per-radio features (some roaming helpers or monitor mode) and briefly re-attach wireless clients.",
        "Applying or changing offload causes a brief forwarding pause (a few seconds).",
      ],
    },
    supports_wired_software: true,
    supports_wired_hardware: true,
    supports_wifi_hardware: true,
    sqm_config_enabled: false,
    usage_tracking_enabled: false,
  },
  d2: {
    device_id: "d2",
    device_name: "Living room AP",
    role: "access_point",
    offload: {
      known: true,
      chip: "qca,qca9558",
      engines_present: [],
      engine_active: [],
      build_supports: [],
      flow_offloading: false,
      flow_offloading_hw: false,
      wifi_offload: false,
      sqm_active: false,
      read_at: ago(4),
    },
    recommendation: {
      wired: "not_available",
      wifi: "not_available",
      reason:
        "Wired routing offload applies to routers only; this access point has no supported Wi-Fi offload.",
      wifi_reason: "Wi-Fi offload is not supported on this board or firmware build.",
      unsupported_reason:
        "This board or firmware build does not support hardware/NSS offload; nothing was changed.",
      tradeoffs: [
        "Smart queue (SQM) stops shaping offloaded traffic.",
        "Per-device traffic counters read low because offloaded packets bypass software counters.",
        "Applying or changing offload causes a brief forwarding pause (a few seconds).",
      ],
    },
    supports_wired_software: false,
    supports_wired_hardware: false,
    supports_wifi_hardware: false,
    sqm_config_enabled: false,
    usage_tracking_enabled: false,
  },
  d3: {
    device_id: "d3",
    device_name: "Upstairs AP",
    role: "access_point",
    offload: {
      known: true,
      chip: "mediatek,mt7981",
      engines_present: ["flow_offload", "mtk_ppe", "mtk_wed"],
      engine_active: [],
      build_supports: ["flow_offload", "mtk_ppe", "mtk_wed"],
      flow_offloading: false,
      flow_offloading_hw: false,
      wifi_offload: false,
      sqm_active: true,
      read_at: ago(2),
    },
    recommendation: {
      wired: "not_available",
      wifi: "recommend_off",
      reason: "Smart queue (SQM) is active and needs to see every packet.",
      wifi_reason: "Smart queue (SQM) is active and needs to see every packet.",
      tradeoffs: [
        "Smart queue (SQM) stops shaping offloaded traffic.",
        "Per-device traffic counters read low because offloaded packets bypass software counters.",
        "Wi-Fi offload may disable per-radio features (some roaming helpers or monitor mode) and briefly re-attach wireless clients.",
        "Applying or changing offload causes a brief forwarding pause (a few seconds).",
      ],
    },
    supports_wired_software: false,
    supports_wired_hardware: false,
    supports_wifi_hardware: true,
    sqm_config_enabled: true,
    usage_tracking_enabled: false,
  },
};

// Demo copy of the server's L4 reasons: SSH or network changes touch the management path.
const demoSiteExcluded = new Set<string>();
let demoSitesCleared = false;
let demoDnsServer: T.DnsServerSettings = { configured: false, url: "", username: "" };

function demoImpact(changes: { setting?: string; config?: string }[]): {
  impact?: string[];
  clients_reconnect?: boolean;
} {
  const impact: string[] = [];
  for (const c of changes) {
    const area = c.config ?? (c.setting ?? "").split(".")[0];
    if (area === "dropbear") impact.push("changes SSH, the way OpenManage reaches this device");
    if (area === "network") {
      impact.push("changes the network this device is managed through");
      impact.push("devices on this network reconnect");
    }
  }
  return impact.length ? { impact: [...new Set(impact)], clients_reconnect: true } : {};
}

function demoOffloadFor(id: string): T.DeviceOffloadState {
  const query = typeof location !== "undefined" ? location.search : "";
  if (id === "d1" && query.includes("offload=sqm")) {
    return {
      ...demoOffloadStates.d1,
      offload: { ...demoOffloadStates.d1.offload, sqm_active: true },
      sqm_config_enabled: true,
      recommendation: {
        ...demoOffloadStates.d1.recommendation,
        wired: "recommend_off",
        wifi: "recommend_off",
        reason: "Smart queue (SQM) and per-device numbers need to see every packet.",
      },
    };
  }
  if (id === "d1" && query.includes("offload=unsupported")) {
    return {
      ...demoOffloadStates.d2,
      device_id: "d1",
      device_name: "Main router",
      role: "router",
      recommendation: {
        ...demoOffloadStates.d2.recommendation,
        reason: "Nothing to speed up here.",
      },
    };
  }
  const dev = devices.find((d) => d.id === id);
  if (demoOffloadStates[id]) return demoOffloadStates[id];
  return {
    ...demoOffloadStates.d2,
    device_id: id,
    device_name: dev?.name ?? "Device",
    role: dev?.role ?? "access_point",
  };
}

const demoApSpeedInstalled = new Set<string>(["d1"]);
const demoApSpeedResults = new Map<string, T.ApSpeedResult>();
function demoApSpeedState(id: string): T.ApSpeedState {
  return {
    enabled: true,
    installed: demoApSpeedInstalled.has(id),
    results: [...demoApSpeedResults.values()],
  };
}

const demoSqmStore: Record<
  string,
  {
    notNow: boolean;
    applied: boolean;
    installed: boolean;
    speed?: T.SqmSpeedTest;
    beforeSpeed?: T.SqmSpeedTest;
  }
> = {};

function buildDemoSqmPlan(installed: boolean, applied: boolean, speed?: T.SqmSpeedTest): T.SqmPlan {
  const ratio = speed?.varies ? 0.85 : 0.9;
  const downKbps = speed ? Math.round(speed.down_mbps * ratio * 1000) : 0;
  const upKbps = speed ? Math.round(speed.up_mbps * ratio * 1000) : 0;
  const needsPackages = installed ? [] : ["sqm-scripts", "kmod-sched-cake"];
  return {
    interface: "eth1",
    download_kbps: downKbps,
    upload_kbps: upKbps,
    qdisc: "cake",
    script: "piece_of_cake.qos",
    overhead: 44,
    link_layer: "ethernet",
    needs_packages: needsPackages,
    warnings: [],
    notes: [
      "Applying restarts SQM: the internet pauses for a few seconds and Wi-Fi stays connected.",
    ],
    items: speed
      ? [
          {
            key: "sqm.@queue[0].enabled",
            group: "Smart queue",
            label: "SQM on",
            before: applied ? "1" : "0",
            after: "1",
            reason: "Keeps lag low when someone downloads a lot.",
          },
          {
            key: "sqm.@queue[0].interface",
            group: "Smart queue",
            label: "Internet interface",
            before: "",
            after: "eth1",
            reason: "Shape the traffic on the interface that carries it.",
          },
          {
            key: "sqm.@queue[0].download",
            group: "Smart queue",
            label: "Download speed",
            before: "",
            after: String(downKbps),
            reason:
              "About 90% of the measured speed leaves headroom so the queue stays on the router.",
          },
          {
            key: "sqm.@queue[0].upload",
            group: "Smart queue",
            label: "Upload speed",
            before: "",
            after: String(upKbps),
            reason: "About 90% of the measured speed.",
          },
          {
            key: "firewall.@defaults[0].flow_offloading",
            group: "Speed",
            label: "Flow offloading",
            before: applied ? "0" : "1",
            after: "0",
            reason: "Offloading bypasses the shaper; this is the trade-off of smooth internet.",
          },
          {
            key: "firewall.@defaults[0].flow_offloading_hw",
            group: "Speed",
            label: "Hardware flow offloading",
            before: applied ? "0" : "1",
            after: "0",
            reason: "Hardware offloading also bypasses the shaper.",
          },
        ]
      : [],
  };
}

function demoSqmStateFor(id: string): T.SqmOfferState {
  const entry = (demoSqmStore[id] ??= { notNow: false, applied: false, installed: false });
  const before = entry.beforeSpeed;
  const cur = entry.speed;
  const grade: T.SqmGrade =
    before && cur && cur.loaded_ms > 0
      ? {
          letter: cur.loaded_ms - cur.idle_ms <= 5 ? "A" : "B",
          increase_ms: Math.max(0, cur.loaded_ms - cur.idle_ms),
          detail: "Calls and games stay smooth under load.",
        }
      : {
          letter: "",
          increase_ms: 0,
          detail: "Run a speed test before and after to see the grade.",
        };
  return {
    enabled: true,
    installed: entry.installed,
    packages: entry.installed ? ["sqm-scripts", "kmod-sched-cake"] : [],
    speed: entry.speed,
    cpu: { cores: 4, model: "ARMv8 Processor rev 4 (mt7986)" },
    stats: {
      known: entry.applied,
      interface: entry.applied ? "eth1" : undefined,
      sent_bytes: 0,
      sent_packets: 0,
      dropped: 0,
      overlimits: 0,
      requeues: 0,
      backlog_bytes: 0,
      backlog_packets: 0,
    },
    plan: buildDemoSqmPlan(entry.installed, entry.applied, entry.speed),
    grade,
    not_now: entry.notNow,
    offload_on: !entry.applied,
    warnings: [],
  };
}

let usteerDemoState: T.UsteerState = {
  settings: {
    enabled: true,
    band_steering: false,
    ask_to_move: true,
    hard_kick: false,
    auto_tune: false,
    roam_scan_snr: 25,
    roam_trigger_snr: 20,
    min_snr: 0,
    band_steering_min_snr: -60,
  },
  devices: [
    {
      device_id: "d2",
      device_name: "Living room AP",
      status: "ok",
      usteer_installed: true,
      usteer_running: true,
      nrsyncd_installed: true,
      nrsyncd_running: true,
      config_applied: true,
      detail: "usteer and 802.11k neighbour sync (nrsyncd) are installed and running.",
      checked_at: ago(5),
      needs_setup: false,
      needs_11k: false,
    },
    {
      device_id: "d1",
      device_name: "Main router",
      status: "partial",
      usteer_installed: true,
      usteer_running: true,
      nrsyncd_installed: false,
      nrsyncd_running: false,
      config_applied: true,
      detail: "Incomplete setup: nrsyncd (802.11k sync) not ready.",
      checked_at: ago(5),
    },
  ],
  suggestion: {
    setting: "roam_trigger_snr",
    label: "Roaming trigger SNR",
    old_value: 20,
    new_value: 18,
    unit: "dB",
    reason:
      "Clients bounced back and forth 4 times in the last 6 days. Lowering the roaming trigger from 20 dB to 18 dB avoids pushing clients prematurely.",
    evidence: [],
  },
  history: [],
};
let wifiSchedulesDemo: T.WifiSchedule[] = [
  {
    ssid: "Guest",
    enabled: true,
    windows: [{ days: [1, 2, 3, 4, 5, 6, 0], start: "08:00", end: "22:00" }],
    summary: "Sun/Mon/Tue/Wed/Thu/Fri/Sat 08:00–22:00",
    consent: "Devices on this network lose Wi-Fi at the off time.",
    devices: [
      {
        device_id: "d2",
        device_name: "Living room AP",
        status: "ok",
        detail: "Applied to root crontab",
        applied_at: ago(20),
      },
    ],
  },
];
const mk = (
  id: string,
  name: string,
  address: string,
  model: string,
  firmware: string,
  status: T.Device["status"],
  role: T.Device["role"],
  extra: Partial<T.Device> = {},
): T.Device => ({
  id,
  name,
  address,
  model,
  firmware,
  status,
  last_seen_at: ago(1),
  enrollable: false,
  config_drift: false,
  role,
  dhcp_host: role === "router",
  has_key: true,
  wifi_absent: false,
  ...extra,
});
// Same readings as the demo health detail: ids ending "2" have no sensor.
const withDemoTemp = (d: T.Device): T.Device =>
  d.status === "online" && !d.id.endsWith("2")
    ? { ...d, temperature_c: 52.3, temperature_limit_c: 115 }
    : d;
let devices: T.Device[] = [
  mk(
    "d1",
    "Main router",
    "192.168.1.1",
    "GL.iNet GL-MT6000",
    "OpenWrt 24.10.4",
    "online",
    "router",
  ),
  mk(
    "d2",
    "Living room AP",
    "192.168.1.2",
    "TP-Link Archer AX23",
    "OpenWrt 24.10.4",
    "online",
    "access_point",
  ),
  mk(
    "d3",
    "Upstairs AP",
    "192.168.1.3",
    "TP-Link Archer AX23",
    "OpenWrt 24.10.2",
    "online",
    "access_point",
    { config_drift: true },
  ),
  mk(
    "d4",
    "Garage AP",
    "192.168.1.4",
    "Netgear WAX206",
    "OpenWrt 23.05.5",
    "offline",
    "access_point",
    { last_seen_at: ago(190) },
  ),
  // `?aps=5` adds access points with long names, to check the Home network picture with many.
  ...Array.from(
    {
      length: Math.min(
        3,
        Math.max(0, Number(new URLSearchParams(location.search).get("aps")) - 4 + 1) || 0,
      ),
    },
    (_, i) =>
      mk(
        "x" + i,
        ["Basement workshop access point", "Garden office", "Guest bedroom upstairs"][i],
        "192.168.1." + (5 + i),
        "TP-Link Archer AX23",
        "OpenWrt 23.05.5",
        "online",
        "access_point",
        {},
      ),
  ),
];
const users: T.UserRecord[] = [
  {
    id: "u1",
    username: "demo",
    role: "admin",
    created_at: ago(9000),
    disabled: false,
    disabled_at: null,
  },
  {
    id: "u2",
    username: "alex",
    role: "operator",
    created_at: ago(3000),
    disabled: false,
    disabled_at: null,
  },
];
const settings: T.MonitoringSettings = {
  enabled: true,
  interval_seconds: 60,
  snapshots_enabled: true,
  snapshot_interval_seconds: 3600,
  client_tracking_enabled: true,
  client_poll_interval_seconds: 30,
  backups_enabled: true,
  backup_interval_seconds: 86400,
  backup_retention: 5,
  snapshot_retention: 100,
  backup_retention_manual: 5,
  backup_retention_change: 5,
  roam_history_days: 30,
  usage_tracking_enabled: true,
  digest_enabled: false,
  digest_weekday: 1,
  digest_hour: 9,
  site_history_enabled: false,
  server_time: "Mon 9 Nov 09:00 UTC",
};
// Stress profile (?stress): 5 access points with 30-character names, many attention items, so
// layout checks see the largest case a real network can produce. See scripts/ui-layout-guard.mjs.
const demoDfsApplied = new Set<string>();
const demoStress = typeof location !== "undefined" && location.search.includes("stress");
if (demoStress) {
  devices = [
    ...devices.slice(0, 3),
    mk(
      "d5",
      "Basement workshop access point",
      "192.168.1.5",
      "TP-Link Archer AX23",
      "OpenWrt 24.10.4",
      "online",
      "access_point",
    ),
    mk(
      "d6",
      "Top floor guest bedroom point",
      "192.168.1.6",
      "TP-Link Archer AX23",
      "OpenWrt 24.10.4",
      "online",
      "access_point",
    ),
    devices[3],
  ];
} else if (typeof location !== "undefined" && location.search.includes("mesh-groups")) {
  devices = [
    ...devices,
    mk(
      "d5",
      "Hallway AP",
      "192.168.1.5",
      "TP-Link Archer AX23",
      "OpenWrt 24.10.4",
      "online",
      "access_point",
    ),
  ];
}
const history = (): T.MonitoringCheck[] =>
  devices.map((d, i) => ({
    id: i + 1,
    device_id: d.id,
    device_name: d.name,
    status: d.status === "unknown" ? "error" : d.status,
    reason: d.status === "online" ? "" : "No answer on SSH",
    started_at: ago(1),
    finished_at: ago(1),
    duration_ms: 80 + i * 40,
  }));
const clients = [
  ["c1", "Pixel 8", "d2", -52],
  ["c2", "Work laptop", "d2", -58],
  ["c3", "Smart TV", "d2", -63],
  ["c4", "Kids tablet", "d3", -61],
  ["c5", "Thermostat", "d3", -70],
].map(([id, label, dev, dbm]) => ({
  id,
  label,
  name: label,
  mac_hint: "…:" + String(id).padStart(2, "0") + ":ab",
  mac: "a4:83:e7:12:" + String(id).padStart(2, "0") + ":ab",
  type:
    id === "c1"
      ? "phone"
      : id === "c2"
        ? "laptop"
        : id === "c3"
          ? "tv"
          : id === "c4"
            ? "tablet"
            : "smart-home",
  vendor:
    id === "c1"
      ? "Google"
      : id === "c2"
        ? "Apple"
        : id === "c3"
          ? "Samsung"
          : id === "c4"
            ? "Apple"
            : "Google",
  hidden: false,
  device_id: dev,
  interface: "phy0-ap0",
  // Two clients on 2.4 GHz so the Home tile shows the same band split as the mockup.
  interface_label: id === "c4" || id === "c5" ? "HomeWiFi · 2.4 GHz" : "HomeWiFi · 5 GHz",
  band: id === "c4" || id === "c5" ? "2.4 GHz" : "5 GHz",
  channel: id === "c4" || id === "c5" ? 6 : 36,
  signal_dbm: dbm,
  connected: true,
  connected_since: ago(120),
  last_seen: ago(0),
  estimated_device_id: dev,
  placement_confidence: "high",
  signals: [
    {
      device_name: dev === "d2" ? "Living room AP" : "Upstairs AP",
      smoothed_dbm: dbm,
      connected: true,
    },
    ...(id === "c1" ? [{ device_name: "Upstairs AP", smoothed_dbm: -68, connected: false }] : []),
  ],
}));
let autoChannel: T.AutoChannelSettings = {
  enabled: false,
  allow_dfs: true,
  quiet_enabled: false,
  quiet_start: "00:00",
  quiet_end: "06:00",
  window_enabled: true,
  window_start: "02:00",
  window_end: "05:00",
  window_tz: "",
};
let roamingApplied = false;
let demoStatusSettings: T.StatusSettings = { logs_for_operators: false };
let demoTasks: T.DeviceTasks = {
  read_at: now(),
  cron: [
    {
      id: "a1b2c3d4e5f6",
      schedule: "0 4 * * *",
      command: "/etc/init.d/dnsmasq restart",
      label: "Refresh DNS",
      kind: "service",
      name: "dnsmasq",
      action: "restart",
    },
    {
      id: "b2c3d4e5f6a1",
      schedule: "30 3 * * 1",
      command: "/root/backup-config.sh",
      label: "",
      kind: "script",
      path: "/root/backup-config.sh",
    },
    {
      id: "c3d4e5f6a1b2",
      schedule: "0 22 * * 5",
      command: "/sbin/uci set wireless.radio0.disabled=1",
      label: "",
      kind: "custom",
      managed_by: "Wi-Fi schedule",
    },
  ],
  cron_service: { present: true, enabled: true, running: true, clock: "14:05 IST" },
  startup: { exists: true, size: 96, hash: "demo-hash" },
  scripts: ["/root/backup-config.sh", "/usr/local/bin/check-wan.sh"],
};
let demoRcLocal =
  "# Put your custom commands here that should be executed once\n# the system init finished. By default this file does nothing.\n\nexit 0\n";
let demoStatus: T.DeviceStatusSnapshot = {
  read_at: now(),
  services: [
    { name: "dnsmasq", enabled: true, running: true, locked: false },
    { name: "dropbear", enabled: true, running: true, locked: true },
    { name: "firewall", enabled: true, running: true, locked: false },
    { name: "network", enabled: true, running: true, locked: true },
    { name: "odhcpd", enabled: true, running: true, locked: false },
    { name: "sqm", enabled: false, running: false, locked: false },
    { name: "uhttpd", enabled: true, running: true, locked: false },
  ],
  wireguard: {
    checked: true,
    installed: !(typeof location !== "undefined" && location.search.includes("wg=missing")),
    tunnels: [
      {
        name: "wg0",
        public_key: "HIgo9xNzJMWLKASShiTqIybxZ0U3wGLiUeJ1PKf8ykw=",
        listen_port: 51820,
      },
    ],
    peers: [
      {
        tunnel: "wg0",
        public_key: "xTIBA5rboUvnH4htodjb6e697QjLERE7aNvK8cBcTRA=",
        endpoint: "203.0.113.5:51820",
        allowed_ips: "10.8.0.2/32",
        last_handshake: Math.floor(Date.now() / 1000) - 42,
        received: 18234567,
        sent: 4412345,
        keepalive: 25,
      },
    ],
  },
  routes: [
    {
      family: "ipv4",
      target: "default",
      gateway: "192.168.1.1",
      device: "wan",
      metric: 0,
      line: "default via 192.168.1.1 dev wan",
    },
    {
      family: "ipv4",
      target: "192.168.1.0/24",
      device: "br-lan",
      metric: 0,
      line: "192.168.1.0/24 dev br-lan scope link",
    },
    {
      family: "ipv6",
      target: "2001:db8::/64",
      device: "br-lan",
      metric: 256,
      line: "2001:db8::/64 dev br-lan proto static metric 256",
    },
  ],
  connections: { used: 412, max: 65536, nat: true },
  counters: [
    "chain input { packets 8210 bytes 1.2m }",
    "chain forward { packets 44120 bytes 12.8m }",
  ],
  processes: {
    total: 87,
    rows: [
      "  812 root     0:04:31 /usr/sbin/hostapd -s",
      "  640 root     0:02:10 /usr/sbin/dnsmasq -C /var/etc/dnsmasq.conf",
      "  355 root     0:01:22 /sbin/ubusd",
    ],
  },
};
let networkSwitches: T.NetworkSwitch[] = [
  {
    id: "s1",
    name: "Garage switch",
    address: "192.168.1.20",
    port_count: 8,
    notes: "Unmanaged 8-port switch.",
    created_at: ago(9000),
    updated_at: ago(9000),
  },
  {
    id: "s2",
    name: "Hall switch",
    address: "",
    port_count: 5,
    notes: "Unmanaged 5-port switch.",
    created_at: ago(8000),
    updated_at: ago(8000),
  },
];
// C4 fixtures: a switch chain with one link of each confidence style, so the demo draws all
// four words (You set this, Seen, Best guess, Not sure) without a live network.
let demoConnectionLinks: T.ConnectionLink[] = [
  {
    child_kind: "switch",
    child_id: "s1",
    child_port: "port 1",
    parent_kind: "device",
    parent_id: "d1",
    parent_port: "lan1",
    medium: "cable",
    state: "inferred",
    confidence: 85,
    source: "poll",
    first_seen: ago(9000),
    last_seen: ago(1),
  },
  {
    child_kind: "device",
    child_id: "d2",
    child_port: "lan1",
    parent_kind: "switch",
    parent_id: "s1",
    parent_port: "port 4",
    medium: "cable",
    state: "confirmed",
    confidence: 100,
    source: "wiring",
    first_seen: ago(9000),
    last_seen: ago(1),
  },
  {
    child_kind: "switch",
    child_id: "s2",
    child_port: "port 1",
    parent_kind: "switch",
    parent_id: "s1",
    parent_port: "port 7",
    medium: "cable",
    state: "inferred",
    confidence: 80,
    source: "poll",
    first_seen: ago(600),
    last_seen: ago(2),
  },
  {
    child_kind: "device",
    child_id: "d3",
    child_port: "lan1",
    parent_kind: "switch",
    parent_id: "s2",
    parent_port: "port 2",
    medium: "cable",
    state: "inferred",
    confidence: 75,
    source: "poll",
    first_seen: ago(600),
    last_seen: ago(2),
  },
  {
    child_kind: "device",
    child_id: "d4",
    child_port: "lan1",
    parent_kind: "switch",
    parent_id: "s2",
    parent_port: "port 3",
    medium: "cable",
    state: "inferred",
    confidence: 35,
    source: "poll",
    first_seen: ago(300),
    last_seen: ago(4),
  },
  {
    child_kind: "device",
    child_id: "d7",
    child_port: "lan1",
    parent_kind: "switch",
    parent_id: "s2",
    parent_port: "port 5",
    medium: "cable",
    state: "conflict",
    confidence: 40,
    source: "poll",
    first_seen: ago(200),
    last_seen: ago(3),
  },
  {
    child_kind: "device",
    child_id: "d5",
    child_port: "lan1",
    parent_kind: "switch",
    parent_id: "s2",
    parent_port: "port 4",
    medium: "cable",
    state: "inferred",
    confidence: 65,
    source: "poll",
    first_seen: ago(120),
    last_seen: ago(1),
  },
  {
    child_kind: "device",
    child_id: "d6",
    child_port: "",
    parent_kind: "device",
    parent_id: "d2",
    parent_port: "",
    medium: "wifi_backhaul",
    state: "inferred",
    confidence: 45,
    source: "poll",
    first_seen: ago(90),
    last_seen: ago(1),
  },
];
let floor: T.FloorPlan = {
  floors: [
    { id: "ground", name: "Ground" },
    { id: "first", name: "First" },
  ],
  rooms: [
    {
      id: "r1",
      name: "Living room",
      x: 0,
      y: 0,
      w: 6,
      h: 4,
      floor: "ground",
      group: "living",
      walls: { n: "glass", e: "brick", s: "drywall", w: "brick" },
    },
    {
      id: "r1b",
      name: "Living room",
      x: 0,
      y: 4,
      w: 3.5,
      h: 3,
      floor: "ground",
      group: "living",
      walls: { n: "drywall", e: "drywall", s: "drywall", w: "brick" },
    },
    {
      id: "r2",
      name: "Kitchen",
      x: 6,
      y: 0,
      w: 4,
      h: 4,
      floor: "ground",
      walls: { n: "glass", e: "concrete", s: "drywall", w: "brick" },
    },
    {
      id: "r3",
      name: "Bedroom",
      x: 0,
      y: 4,
      w: 5,
      h: 4,
      floor: "first",
      walls: { n: "drywall", e: "wood" },
    },
  ],
  doors: [
    {
      id: "door1",
      room: "r1",
      side: "e",
      at: 1.55,
      width: 0.9,
      material: "wood",
      state: "open",
      floor: "ground",
    },
  ],
  placements: [
    { device_id: "d1", x: 5, y: 3, floor: "ground" },
    { device_id: "d2", x: 3, y: 2, floor: "ground" },
    { device_id: "d3", x: 2.5, y: 6, floor: "first" },
  ],
  room_hints: [
    {
      room_id: "r1",
      occupied: true,
      sensor_count: 1,
      active_sensors: ["Living room Zigbee motion"],
      last_changed: ago(2),
    },
    {
      room_id: "r2",
      occupied: false,
      sensor_count: 1,
      last_changed: ago(45),
    },
  ],
};
let calibration: T.CalibrationRoom[] = [
  { room_id: "r1", room_name: "Living room", samples: 3, last_at: ago(30), ready: true },
  { room_id: "r2", room_name: "Kitchen", samples: 1, last_at: ago(30), ready: false },
  { room_id: "r3", room_name: "Bedroom", samples: 0, last_at: null, ready: false },
];
let optimizeRun: T.OptimizeRun | null = null;
let triageRun: T.TriageRun | null = null;
let triagePolls = 0;
let firstContactFindPolls = 0;
const runbookCopy: Record<
  string,
  { title: string; steps: { key: string; label: string }[]; verdict: T.DiagVerdict }
> = {
  internet_down: {
    title: "The internet is down",
    steps: [
      { key: "route", label: "Ask the router for its internet route" },
      { key: "ping", label: "Reach a public address" },
      { key: "dns", label: "Look up a name" },
    ],
    verdict: {
      code: "internet_ok",
      severity: "note",
      text: "The router can reach the internet and look up names. If one device is still offline, run the check for that device.",
      evidence: {
        figures: [
          { label: "Public address reached", value: 1 },
          { label: "Name looked up", value: 1 },
        ],
      },
      action: { kind: "navigate", path: "/devices", label: "Open devices" },
    },
  },
  wifi_drops: {
    title: "Wi-Fi keeps dropping",
    steps: [
      { key: "history", label: "Read the last day of Wi-Fi history" },
      { key: "rules", label: "Compare each device with the usual rules" },
    ],
    verdict: {
      code: "wifi_trouble",
      severity: "warning",
      text: "Pixel had trouble in the last day: it dropped and reconnected often. Open Wi-Fi advice for what to change.",
      evidence: { figures: [{ label: "Devices with trouble", value: 1 }] },
      action: { kind: "navigate", path: "/wifi", label: "Open Wi-Fi advice" },
    },
  },
  device_missing: {
    title: "A device is offline",
    steps: [
      { key: "lookup", label: "Find the device in OpenManage" },
      { key: "reach", label: "Try to reach it on your network" },
    ],
    verdict: {
      code: "device_unreachable",
      severity: "problem",
      text: "Living room AP is not answering on your network. Check that it has power, that its network cable is plugged in at both ends, and that its light is on. Then run the check again.",
      evidence: {},
      action: { kind: "navigate", path: "/devices/d2", label: "Open the device" },
    },
  },
};
const optimizePreviewRun = (): T.OptimizeRun => ({
  id: 1,
  status: "previewed",
  detail: "",
  expires_at: new Date(Date.now() + 600000).toISOString(),
  items: [
    {
      id: 1,
      kind: "roaming",
      title: "Improve roaming for HomeWiFi",
      notice:
        "Phones and laptops on Living room AP and Upstairs AP drop Wi-Fi for about 20 seconds each, then reconnect.",
      device_name: "",
      ssid: "HomeWiFi",
      risk: "disconnect",
      selected: false,
      status: "planned",
      changes: [
        {
          setting: "ieee80211r",
          label: "Living room AP · 5 GHz · Fast roaming (802.11r)",
          old_value: "0",
          new_value: "1",
        },
        {
          setting: "ieee80211k",
          label: "Upstairs AP · 5 GHz · Neighbour reports (802.11k)",
          old_value: "0",
          new_value: "1",
        },
      ],
    },
    {
      id: 2,
      kind: "channel",
      title: "Change the channel on Upstairs AP",
      notice: "Phones and laptops on Upstairs AP drop Wi-Fi for about 20 seconds, then reconnect.",
      device_name: "Upstairs AP",
      risk: "disconnect",
      selected: false,
      status: "planned",
      changes: [
        {
          setting: "wireless.radio0.channel",
          label: "Channel (5 GHz)",
          old_value: "36",
          new_value: "44",
        },
      ],
    },
    {
      id: 3,
      kind: "power",
      title: "Lower the transmit power on Living room AP",
      notice:
        "Phones and laptops on Living room AP drop Wi-Fi for about 20 seconds, then reconnect.",
      device_name: "Living room AP",
      risk: "disconnect",
      selected: false,
      status: "planned",
      changes: [
        {
          setting: "wireless.radio0.txpower",
          label: "Transmit power (2.4 GHz)",
          old_value: "20",
          new_value: "17",
        },
      ],
    },
  ],
  skipped: [
    {
      device_name: "Garage AP",
      item: "Transmit power",
      reason: "The radio uses the driver's automatic power.",
    },
  ],
  notes: ["One access point has no stored snapshot."],
});
const ipamRow = (
  ip: string,
  hostname: string,
  macs: string[],
  sources: string[],
  extra: Partial<T.IpamAddress> = {},
): T.IpamAddress => ({
  ip,
  hostname,
  mac_hint: macs[0].slice(0, 8) + ":••:••:••",
  mac_hints: macs.length > 1 ? macs.map((m) => m.slice(0, 8) + ":••:••:••") : undefined,
  macs,
  sources,
  seen_on: ["Main router"],
  last_seen: ago(1),
  subnet: "192.168.1.0/24",
  in_pool: Number(ip.split(".")[3]) >= 100,
  fixed_ip: false,
  ...extra,
});
const hint = (m: string) => m.slice(0, 8) + ":••:••:••";
// Address conflicts with the fix the server plans for each (cmd/openmanage/ipam_fix.go).
const ipam: T.IpamView = {
  subnets: [
    {
      device_id: "d1",
      device_name: "Main router",
      interface: "lan",
      router_address: "192.168.1.1",
      cidr: "192.168.1.0/24",
      pool_start: "192.168.1.100",
      pool_end: "192.168.1.249",
    },
  ],
  addresses: [
    ...devices.map((d, i) =>
      ipamRow(d.address, d.name, ["a4:2b:b0:00:0" + i + ":cd"], ["managed_device"], {
        fixed_ip: true,
        in_pool: false,
        ...(d.role === "router" ? {} : { managed_device_id: d.id }),
      }),
    ),
    ipamRow("192.168.1.50", "tv", ["dc:a6:32:11:22:33"], ["reservation"], {
      vendor: "Raspberry Pi",
      type: "tv",
      reservation_device_id: "d1",
      last_seen: null,
    }),
    ipamRow("192.168.1.60", "", ["08:3a:f2:aa:bb:01"], ["reservation", "lease"], {
      vendor: "Espressif",
      reservation_device_id: "d1",
      device_guess: "Espressif, most likely a smart-home device",
      name_suggestion: "espressif-smart",
    }),
    ipamRow("192.168.1.61", "", ["00:1f:29:aa:bb:02"], ["lease"], {
      vendor: "HP",
      in_pool: false,
      device_guess: "HP or Brother, most likely a printer",
      name_suggestion: "hp-brother-printer",
    }),
    ipamRow(
      "192.168.1.72",
      "pi",
      ["46:11:22:33:44:55", "b8:27:eb:12:34:56"],
      ["lease", "neighbour"],
      { vendor: "Raspberry Pi" },
    ),
    ipamRow("192.168.1.120", "pixel-8", ["9a:01:02:03:04:ab"], ["lease"], {
      vendor: "Google",
      type: "phone",
    }),
    ipamRow("192.168.1.137", "tv", ["52:9c:10:20:30:40"], ["lease"], { type: "tv" }),
    ipamRow(
      "192.168.1.222",
      "nas",
      ["00:11:32:aa:bb:10", "00:11:32:aa:bb:11"],
      ["lease", "neighbour"],
      { vendor: "Synology" },
    ),
  ],
  routers: [
    {
      device_id: "d1",
      name: "Main router",
      snapshot_captured_at: ago(5),
      polled_at: ago(1),
      has_leases: true,
    },
  ],
  conflicts: [
    {
      kind: "ip_multiple_macs",
      ip: "192.168.1.72",
      severity: "problem",
      message: "192.168.1.72 is claimed by more than one device address (MAC).",
      mac_hints: [hint("46:11:22"), hint("b8:27:eb")],
      holders: [
        {
          ip: "192.168.1.72",
          name: "Pixel 8",
          guess: "Phone",
          mac_hint: hint("46:11:22"),
          kind: "wifi",
          where: "On Wi-Fi at Living room AP, Home 5 GHz, signal -58 dBm",
          connected: true,
          last_seen: new Date(Date.now() - 60_000).toISOString(),
          client_id: "c1",
        },
        {
          ip: "192.168.1.72",
          name: "pi",
          guess: "Raspberry Pi",
          mac_hint: hint("b8:27:eb"),
          kind: "wired",
          where: "Plugged into Main router, port lan3",
          connected: true,
          last_seen: new Date(Date.now() - 120_000).toISOString(),
        },
      ],
      fix: {
        cause: "private_vs_stable",
        recommended: "m0",
        options: [
          {
            key: "m0",
            action: "reserve",
            device_id: "d1",
            op: "add",
            ip: "192.168.1.72",
            name: "pi",
            from_ip: "192.168.1.72",
            from_ip_prefixes: ["b8:27:eb"],
            mac_hints: [hint("b8:27:eb")],
            live: true,
            lease: true,
          },
        ],
      },
    },
    {
      kind: "ip_multiple_macs",
      ip: "192.168.1.222",
      severity: "problem",
      message: "192.168.1.222 is claimed by more than one device address (MAC).",
      mac_hints: [hint("00:11:32"), hint("00:11:32")],
      fix: {
        cause: "same_maker",
        recommended: "both",
        options: [
          {
            key: "both",
            action: "reserve",
            device_id: "d1",
            op: "add",
            ip: "192.168.1.222",
            name: "nas",
            from_ip: "192.168.1.222",
            from_ip_prefixes: ["00:11:32"],
            mac_hints: [hint("00:11:32"), hint("00:11:32")],
            live: true,
            lease: true,
          },
        ],
      },
    },
    {
      kind: "duplicate_hostname",
      ip: "192.168.1.50",
      ips: ["192.168.1.50", "192.168.1.137"],
      severity: "warning",
      message: "The same hostname is shown on more than one address: 192.168.1.50, 192.168.1.137.",
      fix: {
        cause: "name_other_mac",
        recommended: "merge",
        options: [
          {
            key: "merge",
            action: "merge",
            device_id: "d1",
            op: "edit",
            target_ip: "192.168.1.50",
            ip: "192.168.1.50",
            name: "tv",
            from_ip: "192.168.1.137",
            add_macs: true,
            mac_hints: [hint("52:9c:10")],
            other_ip: "192.168.1.137",
            live: true,
            lease: true,
          },
          {
            key: "rename-192.168.1.50",
            action: "rename",
            device_id: "d1",
            op: "edit",
            target_ip: "192.168.1.50",
            ip: "192.168.1.50",
            mac_hints: [hint("dc:a6:32")],
          },
          {
            key: "rename-192.168.1.137",
            action: "rename",
            device_id: "d1",
            op: "add",
            ip: "192.168.1.137",
            from_ip: "192.168.1.137",
            mac_hints: [hint("52:9c:10")],
            live: true,
            lease: true,
          },
        ],
      },
    },
  ],
  notes: ["Demo data, not a real network."],
  live_as_of: null,
  live_stale: false,
};
// A reservation preview in the demo: echoes the request and, on Apply, clears the conflict it fixes.
let demoReservation: any = null;
const demoRemovals: any[] = [];
const demoReservationPreview = (body: any) => {
  const row = (ip: string) => ipam.addresses.find((a: any) => a.ip === ip);
  const target = body?.target_ip ?? body?.ip;
  const from = (row(body?.from_ip)?.macs ?? []).filter(
    (m: string) =>
      !body?.from_ip_prefixes?.length || body.from_ip_prefixes.some((p: string) => m.startsWith(p)),
  );
  const old =
    body?.op === "add"
      ? null
      : {
          ip: target,
          name: row(target)?.hostname ?? "",
          mac_hints: (row(target)?.macs ?? []).map(hint),
        };
  const macs =
    body?.macs ??
    (body?.from_ip
      ? [...(body.add_macs ? (row(target)?.macs ?? []) : []), ...from]
      : (row(target)?.macs ?? []));
  const impact =
    body?.from_ip && body.from_ip !== body.ip
      ? [
          `A reserved device is currently at ${body.from_ip} and may be moved to ${body.ip} when it renews.`,
        ]
      : [];
  if (impact.length && !body?.acknowledge_client_impact)
    return [
      409,
      { error: "acknowledge", code: "client_impact_ack_required", client_impact: impact },
    ] as [number, unknown];
  demoReservation = {
    id: 1,
    device_id: "d1",
    op: body?.op,
    section: "om_demo",
    status: "previewed",
    detail: "",
    created_at: now(),
    expires_at: new Date(Date.now() + 600000).toISOString(),
    finished_at: null,
    old,
    new:
      body?.op === "remove"
        ? null
        : { ip: body.ip, name: body.name ?? "", mac_hints: macs.map(hint) },
    warnings: [],
    client_impact: impact,
    client_impact_acknowledged: impact.length > 0,
    fixes: [body?.ip, body?.from_ip, body?.target_ip],
  };
  return [201, demoReservation] as [number, unknown];
};
const demoReservationApply = () => {
  const ips: string[] = demoReservation?.fixes ?? [];
  ipam.conflicts = ipam.conflicts.filter((c: any) => !ips.includes(c.ip));
  const r = ipam.addresses.find((a: any) => a.ip === demoReservation?.new?.ip);
  if (r) {
    r.reservation_device_id = "d1";
    if (!r.sources.includes("reservation")) r.sources = [...r.sources, "reservation"];
    if (demoReservation.new.name) r.hostname = demoReservation.new.name;
  }
  return [
    200,
    {
      ...demoReservation,
      status: "applied",
      finished_at: now(),
      detail: "applied, verified over a new connection, and confirmed (demo)",
    },
  ] as [number, unknown];
};
let demoMissingSnapshots = ["Garage AP"];
const roaming: T.RoamingReport = {
  networks: [
    {
      ssid: "HomeWiFi",
      uniform: false,
      issues: [
        {
          level: "problem",
          code: "ft",
          text: "Fast roaming is on for Living room AP but off for Upstairs AP.",
        },
      ],
      members: devices.slice(1, 3).map((d, i) => ({
        device_id: d.id,
        device_name: d.name,
        section: "default_radio" + i,
        band: "5g",
        channel: i ? "44" : "36",
        encryption: "sae-mixed",
        disabled: false,
        fast_roaming: i === 0,
        neighbor_reports: true,
        bss_transition: true,
        mobility_domain: "4f57",
      })),
    },
    {
      ssid: "HomeWiFi-IoT",
      uniform: true,
      excluded: true,
      issues: [],
      members: devices.slice(1, 3).map((d, i) => ({
        device_id: d.id,
        device_name: d.name,
        section: "iot_radio" + i,
        band: "2g",
        channel: i ? "11" : "6",
        encryption: "psk2",
        disabled: false,
        fast_roaming: false,
        neighbor_reports: true,
        bss_transition: true,
        mobility_domain: "4f57",
      })),
    },
    {
      ssid: "Guests",
      uniform: true,
      issues: [],
      members: devices.slice(1, 3).map((d, i) => ({
        device_id: d.id,
        device_name: d.name,
        section: "guest_radio" + i,
        band: i ? "5g" : "2g",
        channel: i ? "36" : "1",
        encryption: "psk2",
        disabled: false,
        fast_roaming: true,
        neighbor_reports: true,
        bss_transition: true,
        mobility_domain: "4f57",
      })),
    },
  ],
  devices_without_snapshot: ["Garage AP"],
  oldest_snapshot_at: ago(300),
  device_count: 4,
};
// One action each, so the feed never shows the same sentence twice (layout guard rule k).
const audit: T.AuditEvent[] = Array.from({ length: 8 }, (_, i) => ({
  id: i + 1,
  username: "Alex",
  action: [
    "login",
    "device.create",
    "snapshot.capture",
    "backup.create",
    "config.apply",
    "firmware.upgrade",
    "ipam.reservation.create",
    "wifi.auto_channel.apply",
  ][i],
  resource_type: "device",
  resource_id: "d" + (1 + (i % 4)),
  details: {},
  created_at: ago(i * 47),
}));
const maintenanceOps = [
  {
    name: "restart_dnsmasq",
    label: "Restart DHCP and DNS",
    description:
      "Restarts dnsmasq. DHCP and DNS pause for a few seconds; Wi-Fi clients stay connected.",
    disruptive: false,
    needs_name: false,
  },
  {
    name: "reload_firewall",
    label: "Reload firewall",
    description:
      "Re-applies the firewall rules. Open connections may reset briefly, including this one.",
    disruptive: true,
    needs_name: false,
  },
  {
    name: "restart_wifi",
    label: "Restart Wi-Fi",
    description:
      "Reloads the radios. Every Wi-Fi client on this device disconnects and reconnects.",
    disruptive: true,
    needs_name: false,
  },
  {
    name: "factory_reset",
    label: "Reset device to factory settings",
    description:
      "Erases every setting, Wi-Fi network and password on the device, then restarts it. The device leaves OpenManage until you set it up again.",
    disruptive: false,
    needs_name: true,
    erases: true,
  },
  {
    name: "reboot",
    label: "Reboot device",
    description:
      "Restarts the device. It is offline for a minute or two and all clients disconnect.",
    disruptive: true,
    needs_name: true,
  },
];
const settingFields = [
  {
    key: "system.hostname",
    label: "Hostname",
    kind: "string",
    editable: true,
    unlock_required: false,
    secret: false,
    risk: "safe",
    help: "The name this device shows in OpenManage and on the network.",
    config: "system",
    section: "system",
    option: "hostname",
  },
  {
    key: "system.timezone",
    label: "Timezone",
    kind: "string",
    editable: true,
    unlock_required: false,
    secret: false,
    risk: "safe",
    help: "POSIX timezone string, a common city such as Asia/Kolkata, or a UTC offset such as UTC+5:30.",
    config: "system",
    section: "system",
    option: "timezone",
  },
  {
    key: "system.ntp.enabled",
    label: "NTP client",
    kind: "bool",
    editable: true,
    unlock_required: false,
    options: ["0", "1"],
    secret: false,
    risk: "safe",
    help: "Keep the clock right using NTP.",
    config: "system",
    section: "ntp",
    option: "enabled",
  },
];
const demoTunerAuto = typeof location !== "undefined" && location.search.includes("tuner-auto");
let demoSqmTunerState = {
  mode: (demoTunerAuto ? "auto" : "ask") as T.SqmTunerMode,
  scheduled_tests: false,
  currentDownKbps: 100000,
  currentUpKbps: 20000,
  bestDownKbps: 122000,
  updated_at: ago(60),
};

let demoSqmNight = {
  night_tune: demoTunerAuto,
  night_hour: 3,
  night_tz: "UTC",
  night_hour_auto: true,
  busy_limit_kbps: 0,
  plan_down_kbps: 0,
  plan_up_kbps: 0,
  running: false,
  pollsLeft: 0,
  nextId: 1,
  runs: [] as T.SqmNightRun[],
};

function demoNightRun(): T.SqmNightRun {
  const cands: T.SqmNightCandidate[] = [0.95, 0.9, 0.85].map((f) => ({
    fraction: f,
    down_kbps: Math.round(200000 * f),
    up_kbps: Math.round(40000 * f),
    down_mbps: 200 * f,
    idle_ms: 10,
    loaded_ms: f > 0.92 ? 70 : 16,
    bloat_ms: f > 0.92 ? 60 : 6,
  }));
  return {
    id: demoSqmNight.nextId++,
    trigger: "manual",
    status: "suggested",
    started_at: now(),
    finished_at: now(),
    prior_down_kbps: demoSqmTunerState.currentDownKbps,
    prior_up_kbps: demoSqmTunerState.currentUpKbps,
    base_down_mbps: 200,
    base_up_mbps: 40,
    base_bloat_ms: 140,
    chosen_down_kbps: 180000,
    chosen_up_kbps: 36000,
    candidates: cands,
    note: "Fastest rate that keeps lag under load low. Your old settings are back until you apply this.",
  };
}

function demoSqmNightState(): T.SqmNightState {
  if (demoSqmNight.running && --demoSqmNight.pollsLeft <= 0) {
    demoSqmNight.running = false;
    demoSqmNight.runs = [
      demoNightRun(),
      ...demoSqmNight.runs.map((r) =>
        r.status === "suggested" ? { ...r, status: "superseded" as const } : r,
      ),
    ];
  }
  const top = demoSqmNight.runs[0];
  return {
    settings: {
      night_tune: demoSqmNight.night_tune,
      night_hour: demoSqmNight.night_hour,
      night_tz: demoSqmNight.night_tz,
      night_hour_auto: demoSqmNight.night_hour_auto,
      busy_limit_kbps: demoSqmNight.busy_limit_kbps,
      plan_down_kbps: demoSqmNight.plan_down_kbps,
      plan_up_kbps: demoSqmNight.plan_up_kbps,
    },
    quiet: { ok: true, hour: 2, days: 14 },
    effective_hour: demoSqmNight.night_hour_auto ? 2 : demoSqmNight.night_hour,
    busy_limit_kbps: demoSqmNight.busy_limit_kbps || 6000,
    mode: demoSqmTunerState.mode,
    running: demoSqmNight.running,
    runs: demoSqmNight.runs,
    suggestion: top && top.status === "suggested" ? top : null,
  };
}

function demoSqmTunerResponse(): T.SqmTunerState {
  const minKbps = Math.round(demoSqmTunerState.bestDownKbps * 0.5);
  const maxKbps = Math.round(demoSqmTunerState.bestDownKbps * 0.95);
  const forceLower = demoHas("ob5-tuner=lower");
  const cur = demoSqmTunerState.currentDownKbps;
  let action: T.SqmTunerSuggestion["action"] = "";
  let rec = 0;
  let reason = "The set rate matches the measured speed.";
  if (forceLower && cur > minKbps) {
    action = "lower";
    rec = Math.max(minKbps, Math.round(cur * 0.95));
    reason =
      "Calls and games still lag under load, so a slightly lower rate keeps the queue on the router.";
  } else if (!forceLower && cur < 108900) {
    action = "raise";
    rec = Math.min(maxKbps, 108900);
    reason = "The internet is faster than the limit we set, so a higher rate uses more of it.";
  }
  return {
    settings: {
      mode: demoSqmTunerState.mode,
      scheduled_tests: demoSqmTunerState.scheduled_tests,
      updated_at: demoSqmTunerState.updated_at,
    },
    suggestion: {
      action,
      current_kbps: cur,
      recommended_kbps: rec,
      min_kbps: minKbps,
      max_kbps: maxKbps,
      reason,
      bounds: "Between 50% and 95% of the best measured speed.",
    },
    history: [
      {
        down_mbps: 120,
        up_mbps: 24,
        idle_ms: 10,
        loaded_ms: forceLower ? 48 : 20,
        host: "Cloudflare",
        metered: false,
        tested_at: ago(180),
      },
      {
        down_mbps: 121,
        up_mbps: 25,
        idle_ms: 10,
        loaded_ms: forceLower ? 52 : 22,
        host: "Cloudflare",
        metered: false,
        tested_at: ago(120),
      },
      {
        down_mbps: 122,
        up_mbps: 25,
        idle_ms: 10,
        loaded_ms: forceLower ? 50 : 21,
        host: "Cloudflare",
        metered: false,
        tested_at: ago(60),
      },
    ],
  };
}

// The demo's copy of the server's level tagging (settingscatalog/levels.go).
const fine = fineTune as {
  fields: Record<string, string[]>;
  sections: string[];
  options: Record<string, string[]>;
};
function tagDemoFields<F extends { config: string; option: string }>(fields: F[] = []) {
  return fields.map((f) => ({
    ...f,
    level: fine.fields[f.config]?.includes(f.option) ? "advanced" : "simple",
  }));
}
function tagDemoSettings(s: T.DeviceSettings): T.DeviceSettings {
  return {
    ...s,
    fields: tagDemoFields(s.fields),
    interface_fields: tagDemoFields(s.interface_fields),
    dhcp_fields: tagDemoFields(s.dhcp_fields),
    firewall_fields: tagDemoFields(s.firewall_fields),
  };
}
function tagDemoSchema<
  S extends {
    pages: { fields: { config?: string; option?: string }[] }[];
    sections: { package: string; type: string; options?: { name: string }[] }[];
  },
>(schema: S) {
  return {
    pages: schema.pages.map((p) => ({
      ...p,
      fields: tagDemoFields(p.fields as { config: string; option: string }[]),
    })),
    sections: schema.sections.map((sec) => {
      const key = sec.package + "/" + sec.type;
      return {
        ...sec,
        level: fine.sections.includes(key) ? "advanced" : "simple",
        options: sec.options?.map((o) => ({
          ...o,
          level: fine.options[key]?.includes(o.name) ? "advanced" : "simple",
        })),
      };
    }),
  };
}
const demoSettingsCache = new Map<string, T.DeviceSettings>();
const demoBatchesCache = new Map<string, T.ConfigChangeBatchRecord[]>();
const demoDnsServers: T.DnsServer[] = (
  [
    ["Cloudflare", "plain", "1.1.1.1"],
    ["Cloudflare", "https", "https://cloudflare-dns.com/dns-query"],
    ["Google", "plain", "8.8.8.8"],
    ["Google", "tls", "tls://dns.google"],
    ["Quad9", "quic", "quic://dns.quad9.net"],
    ["AdGuard", "quic", "quic://dns.adguard-dns.com"],
  ] as const
).map(([name, protocol, address]) => ({ name, protocol, address }));
let demoDnsCustom: T.DnsServer[] = [];
let demoLed: {
  enabled: boolean;
  group: string;
  judge: "internet" | "gateway";
  custom: boolean;
  mapping: Record<string, T.LedStyle> | null;
} = { enabled: true, group: "status", judge: "internet", custom: false, mapping: null };

function demoLedView(): T.LedStatus {
  const preset: Record<string, T.LedStyle> = {
    ok: { color: "green", pattern: "breathe" },
    attention: { color: "yellow", pattern: "slow" },
    tether: { color: "blue", pattern: "breathe" },
    no_internet: { color: "red", pattern: "slow" },
    link_down: { color: "red", pattern: "fast" },
  };
  const m = demoLed.mapping ?? preset;
  const info: [string, string, string][] = [
    ["ok", "All good", "The device reaches its gateway and the internet."],
    ["attention", "Needs a look", "The device answers but a health check failed."],
    ["tether", "Phone or modem link", "The internet comes in over a USB or mobile link."],
    ["no_internet", "No internet", "The device reaches its gateway but not the internet."],
    ["link_down", "Link down", "The device has no route or cannot reach its gateway."],
  ];
  return {
    available: true,
    enabled: demoLed.enabled,
    group: demoLed.group,
    groups: [
      {
        key: "status",
        leds: ["green:status", "red:status", "blue:status"],
        colors: ["blue", "green", "red"],
        can_color: true,
        can_blink: true,
        can_breathe: true,
      },
    ],
    judge: demoLed.judge,
    custom: demoLed.custom,
    states: info.map(([key, label, help]) => ({
      key,
      label,
      help,
      color: m[key].color,
      pattern: m[key].pattern,
      approx: false,
      lit: [],
    })),
    colors: ["green", "yellow", "red", "blue", "white", "off"],
    patterns: ["steady", "breathe", "slow", "fast"],
    current_state: "ok",
  };
}

let demoBatchNextId = 1;
let demoSectionNextId = 3;

const demoRouterSetupRuns = new Map<string, T.SetupRunRecord[]>();
let demoRouterSetupNextId = 10;
let demoRouterBackupVerified = false;
const demoRouterBackups = new Map<string, T.DeviceBackup[]>();

function getDemoDeviceSettings(id: string): T.DeviceSettings {
  let cached = demoSettingsCache.get(id);
  if (!cached) {
    cached = buildDemoDeviceSettings(id);
    demoSettingsCache.set(id, cached);
  }
  return cached;
}

function buildDemoDeviceSettings(id: string): T.DeviceSettings {
  const d = devices.find((x) => x.id === id);
  return {
    device_id: id,
    captured_at: now(),
    read_at: now(),
    read_source: "poll",
    wifi_capabilities: {
      wpad_variant: "full",
      wpad_package: "wpad-mbedtls",
      supports_wpa3: true,
      supports_owe: true,
      smart_home_clients: 2,
    },
    packages: {
      system: {
        version: "1",
        sections: [
          {
            name: "system",
            type: "system",
            options: [
              {
                name: "hostname",
                value:
                  id === "d1" && demoHas("ob3-router") && !demoHas("ob3-router=replace")
                    ? "OpenWrt"
                    : (d?.name ?? "OpenWrt"),
                secret: false,
              },
              { name: "timezone", value: "UTC", secret: false },
            ],
          },
          {
            name: "ntp",
            type: "ntp",
            options: [
              { name: "enabled", value: "1", secret: false },
              { name: "server", value: "0.openwrt.pool.ntp.org", secret: false },
            ],
          },
          {
            name: "led_power",
            type: "led",
            options: [
              { name: "name", value: "Power", secret: false },
              { name: "sysfs", value: "green:power", secret: false },
              { name: "trigger", value: "default-on", secret: false },
            ],
          },
          {
            name: "led_wan",
            type: "led",
            options: [
              { name: "name", value: "Internet", secret: false },
              { name: "sysfs", value: "green:wan", secret: false },
              { name: "trigger", value: "netdev", secret: false },
            ],
          },
        ],
      },
      fstab: {
        version: "1",
        sections: [
          {
            name: "cfg040001",
            type: "mount",
            options: [
              { name: "target", value: "/mnt/usb", secret: false },
              { name: "uuid", value: "1234-ABCD", secret: false },
              { name: "fstype", value: "ext4", secret: false },
              { name: "enabled", value: "1", secret: false },
            ],
          },
        ],
      },
      network: {
        version: "1",
        sections: [
          {
            name: "lan",
            type: "interface",
            options: [
              { name: "proto", value: "static", secret: false },
              { name: "ipaddr", value: d?.address ?? "192.168.1.2", secret: false },
              { name: "netmask", value: "255.255.255.0", secret: false },
              { name: "gateway", value: "192.168.1.1", secret: false },
              { name: "device", value: "br-lan", secret: false },
              { name: "dns", value: "192.168.1.1", secret: false },
            ],
          },
          ...(d?.role === "router"
            ? [
                {
                  name: "wan",
                  type: "interface",
                  options: [
                    { name: "proto", value: "pppoe", secret: false },
                    { name: "username", value: "home@provider.example", secret: false },
                    { name: "device", value: "wan", secret: false },
                  ],
                },
              ]
            : []),
          ...(d?.role === "router"
            ? [
                {
                  name: "cfg050001",
                  type: "device",
                  options: [
                    { name: "name", value: "br-lan", secret: false },
                    { name: "type", value: "bridge", secret: false },
                    { name: "ports", value: "lan1 lan2 lan3 lan4", secret: false },
                  ],
                },
              ]
            : []),
          {
            name: "guest",
            type: "interface",
            options: [
              { name: "proto", value: "static", secret: false },
              { name: "ipaddr", value: "192.168.2.1", secret: false },
            ],
          },
          {
            name: "wg0",
            type: "interface",
            options: [
              { name: "proto", value: "wireguard", secret: false },
              { name: "private_key", value: "", secret: true },
              { name: "listen_port", value: "51820", secret: false },
              { name: "addresses", value: "10.8.0.1/24", secret: false },
            ],
          },
          {
            name: "cfg020010",
            type: "wireguard_wg0",
            options: [
              { name: "description", value: "phone", secret: false },
              {
                name: "public_key",
                value: "xTIBA5rboUvnH4htodjb6e697QjLERE7aNvK8cBcTRA=",
                secret: false,
              },
              { name: "allowed_ips", value: "10.8.0.2/32", secret: false },
              { name: "persistent_keepalive", value: "25", secret: false },
            ],
          },
          {
            name: "cfg020001",
            type: "route",
            options: [
              { name: "interface", value: "lan", secret: false },
              { name: "target", value: "10.20.0.0/16", secret: false },
              { name: "gateway", value: "192.168.1.2", secret: false },
              { name: "metric", value: "0", secret: false },
            ],
          },
          {
            name: "cfg020002",
            type: "route",
            options: [
              { name: "interface", value: "lan", secret: false },
              { name: "target", value: "10.30.0.0/16", secret: false },
              { name: "gateway", value: "192.168.1.3", secret: false },
              { name: "metric", value: "10", secret: false },
            ],
          },
          {
            name: "cfg020003",
            type: "route6",
            options: [
              { name: "interface", value: "lan", secret: false },
              { name: "target", value: "2001:db8:2::/64", secret: false },
              { name: "gateway", value: "fe80::1", secret: false },
            ],
          },
          {
            name: "cfg020004",
            type: "rule",
            options: [
              { name: "src", value: "192.168.1.0/24", secret: false },
              { name: "lookup", value: "main", secret: false },
              { name: "priority", value: "1000", secret: false },
            ],
          },
        ],
      },
      dropbear: {
        version: "1",
        sections: [
          {
            name: "dropbear",
            type: "dropbear",
            options: [
              { name: "PasswordAuth", value: "on", secret: false },
              { name: "RootPasswordAuth", value: "on", secret: false },
              { name: "Port", value: "22", secret: false },
              { name: "Interface", value: "lan", secret: false },
            ],
          },
        ],
      },
      uhttpd: {
        version: "1",
        sections: [
          {
            name: "main",
            type: "uhttpd",
            options: [
              { name: "listen_http", value: "0.0.0.0:80\n[::]:80", secret: false },
              { name: "listen_https", value: "0.0.0.0:443\n[::]:443", secret: false },
              { name: "rfc1918_filter", value: "1", secret: false },
            ],
          },
        ],
      },
      dhcp: {
        version: "1",
        sections: [
          {
            name: "dnsmasq",
            type: "dnsmasq",
            options: [
              { name: "domain", value: "lan", secret: false },
              { name: "server", value: "192.168.1.53", secret: false },
              { name: "rebind_protection", value: "1", secret: false },
              { name: "cachesize", value: "1000", secret: false },
            ],
          },
          {
            name: "cfg030001",
            type: "domain",
            options: [
              { name: "name", value: "printer.lan", secret: false },
              { name: "ip", value: "192.168.1.20", secret: false },
            ],
          },
          {
            name: "cfg030002",
            type: "cname",
            options: [
              { name: "cname", value: "nas.lan", secret: false },
              { name: "target", value: "server.lan", secret: false },
            ],
          },
          {
            name: "lan",
            type: "dhcp",
            options: [
              {
                name: "ignore",
                value: id === "d1" && demoHas("ob3-router") ? "1" : "0",
                secret: false,
              },
              { name: "start", value: "100", secret: false },
              { name: "limit", value: "150", secret: false },
              { name: "leasetime", value: "12h", secret: false },
            ],
          },
        ],
      },
      // The two radios the Overview card shows, with the channels and widths the mockup uses.
      wireless: {
        version: "1",
        sections:
          id === "d1" && demoHas("ob3-router=no-radios")
            ? []
            : [
                {
                  name: "radio0",
                  type: "wifi-device",
                  options: [
                    { name: "band", value: "5g", secret: false },
                    { name: "channel", value: "36", secret: false },
                    { name: "htmode", value: "HE80", secret: false },
                    { name: "disabled", value: "0", secret: false },
                    { name: "txpower", value: "20", secret: false },
                  ],
                },
                {
                  name: "radio1",
                  type: "wifi-device",
                  options: [
                    { name: "band", value: "2g", secret: false },
                    { name: "channel", value: "6", secret: false },
                    { name: "htmode", value: "HT20", secret: false },
                    { name: "disabled", value: "0", secret: false },
                    { name: "txpower", value: "20", secret: false },
                  ],
                },
              ],
      },
      firewall: {
        version: "1",
        sections: [
          {
            name: "lan",
            type: "zone",
            options: [
              { name: "name", value: "lan", secret: false },
              { name: "network", value: "lan", secret: false },
              { name: "input", value: "REJECT", secret: false },
              { name: "output", value: "ACCEPT", secret: false },
              { name: "forward", value: "REJECT", secret: false },
            ],
          },
          {
            name: "wan",
            type: "zone",
            options: [
              { name: "name", value: "wan", secret: false },
              { name: "network", value: "wan wan6", secret: false },
              { name: "input", value: "DROP", secret: false },
              { name: "masq", value: "1", secret: false },
              { name: "output", value: "ACCEPT", secret: false },
              { name: "forward", value: "DROP", secret: false },
            ],
          },
          {
            name: "cfg010001",
            type: "rule",
            options: [
              { name: "name", value: "Allow HTTPS", secret: false },
              { name: "enabled", value: "1", secret: false },
              { name: "src", value: "lan", secret: false },
              { name: "dest", value: "wan", secret: false },
              { name: "proto", value: "tcp", secret: false },
              { name: "dest_port", value: "443", secret: false },
              { name: "target", value: "ACCEPT", secret: false },
            ],
          },
          {
            name: "cfg010002",
            type: "rule",
            options: [
              { name: "name", value: "Allow Ping WAN", secret: false },
              { name: "enabled", value: "1", secret: false },
              { name: "src", value: "wan", secret: false },
              { name: "proto", value: "icmp", secret: false },
              { name: "target", value: "ACCEPT", secret: false },
            ],
          },
          {
            name: "cfg030001",
            type: "redirect",
            options: [
              { name: "name", value: "Game server", secret: false },
              { name: "proto", value: "tcp", secret: false },
              { name: "src", value: "wan", secret: false },
              { name: "src_dport", value: "25565", secret: false },
              { name: "dest", value: "lan", secret: false },
              { name: "dest_ip", value: "192.168.1.50", secret: false },
              { name: "dest_port", value: "25565", secret: false },
              { name: "enabled", value: "1", secret: false },
            ],
          },
        ],
      },
      ...(d?.role === "router"
        ? {
            mwan3: {
              version: "1",
              sections: [
                {
                  name: "wan",
                  type: "interface",
                  options: [
                    { name: "enabled", value: "1", secret: false },
                    { name: "track_ip", value: "1.1.1.1 9.9.9.9 8.8.8.8", secret: false },
                    { name: "reliability", value: "2", secret: false },
                  ],
                },
                {
                  name: "wan2",
                  type: "interface",
                  options: [
                    { name: "enabled", value: "1", secret: false },
                    { name: "track_ip", value: "1.0.0.1 9.9.9.10 8.8.4.4", secret: false },
                    { name: "reliability", value: "2", secret: false },
                    { name: "om_managed", value: "1", secret: false },
                  ],
                },
                {
                  name: "om_wan_m1_w1",
                  type: "member",
                  options: [
                    { name: "interface", value: "wan", secret: false },
                    { name: "metric", value: "1", secret: false },
                    { name: "weight", value: "1", secret: false },
                  ],
                },
                {
                  name: "om_wan2_m2_w1",
                  type: "member",
                  options: [
                    { name: "interface", value: "wan2", secret: false },
                    { name: "metric", value: "2", secret: false },
                    { name: "weight", value: "1", secret: false },
                  ],
                },
                {
                  name: "om_failover",
                  type: "policy",
                  options: [
                    { name: "use_member", value: "om_wan_m1_w1 om_wan2_m2_w1", secret: false },
                    { name: "last_resort", value: "unreachable", secret: false },
                  ],
                },
                {
                  name: "default_rule_v4",
                  type: "rule",
                  options: [{ name: "use_policy", value: "om_failover", secret: false }],
                },
                {
                  name: "https",
                  type: "rule",
                  options: [{ name: "use_policy", value: "balanced", secret: false }],
                },
              ],
            },
            upnpd: {
              version: "1",
              sections: [
                {
                  name: "config",
                  type: "upnpd",
                  options: [
                    { name: "enabled", value: "0", secret: false },
                    { name: "enable_upnp", value: "1", secret: false },
                    { name: "enable_natpmp", value: "1", secret: false },
                    { name: "secure_mode", value: "1", secret: false },
                    { name: "log_output", value: "0", secret: false },
                    { name: "internal_iface", value: "lan", secret: false },
                    { name: "port", value: "5000", secret: false },
                  ],
                },
              ],
            },
          }
        : {}),
      ...(demoHas("ob5-tuner") && d?.role === "router"
        ? {
            sqm: {
              version: "1",
              sections: [
                {
                  name: "@queue[0]",
                  type: "queue",
                  options: [
                    { name: "enabled", value: "1", secret: false },
                    { name: "interface", value: "eth0", secret: false },
                    {
                      name: "download",
                      value: String(demoSqmTunerState.currentDownKbps),
                      secret: false,
                    },
                    {
                      name: "upload",
                      value: String(demoSqmTunerState.currentUpKbps),
                      secret: false,
                    },
                    { name: "qdisc", value: "cake", secret: false },
                    { name: "script", value: "piece_of_cake.qos", secret: false },
                    { name: "linklayer", value: "ethernet", secret: false },
                    { name: "overhead", value: "44", secret: false },
                  ],
                },
              ],
            },
          }
        : {}),
    },
    fields: ["radio0", "radio1"].flatMap((radio, i) => [
      {
        key: "wireless." + radio + ".txpower",
        label: "Transmit power",
        kind: "int",
        value: "20",
        editable: true,
        unlock_required: false,
        secret: false,
        risk: "disruptive",
        help: "Radio transmit power in dBm.",
        config: "wireless",
        section: radio,
        option: "txpower",
        min: 0,
        max: 30,
      },
      {
        key: "wireless." + radio + ".channel",
        label: "Channel",
        kind: "string",
        value: i ? "6" : "36",
        editable: true,
        unlock_required: false,
        secret: false,
        risk: "disruptive",
        help: "Radio channel.",
        config: "wireless",
        section: radio,
        option: "channel",
      },
    ]),
    interface_fields: [
      {
        key: "network.lan.proto",
        label: "lan protocol",
        kind: "enum",
        editable: true,
        secret: false,
        unlock_required: false,
        risk: "management",
        group: "lan",
        help: "How this interface gets its address.",
        config: "network",
        section: "lan",
        option: "proto",
        options: ["static", "dhcp", "dhcpv6", "pppoe", "none"],
      },
      {
        key: "network.lan.device",
        label: "lan device",
        kind: "string",
        editable: true,
        secret: false,
        unlock_required: false,
        risk: "management",
        group: "lan",
        help: "Kernel interface or bridge this network uses.",
        config: "network",
        section: "lan",
        option: "device",
      },
      {
        key: "network.guest.ipaddr",
        label: "guest IPv4 address",
        kind: "ipv4",
        editable: true,
        secret: false,
        unlock_required: false,
        risk: "disruptive",
        group: "guest",
        help: "Static IPv4 address of this interface.",
        config: "network",
        section: "guest",
        option: "ipaddr",
      },
    ],
    dhcp_fields: [
      {
        key: "dhcp.dnsmasq.domain",
        label: "Domain",
        kind: "string",
        editable: true,
        secret: false,
        unlock_required: false,
        risk: "safe",
        group: "dnsmasq",
        help: "DNS search domain handed out by dnsmasq.",
        config: "dhcp",
        section: "dnsmasq",
        option: "domain",
      },
      {
        key: "dhcp.dnsmasq.server",
        label: "Upstream DNS servers",
        kind: "list",
        editable: true,
        secret: false,
        unlock_required: false,
        risk: "disruptive",
        group: "dnsmasq",
        help: "One DNS server per line, optionally with /domain/.",
        config: "dhcp",
        section: "dnsmasq",
        option: "server",
      },
      {
        key: "dhcp.dnsmasq.rebind_protection",
        label: "Rebind protection",
        kind: "bool",
        editable: true,
        secret: false,
        unlock_required: false,
        risk: "disruptive",
        group: "dnsmasq",
        help: "Reject upstream DNS answers that point into the local network.",
        config: "dhcp",
        section: "dnsmasq",
        option: "rebind_protection",
        options: ["0", "1"],
      },
      {
        key: "dhcp.lan.ignore",
        label: "Turn off DHCP server",
        kind: "bool",
        editable: true,
        secret: false,
        unlock_required: false,
        risk: "disruptive",
        group: "lan",
        help: "Turn on to stop this device handing out addresses on this pool.",
        config: "dhcp",
        section: "lan",
        option: "ignore",
        options: ["0", "1"],
      },
      {
        key: "dhcp.lan.start",
        label: "DHCP pool start",
        kind: "int",
        editable: true,
        secret: false,
        unlock_required: false,
        risk: "disruptive",
        group: "lan",
        help: "First address of the DHCP pool.",
        config: "dhcp",
        section: "lan",
        option: "start",
        min: 0,
        max: 254,
      },
      {
        key: "dhcp.lan.limit",
        label: "DHCP pool size",
        kind: "int",
        editable: true,
        secret: false,
        unlock_required: false,
        risk: "disruptive",
        group: "lan",
        help: "Number of addresses in the DHCP pool.",
        config: "dhcp",
        section: "lan",
        option: "limit",
        min: 1,
        max: 254,
      },
      {
        key: "dhcp.lan.leasetime",
        label: "Lease time",
        kind: "string",
        editable: true,
        secret: false,
        unlock_required: false,
        risk: "disruptive",
        group: "lan",
        help: "How long a device keeps its address, e.g. 12h.",
        config: "dhcp",
        section: "lan",
        option: "leasetime",
      },
    ],
  };
}

const attentionDemoItems: T.AttentionItem[] = [
  // The mockup leads with a device that needs you, so the demo does too (its guided card shows
  // that device's drawing). The rest keep the server's problem-first order.
  {
    key: "device_offline:d4",
    severity: "warning",
    source: "devices",
    title: "Garage AP is offline",
    detail: "It last answered 3 hours ago. Check its power and network cable.",
    devices: [{ id: "d4", name: "Garage AP" }],
    evidence: { from: ago(190), to: now() },
    action: { kind: "navigate", path: "/devices/d4", label: "Open device" },
    since: ago(190),
    dismissible: false,
  },
  {
    key: "ipam_conflict:ip_multiple_macs:192.168.1.40:",
    severity: "problem",
    source: "ipam",
    title: "Address conflict on 192.168.1.40",
    detail: "Two devices were seen using 192.168.1.40 in the last poll.",
    evidence: { from: ago(60), to: now() },
    action: { kind: "navigate", path: "/addresses", label: "Review addresses" },
    since: ago(60),
    dismissible: false,
  },
  {
    key: "firmware:d2",
    severity: "note",
    source: "firmware",
    title: "Firmware update available for Living room AP",
    detail:
      "It runs 24.10.4; 24.10.5 is available on the same release branch. Review the upgrade plan before flashing.",
    devices: [{ id: "d2", name: "Living room AP" }],
    evidence: { from: ago(1440), to: now() },
    action: { kind: "navigate", path: "/firmware", label: "Open firmware updates" },
    since: ago(1440),
    dismissible: true,
  },
  {
    key: "advisor:sticky_clients:Living_room_AP,Upstairs_AP:demo",
    severity: "warning",
    source: "advisor",
    title: "Devices cling to Upstairs AP",
    detail:
      "Devices stayed on Upstairs AP with a weak signal while Living room AP heard them at least 10 dB stronger.",
    devices: [{ name: "Living room AP" }, { name: "Upstairs AP" }],
    evidence: {
      from: ago(10080),
      to: now(),
      figures: [
        { label: "Connected AP, typical signal", value: -78, unit: "dBm" },
        { label: "Stronger AP, typical signal", value: -61, unit: "dBm" },
      ],
    },
    action: { kind: "navigate", path: "/wifi", label: "Open Wi-Fi advice" },
    since: ago(10080),
    dismissible: false,
  },
  {
    key: "setup:snapshots",
    severity: "note",
    source: "setup",
    title: "Scheduled snapshots are off",
    detail:
      "Configuration drift and best-practice checks need saved snapshots; without them those checks have no fresh data.",
    evidence: { from: ago(2880), to: now() },
    action: { kind: "navigate", path: "/checks", label: "Open checks" },
    since: ago(2880),
    dismissible: true,
  },
];
let attentionDemoCalls = 0;
let attentionDismissed: Record<string, string> = {};
// One demo connection question so the Connections page and the feed show C5 without a server.
const connectionDemoAsk: T.ConnectionAsk = {
  key: "connection:switch_port:d4",
  kind: "switch_port",
  title: "Which port of Hall switch goes to Garage AP?",
  detail: "The switch port is not known yet. Pick the port the cable is in.",
  subject: { kind: "device", id: "d4", name: "Garage AP" },
  recommended: "port",
  options: [
    {
      id: "port",
      label: "Save the port",
      parent_kind: "switch",
      parent_id: "s1",
      ports: 8,
      parent_port: "1",
    },
    { id: "dont_know", label: "I don't know" },
  ],
  since: ago(120),
};
const connectionDemoItem: T.AttentionItem = {
  key: connectionDemoAsk.key,
  severity: "note",
  source: "connections",
  title: connectionDemoAsk.title,
  detail: connectionDemoAsk.detail,
  devices: [{ id: "d4", name: "Garage AP" }],
  evidence: { from: connectionDemoAsk.since },
  action: { kind: "navigate", path: "/network?focus=" + connectionDemoAsk.key, label: "Answer" },
  since: connectionDemoAsk.since,
  dismissible: true,
  ask: connectionDemoAsk,
};
let connectionDemoSnoozed = false;
// ?expert opens the demo with every Fine-tune section open.
let uiPrefs: {
  fine_tune_open: boolean;
  pins: string[];
  home_order: string[];
  home_hidden: string[];
  table_cols: Record<string, string[]>;
} = {
  fine_tune_open: typeof location !== "undefined" && location.search.includes("expert"),
  pins: [],
  home_order: [],
  home_hidden: [],
  table_cols: {},
};
if (demoStress) {
  for (let i = 0; i < 4; i++)
    attentionDemoItems.push({
      key: "firmware:stress" + i,
      severity: "note",
      source: "firmware",
      title: "Firmware update available for Basement workshop access point " + (i + 1),
      detail: "It runs 24.10.4; 24.10.5 is available on the same release branch.",
      devices: [{ id: "d5", name: "Basement workshop access point" }],
      evidence: { from: ago(1440), to: now() },
      action: { kind: "navigate", path: "/firmware", label: "Open firmware updates" },
      since: ago(1440),
      dismissible: true,
    });
}

// P18: one place shapes the demo profiles for every page. ?stress adds the 2 extra access points
// (30-character names) to clients, usage, map, topology and guest Wi-Fi; ?empty empties every list.
const demoHas = (k: string) => typeof location !== "undefined" && location.search.includes(k);
// ?long_job shows the progress view of a long action midway (docs/dev/ui.md, "Waits").
const demoLongJob = () => {
  const at = (secondsAgo: number) => new Date(Date.now() - secondsAgo * 1000).toISOString();
  const job = demoHas("long_job")
    ? {
        id: "demo",
        status: "running",
        started_at: at(140),
        devices: [
          { id: "1", name: "Office AP", state: "ok", started_at: at(140), finished_at: at(92) },
          {
            id: "2",
            name: "Living room AP",
            state: "running",
            step: "Installing and setting up usteer and nrsyncd",
            started_at: at(92),
          },
          { id: "3", name: "Router", state: "waiting" },
        ],
      }
    : null;
  return {
    now: at(0),
    job,
    usual: demoHas("long_job") ? { runs: 8, low_seconds: 40, high_seconds: 55 } : null,
  };
};
const firmwareSettings: T.FirmwareSettings = {
  build_server_enabled: !demoHas("fw-off"),
  build_server_url: "https://sysupgrade.openwrt.org",
  updated_at: null,
};
const stressNames = ["Basement workshop access point", "Top floor guest bedroom point"];
const stressClients = Array.from({ length: 8 }, (_, i) => {
  const dev = i % 2 ? "d6" : "d5";
  return {
    ...clients[0],
    id: "cs" + i,
    label: "Kitchen smart speaker with long name " + (i + 1),
    name: "Kitchen smart speaker with long name " + (i + 1),
    mac_hint: "…:" + String(i + 10) + ":ef",
    device_id: dev,
    estimated_device_id: dev,
    signal_dbm: -55 - i * 3,
    signals: [{ device_name: stressNames[i % 2], smoothed_dbm: -55 - i * 3, connected: true }],
  };
});
function applyApOnlyShape(p: string, d: any): any {
  if (p === "/api/network-state") {
    return {
      ...d,
      network_mode: "ap_only" as const,
      router_kind: "other" as const,
      devices: (d.devices ?? []).filter((x: T.Device) => x.role !== "router"),
    };
  }
  if (p === "/api/ipam") {
    return {
      ...d,
      network_mode: "ap_only" as const,
      routers: [],
      subnets: [
        {
          device_id: "d2",
          device_name: "Living room AP",
          interface: "lan",
          router_address: "192.168.1.1",
          cidr: "192.168.1.0/24",
        },
      ],
      addresses: (d.addresses ?? [])
        .filter((a: T.IpamAddress) => a.ip !== "192.168.1.1")
        .map((a: T.IpamAddress) => ({
          ...a,
          fixed_ip: false,
          in_pool: false,
          reservation_device_id: undefined,
          sources: a.sources.includes("managed_device") ? ["managed_device"] : ["neighbour"],
          seen_on: ["Living room AP"],
        })),
      conflicts: [],
      notes: ["Seen on the network from your access points (main router is not managed)."],
    };
  }
  if (p === "/api/ipam/queue") {
    return { items: [], count: 0 };
  }
  if (p === "/api/network/topology") {
    return {
      ...d,
      devices: (d.devices ?? []).filter((x: T.NetworkDevice) => x.role !== "router"),
      links: (d.links ?? []).filter((l: T.NetworkLink) => l.behind_device_id !== "d1"),
    };
  }
  if (p === "/api/network/links" && Array.isArray(d)) {
    return d.filter(
      (l: T.ConnectionLink) =>
        !(l.child_kind === "device" && l.child_id === "d1") &&
        !(l.parent_kind === "device" && l.parent_id === "d1"),
    );
  }
  if (p === "/api/floor-plan") {
    return {
      ...d,
      placements: (d.placements ?? []).filter((x: T.FloorPlacement) => x.device_id !== "d1"),
    };
  }
  if (p === "/api/usage" && d.interfaces) {
    return {
      ...d,
      interfaces: d.interfaces.filter((x: T.UsageInterface) => x.device_id !== "d1"),
    };
  }
  if (p === "/api/usage/devices") {
    return { ...d, available: false, devices: [] };
  }
  if (p === "/api/guest-wifi" && d.groups) {
    return {
      groups: d.groups.map((g: any) => ({
        ...g,
        devices: (g.devices ?? []).filter((x: any) => x.device_id !== "d1"),
        qr_device_id: "d2",
      })),
    };
  }
  if (p === "/api/attention") {
    return {
      ...d,
      items: (d.items ?? []).filter(
        (i: T.AttentionItem) => !(i.devices ?? []).every((dev) => dev.id === "d1"),
      ),
    };
  }
  return d;
}

function buildDemoMeshView(): T.MeshView {
  const ob6 = demoHas("ob6-link");
  const ob62g = demoHas("ob6-link=2g");
  const ob6TooFar = demoHas("ob6-link=toofar");
  const ob6Weak = demoHas("ob6-link=weak");
  const ob6Down = demoHas("ob6-link=down");
  const sigD3 = ob6TooFar ? -82 : ob6Weak ? -78 : ob62g ? -68 : -61;
  return {
    ready: !ob6TooFar,
    undoable_ids: demoHas("mesh-undo") ? ["d2", "d3"] : [],
    mesh_id: "om-mesh",
    shared_channel: ob62g ? "1" : "36",
    suggested_band: ob62g ? "2g" : "5g",
    blockers: ob6TooFar
      ? ["Signal between nodes is too weak (-82 dBm; need at least -75 dBm)."]
      : [],
    warnings: ob62g
      ? ["5 GHz signal is weak (-68 dBm); 2.4 GHz mesh backhaul is recommended for reliability."]
      : [],
    wpad: demoHas("wpad-basic")
      ? {
          ready: false,
          auto_swap: true,
          message: "One access point has the basic Wi-Fi software. Both must match.",
          target: "wpad-mesh-mbedtls",
          nodes: [
            {
              device_id: "d2",
              name: "Living room AP",
              state: "ok",
              detail: "wpad-mesh-mbedtls 2024",
              package: "wpad-mesh-mbedtls",
              clients: 3,
            },
            {
              device_id: "d3",
              name: "Upstairs AP",
              clients: 4,
              state: "basic_or_mini",
              detail: "wpad-basic-mbedtls 2024",
              package: "wpad-basic-mbedtls",
            },
          ],
        }
      : {
          ready: true,
          message: "All nodes run matching full wpad-mesh-mbedtls builds.",
          target: "wpad-mesh-mbedtls",
          nodes: [
            {
              device_id: "d2",
              name: "Living room AP",
              state: "ok",
              detail: "wpad-mesh-mbedtls 2024",
            },
            { device_id: "d3", name: "Upstairs AP", state: "ok", detail: "wpad-mesh-mbedtls 2024" },
          ],
        },
    nodes: [
      {
        device_id: "d2",
        name: "Living room AP",
        role: "ap",
        radio_5g: "radio1",
        radio_2g: "radio0",
        channel_5g: "36",
        mesh_fwding: true,
        stp: true,
        signal_dbm: -58,
        mesh_peers: demoHas("mesh-nopeer") ? 0 : 1,
        ...(demoHas("mesh-nopeer") || demoHas("mesh-linked")
          ? { mesh_section: "mesh_backhaul" }
          : {}),
        wpad_package: "wpad-mesh-mbedtls",
        wpad_variant: "full",
      },
      {
        device_id: "d3",
        name: "Upstairs AP",
        role: "ap",
        radio_5g: "radio1",
        radio_2g: "radio0",
        channel_5g: "44",
        mesh_fwding: true,
        stp: true,
        signal_dbm: sigD3,
        mesh_peers: ob6Down || demoHas("mesh-nopeer") ? 0 : 1,
        ...(demoHas("mesh-nopeer") || demoHas("mesh-linked")
          ? { mesh_section: "mesh_backhaul" }
          : {}),
        wpad_package: "wpad-mesh-mbedtls",
        wpad_variant: "full",
      },
      ...(demoHas("mesh-router")
        ? [
            {
              device_id: "d1",
              name: "Main router",
              role: "router",
              radio_5g: "radio1",
              radio_2g: "radio0",
              channel_5g: "36",
              mesh_fwding: true,
              stp: true,
              mesh_peers: 1,
              wpad_package: "wpad-mesh-mbedtls",
              wpad_variant: "full",
            },
          ]
        : []),
    ],
    ...(ob6
      ? {
          wifi_link_enabled: true,
          link_health: ob6Down
            ? {
                status: "down" as const,
                signal_dbm: -64,
                peers: 0,
                detail: "The link is not up; the wired configuration is still in place.",
              }
            : ob6Weak || ob6TooFar
              ? {
                  status: "weak" as const,
                  signal_dbm: ob6TooFar ? -82 : -78,
                  peers: 1,
                  detail:
                    "The link is up but the signal is weak; move the access point closer or add a cable.",
                }
              : {
                  status: "ok" as const,
                  signal_dbm: ob62g ? -68 : -61,
                  peers: 1,
                  detail: "The link is up and stable.",
                },
        }
      : {}),
  };
}

function shapeDemo(p: string, method: string, res: [number, unknown]): [number, unknown] {
  if (method !== "GET" || res[0] !== 200) return res;
  let d: any = res[1];
  const empty = demoHas("empty");
  const stress = demoHas("stress");
  const apOnly = demoHas("ap_only");
  if (empty) {
    if (Array.isArray(d) && p !== "/api/users") return [200, []];
    if (p === "/api/network-state") return [200, { ...d, devices: [], clients: [] }];
    if (p === "/api/usage" && d.interfaces) return [200, { ...d, enabled: false, interfaces: [] }];
    if (p === "/api/usage/devices") return [200, { ...d, devices: [], wan_bytes: 0 }];
    if (p === "/api/usage/clients") return [200, { ...d, clients: [] }];
    if (p === "/api/usage/flows") return [200, { ...d, total_connections: 0, devices: [] }];
    if (p === "/api/floor-plan") return [200, { rooms: [], placements: [], room_hints: [] }];
    if (p === "/api/home-assistant/api")
      return [200, { ...d, areas: [], anchors: [], zigbee_hints: [] }];
    if (p === "/api/guest-wifi") return [200, { groups: [] }];
    if (p === "/api/guest-wifi/shared/runs") return [200, []];
    if (p === "/api/wifi/roaming-check") return [200, { ...d, networks: [] }];
    if (p === "/api/wifi/usteer")
      return [200, { ...d, devices: [], history: [], suggestion: undefined }];
    if (p === "/api/wifi/channel-congestion") return [200, { devices: [] }];
    if (p === "/api/network/topology") return [200, { ...d, devices: [], links: [] }];
    if (p === "/api/ipam") return [200, { ...d, subnets: [], addresses: [] }];
    if (p === "/api/wifi-client-events") return [200, Array.isArray(d) ? [] : { ...d, events: [] }];
    if (/^\/api\/devices\/[^/]+\/guest-wifi$/.test(p))
      return [200, { networks: [], snapshot_captured_at: null }];
    return res;
  }
  if (apOnly) d = applyApOnlyShape(p, d);
  if (p === "/api/network-state" && demoHas("ob6-link") && Array.isArray(d?.links)) {
    d = {
      ...d,
      links: d.links.filter((l: T.ConnectionLink) => l.child_id !== "d3"),
    };
  }
  if (!stress) return [200, d];
  if (p === "/api/wifi/usteer") {
    const extra: T.UsteerDeviceSetup[] = [
      {
        device_id: "d5",
        device_name: stressNames[0],
        status: "ok",
        usteer_installed: true,
        usteer_running: true,
        nrsyncd_installed: true,
        nrsyncd_running: true,
        config_applied: true,
        detail: "usteer and 802.11k neighbour sync (nrsyncd) are installed and running.",
        checked_at: ago(5),
      },
      {
        device_id: "d6",
        device_name: stressNames[1],
        status: "failed",
        usteer_installed: false,
        usteer_running: false,
        nrsyncd_installed: false,
        nrsyncd_running: false,
        config_applied: false,
        detail: "Timed out reaching access point over SSH.",
        checked_at: ago(2),
      },
    ];
    return [200, { ...d, devices: [...(d.devices ?? []), ...extra] }];
  }
  if (p === "/api/wifi-clients") return [200, [...d, ...stressClients]];
  if (p === "/api/network-state") return [200, { ...d, clients: [...d.clients, ...stressClients] }];
  if (p === "/api/usage" && d.interfaces) {
    const ap = d.interfaces.find((x: any) => x.device_id === "d2" && x.kind === "port");
    return [
      200,
      {
        ...d,
        interfaces: [
          ...d.interfaces,
          ...stressNames.flatMap((n, i) =>
            ap
              ? [
                  {
                    ...ap,
                    device_id: "d" + (5 + i),
                    device_name: n,
                    // Distinct labels and port counts so the stress pair is a real pair, not
                    // two identical cards saying the same sentences twice.
                    label: "Workshop bench desktop computer " + (i + 1),
                    port_count: 4 + i,
                    clients: [
                      {
                        name: "Kitchen smart speaker with long name " + (i + 1),
                        mac_hint: "…:1" + i,
                        ip: "192.168.1." + (60 + i),
                      },
                    ],
                  },
                ]
              : [],
          ),
        ],
      },
    ];
  }
  if (p === "/api/usage/devices")
    return [
      200,
      {
        ...d,
        devices: [
          ...d.devices,
          ...stressClients.map((c, i) => ({
            id: c.id,
            name: c.name,
            mac_hint: c.mac_hint,
            ip: "192.168.1." + (60 + i),
            wifi: true,
            up_bytes: (20 - i) * 1e6,
            down_bytes: (300 - i * 20) * 1e6,
          })),
        ],
      },
    ];
  if (p === "/api/usage/clients")
    return [
      200,
      {
        ...d,
        clients: [
          ...d.clients,
          ...stressClients.map((c, i) => ({
            id: c.id,
            name: c.name,
            mac_hint: c.mac_hint,
            up_bytes: (20 - i) * 1e6,
            down_bytes: (300 - i * 20) * 1e6,
          })),
        ],
      },
    ];
  if (p === "/api/usage/flows" && d.available) {
    const noAcct = !d.accounting;
    const extra: T.UsageFlowDevice[] = stressClients.slice(0, 2).map((c, i) => ({
      name: c.name,
      ip: "192.168.1." + (60 + i),
      connections: 6 - i,
      up_bytes: noAcct ? 0 : (18 - i * 4) * 100_000,
      down_bytes: noAcct ? 0 : (142 - i * 30) * 100_000,
      top: [
        {
          dst: i === 0 ? "2606:4700:4700::1111" : "198.51.100.88",
          port: 443,
          proto: "tcp",
          service: "HTTPS",
          up_bytes: noAcct ? 0 : 900_000,
          down_bytes: noAcct ? 0 : 11_000_000,
          offloaded: false,
        },
      ],
    }));
    return [
      200,
      {
        ...d,
        total_connections: (d.total_connections ?? 0) + 11,
        devices: [...(d.devices ?? []), ...extra],
      },
    ];
  }
  if (p === "/api/wifi/roaming-check" && d.networks?.length) {
    const n0 = d.networks[0];
    const more = ["d5", "d6"].map((id, i) => ({
      ...n0.members[0],
      device_id: id,
      device_name: stressNames[i],
      channel: i ? "149" : "40",
      // Vary the roaming state so the stress view does not repeat one status sentence.
      fast_roaming: i === 0,
    }));
    return [
      200,
      {
        ...d,
        networks: [
          { ...n0, members: [...n0.members, ...more] },
          { ...n0, ssid: "Extended family and friends network", issues: [], members: more },
          ...d.networks.slice(1),
        ],
      },
    ];
  }
  if (p === "/api/floor-plan")
    // d5 is placed, d6 stays unplaced so the "not placed" list is exercised.
    return [
      200,
      {
        ...d,
        placements: [
          ...d.placements,
          { device_id: "d5", x: 8, y: 2, floor: d.floors?.[0]?.id ?? "" },
        ],
        room_hints: [
          ...(d.room_hints ?? []),
          {
            room_id: "r3",
            occupied: true,
            sensor_count: 2,
            active_sensors: ["Master bedroom ceiling Zigbee occupancy", "Bedside motion sensor"],
            last_changed: ago(1),
          },
        ],
      },
    ];
  if (p === "/api/floor-plan/reach") {
    const band = (d as T.ReachView).band,
      rays = (r: number) => Array.from({ length: 72 }, () => r),
      extra: T.ReachAP = {
        device_id: "d5",
        p0_used: band === "5" ? -40 : -35,
        adjusted_by: 0,
        rays: { strong: rays(5), usable: rays(9), weak: rays(13) },
      };
    return [200, { ...(d as T.ReachView), aps: [...(d as T.ReachView).aps, extra] }];
  }
  if (p === "/api/guest-wifi") {
    const extra = ["d5", "d6"].map((id, i) => ({
      device_id: id,
      device_name: stressNames[i],
      section: "guest",
      qr_supported: true,
      snapshot_captured_at: now(),
    }));
    const g0 = d.groups[0];
    return [
      200,
      {
        groups: [
          { ...g0, devices: [...g0.devices, ...extra] },
          {
            ...g0,
            key: "Guests of the whole extended family|guest2|psk2",
            ssid: "Guests of the whole extended family",
            network: "guest2",
            devices: extra,
          },
        ],
      },
    ];
  }
  if (p === "/api/network/topology") {
    const base = d.devices.find((x: any) => x.device_id === "d2");
    return [
      200,
      {
        ...d,
        devices: [
          ...d.devices,
          ...["d5", "d6"].map((id, i) => ({
            ...base,
            device_id: id,
            device_name: stressNames[i],
            address: "192.168.1." + (5 + i),
            // Distinct uplinks, so the two stress devices do not repeat one sentence twice.
            uplink_kind: i === 0 ? "switch" : "auto",
            uplink_name: i === 0 ? "Hall switch" : "",
            uplink_port: i === 0 ? "port 4" : "",
          })),
        ],
        links: [
          ...d.links,
          ...["d5", "d6"].map((id, i) => ({
            device_id: id,
            device_name: stressNames[i],
            behind_device_id: "d1",
            behind_device_name: "Main router",
            port: "lan" + (i + 2),
            kind: "wired",
          })),
        ],
      },
    ];
  }
  return res;
}
let demoRadiusOn = false;

function route(path: string, method: string, body: any): [number, unknown] | null {
  const res = routeBase(path, method, body);
  if (res && method === "GET" && path.split("?")[0] === "/api/network-state" && res[0] === 200) {
    // N3: the snapshot carries the 24 h usage the pages used to fetch themselves, shaped the same
    // way (empty and stress modes) as the stand-alone usage answer.
    const u = routeBase("/api/usage?hours=24", "GET", undefined);
    const shaped = u ? shapeDemo("/api/usage", "GET", u) : null;
    return shapeDemo("/api/network-state", method, [
      200,
      { ...(res[1] as object), usage: shaped ? shaped[1] : null },
    ]);
  }
  return res ? shapeDemo(path.split("?")[0], method, res) : res;
}

// A demo stand-in for GET /api/floor-plan/reach (UX10c, M5): mirrors cmd/openmanage/reach.go
// over the active floor's walls and doors so a doorway in a brick wall visibly leaks signal.
function demoReach(path: string): T.ReachView {
  const q = new URLSearchParams(path.split("?")[1] ?? ""),
    band: "5" | "2.4" = q.get("band") === "2.4" ? "2.4" : "5",
    first = floor.floors?.[0]?.id ?? "",
    shown = q.get("floor") ?? first,
    rooms = floor.rooms.filter((r) => (r.floor || first) === shown),
    wifiOn = (id: string) => !devices.find((d) => d.id === id)?.wifi_absent,
    onFloor = floor.placements.filter((p) => (p.floor || first) === shown && wifiOn(p.device_id)),
    roomFloor = new Map(floor.rooms.map((r) => [r.id, r.floor || first])),
    doors = (floor.doors ?? []).filter(
      (d) => (d.floor || roomFloor.get(d.room) || first) === shown,
    );
  const p0 = band === "5" ? -40 : -35;
  const nLoss = 2.2;
  const floors = { strong: -65, usable: -75, weak: -82 };
  const wallDb: Record<string, number> =
    band === "5"
      ? {
          open: 0,
          glass: 3,
          drywall: 5,
          wood: 6,
          brick: 10,
          concrete: 16,
          coated_glass: 18,
          metal: 30,
        }
      : {
          open: 0,
          glass: 2,
          drywall: 3,
          wood: 4,
          brick: 6,
          concrete: 10,
          coated_glass: 10,
          metal: 20,
        };
  // Shut-door loss by material; an open door is a doorway. Old plans carry only kind.
  const doorDb: Record<string, number> =
    band === "5"
      ? { none: 0, wood: 4, solid_wood: 7, glass: 3, metal: 18 }
      : { none: 0, wood: 3, solid_wood: 5, glass: 2, metal: 12 };
  const doorLoss = (d: T.FloorDoor) => {
    const material =
      d.material ?? (d.kind === "doorway" ? "none" : d.kind === "glass" ? "glass" : "wood");
    const state = d.material ? (d.state ?? "closed") : d.kind === "doorway" ? "open" : "closed";
    const o = floor.loss_overrides?.["door:" + material];
    return state === "open" ? 0 : o ? (band === "5" ? o.l5 : o.l24) : (doorDb[material] ?? 3);
  };
  const wallLoss = (m: string) => {
    const o = floor.loss_overrides?.[m];
    return o ? (band === "5" ? o.l5 : o.l24) : (wallDb[m] ?? 5);
  };
  const eps = 0.01;
  type Seg = { x1: number; y1: number; x2: number; y2: number; loss: number };
  const segs: Seg[] = [];
  const dSegs = doors
    .map((d) => {
      const r = rooms.find((x) => x.id === d.room);
      if (!r) return null;
      const horiz = d.side === "n" || d.side === "s";
      const coord =
        d.side === "n" ? r.y : d.side === "s" ? r.y + r.h : d.side === "w" ? r.x : r.x + r.w;
      const lo = (horiz ? r.x : r.y) + d.at;
      return { horiz, coord, lo, hi: lo + d.width, loss: doorLoss(d) };
    })
    .filter((x): x is NonNullable<typeof x> => x !== null);
  const sub = (list: [number, number][], lo: number, hi: number): [number, number][] =>
    list.flatMap(([a, b]) =>
      hi <= a + eps || lo >= b - eps
        ? [[a, b]]
        : [
            ...(lo - a > eps ? ([[a, lo]] as [number, number][]) : []),
            ...(b - hi > eps ? ([[hi, b]] as [number, number][]) : []),
          ],
    );
  const emit = (horiz: boolean, coord: number, lo: number, hi: number, loss: number) => {
    let rem: [number, number][] = [[lo, hi]];
    for (const d of dSegs) {
      if (d.horiz !== horiz || Math.abs(d.coord - coord) > eps) continue;
      const a = Math.max(lo, d.lo),
        b = Math.min(hi, d.hi);
      if (b - a <= eps) continue;
      rem = sub(rem, a, b);
      segs.push(
        horiz
          ? { x1: a, y1: coord, x2: b, y2: coord, loss: d.loss }
          : { x1: coord, y1: a, x2: coord, y2: b, loss: d.loss },
      );
    }
    for (const [a, b] of rem)
      segs.push(
        horiz
          ? { x1: a, y1: coord, x2: b, y2: coord, loss }
          : { x1: coord, y1: a, x2: coord, y2: b, loss },
      );
  };
  const rem = rooms.map((r) => ({
    n: [[r.x, r.x + r.w]] as [number, number][],
    e: [[r.y, r.y + r.h]] as [number, number][],
    s: [[r.x, r.x + r.w]] as [number, number][],
    w: [[r.y, r.y + r.h]] as [number, number][],
  }));
  const ov = (a1: number, a2: number, b1: number, b2: number): [number, number] | null => {
    const lo = Math.max(a1, b1),
      hi = Math.min(a2, b2);
    return hi - lo > eps ? [lo, hi] : null;
  };
  for (let i = 0; i < rooms.length; i++)
    for (let j = i + 1; j < rooms.length; j++) {
      const a = rooms[i],
        b = rooms[j];
      let m: {
        sA: "n" | "e" | "s" | "w";
        sB: "n" | "e" | "s" | "w";
        horiz: boolean;
        coord: number;
        span: [number, number];
      } | null = null;
      if (Math.abs(a.x + a.w - b.x) <= eps) {
        const s = ov(a.y, a.y + a.h, b.y, b.y + b.h);
        if (s) m = { sA: "e", sB: "w", horiz: false, coord: a.x + a.w, span: s };
      } else if (Math.abs(b.x + b.w - a.x) <= eps) {
        const s = ov(a.y, a.y + a.h, b.y, b.y + b.h);
        if (s) m = { sA: "w", sB: "e", horiz: false, coord: a.x, span: s };
      } else if (Math.abs(a.y + a.h - b.y) <= eps) {
        const s = ov(a.x, a.x + a.w, b.x, b.x + b.w);
        if (s) m = { sA: "s", sB: "n", horiz: true, coord: a.y + a.h, span: s };
      } else if (Math.abs(b.y + b.h - a.y) <= eps) {
        const s = ov(a.x, a.x + a.w, b.x, b.x + b.w);
        if (s) m = { sA: "n", sB: "s", horiz: true, coord: a.y, span: s };
      }
      if (!m) continue;
      rem[i][m.sA] = sub(rem[i][m.sA], m.span[0], m.span[1]);
      rem[j][m.sB] = sub(rem[j][m.sB], m.span[0], m.span[1]);
      if (a.group && b.group && a.group === b.group) continue;
      const loss = Math.max(
        wallLoss(a.walls?.[m.sA] ?? "drywall"),
        wallLoss(b.walls?.[m.sB] ?? "drywall"),
      );
      emit(m.horiz, m.coord, m.span[0], m.span[1], loss);
    }
  rooms.forEach((r, i) => {
    for (const s of ["n", "e", "s", "w"] as const) {
      const horiz = s === "n" || s === "s";
      const coord = s === "n" ? r.y : s === "s" ? r.y + r.h : s === "w" ? r.x : r.x + r.w;
      const loss = wallLoss(r.walls?.[s] ?? "drywall");
      for (const [lo, hi] of rem[i][s]) emit(horiz, coord, lo, hi, loss);
    }
  });
  for (const w of (floor.walls ?? []).filter((x) => (x.floor || first) === shown)) {
    const loss = wallLoss(w.material);
    if (Math.abs(w.y1 - w.y2) <= eps) {
      emit(true, (w.y1 + w.y2) / 2, Math.min(w.x1, w.x2), Math.max(w.x1, w.x2), loss);
    } else if (Math.abs(w.x1 - w.x2) <= eps) {
      emit(false, (w.x1 + w.x2) / 2, Math.min(w.y1, w.y2), Math.max(w.y1, w.y2), loss);
    } else {
      segs.push({ x1: w.x1, y1: w.y1, x2: w.x2, y2: w.y2, loss });
    }
  }
  const cap = Math.min(
    40,
    Math.max(
      1,
      ...rooms.map((r) => Math.max(r.x + r.w, r.y + r.h)),
      ...onFloor.map((p) => Math.max(p.x, p.y)),
    ),
  );
  const rayDist = (ax: number, ay: number, angle: number, targetFloor: number, p0Off = 0) => {
    const dx = Math.cos(angle),
      dy = Math.sin(angle);
    const hits: { d: number; loss: number; sx: number; sy: number }[] = [];
    for (const s of segs) {
      const sx = s.x2 - s.x1,
        sy = s.y2 - s.y1,
        qx = s.x1 - ax,
        qy = s.y1 - ay;
      const den = dx * sy - dy * sx;
      if (Math.abs(den) < 1e-12) continue;
      const t = (qx * sy - qy * sx) / den,
        u = (qx * dy - qy * dx) / den;
      if (t > 0 && t < cap && u >= -1e-9 && u <= 1 + 1e-9)
        hits.push({ d: t, loss: s.loss, sx, sy });
    }
    hits.sort((a, b) => a.d - b.d);
    const merged: typeof hits = [];
    for (const h of hits) {
      const m = merged.find(
        (x) => Math.abs(x.d - h.d) < 1e-6 && Math.abs(x.sx * h.sy - x.sy * h.sx) < 1e-9,
      );
      if (m) m.loss = Math.max(m.loss, h.loss);
      else merged.push({ ...h });
    }
    let loss = 0,
      prev = 0;
    const root = (d0: number, d1: number) => {
      const lo = Math.max(0.5, d0);
      if (d1 <= lo) return null;
      const d = Math.pow(10, (p0 + p0Off - loss - targetFloor) / (10 * nLoss));
      return d < d1 ? Math.max(lo, d) : null;
    };
    for (const h of merged) {
      const r = root(prev, h.d);
      if (r !== null) return r;
      loss += h.loss;
      prev = h.d;
    }
    return root(prev, cap) ?? cap;
  };
  const raysFor = (x: number, y: number, target: number, off = 0) =>
    Array.from(
      { length: 72 },
      (_, k) => Math.round(rayDist(x, y, (Math.PI * 2 * k) / 72, target, off) * 100) / 100,
    );
  // WD6: access points on the floor above or below, weaker by the slab between.
  const ids = (floor.floors ?? []).map((f) => f.id);
  const here = ids.indexOf(shown);
  const slab = (f: string) => (floor.floors ?? []).find((x) => x.id === f)?.slab ?? "concrete";
  const slabDb = (s: string) => (s === "wood" ? (band === "5" ? 9 : 6) : band === "5" ? 20 : 15);
  const others =
    q.get("cross_floor") === "1" && here >= 0
      ? [here - 1, here + 1]
          .filter((j) => j >= 0 && j < ids.length)
          .flatMap((j) =>
            floor.placements
              .filter((p) => (p.floor || first) === ids[j] && wifiOn(p.device_id))
              .map((p) => ({ p, j, off: -slabDb(slab(ids[Math.min(j, here)])) })),
          )
      : [];
  return {
    band,
    floors,
    note: "Estimate, not a measurement",
    aps: onFloor
      .map((p) => ({
        device_id: p.device_id,
        p0_used: p0,
        adjusted_by: p.device_id === "d2" ? 3 : 0,
        rays: {
          strong: raysFor(p.x, p.y, floors.strong),
          usable: raysFor(p.x, p.y, floors.usable),
          weak: raysFor(p.x, p.y, floors.weak),
        },
        x: p.x,
        y: p.y,
      }))
      .concat(
        others.map(({ p, j, off }) => ({
          device_id: p.device_id,
          p0_used: p0 + off,
          adjusted_by: 0,
          rays: {
            strong: raysFor(p.x, p.y, floors.strong, off),
            usable: raysFor(p.x, p.y, floors.usable, off),
            weak: raysFor(p.x, p.y, floors.weak, off),
          },
          x: p.x,
          y: p.y,
          other_floor: true,
          floor: ids[j],
        })),
      ),
    fit: { level: "typical", points: 0, rmse_db: 0, p0, n: nLoss, k: 1 },
  };
}

function routeBase(path: string, method: string, body: any): [number, unknown] | null {
  const p = path.split("?")[0];
  // /?setup in demo mode previews first-run setup (N1a).
  const demoSetup =
    typeof location !== "undefined" && new URLSearchParams(location.search).has("setup");
  if (p === "/api/setup/status") return [200, { needs_setup: demoSetup }];
  if (p === "/api/setup")
    return body?.code === "demo-code"
      ? [200, { ok: true, recovery_key: "Zm9yLWRlbW8tb25seS1ub3QtYS1yZWFsLWtleS0xMjM=" }]
      : [403, { error: "that setup code is not right" }];
  if (p === "/api/auth/me" && demoSetup) return [401, { error: "authentication required" }];
  if (p === "/api/auth/me")
    return [200, { user: { username: "demo", role: "admin" }, actions: ["*"] }];
  if (p === "/api/auth/login")
    return [200, { user: { username: "demo", role: "admin" }, actions: ["*"] }];
  if (p.startsWith("/api/auth/") && !p.startsWith("/api/auth/totp")) return [200, { ok: true }];
  if (p === "/api/devices") {
    if (method === "POST") {
      const d = mk(
        "d" + (devices.length + 5),
        body?.name || "New device",
        body?.address || "192.168.1.9",
        "Demo device",
        "OpenWrt 24.10.4",
        "unknown",
        body?.role || "access_point",
      );
      devices = [d, ...devices];
      return [201, d];
    }
    // /?empty in demo mode previews the first-run Home (UX13, OB0b).
    if (typeof location !== "undefined" && location.search.includes("empty")) return [200, []];
    const withTemps = devices.map(withDemoTemp);
    if (demoHas("ap_only")) return [200, withTemps.filter((d) => d.role !== "router")];
    return [200, withTemps];
  }
  if (/^\/api\/devices\/[^/]+\/feed-packages\/install$/.test(p) && method === "POST")
    return [200, { installed: ["htop"] }];
  if (p === "/api/router/check" && method === "POST") {
    const address = String(body?.address ?? "").trim() || "192.168.1.1";
    const openwrt = address.endsWith(".10");
    return [
      200,
      {
        kind: openwrt ? "openwrt" : "other",
        label: openwrt ? "OpenWrt LuCI" : "ISP gateway (not OpenWrt)",
        address,
        checked_at: now(),
        luci: openwrt,
        dropbear: false,
      } satisfies T.RouterFingerprint,
    ];
  }
  let m = p.match(/^\/api\/devices\/([^/]+)$/);
  if (m && method === "DELETE") {
    devices = devices.filter((d) => d.id !== m![1]);
    return [200, { ok: true }];
  }
  if (m && method === "PATCH") {
    const d = devices.find((x) => x.id === m![1]);
    if (!d) return [404, { error: "Not found" }];
    Object.assign(d, body ?? {});
    return [200, d];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/settings$/);
  if (m && method === "GET") return [200, tagDemoSettings(getDemoDeviceSettings(m[1]))];
  m = p.match(/^\/api\/devices\/([^/]+)\/watchcat$/);
  if (m && method === "GET") {
    const id = m[1];
    const dev = devices.find((d) => d.id === id);
    return [
      200,
      {
        device_id: id,
        device_name: dev?.name ?? "Router",
        role: dev?.role ?? "router",
        installed: true,
        has_wan: (dev?.role ?? "router") === "router",
        default_ping_host: "1.1.1.1",
        enabled: false,
        ping_host: "1.1.1.1",
        period_minutes: 30,
        ping_period_minutes: 1,
        force_delay_seconds: 60,
        restarts_24h: 0,
        tripped: false,
      } satisfies T.WatchcatStatus,
    ];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/watchcat\/preview$/);
  if (m && method === "POST")
    return [
      200,
      {
        ops: [
          {
            kind: "add_section",
            config: "watchcat",
            section: "om_watchcat",
            type: "watchcat",
          },
        ],
        undo_ops: [{ kind: "delete_section", config: "watchcat", section: "om_watchcat" }],
        changes: [
          { path: "watchcat.om_watchcat", kind: "added", new: "watchcat" },
          { path: "watchcat.om_watchcat.mode", kind: "added", new: "ping_reboot" },
        ],
        guards: {},
        summary: "Restart if 1.1.1.1 does not answer for 30 minutes (check every 1 min).",
      } satisfies T.WatchcatPlan,
    ];
  m = p.match(/^\/api\/devices\/([^/]+)\/access(\/refresh)?$/);
  if (m && (method === "GET" || method === "POST"))
    return [
      200,
      {
        keys: [
          {
            fingerprint: "SHA256:DemoOpenManageKeyFingerprint0123456789abcd",
            type: "ssh-ed25519",
            comment: "openmanage",
            openmanage: true,
          },
          {
            fingerprint: "SHA256:DemoLaptopKeyFingerprint0123456789abcdefgh",
            type: "ssh-ed25519",
            comment: "laptop@home",
            openmanage: false,
          },
        ],
        unreadable: 0,
        password_set: true,
        known: true,
      } satisfies T.DeviceAccess,
    ];
  if (/^\/api\/devices\/[^/]+\/(ssh-keys|ssh-keys\/remove)$/.test(p) && method === "POST")
    return [
      200,
      { keys: [], unreadable: 0, password_set: true, known: true } satisfies T.DeviceAccess,
    ];
  if (/^\/api\/devices\/[^/]+\/device-password$/.test(p) && method === "POST")
    return [
      200,
      { password_set: true, password: "Demo-Pass-4829-Xk" } satisfies T.DevicePasswordResult,
    ];
  m = p.match(/^\/api\/devices\/([^/]+)\/igmp-snooping$/);
  if (m && method === "GET") {
    const id = m[1];
    const dev = devices.find((d) => d.id === id);
    return [
      200,
      {
        device_id: id,
        device_name: dev?.name ?? "Router",
        role: dev?.role ?? "router",
        bridges: [
          {
            section: "br_lan_dev",
            name: "br-lan",
            igmp_snooping: false,
            multicast_querier: false,
            is_management: true,
          },
        ],
        has_querier: false,
        mdns_clients: [],
        recommended: false,
        prefer_m2u_note:
          "If only Wi-Fi air congestion is the issue, turn on Wi-Fi multicast-to-unicast first.",
        known_issues: [
          "One device per network must act as IGMP querier.",
          "mDNS/AirPlay/Chromecast devices may stop discovering without joins or override.",
        ],
      } satisfies T.IGMPSnoopingStatus,
    ];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/igmp-snooping\/preview$/);
  if (m && method === "POST")
    return [
      200,
      {
        section: "br_lan_dev",
        bridge_name: "br-lan",
        enabled: true,
        multicast_querier: true,
        ops: [
          {
            kind: "set_option",
            config: "network",
            section: "br_lan_dev",
            option: "igmp_snooping",
            value: "1",
          },
        ],
        undo_ops: [
          {
            kind: "delete_option",
            config: "network",
            section: "br_lan_dev",
            option: "igmp_snooping",
          },
        ],
        changes: [
          { path: "network.br_lan_dev.igmp_snooping", kind: "added", new: "1" },
          { path: "network.br_lan_dev.multicast_querier", kind: "added", new: "1" },
        ],
        guards: {},
        summary: "Enable IGMP snooping on bridge br-lan (querier=true).",
      } satisfies T.IGMPSnoopingPlan,
    ];
  m = p.match(/^\/api\/devices\/([^/]+)\/https-cert$/);
  if (m && method === "GET") {
    const id = m[1];
    const dev = devices.find((d) => d.id === id);
    return [
      200,
      {
        device_id: id,
        device_name: dev?.name ?? "Router",
        address: dev?.address ?? "192.168.1.1",
        hostname: "openwrt",
        acme_installed: true,
        acme_enabled: false,
        redirect_https: false,
        https_verified: false,
        cert_path: "/etc/uhttpd.crt",
        key_path: "/etc/uhttpd.key",
        source: "self_signed",
        expiring_soon: false,
        expired: false,
        redirect_block_msg:
          "Verify HTTPS access first (install a trusted certificate or test port 443) before enabling HTTPS only.",
      } satisfies T.HTTPSCertStatus,
    ];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/https-cert\/preview$/);
  if (m && method === "POST")
    return [
      200,
      {
        subject: "router.example.com",
        issuer: "Let's Encrypt",
        not_before: ago(60),
        not_after: new Date(Date.now() + 90 * 86400 * 1000).toISOString(),
        fingerprint: "a1b2c3d4",
        cert_path: "/etc/uhttpd.crt",
        key_path: "/etc/uhttpd.key",
        summary: "Install trusted certificate for router.example.com with pinned backup.",
      } satisfies T.HTTPSCertPreview,
    ];
  m = p.match(/^\/api\/devices\/([^/]+)\/ap-speed$/);
  if (m && method === "GET") return [200, demoApSpeedState(m[1]!)];
  m = p.match(/^\/api\/devices\/([^/]+)\/ap-speed\/install$/);
  if (m && method === "POST") {
    demoApSpeedInstalled.add(m[1]!);
    return [200, { installed: true, version: "iperf 3.17" }];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/ap-speed\/run$/);
  if (m && method === "POST") {
    const peer = String((body as { peer_id?: string } | undefined)?.peer_id ?? "");
    const need = [m[1]!, peer].filter((id) => !demoApSpeedInstalled.has(id));
    if (need.length)
      return [409, { error: "iperf3 is not installed on every device yet", needs_install: need }];
    const wired = peer === "d1" || m[1] === "d1";
    const res: T.ApSpeedResult = {
      peer_id: peer,
      peer_name: peer === "d1" ? "Main router" : peer === "d2" ? "Living room AP" : "Upstairs AP",
      link: wired ? "wired" : "wifi",
      down_mbps: wired ? 941 : 312.4,
      up_mbps: wired ? 936 : 287.9,
      retransmits: wired ? 2 : 41,
      verdict: wired ? "great" : "good",
      tested_at: new Date().toISOString(),
    };
    demoApSpeedResults.set(peer, res);
    return [200, res];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/sqm\/tuner$/);
  if (m) {
    if (!demoHas("ob5-tuner")) return [404, { error: "Not found" }];
    if (method === "GET") return [200, demoSqmTunerResponse()];
    if (method === "PUT") {
      const mode = body?.mode;
      const scheduled = Boolean(body?.scheduled_tests);
      const ack = Boolean(body?.acknowledge_disconnect);
      if (mode !== "ask" && mode !== "auto") {
        return [400, { error: "mode must be ask or auto" }];
      }
      if (mode === "auto" && !ack) {
        return [
          400,
          {
            error:
              "tick the confirmation: Auto changes the SQM rate on its own and the internet pauses for a few seconds",
          },
        ];
      }
      demoSqmTunerState = {
        ...demoSqmTunerState,
        mode,
        scheduled_tests: scheduled,
        updated_at: now(),
      };
      return [200, { mode, scheduled_tests: scheduled }];
    }
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/sqm\/night$/);
  if (m) {
    if (!demoHas("ob5-tuner")) return [404, { error: "Not found" }];
    if (method === "GET") return [200, demoSqmNightState()];
    if (method === "PUT") {
      if (demoSqmTunerState.mode !== "auto" && body?.night_tune) {
        return [409, { error: "turn Auto on first: the night run changes the rate on its own" }];
      }
      if (body?.night_tune && !demoSqmNight.night_tune && !body?.acknowledge_disconnect) {
        return [400, { error: "tick the confirmation: each night run pauses SQM" }];
      }
      demoSqmNight = {
        ...demoSqmNight,
        night_tune: Boolean(body?.night_tune),
        night_hour: Number(body?.night_hour ?? 3),
        night_tz: String(body?.night_tz ?? "UTC"),
        night_hour_auto: body?.night_hour_auto ?? demoSqmNight.night_hour_auto,
        busy_limit_kbps: Number(body?.busy_limit_kbps ?? demoSqmNight.busy_limit_kbps),
        plan_down_kbps: Number(body?.plan_down_kbps ?? demoSqmNight.plan_down_kbps),
        plan_up_kbps: Number(body?.plan_up_kbps ?? demoSqmNight.plan_up_kbps),
      };
      return [
        200,
        {
          night_tune: demoSqmNight.night_tune,
          night_hour: demoSqmNight.night_hour,
          night_tz: demoSqmNight.night_tz,
          night_hour_auto: demoSqmNight.night_hour_auto,
          busy_limit_kbps: demoSqmNight.busy_limit_kbps,
          plan_down_kbps: demoSqmNight.plan_down_kbps,
          plan_up_kbps: demoSqmNight.plan_up_kbps,
        },
      ];
    }
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/sqm\/night\/run$/);
  if (m && method === "POST") {
    if (!demoHas("ob5-tuner")) return [404, { error: "Not found" }];
    if (!body?.acknowledge_disconnect) {
      return [400, { error: "tick the confirmation: the test pauses smart queue" }];
    }
    demoSqmNight.running = true;
    demoSqmNight.pollsLeft = 2;
    return [202, { run_id: demoSqmNight.nextId, running: true }];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/sqm\/night\/apply$/);
  if (m && method === "POST") {
    if (!demoHas("ob5-tuner")) return [404, { error: "Not found" }];
    const run = demoSqmNight.runs.find((r) => r.id === Number(body?.run_id));
    if (!run || run.status !== "suggested") {
      return [409, { error: "that suggestion is no longer current: run the test again" }];
    }
    demoSqmTunerState = {
      ...demoSqmTunerState,
      currentDownKbps: run.chosen_down_kbps,
      currentUpKbps: run.chosen_up_kbps,
      updated_at: now(),
    };
    demoSqmNight.runs = demoSqmNight.runs.map((r) =>
      r.id === run.id ? { ...r, status: "applied" as const } : r,
    );
    demoSettingsCache.delete(m[1]);
    return [
      200,
      {
        status: "applied",
        detail: "Applied (demo).",
        down_kbps: run.chosen_down_kbps,
        up_kbps: run.chosen_up_kbps,
      },
    ];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/sqm\/tuner\/run$/);
  if (m && method === "POST") {
    if (!demoHas("ob5-tuner")) return [404, { error: "Not found" }];
    const cur = demoSqmTunerResponse();
    if (cur.settings.mode !== "auto" || !cur.suggestion.action) {
      return [200, { mode: cur.settings.mode, suggestion: cur.suggestion, applied: false }];
    }
    const nextDown = cur.suggestion.recommended_kbps;
    const nextUp = Math.max(
      1,
      Math.round((demoSqmTunerState.currentUpKbps * nextDown) / demoSqmTunerState.currentDownKbps),
    );
    demoSqmTunerState = {
      ...demoSqmTunerState,
      currentDownKbps: nextDown,
      currentUpKbps: nextUp,
    };
    demoSettingsCache.delete(m[1]);
    return [
      200,
      {
        mode: cur.settings.mode,
        suggestion: cur.suggestion,
        applied: true,
        status: "applied",
        detail: "Applied via settings batch (demo).",
      },
    ];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/sqm\/tuner\/apply$/);
  if (m && method === "POST") {
    if (!demoHas("ob5-tuner")) return [404, { error: "Not found" }];
    const down = Number(body?.download_kbps ?? 0);
    if (!Number.isFinite(down) || down <= 0) {
      return [400, { error: "a positive download rate is required" }];
    }
    if (!body?.acknowledge_disconnect) {
      return [
        400,
        {
          error:
            "tick the confirmation: applying SQM restarts the shaper and the internet pauses for a few seconds",
        },
      ];
    }
    const cur = demoSqmTunerResponse();
    const clamped = Math.min(cur.suggestion.max_kbps, Math.max(cur.suggestion.min_kbps, down));
    const nextUp = Math.max(
      1,
      Math.round((demoSqmTunerState.currentUpKbps * clamped) / demoSqmTunerState.currentDownKbps),
    );
    demoSqmTunerState = {
      ...demoSqmTunerState,
      currentDownKbps: clamped,
      currentUpKbps: nextUp,
    };
    demoSettingsCache.delete(m[1]);
    return [
      200,
      {
        status: "applied",
        detail: "Verified over a fresh SSH connection and confirmed (demo).",
      },
    ];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/offload$/);
  if (m && method === "GET") return [200, demoOffloadFor(m[1])];
  if (m && method === "POST") {
    if (demoHas("ap_only")) {
      return [
        409,
        {
          error:
            "Faster routing needs your main router to run OpenWrt. Add an OpenWrt router to use it.",
          code: "router_required",
        },
      ];
    }
    const cur = demoOffloadFor(m[1]);
    const wired = Boolean(body?.wired);
    const wifi = Boolean(body?.wifi);
    const ack = Boolean(body?.acknowledge_disconnect);
    if (wifi && !ack) {
      return [
        400,
        {
          error: "Acknowledge that Wi-Fi offload may disconnect wireless clients before applying.",
        },
      ];
    }
    if ((wired || wifi) && (cur.offload.sqm_active || cur.sqm_config_enabled)) {
      return [
        409,
        {
          error:
            "Smart queue (SQM) is active on this device. Turn off SQM before enabling faster routing.",
        },
      ];
    }
    if (wired && !cur.supports_wired_software && !cur.supports_wired_hardware) {
      return [
        409,
        {
          error:
            "This board or firmware build does not support hardware/NSS offload; nothing was changed.",
        },
      ];
    }
    if (wifi && !cur.supports_wifi_hardware) {
      return [
        409,
        {
          error:
            "This board or firmware build does not support hardware/NSS Wi-Fi offload; nothing was changed.",
        },
      ];
    }
    const next: T.DeviceOffloadState = {
      ...cur,
      offload: {
        ...cur.offload,
        flow_offloading: wired,
        flow_offloading_hw: wired && cur.supports_wired_hardware,
        wifi_offload: wifi,
        engine_active: [
          ...(wired && cur.supports_wired_hardware ? ["mtk_ppe"] : []),
          ...(wired ? ["flow_offload"] : []),
          ...(wifi ? ["mtk_wed"] : []),
        ],
        read_at: now(),
      },
      user_opt_in: wired || wifi ? { updated_at: now(), updated_by: "demo" } : undefined,
    };
    demoOffloadStates[m[1]] = next;
    return [
      200,
      {
        status: "applied",
        detail: "applied, verified over a new connection, and confirmed",
        state: next,
      } satisfies T.ApplyOffloadResponse,
    ];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/package-set$/);
  if (m && method === "GET") return [200, { device_id: m[1], current_revision: 0, revisions: [] }];
  m = p.match(/^\/api\/devices\/([^/]+)\/activity$/);
  if (m && method === "GET") return [200, []];
  if (p === "/api/guest-wifi")
    return [
      200,
      {
        groups: [
          {
            key: "Home Guest|guest|psk2",
            ssid: "Home Guest",
            network: "guest",
            security: "psk2",
            hidden: false,
            disabled: false,
            uniform: true,
            devices: [
              {
                device_id: "d1",
                device_name: "Main router",
                section: "guest",
                qr_supported: true,
                snapshot_captured_at: now(),
              },
              {
                device_id: "d2",
                device_name: "Living room AP",
                section: "guest",
                qr_supported: true,
                snapshot_captured_at: now(),
              },
            ],
            qr_device_id: "d1",
            qr_section: "guest",
          },
        ],
      } satisfies T.GuestWifiGroups,
    ];
  if (p === "/api/wifi-repair/settings") return [200, { automatic: true }];
  if (p === "/api/wifi-listen/settings") return [200, { automatic: true }];
  if (p === "/api/guest-wifi/shared/runs") return [200, []];
  if (p === "/api/guest-wifi/shared" && method === "POST") {
    const picks = (body?.device_ids || []) as string[];
    return [
      201,
      {
        id: Date.now(),
        status: "previewed",
        ssid: body?.ssid || "Guests",
        entries: picks.map((id: string, i: number) => ({
          device_id: id,
          device_name: ["Main router", "Living room AP", "Upstairs AP", "Garage AP"][i] || id,
          role: i === 0 ? "router" : "access_point",
          status: "ready",
          radios: [
            { band: "2g", radio: "radio0", section: "om_guest_radio0" },
            { band: "5g", radio: "radio1", section: "om_guest_radio1" },
          ],
        })),
        summary:
          picks.length +
          (picks.length === 1 ? " device changes" : " devices change") +
          ", 0 already match",
        created_at: now(),
        undone: false,
        can_undo: false,
        disruptive: true,
      } satisfies T.GuestNetworkRun,
    ];
  }
  m = p.match(/^\/api\/guest-wifi\/shared\/(\d+)\/apply$/);
  if (m && method === "POST") {
    return [
      200,
      {
        id: Number(m[1]),
        status: "applied",
        ssid: "Guests",
        entries: [
          {
            device_id: "d2",
            device_name: "Living room AP",
            role: "access_point",
            status: "applied",
            radios: [
              { band: "2g", radio: "radio0", section: "om_guest_radio0" },
              { band: "5g", radio: "radio1", section: "om_guest_radio1" },
            ],
          },
          {
            device_id: "d1",
            device_name: "Main router",
            role: "router",
            status: "applied",
            radios: [{ band: "5g", radio: "radio1", section: "om_guest_radio1" }],
          },
        ],
        summary: "2 devices change",
        created_at: now(),
        started_at: now(),
        finished_at: now(),
        undone: false,
        can_undo: true,
        disruptive: true,
      } satisfies T.GuestNetworkRun,
    ];
  }
  if (/^\/api\/devices\/[^/]+\/wifi\/[^/]+\/reveal$/.test(p) && method === "POST")
    return [
      200,
      {
        ssid: "Home",
        security: "psk2",
        key: "correct-horse-battery-staple",
        captured_at: new Date().toISOString(),
      },
    ];
  m = p.match(/^\/api\/guest-wifi\/shared\/(\d+)\/undo$/);
  if (m && method === "POST") {
    return [
      200,
      {
        id: Number(m[1]),
        status: "undone",
        ssid: "Guests",
        entries: [],
        created_at: now(),
        started_at: now(),
        finished_at: now(),
        undone: true,
        can_undo: false,
        disruptive: true,
      } satisfies T.GuestNetworkRun,
    ];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/wifi-secret$/);
  if (m && method === "POST")
    return [
      201,
      {
        change: {
          id: 1,
          device_id: m[1],
          section: body?.section || "default_radio0",
          ssid: "HomeWiFi",
          options: ["key"],
          generated: !body?.passphrase,
          status: "previewed",
          detail: "",
          created_at: now(),
        },
        passphrase: body?.passphrase ? "" : "demoPassphrase23",
        warning: "The network restarts briefly and clients disconnect.",
      },
    ];
  if (m && method === "GET") return [200, []];
  m = p.match(/^\/api\/devices\/([^/]+)\/wifi-secret\/([0-9]+)\/apply$/);
  if (m && method === "POST") return [202, { id: Number(m[2]), status: "applying" }];
  m = p.match(/^\/api\/devices\/([^/]+)\/template\/preview$/);
  if (m && method === "POST")
    return [
      200,
      {
        source_id: body?.source_id || "d1",
        source_name: "Main router",
        target_id: m[1],
        target_name: "Living room AP",
        settings: [
          {
            key: "system.timezone",
            group: "System",
            label: "Timezone",
            before: "UTC",
            after: "Asia/Kolkata",
          },
          {
            key: "wireless.default_radio0.ssid",
            group: "Wi-Fi 5 GHz",
            label: "SSID",
            before: "OpenWrt",
            after: "HomeWiFi",
          },
        ],
        wifi: [
          {
            key: "passphrase:default_radio0",
            group: "Wi-Fi 5 GHz",
            label: "Passphrase (5 GHz)",
            before: "set on OpenWrt",
            after: "copied from HomeWiFi",
            band: "5g",
            source_section: "default_radio1",
            target_section: "default_radio0",
            ssid: "HomeWiFi",
            encryption: "psk2",
          },
        ],
        skipped: [
          {
            label: "DHCP pool",
            reason: "The source and target roles differ, so DHCP pools are not copied.",
          },
        ],
        warnings: [
          "Only curated values are copied.",
          "A pinned encrypted backup of the target is taken before anything is applied.",
        ],
      } satisfies T.TemplatePlan,
    ];
  m = p.match(/^\/api\/devices\/([^/]+)\/template$/);
  if (m && method === "POST") return [202, { id: 1, status: "applying" }];
  m = p.match(/^\/api\/devices\/([^/]+)\/template\/runs$/);
  if (m && method === "GET") return [200, []];
  m = p.match(/^\/api\/devices\/([^/]+)\/guest-wifi$/);
  if (m && method === "GET") {
    const id = m[1];
    const names: Record<string, string> = { d1: "Main router", d2: "Living room AP" };
    return [
      200,
      {
        networks: names[id]
          ? [
              {
                section: "guest",
                ssid: "Home Guest",
                network: "guest",
                radio: "radio1",
                security: "psk2",
                hidden: false,
                disabled: false,
                qr_supported: true,
              },
            ]
          : [],
        snapshot_captured_at: names[id] ? now() : null,
      } satisfies T.GuestWifiList,
    ];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/guest-pass-keys$/);
  if (m && method === "POST")
    return [
      201,
      {
        id: "pk-demo",
        device_id: m[1],
        section: body?.section || "guest",
        ssid: "Home Guest",
        key: "DEMOKEY23456789",
        expires_at: new Date(
          Date.now() +
            (body?.lifetime === "720h" ? 30 : body?.lifetime === "168h" ? 7 : 1) * 86400000,
        ).toISOString(),
        reload: "ok",
      },
    ];
  if (/^\/api\/devices\/[^/]+\/guest-pass-keys$/.test(p) && method === "GET")
    return [200, { keys: [], max_lifetime: "720h" }];
  if (
    /^\/api\/devices\/[^/]+\/guest-(wifi\/[^/]+|pass-keys\/[^/]+)\/send$/.test(p) &&
    method === "POST"
  )
    return [200, { sent: true }];
  if (/^\/api\/devices\/[^/]+\/guest-pass-keys\/[^/]+$/.test(p) && method === "DELETE")
    return [200, {}];
  if (/^\/api\/devices\/[^/]+\/guest-pass\/enable$/.test(p) && method === "POST")
    return [200, { enabled: true, sections: ["guest5"] }];
  m = p.match(/^\/api\/devices\/([^/]+)\/guest-pass$/);
  if (m && method === "GET")
    return [
      200,
      {
        networks: [
          {
            section: "guest5",
            ssid: "Guest",
            network: "guest",
            available: true,
            enabled: true,
            changes: [],
          },
        ],
        snapshot_captured_at: null,
        needs_hostapd_utils: true,
        hostapd_utils_note:
          "Guest passes need the small add-on hostapd-utils on this device. It is not installed. Install it first (Software, Extra packages); until then passes cannot be made.",
      },
    ];
  m = p.match(/^\/api\/devices\/([^/]+)\/health-check$/);
  if (m) {
    const d = devices.find((x) => x.id === m![1]);
    const ok = d?.status === "online";
    return [
      200,
      {
        device_id: m[1],
        checked_at: now(),
        status: ok ? "ok" : "error",
        results: [
          {
            name: "ssh",
            label: "SSH login",
            status: ok ? "ok" : "error",
            output: ok ? "ok" : "",
            error: ok ? "" : "timeout (demo)",
            duration_ms: 120,
          },
        ],
        detail: ok
          ? {
              mem_total_kb: 262144,
              mem_available_kb: 131072,
              mem_used_percent: 50,
              load: [0.12, 0.2, 0.15],
              cpus: 2,
              temperature_c: 52.3,
              overlay: { size_kb: 20480, used_kb: 6144, used_percent: 30 },
              tmp: { size_kb: 131072, used_kb: 512, used_percent: 0 },
              services: [
                { name: "dropbear", running: true },
                { name: "dnsmasq", running: true },
              ],
            }
          : undefined,
      } satisfies T.HealthResponse,
    ];
  }
  if (p === "/api/internet-health" && method === "PUT")
    return [200, { enabled: body?.enabled === true }];
  if (p === "/api/internet-health") return [200, demoInternetHealth(path)];
  m = p.match(/^\/api\/devices\/([^/]+)\/network-check$/);
  if (m) {
    const net: T.HealthNet = {
      checked_at: now(),
      findings: [
        { id: "wan", severity: "ok", title: "Internet connection is up" },
        { id: "internet", severity: "ok", title: "Internet reachable" },
        { id: "dns", severity: "ok", title: "Name lookups work" },
        {
          id: "dns-leak",
          severity: "warn",
          title: "Name lookups may also go to the internet provider",
          fix: 'You set your own DNS server, but the provider\'s servers are still used too. Turn off "use provider DNS" (ignore resolv file) so only your server sees your lookups.',
        },
        { id: "ntp", severity: "ok", title: "Clock is correct" },
        {
          id: "reboots",
          severity: "info",
          title: "Restarted in the last day",
        },
      ],
      wan_iface: "wan",
      wan_proto: "pppoe",
      wan_up: true,
      wan_uptime_s: 93600,
      wan_addr: "49.37.1.2",
      ip_changes_7d: 1,
      gateway: "10.64.64.64",
      gateway_ping: { sent: true, loss_pct: 0, avg_ms: 6.2 },
      internet_ping: { sent: true, loss_pct: 0, avg_ms: 12.5 },
      ipv6_ping: { sent: false, loss_pct: 0 },
      dns: [
        { server: "127.0.0.1", name: "openwrt.org", ok: true, ms: 20 },
        { server: "10.0.0.53", name: "openwrt.org", ok: true, ms: 30 },
        { server: "1.1.1.1", name: "om-check.invalid", ok: false, ms: 20 },
      ],
      dnssec: "off",
      ntp_skew_s: 1,
      ntp_running: true,
      uptime_s: 5000,
      reboots_24h: 1,
      reboots_7d: 1,
    };
    return [200, method === "GET" ? { result: net } : net];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/backups$/);
  if (m && demoHas("ob3-router")) {
    const devId = m[1];
    if (method === "POST") {
      demoRouterBackupVerified = true;
      const b: T.DeviceBackup = {
        id: "bkp-demo-" + Date.now(),
        device_id: devId,
        captured_at: now(),
        last_verified_at: now(),
        scheduled: false,
        source: "manual",
        pinned: false,
        size_bytes: 24576,
        file_count: 18,
        board_name: "glinet,gl-mt6000",
        target: "mediatek/filogic",
        release: "OpenWrt 24.10.4",
        hardware_id: "hw-demo",
        host_key_fingerprint: "SHA256:DemoHostKeyFingerprint",
      };
      demoRouterBackups.set(devId, [b, ...(demoRouterBackups.get(devId) ?? [])]);
      return [201, { backup: b, unchanged: false } satisfies T.BackupResult];
    }
    const existing = demoRouterBackups.get(devId) ?? [];
    if (existing.length === 0 && !demoHas("ob3-router=replace")) {
      return [
        200,
        [
          {
            id: "bkp-demo-initial",
            device_id: devId,
            captured_at: ago(20),
            last_verified_at: ago(20),
            scheduled: true,
            source: "scheduled",
            pinned: false,
            size_bytes: 24576,
            file_count: 18,
            board_name: "glinet,gl-mt6000",
            target: "mediatek/filogic",
            release: "OpenWrt 24.10.4",
            hardware_id: "hw-demo",
            host_key_fingerprint: "SHA256:DemoHostKeyFingerprint",
          },
        ] satisfies T.DeviceBackup[],
      ];
    }
    return [200, existing];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/backups\/([^/]+)\/restore-preview$/);
  if (m && method === "GET") {
    const lan = demoHas("restore-lan") ? "192.168.7.1" : "";
    return [
      200,
      { lan_address: lan, lan_proto: "static", current_address: "", address_differs: lan !== "" },
    ];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/backups\/([^/]+)\/restore$/);
  if (m && method === "POST" && demoHas("ob3-router")) {
    return [
      202,
      {
        id: "restore-demo-1",
        device_id: m[1],
        backup_id: m[2],
        status: "running",
        step: "sending backup",
        detail: "Restoring configuration",
        created_at: now(),
        finished_at: null,
      },
    ];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/backups$/);
  if (m && method === "GET") {
    const base = {
      device_id: m[1],
      pinned: false,
      size_bytes: 24576,
      file_count: 18,
      board_name: "glinet,gl-mt6000",
      target: "mediatek/filogic",
      release: "OpenWrt 24.10.4",
      hardware_id: "hw-demo",
      host_key_fingerprint: "SHA256:DemoHostKeyFingerprint",
    };
    return [
      200,
      [
        {
          ...base,
          id: "bkp-demo-fw",
          captured_at: ago(60),
          last_verified_at: ago(60),
          scheduled: false,
          source: "change",
          reason: "Before firmware 25.12.6",
          pinned: true,
        },
        {
          ...base,
          id: "bkp-demo-cert",
          captured_at: ago(60 * 24),
          last_verified_at: ago(60 * 24),
          scheduled: false,
          source: "change",
          reason: "Before HTTPS certificate",
        },
        {
          ...base,
          id: "bkp-demo-sched",
          captured_at: ago(60 * 48),
          last_verified_at: ago(60 * 48),
          scheduled: true,
          source: "scheduled",
        },
      ] satisfies T.DeviceBackup[],
    ];
  }
  if (
    /^\/api\/devices\/[^/]+\/(backups|restores|config-change-batches|config-snapshots|firmware-upgrades|package-installs|package-reinstall-batches|package-reinstalls|wifi-package-upgrades|dhcp-reservations|dhcp-reservation-changes)$/.test(
      p,
    ) &&
    method === "GET"
  )
    return [200, []];
  m = p.match(/^\/api\/devices\/([^/]+)\/config-snapshots$/);
  if (m && method === "POST") {
    const d = devices.find((x) => x.id === m![1]);
    if (d) demoMissingSnapshots = demoMissingSnapshots.filter((n) => n !== d.name);
    return [201, { first: false, changed: false, snapshot: { id: 1 } }];
  }
  if (p === "/api/maintenance-ops") return [200, maintenanceOps];
  if (p === "/api/config-schema")
    return [
      200,
      tagDemoSchema({
        pages: [
          {
            key: "interfaces",
            label: "Interfaces",
            group: "Network",
            packages: ["network"],
            fields: [
              {
                key: "network.globals.ula_prefix",
                label: "IPv6 private prefix (ULA)",
                kind: "string",
                editable: true,
                unlock_required: false,
                secret: false,
                risk: "disruptive",
                help: "A private IPv6 network for this site, for example fd12:3456:789a::/48. Devices on it keep their addresses when the internet provider changes the public prefix.",
                config: "network",
                section: "globals",
                option: "ula_prefix",
              },
              ...(demoHas("ob3-router")
                ? [
                    {
                      key: "network.globals.packet_steering",
                      label: "Packet steering",
                      kind: "bool",
                      editable: true,
                      unlock_required: false,
                      secret: false,
                      risk: "safe",
                      help: "Spread network work over CPU cores on multi-core routers.",
                      config: "network",
                      section: "globals",
                      option: "packet_steering",
                    },
                  ]
                : []),
            ],
          },
          { key: "dhcp", label: "DHCP and DNS", group: "Network", packages: ["dhcp"], fields: [] },
          {
            key: "wireless",
            label: "Wireless",
            group: "Network",
            packages: ["wireless"],
            fields: [],
          },
          {
            key: "system",
            label: "System",
            group: "System",
            packages: ["system"],
            fields: settingFields,
          },
          {
            key: "access",
            label: "Access",
            group: "System",
            packages: ["dropbear", "uhttpd"],
            fields: [
              {
                key: "dropbear.password_auth",
                label: "Password login",
                kind: "enum",
                editable: true,
                unlock_required: false,
                secret: false,
                risk: "disruptive",
                help: "Allow password login over SSH. OpenManage uses its own key, so it keeps working when this is off.",
                config: "dropbear",
                section: "dropbear",
                option: "PasswordAuth",
                options: ["on", "off"],
              },
              {
                key: "dropbear.root_password_auth",
                label: "Root password login",
                kind: "enum",
                editable: true,
                unlock_required: false,
                secret: false,
                risk: "disruptive",
                help: "Allow the root account to log in with a password over SSH.",
                config: "dropbear",
                section: "dropbear",
                option: "RootPasswordAuth",
                options: ["on", "off"],
              },
              {
                key: "dropbear.port",
                label: "SSH port",
                kind: "int",
                editable: false,
                unlock_required: false,
                secret: false,
                risk: "management",
                help: "Port SSH listens on. Read-only here: OpenManage connects to this port.",
                config: "dropbear",
                section: "dropbear",
                option: "Port",
              },
              {
                key: "dropbear.interface",
                label: "SSH listens on",
                kind: "string",
                editable: true,
                unlock_required: false,
                secret: false,
                risk: "disruptive",
                help: "Name of the local network SSH answers on. Never an internet-side network.",
                config: "dropbear",
                section: "dropbear",
                option: "Interface",
              },
              {
                key: "uhttpd.listen_http",
                label: "Web page (HTTP) listens on",
                kind: "list",
                editable: true,
                unlock_required: false,
                secret: false,
                risk: "disruptive",
                help: "One address:port per line, for example 192.168.1.1:80. Use the HTTPS card to redirect to HTTPS.",
                config: "uhttpd",
                section: "main",
                option: "listen_http",
              },
              {
                key: "uhttpd.listen_https",
                label: "Web page (HTTPS) listens on",
                kind: "list",
                editable: true,
                unlock_required: false,
                secret: false,
                risk: "disruptive",
                help: "One address:port per line, for example 192.168.1.1:443.",
                config: "uhttpd",
                section: "main",
                option: "listen_https",
              },
              {
                key: "uhttpd.rfc1918_filter",
                label: "Block DNS rebinding",
                kind: "bool",
                editable: true,
                unlock_required: false,
                secret: false,
                risk: "safe",
                help: "Refuse web page requests that arrive from the internet side with a private address.",
                config: "uhttpd",
                section: "main",
                option: "rfc1918_filter",
              },
            ],
          },
          {
            key: "storage",
            label: "Storage",
            group: "System",
            packages: ["fstab"],
            fields: [],
          },
          {
            key: "ddns",
            label: "Dynamic DNS",
            group: "Network",
            packages: ["ddns"],
            fields: [],
          },
          {
            key: "wireguard",
            label: "WireGuard",
            group: "Network",
            packages: ["network"],
            fields: [],
          },
          {
            key: "mwan3",
            label: "Dual WAN",
            group: "Network",
            packages: ["mwan3"],
            fields: [],
          },
          {
            key: "lights",
            label: "Lights",
            group: "System",
            packages: ["system"],
            fields: [],
          },
          {
            key: "routes",
            label: "Routes",
            group: "Network",
            packages: ["network"],
            fields: [],
          },
          {
            key: "firewall",
            label: "Firewall",
            group: "Network",
            packages: ["firewall"],
            fields: [],
          },
          ...(demoHas("ob5-tuner")
            ? [
                {
                  key: "sqm",
                  label: "Smart queue (SQM)",
                  group: "Network",
                  packages: ["sqm"],
                  fields: [
                    {
                      key: "sqm.@queue[0].enabled",
                      label: "SQM on",
                      kind: "bool",
                      editable: true,
                      unlock_required: false,
                      secret: false,
                      risk: "disruptive",
                      help: "Shape internet traffic so one busy download cannot make calls lag.",
                      config: "sqm",
                      section: "@queue[0]",
                      option: "enabled",
                    },
                    {
                      key: "sqm.@queue[0].interface",
                      label: "Internet interface",
                      kind: "string",
                      editable: true,
                      unlock_required: false,
                      secret: false,
                      risk: "disruptive",
                      help: "The network interface that carries the internet traffic; on PPPoE use the pppoe-wan device.",
                      config: "sqm",
                      section: "@queue[0]",
                      option: "interface",
                    },
                    {
                      key: "sqm.@queue[0].download",
                      label: "Download speed (kbit/s)",
                      kind: "int",
                      min: 0,
                      max: 10000000,
                      editable: true,
                      unlock_required: false,
                      secret: false,
                      risk: "disruptive",
                      help: "The shaped download rate; about 90% of the measured speed.",
                      config: "sqm",
                      section: "@queue[0]",
                      option: "download",
                    },
                    {
                      key: "sqm.@queue[0].upload",
                      label: "Upload speed (kbit/s)",
                      kind: "int",
                      min: 0,
                      max: 10000000,
                      editable: true,
                      unlock_required: false,
                      secret: false,
                      risk: "disruptive",
                      help: "The shaped upload rate; about 90% of the measured speed.",
                      config: "sqm",
                      section: "@queue[0]",
                      option: "upload",
                    },
                    {
                      key: "sqm.@queue[0].qdisc",
                      label: "Queue type",
                      kind: "enum",
                      options: ["cake", "fq_codel", "htb", "hfsc", "sfq", "pfifo"],
                      editable: true,
                      unlock_required: false,
                      secret: false,
                      risk: "safe",
                      help: "The queue discipline. cake is the simple, robust choice.",
                      config: "sqm",
                      section: "@queue[0]",
                      option: "qdisc",
                    },
                    {
                      key: "sqm.@queue[0].script",
                      label: "Shaping script",
                      kind: "enum",
                      options: [
                        "piece_of_cake.qos",
                        "simple.qos",
                        "simplest.qos",
                        "layer_cake.qos",
                      ],
                      editable: true,
                      unlock_required: false,
                      secret: false,
                      risk: "safe",
                      help: "The SQM script. piece_of_cake.qos is the simple, robust choice.",
                      config: "sqm",
                      section: "@queue[0]",
                      option: "script",
                    },
                    {
                      key: "sqm.@queue[0].linklayer",
                      label: "Link layer",
                      kind: "enum",
                      options: ["ethernet", "atm", "none"],
                      editable: true,
                      unlock_required: false,
                      secret: false,
                      risk: "safe",
                      help: "The link layer overhead model. ethernet is safe for most links.",
                      config: "sqm",
                      section: "@queue[0]",
                      option: "linklayer",
                    },
                    {
                      key: "sqm.@queue[0].overhead",
                      label: "Overhead (bytes)",
                      kind: "int",
                      min: 0,
                      max: 100,
                      editable: true,
                      unlock_required: false,
                      secret: false,
                      risk: "safe",
                      help: "Per-packet overhead; 44 bytes is safe for most links.",
                      config: "sqm",
                      section: "@queue[0]",
                      option: "overhead",
                    },
                  ],
                },
              ]
            : []),
          ...[
            {
              key: "upnp",
              label: "UPnP and NAT-PMP",
              group: "Network",
              packages: ["upnpd"],
              fields: [
                {
                  key: "upnpd.config.enabled",
                  label: "UPnP service on",
                  kind: "bool",
                  editable: true,
                  unlock_required: false,
                  secret: false,
                  risk: "disruptive",
                  help: "Let games and apps on your network open ports on this device by themselves. Leave off unless a program needs it.",
                  config: "upnpd",
                  section: "@upnpd[0]",
                  option: "enabled",
                },
                {
                  key: "upnpd.config.enable_upnp",
                  label: "Allow UPnP",
                  kind: "bool",
                  editable: true,
                  unlock_required: false,
                  secret: false,
                  risk: "disruptive",
                  help: "Answer UPnP requests (used by most games and consoles).",
                  config: "upnpd",
                  section: "@upnpd[0]",
                  option: "enable_upnp",
                },
                {
                  key: "upnpd.config.enable_natpmp",
                  label: "Allow NAT-PMP",
                  kind: "bool",
                  editable: true,
                  unlock_required: false,
                  secret: false,
                  risk: "disruptive",
                  help: "Answer NAT-PMP and PCP requests (used by some Apple and torrent apps).",
                  config: "upnpd",
                  section: "@upnpd[0]",
                  option: "enable_natpmp",
                },
                {
                  key: "upnpd.config.secure_mode",
                  label: "Secure mode",
                  kind: "bool",
                  editable: true,
                  unlock_required: false,
                  secret: false,
                  risk: "disruptive",
                  help: "Keep on: a computer may then only open ports that lead to itself. Off lets any program forward ports to any device.",
                  config: "upnpd",
                  section: "@upnpd[0]",
                  option: "secure_mode",
                },
                {
                  key: "upnpd.config.log_output",
                  label: "Write to log",
                  kind: "bool",
                  editable: true,
                  unlock_required: false,
                  secret: false,
                  risk: "safe",
                  help: "Add each opened or closed port to the system log.",
                  config: "upnpd",
                  section: "@upnpd[0]",
                  option: "log_output",
                },
                {
                  key: "upnpd.config.internal_iface",
                  label: "Network it serves",
                  kind: "string",
                  editable: true,
                  unlock_required: false,
                  secret: false,
                  risk: "disruptive",
                  help: "The local network UPnP answers on, usually lan. Never an internet-side network.",
                  config: "upnpd",
                  section: "@upnpd[0]",
                  option: "internal_iface",
                },
                {
                  key: "upnpd.config.port",
                  label: "Service port",
                  kind: "int",
                  editable: true,
                  unlock_required: false,
                  secret: false,
                  risk: "disruptive",
                  help: "Port the UPnP service listens on. 5000 is usual.",
                  config: "upnpd",
                  section: "@upnpd[0]",
                  option: "port",
                },
              ],
            },
          ],
          {
            key: "tasks",
            label: "Scheduled tasks",
            group: "System",
            packages: ["system"],
            fields: [],
          },
          { key: "startup", label: "Startup", group: "System", packages: ["system"], fields: [] },
          { key: "software", label: "Software", group: "Software", packages: [], fields: [] },
          { key: "advanced", label: "Raw UCI", group: "Advanced", packages: [], fields: [] },
          ...(demoHas("ob4-sqm") && !demoHas("ob5-tuner")
            ? [
                {
                  key: "sqm",
                  label: "Smart queue (SQM)",
                  group: "Network",
                  packages: ["sqm"],
                  fields: [],
                },
              ]
            : []),
        ],
        sections: [
          {
            page: "firewall",
            package: "firewall",
            type: "rule",
            label: "Traffic rules",
            singular: "rule",
            help: "Allow, block or reject traffic between firewall zones in order from top to bottom.",
            can_add: true,
            can_delete: true,
            ordered: true,
            title_from: "name",
            level: "advanced",
            options: [
              {
                name: "name",
                label: "Rule name",
                help: "Short plain name for this rule.",
                kind: "string",
                required: true,
                placeholder: "Allow SSH from LAN",
                level: "advanced",
              },
              {
                name: "enabled",
                label: "Rule enabled",
                help: "Turn a rule off temporarily without deleting it.",
                kind: "bool",
                default: "1",
                options: ["1", "0"],
                words: { "1": "On", "0": "Off" },
                level: "advanced",
              },
              {
                name: "src",
                label: "From zone",
                help: "Incoming firewall zone.",
                kind: "enum",
                ref: "firewall/zone",
                default: "wan",
                level: "advanced",
              },
              {
                name: "dest",
                label: "To zone",
                help: "Destination zone (leave Default for traffic ending at the router itself).",
                kind: "enum",
                ref: "firewall/zone",
                default: "",
                level: "advanced",
              },
              {
                name: "proto",
                label: "Protocol",
                help: "Network protocols matched by this rule.",
                kind: "enum",
                default: "tcp",
                options: ["tcp", "udp", "tcp udp", "icmp", "all"],
                words: {
                  tcp: "TCP",
                  udp: "UDP",
                  "tcp udp": "TCP and UDP",
                  icmp: "Ping (ICMP)",
                  all: "Any protocol",
                },
                level: "advanced",
              },
              {
                name: "dest_port",
                label: "Destination port",
                help: "Single port (e.g. 80) or range (e.g. 8000-8010) for TCP/UDP traffic.",
                kind: "portRange",
                placeholder: "443",
                depends: [{ option: "proto", in: ["tcp", "udp", "tcp udp"] }],
                level: "advanced",
              },
              {
                name: "target",
                label: "Action",
                help: "What happens when a packet matches this rule.",
                kind: "enum",
                default: "ACCEPT",
                options: ["ACCEPT", "REJECT", "DROP"],
                words: {
                  ACCEPT: "Allow",
                  REJECT: "Refuse cleanly",
                  DROP: "Drop silently",
                },
                level: "advanced",
              },
            ],
          },
          {
            page: "dhcp",
            package: "dhcp",
            type: "host",
            label: "Static address reservations",
            singular: "reservation",
            help: "Fixed IP reservations are managed in Addresses.",
            can_add: false,
            can_delete: false,
            ordered: false,
            title_from: "name",
            level: "advanced",
            owner_link: {
              label: "Manage in Addresses",
              path: "/addresses?tab=reservations",
              help: "Add, edit or remove fixed IP reservations in Addresses.",
            },
            options: [],
          },
          {
            page: "dhcp",
            package: "dhcp",
            type: "domain",
            label: "Local host names",
            singular: "host name",
            help: "Give a name on your network to an address, so devices can be reached by name.",
            can_add: true,
            can_delete: true,
            ordered: false,
            title_from: "name",
            level: "advanced",
            options: [
              {
                name: "name",
                label: "Name",
                help: "Host name, for example printer.lan.",
                kind: "string",
                required: true,
                placeholder: "printer.lan",
                level: "advanced",
                restart: "service",
              },
              {
                name: "ip",
                label: "Address",
                help: "IPv4 address this name points to.",
                kind: "ipv4",
                required: true,
                placeholder: "192.168.1.20",
                level: "advanced",
                restart: "service",
              },
            ],
          },
          {
            page: "dhcp",
            package: "dhcp",
            type: "cname",
            label: "Name aliases",
            singular: "alias",
            help: "Make one name point to another name, for example nas.lan to server.lan.",
            can_add: true,
            can_delete: true,
            ordered: false,
            title_from: "cname",
            level: "advanced",
            options: [
              {
                name: "cname",
                label: "Alias",
                help: "The extra name.",
                kind: "string",
                required: true,
                placeholder: "nas.lan",
                level: "advanced",
                restart: "service",
              },
              {
                name: "target",
                label: "Points to",
                help: "The existing name it should lead to.",
                kind: "string",
                required: true,
                placeholder: "server.lan",
                level: "advanced",
                restart: "service",
              },
            ],
          },
          {
            page: "storage",
            package: "fstab",
            type: "mount",
            label: "Mount points",
            singular: "mount point",
            help: "Attach a USB drive or partition at a folder. System folders are refused.",
            can_add: true,
            can_delete: true,
            ordered: false,
            title_from: "target",
            level: "advanced",
            options: [
              {
                name: "target",
                label: "Folder",
                help: "Where the drive appears, for example /mnt/usb.",
                kind: "string",
                required: true,
                placeholder: "/mnt/usb",
                level: "advanced",
                restart: "service",
              },
              {
                name: "uuid",
                label: "Drive ID (UUID)",
                help: "Preferred: the UUID of the partition.",
                kind: "string",
                placeholder: "1234-ABCD",
                level: "advanced",
                restart: "service",
              },
              {
                name: "fstype",
                label: "File system",
                help: "Leave empty to detect it.",
                kind: "enum",
                options: ["ext4", "vfat", "ntfs", "exfat", "btrfs", "f2fs"],
                level: "advanced",
                restart: "service",
              },
              {
                name: "enabled",
                label: "Mount at boot",
                help: "Turn off to keep the entry without using it.",
                kind: "bool",
                default: "1",
                options: ["1", "0"],
                words: { "1": "On", "0": "Off" },
                level: "advanced",
                restart: "service",
              },
            ],
          },
          {
            page: "firewall",
            package: "firewall",
            type: "forwarding",
            label: "Zone forwarding",
            singular: "forwarding",
            help: "Let traffic go from one zone to another, for example lan to wan so your computers reach the internet. Never forward wan to lan: that exposes your network.",
            can_add: true,
            can_delete: true,
            ordered: false,
            title_from: "src",
            level: "advanced",
            options: [
              {
                name: "src",
                label: "From zone",
                help: "Zone the traffic starts in.",
                kind: "enum",
                ref: "firewall/zone",
                required: true,
                level: "advanced",
                restart: "service",
              },
              {
                name: "dest",
                label: "To zone",
                help: "Zone the traffic may go to.",
                kind: "enum",
                ref: "firewall/zone",
                required: true,
                level: "advanced",
                restart: "service",
              },
              {
                name: "enabled",
                label: "On",
                help: "Turn off to keep the entry without using it.",
                kind: "bool",
                default: "1",
                options: ["1", "0"],
                words: { "1": "On", "0": "Off" },
                level: "advanced",
                restart: "service",
              },
            ],
          },
          {
            page: "firewall",
            package: "firewall",
            type: "nat",
            label: "Address translation (NAT)",
            singular: "NAT rule",
            help: "Change the sender address of traffic that leaves through a zone. Masquerade uses the address the zone has; Source NAT uses the one you choose. Most networks need none: the internet zone already shares its address.",
            can_add: true,
            can_delete: true,
            ordered: false,
            title_from: "name",
            level: "advanced",
            options: [
              {
                name: "name",
                label: "Name",
                help: "Short plain name for this rule.",
                kind: "string",
                required: true,
                level: "advanced",
                restart: "service",
              },
              {
                name: "src",
                label: "Leaving through zone",
                help: "The zone the traffic goes out of.",
                kind: "enum",
                ref: "firewall/zone",
                required: true,
                level: "advanced",
                restart: "service",
              },
              {
                name: "target",
                label: "What to do",
                help: "Masquerade: use the zone's own address. Source NAT: use the address below.",
                kind: "enum",
                options: ["MASQUERADE", "SNAT"],
                words: { MASQUERADE: "Masquerade", SNAT: "Source NAT" },
                level: "advanced",
                restart: "service",
              },
              {
                name: "enabled",
                label: "On",
                help: "Turn off to keep the rule without using it.",
                kind: "bool",
                default: "1",
                options: ["1", "0"],
                words: { "1": "On", "0": "Off" },
                level: "advanced",
                restart: "service",
              },
            ],
          },
          {
            page: "firewall",
            package: "firewall",
            type: "ipset",
            label: "IP sets",
            singular: "IP set",
            help: "A named list of addresses a traffic rule can match, for example a list of blocked computers. Up to 256 entries here.",
            can_add: true,
            can_delete: true,
            ordered: false,
            title_from: "name",
            level: "advanced",
            options: [
              {
                name: "name",
                label: "Name",
                help: "Short name used by rules, for example blocked.",
                kind: "string",
                required: true,
                level: "advanced",
                restart: "service",
              },
              {
                name: "match",
                label: "What it matches",
                help: "Which part of the traffic is compared with the entries, for example src_ip for the sender.",
                kind: "string",
                required: true,
                level: "advanced",
                restart: "service",
              },
              {
                name: "entry",
                label: "Entries",
                help: "Addresses or networks, separated by spaces or new lines.",
                kind: "string",
                level: "advanced",
                restart: "service",
              },
            ],
          },
          {
            page: "ddns",
            package: "ddns",
            type: "service",
            label: "Dynamic DNS",
            singular: "dynamic DNS entry",
            help: "Keep a name such as home.example.net pointing at this network when the internet address changes. The account password is not shown or typed here: set it with Device secrets (Settings > System), which seals it and never shows it again.",
            can_add: true,
            can_delete: true,
            ordered: false,
            title_from: "domain",
            name_label: "Entry name",
            name_help:
              "A short lower-case name: letters, digits and underscore, for example myddns.",
            level: "advanced",
            options: [
              {
                name: "enabled",
                label: "On",
                help: "Turn off to keep the entry without updating.",
                kind: "bool",
                options: ["1", "0"],
                words: { "1": "On", "0": "Off" },
                level: "advanced",
                restart: "service",
              },
              {
                name: "service_name",
                label: "Provider",
                help: "The provider name from the ddns-scripts list, for example duckdns.org or cloudflare.com-v4.",
                kind: "string",
                required: true,
                placeholder: "duckdns.org",
                level: "advanced",
                restart: "service",
              },
              {
                name: "domain",
                label: "Domain to update",
                help: "The name that should follow this network's address.",
                kind: "string",
                required: true,
                placeholder: "home.example.net",
                level: "advanced",
                restart: "service",
              },
              {
                name: "username",
                label: "Account name",
                help: "The user name or token name at the provider. The password goes in Device secrets.",
                kind: "string",
                level: "advanced",
                restart: "service",
              },
              {
                name: "ip_source",
                label: "Where the address comes from",
                help: "Network: a network on this device. Web: ask an outside site. Interface: a named port.",
                kind: "enum",
                options: ["network", "web", "interface"],
                words: {
                  network: "A network on this device",
                  web: "Ask a web site",
                  interface: "A named port",
                },
                level: "advanced",
                restart: "service",
              },
            ],
          },
          {
            page: "mwan3",
            package: "mwan3",
            type: "interface",
            label: "Internet connections",
            singular: "internet connection",
            help: "Each internet line the router can use. The name must be the network's own name, such as wan or wan2.",
            can_add: true,
            can_delete: true,
            ordered: false,
            title_from: "",
            name_label: "Network name",
            name_help: "The existing network this line uses, for example wan or wan2.",
            level: "advanced",
            options: [
              {
                name: "enabled",
                label: "Watch this line",
                help: "Off keeps the line out of failover and balancing.",
                kind: "bool",
                default: "1",
                options: ["1", "0"],
                words: { "1": "On", "0": "Off" },
                level: "advanced",
                restart: "service",
              },
              {
                name: "track_ip",
                label: "Test addresses",
                help: "Internet addresses pinged to see if the line works.",
                kind: "list",
                required: true,
                placeholder: "1.1.1.1 9.9.9.9 8.8.8.8",
                level: "advanced",
                restart: "service",
              },
              {
                name: "reliability",
                label: "Tests that must answer",
                help: "How many test addresses must answer for the line to count as up.",
                kind: "int",
                default: "2",
                min: 1,
                max: 8,
                level: "advanced",
                restart: "service",
              },
            ],
          },
          {
            page: "mwan3",
            package: "mwan3",
            type: "member",
            label: "Line order",
            singular: "line entry",
            help: "Puts a line at a rank (metric) with a share (weight). Lower rank is used first.",
            can_add: true,
            can_delete: true,
            ordered: false,
            title_from: "interface",
            name_label: "Entry name",
            level: "expert",
            options: [
              {
                name: "interface",
                label: "Internet connection",
                help: "One of the connections above.",
                kind: "enum",
                ref: "mwan3/interface",
                required: true,
                level: "expert",
                restart: "service",
              },
              {
                name: "metric",
                label: "Rank",
                help: "1 is used first. A higher rank is a backup.",
                kind: "int",
                default: "1",
                min: 1,
                max: 1000,
                level: "expert",
                restart: "service",
              },
              {
                name: "weight",
                label: "Share",
                help: "Relative share of traffic when ranks are equal.",
                kind: "int",
                default: "1",
                min: 1,
                max: 1000,
                level: "expert",
                restart: "service",
              },
            ],
          },
          {
            page: "mwan3",
            package: "mwan3",
            type: "policy",
            label: "Ways to use the lines",
            singular: "way to use the lines",
            help: "A policy lists line entries.",
            can_add: true,
            can_delete: true,
            ordered: false,
            title_from: "",
            name_label: "Policy name",
            level: "expert",
            options: [
              {
                name: "use_member",
                label: "Line entries",
                help: "Entries from Line order, separated by spaces.",
                kind: "list",
                required: true,
                level: "expert",
                restart: "service",
              },
            ],
          },
          {
            page: "mwan3",
            package: "mwan3",
            type: "rule",
            label: "Rules",
            singular: "rule",
            help: "Picks which policy handles which traffic.",
            can_add: true,
            can_delete: true,
            ordered: true,
            title_from: "",
            name_label: "Rule name",
            level: "expert",
            options: [
              {
                name: "use_policy",
                label: "Policy",
                help: "The way to use the lines for this traffic.",
                kind: "enum",
                ref: "mwan3/policy",
                required: true,
                level: "expert",
                restart: "service",
              },
            ],
          },
          {
            page: "wireguard",
            package: "network",
            type: "wireguard_wg0",
            label: "Peers of wg0",
            singular: "peer",
            help: "Computers, phones or sites that connect through the tunnel wg0. Make the tunnel first under Interfaces (protocol WireGuard, name wg0), set its private key in Device secrets, then add peers here. Put the tunnel in a firewall zone (Settings > Firewall) or its traffic is blocked.",
            can_add: true,
            can_delete: true,
            ordered: false,
            title_from: "description",
            level: "advanced",
            options: [
              {
                name: "description",
                label: "Name",
                help: "A short name for this peer, for example phone.",
                kind: "string",
                required: true,
                level: "advanced",
                restart: "interface",
              },
              {
                name: "public_key",
                label: "Public key",
                help: "The peer's public key (not a secret). Each peer on a tunnel needs its own.",
                kind: "string",
                required: true,
                level: "advanced",
                restart: "interface",
              },
              {
                name: "allowed_ips",
                label: "Allowed addresses",
                help: "Addresses this peer may use, for example 10.8.0.2/32. 0.0.0.0/0 sends all internet traffic through the peer.",
                kind: "list",
                required: true,
                placeholder: "10.8.0.2/32",
                level: "advanced",
                restart: "interface",
              },
              {
                name: "endpoint_host",
                label: "Peer address",
                help: "Where to reach the peer: a host name or IP address. Leave empty if the peer calls in.",
                kind: "string",
                level: "advanced",
                restart: "interface",
              },
              {
                name: "endpoint_port",
                label: "Peer port",
                help: "The peer's UDP port.",
                kind: "port",
                placeholder: "51820",
                level: "advanced",
                restart: "interface",
              },
              {
                name: "persistent_keepalive",
                label: "Keep-alive (seconds)",
                help: "Send a packet this often so a peer behind NAT stays reachable. 25 is usual; 0 is off.",
                kind: "int",
                min: 0,
                max: 65535,
                level: "advanced",
                restart: "interface",
              },
              {
                name: "route_allowed_ips",
                label: "Add routes",
                help: "Send traffic for the allowed addresses through the tunnel. With 0.0.0.0/0 this replaces the internet route and needs the device name typed to confirm.",
                kind: "bool",
                default: "0",
                options: ["0", "1"],
                words: { "0": "No", "1": "Yes" },
                level: "advanced",
                restart: "interface",
              },
            ],
          },
          {
            page: "lights",
            package: "system",
            type: "led",
            label: "Lights",
            singular: "light",
            help: "What each light on the device shows. Choose Off to turn a light off; it stays off after a restart.",
            can_add: false,
            can_delete: false,
            ordered: false,
            title_from: "name",
            level: "advanced",
            options: [
              {
                name: "name",
                label: "Name",
                help: "Plain name of this light.",
                kind: "string",
                level: "advanced",
                restart: "none",
              },
              {
                name: "trigger",
                label: "Shows",
                help: "When the light is on.",
                kind: "enum",
                options: ["none", "default-on", "heartbeat", "netdev", "timer", "usbport"],
                words: {
                  none: "Off",
                  "default-on": "Always on",
                  heartbeat: "Heartbeat blink",
                  netdev: "Network activity",
                  timer: "Slow blink",
                  usbport: "USB drive plugged in",
                },
                level: "advanced",
                restart: "none",
              },
            ],
          },
          {
            page: "wireless",
            package: "wireless",
            type: "wifi-iface",
            label: "Wi-Fi networks",
            singular: "network",
            help: "Network names and passwords are managed on the Wi-Fi page.",
            can_add: false,
            can_delete: false,
            ordered: false,
            title_from: "ssid",
            level: "advanced",
            owner_link: {
              label: "Manage in Wi-Fi",
              path: "/wifi",
              help: "Edit Wi-Fi networks, schedules and passwords on the Wi-Fi page.",
            },
            options: [],
          },
          {
            page: "interfaces",
            package: "network",
            type: "bridge-vlan",
            label: "Bridge VLANs",
            singular: "VLAN",
            help: "Switch ports and VLANs are configured in Local network > VLAN.",
            can_add: false,
            can_delete: false,
            ordered: false,
            title_from: "vlan",
            level: "advanced",
            owner_link: {
              label: "Open VLAN",
              path: "/network/plan",
              help: "Configure VLANs and port mappings in Local network > VLAN.",
            },
            options: [],
          },
          {
            page: "firewall",
            package: "firewall",
            type: "zone",
            label: "Zones",
            singular: "zone",
            help: "A zone groups networks that share firewall rules. Each network belongs to one zone. The zone OpenManage manages this device through must keep letting it in.",
            can_add: true,
            can_delete: true,
            ordered: false,
            title_from: "name",
            level: "advanced",
            options: [
              {
                name: "name",
                label: "Name",
                help: "Short name, for example guest. Up to 11 letters, digits, dash or underscore.",
                kind: "string",
                required: true,
                placeholder: "guest",
                level: "advanced",
                restart: "service",
              },
              {
                name: "network",
                label: "Networks in this zone",
                help: "Network names separated by spaces, for example lan guest. A network can be in one zone only.",
                kind: "string",
                placeholder: "lan",
                level: "advanced",
                restart: "service",
              },
              {
                name: "input",
                label: "Traffic to this device",
                help: "What happens to traffic from this zone aimed at the device itself.",
                kind: "enum",
                options: ["ACCEPT", "REJECT", "DROP"],
                words: {
                  ACCEPT: "Allow",
                  REJECT: "Refuse (tell the sender)",
                  DROP: "Drop quietly",
                },
                default: "REJECT",
                level: "advanced",
                restart: "service",
              },
              {
                name: "output",
                label: "Traffic from this device",
                help: "What happens to traffic the device sends into this zone.",
                kind: "enum",
                options: ["ACCEPT", "REJECT", "DROP"],
                words: {
                  ACCEPT: "Allow",
                  REJECT: "Refuse (tell the sender)",
                  DROP: "Drop quietly",
                },
                default: "ACCEPT",
                level: "advanced",
                restart: "service",
              },
              {
                name: "forward",
                label: "Traffic between networks in this zone",
                help: "What happens to traffic that goes from one network of this zone to another.",
                kind: "enum",
                options: ["ACCEPT", "REJECT", "DROP"],
                words: {
                  ACCEPT: "Allow",
                  REJECT: "Refuse (tell the sender)",
                  DROP: "Drop quietly",
                },
                default: "REJECT",
                level: "advanced",
                restart: "service",
              },
              {
                name: "masq",
                label: "Share one internet address (NAT)",
                help: "On for the zone that faces the internet.",
                kind: "enum",
                options: ["0", "1"],
                words: { "0": "No", "1": "Yes" },
                default: "0",
                level: "advanced",
                restart: "service",
              },
            ],
          },
          {
            page: "interfaces",
            package: "network",
            type: "interface",
            label: "Networks",
            singular: "network",
            help: "Add or remove a network (LAN, guest, second WAN). The network OpenManage manages this device through cannot be removed or moved here; use its address fields above.",
            can_add: true,
            can_delete: true,
            ordered: false,
            title_from: "proto",
            level: "advanced",
            options: [
              {
                name: "proto",
                label: "How it gets an address",
                help: "Static: you choose the address. DHCP: another device gives it. PPPoE: internet login (set the password in the guided setup). Unmanaged: the device leaves it alone.",
                kind: "enum",
                required: true,
                default: "static",
                options: ["static", "dhcp", "pppoe", "wireguard", "none"],
                words: {
                  dhcp: "From a DHCP server",
                  none: "Unmanaged",
                  pppoe: "PPPoE login",
                  static: "Fixed address",
                  wireguard: "WireGuard tunnel",
                },
                level: "advanced",
                restart: "interface",
              },
              {
                name: "device",
                label: "Port or bridge",
                help: "The port or bridge this network uses, for example br-guest or eth1.",
                kind: "string",
                placeholder: "br-lan",
                level: "advanced",
                restart: "interface",
              },
              {
                name: "ipaddr",
                label: "Address",
                help: "Address with prefix, for example 192.168.20.1/24.",
                kind: "cidr",
                placeholder: "192.168.20.1/24",
                depends: [{ option: "proto", in: ["static"] }],
                level: "advanced",
                restart: "interface",
              },
              {
                name: "gateway",
                label: "Gateway",
                help: "Next hop for a fixed-address network. Leave empty on a local network.",
                kind: "ipv4",
                depends: [{ option: "proto", in: ["static"] }],
                level: "advanced",
                restart: "interface",
              },
              {
                name: "username",
                label: "PPPoE username",
                help: "The password is never entered here.",
                kind: "string",
                depends: [{ option: "proto", in: ["pppoe"] }],
                level: "advanced",
                restart: "interface",
              },
              {
                name: "listen_port",
                label: "Listen port",
                help: "UDP port the tunnel waits on. 51820 is usual. Leave empty on a device that only calls out.",
                kind: "port",
                placeholder: "51820",
                depends: [{ option: "proto", in: ["wireguard"] }],
                level: "advanced",
                restart: "interface",
              },
              {
                name: "addresses",
                label: "Tunnel addresses",
                help: "This device's address inside the tunnel, with prefix, for example 10.8.0.1/24. Separate several with spaces. Set the private key in Device secrets (Settings > System).",
                kind: "list",
                placeholder: "10.8.0.1/24",
                depends: [{ option: "proto", in: ["wireguard"] }],
                level: "advanced",
                restart: "interface",
              },
              {
                name: "ip6assign",
                label: "IPv6 prefix to hand out",
                help: "Size of the IPv6 block this network gets from the provider's prefix, for example 64. Leave empty for no IPv6 on this network.",
                kind: "int",
                min: 1,
                max: 64,
                level: "advanced",
                restart: "interface",
              },
              {
                name: "ip6addr",
                label: "IPv6 address",
                help: "Fixed IPv6 address with prefix, for example 2001:db8::1/64.",
                kind: "ipv6cidr",
                depends: [{ option: "proto", in: ["static"] }],
                level: "advanced",
                restart: "interface",
              },
              {
                name: "reqprefix",
                label: "IPv6 prefix to ask for",
                help: "auto lets the provider decide; no asks for none; a number asks for that prefix size.",
                kind: "enum",
                options: ["auto", "no", "48", "52", "56", "60", "62", "64"],
                words: { auto: "Provider decides", no: "None" },
                depends: [{ option: "proto", in: ["dhcpv6"] }],
                level: "advanced",
                restart: "interface",
              },
              {
                name: "metric",
                label: "Priority",
                help: "Lower numbers are preferred when several networks reach the internet.",
                kind: "int",
                level: "expert",
                restart: "interface",
              },
              {
                name: "mtu",
                label: "MTU",
                help: "Largest packet size. Leave empty unless your provider says otherwise.",
                kind: "int",
                level: "expert",
                restart: "interface",
                min: 576,
                max: 9000,
              },
              {
                name: "disabled",
                label: "Turned off",
                help: "Keep the network but bring it down.",
                kind: "bool",
                default: "0",
                options: ["0", "1"],
                words: { "0": "No", "1": "Yes" },
                level: "advanced",
                restart: "interface",
              },
            ],
          },
          {
            page: "interfaces",
            package: "network",
            type: "device",
            label: "Ports and bridges",
            singular: "bridge",
            help: "Group ports into a bridge, or set a port's size and address. Switch VLANs stay in Local network > VLAN.",
            can_add: true,
            can_delete: true,
            ordered: false,
            title_from: "name",
            level: "advanced",
            options: [
              {
                name: "name",
                label: "Name",
                help: "For example br-guest.",
                kind: "string",
                required: true,
                placeholder: "br-guest",
                level: "advanced",
                restart: "interface",
              },
              {
                name: "type",
                label: "Kind",
                help: "A bridge joins several ports into one network.",
                kind: "enum",
                default: "bridge",
                options: ["bridge", "8021q", "macvlan"],
                words: {
                  "8021q": "VLAN on a port",
                  bridge: "Bridge",
                  macvlan: "Second address on a port",
                },
                level: "advanced",
                restart: "interface",
              },
              {
                name: "ports",
                label: "Ports",
                help: "Ports in the bridge, separated by spaces.",
                kind: "string",
                placeholder: "lan3 lan4",
                level: "advanced",
                restart: "interface",
              },
              {
                name: "mtu",
                label: "MTU",
                help: "Largest packet size. Leave empty unless you know you need it.",
                kind: "int",
                level: "expert",
                restart: "interface",
                min: 576,
                max: 9000,
              },
            ],
          },
          {
            page: "routes",
            package: "network",
            type: "route",
            label: "Static IPv4 routes",
            singular: "route",
            help: "Send traffic for one network to a specific gateway. Routes are tried in order.",
            can_add: true,
            can_delete: true,
            ordered: true,
            title_from: "target",
            level: "advanced",
            options: [
              {
                name: "interface",
                label: "Interface",
                help: "Interface this route uses.",
                kind: "enum",
                ref: "network/interface",
                required: true,
                level: "advanced",
              },
              {
                name: "target",
                label: "Target network",
                help: "Destination address or network, for example 192.168.2.0/24 or a single address.",
                kind: "string",
                required: true,
                placeholder: "192.168.2.0/24",
                level: "advanced",
              },
              {
                name: "netmask",
                label: "Netmask",
                help: "Old-style netmask, used only when the target has no /prefix.",
                kind: "ipv4",
                level: "advanced",
              },
              {
                name: "gateway",
                label: "Gateway",
                help: "Next hop address. Leave empty for a directly connected network.",
                kind: "ipv4",
                level: "advanced",
              },
              {
                name: "metric",
                label: "Metric",
                help: "Lower numbers are tried first.",
                kind: "int",
                default: "0",
                level: "advanced",
              },
              {
                name: "disabled",
                label: "Disabled",
                help: "Keep the route but stop using it.",
                kind: "bool",
                default: "0",
                options: ["0", "1"],
                words: { "0": "No", "1": "Yes" },
                level: "advanced",
              },
            ],
          },
          {
            page: "routes",
            package: "network",
            type: "route6",
            label: "Static IPv6 routes",
            singular: "route",
            help: "Send IPv6 traffic for one network to a specific gateway.",
            can_add: true,
            can_delete: true,
            ordered: true,
            title_from: "target",
            level: "advanced",
            options: [
              {
                name: "interface",
                label: "Interface",
                help: "Interface this route uses.",
                kind: "enum",
                ref: "network/interface",
                required: true,
                level: "advanced",
              },
              {
                name: "target",
                label: "Target network",
                help: "Destination IPv6 network.",
                kind: "string",
                required: true,
                placeholder: "2001:db8:1::/64",
                level: "advanced",
              },
              {
                name: "gateway",
                label: "Gateway",
                help: "Next hop IPv6 address.",
                kind: "ipv6",
                level: "advanced",
              },
              {
                name: "metric",
                label: "Metric",
                help: "Lower numbers are tried first.",
                kind: "int",
                default: "0",
                level: "advanced",
              },
              {
                name: "disabled",
                label: "Disabled",
                help: "Keep the route but stop using it.",
                kind: "bool",
                default: "0",
                options: ["0", "1"],
                words: { "0": "No", "1": "Yes" },
                level: "advanced",
              },
            ],
          },
          {
            page: "routes",
            package: "network",
            type: "rule",
            label: "IPv4 routing rules",
            singular: "rule",
            help: "Choose which routing table a packet uses.",
            can_add: true,
            can_delete: true,
            ordered: true,
            title_from: "lookup",
            level: "advanced",
            options: [
              {
                name: "in",
                label: "From interface",
                help: "Packets arriving on this interface.",
                kind: "enum",
                ref: "network/interface",
                level: "advanced",
              },
              {
                name: "out",
                label: "To interface",
                help: "Packets leaving on this interface.",
                kind: "enum",
                ref: "network/interface",
                level: "advanced",
              },
              {
                name: "src",
                label: "Source address",
                help: "Source address or network to match.",
                kind: "string",
                level: "advanced",
              },
              {
                name: "dest",
                label: "Destination address",
                help: "Destination address or network to match.",
                kind: "string",
                level: "advanced",
              },
              {
                name: "lookup",
                label: "Routing table",
                help: "Table to use, for example main.",
                kind: "string",
                required: true,
                default: "main",
                level: "advanced",
              },
              {
                name: "priority",
                label: "Priority",
                help: "Lower numbers are checked first.",
                kind: "int",
                default: "1000",
                level: "advanced",
              },
              {
                name: "disabled",
                label: "Disabled",
                help: "Keep the rule but stop using it.",
                kind: "bool",
                default: "0",
                options: ["0", "1"],
                words: { "0": "No", "1": "Yes" },
                level: "advanced",
              },
            ],
          },
          {
            page: "firewall",
            package: "firewall",
            type: "redirect",
            label: "Port forwards",
            singular: "port forward",
            help: "Send a port from the internet to a device on your network.",
            can_add: true,
            can_delete: true,
            ordered: true,
            title_from: "name",
            level: "advanced",
            options: [
              {
                name: "name",
                label: "Name",
                help: "Short plain name, for example Game server.",
                kind: "string",
                required: true,
                placeholder: "Game server",
                level: "advanced",
              },
              {
                name: "proto",
                label: "Protocol",
                help: "Protocol this forward accepts.",
                kind: "enum",
                default: "tcp",
                options: ["tcp", "udp", "tcp udp"],
                words: { tcp: "TCP", udp: "UDP", "tcp udp": "TCP and UDP" },
                level: "advanced",
              },
              {
                name: "src",
                label: "From zone",
                help: "Zone the traffic arrives from, usually wan.",
                kind: "enum",
                ref: "firewall/zone",
                default: "wan",
                level: "advanced",
              },
              {
                name: "src_dport",
                label: "External port",
                help: "Port on the internet side: one port (25565) or a range (8000-8010).",
                kind: "portRange",
                required: true,
                placeholder: "25565",
                level: "advanced",
              },
              {
                name: "dest",
                label: "To zone",
                help: "Zone of the device inside your network, usually lan.",
                kind: "enum",
                ref: "firewall/zone",
                default: "lan",
                level: "advanced",
              },
              {
                name: "dest_ip",
                label: "Device address",
                help: "IPv4 address of the device that receives the traffic.",
                kind: "ipv4",
                required: true,
                placeholder: "192.168.1.50",
                level: "advanced",
              },
              {
                name: "dest_port",
                label: "Device port",
                help: "Port on the device. Leave empty to use the external port.",
                kind: "portRange",
                level: "advanced",
              },
              {
                name: "enabled",
                label: "Enabled",
                help: "Turn the forward off without deleting it.",
                kind: "bool",
                default: "1",
                options: ["0", "1"],
                words: { "0": "Off", "1": "On" },
                level: "advanced",
              },
            ],
          },
        ],
      } satisfies T.DeviceSettingsSchema),
    ];
  if (p === "/api/wifi/calibration") {
    if (method === "GET") return [200, calibration];
    if (method === "POST") {
      const id = String(body?.room_id ?? "");
      const c = calibration.find((x) => x.room_id === id);
      if (c) {
        c.samples = Math.min(30, c.samples + 1);
        c.ready = c.samples >= 3;
      } else {
        const room = floor.rooms.find((x) => x.id === id);
        calibration.push({
          room_id: id,
          room_name: room?.name ?? id,
          samples: 1,
          last_at: now(),
          ready: false,
        });
      }
      return [
        200,
        {
          saved: true,
          access_points: [
            { name: "Hallway AP", status: "heard", dbm: -52 },
            { name: "Office AP", status: "heard", dbm: -68 },
          ],
        },
      ];
    }
    if (method === "DELETE") {
      const id = new URLSearchParams(path.split("?")[1] ?? "").get("room_id");
      calibration = calibration.filter((x) => x.room_id !== id);
      return [200, { ok: true }];
    }
  }
  if (p === "/api/feature-gates" && method === "GET")
    return [
      200,
      {
        vlan2: false,
        ap_only: demoHas("sweep"),
        guest_bot_create: true,
        led_status: true,
        geo_block: demoHas("geo-block"),
      },
    ];
  if (p === "/api/geo/countries" && method === "GET")
    return [
      200,
      {
        countries: demoGeoCountries,
        attribution: demoGeoAttribution,
        attribution_url: demoGeoAttributionURL,
        source: demoGeoSource,
      } satisfies T.GeoCountriesView,
    ];
  if (p === "/api/geo/blocks" && method === "GET")
    return [
      200,
      {
        available: true,
        router_id: "d1",
        router_name: "Main router",
        blocks: demoGeoBlocks,
        attribution: demoGeoAttribution,
        attribution_url: demoGeoAttributionURL,
        source: demoGeoSource,
      } satisfies T.GeoBlocksView,
    ];
  if (p === "/api/geo/blocks/preview" && method === "POST") {
    const code = String(body?.country_code ?? "").toUpperCase();
    const country = demoGeoByCode.get(code);
    if (!country) return [400, { error: "unknown country code" }];
    const block = Boolean(body?.block);
    const already = demoGeoBlocks.some((b) => b.country_code === code);
    if (block && already) return [409, { error: `${country.name} is already blocked` }];
    if (!block && !already) return [409, { error: `${country.name} is not blocked` }];
    const activeAfter = demoGeoBlocks.map((b) => b.country_code).filter((c) => block || c !== code);
    if (block) activeAfter.push(code);
    activeAfter.sort();
    const cidrCount = code === "US" ? 156442 : code === "CN" ? 8010 : code === "KP" ? 11 : 1200;
    const rulesetBytes = cidrCount * 23;
    const warnings = block
      ? [
          `Blocking ${country.name} can break apps and websites whose CDN, VPN or shared-hosting IP addresses are in that country, even when the app itself is not from there.`,
          `Existing connections to addresses in ${country.name} stop working immediately.`,
          "The router itself is not blocked; only traffic forwarded from your devices is filtered.",
          "IPv4 only: IPv6 destinations are not blocked in this version.",
          "Runtime only: the rules live in the router's memory and are lost on reboot. Use Re-apply after a reboot.",
          "If flow offloading is on, established connections may bypass the block until they close.",
          ...(cidrCount > 10000
            ? [
                `This country has ${cidrCount.toLocaleString()} IPv4 ranges (about ${Math.ceil(rulesetBytes / 1024)} KB of rules). Small routers may take longer to apply it or run low on memory.`,
              ]
            : []),
        ]
      : [
          `Traffic to ${country.name} will be allowed again. Existing connections were not kept and must reconnect.`,
          "Runtime only: the rules live in the router's memory and are lost on reboot. Use Re-apply after a reboot.",
        ];
    return [
      200,
      {
        country_code: code,
        country_name: country.name,
        block,
        cidr_count: cidrCount,
        ruleset_bytes: rulesetBytes,
        active_after: activeAfter,
        warnings,
        requires_ack: block,
        attribution: demoGeoAttribution,
        attribution_url: demoGeoAttributionURL,
        source: demoGeoSource,
      } satisfies T.GeoBlockPreview,
    ];
  }
  if (p === "/api/geo/blocks/apply" && method === "POST") {
    const code = String(body?.country_code ?? "").toUpperCase();
    const country = demoGeoByCode.get(code);
    if (!country) return [400, { error: "unknown country code" }];
    const block = Boolean(body?.block);
    if (block && !body?.acknowledge)
      return [
        400,
        {
          error:
            "acknowledge that blocking a country can break apps whose CDN IPs are in that country",
        },
      ];
    if (block) {
      if (!demoGeoBlocks.some((b) => b.country_code === code)) {
        demoGeoBlocks = [
          ...demoGeoBlocks,
          {
            country_code: code,
            country_name: country.name,
            created_at: now(),
            created_by_name: "demo",
            applied_at: now(),
          },
        ];
      }
    } else {
      demoGeoBlocks = demoGeoBlocks.filter((b) => b.country_code !== code);
    }
    const detail = block
      ? `applied 1 country to the router`
      : "country block rules removed from the router";
    return [
      200,
      {
        detail,
        blocks: {
          available: true,
          router_id: "d1",
          router_name: "Main router",
          blocks: demoGeoBlocks,
          attribution: demoGeoAttribution,
          attribution_url: demoGeoAttributionURL,
          source: demoGeoSource,
        },
      } satisfies T.GeoBlockResult,
    ];
  }
  if (p === "/api/geo/blocks/reapply" && method === "POST") {
    const detail =
      demoGeoBlocks.length === 0
        ? "country block rules removed from the router"
        : `applied ${demoGeoBlocks.length} ${demoGeoBlocks.length === 1 ? "country" : "countries"} to the router`;
    return [
      200,
      {
        detail,
        blocks: {
          available: true,
          router_id: "d1",
          router_name: "Main router",
          blocks: demoGeoBlocks,
          attribution: demoGeoAttribution,
          attribution_url: demoGeoAttributionURL,
          source: demoGeoSource,
        },
      } satisfies T.GeoBlockResult,
    ];
  }
  // ?sweep previews the AP-only ping sweep table (full MAC, maker, known name).
  if (p === "/api/ipam/sweep" && method === "POST")
    return [
      200,
      {
        subnet: body?.subnet ?? "192.168.1.0/24",
        device_id: body?.device_id ?? "d2",
        addresses: [
          {
            ip: "192.168.1.1",
            mac: "d6:cd:9a:41:07:12",
            mac_hint: "d6:cd:9a:••:••:••",
            private: true,
            name: "Router",
          },
          {
            ip: "192.168.1.6",
            mac: "60:be:b4:2a:90:c3",
            mac_hint: "60:be:b4:••:••:••",
            vendor: "Apple",
            name: "Mia's iPhone",
          },
          {
            ip: "192.168.1.12",
            mac: "02:4b:19:7e:d0:55",
            mac_hint: "02:4b:19:••:••:••",
            private: true,
          },
          {
            ip: "192.168.1.47",
            mac: "f6:94:1f:08:aa:31",
            mac_hint: "f6:94:1f:••:••:••",
            private: true,
          },
          {
            ip: "192.168.1.100",
            mac: "bc:24:11:5d:2e:9a",
            mac_hint: "bc:24:11:••:••:••",
            vendor: "Proxmox",
            name: "openmanage",
          },
          { ip: "192.168.1.149", mac: "10:66:6a:c3:51:0e", mac_hint: "10:66:6a:••:••:••" },
          {
            ip: "192.168.1.215",
            mac: "00:04:4b:19:8c:70",
            mac_hint: "00:04:4b:••:••:••",
            vendor: "NVIDIA",
            name: "Living room TV",
          },
          {
            ip: "192.168.1.222",
            mac: "dc:a6:32:b1:4f:08",
            mac_hint: "dc:a6:32:••:••:••",
            vendor: "Raspberry Pi",
          },
        ],
      },
    ];
  if (p === "/api/guest-network/preview" && method === "POST")
    return [
      200,
      {
        ready: true,
        read_only: true,
        steps: [
          { kind: "router", text: "Add the guest network and its firewall on the router." },
          { kind: "path_test", text: "Test that guest traffic reaches each access point." },
        ],
        skipped: [],
      },
    ];
  if (p === "/api/guest-bot/networks" && method === "GET") return [200, []];
  if (p === "/api/guest-bot/devices" && method === "GET")
    return [
      200,
      [{ device_id: "d1", device_name: "Main Router", role: "router", allow_create: false }],
    ];
  if (p === "/api/guest-bot/devices" && method === "PUT") return [200, body ?? {}];
  if (p === "/api/guest-bot" && method === "GET")
    return [200, { killed: false, enabled_destinations: 0, allowed_chats: 0, running_pollers: 0 }];
  if (/^\/api\/bot-chats\/[^/]+$/.test(p) && method === "GET") return [200, []];

  if (p === "/api/ipam/pool-suggestions")
    return [
      200,
      {
        suggestions: [
          {
            device_id: "d1",
            device_name: "Main router",
            interface: "lan",
            cidr: "192.168.1.0/24",
            status: "suggest",
            current: { start: "192.168.1.100", end: "192.168.1.249", size: 150 },
            suggested: { start: "192.168.1.100", end: "192.168.1.119", size: 20 },
            start_offset: 100,
            limit: 20,
            leases: 3,
            fixed: 4,
            why: [
              "3 devices have a lease now. The pool has room for 20, so there are spare addresses.",
            ],
            conflicts: [],
            impact: [],
          },
        ],
      } satisfies { suggestions: T.PoolSuggestion[] },
    ];
  if (p === "/api/ipam/queue") {
    const conflicts = ipam.conflicts.filter((c) => c.severity !== "note");
    const items: Record<string, unknown>[] = conflicts.map((c) => ({
      id: "conflict|" + c.kind + "|" + (c.ip ?? ""),
      source: "conflict",
      severity: c.severity,
      title: "Conflict" + (c.ip ? ": " + c.ip : ""),
      message: c.message,
      conflict: c,
    }));
    items.push(
      {
        id: "dhcp|d1|no_name|192.168.1.40",
        source: "dhcp",
        severity: "advice",
        title: "192.168.1.40 has no name",
        message: "This reservation has no name. A name makes it easy to find later.",
        device_id: "d1",
        card: {
          kind: "no_name",
          title: "192.168.1.40 has no name",
          message: "This reservation has no name. A name makes it easy to find later.",
          ip: "192.168.1.40",
          fixes: [
            {
              label: "Add a name",
              op: "edit",
              section: "cfg0a1b2c",
              ip: "192.168.1.40",
              needs_name: true,
            },
          ],
        },
      },
      {
        id: "pool|d1|lan",
        source: "pool",
        severity: "advice",
        title: "DHCP pool on Main router (192.168.1.0/24)",
        message: "A different pool would fit your devices better.",
        device_id: "d1",
        pool: {
          device_id: "d1",
          device_name: "Main router",
          interface: "lan",
          cidr: "192.168.1.0/24",
          status: "suggest",
          current: { start: "192.168.1.100", end: "192.168.1.249", size: 150 },
          suggested: { start: "192.168.1.100", end: "192.168.1.119", size: 20 },
          start_offset: 100,
          limit: 20,
          leases: 3,
          fixed: 4,
          why: ["3 devices have a lease now. The pool has room for 20."],
          conflicts: [],
          impact: [],
        },
      },
    );
    return [200, { items, count: items.length }];
  }
  if (p === "/api/ipam/free")
    return [200, { ip: null, reason: "No free address in the demo." } satisfies T.IpamFree];
  m = p.match(/^\/api\/devices\/([^/]+)\/router-setup-probe$/);
  if (m && method === "POST" && demoHas("ob3-router")) {
    const dev = devices.find((x) => x.id === m![1]);
    const replace = demoHas("ob3-router=replace");
    const probeFail = demoHas("ob3-router=probe-fail");
    const wan = demoHas("ob3-router=wan-down") ? "pppoe" : "dhcp";
    const backupOk = !replace || demoRouterBackupVerified;
    const blocked: string[] = [];
    if (replace && !backupOk) {
      blocked.push("Take a verified backup before replacing a router that is already in use.");
    }
    return [
      200,
      {
        role: "router",
        mode: replace ? "adopt" : "fresh",
        wan_type: wan,
        wan_username: wan === "pppoe" ? "home@provider.example" : undefined,
        lan_address: dev?.address ?? "192.168.1.1",
        lan_netmask: "255.255.255.0",
        dhcp_start: "100",
        dhcp_limit: "150",
        suggested_address: "192.168.1.1",
        suggested_netmask: "255.255.255.0",
        suggested_dhcp_start: "100",
        suggested_dhcp_limit: "100",
        backup_verified: backupOk,
        first_contact: !probeFail,
        first_contact_detail: probeFail
          ? `The device did not answer at ${dev?.address ?? "192.168.1.1"}. Check that it is plugged in and reachable.`
          : undefined,
        blocked,
        notes: [],
      } satisfies T.RouterSetupProbe,
    ];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/setup-apply$/);
  if (m && method === "POST") {
    const dev = devices.find((x) => x.id === m![1]);
    if (dev?.role === "router" && demoHas("ob3-router")) {
      const id = m[1];
      const run: T.SetupRunRecord = {
        id: demoRouterSetupNextId++,
        device_id: id,
        status: "done",
        detail: "The router is set up. The device password was shown once.",
        stages: [
          { name: "Device and radios", status: "applied", detail: "" },
          { name: "Wi-Fi networks", status: "applied", detail: "" },
          { name: "Internet and home network", status: "applied", detail: "" },
          { name: "Check", status: "applied", detail: "The device matches the plan." },
          {
            name: "Device password",
            status: "applied",
            detail: "The device password is set. It is shown once and never stored.",
          },
        ],
        created_at: now(),
        finished_at: now(),
      };
      demoRouterSetupRuns.set(id, [run, ...(demoRouterSetupRuns.get(id) ?? [])]);
      const hasPass = Boolean(body?.passphrase);
      return [
        202,
        {
          run,
          passphrase:
            demoHas("ob3-router=no-radios") || hasPass ? undefined : "DemoRouterWifiKey73X",
          device_password: demoHas("ob3-router=replace") ? undefined : "Rm9kQp7Tx3VnL2Wb8Yz4",
        } satisfies T.RouterSetupApplyResponse,
      ];
    }
    return [
      202,
      {
        run: {
          id: 1,
          status: "done",
          detail: "The access point is set up.",
          stages: [
            { name: "Device and radios", status: "applied", detail: "" },
            { name: "Wi-Fi networks", status: "applied", detail: "" },
            { name: "Network address", status: "skipped", detail: "nothing to change" },
            { name: "Check", status: "applied", detail: "The device matches the plan." },
          ],
        },
        passphrase: "Demo7Wifi2PassKeyXy3",
      },
    ];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/setup-runs$/);
  if (m) {
    if (demoHas("ob3-router=applying")) {
      return [
        200,
        [
          {
            id: 99,
            device_id: m[1],
            status: "applying",
            detail: "",
            stages: [
              { name: "Device and radios", status: "applied", detail: "" },
              { name: "Wi-Fi networks", status: "applying", detail: "Applying settings" },
              { name: "Internet and home network", status: "waiting", detail: "" },
              { name: "Check", status: "waiting", detail: "" },
            ],
          },
        ] satisfies T.SetupRunRecord[],
      ];
    }
    return [200, demoRouterSetupRuns.get(m[1]) ?? []];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/setup-plan$/);
  if (m && method === "POST") {
    const id = m[1];
    const dev = devices.find((x) => x.id === id);
    if (dev?.role === "router" && demoHas("ob3-router")) {
      const replace = demoHas("ob3-router=replace");
      const noRadios = demoHas("ob3-router=no-radios");
      const wanType = body?.wan_type ?? "dhcp";
      const items = [
        ...(wanType === "pppoe"
          ? [
              {
                key: "network.wan.proto",
                group: "Internet",
                label: "Internet type",
                before: "dhcp",
                after: "pppoe",
                reason: "Your provider uses a login.",
              },
              ...(body?.wan_username
                ? [
                    {
                      key: "network.wan.username",
                      group: "Internet",
                      label: "Login name",
                      before: "",
                      after: String(body.wan_username),
                      reason: "From your provider.",
                    },
                  ]
                : []),
              {
                key: "network.wan.password",
                group: "Internet",
                label: "Login password",
                before: "",
                after: "set from the sealed path when you apply",
                reason: "From your provider; never kept in the plan.",
                sealed: true,
              },
            ]
          : wanType === "static"
            ? []
            : [
                {
                  key: "network.wan.proto",
                  group: "Internet",
                  label: "Internet type",
                  before: "dhcp",
                  after: "dhcp",
                  reason: "Automatic: the provider hands out the address.",
                },
              ]),
        {
          key: "network.lan.ipaddr",
          group: "Home network",
          label: "Router address",
          before: dev.address,
          after: String(body?.address || dev.address),
          reason: "From your address plan.",
        },
        {
          key: "dhcp.lan.limit",
          group: "Home network",
          label: "Addresses handed out",
          before: "150",
          after: String(body?.dhcp_limit || "100"),
          reason: "From the address pool suggestion.",
        },
        {
          key: "network.globals.packet_steering",
          group: "Speed",
          label: "Spread network work over cores",
          before: "0",
          after: "1",
          reason: "Faster routing on devices with more than one core.",
        },
        ...(!noRadios
          ? [
              {
                key: "wireless.radio0.channel",
                group: "Wi-Fi radio radio0",
                label: "Channel",
                before: "0",
                after: "36",
                reason: "A channel without radar rules (no DFS), so clients are not dropped.",
              },
              {
                key: "wireless.default_radio0.ssid",
                group: "Wi-Fi network default_radio0",
                label: "Network name",
                before: "OpenWrt",
                after: String(body?.ssid || "HomeWiFi"),
                reason: "The name your devices will see.",
              },
              {
                key: "wireless.default_radio0.key",
                group: "Wi-Fi network default_radio0",
                label: "Password",
                before: "",
                after: "set from the sealed path when you apply",
                reason: "Generated and shown once, or typed by you; never kept in the plan.",
                sealed: true,
              },
            ]
          : []),
        {
          key: "system.@system[0].hostname",
          group: "System",
          label: "Device name",
          before: "OpenWrt",
          after: String(body?.name || dev.name),
          reason: "Becomes the host name and the room label.",
        },
      ];
      const needs = [
        ...(wanType === "static" ? ["static_wan"] : []),
        ...(wanType === "pppoe" && !body?.wan_username ? ["pppoe_username"] : []),
      ];
      return [
        200,
        {
          plan: {
            role: "router",
            mode: replace ? "adopt" : "fresh",
            items,
            skipped: noRadios
              ? [{ label: "Wi-Fi radios", reason: "This device has no Wi-Fi radio." }]
              : [],
            needs,
            blocked: [],
            notes: [
              "The device password is made at apply time and shown once.",
              ...(wanType === "static"
                ? [
                    "Fixed address: ask for the address, mask, gateway and DNS before this can be planned.",
                  ]
                : []),
            ],
            kept: [
              {
                label: "Firewall defaults and SSH on the home network only",
                reason: "Nothing is opened to the internet.",
              },
            ],
          },
          conflicts: [],
        },
      ];
    }
    return [
      200,
      {
        plan: {
          role: "ap",
          mode: "fresh",
          items: [
            {
              key: "country",
              group: "Wi-Fi",
              label: "Country",
              before: "",
              after: "GB",
              reason: "Sets legal channels and power.",
            },
            {
              key: "ch24",
              group: "Wi-Fi",
              label: "2.4 GHz channel",
              before: "auto",
              after: "1 (20 MHz)",
              reason: "Channels 1, 6 and 11 do not overlap.",
            },
            {
              key: "ch5",
              group: "Wi-Fi",
              label: "5 GHz channel",
              before: "auto",
              after: "36 (80 MHz)",
              reason: "A channel with no radar rules, so no sudden channel changes.",
            },
            {
              key: "dhcp",
              group: "Network",
              label: "DHCP server",
              before: "on",
              after: "off",
              reason: "Your router hands out addresses; two servers cause clashes.",
            },
            {
              key: "key",
              group: "Wi-Fi",
              label: "Wi-Fi password",
              before: "",
              after: "",
              reason: "Never shown in a plan.",
              sealed: true,
            },
          ],
          skipped: [],
          needs: [],
          blocked: [],
          notes: ["Nothing is changed until you apply."],
          kept: [],
        },
        conflicts: [],
        profile: { SSIDs: ["Home"], Country: "GB", Encryption: "psk2", Roaming11r: false },
      },
    ];
  }
  if (p === "/api/first-contact/plan" && method === "POST") {
    const isRouter = body?.role === "router";
    const lines = isRouter
      ? [
          "uci set network.lan.netmask='255.255.255.0'",
          "uci set network.lan.ipaddr='192.168.10.1'",
          "uci commit network",
        ]
      : [
          "uci set dhcp.lan.ignore='1'",
          "uci set network.lan.gateway='192.168.1.1'",
          "uci set network.lan.ipaddr='192.168.1.20'",
          "uci commit network",
        ];
    const targetAddr = isRouter
      ? String(body?.address || (demoHas("ob3-router=prep-cmd") ? "192.168.10.1" : "192.168.1.1"))
      : "192.168.1.20";
    const needsCommand = !isRouter || targetAddr !== "192.168.1.1";
    const luciPaths = ["23.05", "24.10", "25.12"].map((version) => ({
      version,
      verified: false,
      steps: [
        "Open http://192.168.1.1 in a browser.",
        "Click System, then Startup, then Local Startup.",
      ],
    }));
    if (demoHas("ap_only") && body?.role !== "router") {
      firstContactFindPolls = 0;
      const runId = "11111111-2222-3333-4444-555566667777";
      const wantMode: T.FirstContactAddressMode =
        body?.address_mode === "static" ? "static" : "follow";
      const disconnect: T.FirstContactDisconnect = demoHas("ao_disconnect=unknown")
        ? "unknown"
        : demoHas("ao_disconnect=no")
          ? "no"
          : "yes";
      if (wantMode === "follow") {
        const followLines = [
          "uci set dhcp.lan.ignore='1'",
          "uci set dhcp.lan.dhcpv6='disabled'",
          "uci set dhcp.lan.ra='disabled'",
          "uci set dhcp.lan.ndp='disabled'",
          'umask 077; f=/etc/dropbear/authorized_keys; mkdir -p /etc/dropbear; touch "$f"; chmod 600 "$f"; grep -qxF "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDemoSetupKeyOnlyNotReal openmanage" "$f" || printf "%s\\n" "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDemoSetupKeyOnlyNotReal openmanage" >> "$f"',
          "uci set network.lan.hostname='OM-AP-111111'",
          "uci set network.lan.proto='dhcp'",
          "uci -q delete network.lan.ipaddr",
          "uci -q delete network.lan.netmask",
          "uci -q delete network.lan.gateway",
          "uci -q delete network.lan.dns",
          "uci -q delete network.lan.ip6assign",
          "uci commit dhcp",
          "uci commit network",
          'echo "Done. Unplug me and plug me into your router."',
          "(sleep 2; /etc/init.d/odhcpd restart; /etc/init.d/network restart) >/dev/null 2>&1 &",
        ];
        return [
          200,
          {
            role: "ap",
            address: "",
            netmask: "",
            gateway: "",
            subnet: "",
            subnets: [],
            needs_command: true,
            ssh_command: "ssh root@192.168.1.1 '" + followLines.join("; ") + "'",
            block: followLines.join("\n"),
            undo_command:
              "ssh root@192.168.1.1 'uci set network.lan.proto=static; uci set network.lan.ipaddr=192.168.1.1; uci commit network'",
            luci_paths: luciPaths,
            pc_warning: disconnect === "yes",
            notes: [
              "The new device will get its address from your router. No reservation is needed.",
              "Plug it into a LAN port, not the Internet (WAN) port.",
            ],
            address_mode: "follow",
            setup_run_id: runId,
            expires_at: new Date(Date.now() + 3600000).toISOString(),
            pc_needs_disconnect: disconnect,
          } satisfies T.FirstContactPlan,
        ];
      }
      return [
        200,
        {
          role: "ap",
          address: "192.168.1.20",
          netmask: "255.255.255.0",
          gateway: "192.168.1.1",
          subnet: "192.168.1.0/24",
          subnets: ["192.168.1.0/24"],
          needs_command: true,
          ssh_command: "ssh root@192.168.1.1 '" + lines.join("; ") + "'",
          block: lines.join("\n"),
          undo_command:
            "ssh root@192.168.1.1 'uci set network.lan.ipaddr=192.168.1.1; uci commit network'",
          luci_paths: luciPaths,
          pc_warning: true,
          notes: [],
          address_mode: "static",
          setup_run_id: runId,
          expires_at: new Date(Date.now() + 3600000).toISOString(),
          pc_needs_disconnect: disconnect,
        } satisfies T.FirstContactPlan,
      ];
    }
    return [
      200,
      {
        role: isRouter ? "router" : "ap",
        address: targetAddr,
        netmask: "255.255.255.0",
        gateway: isRouter ? undefined : "192.168.1.1",
        subnet: isRouter && targetAddr === "192.168.10.1" ? "192.168.10.0/24" : "192.168.1.0/24",
        subnets: ["192.168.1.0/24"],
        needs_command: needsCommand,
        ssh_command: needsCommand ? "ssh root@192.168.1.1 '" + lines.join("; ") + "'" : undefined,
        block: needsCommand ? lines.join("\n") : undefined,
        undo_command:
          "ssh root@192.168.1.1 'uci set network.lan.ipaddr=192.168.1.1; uci commit network'",
        luci_paths: luciPaths,
        pc_warning: needsCommand,
        notes: needsCommand
          ? []
          : ["This device can stay at 192.168.1.1. No command is needed; add it as it is."],
      },
    ];
  }
  if (
    (p === "/api/first-contact/find" || p === "/api/first-contact/adopt") &&
    !demoHas("ap_only")
  ) {
    return [404, { error: "Not available" }];
  }
  if (p === "/api/first-contact/find" && method === "POST" && demoHas("ap_only")) {
    const hit1: T.FirstContactFoundDevice = {
      address: "192.168.1.37",
      mac: "d8:47:32:aa:bb:cc",
      hostname: "OM-AP-111111",
      model: "TP-Link Archer AX23",
      host_key_fingerprint: "SHA256:9fK3vX2pLm8qRt4wYz1bN6cD5eH7jM0aQs8uW3xZ2yE",
    };
    const hit2: T.FirstContactFoundDevice = {
      address: "192.168.1.42",
      mac: "9c:a2:f4:11:22:33",
      hostname: "OM-AP-222222",
      model: "GL.iNet GL-MT3000",
      host_key_fingerprint: "SHA256:4bR8tY1qWn5zKm9vCx3pL7dF2hJ6sA0eGu4iO8wV1kM",
    };
    if (demoHas("ao_find=none")) {
      return [
        200,
        {
          found: [],
          scanned: 254,
          done: true,
          fallback: "type_address",
        } satisfies T.FirstContactFindResult,
      ];
    }
    if (demoHas("ao_find=need_subnet") && !body?.subnet) {
      return [
        200,
        {
          found: [],
          scanned: 0,
          done: true,
          fallback: "need_subnet",
        } satisfies T.FirstContactFindResult,
      ];
    }
    if (demoHas("ao_find=two")) {
      return [
        200,
        {
          found: [hit1, hit2],
          scanned: 254,
          done: true,
        } satisfies T.FirstContactFindResult,
      ];
    }
    if (demoHas("ao_find=slow")) {
      firstContactFindPolls++;
      if (firstContactFindPolls < 2) {
        return [
          200,
          {
            found: [],
            scanned: 64,
            done: false,
          } satisfies T.FirstContactFindResult,
        ];
      }
    }
    return [
      200,
      {
        found: [hit1],
        scanned: 254,
        done: true,
      } satisfies T.FirstContactFindResult,
    ];
  }
  if (p === "/api/first-contact/adopt" && method === "POST" && demoHas("ap_only")) {
    const second = body?.mac === "9c:a2:f4:11:22:33";
    const dev = mk(
      second ? "d-ap-new-2" : "d-ap-new",
      second ? "OM-AP-222222" : "OM-AP-111111",
      second ? "192.168.1.42" : "192.168.1.37",
      second ? "GL.iNet GL-MT3000" : "TP-Link Archer AX23",
      "OpenWrt 24.10.4",
      "online",
      "access_point",
    );
    if (!devices.some((x) => x.id === dev.id)) devices = [dev, ...devices];
    const res: T.FirstContactAdoptResult = demoHas("ao_adopt_warn")
      ? {
          ...dev,
          warning:
            "Could not verify removal of the temporary setup key from /etc/dropbear/authorized_keys.",
        }
      : dev;
    return [201, res];
  }
  if (p === "/api/first-contact/check" && method === "POST")
    return [
      200,
      {
        ok: true,
        steps: [{ key: "ssh", label: "The device answers at 192.168.1.20 (SSH)", ok: true }],
      },
    ];
  if (p === "/api/ipam/plan/auto") return [200, { rules: [], changes: [], daily_cap: 5 }];
  if (p === "/api/dns-server") {
    if (method === "PUT") {
      const url = String(body?.url ?? "");
      demoDnsServer = url
        ? { configured: true, url, username: String(body?.username ?? ""), names: 240 }
        : { configured: false, url: "", username: "" };
    }
    return [200, demoDnsServer];
  }
  if (p === "/api/monitoring/settings") {
    if (method === "PUT") {
      Object.assign(settings, body ?? {});
      return [200, settings];
    }
    return [200, settings];
  }
  if (p === "/api/monitoring/history") return [200, history()];
  if (p === "/api/audit") return [200, audit];
  if (p === "/api/auth/totp") return [200, { enabled: false, recovery_left: 0 }];
  if (p === "/api/auth/totp/setup")
    return [
      200,
      {
        secret: "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP",
        uri: "otpauth://totp/OpenManage:demo?secret=JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP",
        qr_svg:
          '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 8 8"><rect width="8" height="8" fill="#fff"/><path d="M1 1h2v2H1zM5 1h2v2H5zM1 5h2v2H1zM4 4h1v1H4zM6 5h1v2H6z"/></svg>',
      },
    ];
  if (p === "/api/auth/totp/enable")
    return [
      200,
      { recovery_codes: ["k3m9-x2pq", "a8d4-n7wz", "q5r2-t9bc", "h6j1-v4yf", "c2s8-m3ld"] },
    ];
  if (p === "/api/api-tokens") {
    if (method === "POST") return [200, { token: "omt_" + "9f2c4a7e".repeat(8), record: {} }];
    return [
      200,
      [
        {
          id: "t1",
          name: "Home Assistant",
          created_at: ago(4000),
          expires_at: now(),
          last_used_at: ago(3),
          last_used_ip: "192.168.1.50",
        },
        {
          id: "t2",
          name: "Grafana",
          created_at: ago(900),
          expires_at: now(),
          last_used_at: null,
          last_used_ip: null,
        },
      ],
    ];
  }
  if (p === "/api/users") return [200, users];
  if (p === "/api/wifi-clients") return [200, clients];
  if (p === "/api/network-state")
    return [
      200,
      {
        generated_at: now(),
        state_version: 1,
        read_at: new Date(Date.now() - 2 * 60000).toISOString(),
        read_source: "refresh",
        network_mode: "router",
        router_kind: "unknown",
        devices: devices.map(withDemoTemp),
        clients,
        user_facts: [],
      },
    ];
  if (p === "/api/device-changes")
    return [
      200,
      {
        changes: [
          {
            id: 2,
            device_id: devices[0]?.id ?? "",
            device_name: devices[0]?.name ?? "Device",
            summary: "New Wi-Fi network Garden",
            source: "outside_change",
            outside: true,
            reviewed: false,
            at: new Date(Date.now() - 20 * 60000).toISOString(),
          },
          {
            id: 1,
            device_id: devices[0]?.id ?? "",
            device_name: devices[0]?.name ?? "Device",
            summary: "Channel 36 → 44",
            source: "apply",
            outside: false,
            reviewed: true,
            at: new Date(Date.now() - 5 * 3600000).toISOString(),
          },
        ],
      },
    ];
  if (method === "POST" && /^\/api\/devices\/[^/]+\/changes\/keep$/.test(p))
    return [200, { acknowledged: 1 }];
  if (p === "/api/network-state/version") return [200, { state_version: 1 }];
  if (
    method === "POST" &&
    (p === "/api/network-state/refresh" || /^\/api\/devices\/[^/]+\/refresh$/.test(p))
  )
    return [200, { state_version: 1, devices: [] }];
  if (method === "GET" && /^\/api\/wifi-clients\/[^/]+\/sites$/.test(p)) {
    const id = p.split("/")[3] ?? "";
    const excluded = demoSiteExcluded.has(id);
    const sites = [
      ["youtube.com", 3.1, 0.05],
      ["netflix.com", 2.4, 0.03],
      ["google.com", 0.6, 0.12],
      ["icloud.com", 0.4, 0.2],
      ["spotify.com", 0.3, 0.01],
      ["Google server", 0.2, 0.02, "owner", 4],
      ["Unnamed addresses", 0.1, 0.01, "unnamed", 3],
      ["Fastly server", 0, 0, "owner", 1],
    ];
    return [
      200,
      {
        client_id: id,
        days: 1,
        enabled: true,
        excluded,
        names_from: "router_log",
        uncounted: "offload",
        sites:
          excluded || demoSitesCleared
            ? []
            : sites.map(([site, down, up, kind, addresses]) => ({
                site,
                kind: kind ?? "name",
                addresses,
                down_bytes: Math.round(Number(down) * 1024 ** 3),
                up_bytes: Math.round(Number(up) * 1024 ** 3),
              })),
      },
    ];
  }
  if (method === "PUT" && /^\/api\/wifi-clients\/[^/]+\/sites\/exclude$/.test(p)) {
    const id = p.split("/")[3] ?? "";
    if (body?.excluded) demoSiteExcluded.add(id);
    else demoSiteExcluded.delete(id);
    return [200, { client_id: id, excluded: Boolean(body?.excluded) }];
  }
  if (method === "DELETE" && p === "/api/usage/sites") {
    demoSitesCleared = true;
    return [200, { cleared: true }];
  }
  if (method === "POST" && /^\/api\/wifi-clients\/[^/]+\/kick$/.test(p)) {
    const ban = Number(body?.ban_seconds ?? 0);
    if (!Number.isInteger(ban) || ban < 0 || ban > 3600)
      return [400, { error: "ban_seconds must be 0 to 3600" }];
    return [200, { kicked: true, device_id: "d2", ban_seconds: ban }];
  }
  if (/^\/api\/wifi-clients\/[^/]+\/signal$/.test(p)) {
    const week = path.includes("range=7d");
    const n = week ? 168 : 24;
    const points = Array.from({ length: n }, (_, i) => {
      const dbm = -58 - Math.round(10 * Math.abs(Math.sin(i / 5)));
      return {
        hour: ago((n - i) * 60),
        median_dbm: dbm,
        min_dbm: dbm - 6,
        max_dbm: dbm + 4,
        link_rate_mbps: 866,
        retry_pct: 3 + (i % 4),
        samples: 12,
      };
    });
    return [200, { client_id: "c1", range: week ? "7d" : "24h", points }];
  }
  if (/^\/api\/wifi-clients\/[^/]+\/roams$/.test(p)) {
    return [
      200,
      {
        client_id: "c1",
        window_days: 30,
        excluded: false,
        roam_count: 3,
        roams_per_day: 0.1,
        ping_pong_count: 1,
        drops: 0,
        time_on_ap: [
          { device_id: "d2", device_name: "Living room AP", seconds: 70000 },
          { device_id: "d3", device_name: "Upstairs AP", seconds: 16000 },
        ],
        roams: [
          {
            from_device_id: "d2",
            from_device_name: "Living room AP",
            to_device_id: "d3",
            to_device_name: "Upstairs AP",
            signal_dbm: -67,
            bounce: false,
            at: ago(300),
          },
          {
            from_device_id: "d3",
            from_device_name: "Upstairs AP",
            to_device_id: "d2",
            to_device_name: "Living room AP",
            signal_dbm: -62,
            bounce: true,
            at: ago(1500),
          },
        ],
      },
    ];
  }
  if (/^\/api\/wifi-clients\/[^/]+\/steering$/.test(p)) {
    const row = (min: number, decision: string, signal: number, reason?: string) => ({
      at: ago(min),
      access_point: "Living room AP",
      decision,
      signal_dbm: signal,
      reason,
    });
    return [
      200,
      {
        entries: [
          row(2, "on_5ghz", -52),
          row(3, "accepted", -38),
          row(6, "no_answer", -36),
          row(9, "skipped", -74, "2.4 GHz signal is weak"),
        ],
      },
    ];
  }
  if (/^\/api\/wifi-clients\/[^/]+\/usage$/.test(p)) {
    const gb = 1024 ** 3;
    return [
      200,
      {
        client_id: "c1",
        days: 7,
        enabled: true,
        nlbw_available: true,
        source: "nlbwmon",
        today_down_bytes: 2.1 * gb,
        today_up_bytes: 0.2 * gb,
        total_down_bytes: 14 * gb,
        total_up_bytes: 1.6 * gb,
        peak_hour: ago(600),
        peak_bytes: 1.1 * gb,
        daily: Array.from({ length: 7 }, (_, i) => ({
          day: ago((6 - i) * 1440).slice(0, 10),
          down_bytes: (1 + ((i * 7) % 5)) * 0.8 * gb,
          up_bytes: 0.2 * gb,
        })),
      },
    ];
  }
  if (/^\/api\/wifi-clients\/[^/]+\/diagnosis$/.test(p)) {
    const next: T.DiagVerdict = {
      code: "weak_signal",
      severity: "warning",
      text: "The signal was weak for 4 of 6 connected hours (67%) in the last day.",
      evidence: {
        from: ago(1440),
        to: now(),
        figures: [
          { label: "Weak connected hours", value: 4, unit: "hours" },
          { label: "Connected hours", value: 6, unit: "hours" },
        ],
      },
      action: { kind: "navigate", path: "/wifi", label: "Open Wi-Fi advice" },
    };
    return [
      200,
      {
        client_id: "c1",
        label: "Pixel 8",
        mac_hint: "…:ab",
        device_id: "d3",
        device_name: "Upstairs AP",
        room_name: "Bedroom",
        signal_dbm: -71,
        band: "5 GHz",
        channel: 36,
        confidence: "medium",
        connected_since: ago(180),
        roams_24h: 5,
        ping_pong_24h: 3,
        disconnects_24h: 2,
        roams_7d: 19,
        lease_known: true,
        verdicts: [
          next,
          {
            code: "ping_pong",
            severity: "note",
            text: "It moved back and forth between access points 3 times in the last day. Both access points are probably about equally strong where it sits.",
            evidence: {
              from: ago(1440),
              to: now(),
              figures: [{ label: "Back-and-forth roams", value: 3, unit: "roams" }],
            },
            action: { kind: "navigate", path: "/wifi", label: "Open Wi-Fi advice" },
          },
        ],
        next,
      } satisfies T.ClientDiagnosis,
    ];
  }
  if (p === "/api/wifi-client-events")
    return [
      200,
      clients.slice(0, 3).map((c, i) => ({
        id: i + 1,
        client_id: c.id,
        label: c.label,
        mac_hint: c.mac_hint,
        kind: ["connect", "roam", "disconnect"][i],
        from_device_id: i === 1 ? "d2" : null,
        to_device_id: i < 2 ? "d3" : null,
        signal_dbm: -60,
        at: ago(10 + i * 25),
      })),
    ];
  if (p === "/api/floor-plan") {
    if (method === "PUT") {
      floor = {
        ...floor,
        ...body,
        default_wall: body.default_wall,
        doors: body.doors,
        walls: body.walls,
        loss_overrides: body.loss_overrides,
      };
    }
    return [200, floor];
  }
  if (p === "/api/floor-plan/reach") return [200, demoReach(path)];
  if (p === "/api/floor-plan/reach/readings" && method === "POST")
    return [
      200,
      {
        scan: !!body.scan,
        results: (floor.placements ?? []).map((a: T.FloorPlacement, i: number) => ({
          device_id: a.device_id,
          status: body.scan && i === 1 ? "busy" : "ok",
          heard: body.scan && i === 1 ? 0 : 2,
        })),
      },
    ];
  if (p === "/api/wifi/coverage")
    return [
      200,
      {
        source: "Estimate from calibration samples",
        hints: [
          {
            code: "calibrate",
            room_id: "r3",
            text: "Stand in Bedroom with a tracked device and calibrate the room.",
          },
        ],
        rooms: [
          {
            id: "r1",
            name: "Living room",
            verdict: "good",
            best: { device_id: "d2", name: "Living room AP", median_dbm: -55, samples: 8 },
            aps: [
              { device_id: "d2", name: "Living room AP", median_dbm: -55, samples: 8 },
              { device_id: "d3", name: "Upstairs AP", median_dbm: -78, samples: 6 },
            ],
            samples: 8,
            last_sample: ago(60 * 24 * 3),
            stale: false,
          },
          {
            id: "r2",
            name: "Kitchen",
            verdict: "fair",
            best: { device_id: "d2", name: "Living room AP", median_dbm: -64, samples: 5 },
            aps: [
              { device_id: "d2", name: "Living room AP", median_dbm: -64, samples: 5 },
              { device_id: "d3", name: "Upstairs AP", median_dbm: -74, samples: 4 },
            ],
            samples: 5,
            last_sample: ago(60 * 24 * 2),
            stale: false,
          },
          {
            id: "r3",
            name: "Bedroom",
            verdict: "uncalibrated",
            aps: [
              { device_id: "d2", name: "Living room AP", median_dbm: null, samples: 0 },
              { device_id: "d3", name: "Upstairs AP", median_dbm: null, samples: 0 },
            ],
            samples: 0,
            stale: false,
          },
        ],
      } satisfies T.CoverageView,
    ];
  if (p === "/api/wifi/score") {
    const wifiNone = demoHas("wifi-none");
    const wifiPoor = demoHas("stress") || demoHas("wifi-poor");
    const wifiFair = demoHas("wifi-fair");
    const wifiPartial = demoHas("wifi-partial");
    const out: T.DayScore[] = Array.from({ length: 14 }, (_, i) => {
      const day = new Date(Date.now() - (13 - i) * 86400000);
      day.setHours(0, 0, 0, 0);
      const enough = !wifiNone && i < 13;
      const hours = enough ? 64 + i * 4 : wifiNone ? 12 : 32;
      if (!enough) {
        return {
          day: day.toISOString(),
          client_hours: hours,
          bad_hours_pct: 0,
          ping_pong_per_100: 0,
          drops_per_100: 0,
          score: 0,
          enough: false,
          quality: 0,
          partial: true,
        };
      }
      if (i === 12 && wifiPoor) {
        return {
          day: day.toISOString(),
          client_hours: hours,
          bad_hours_pct: 56.0,
          ping_pong_per_100: 14.0,
          drops_per_100: 24.0,
          score: 75.0,
          enough: true,
          coverage: 44.0,
          stability: 62.0,
          quality: 53.0,
          word: "poor",
          partial: true,
          weakest: "coverage",
          cause: "Some devices had weak signal for hours.",
        };
      }
      if (i === 12 && wifiFair) {
        return {
          day: day.toISOString(),
          client_hours: hours,
          bad_hours_pct: 32.0,
          ping_pong_per_100: 10.0,
          drops_per_100: 14.0,
          score: 44.0,
          enough: true,
          coverage: 68.0,
          stability: 76.0,
          quality: 72.0,
          word: "fair",
          partial: true,
          weakest: "coverage",
          cause: "Some devices had weak signal for hours.",
        };
      }
      if (i === 12 && wifiPartial) {
        return {
          day: day.toISOString(),
          client_hours: hours,
          bad_hours_pct: 7.5,
          ping_pong_per_100: 1.2,
          drops_per_100: 1.2,
          score: 8.7,
          enough: true,
          coverage: 92.5,
          stability: 97.6,
          quality: 95.1,
          word: "good",
          partial: true,
          weakest: "coverage",
          cause: "Some devices had weak signal for hours.",
        };
      }
      const badPct = Number((5.5 + (i % 4)).toFixed(2));
      const pingPong = Number((1.0 + (i % 3) * 0.2).toFixed(2));
      const drops = Number((1.2 + (i % 2) * 0.2).toFixed(2));
      const coverage = Number((100 - badPct).toFixed(2));
      const stability = Number((100 - drops - pingPong).toFixed(2));
      const hasIw = i >= 6;
      const speed = hasIw ? 88 + (i % 5) : undefined;
      const retries = hasIw ? 94 + (i % 4) : undefined;
      const quality = hasIw
        ? Number(
            (
              (coverage * 40 + stability * 40 + (speed ?? 0) * 10 + (retries ?? 0) * 10) /
              100
            ).toFixed(2),
          )
        : Number(((coverage + stability) / 2).toFixed(2));
      return {
        day: day.toISOString(),
        client_hours: hours,
        bad_hours_pct: badPct,
        ping_pong_per_100: pingPong,
        drops_per_100: drops,
        score: Number((badPct + 0.5 * pingPong + 0.5 * drops).toFixed(2)),
        enough: true,
        coverage,
        stability,
        ...(hasIw ? { speed, retries } : {}),
        quality,
        partial: !hasIw,
        weakest: hasIw ? "speed" : "coverage",
      };
    });
    return [200, out];
  }
  if (p === "/api/wifi/optimize/preview" && method === "POST") {
    optimizeRun = optimizePreviewRun();
    return [202, optimizeRun];
  }
  if (p === "/api/wifi/optimize" && method === "GET")
    return [200, optimizeRun ? [optimizeRun] : []];
  if (/^\/api\/wifi\/optimize\/[0-9]+$/.test(p) && method === "GET")
    return optimizeRun ? [200, optimizeRun] : [404, { error: "optimize run not found" }];
  if (/^\/api\/wifi\/optimize\/[0-9]+\/apply$/.test(p) && method === "POST") {
    const ids: number[] = Array.isArray(body?.items) ? body.items : [];
    if (!optimizeRun) return [404, { error: "optimize run not found" }];
    optimizeRun = {
      ...optimizeRun,
      status: "applied",
      items: optimizeRun.items.map((i) =>
        ids.includes(i.id)
          ? { ...i, status: "applied", detail: "Applied." }
          : { ...i, status: "skipped", detail: "Not selected." },
      ),
    };
    return [202, optimizeRun];
  }
  if (/^\/api\/wifi\/optimize\/[0-9]+\/undo$/.test(p) && method === "POST") {
    if (!optimizeRun) return [404, { error: "optimize run not found" }];
    optimizeRun = {
      ...optimizeRun,
      status: "undone",
      items: optimizeRun.items.map((i) =>
        i.status === "applied" ? { ...i, status: "undone", detail: "Undone." } : i,
      ),
    };
    return [202, optimizeRun];
  }
  if (p === "/api/wifi-clients/status")
    return [
      200,
      devices
        .filter((d) => d.role === "access_point")
        .map((d) => ({
          device_id: d.id,
          device_name: d.name,
          ok: d.status === "online",
          last_polled_at: ago(1),
          clients: 2,
          error: d.status === "online" ? "" : "unreachable (demo)",
        })),
    ];
  if (p === "/api/wifi/schedules" && method === "GET") {
    return [200, wifiSchedulesDemo];
  }
  if (p.startsWith("/api/wifi/schedules/")) {
    const rest = p.slice("/api/wifi/schedules/".length);
    const parts = rest.split("/");
    const ssid = decodeURIComponent(parts[0] || "");
    const action = parts[1] || "";
    const cur = wifiSchedulesDemo.find((s) => s.ssid === ssid) ?? {
      ssid,
      enabled: false,
      windows: [],
      summary: "Always on (no schedule)",
      consent: "Devices on this network lose Wi-Fi at the off time.",
      devices: [],
    };
    const summarizeDemoSchedule = (enabled: boolean, windows: T.WifiScheduleWindow[]) => {
      if (!enabled || windows.length === 0) return "Always on (no schedule)";
      const dn = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
      return windows
        .map((w) => `${w.days.map((d) => dn[d] ?? "").join("/")} ${w.start}–${w.end}`)
        .join("; ");
    };
    let next: T.WifiSchedule = cur;
    if (method === "PUT" && body) {
      const enabled = Boolean(body.enabled);
      const windows = (body.windows as T.WifiScheduleWindow[]) ?? [];
      next = {
        ...cur,
        enabled,
        windows,
        summary: summarizeDemoSchedule(enabled, windows),
      };
    } else if (method === "DELETE") {
      wifiSchedulesDemo = wifiSchedulesDemo.filter((s) => s.ssid !== ssid);
      return [
        200,
        {
          ssid,
          enabled: false,
          windows: [],
          summary: "Always on (no schedule)",
          consent: cur.consent,
          devices: [],
        },
      ];
    } else if (action === "pause" && method === "POST") {
      const mins = Number(body?.duration_minutes ?? 60);
      const until = new Date(Date.now() + mins * 60_000).toISOString();
      next = { ...cur, paused_until: until, summary: `Paused (${mins}m)` };
    } else if (action === "resume" && method === "POST") {
      next = {
        ...cur,
        paused_until: undefined,
        summary: summarizeDemoSchedule(cur.enabled, cur.windows),
      };
    } else if (action === "apply" && method === "POST") {
      next = {
        ...cur,
        devices: [
          {
            device_id: "d2",
            device_name: "Living room AP",
            status: "ok",
            detail: cur.summary,
            applied_at: now(),
          },
        ],
      };
    }
    const idx = wifiSchedulesDemo.findIndex((s) => s.ssid === ssid);
    wifiSchedulesDemo =
      idx < 0
        ? [...wifiSchedulesDemo, next]
        : wifiSchedulesDemo.map((s, i) => (i === idx ? next : s));
    return [200, next];
  }
  if (p === "/api/wifi/smart-home/preview" && method === "POST") {
    const ssid = String(body?.ssid || "Home-IoT");
    const mode = body?.mode === "apply_existing" ? "apply_existing" : "create";
    if (mode === "apply_existing" && ssid === "HomeWiFi") {
      return [
        400,
        {
          error:
            "HomeWiFi looks like your main Wi-Fi network; create a dedicated smart-home SSID instead",
        },
      ];
    }
    return [
      200,
      {
        mode,
        ssid,
        network: String(body?.network || "lan"),
        settings: {
          band: "2.4 GHz only",
          encryption: "psk2",
          ieee80211w: "1",
          ieee80211r: "0",
          bss_transition: "0",
          dtim_period: "3",
        },
        devices: [
          mode === "apply_existing"
            ? {
                device_id: "d2",
                device_name: "Living room AP",
                sections_2g: ["iot0"],
                disable_5g: ["iot1"],
                summary:
                  "Keep the network's encryption. Set DTIM 3 and 802.11r/v off on iot0. Optional: stop the 5/6 GHz copy (iot1); devices on it reconnect on 2.4 GHz.",
              }
            : {
                device_id: "d2",
                device_name: "Living room AP",
                radio: "radio0",
                summary: `Create 2.4 GHz AP interface on radio0 (${String(body?.network || "lan")}) with WPA2, PMF optional, DTIM 3, roaming off.`,
              },
        ],
        warnings:
          mode === "apply_existing"
            ? [
                'This network is also offered on 5/6 GHz. Tick "Stop the 5/6 GHz copy" to keep smart-home devices on 2.4 GHz; devices on 5/6 GHz will reconnect. Without the tick the 5/6 GHz copy is left as it is.',
              ]
            : [],
      } satisfies T.SmartHomePreview,
    ];
  }
  if (p === "/api/wifi/smart-home/apply" && method === "POST") {
    const ssid = String(body?.ssid || "Home-IoT");
    const mode = body?.mode === "apply_existing" ? "apply_existing" : "create";
    if (mode === "apply_existing" && ssid === "HomeWiFi") {
      return [
        400,
        {
          error:
            "HomeWiFi looks like your main Wi-Fi network; create a dedicated smart-home SSID instead",
        },
      ];
    }
    return [
      200,
      {
        mode,
        ssid,
        generated_password: mode === "create" ? "SmartDemoPass98765432" : undefined,
        devices: [
          {
            device_id: "d2",
            device_name: "Living room AP",
            status: "ok",
            detail: "Applied smart-home 2.4 GHz preset.",
          },
        ],
      } satisfies T.SmartHomeApplyResult,
    ];
  }
  if (p === "/api/long-jobs") return [200, demoLongJob()];
  if (p === "/api/wifi/usteer") {
    if (method === "PUT" && body) {
      const hardKick = Boolean(body.hard_kick);
      usteerDemoState = {
        ...usteerDemoState,
        settings: {
          ...usteerDemoState.settings,
          enabled: Boolean(body.enabled),
          band_steering: Boolean(body.band_steering),
          ask_to_move: Boolean(body.ask_to_move),
          hard_kick: hardKick,
          hard_kick_acknowledged_at: hardKick
            ? body.acknowledge_hard_kick || !usteerDemoState.settings.hard_kick_acknowledged_at
              ? now()
              : usteerDemoState.settings.hard_kick_acknowledged_at
            : undefined,
          auto_tune: Boolean(body.auto_tune),
          roam_scan_snr: Number(body.roam_scan_snr ?? 25),
          roam_trigger_snr: Number(body.roam_trigger_snr ?? 20),
          min_snr: Number(body.min_snr ?? 0),
          band_steering_min_snr: Number(body.band_steering_min_snr ?? -60),
        },
      };
    }
    return [200, usteerDemoState];
  }
  if (p === "/api/wifi/usteer/setup" && method === "POST") {
    const devId = typeof body?.device_id === "string" ? body.device_id : "";
    usteerDemoState = {
      ...usteerDemoState,
      devices: usteerDemoState.devices.map((d) =>
        devId && d.device_id !== devId
          ? d
          : {
              ...d,
              status: "ok",
              usteer_installed: true,
              usteer_running: true,
              nrsyncd_installed: true,
              nrsyncd_running: true,
              config_applied: true,
              detail: "usteer and 802.11k neighbour sync (nrsyncd) are installed and running.",
              checked_at: now(),
            },
      ),
    };
    return [200, usteerDemoState];
  }
  if (p === "/api/wifi/usteer/tune/apply" && method === "POST") {
    // Mirror the real handler: DisallowUnknownFields on {setting,new_value,reason}.
    const extra = Object.keys(body ?? {}).filter(
      (k) => !["setting", "new_value", "reason"].includes(k),
    );
    if (extra.length > 0) return [400, { error: "invalid tuning request" }];
    const oldVal = usteerDemoState.settings.roam_trigger_snr;
    const nextVal = Number(body?.new_value ?? oldVal - 2);
    usteerDemoState = {
      ...usteerDemoState,
      settings: { ...usteerDemoState.settings, roam_trigger_snr: nextVal },
      suggestion: undefined,
      history: [
        {
          id: usteerDemoState.history.length + 1,
          source: "suggestion",
          setting: String(body?.setting ?? "roam_trigger_snr"),
          old_value: String(oldVal),
          new_value: String(nextVal),
          reason: String(body?.reason ?? ""),
          status: "applied",
          created_at: now(),
        },
        ...usteerDemoState.history,
      ],
    };
    return [200, usteerDemoState];
  }
  if (p.startsWith("/api/wifi/usteer/tune/") && p.endsWith("/undo") && method === "POST") {
    const id = Number(p.split("/")[5]);
    const target = usteerDemoState.history.find((h) => h.id === id && h.status === "applied");
    if (target) {
      const undoId = usteerDemoState.history.reduce((m, h) => Math.max(m, h.id), 0) + 1;
      const oldVal = Number(target.old_value);
      const nextSettings = { ...usteerDemoState.settings };
      if (target.setting === "roam_trigger_snr") nextSettings.roam_trigger_snr = oldVal;
      if (target.setting === "roam_scan_snr") nextSettings.roam_scan_snr = oldVal;
      if (target.setting === "band_steering_min_snr") nextSettings.band_steering_min_snr = oldVal;
      usteerDemoState = {
        ...usteerDemoState,
        settings: nextSettings,
        history: [
          {
            id: undoId,
            source: "undo",
            setting: target.setting,
            old_value: target.new_value,
            new_value: target.old_value,
            reason: "Administrator undid previous tuning step",
            status: "applied",
            created_at: now(),
          },
          ...usteerDemoState.history.map((h) =>
            h.id === target.id ? { ...h, status: "undone", undone_by_id: undoId } : h,
          ),
        ],
      };
    }
    return [200, usteerDemoState];
  }
  if (p === "/api/wifi/roaming-learned")
    return [
      200,
      {
        generated_at: now(),
        progress: {
          ready: true,
          days: 6,
          need_days: 3,
          roams: 42,
          need_roams: 10,
          clients: 5,
          need_clients: 3,
        },
        overall: {
          days: 7,
          roams: 42,
          clients: 5,
          bounces: 3,
          sticky_hours: 0,
          connected_hours: 120,
          weak_hours: 4,
          roams_per_day: 6,
          trouble_per_day: 0.4,
          weak_share: 0.03,
        },
        suggestions: [
          {
            ssid: "Home",
            title: "Turn on fast roaming for Home",
            detail: "Devices bounce between access points.",
            setting: "802.11r, 802.11k and 802.11v for Home",
            access_points: ["Hall", "Upstairs AP"],
            evidence: [{ label: "Roams", value: 42, unit: "" }],
          },
        ],
        comparisons: [],
        notes: [],
      } satisfies T.LearnedReport,
    ];
  if (p === "/api/preferences/ui") {
    if (method === "PUT") {
      const patch = (body ?? {}) as Partial<typeof uiPrefs>;
      uiPrefs = { ...uiPrefs, ...patch };
    }
    return [200, uiPrefs];
  }
  if (p === "/api/attention") {
    const base = [...attentionDemoItems, connectionDemoItem];
    const items = base.filter((i) => !(i.key in attentionDismissed && i.severity === "note"));
    const dismissed = base
      .filter((i) => i.key in attentionDismissed && i.severity === "note")
      .map((i) => ({ ...i, dismissed_until: attentionDismissed[i.key] }));
    // ?checks=failed keeps the firmware check failing; ?checks=flaky fails once, so Retry clears it.
    const mode = new URLSearchParams(location.search).get("checks");
    attentionDemoCalls++;
    const failing = mode === "failed" || (mode === "flaky" && attentionDemoCalls <= 1);
    return [
      200,
      {
        items,
        dismissed,
        ...(failing
          ? {
              unavailable: ["firmware"],
              unavailable_reasons: [
                {
                  source: "firmware",
                  label: "Firmware updates",
                  reason:
                    "This OpenManage server cannot reach the firmware release server. Check its internet connection or firewall.",
                },
              ],
            }
          : {}),
        firmware_check: failing ? "failed" : "on",
        generated_at: now(),
      } satisfies T.AttentionView,
    ];
  }
  if (p === "/api/connections/asks") {
    return [
      200,
      {
        ask: connectionDemoSnoozed ? null : connectionDemoAsk,
        total: connectionDemoSnoozed ? 0 : 1,
      } satisfies T.ConnectionAsksView,
    ];
  }
  m = p.match(/^\/api\/connections\/asks\/([^/]+)\/answer$/);
  if (m && method === "POST") {
    if (body?.option === "dont_know") {
      connectionDemoSnoozed = true;
      attentionDismissed[connectionDemoAsk.key] = new Date(Date.now() + 7 * 86400000).toISOString();
    } else if (body?.option === "port") {
      connectionDemoSnoozed = false;
      delete attentionDismissed[connectionDemoAsk.key];
    }
    return [200, { ok: true }];
  }
  m = p.match(/^\/api\/attention\/([^/]+)\/dismiss$/);
  if (m && method === "POST") {
    const key = decodeURIComponent(m[1]);
    const days = Number(body?.days) || 7;
    const until = new Date(Date.now() + days * 86400000).toISOString();
    attentionDismissed[key] = until;
    if (key === connectionDemoAsk.key) connectionDemoSnoozed = true;
    return [200, { dismissed: true, dismissed_until: until }];
  }
  m = p.match(/^\/api\/attention\/([^/]+)$/);
  if (m && method === "DELETE") {
    const key = decodeURIComponent(m[1]);
    delete attentionDismissed[key];
    if (key === connectionDemoAsk.key) connectionDemoSnoozed = false;
    return [200, { dismissed: false }];
  }
  if (p === "/api/wifi/advisor")
    return [
      200,
      {
        generated_at: now(),
        from: ago(10080),
        to: now(),
        hours_seen: 168,
        notes: ["Demo data."],
        types: [
          {
            type: "phone",
            label: "Phones",
            clients: 3,
            connected_hours: 60,
            sticky_hours: 3,
            sticky_percent: 5,
            roams: 22,
            back_and_forth: 1,
          },
          {
            type: "laptop",
            label: "Laptops",
            clients: 2,
            connected_hours: 30,
            sticky_hours: 12,
            sticky_percent: 40,
            roams: 4,
            back_and_forth: 0,
          },
        ],
        suggestions: [
          {
            code: "sticky_clients",
            kind: "setting",
            severity: "warning",
            title: "Devices cling to Upstairs AP",
            detail:
              "Devices stayed on Upstairs AP with a weak signal while Living room AP heard them at least 10 dB stronger.",
            setting: "Turn on 802.11v and lower the transmit power on Upstairs AP by 3 dB.",
            devices: ["Living room AP", "Upstairs AP"],
            evidence: {
              from: ago(10080),
              to: now(),
              client_count: 3,
              clients: [
                { id: "c1", label: "Pixel 8", mac_hint: "…:ab" },
                { id: "c2", label: "Work laptop", mac_hint: "…:02:ab" },
              ],
              figures: [
                { label: "Connected AP, typical signal", value: -78, unit: "dBm" },
                { label: "Stronger AP, typical signal", value: -61, unit: "dBm" },
              ],
            },
          },
          {
            code: "bounce",
            kind: "setting",
            severity: "warning",
            title: "Devices bounce between Living room AP and Upstairs AP",
            detail:
              "Devices moved from one of these access points to the other and back within 15 minutes, 10 times. That usually means both are about equally strong where the devices sit, or steering is too eager.",
            setting: "Lowering the transmit power on one of the two can also help.",
            devices: ["Living room AP", "Upstairs AP"],
            evidence: { from: ago(10080), to: now(), client_count: 3, clients: [], figures: [] },
          },
          {
            code: "bounce",
            kind: "setting",
            severity: "warning",
            title: "Devices bounce between Living room AP and Hall AP",
            detail:
              "Devices moved from one of these access points to the other and back within 15 minutes, 26 times. That usually means both are about equally strong where the devices sit, or steering is too eager.",
            setting: "Lowering the transmit power on one of the two can also help.",
            devices: ["Living room AP", "Hall AP"],
            evidence: { from: ago(10080), to: now(), client_count: 8, clients: [], figures: [] },
          },
          {
            code: "bounce",
            kind: "setting",
            severity: "warning",
            title: "Devices bounce between Hall AP and Upstairs AP",
            detail:
              "Devices moved from one of these access points to the other and back within 15 minutes, 27 times. That usually means both are about equally strong where the devices sit, or steering is too eager.",
            setting: "Lowering the transmit power on one of the two can also help.",
            devices: ["Hall AP", "Upstairs AP"],
            evidence: { from: ago(10080), to: now(), client_count: 9, clients: [], figures: [] },
          },
          {
            code: "ap_overlap",
            kind: "setting",
            severity: "note",
            title: "Living room AP and Upstairs AP cover the same space",
            detail: "Both hear the same devices strongly in 18 of 24 shared hours.",
            setting:
              "Lower the transmit power on Living room AP or Upstairs AP a little (for example by 3 dB).",
            devices: ["Living room AP", "Upstairs AP"],
            evidence: {
              from: ago(10080),
              to: now(),
              client_count: 2,
              clients: [{ id: "c1", label: "Pixel 8", mac_hint: "…:ab" }],
              figures: [{ label: "Overlapping share of hours", value: 75, unit: "%" }],
            },
          },
          {
            code: "band_power",
            kind: "setting",
            severity: "note",
            title: "Living room AP: 2.4 GHz sends as strong as 5 GHz or stronger",
            detail:
              "2.4 GHz is set to 22 dBm and 5 GHz to 20 dBm. Devices tend to join the louder band, so they stay on 2.4 GHz. Lowering 2.4 GHz can weaken far 2.4 GHz-only devices, such as smart plugs or cameras. You can undo it.",
            setting: "Turn 2.4 GHz down from 22 to 16 dBm.",
            devices: ["Living room AP"],
            evidence: { from: ago(10080), to: now(), client_count: 0, clients: [], figures: [] },
          },
          {
            code: "channel_clash",
            kind: "setting",
            severity: "note",
            title: "Living room AP and Upstairs AP share the same channel on 5 GHz",
            detail:
              "Living room AP uses channel 36 and Upstairs AP uses channel 36. Access points that can hear each other on one channel share its airtime.",
            setting: "Give neighbouring access points different channels.",
            devices: ["Living room AP", "Upstairs AP"],
            evidence: {
              from: ago(10080),
              to: now(),
              client_count: 2,
              clients: [{ id: "c1", label: "Pixel 8", mac_hint: "…:ab" }],
              figures: [
                { label: "Living room AP channel", value: 36, unit: "" },
                { label: "Upstairs AP channel", value: 36, unit: "" },
              ],
            },
          },
          {
            code: "weak_coverage",
            kind: "physical",
            severity: "warning",
            title: "Weak Wi-Fi near the Garage AP",
            detail:
              "Even the strongest access point here is weak in 9 of 10 checked hours. Moving the access point closer, or adding one, is the usual fix.",
            devices: ["Garage AP"],
            evidence: {
              from: ago(10080),
              to: now(),
              client_count: 1,
              clients: [],
              figures: [{ label: "Best AP, typical signal", value: -79, unit: "dBm" }],
            },
          },
        ],
      } satisfies T.AdvisorReport,
    ];
  m = p.match(/^\/api\/devices\/([^/]+)\/firmware-inventory$/);
  if (m && method === "GET") {
    const pk = (name: string, version: string, u = false) => ({ name, version, user_installed: u });
    return [
      200,
      {
        inventory: {
          id: 1,
          device_id: m[1],
          captured_at: ago(30),
          last_verified_at: ago(5),
          manifest: {
            release: "24.10.4",
            revision: "r28959-29397011cc",
            target: "mediatek/filogic",
            arch: "aarch64_cortex-a53",
            board_name: "tplink,archer-ax23",
            model: devices.find((d) => d.id === m![1])?.model ?? "TP-Link Archer AX23",
            package_manager: "opkg",
            packages: [
              pk("base-files", "1561-r28959"),
              pk("htop", "3.3.0-r1", true),
              pk("tcpdump", "4.99.4-r1", true),
              pk("luci-app-statistics", "git-24.1-r1", true),
            ],
            rom_known: true,
            user_installed: ["htop", "tcpdump", "luci-app-statistics"],
            removed_defaults: [],
            custom_feeds: [],
            keep_list: [],
            extroot: false,
            overlay_total_kb: 51200,
            overlay_free_kb: 30000,
            mem_total_kb: 262144,
            mem_available_kb: 120000,
          },
        },
        first: false,
        changed: false,
      } satisfies T.FirmwareInventoryResult,
    ];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/package-removals$/);
  if (m && method === "GET") return [200, demoRemovals.filter((r) => r.device_id === m![1])];
  if (m && method === "POST") {
    const d = devices.find((x) => x.id === m![1]);
    if (body?.confirm_name !== d?.name || body?.confirm_package_name !== body?.package_name)
      return [400, { error: "type the device name exactly to confirm package removal" }];
    const job = {
      id: demoRemovals.length + 1,
      device_id: m[1],
      name: body.package_name,
      status: "running",
      step: "checking the device",
      detail: "",
      checks: [],
      created_at: now(),
      finished_at: null as string | null,
    };
    demoRemovals.unshift(job);
    setTimeout(() => {
      job.step = "removing " + job.name;
    }, 1500);
    setTimeout(() => {
      job.step = "verifying the result";
    }, 3000);
    setTimeout(() => {
      job.status = "done";
      job.finished_at = now();
    }, 4500);
    return [202, job];
  }
  if (p === "/api/wifi/advisor/radio-plan")
    return [
      200,
      {
        generated_at: now(),
        batches: [
          {
            device_id: "d2",
            device_name: "Living room AP",
            role: "access_point",
            changes: [
              { setting: "wireless.radio1.txpower", value: "17" },
              { setting: "wireless.radio0.channel", value: "11" },
            ],
            items: [
              {
                setting: "wireless.radio1.txpower",
                label: "Transmit power (radio1, 2.4 GHz, dBm)",
                old_value: "20",
                new_value: "17",
              },
              {
                setting: "wireless.radio0.channel",
                label: "Channel (radio0, 2.4 GHz)",
                old_value: "6",
                new_value: "11",
              },
            ],
          },
          {
            device_id: "d3",
            device_name: "Upstairs AP",
            role: "access_point",
            changes: [{ setting: "wireless.radio0.txpower", value: "17" }],
            items: [
              {
                setting: "wireless.radio0.txpower",
                label: "Transmit power (radio0, 5 GHz, dBm)",
                old_value: "20",
                new_value: "17",
              },
            ],
          },
        ],
        skipped: [
          {
            device_name: "Garage AP",
            item: "Transmit power (radio1)",
            reason:
              "The radio uses the driver's automatic power (0 or unset), so there is no current value to lower. Set a fixed power on the device first.",
          },
        ],
        physical: ["Weak Wi-Fi near the Garage AP"],
        notes: [],
      } satisfies T.AdvisorRadioPlan,
    ];
  if (p === "/api/usage/devices")
    return [
      200,
      {
        enabled: true,
        available: true,
        hours: 24,
        wan_bytes: 4.4e9,
        matched_percent: 96,
        devices: [
          {
            id: "c1",
            name: "Pixel 8",
            mac_hint: "…:ab",
            ip: "192.168.1.40",
            wifi: true,
            up_bytes: 120e6,
            down_bytes: 2.4e9,
          },
          {
            id: "c7",
            name: "Desk PC",
            mac_hint: "…:7c",
            ip: "192.168.1.30",
            wifi: false,
            up_bytes: 300e6,
            down_bytes: 1.2e9,
          },
          {
            id: "c2",
            name: "Laptop",
            mac_hint: "…:3f",
            ip: "192.168.1.41",
            wifi: true,
            up_bytes: 60e6,
            down_bytes: 900e6,
          },
          {
            id: "c6",
            name: "Living room TV",
            mac_hint: ":5e",
            ip: "192.168.1.31",
            wifi: false,
            up_bytes: 20e6,
            down_bytes: 400e6,
          },
        ],
      } satisfies T.DeviceUsageView,
    ];
  if (p === "/api/usage/clients")
    return [
      200,
      {
        enabled: true,
        hours: 24,
        clients: [
          { id: "c1", name: "Pixel 8", mac_hint: "…:c1:ab", up_bytes: 40e6, down_bytes: 270e6 },
          {
            id: "c2",
            name: "Work laptop",
            mac_hint: "…:c2:ab",
            up_bytes: 200e6,
            down_bytes: 1.2e9,
          },
          { id: "c4", name: "Kids tablet", mac_hint: "…:c4:ab", up_bytes: 8e6, down_bytes: 80e6 },
          { id: "c3", name: "Smart TV", mac_hint: "…:c3:ab", up_bytes: 50e6, down_bytes: 1.15e9 },
          { id: "c6", name: "Living room TV", mac_hint: ":5e", up_bytes: 40e6, down_bytes: 1.16e9 },
          { id: "c7", name: "Desk PC", mac_hint: ":7c", up_bytes: 30e6, down_bytes: 110e6 },
        ],
      } satisfies T.ClientUsageView,
    ];
  if (p === "/api/usage/flows" && method === "GET") {
    if (demoHas("flows-unavailable")) {
      return [
        200,
        {
          available: false,
          accounting: false,
          total_connections: 0,
          read_at: ago(0),
          devices: [],
        } satisfies T.UsageFlowsView,
      ];
    }
    const noAcct = demoHas("flows-no-acct");
    const baseDevices: T.UsageFlowDevice[] = [
      {
        name: "Laptop",
        ip: "192.168.1.41",
        connections: 42,
        up_bytes: noAcct ? 0 : 84_000_000,
        down_bytes: noAcct ? 0 : 1_120_000_000,
        total_down_bytes: noAcct ? undefined : 6_400_000_000,
        total_up_bytes: noAcct ? undefined : 410_000_000,
        total_hours: 24,
        top: [
          {
            dst: "151.101.1.69",
            dst_name: "www.reddit.com",
            port: 443,
            proto: "tcp",
            service: "HTTPS",
            up_bytes: noAcct ? 0 : 32_000_000,
            down_bytes: noAcct ? 0 : 780_000_000,
            offloaded: true,
            ...demoFlowCountry("US"),
          },
          {
            dst: "140.82.121.4",
            dst_name: "github.com",
            port: 22,
            proto: "tcp",
            service: "SSH",
            up_bytes: noAcct ? 0 : 14_000_000,
            down_bytes: noAcct ? 0 : 92_000_000,
            offloaded: false,
            ...demoFlowCountry("US"),
          },
          {
            dst: "1.1.1.1",
            port: 53,
            proto: "udp",
            service: "DNS",
            up_bytes: noAcct ? 0 : 420_000,
            down_bytes: noAcct ? 0 : 1_200_000,
            offloaded: false,
            ...demoFlowCountry("AU"),
          },
          {
            dst: "172.64.155.12",
            owner: "Cloudflare server",
            port: 443,
            proto: "udp",
            service: "HTTPS",
            up_bytes: noAcct ? 0 : 8_100_000,
            down_bytes: noAcct ? 0 : 64_000_000,
            offloaded: false,
            ...demoFlowCountry("US"),
          },
          {
            dst: "198.51.100.24",
            port: 51820,
            proto: "udp",
            service: "WireGuard",
            up_bytes: noAcct ? 0 : 12_000_000,
            down_bytes: noAcct ? 0 : 51_000_000,
            offloaded: false,
          },
          {
            dst: "203.0.113.45",
            port: 8443,
            proto: "tcp",
            service: "HTTPS",
            up_bytes: noAcct ? 0 : 4_200_000,
            down_bytes: noAcct ? 0 : 38_000_000,
            offloaded: false,
          },
          {
            dst: "192.0.2.80",
            port: 8080,
            proto: "tcp",
            service: "HTTP",
            up_bytes: noAcct ? 0 : 3_100_000,
            down_bytes: noAcct ? 0 : 29_000_000,
            offloaded: false,
          },
          {
            dst: "198.51.100.77",
            port: 993,
            proto: "tcp",
            service: "IMAPS",
            up_bytes: noAcct ? 0 : 1_900_000,
            down_bytes: noAcct ? 0 : 19_000_000,
            offloaded: false,
          },
          {
            dst: "203.0.113.12",
            port: 123,
            proto: "udp",
            service: "Time",
            up_bytes: noAcct ? 0 : 18_000,
            down_bytes: noAcct ? 0 : 18_000,
            offloaded: false,
          },
          {
            dst: "192.0.2.99",
            port: 9001,
            proto: "tcp",
            up_bytes: noAcct ? 0 : 1_200_000,
            down_bytes: noAcct ? 0 : 12_500_000,
            offloaded: false,
          },
        ],
      },
      {
        name: "Desk PC",
        ip: "192.168.1.30",
        connections: 19,
        up_bytes: noAcct ? 0 : 41_000_000,
        down_bytes: noAcct ? 0 : 410_000_000,
        top: [
          {
            dst: "93.184.216.34",
            port: 443,
            proto: "tcp",
            service: "HTTPS",
            up_bytes: noAcct ? 0 : 21_000_000,
            down_bytes: noAcct ? 0 : 310_000_000,
            offloaded: false,
            ...demoFlowCountry("US"),
          },
          {
            dst: "8.8.8.8",
            port: 53,
            proto: "udp",
            service: "DNS",
            up_bytes: noAcct ? 0 : 180_000,
            down_bytes: noAcct ? 0 : 420_000,
            offloaded: false,
            ...demoFlowCountry("US"),
          },
        ],
      },
      {
        name: "Tablet",
        ip: "192.168.1.52",
        connections: 7,
        up_bytes: noAcct ? 0 : 12_000_000,
        down_bytes: noAcct ? 0 : 180_000_000,
        top: [
          {
            dst: "210.140.92.183",
            dst_name: "www.ntt.co.jp",
            port: 443,
            proto: "tcp",
            service: "HTTPS",
            up_bytes: noAcct ? 0 : 4_200_000,
            down_bytes: noAcct ? 0 : 72_000_000,
            offloaded: false,
            ...demoFlowCountry("JP"),
          },
          {
            dst: "185.60.216.35",
            dst_name: "www.facebook.com",
            port: 443,
            proto: "tcp",
            service: "HTTPS",
            up_bytes: noAcct ? 0 : 3_100_000,
            down_bytes: noAcct ? 0 : 48_000_000,
            offloaded: false,
            ...demoFlowCountry("IE"),
          },
          {
            dst: "91.198.174.192",
            dst_name: "www.wikimedia.org",
            port: 443,
            proto: "tcp",
            service: "HTTPS",
            up_bytes: noAcct ? 0 : 2_400_000,
            down_bytes: noAcct ? 0 : 36_000_000,
            offloaded: false,
            ...demoFlowCountry("NL"),
          },
          {
            dst: "142.250.72.14",
            dst_name: "www.google.com",
            port: 443,
            proto: "tcp",
            service: "HTTPS",
            up_bytes: noAcct ? 0 : 2_300_000,
            down_bytes: noAcct ? 0 : 24_000_000,
            offloaded: false,
            ...demoFlowCountry("US"),
          },
        ],
      },
      {
        name: "192.168.1.99",
        ip: "192.168.1.99",
        connections: 4,
        up_bytes: noAcct ? 0 : 512_000,
        down_bytes: noAcct ? 0 : 2_400_000,
        top: [
          {
            dst: "2001:db8::1",
            port: 0,
            proto: "icmpv6",
            up_bytes: noAcct ? 0 : 4_800,
            down_bytes: noAcct ? 0 : 4_800,
            offloaded: false,
          },
        ],
      },
    ];
    for (const d of baseDevices) d.countries = demoCountriesFor([d]);
    return [
      200,
      {
        available: true,
        accounting: !noAcct,
        total_connections: 72,
        read_at: ago(1),
        devices: baseDevices,
        countries: demoCountriesFor(baseDevices),
        geo_source: demoGeoSource,
        router_id: "d1",
        dns_log: demoHas("dns-log"),
      } satisfies T.UsageFlowsView,
    ];
  }
  if ((p === "/api/usage" || p.startsWith("/api/usage?")) && method === "GET") {
    const hrs = Number(new URLSearchParams(path.split("?")[1] ?? "").get("hours")) || 24;
    const endT = Math.floor(Date.now() / 3600000) * 3600000;
    const ser = Array.from({ length: hrs }, (_, i) => ({
      hour: new Date(endT - (hrs - 1 - i) * 3600000).toISOString(),
      rx_bytes: Math.round((1 + Math.sin(i / 3)) * 4e7 + 1e7),
      tx_bytes: Math.round(6e6 + i * 3e5),
    }));
    const sm = (k: "rx_bytes" | "tx_bytes") => ser.reduce((s, x) => s + x[k], 0);
    return [
      200,
      {
        enabled: true,
        hours: hrs,
        live_connections_enabled:
          demoHas("live-flows") || demoHas("flows-unavailable") || demoHas("flows-no-acct"),
        interfaces: [
          {
            device_id: "d1",
            device_name: "Main router",
            name: "eth1",
            kind: "wan",
            label: "Internet (WAN)",
            port_count: 8,
            uplink_kind: "auto",
            uplink_name: "",
            uplink_port: "",
            uplink_local_port: "eth1",
            rx_bytes: sm("rx_bytes"),
            tx_bytes: sm("tx_bytes"),
            series: ser,
            clients: [],
          },
          {
            device_id: "d1",
            device_name: "Main router",
            name: "lan1",
            kind: "port",
            label: "",
            port_count: 8,
            uplink_kind: "auto",
            uplink_name: "",
            uplink_port: "",
            uplink_local_port: "eth1",
            rx_bytes: 9e8,
            tx_bytes: 3e8,
            series: ser,
            clients: [{ name: "Living room AP", mac_hint: "…:2a", ip: "192.168.1.2" }],
          },
          {
            device_id: "d1",
            device_name: "Main router",
            name: "lan2",
            kind: "port",
            label: "",
            port_count: 8,
            uplink_kind: "auto",
            uplink_name: "",
            uplink_port: "",
            uplink_local_port: "eth1",
            rx_bytes: 3e8,
            tx_bytes: 1e8,
            series: ser,
            clients: [{ name: "Desk PC", mac_hint: ":7c", ip: "192.168.1.30", id: "c7" }],
          },
          {
            device_id: "d2",
            device_name: "Living room AP",
            name: "br-lan",
            kind: "bridge",
            label: "LAN bridge",
            port_count: 5,
            uplink_kind: "switch",
            uplink_name: "Garage switch",
            uplink_port: "port 4",
            uplink_local_port: "",
            rx_bytes: 7e8,
            tx_bytes: 3e8,
            series: ser,
            clients: [],
          },
          {
            device_id: "d2",
            device_name: "Living room AP",
            name: "lan1",
            kind: "port",
            label: "Living room TV",
            port_count: 5,
            uplink_kind: "switch",
            uplink_name: "Garage switch",
            uplink_port: "port 4",
            uplink_local_port: "",
            rx_bytes: 1e8,
            tx_bytes: 4e7,
            series: ser,
            clients: [{ name: "Living room TV", mac_hint: ":5e", ip: "192.168.1.31", id: "c6" }],
          },
          {
            device_id: "d2",
            device_name: "Living room AP",
            name: "lan2",
            kind: "port",
            label: "Desk PC",
            port_count: 5,
            uplink_kind: "switch",
            uplink_name: "Garage switch",
            uplink_port: "port 4",
            uplink_local_port: "",
            rx_bytes: 1e8,
            tx_bytes: 3e7,
            series: ser,
            clients: [{ name: "Desk PC", mac_hint: ":7c", ip: "192.168.1.30", id: "c7" }],
          },
          {
            device_id: "d2",
            device_name: "Living room AP",
            name: "lan3",
            kind: "port",
            label: "",
            port_count: 5,
            uplink_kind: "switch",
            uplink_name: "Garage switch",
            uplink_port: "port 4",
            uplink_local_port: "",
            rx_bytes: 0,
            tx_bytes: 0,
            series: ser,
            clients: [],
          },
          {
            device_id: "d2",
            device_name: "Living room AP",
            name: "lan4",
            kind: "port",
            label: "",
            port_count: 5,
            uplink_kind: "switch",
            uplink_name: "Garage switch",
            uplink_port: "port 4",
            uplink_local_port: "",
            rx_bytes: 0,
            tx_bytes: 0,
            series: ser,
            clients: [],
          },
          {
            device_id: "d2",
            device_name: "Living room AP",
            name: "phy0-ap0",
            kind: "wifi",
            label: "HomeWiFi · 5 GHz",
            channel: 36,
            port_count: 5,
            uplink_kind: "switch",
            uplink_name: "Garage switch",
            uplink_port: "port 4",
            uplink_local_port: "",
            rx_bytes: 5e8,
            tx_bytes: 2e8,
            series: ser,
            clients: [
              { name: "Pixel 8", mac_hint: "…:ab" },
              { name: "Laptop", mac_hint: "…:3f" },
            ],
          },
          {
            device_id: "d2",
            device_name: "Living room AP",
            name: "phy1-ap0",
            kind: "wifi",
            label: "HomeWiFi · 2.4 GHz",
            channel: 6,
            port_count: 5,
            uplink_kind: "switch",
            uplink_name: "Garage switch",
            uplink_port: "port 4",
            uplink_local_port: "",
            rx_bytes: 2e8,
            tx_bytes: 9e7,
            series: ser,
            clients: [{ name: "Thermostat", mac_hint: "…:77" }],
          },
        ],
      } satisfies T.UsageView,
    ];
  }
  if (p === "/api/usage" && method === "GET") {
    const hours = Number(new URLSearchParams(path.split("?")[1] ?? "").get("hours")) || 24;
    const end = Math.floor(Date.now() / 3600000) * 3600000,
      series = Array.from({ length: hours }, (_, i) => ({
        hour: new Date(end - (hours - 1 - i) * 3600000).toISOString(),
        rx_bytes: Math.round((1 + Math.sin(i / 3)) * 4e7 + 1e7),
        tx_bytes: Math.round(6e6 + i * 3e5),
      }));
    const sum = (k: "rx_bytes" | "tx_bytes") => series.reduce((s, x) => s + x[k], 0);
    return [
      200,
      {
        enabled: true,
        hours,
        interfaces: [
          {
            device_id: "d1",
            device_name: "Main router",
            name: "eth1",
            kind: "wan",
            rx_bytes: sum("rx_bytes"),
            tx_bytes: sum("tx_bytes"),
            port_count: 0,
            uplink_kind: "auto",
            uplink_name: "",
            uplink_port: "",
            uplink_local_port: "",
            label: "",
            series,
            clients: [],
          },
          {
            device_id: "d1",
            device_name: "Main router",
            name: "br-lan",
            kind: "bridge",
            rx_bytes: sum("tx_bytes"),
            tx_bytes: sum("rx_bytes"),
            port_count: 0,
            uplink_kind: "auto",
            uplink_name: "",
            uplink_port: "",
            uplink_local_port: "",
            label: "",
            series,
            clients: [],
          },
        ],
      } satisfies T.UsageView,
    ];
  }
  if (/^\/api\/devices\/[^/]+\/dhcp-reservations\/preview$/.test(p) && method === "POST") {
    if (demoHas("ap_only")) {
      return [
        409,
        {
          error:
            "Reservations need a managed DHCP server. Your router's DHCP is handled elsewhere.",
          code: "router_required",
        },
      ];
    }
    return demoReservationPreview(body);
  }
  if (/^\/api\/devices\/[^/]+\/reserve-address\/preview$/.test(p) && method === "POST") {
    const id = p.split("/")[3];
    const dev = devices.find((d) => d.id === id);
    if (!dev || demoHas("ap_only"))
      return [409, { error: "Reservations need a managed DHCP server.", code: "router_required" }];
    return demoReservationPreview({
      op: "add",
      ip: dev.address,
      name: dev.name.toLowerCase().replace(/[^a-z0-9]+/g, "-"),
      macs: ["a4:2b:b0:00:01:cd"],
      acknowledge_client_impact: body?.acknowledge_client_impact,
    });
  }
  if (/^\/api\/dhcp-reservation-changes\/[0-9]+\/apply$/.test(p) && method === "POST") {
    if (demoHas("ap_only")) {
      return [
        409,
        {
          error:
            "Reservations need a managed DHCP server. Your router's DHCP is handled elsewhere.",
          code: "router_required",
        },
      ];
    }
    return demoReservationApply();
  }
  if (p === "/api/ipam") {
    if (demoHas("ob3-router=prep-cmd")) {
      return [
        200,
        {
          ...ipam,
          subnets: ipam.subnets.map((s, i) =>
            i === 0
              ? {
                  ...s,
                  router_address: "192.168.10.1",
                  cidr: "192.168.10.0/24",
                  pool_start: "192.168.10.100",
                  pool_end: "192.168.10.249",
                }
              : s,
          ),
        },
      ];
    }
    return [200, { ...ipam }];
  }
  if (p === "/api/ipam/plan")
    return [
      200,
      { mode: "ask", roles: [], tagged: [], proposals: [], suggestions: [] } satisfies T.IpamPlan,
    ];
  if (p === "/api/ipam/auto")
    return [200, { rules: [], changes: [], daily_cap: 5 } satisfies T.IpamAuto];
  if (p === "/api/ipam/stale-rules") return [200, { rules: [], daily_cap: 5, grace_hours: 24 }];
  if (p === "/api/wifi/roaming-excluded") return [200, { ssids: [] }];
  if (p === "/api/wifi/roaming-check")
    return [200, { ...roaming, devices_without_snapshot: demoMissingSnapshots }];
  if (p === "/api/settings/best-practice")
    return [
      200,
      {
        dismissed: [],
        findings: [
          {
            device_id: "d1",
            device_name: "Upstairs AP",
            code: "ap_dhcp_on",
            severity: "warning",
            title: "This access point hands out addresses (DHCP)",
            reason:
              "Two DHCP servers on one network give clients conflicting addresses. Turn it off unless this is deliberate.",
          },
        ],
        devices_without_snapshot: ["Garage AP"],
        oldest_snapshot_at: ago(300),
        devices_checked: 3,
        offline: [
          { device_id: "d4", device_name: "Garage AP", role: "access_point", since: ago(190) },
        ],
      } satisfies T.PracticeReport,
    ];
  if (p === "/api/firmware/releases")
    return [
      200,
      {
        releases: [
          { version: "24.10.4", branch: "24.10", snapshot: false, release_candidate: false },
          { version: "25.12.0", branch: "25.12", snapshot: false, release_candidate: true },
        ],
      } satisfies { releases: T.FirmwareRelease[] },
    ];
  if (p === "/api/firmware/settings") {
    if (method === "PUT") {
      if (typeof body?.build_server_url === "string")
        firmwareSettings.build_server_url = body.build_server_url;
      if (typeof body?.build_server_enabled === "boolean")
        firmwareSettings.build_server_enabled = body.build_server_enabled;
      firmwareSettings.updated_at = now();
    }
    return [200, firmwareSettings satisfies T.FirmwareSettings];
  }
  if (p === "/api/radius/enabled" && method === "PUT") {
    demoRadiusOn = body?.enabled === true;
    return [200, { enabled: demoRadiusOn }];
  }
  if (p === "/api/radius")
    return [
      200,
      {
        enabled: demoRadiusOn,
        env_managed: false,
        install: "docker",
        key_ready: true,
        listen_addr: demoRadiusOn ? ":1812" : "",
        dropped_packets: 0,
        clients: [],
        certificate: null,
        server_address: "",
      } satisfies T.RadiusStatus,
    ];
  if (p === "/api/home-assistant")
    return [
      200,
      {
        enabled: false,
        host: "",
        port: 1883,
        tls: false,
        ca_pem: "",
        username_set: false,
        password_set: false,
        topic_prefix: "openmanage",
        discovery_prefix: "homeassistant",
        published_rooms: 0,
        status: "",
        message: "",
        last_attempt_at: null,
        last_success_at: null,
        updated_at: now(),
      } satisfies T.HomeAssistantSettings,
    ];
  if (p === "/api/home-assistant/api")
    return [
      200,
      {
        enabled: true,
        url: "http://192.168.1.20:8123",
        ca_pem: "",
        token_set: true,
        status: "ok",
        message: "Read 3 areas and 2 Zigbee presence hints.",
        last_sync_at: ago(12 * 60_000),
        areas: [
          { area_id: "living", name: "Living room", room_id: "r1", devices: 1 },
          { area_id: "kitchen", name: "Kitchen", room_id: "r2", devices: 0 },
        ],
        anchors: [],
        zigbee_hints: [
          {
            entity_id: "binary_sensor.living_motion",
            device_name: "Living room Zigbee motion",
            area_id: "living",
            room_id: "r1",
            sensor_kind: "motion",
            occupied: true,
            last_changed: ago(2),
          },
          {
            entity_id: "binary_sensor.kitchen_occ",
            device_name: "Kitchen Zigbee occupancy",
            area_id: "kitchen",
            room_id: "r2",
            sensor_kind: "occupancy",
            occupied: false,
            last_changed: ago(45),
          },
        ],
        rooms: [
          { id: "r1", name: "Living room" },
          { id: "r2", name: "Kitchen" },
          { id: "r3", name: "Bedroom" },
        ],
      },
    ];
  if (p === "/api/wifi/roaming-profile/preview") {
    roamingApplied = false;
    return [
      202,
      {
        id: 1,
        kind: "apply",
        status: "previewing",
        ssid: body?.ssid || "HomeWiFi",
        mobility_domain: "",
        entries: [],
        warnings: [],
        detail: "",
        created_at: now(),
        started_at: null,
        finished_at: null,
        undone: false,
        can_undo: false,
      } satisfies T.RoamingRun,
    ];
  }
  if (p === "/api/wifi/roaming-profile/runs")
    return [
      200,
      [
        {
          id: 1,
          kind: "apply",
          ssid: "HomeWiFi",
          status: roamingApplied ? "applied" : "previewed",
          mobility_domain: "4f57",
          entries: [
            {
              device_id: "d2",
              device_name: "Living room AP",
              status: roamingApplied ? "applied" : "ready",
              variant: "full",
              sections: [
                {
                  section: "default_radio0",
                  band: "5g",
                  changes: [
                    { option: "ieee80211r", before: null, after: "1" },
                    { option: "ieee80211k", before: null, after: "1" },
                  ],
                },
              ],
            },
            {
              device_id: "d3",
              device_name: "Upstairs AP",
              status: roamingApplied ? "applied" : "ready",
              variant: "full",
              sections: [
                {
                  section: "default_radio0",
                  band: "5g",
                  changes: [{ option: "ieee80211r", before: null, after: "1" }],
                },
              ],
            },
          ],
          warnings: [],
          detail: "",
          created_at: now(),
          started_at: null,
          finished_at: null,
          undone: false,
          can_undo: false,
        },
      ],
    ];
  if (/^\/api\/wifi\/roaming-profile\/[0-9]+\/apply$/.test(p)) {
    roamingApplied = true;
    return [200, { id: 1, status: "applied", entries: [], warnings: [], detail: "" }];
  }
  if (p === "/api/chat-destinations" && method === "GET")
    return [
      200,
      [
        {
          id: "cd1",
          kind: "telegram",
          label: "Family chat",
          disabled: false,
          accept_commands: false,
          bot_key_text: false,
          created_at: now(),
        },
      ],
    ];
  if (
    p === "/api/firmware/rollouts" ||
    p === "/api/firmware/hardware-qualifications" ||
    p === "/api/package-sources" ||
    p === "/api/chat-destinations" ||
    p === "/api/network-users" ||
    p === "/api/wifi/roaming-profile/runs" ||
    p === "/api/shared-settings/runs"
  )
    return [200, []];
  if (p === "/api/shared-settings")
    return [
      200,
      {
        entries: [],
        keys: [
          {
            key: "system.timezone",
            label: "Timezone",
            kind: "string",
            help: "POSIX timezone string, e.g. UTC or EST5EDT.",
          },
          {
            key: "system.ntp.server",
            label: "NTP servers",
            kind: "list",
            help: "One hostname or IP per line.",
          },
        ],
        resolutions: [
          {
            device_id: "d1",
            device_name: "Main router",
            key: "system.timezone",
            label: "Timezone",
            value: "UTC",
            scope_kind: "all",
            scope_ref: "",
            reason: "All devices",
          },
          {
            device_id: "d2",
            device_name: "Living room AP",
            key: "system.timezone",
            label: "Timezone",
            value: "UTC",
            scope_kind: "all",
            scope_ref: "",
            reason: "All devices",
          },
        ],
      },
    ];
  if (p === "/api/shared-settings/drift")
    return [
      200,
      {
        devices: [
          {
            device_id: "d2",
            device_name: "Living room AP",
            role: "access_point",
            status: "drifted",
            snapshot_at: now(),
            items: [
              { key: "system.timezone", label: "Timezone", profile: "UTC", current: "EST5EDT" },
            ],
          },
          {
            device_id: "d1",
            device_name: "Main router",
            role: "router",
            status: "in_sync",
            snapshot_at: now(),
            items: [{ key: "system.timezone", label: "Timezone", profile: "UTC", current: "UTC" }],
          },
        ],
      } satisfies { devices: T.SharedDriftEntry[] },
    ];
  if (p === "/api/shared-settings/wifi")
    return [
      200,
      {
        networks: [
          {
            key: "wifi:SG9tZVdpRmk:5g:ieee80211w",
            ssid: "HomeWiFi",
            band: "5g",
            device_names: ["Living room AP", "Upstairs AP"],
          },
        ],
        entries: [],
      } satisfies { networks: T.WifiSharedNetwork[]; entries: T.SharedEntry[] },
    ];
  if (p === "/api/shared-wifi" && method === "GET") return [200, { profiles: [] }];
  if (p === "/api/shared-wifi" && method === "PUT")
    return [
      201,
      {
        key: "wifi-network:SG9tZVdpRmk:5g",
        ssid: body?.ssid || "HomeWiFi",
        band: body?.band || "5g",
        encryption: body?.encryption || "psk2",
        scope_kind: body?.scope_kind || "all",
        scope_ref: body?.scope_ref || "",
        has_secret: true,
      } satisfies T.SharedWifiProfile,
    ];
  if (p === "/api/shared-wifi" && method === "DELETE") return [200, { ok: true }];
  if (p === "/api/shared-wifi/runs") return [200, []];
  if (p === "/api/shared-wifi/drift") return [200, { devices: [] }];
  if (p === "/api/shared-wifi/preview")
    return [
      201,
      {
        id: 1,
        status: "previewed",
        entries: [
          {
            device_id: "d2",
            device_name: "Living room AP",
            section: "default_radio0",
            status: "ready",
            change_id: 1,
          },
        ],
        warnings: ["Every access point restarts briefly and clients disconnect."],
        detail: "",
        created_at: now(),
      } satisfies T.SharedWifiRun,
    ];
  if (/^\/api\/shared-wifi\/runs\/[0-9]+\/apply$/.test(p))
    return [202, { id: 1, status: "applying" }];
  if (p === "/api/shared-settings/adopt") return [200, { ok: true }];
  if (p === "/api/wifi/channel-congestion" && method === "GET")
    return [200, demoChannelCongestion()];
  if (p === "/api/wifi/auto-channel") {
    if (method === "PUT") {
      autoChannel = {
        ...autoChannel,
        enabled: !!body?.enabled,
        allow_dfs: !!body?.allow_dfs,
        quiet_enabled: !!body?.quiet_enabled,
        quiet_start: body?.quiet_start ?? autoChannel.quiet_start,
        quiet_end: body?.quiet_end ?? autoChannel.quiet_end,
        window_enabled: body?.window_enabled !== false,
        window_start: body?.window_start ?? autoChannel.window_start,
        window_end: body?.window_end ?? autoChannel.window_end,
        window_tz: body?.window_tz ?? autoChannel.window_tz,
      };
    }
    return [
      200,
      method === "PUT"
        ? autoChannel
        : {
            settings: autoChannel,
            radios: [
              {
                device_id: "d2",
                device_name: "Living room AP",
                radio: "radio0",
                band: "5g",
                channel: 52,
                action: "keep",
                cost_now: 12.4,
                cost_best: 12.4,
                reason: "The least congested channel it can use.",
              } satisfies T.AutoChannelRadio,
              ...(demoStress
                ? ["d3", "d4", "d5"].map(
                    (id, i) =>
                      ({
                        device_id: id,
                        device_name: "AP" + (i + 1),
                        radio: "radio0",
                        band: "5g",
                        channel: 36,
                        action: "keep",
                        cost_now: 8.1,
                        cost_best: 8.1,
                        reason: "The least congested channel it can use.",
                        ...(demoDfsApplied.has(id)
                          ? { dfs_region: "ETSI", country: "IN" }
                          : {
                              dfs_region: "UNSET",
                              country: "IN",
                              dfs_note:
                                "This device's country (IN) has no radar rules in its regulatory database, so DFS channels cannot be used.",
                              dfs_fix: "available",
                            }),
                      }) satisfies T.AutoChannelRadio,
                  )
                : []),
            ],
            changes: [],
            radar: [
              {
                device_id: "d2",
                device_name: "Living room AP",
                channel: 52,
                count: 3,
                last_seen: ago(120),
              } satisfies T.AutoChannelRadar,
            ],
            paused: "",
            dfs_unlocked: true,
          },
    ];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/wifi\/dfs-rules$/);
  if (m && method === "GET")
    return [
      200,
      {
        state: "fix_available",
        country: "IN",
        region: "UNSET",
        fix_region: "ETSI",
        reason:
          "This device's regulatory database has no radar rules for India. OpenManage can add them (ETSI) from the published rule. Country and power limits do not change.",
        note: {
          rule: "G.S.R. 1048(E), 22 Oct 2018, rule 3",
          rule_url: "https://indiacode.ecourtsindia.com/",
          region_source:
            "TEC essential requirements accept ETSI EN 301 893 or FCC 15.407; DFS-ETSI",
          tpc: "TPC is optional below 500 mW e.i.r.p.",
          reviewed: "2026-12-05",
        },
      },
    ];
  if (m && method === "POST") {
    demoDfsApplied.add(m[1]);
    return [
      200,
      {
        state: "applied",
        country: "IN",
        region: "ETSI",
        reason: "",
        done: true,
        message: "Radar rules are on for IN (ETSI).",
      },
    ];
  }
  if (p === "/api/wifi/auto-channel/preview" && method === "POST")
    return [202, { id: 1, status: "running", created_at: now() }];
  m = p.match(/^\/api\/wifi\/auto-channel\/preview\/([0-9]+)$/);
  if (m)
    return [
      200,
      {
        id: Number(m[1]),
        status: "done",
        created_at: ago(1),
        finished_at: now(),
        result: {
          radios: [
            {
              device_id: "d2",
              device_name: "Living room AP",
              radio: "radio0",
              band: "5g",
              channel: 52,
              action: "keep",
              cost_now: 12.4,
              cost_best: 12.4,
              reason: "The least congested channel it can use.",
            } satisfies T.AutoChannelRadio,
          ],
          applied: 0,
          note: "Nothing was changed.",
        },
      },
    ];
  if (p === "/api/wifi/room-stays")
    return [
      200,
      {
        from: ago(1440),
        to: now(),
        rooms: [
          { room_id: "r1", room_name: "Living room", entries: 4, clients: 3, seconds: 18000 },
          { room_id: "r3", room_name: "Bedroom", entries: 2, clients: 1, seconds: 9000 },
        ],
        clients: [],
        timeline: [],
      } satisfies T.RoomStays,
    ];
  m = p.match(/^\/api\/devices\/([^/]+)\/wiring\/ports$/);
  if (m) return [200, { port: body?.port, label: body?.label ?? "" }];
  m = p.match(/^\/api\/devices\/([^/]+)\/wiring$/);
  if (m)
    return method === "PUT"
      ? [200, body]
      : [
          200,
          {
            port_count: m[1] === "d1" ? 8 : 0,
            uplink_kind: "auto",
            uplink_name: "",
            uplink_port: "",
            local_port: m[1] === "d1" ? "eth1" : "",
          },
        ];
  m = p.match(/^\/api\/devices\/([^/]+)\/maintenance-ops$/);
  if (m) return [200, maintenanceOps];
  if (p === "/api/status/settings") {
    if (method === "PUT" && typeof body?.logs_for_operators === "boolean") {
      demoStatusSettings = { logs_for_operators: body.logs_for_operators };
    }
    return [200, demoStatusSettings];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/status$/);
  if (m) return [200, demoStatus];
  m = p.match(/^\/api\/devices\/([^/]+)\/status\/read$/);
  if (m && method === "POST") {
    demoStatus = { ...demoStatus, read_at: now() };
    return [200, demoStatus];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/health-detail$/);
  if (m && method === "GET") {
    // One demo device has no sensor: its tile is hidden, as on real hardware without one.
    const noSensor = m[1].endsWith("2");
    return [
      200,
      {
        read_at: now(),
        detail: {
          mem_total_kb: 262144,
          mem_available_kb: 131072,
          mem_used_percent: 50,
          load: [0.12, 0.2, 0.15],
          cpus: 2,
          ...(noSensor ? {} : { temperature_c: 52.3, temperature_limit_c: 115 }),
          overlay: { size_kb: 20480, used_kb: 6144, used_percent: 30 },
        },
      },
    ];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/tasks$/);
  if (m && method === "GET") return [200, { ...demoTasks, cron_raw: undefined }];
  m = p.match(/^\/api\/devices\/([^/]+)\/tasks\/read$/);
  if (m && method === "POST") {
    demoTasks = { ...demoTasks, read_at: now() };
    const raw = demoTasks.cron.map((c) => c.schedule + " " + c.command).join("\n") + "\n";
    return [200, { ...demoTasks, cron_raw: raw, cron_hash: "demo-cron-hash" }];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/tasks\/cron$/);
  if (m && method === "POST") {
    const risky = /reboot|firstboot|rm -rf/.test(body?.command ?? body?.raw ?? "");
    if ((body?.kind === "custom" || body?.op === "raw") && body?.confirm_name !== "Main router")
      return [400, { error: "type the device name to confirm" }];
    if (risky && !body?.ack_risks)
      return [
        422,
        {
          error:
            "This can lock you out of the device. A line restarts or powers off the device. Tick the box to go ahead.",
        },
      ];
    if (body?.op === "delete") {
      demoTasks = { ...demoTasks, cron: demoTasks.cron.filter((c) => c.id !== body.id) };
    } else if (body?.op === "raw") {
      return [200, demoTasks];
    } else {
      const command =
        body?.kind === "service"
          ? "/etc/init.d/" + body.name + " " + body.action
          : body?.kind === "script"
            ? body.path
            : body?.kind === "reboot"
              ? "/sbin/reboot"
              : body?.command;
      const row: T.CronTask = {
        id: body?.id || Math.random().toString(16).slice(2, 14),
        schedule: body?.schedule,
        command,
        label: body?.label ?? "",
        kind: body?.kind,
        name: body?.name,
        action: body?.action,
        path: body?.path,
      };
      demoTasks = {
        ...demoTasks,
        cron:
          body?.op === "update"
            ? demoTasks.cron.map((c) => (c.id === row.id ? row : c))
            : [...demoTasks.cron, row],
      };
    }
    return [200, demoTasks];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/tasks\/startup\/read$/);
  if (m && method === "POST")
    return [200, { exists: true, content: demoRcLocal, hash: "demo-hash" }];
  m = p.match(/^\/api\/devices\/([^/]+)\/tasks\/startup$/);
  if (m && method === "POST") {
    if (body?.confirm_name !== "Main router")
      return [400, { error: "type the device name to confirm" }];
    if (/reboot|firstboot/.test(body?.content ?? "") && !body?.ack_risks)
      return [
        422,
        {
          error:
            "This can stop the device starting or lock you out. A line restarts or powers off the device. Tick the box to go ahead.",
        },
      ];
    demoRcLocal = body?.content ?? "";
    demoTasks = {
      ...demoTasks,
      startup: { exists: true, size: demoRcLocal.length, hash: "demo-hash" },
    };
    return [200, { hash: "demo-hash", tasks: demoTasks }];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/services$/);
  if (m && method === "POST") {
    const row = demoStatus.services.find((x) => x.name === body?.name);
    if (!row) return [400, { error: "that is not a valid service name" }];
    if (row.locked && ["stop", "restart", "disable"].includes(body?.action))
      return [400, { error: row.name + " carries the link OpenManage uses." }];
    const next = { ...row };
    if (body?.action === "start" || body?.action === "restart") next.running = true;
    if (body?.action === "stop") next.running = false;
    if (body?.action === "enable") next.enabled = true;
    if (body?.action === "disable") next.enabled = false;
    demoStatus = {
      ...demoStatus,
      services: demoStatus.services.map((x) => (x.name === row.name ? next : x)),
    };
    return [200, { name: row.name, action: body?.action, service: next }];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/wireguard\/install$/);
  if (m && method === "POST") {
    if (body?.confirm_name !== "Main router")
      return [400, { error: "type the device name to confirm the install" }];
    demoStatus = { ...demoStatus, wireguard: { ...demoStatus.wireguard!, installed: true } };
    return [200, { installed: true }];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/wireguard\/key$/);
  if (m && method === "POST")
    return [
      201,
      {
        change: {
          id: 1,
          device_id: m[1],
          config: "network",
          section: body?.section ?? "wg0",
          option: "private_key",
          status: "previewed",
          detail: "",
          created_at: now(),
        },
        acknowledge_disconnect_required: true,
        public_key: "mNq8D0Jg2kO5y1u3bV7rXcEw9TzAaPfLhS4iUeQ6RoY=",
      },
    ];
  m = p.match(/^\/api\/devices\/([^/]+)\/secrets$/);
  if (m && method === "GET") return [200, []];
  m = p.match(/^\/api\/devices\/([^/]+)\/status\/logs$/);
  if (m && method === "POST")
    return [
      200,
      {
        kind: body?.kind === "kernel" ? "kernel" : "system",
        lines: [
          {
            text: "Mon Nov 24 21:10:01 2026 daemon.info dnsmasq[640]: reply example.org is 93.184.216.34",
          },
          { text: "Mon Nov 24 21:09:44 2026 daemon.notice hostapd: wlan1: AP-STA-CONNECTED" },
          {
            text: "Mon Nov 24 21:08:12 2026 kern.warn kernel: [  812.441] br-lan: port 4 entered forwarding",
          },
        ],
        truncated: false,
        read_at: now(),
      } satisfies T.DeviceLogs,
    ];
  m = p.match(/^\/api\/devices\/([^/]+)\/capabilities$/);
  if (m)
    return [
      200,
      {
        bands: m[1] === "d1" && demoHas("ob3-router=no-radios") ? [] : ["2g", "5g"],
        full_wpad: true,
        wpad_known: true,
        hostapd_utils: true,
        switch_known: true,
        switch_kind: "dsa",
        locate_led: m[1] === "d1" ? "status" : undefined,
      } satisfies T.DeviceCapabilities,
    ];
  m = p.match(/^\/api\/devices\/([^/]+)\/path-test$/);
  if (m && method === "POST") {
    const hop = (n: number, addr: string, rtts: number[]) => ({ hop: n, addr, sent: 2, rtts });
    return [
      200,
      {
        hops: [
          hop(1, "192.168.1.1", [0.6, 0.7]),
          hop(2, "", []),
          hop(3, "10.64.0.1", [8.4, 9.1]),
          hop(4, "1.1.1.1", [12.1, 11.8]),
        ],
        destination: hop(0, "", [11.9, 12.4]),
      } satisfies T.PathRound,
    ];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/port-check$/);
  if (m && method === "POST") {
    const open = Number((body as { port?: number } | undefined)?.port) !== 23;
    return [200, { state: open ? "open" : "closed", millis: 4 } satisfies T.PortCheckResult];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/mtu-test$/);
  if (m && method === "POST")
    return [
      200,
      {
        stream: [
          { type: "size", size: 1500, got: false },
          { type: "size", size: 1492, got: true },
          { type: "done", result: { status: "ok", mtu: 1492, silent: false } },
        ] satisfies T.MtuEvent[],
      },
    ];
  if (p === "/api/dns-tools" && method === "GET")
    return [
      200,
      {
        servers: demoDnsServers,
        list_updated: "2026-12-28",
        custom: demoDnsCustom,
        router_address: demoHas("empty") ? "" : "192.168.1.1",
      } satisfies T.DnsTools,
    ];
  if (p === "/api/dns-tools/servers" && method === "PUT") {
    demoDnsCustom = (body?.servers ?? []).map((x: { name: string; address: string }) => ({
      name: x.name || x.address,
      protocol: (/^(https|tls|quic):/.exec(x.address)?.[1] ?? "plain") as T.DnsProtocol,
      address: x.address,
    }));
    return [200, { custom: demoDnsCustom }];
  }
  if (p === "/api/dns-tools/speed" && method === "POST") {
    const results = [...demoDnsCustom, ...demoDnsServers].map((x, i) => {
      const silent = x.protocol === "quic" && i % 2 === 0;
      return {
        ...x,
        median_ms: silent ? null : 8 + ((i * 7) % 30),
        uncached_ms: silent ? null : 38 + ((i * 13) % 90),
        connect_ms: null,
        answered: silent ? 0 : 5,
        total: 5,
        error: silent ? "no answer in time (may be blocked)" : "",
      };
    });
    const events: T.DnsSpeedEvent[] = [
      { type: "step", text: "Getting the server list and reading your router" },
      { type: "plan", servers: results, intercepted: false, cause: "", to: "" },
      ...results.flatMap((result, index): T.DnsSpeedEvent[] => [
        { type: "start", index },
        { type: "result", index, result },
      ]),
      { type: "done" },
    ];
    return [200, { stream: events }];
  }
  if (p === "/api/dns-tools/check" && method === "POST") {
    const findings: T.DnsFinding[] = [
      {
        key: "intercept",
        status: "ok",
        title: "No interception seen",
        detail: "An address with no DNS server stayed silent.",
      },
      {
        key: "redirect",
        status: "ok",
        title: "Public DNS reaches who you asked",
        detail: "Questions to Cloudflare or Google were answered by them.",
      },
      {
        key: "network",
        status: "ok",
        title: "Who sees your DNS",
        detail:
          "Questions from 192.168.1.1 reach the internet from Cloudflare, Inc. (162.158.0.1). Your internet provider is Example ISP. If you use a VPN or private DNS and see your provider here, DNS is leaking.",
      },
      {
        key: "rewrite",
        status: "warn",
        title: "Missing names are rewritten",
        detail:
          "A name that does not exist got the address 203.0.113.9. Some providers do this to show ads.",
      },
    ];
    const events: T.DnsCheckEvent[] = [
      ...findings.flatMap((finding): T.DnsCheckEvent[] => [
        { type: "step", text: "Asking test questions" },
        { type: "finding", finding },
      ]),
      { type: "done" },
    ];
    return [200, { stream: events }];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/tools$/);
  if (m && method === "POST")
    return [
      200,
      {
        tool: body?.tool ?? "ping",
        target: body?.target ?? "",
        output:
          body?.tool === "traceroute"
            ? " 1  192.168.1.1  1.2 ms\n 2  10.0.0.1  8.4 ms\n 3  1.1.1.1  12.1 ms"
            : body?.tool === "host"
              ? "Name:      openwrt.org\nAddress 1: 64.226.122.113"
              : "PING 1.1.1.1 (1.1.1.1): 56 data bytes\n64 bytes from 1.1.1.1: seq=0 ttl=56 time=9.8 ms\n64 bytes from 1.1.1.1: seq=1 ttl=56 time=9.4 ms",
        ran_at: now(),
      } satisfies T.DeviceToolResult,
    ];
  m = p.match(/^\/api\/devices\/([^/]+)\/led-status(\/try)?$/);
  if (m) {
    if (m[2] && method === "POST") return [200, { state: body?.state ?? "ok" }];
    if (method === "PUT") {
      demoLed = {
        enabled: !!body?.enabled,
        group: String(body?.group || "status"),
        judge: body?.judge === "gateway" ? "gateway" : "internet",
        custom: !!body?.mapping,
        mapping: (body?.mapping as Record<string, T.LedStyle> | null) ?? null,
      };
      return [200, { status: demoLedView(), restored: true }];
    }
    return [200, demoLedView()];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/locate$/);
  if (m && method === "POST")
    return [200, body?.stop ? { led: "status", stopped: true } : { led: "status", seconds: 30 }];
  m = p.match(/^\/api\/devices\/([^/]+)\/config-change-batches$/);
  if (m) {
    const devId = m[1];
    const existing = demoBatchesCache.get(devId) ?? [];
    if (method !== "POST") return [200, existing];
    const batch: T.ConfigChangeBatchRecord = {
      id: demoBatchNextId++,
      device_id: devId,
      setting: "settings.batch",
      label: "Settings batch",
      old_value: "",
      new_value: "",
      status: "previewed",
      changes: (body?.changes ?? []) as T.ConfigBatchItem[],
      disruption_acknowledged: true,
      ...demoImpact((body?.changes ?? []) as { setting?: string; config?: string }[]),
      detail: "",
      created_at: now(),
      expires_at: now(),
      finished_at: null,
    };
    demoBatchesCache.set(devId, [batch, ...existing]);
    return [201, batch];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/config-change-batches\/([0-9]+)\/undo$/);
  if (m && method === "POST")
    return [
      201,
      {
        id: demoBatchNextId++,
        device_id: m[1],
        setting: "settings.batch",
        label: "Settings batch",
        old_value: "",
        new_value: "",
        status: "previewed",
        undo_of: Number(m[2]),
        changes: [],
        disruption_acknowledged: true,
        detail: "",
        created_at: now(),
        expires_at: now(),
        finished_at: null,
      } satisfies T.ConfigChangeBatchRecord,
    ];
  m = p.match(/^\/api\/devices\/([^/]+)\/config-change-batches\/([0-9]+)\/apply$/);
  if (m && method === "POST") {
    const devId = m[1];
    const batchId = Number(m[2]);
    const list = demoBatchesCache.get(devId) ?? [];
    const target = list.find((b) => b.id === batchId);
    const ds = getDemoDeviceSettings(devId);
    for (const ch of target?.changes ?? []) {
      const pkg = ch.config ? ds.packages[ch.config] : undefined;
      if (!pkg) continue;
      if (ch.op === "add_section" && ch.section_type) {
        const newId = `cfg0100${String(demoSectionNextId++).padStart(2, "0")}`;
        pkg.sections = [
          ...pkg.sections,
          {
            name: newId,
            type: ch.section_type,
            options: Object.entries(ch.values ?? {}).map(([name, value]) => ({
              name,
              value,
              secret: false,
            })),
          },
        ];
      } else if (ch.op === "delete_section" && ch.section) {
        pkg.sections = pkg.sections.filter((s) => s.name !== ch.section);
      } else if (ch.op === "edit_section" && ch.section) {
        const sec = pkg.sections.find((s) => s.name === ch.section);
        if (sec) {
          for (const [name, value] of Object.entries(ch.values ?? {})) {
            const opt = sec.options.find((o) => o.name === name);
            if (opt) opt.value = value;
            else sec.options.push({ name, value, secret: false });
          }
        }
      } else if (ch.op === "reorder" && ch.section_type && ch.order) {
        const others = pkg.sections.filter((s) => s.type !== ch.section_type);
        const byName = new Map(
          pkg.sections.filter((s) => s.type === ch.section_type).map((s) => [s.name, s]),
        );
        const reordered = ch.order
          .map((id) => byName.get(id))
          .filter((s): s is T.DeviceSettingsSection => Boolean(s));
        pkg.sections = [...others, ...reordered];
      }
    }
    const applied: T.ConfigChangeBatchRecord = {
      id: batchId,
      device_id: devId,
      setting: "settings.batch",
      label: "Settings batch",
      old_value: "",
      new_value: "",
      status: "applied",
      can_undo: true,
      changes: target?.changes ?? [],
      detail: "Settings applied in the demo.",
      created_at: target?.created_at ?? now(),
      expires_at: target?.expires_at ?? now(),
      finished_at: now(),
    };
    demoBatchesCache.set(
      devId,
      list.map((b) => (b.id === batchId ? applied : b)),
    );
    return [200, applied];
  }
  if (p === "/api/network/links") {
    if (method === "PUT") {
      const row: T.ConnectionLink = {
        ...body,
        state: "confirmed",
        confidence: 100,
        source: "topology",
        first_seen: now(),
        last_seen: now(),
      };
      demoConnectionLinks = [
        ...demoConnectionLinks.filter(
          (l) => !(l.child_kind === row.child_kind && l.child_id === row.child_id),
        ),
        row,
      ];
      return [200, { ok: true }];
    }
    return [200, demoConnectionLinks];
  }
  m = p.match(/^\/api\/network\/links\/([^/]+)\/([^/]+)$/);
  if (m && method === "DELETE") {
    demoConnectionLinks = demoConnectionLinks.filter(
      (l) =>
        !(l.child_kind === decodeURIComponent(m![1]) && l.child_id === decodeURIComponent(m![2])),
    );
    return [200, { ok: true }];
  }
  if (p === "/api/network/switches") {
    if (method === "POST") {
      const s = {
        id: "s" + (networkSwitches.length + 1),
        name: body?.name || "New switch",
        address: body?.address || "",
        port_count: body?.port_count ?? 0,
        managed: Boolean(body?.managed),
        notes: body?.notes || "",
        uplink_kind: body?.uplink_kind || "auto",
        uplink_name: body?.uplink_name || "",
        uplink_port: body?.uplink_port || "",
        uplink_local_port: body?.uplink_local_port || "",
        created_at: now(),
        updated_at: now(),
      };
      networkSwitches = [...networkSwitches, s];
      return [201, s];
    }
    return [200, networkSwitches];
  }
  m = p.match(/^\/api\/network\/switches\/([^/]+)$/);
  if (m) {
    if (method === "DELETE") {
      networkSwitches = networkSwitches.filter((s) => s.id !== m![1]);
      return [200, { ok: true }];
    }
    if (method === "PATCH") {
      networkSwitches = networkSwitches.map((s) =>
        s.id === m![1]
          ? {
              ...s,
              ...body,
              port_count: body?.port_count ?? s.port_count,
              managed: body?.managed !== undefined ? Boolean(body.managed) : s.managed,
              updated_at: now(),
            }
          : s,
      );
      return [200, networkSwitches.find((s) => s.id === m![1]) ?? {}];
    }
    return [404, { error: "Not available in the demo" }];
  }
  if (p === "/api/network/link-events")
    return [
      200,
      {
        events: [
          {
            device_id: "d1",
            device_name: "Main router",
            port: "lan2",
            up: true,
            speed_mbps: 100,
            prev_up: false,
            at: new Date(Date.now() - 36e5).toISOString(),
          },
          {
            device_id: "d1",
            device_name: "Main router",
            port: "lan2",
            up: false,
            prev_up: true,
            prev_speed_mbps: 100,
            at: new Date(Date.now() - 36e5 - 7000).toISOString(),
          },
        ],
      },
    ];
  if (p === "/api/network/topology" || p === "/api/network/topology/refresh")
    return [
      200,
      {
        checked_at: now(),
        devices: [
          {
            device_id: "d1",
            device_name: "Main router",
            address: "192.168.1.1",
            role: "router",
            status: "ready",
            release: "24.10.4",
            switch: "dsa",
            ports: [
              { name: "lan1", kind: "ethernet", present: true, up: true, speed_mbps: 1000 },
              { name: "lan2", kind: "ethernet", present: true, up: true, speed_mbps: 100 },
              { name: "lan3", kind: "ethernet", present: true, up: true, speed_mbps: 2500 },
              { name: "lan4", kind: "ethernet", present: true, up: false },
            ],
            wan_ports: [
              { name: "wan", kind: "ethernet", present: true, up: true, speed_mbps: 2500 },
            ],
            vpn_ifaces: [{ name: "tailscale0", kind: "tailscale", up: true }],
            vlans: [],
            networks: [
              { name: "wan", proto: "dhcp", device: "wan", disabled: false },
              { name: "wan6", proto: "dhcpv6", device: "wan", disabled: false },
              { name: "wan2", proto: "dhcp", device: "lan4", disabled: false },
              { name: "wg0", proto: "wireguard", disabled: false },
            ],
            uplink_kind: "auto",
            uplink_name: "",
            uplink_port: "",
            uplink_local_port: "eth1",
          },
          {
            device_id: "d2",
            device_name: "Living room AP",
            address: "192.168.1.2",
            role: "access_point",
            status: "ready",
            release: "24.10.4",
            switch: "dsa",
            ports: [
              {
                name: "lan1",
                kind: "ethernet",
                present: true,
                up: true,
                speed_mbps: 1000,
                label: "Living room TV",
              },
            ],
            vlans: [],
            networks: [],
            uplink_kind: "switch",
            uplink_name: "Garage switch",
            uplink_port: "port 4",
            uplink_local_port: "lan1",
          },
          {
            device_id: "d3",
            device_name: "Upstairs AP",
            address: "192.168.1.3",
            role: "access_point",
            status: "ready",
            release: "24.10.2",
            switch: "dsa",
            ports: [{ name: "lan1", kind: "ethernet", present: true, up: true, speed_mbps: 1000 }],
            vlans: [],
            networks: [],
            uplink_kind: "switch",
            uplink_name: "Hall switch",
            uplink_port: "port 2",
            uplink_local_port: "lan1",
          },
          {
            device_id: "d4",
            device_name: "Garage AP",
            address: "192.168.1.4",
            role: "access_point",
            status: "ready",
            release: "23.05.5",
            switch: "swconfig",
            ports: [{ name: "lan1", kind: "ethernet", present: true, up: true, speed_mbps: 1000 }],
            vlans: [],
            networks: [],
            uplink_kind: "switch",
            uplink_name: "Hall switch",
            uplink_port: "port 3",
            uplink_local_port: "lan1",
          },
          {
            device_id: "d7",
            device_name: "Garden AP",
            address: "192.168.1.7",
            role: "access_point",
            status: "ready",
            release: "24.10.4",
            switch: "dsa",
            ports: [{ name: "lan1", kind: "ethernet", present: true, up: true, speed_mbps: 1000 }],
            vlans: [],
            networks: [],
            uplink_kind: "switch",
            uplink_name: "Hall switch",
            uplink_port: "port 5",
            uplink_local_port: "lan1",
          },
        ],
        links: [
          {
            device_id: "d2",
            device_name: "Living room AP",
            behind_device_id: "d1",
            behind_device_name: "Main router",
            port: "lan1",
            kind: "wired",
          },
          {
            device_id: "d7",
            device_name: "Garden AP",
            behind_device_id: "d1",
            behind_device_name: "Main router",
            port: "lan2",
            kind: "wired",
          },
        ],
      } satisfies T.NetworkTopology,
    ];
  if (p === "/api/network/probe" && method === "POST") {
    if (demoHas("empty")) {
      return [
        409,
        {
          error:
            "there is nothing to check yet. Add at least two devices with a verified SSH key, then try again.",
        },
      ];
    }
    if (demoHas("probe=429")) {
      return [
        429,
        { error: "a connection check ran in the last five minutes. Try again in 240 seconds." },
      ];
    }
    if (demoHas("probe=409")) {
      return [
        409,
        {
          error: "cannot check connections now: Living room AP is busy: another task is running",
        },
      ];
    }
    const baseDevices: T.PortProbeDeviceResult[] = [
      ...(demoHas("ap_only")
        ? []
        : [{ device_id: "d1", name: "Main router", probed: true, seen_on: 3 }]),
      { device_id: "d2", name: "Living room AP", probed: true, seen_on: 2 },
      { device_id: "d3", name: "Upstairs AP", probed: true, seen_on: 1 },
      {
        device_id: "d4",
        name: "Garage AP",
        probed: false,
        reason: "Install arping to use this check",
        seen_on: 0,
      },
      { device_id: "d7", name: "Garden AP", probed: true, seen_on: 1 },
      ...(demoHas("stress")
        ? [
            { device_id: "d5", name: stressNames[0], probed: true, seen_on: 2 },
            {
              device_id: "d6",
              name: stressNames[1],
              probed: false,
              reason: "no LAN bridge",
              seen_on: 0,
            },
          ]
        : []),
    ];
    const probed = baseDevices.filter((d) => d.probed).length;
    return [
      200,
      {
        ran_at: now(),
        probed,
        not_probed: baseDevices.length - probed,
        links_updated: 1,
        devices: baseDevices,
      } satisfies T.PortProbeResponse,
    ];
  }
  if (p === "/api/network/vlan-path-tests/preview" && method === "POST" && demoHas("duid-ap")) {
    const ap = devices.find((d) => d.role === "access_point") ?? devices[1];
    return [
      200,
      {
        id: 0,
        vlan_id: Number(body?.vlan_id ?? 20),
        router_device_id: "d1",
        router_name: "Main router",
        ap_device_id: ap.id,
        ap_name: ap.name,
        router_port: "lan4",
        ap_port: "lan",
        status: "blocked",
        findings: [
          {
            severity: "blocker",
            code: "dhcp_duid",
            device_id: ap.id,
            device_name: ap.name,
            text: "This device gets its address by DHCP and sends a DUID client id that changes when its address moves to the new bridge device, so the DHCP server would hand out another address. Give the device a fixed address (a reservation on the DHCP server or a static address on the device) and run the test again.",
          },
        ],
        router_changes: [],
        ap_changes: [],
        created_at: now(),
        expires_at: new Date(Date.now() + 600000).toISOString(),
      },
    ] as [number, unknown];
  }
  if (
    demoHas("ap_only") &&
    method === "POST" &&
    (p === "/api/network/vlan-applies/preview" ||
      p === "/api/network/vlan-path-tests/preview" ||
      p === "/api/guest-wifi/wizard")
  )
    return [
      409,
      {
        error: "Needs your main router to run OpenWrt. Add an OpenWrt router to use this.",
        code: "router_required",
      },
    ];
  if (
    p === "/api/network/vlan-applies" ||
    p === "/api/network/vlan-ap-applies" ||
    p === "/api/network/vlan-ssid-applies" ||
    p === "/api/network/vlan-path-tests"
  )
    return [200, []];
  if (p === "/api/network/vlan-plan") {
    const preset = String(body?.preset ?? "guest");
    const vlanID = Number(
      body?.vlan_id ?? (preset === "iot" ? 30 : preset === "cameras" ? 40 : 20),
    );
    const name = String(body?.name ?? preset);
    const subnet = String(body?.subnet ?? `192.168.${vlanID}.0/24`);
    return [
      200,
      {
        preset,
        name,
        vlan_id: vlanID,
        subnet,
        gateway: subnet.replace(/\.0\/\d+$/, ".1"),
        auto_id: !body?.vlan_id,
        auto_subnet: !body?.subnet,
        read_only: true,
        checked_at: now(),
        findings: [
          {
            severity: "note",
            code: "store_plan",
            text: "Built from stored device snapshots without opening SSH.",
          },
        ],
        devices: [
          {
            device_id: "d1",
            device_name: "Hallway router",
            role: "router",
            status: "ready",
            summary: [
              `Add bridge VLAN ${vlanID} tagged on lan1.`,
              `Add interface ${name} at ${subnet.replace(/\.0\/\d+$/, ".1")}/24.`,
            ],
            changes: [
              {
                path: `network.vlan${vlanID}`,
                kind: "added",
                new: "bridge-vlan",
              },
              {
                path: `network.${name}.proto`,
                kind: "added",
                new: "static",
              },
            ],
          },
        ],
        switches: [
          {
            device_id: "d2",
            device_name: "Living room AP",
            router_device_id: "d1",
            router_name: "Hallway router",
            router_port: "lan1",
            ap_port: "lan1",
            vlan_id: vlanID,
            steps: [
              `Keep VLAN 1 untagged and add VLAN ${vlanID} tagged between Hallway router and Living room AP.`,
            ],
          },
        ],
        switch_recipe: [
          {
            name: "Managed switch (Horaco / SST-WTG4E2S)",
            address: "192.168.1.250",
            model_hint: "Horaco / SST-WTG4E2S (untested recipe)",
            untested: true,
            warning:
              "Untested recipe: OpenManage never writes to managed switches, and this recipe has NOT been verified on real Horaco / SST-WTG4E2S hardware. Do NOT press Save in the switch web UI until Path test (V3) passes.",
            steps: [
              `Create VLAN ${vlanID} in 802.1Q VLAN settings.`,
              `Keep PVID 1 and VLAN 1 untagged on the router and AP ports, and tag VLAN ${vlanID}.`,
              "Do NOT press Save until the Path test passes cleanly.",
            ],
          },
        ],
      } satisfies T.NetworkPlan,
    ];
  }
  if (p === "/api/network/mesh") return [200, buildDemoMeshView()];
  if (p === "/api/network/mesh/precheck" && method === "POST") {
    if (!demoHas("ob6-link")) return [404, { error: "Not available in the demo" }];
    return [200, buildDemoMeshView()];
  }
  if (p === "/api/network/mesh/preview" && method === "POST") {
    if (!demoHas("ob6-link")) return [404, { error: "Not available in the demo" }];
    const mv = buildDemoMeshView();
    const band = body?.band === "2g" ? "2g" : mv.suggested_band;
    const channel =
      typeof body?.channel === "string" && body.channel
        ? body.channel
        : band === "2g"
          ? "1"
          : mv.shared_channel;
    return [
      200,
      {
        band,
        channel,
        mesh_id: typeof body?.mesh_id === "string" && body.mesh_id ? body.mesh_id : mv.mesh_id,
        nodes: mv.nodes,
        blockers: mv.blockers,
        warnings: mv.warnings,
        rollback_seconds: 300,
        unplug_required: true,
        notes: [
          "The mesh key is generated at apply and never shown.",
          "Keep the cable plugged in until the app says the link is stable.",
        ],
      } satisfies T.MeshPreview,
    ];
  }
  if (p === "/api/network/mesh/apply" && method === "POST") {
    if (demoHas("ob6-link=restore")) {
      return [
        200,
        {
          status: "failed",
          mesh_id: typeof body?.mesh_id === "string" ? body.mesh_id : "om-mesh",
          channel: typeof body?.channel === "string" ? body.channel : "36",
          band: typeof body?.band === "string" ? body.band : "5g",
          unplug_ready: false,
          nodes: [
            {
              device_id: "d3",
              name: "Upstairs AP",
              status: "rolled_back",
              detail: "The change was rolled back; the wired configuration is in place.",
              mesh_peers: 0,
              frames_seen: 0,
              unplug_ready: false,
            },
          ],
        } satisfies T.MeshApplyResponse,
      ];
    }
    return [
      200,
      {
        status: "applied",
        mesh_id: typeof body?.mesh_id === "string" ? body.mesh_id : "om-mesh",
        channel: typeof body?.channel === "string" ? body.channel : "36",
        band: typeof body?.band === "string" ? body.band : "5g",
        unplug_ready: !(Array.isArray(body?.no_cable_ids) && body.no_cable_ids.length > 0),
        no_cable: Array.isArray(body?.no_cable_ids) && body.no_cable_ids.length > 0,
        nodes: [
          {
            device_id: "d2",
            name: "Living room AP",
            status: "applied",
            detail: "WPA3 SAE mesh applied with 5-minute rollback protection and read back.",
            mesh_peers: 1,
            frames_seen: 42,
            unplug_ready: true,
          },
        ],
      } satisfies T.MeshApplyResponse,
    ];
  }
  if (p === "/api/network/mesh-groups" && method === "GET") {
    if (!demoHas("mesh-join")) return [404, { error: "Not available in the demo" }];
    const normalGroups: MeshGroupList["groups"] = [
      {
        id: "stored:1",
        name: "Home Wi-Fi",
        derived: false,
        link_health: { state: "ok", summary: "All links healthy" },
        members: [
          {
            device_id: "d2",
            device_name: "Living room AP",
            backhaul: "wired",
            status: "ready",
            link_health: { state: "ok" },
          },
          {
            device_id: "d3",
            device_name: "Hallway AP",
            backhaul: "wired",
            status: demoHas("mesh-pending") ? "pending" : "ready",
            link_health: { state: "ok" },
          },
        ],
      },
      {
        id: "derived:a1",
        name: "Guest Wing",
        derived: true,
        link_health: { state: "ok" },
        members: [
          {
            device_id: "d2",
            device_name: "Living room AP",
            backhaul: "wired",
            status: "ready",
            link_health: { state: "ok" },
          },
          {
            device_id: "d4",
            device_name: "Guest AP",
            backhaul: "wifi",
            parent_device_id: "d2",
            status: "ready",
            link_health: { state: "ok", signal_dbm: -61, peers: 1 },
          },
        ],
      },
    ];
    const stressGroups: MeshGroupList["groups"] = [
      "Downstairs Studio And Guest Wing Mesh AP",
      "Upstairs Hallway Extended Wi-Fi Mesh 5GHz",
      "Garden Office Detached Shed Link Network",
      "Basement Workshop Concrete Wall Relay Net",
      "Attic Loft Coverage Expansion Group 5G",
      "Garage And Driveway Smart Camera Backhaul",
      "Second Floor Bedroom Roaming Group Alpha",
      "Kitchen Patio Outdoor Mesh Extension Net",
    ].map((gName, idx) => ({
      id: `stored:${idx + 1}`,
      name: gName,
      derived: false,
      link_health: { state: "ok" },
      members: [
        {
          device_id: "d2",
          device_name: "Living room AP",
          backhaul: idx % 2 === 0 ? "wired" : "wifi",
          status: "ready",
          link_health: { state: "ok" },
        },
        {
          device_id: "d3",
          device_name: "Hallway AP",
          backhaul: idx % 2 === 0 ? "wired" : "wifi",
          status: "ready",
          link_health: { state: "ok" },
        },
      ],
    }));
    const list: MeshGroupList = {
      groups: demoHas("stress") ? stressGroups : normalGroups,
      can_start_new: !demoHas("mesh-no-new"),
      default_name: "Home Wi-Fi",
      node_ids: devices
        .filter((d) => d.role === "access_point" || d.role === "router")
        .map((d) => d.id),
    };
    return [200, list];
  }
  if (p === "/api/network/mesh-groups/plan" && method === "POST") {
    if (!demoHas("mesh-join")) return [404, { error: "Not available in the demo" }];
    const backhaul = body?.backhaul === "wifi" ? "wifi" : "wired";
    const blocked = demoHas("mesh-blocker");
    const plan: MeshGroupPlan = {
      device_id: String(body?.device_id ?? "d-new"),
      mode: body?.mode === "new" ? "new" : "join",
      group_id: typeof body?.group_id === "string" ? body.group_id : undefined,
      group_name:
        typeof body?.name === "string" && body.name.trim()
          ? body.name.trim()
          : demoHas("stress")
            ? "Downstairs Studio And Guest Wing Mesh AP"
            : "Home Wi-Fi",
      backhaul,
      partner_device_id:
        typeof body?.partner_device_id === "string" ? body.partner_device_id : "d2",
      steps: stepsForBackhaul(backhaul),
      blockers: blocked
        ? ["Every member needs the same full wpad-mesh package before a Wi-Fi link can be set up."]
        : [],
      warnings:
        backhaul === "wifi"
          ? [
              "This adds a second Wi-Fi hop; speed behind this access point is halved again. Use a cable if you can.",
              "A Wi-Fi mesh uses one shared 5 GHz channel; the current channel spread will be undone.",
            ]
          : [],
      ready: !blocked,
    };
    return [200, plan];
  }
  if (p === "/api/network/mesh-groups/commit" && method === "POST") {
    if (!demoHas("mesh-join")) return [404, { error: "Not available in the demo" }];
    const backhaul = body?.backhaul === "wifi" ? "wifi" : "wired";
    const out: MeshGroupCommitResponse = {
      group_id: 1,
      group_name: typeof body?.group_name === "string" ? body.group_name : "Home Wi-Fi",
      members: [
        {
          device_id: String(body?.device_id ?? "d-new"),
          device_name: "Hallway AP",
          backhaul,
          status: "pending",
          link_health: {},
        },
      ],
      steps: stepsForBackhaul(backhaul),
      pending: true,
    };
    return [201, out];
  }
  if (p === "/api/device-bootstrap/probe" && method === "POST")
    return [200, { host_key_fingerprint: "SHA256:demoFingerprint1234567890abcdef" }];
  if (p === "/api/device-bootstrap" && method === "POST") {
    const newDev: T.Device = {
      id: "d-new",
      name: typeof body?.name === "string" && body.name.trim() ? body.name.trim() : "Hallway AP",
      address: typeof body?.address === "string" ? body.address : "192.168.1.24",
      model: "TP-Link Archer AX23",
      firmware: "OpenWrt 24.10.4",
      status: "online",
      last_seen_at: now(),
      enrollable: false,
      config_drift: false,
      role: body?.role === "router" ? "router" : "access_point",
      dhcp_host: Boolean(body?.dhcp_host),
      has_key: true,
      wifi_absent: false,
    };
    return [201, newDev];
  }
  m = p.match(/^\/api\/network\/mesh-groups\/([^/]+)$/);
  if (m && method === "DELETE") {
    if (!demoHas("mesh-join")) return [404, { error: "Not available in the demo" }];
    return [204, {}];
  }
  m = p.match(/^\/api\/network\/mesh-groups\/([^/]+)\/members\/([^/]+)$/);
  if (m && method === "DELETE") {
    if (!demoHas("mesh-join")) return [404, { error: "Not available in the demo" }];
    if (demoHas("mesh-leave-unavail")) return [405, { error: "Method not allowed" }];
    return [204, {}];
  }
  if (p === "/api/triage/runbooks")
    return [
      200,
      {
        runbooks: [
          {
            id: "internet_down",
            title: "The internet is down",
            description:
              "Checks the router's internet route, then whether it can reach a public address and look up a name.",
            needs_device: false,
          },
          {
            id: "wifi_drops",
            title: "Wi-Fi keeps dropping",
            description:
              "Reads the last day of Wi-Fi history and compares every device with the usual rules. Nothing is sent to a device.",
            needs_device: false,
          },
          {
            id: "device_missing",
            title: "A device is offline",
            description:
              "Looks the device up in OpenManage, then tries to reach it on your network.",
            needs_device: true,
          },
        ],
        devices: devices.map((d) => ({ id: d.id, name: d.name, role: d.role, status: d.status })),
      } satisfies T.RunbookCatalog,
    ];
  m = p.match(/^\/api\/triage\/runbooks\/([^/]+)\/run$/);
  if (m && method === "POST") {
    const copy = runbookCopy[m[1]];
    if (!copy) return [404, { error: "Not available in the demo" }];
    triagePolls = 0;
    triageRun = {
      id: "triage-demo",
      runbook: m[1],
      title: copy.title,
      status: "running",
      device_id: body?.device_id || undefined,
      started_at: now(),
      expires_at: new Date(Date.now() + 600000).toISOString(),
      steps: copy.steps.map((s, i) => ({
        ...s,
        status: i === 0 ? "ok" : "running",
        detail: i === 0 ? "Done." : "",
      })),
    };
    return [202, triageRun];
  }
  if (p === "/api/triage/runs/triage-demo" && method === "GET" && triageRun) {
    triagePolls++;
    if (triagePolls < 3) return [200, triageRun];
    if (triageRun.runbook === "internet_down" && demoHas("ob3-router=wan-down")) {
      return [
        200,
        {
          ...triageRun,
          status: "done",
          steps: triageRun.steps.map((s: any, idx: number) => ({
            ...s,
            status: idx === 0 ? "ok" : "failed",
            detail:
              idx === 0 ? "Route present on wan." : "The router could not reach a public address.",
          })),
          verdict: {
            code: "no_internet",
            severity: "warning",
            text: "The router cannot reach the internet yet. Check your PPPoE login or cable.",
            evidence: {
              figures: [
                { label: "Public address reached", value: 0 },
                { label: "Name looked up", value: 0 },
              ],
            },
            action: { kind: "navigate", path: "/devices", label: "Open devices" },
          },
        } satisfies T.TriageRun,
      ];
    }
    return [
      200,
      {
        ...triageRun,
        status: "done",
        steps: triageRun.steps.map((s: any) => ({ ...s, status: "ok", detail: "Done." })),
        verdict: runbookCopy[triageRun.runbook].verdict,
      } satisfies T.TriageRun,
    ];
  }
  m = p.match(/^\/api\/devices\/([^/]+)\/sqm(\/(check|not-now|speedtest|preview|apply))?$/);
  if (m) {
    if (!demoHas("ob4-sqm")) return [404, { error: "Not available in the demo" }];
    const id = m[1];
    const sub = m[3] ?? "";
    const entry = (demoSqmStore[id] ??= { notNow: false, applied: false, installed: false });
    if (sub === "" && method === "GET") return [200, demoSqmStateFor(id)];
    if ((sub === "check" || sub === "preview") && method === "POST") {
      return [200, demoSqmStateFor(id)];
    }
    if (sub === "not-now" && method === "POST") {
      entry.notNow = true;
      return [200, { not_now: true }];
    }
    if (sub === "speedtest" && method === "POST") {
      const metered = Boolean(body?.metered);
      const result: T.SqmSpeedTest = entry.applied
        ? {
            down_mbps: 193.8,
            up_mbps: 37.9,
            idle_ms: 14,
            loaded_ms: 17,
            host: "Cloudflare",
            metered,
            tested_at: now(),
            varies: false,
          }
        : metered
          ? {
              down_mbps: 184.2,
              up_mbps: 38.4,
              idle_ms: 14,
              loaded_ms: 0,
              host: "Cloudflare",
              metered: true,
              tested_at: now(),
              varies: false,
            }
          : {
              down_mbps: 215.4,
              up_mbps: 42.1,
              idle_ms: 14,
              loaded_ms: 68,
              host: "Cloudflare",
              metered: false,
              tested_at: now(),
              varies: false,
            };
      if (!entry.applied) entry.beforeSpeed = result;
      entry.speed = result;
      return [200, { speed: result, state: demoSqmStateFor(id) } satisfies T.SqmSpeedTestResponse];
    }
    if (sub === "apply" && method === "POST") {
      if (!body?.acknowledge_disconnect) {
        return [
          400,
          {
            error:
              "tick the confirmation: applying SQM restarts the shaper and the internet pauses for a few seconds",
          },
        ];
      }
      entry.installed = true;
      entry.applied = true;
      return [
        200,
        {
          status: "applied",
          detail: "SQM settings applied.",
          change_id: 901,
        } satisfies T.SqmApplyResponse,
      ];
    }
    return [404, { error: "Not available in the demo" }];
  }
  if (method === "GET") return [200, {}];
  return [200, { ok: true, demo: true, error: undefined }];
}

function demoQrSVG() {
  const cells = [];
  for (let y = 0; y < 21; y++)
    for (let x = 0; x < 21; x++) {
      if (
        (x < 3 && y < 3) ||
        (x > 17 && y < 3) ||
        (x < 3 && y > 17) ||
        (x * 7 + y * 13 + x * y) % 3 === 0
      )
        cells.push(`<rect x="${x + 1}" y="${y + 1}" width="1" height="1"/>`);
    }
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 23 23" width="256" height="256" shape-rendering="crispEdges"><rect width="23" height="23" fill="#fff"/><g fill="#111">${cells.join("")}</g></svg>`;
}

function demoChannelCongestion(): T.ChannelCongestionReport {
  const channels2g = Array.from({ length: 14 }, (_, i) => i + 1);
  const channels5g = [
    36, 40, 44, 48, 52, 56, 60, 64, 100, 104, 108, 112, 116, 120, 124, 128, 132, 136, 140, 144, 149,
    153, 157, 161, 165, 169, 173, 177,
  ];
  const radio = (
    band: string,
    current: number,
    busy: Record<number, number>,
    measured = true,
  ): T.ChannelCongestionRadio => {
    const list = band === "2g" ? channels2g : channels5g;
    return {
      band,
      channel: current,
      measured,
      channels: list.map((channel) => ({
        channel,
        busy: busy[channel] ?? 0,
        measured,
        current: channel === current,
      })),
    };
  };
  const devices: T.ChannelCongestionDevice[] = [
    {
      device_id: "d2",
      device_name: "Living room AP",
      scanned_at: ago(14),
      radios: [
        radio("5g", 44, {
          36: 18,
          40: 35,
          44: 82,
          48: 40,
          52: 12,
          56: 7,
          60: 4,
          64: 3,
          100: 8,
          104: 5,
          108: 2,
          112: 1,
          116: 6,
          120: 2,
          124: 1,
          132: 1,
          136: 1,
          149: 3,
          153: 4,
          157: 2,
          161: 1,
        }),
        radio("2g", 6, { 1: 35, 6: 48, 11: 20 }),
      ],
    },
    {
      device_id: "d3",
      device_name: "Upstairs AP",
      scanned_at: ago(16),
      radios: [
        radio(
          "5g",
          100,
          {
            36: 10,
            40: 8,
            44: 15,
            48: 12,
            52: 4,
            56: 3,
            60: 4,
            64: 5,
            100: 55,
            104: 30,
            108: 12,
            112: 8,
            116: 6,
            120: 4,
            124: 3,
            128: 2,
            132: 3,
            136: 2,
            140: 1,
            144: 1,
            149: 8,
            153: 6,
            157: 5,
            161: 4,
            165: 2,
            169: 1,
            173: 1,
          },
          false,
        ),
        radio("2g", 1, { 1: 22, 6: 30, 11: 15 }),
      ],
    },
    { device_id: "d4", device_name: "Garage AP", radios: [] },
    {
      device_id: "d1",
      device_name: "Main router",
      scanned_at: ago(9),
      radios: [
        radio("5g", 36, {
          36: 42,
          40: 20,
          44: 18,
          48: 12,
          52: 6,
          56: 5,
          60: 4,
          64: 2,
          100: 5,
          104: 3,
          108: 2,
          112: 1,
          116: 2,
          120: 1,
          149: 4,
          153: 2,
          157: 2,
          161: 1,
        }),
        radio("2g", 6, { 1: 18, 6: 25, 11: 12 }),
      ],
    },
  ];
  if (demoStress) {
    devices.push(
      {
        device_id: "d5",
        device_name: stressNames[0],
        scanned_at: ago(11),
        radios: [radio("5g", 149, { 36: 14, 40: 12, 44: 18, 48: 22, 149: 64, 153: 38, 157: 20 })],
      },
      {
        device_id: "d6",
        device_name: stressNames[1],
        scanned_at: ago(20),
        radios: [radio("2g", 11, { 1: 48, 6: 60, 11: 33 })],
      },
    );
  }
  return { devices };
}

// Streamed answers, one line at a time, as the server sends a running diagnostic.
function demoStream(lines: unknown[], gapMs: number) {
  const text = new TextEncoder();
  let i = 0;
  const body = new ReadableStream<Uint8Array>({
    async pull(controller) {
      if (i >= lines.length) return controller.close();
      await new Promise((r) => setTimeout(r, gapMs));
      controller.enqueue(text.encode(JSON.stringify(lines[i++]) + "\n"));
    },
  });
  return new Response(body, { headers: { "Content-Type": "application/x-ndjson" } });
}

export function installDemo() {
  const real = window.fetch.bind(window);
  // ?slow=2000 delays every demo answer, to see the waits (docs/dev/ui.md, "Waits").
  const slow = Number(new URLSearchParams(location.search).get("slow")) || 0;
  window.fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
    if (slow) await new Promise((r) => setTimeout(r, slow));
    const url = typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
    if (!url.startsWith("/api/")) return real(input, init);
    const method = (init?.method || "GET").toUpperCase();
    let body: any;
    try {
      body = typeof init?.body === "string" ? JSON.parse(init.body) : undefined;
    } catch {
      /* not JSON */
    }
    if (url.includes("qr.svg")) {
      await new Promise((r) => setTimeout(r, 80));
      return new Response(demoQrSVG(), {
        status: 200,
        headers: { "Content-Type": "image/svg+xml" },
      });
    }
    // Reject unknown request fields like the real server. VITE_DEMO_STRICT=0 is the only
    // escape hatch, for debugging a demo-only route.
    if (import.meta.env.VITE_DEMO_STRICT !== "0" && (body !== undefined || method !== "GET")) {
      const err = checkBody(method, url, body);
      if (err) {
        console.error(`[demo-strict] ${method} ${url}: ${err}`);
        return new Response(JSON.stringify({ error: `json: ${err}` }), {
          status: 400,
          headers: { "Content-Type": "application/json" },
        });
      }
    }
    const res = route(url, method, body) ?? [404, { error: "Not available in the demo" }];
    await new Promise((r) => setTimeout(r, 60));
    const lines = (res[1] as { stream?: unknown[] } | null)?.stream;
    if (lines) return demoStream(lines, slow ? slow / 4 : 20);
    return new Response(JSON.stringify(res[1]), {
      status: res[0],
      headers: { "Content-Type": "application/json" },
    });
  };
}

// Deterministic demo series for the Internet health card: steady line, one short wobble.
function demoInternetHealth(path: string) {
  const range = /range=(1h|7d)/.exec(path)?.[1] ?? "24h";
  const span = range === "1h" ? 3600 : range === "7d" ? 604800 : 86400;
  const bucket = range === "1h" ? 60 : range === "7d" ? 1800 : 300;
  const end = Math.floor(Date.now() / 1000 / bucket) * bucket;
  const n = Math.floor(span / bucket);
  const outStart = end - Math.floor(span * 0.38);
  const outEnd = outStart + 240;
  const mk = (base: number, pub: boolean) =>
    Array.from({ length: n }, (_, i) => {
      const t = end - (n - 1 - i) * bucket;
      const wobble = Math.sin(i / 7) * 2 + ((i * 7919) % 5) * 0.4;
      const slow = pub && i > n * 0.62 && i < n * 0.66;
      const down = pub && t + bucket > outStart && t <= outEnd;
      const ms = base + wobble + (slow ? 22 : 0);
      return {
        t,
        loss: down ? 100 : slow ? 8 : 0,
        ms: down ? null : ms,
        jitter: down ? null : 1.5 + Math.abs(wobble) / 3 + (slow ? 12 : 0),
        lo: down ? null : ms - 1.5 - Math.abs(wobble) / 2,
        hi: down ? null : ms + 3 + Math.abs(wobble) + (slow ? 20 : 0),
      };
    });
  if (demoHas("ap_only"))
    return { enabled: true, device: null, series: [], speed: [], outages: [] };
  const t0 = end - Math.floor(span / 2);
  const speed = [
    { t: end - 86400 * 4, down_mbps: 462, up_mbps: 91, idle_ms: 12, loaded_ms: 22, shaped: false },
    { t: end - 86400 * 3, down_mbps: 468, up_mbps: 92, idle_ms: 12, loaded_ms: 19, shaped: false },
    { t: end - 86400 * 2, down_mbps: 410, up_mbps: 88, idle_ms: 13, loaded_ms: 31, shaped: false },
    { t: end - 86400, down_mbps: 455, up_mbps: 90, idle_ms: 13, loaded_ms: 21, shaped: false },
    { t: end - 600, down_mbps: 471, up_mbps: 94, idle_ms: 12, loaded_ms: 20, shaped: false },
  ];
  return {
    enabled: true,
    device: { id: "d1", name: "Main router" },
    range,
    bucket_s: bucket,
    series: [
      { target: "gateway", points: mk(1, false) },
      { target: "1.1.1.1", points: mk(14, true) },
      { target: "9.9.9.9", points: mk(17, true) },
    ],
    outages: [
      { start: outStart, end: outEnd, seconds: 300, ongoing: false, cause: "provider_link" },
    ],
    summary: {
      uptime_pct: 99.65,
      measured_s: demoHas("ih-short") ? Math.floor(span * 0.3) : span,
      loss_pct: 0.5,
      median_ms: 16.4,
      p95_ms: 27,
      jitter_ms: 2.1,
      baseline_ms: 15.5,
      last_at: end - 20,
    },
    wan: {
      proto: "pppoe",
      addr: "49.37.1.2",
      private: false,
      uptime_s: 93600,
      ip_changes_7d: 1,
      ip_change_at: [t0],
      gateway: "10.64.64.64",
      gateway_ms: 6.2,
      dns_ms: 20,
      checked_at: end - 300,
    },
    speed: speed.filter((s) => s.t >= end - span),
    speed_recent: speed,
  };
}
