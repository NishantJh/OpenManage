export type Device = {
  id: string;
  name: string;
  address: string;
  model: string;
  firmware: string;
  status: "online" | "offline" | "unknown" | "degraded";
  last_seen_at: string;
  enrollable: boolean;
  config_drift: boolean;
  role: "access_point" | "router";
  dhcp_host: boolean;
  has_key: boolean;
  wifi_absent: boolean;
  // Set on the device list when the device has a sensor and was read recently.
  temperature_c?: number;
  temperature_limit_c?: number;
};
export type DeviceStatusRoute = {
  family: string;
  target: string;
  gateway?: string;
  device?: string;
  metric?: number;
  line: string;
};
export type DeviceService = {
  name: string;
  enabled: boolean;
  running: boolean;
  active?: boolean;
  stop_only?: boolean;
  locked: boolean;
};
export type DeviceServiceAction = "start" | "stop" | "restart" | "enable" | "disable";
export type DeviceStatusSnapshot = {
  read_at: string;
  routes: DeviceStatusRoute[];
  connections: { used: number; max: number; nat?: boolean };
  counters: string[];
  processes: { total: number; rows: string[] };
  services: DeviceService[];
  wireguard?: DeviceWireGuard;
};
export type DeviceWireGuard = {
  checked: boolean;
  installed: boolean;
  tunnels: { name: string; public_key: string; listen_port: number }[];
  peers: {
    tunnel: string;
    public_key: string;
    endpoint: string;
    allowed_ips: string;
    last_handshake: number;
    received: number;
    sent: number;
    keepalive: number;
  }[];
};
export type DeviceLogLine = { text: string };
export type DeviceLogs = {
  kind: string;
  lines: DeviceLogLine[];
  truncated: boolean;
  read_at: string;
};
export type StatusSettings = { logs_for_operators: boolean };
export type DeviceCapabilities = {
  bands: string[];
  full_wpad: boolean;
  wpad_known: boolean;
  hostapd_utils: boolean;
  switch_known: boolean;
  switch_kind?: string;
  locate_led?: string;
};
export type LedStyle = { color: string; pattern: string };
export type LedStateView = {
  key: string;
  label: string;
  help: string;
  color: string;
  pattern: string;
  approx: boolean;
  lit: string[];
};
export type LedGroupView = {
  key: string;
  leds: string[];
  colors: string[];
  can_color: boolean;
  can_blink: boolean;
  can_breathe: boolean;
};
export type LedStatus = {
  available: boolean;
  reason?: string;
  enabled: boolean;
  group: string;
  groups: LedGroupView[];
  judge: "internet" | "gateway";
  custom: boolean;
  states: LedStateView[];
  colors: string[];
  patterns: string[];
  current_state?: string;
  other_service?: string;
  last_applied_at?: string;
};
export type DeviceToolResult = {
  tool: string;
  target: string;
  output: string;
  ran_at: string;
};
export type PathHop = { hop: number; addr: string; sent: number; rtts: number[] };
export type PathRound = { hops: PathHop[]; destination: PathHop };
export type PortCheckResult = {
  state: "open" | "closed" | "no_answer" | "blocked";
  millis: number;
};
export type MtuEvent =
  { type: "size"; size: number; got: boolean | null } | { type: "done"; result: MtuResult };
export type MtuResult = {
  status: "ok" | "no_answer" | "no_address";
  mtu: number;
  silent: boolean;
};
export type AuditEvent = {
  id: number;
  username: string;
  action: string;
  resource_type: string;
  resource_id: string;
  details: Record<string, unknown>;
  created_at: string;
};
export type HealthResult = {
  name: string;
  label: string;
  status: "ok" | "error";
  output?: string;
  error?: string;
  duration_ms: number;
};
export type HealthStorage = { size_kb: number; used_kb: number; used_percent: number };
export type HealthDetail = {
  mem_total_kb: number;
  mem_available_kb: number;
  mem_used_percent: number;
  load?: number[];
  cpus?: number;
  temperature_c?: number;
  // Lowest hot/critical limit the sensors report; absent when the kernel exposes none.
  temperature_limit_c?: number;
  overlay?: HealthStorage;
  tmp?: HealthStorage;
  services?: { name: string; running: boolean }[];
  warnings?: string[];
};
export type NetFinding = {
  id: string;
  severity: "ok" | "info" | "warn" | "bad";
  title: string;
  fix?: string;
};
export type NetPing = { sent: boolean; loss_pct: number; avg_ms?: number };
export type HealthNet = {
  checked_at: string;
  findings: NetFinding[] | null;
  wan_iface?: string;
  wan_proto?: string;
  wan_up: boolean;
  wan_uptime_s?: number;
  wan_addr?: string;
  wan_private?: boolean;
  wan_ipv6?: boolean;
  ip_changes_7d: number;
  gateway?: string;
  gateway_ping: NetPing;
  internet_ping: NetPing;
  ipv6_ping: NetPing;
  dns?: { server: string; name: string; ok: boolean; ms: number }[];
  dnssec: "off" | "ok" | "broken" | "unknown";
  ntp_skew_s?: number;
  ntp_running?: boolean;
  uptime_s?: number;
  reboots_24h: number;
  reboots_7d: number;
};
export type HealthResponse = {
  device_id: string;
  checked_at: string;
  status: string;
  results: HealthResult[];
  detail?: HealthDetail;
};
export type MonitoringCheck = {
  id: number;
  device_id: string;
  device_name: string;
  status: "online" | "offline" | "degraded" | "error";
  reason: string;
  started_at: string;
  finished_at: string;
  duration_ms: number;
};
export type MonitoringSettings = {
  enabled: boolean;
  interval_seconds: number;
  snapshots_enabled: boolean;
  snapshot_interval_seconds: number;
  client_tracking_enabled: boolean;
  client_poll_interval_seconds: number;
  backups_enabled: boolean;
  backup_interval_seconds: number;
  backup_retention: number;
  snapshot_retention: number;
  backup_retention_manual: number;
  backup_retention_change: number;
  roam_history_days: number;
  alert_destination_id?: string | null;
  usage_tracking_enabled?: boolean;
  digest_enabled?: boolean;
  digest_weekday?: number;
  digest_hour?: number;
  digest_tz?: string;
  site_history_enabled?: boolean;
  digest_last_sent_at?: string | null;
  server_time?: string;
};
export type ConfigSnapshot = {
  id: number;
  device_id: string;
  captured_at: string;
  last_verified_at: string;
  size_bytes: number;
  option_count: number;
  drift: boolean;
  acknowledged_at: string | null;
};
export type CaptureResult = {
  snapshot: ConfigSnapshot;
  first: boolean;
  changed: boolean;
  change_count: number;
};
export type ConfigChange = {
  path: string;
  kind: "added" | "removed" | "changed";
  old?: string;
  new?: string;
  redacted?: boolean;
};
export type SnapshotChanges = { snapshot_id: number; first: boolean; changes: ConfigChange[] };
export type Role = "admin" | "operator" | "readonly";
export type UserRecord = {
  id: string;
  username: string;
  role: Role;
  created_at: string;
  disabled: boolean;
  disabled_at: string | null;
  two_step?: boolean;
};
export type ConfigChangeRecord = {
  id: number;
  device_id: string;
  setting: string;
  label: string;
  old_value: string;
  new_value: string;
  status: "previewed" | "applying" | "applied" | "rolled_back" | "failed" | "expired";
  detail: string;
  created_at: string;
  expires_at: string;
  finished_at: string | null;
};
export type SettingField = {
  key: string;
  label: string;
  kind: string;
  editable: boolean;
  unlock_required: boolean;
  options?: string[];
  min?: number;
  max?: number;
  secret: boolean;
  group?: string;
  risk: string;
  management?: boolean;
  level?: string;
  help: string;
  config: string;
  section: string;
  option: string;
};
export type SettingsPageSchema = {
  key: string;
  label: string;
  group: string;
  packages: string[];
  fields: SettingField[];
};
export type DependsCond = {
  option: string;
  in: string[];
};
export type OwnerLink = {
  label: string;
  path: string;
  help: string;
};
export type CatalogOption = {
  name: string;
  label: string;
  help: string;
  kind: string;
  required?: boolean;
  placeholder?: string;
  default?: string;
  options?: string[];
  words?: Record<string, string>;
  ref?: string;
  depends?: DependsCond[];
  level?: string;
  restart?: string;
  min?: number;
  max?: number;
};
export type CatalogSection = {
  page: string;
  package: string;
  type: string;
  label: string;
  singular: string;
  help: string;
  can_add: boolean;
  can_delete: boolean;
  ordered: boolean;
  title_from: string;
  name_label?: string;
  name_help?: string;
  level: string;
  owner_link?: OwnerLink;
  options: CatalogOption[];
};
export type DeviceSettingsSchema = {
  pages: SettingsPageSchema[];
  sections?: CatalogSection[];
};
export type PendingSectionOp = {
  id: string;
  op: "add_section" | "delete_section" | "edit_section" | "reorder";
  config: string;
  section?: string;
  section_type: string;
  values?: Record<string, string>;
  order?: string[];
  summary: string;
};
export type ConfigBatchItem = {
  setting: string;
  label: string;
  old_value: string;
  new_value: string;
  op?: "set" | "unset" | "add_section" | "delete_section" | "edit_section" | "reorder";
  config?: string;
  section?: string;
  section_type?: string;
  values?: Record<string, string>;
  old_values?: Record<string, string>;
  order?: string[];
  old_order?: string[];
  created_section?: string;
  default_route?: boolean;
  management?: boolean;
  management_path?: boolean;
  address_change?: boolean;
};
export type ConfigChangeBatchRecord = ConfigChangeRecord & {
  changes: ConfigBatchItem[];
  disruption_acknowledged?: boolean;
  /** Plain reasons the batch touches the management path or makes devices reconnect (preview only). */
  impact?: string[];
  clients_reconnect?: boolean;
  undo_of?: number;
  can_undo?: boolean;
};
export type DeviceSettingsOption = { name: string; value?: string; secret: boolean };
export type DeviceSettingsSection = { name: string; type: string; options: DeviceSettingsOption[] };
export type DeviceSettingsPackage = { version: string; sections: DeviceSettingsSection[] };
export type DeviceWifiCapabilities = {
  wpad_variant: string;
  wpad_package?: string;
  supports_wpa3: boolean;
  supports_owe: boolean;
  wpad_reason?: string;
  smart_home_clients?: number;
};
export type DeviceSettings = {
  device_id: string;
  captured_at: string;
  // When a device last returned this configuration, and who read it (poll, backup, refresh...).
  read_at: string;
  read_source: string;
  packages: Record<string, DeviceSettingsPackage>;
  wifi_capabilities?: DeviceWifiCapabilities;
  fields?: SettingField[];
  interface_fields?: SettingField[];
  dhcp_fields?: SettingField[];
  firewall_fields?: SettingField[];
};
export type NetworkUser = {
  id: string;
  username: string;
  created_at: string;
  disabled: boolean;
  disabled_at: string | null;
};
export type RadiusClient = {
  device_id: string;
  device_name: string;
  address: string;
  created_at: string;
  rotated_at: string;
};
export type RadiusCertificate = {
  ca_fingerprint_sha256: string;
  ca_not_after: string;
  server_name: string;
  server_not_after: string;
};
export type RadiusStatus = {
  enabled: boolean;
  env_managed?: boolean;
  install?: string;
  key_ready?: boolean;
  listen_addr: string;
  dropped_packets: number;
  clients: RadiusClient[];
  certificate: RadiusCertificate | null;
  server_address: string;
};
export type WallMaterial =
  "open" | "glass" | "drywall" | "wood" | "brick" | "concrete" | "coated_glass" | "metal";
export type FloorWalls = { n?: WallMaterial; e?: WallMaterial; s?: WallMaterial; w?: WallMaterial };
// Old plans carry only kind (doorway, door, glass); new doors carry material and state.
export type DoorKind = "doorway" | "door" | "glass";
export type DoorMaterial = "none" | "wood" | "solid_wood" | "glass" | "metal";
export type DoorState = "open" | "closed";
export type FloorDoor = {
  id: string;
  room: string;
  side: "n" | "e" | "s" | "w";
  at: number;
  width: number;
  kind?: DoorKind;
  material?: DoorMaterial;
  state?: DoorState;
  floor?: string;
};
// A wall line that is not a room edge (docs/dev/design/map-walls-doors.md WD5).
export type FreeWall = {
  id: string;
  floor?: string;
  x1: number;
  y1: number;
  x2: number;
  y2: number;
  material: WallMaterial;
};
export type LossOverride = { l24: number; l5: number };
// A storey in the floor plan document. A plan with no floors list reads as one Ground floor.
export type MapFloor = { id: string; name: string; slab?: "concrete" | "wood" };
export type FloorRoom = {
  id: string;
  name: string;
  x: number;
  y: number;
  w: number;
  h: number;
  // Missing means the first floor (docs/device-data.md 9.1).
  floor?: string;
  // Rooms with the same group ID form one joined (e.g. L-shaped) room (docs/device-data.md 9.1).
  group?: string;
  // Wall material per room side; a missing side is drywall (docs/device-data.md 9.1).
  walls?: FloorWalls;
};
export type FloorPlacement = {
  device_id: string;
  x: number;
  y: number;
  floor?: string;
  room_id?: string;
};
export type ImageCrop = { x: number; y: number; w: number; h: number };
export type FloorImage = {
  x: number;
  y: number;
  width_m: number;
  crop?: ImageCrop;
  px_w?: number;
  px_h?: number;
  version?: string;
};
export type RoomPresenceHint = {
  room_id: string;
  occupied: boolean;
  sensor_count: number;
  active_sensors?: string[];
  last_changed?: string;
};
export type FloorPlan = {
  floors?: MapFloor[];
  rooms: FloorRoom[];
  placements: FloorPlacement[];
  doors?: FloorDoor[];
  walls?: FreeWall[];
  loss_overrides?: Record<string, LossOverride>;
  image?: FloorImage;
  default_wall?: WallMaterial;
  room_hints?: RoomPresenceHint[];
  updated_at?: string;
};
export type WifiClient = {
  id: string;
  label: string;
  name: string;
  mac_hint: string;
  /** Guessed device type from the name: phone, tablet, laptop, tv, smart-home or other. */
  type?: string;
  /** Maker from the MAC prefix when the bundled IEEE OUI database knows it. */
  vendor?: string;
  /** Full MAC, admins only. Show with `mac ?? mac_hint`; keep mac_hint as the join key. */
  mac?: string;
  hidden: boolean;
  device_id: string;
  interface: string;
  interface_label?: string;
  /** What the client is on now; left out when not connected or the reading is old. */
  band?: string;
  channel?: number;
  signal_dbm: number | null;
  connected: boolean;
  connected_since?: string;
  last_seen: string;
  estimated_device_id: string;
  placement_confidence: "high" | "medium" | "low" | "associated-only";
  signals: { device_name: string; smoothed_dbm: number; connected: boolean }[];
  room_id?: string;
  room_source?: "" | "calibrated" | "pin" | "home_assistant";
  pinned_room_id?: string;
};
export type NetworkMode = "router" | "ap_only";
export type RouterKind = "openwrt" | "other" | "unknown";
export type RouterCapabilityAction =
  | "preview_vlan_apply"
  | "start_vlan_apply"
  | "preview_vlan_path_test"
  | "run_vlan_path_test"
  | "preview_guest_wizard"
  | "preview_dhcp_reservation"
  | "apply_dhcp_reservation"
  | "apply_device_offload";
export type RouterFingerprint = {
  kind: RouterKind;
  label?: string;
  address: string;
  checked_at: string;
  luci: boolean;
  dropbear: boolean;
};

// NetworkState is the canonical snapshot pages read (plan.md Section 18). generated_at is when
// the server built it, so a page can show how fresh the facts are.
// state_version moves whenever stored device state changes; pages poll it instead of the whole
// snapshot. read_at and read_source say when and how the newest device read reached the store.
export type NetworkState = {
  generated_at: string;
  state_version: number;
  read_at: string | null;
  read_source: string;
  devices: Device[];
  clients: WifiClient[];
  // What the user entered, with who and when (docs/device-data.md section 8).
  user_facts?: { kind: string; key: string; updated_at: string; updated_by?: string }[];
  // Last 24 h of interface traffic with each interface's clients (N3). Null for roles that may
  // not see traffic and when the server could not read it.
  usage?: UsageView | null;
  // C3 puts the connections store in the shared snapshot; the topology graph uses it when the
  // standalone endpoint is unavailable.
  links?: ConnectionLink[];
  // Derived on the server from managed device roles (AP-only mode, AO0/AO2).
  network_mode?: NetworkMode;
  router_kind?: RouterKind;
  router_kind_claim?: string;
};
export type CalibrationRoom = {
  room_id: string;
  room_name: string;
  samples: number;
  // Captures only one access point heard: used for the coverage map, not to tell rooms apart.
  weak?: number;
  last_at: string | null;
  ready: boolean;
};
export type CalibrationCapture = {
  saved: boolean;
  access_points: {
    name: string;
    status: "heard" | "not_heard" | "no_usteer" | "failed";
    dbm?: number;
  }[];
};
export type WifiClientEvent = {
  id: number;
  client_id: string;
  label: string;
  mac_hint: string;
  vendor?: string;
  kind: "connect" | "roam" | "disconnect";
  from_device_id: string | null;
  to_device_id: string | null;
  signal_dbm: number | null;
  at: string;
};
export type DeviceBackup = {
  id: string;
  device_id: string;
  captured_at: string;
  last_verified_at: string;
  scheduled: boolean;
  source: "scheduled" | "manual" | "change";
  /** Restore-point label for a before-a-change backup, e.g. "Before firmware 25.12.6". */
  reason?: string;
  pinned: boolean;
  size_bytes: number;
  file_count: number;
  board_name: string;
  target: string;
  release: string;
  hardware_id: string;
  host_key_fingerprint: string;
  /** Plain reason this backup can never be restored by OpenManage; absent when it can. */
  cannot_restore?: string;
};
export type BackupResult = { backup: DeviceBackup; unchanged: boolean };
export type DeviceRestore = {
  id: number;
  device_id: string;
  backup_id: string;
  status: "running" | "done" | "failed" | "interrupted";
  step: string;
  detail: string;
  created_at: string;
  finished_at: string | null;
};
export type FirmwarePackage = {
  name: string;
  version: string;
  user_installed: boolean;
  hold?: boolean;
};
export type FirmwareManifest = {
  no_radios?: boolean;
  release: string;
  revision: string;
  target: string;
  arch: string;
  board_name: string;
  model: string;
  package_manager: "opkg" | "apk";
  packages: FirmwarePackage[];
  rom_known: boolean;
  user_installed: string[];
  removed_defaults: string[];
  custom_feeds: string[];
  keep_list: string[];
  extroot: boolean;
  overlay_total_kb: number;
  overlay_free_kb: number;
  mem_total_kb: number;
  mem_available_kb: number;
};
export type FirmwareInventory = {
  id: number;
  device_id: string;
  captured_at: string;
  last_verified_at: string;
  manifest: FirmwareManifest;
};
export type FirmwareInventoryResult = {
  inventory: FirmwareInventory;
  first: boolean;
  changed: boolean;
};
export type FirmwareStockDiff = {
  inventory_id: number;
  release: string;
  target: string;
  profile: string;
  profile_title: string;
  stock_count: number;
  added: string[];
  removed: string[];
  note?: string;
};
export type FirmwareSettings = {
  build_server_enabled: boolean;
  build_server_url: string;
  updated_at: string | null;
};
export type FirmwareRelease = {
  version: string;
  branch: string;
  snapshot: boolean;
  release_candidate: boolean;
};
export type FirmwarePlan = {
  version: string;
  // The device has no Wi-Fi radio, so nothing should warn about Wi-Fi.
  no_radios?: boolean;
  version_code: string;
  kernel: string;
  target: string;
  profile: string;
  profile_title: string;
  package_manager: "opkg" | "apk";
  packages: string[];
  kept: string[];
  renamed: { from: string; to: string }[];
  dropped: string[];
  unavailable: string[];
  not_included?: string[];
  removed_defaults: string[];
  blockers: string[];
  warnings: string[];
};

export type FirmwareUpgradeCheck = {
  name: string;
  status: "ok" | "warning" | "failed";
  detail: string;
};
export type FirmwareUpgrade = {
  id: number;
  device_id: string;
  version: string;
  status:
    | "preparing"
    | "ready"
    | "stopped"
    | "flashing"
    | "verifying"
    | "done"
    | "done_with_warnings"
    | "needs_attention";
  step: string;
  detail: string;
  plan: FirmwarePlan | null;
  image_name: string;
  image_sha256: string;
  image_size: number;
  backup_id: string | null;
  created_at: string;
  ready_at: string | null;
  expires_at: string | null;
  finished_at: string | null;
  flash_sent_at: string | null;
  result: FirmwareUpgradeCheck[] | null;
  acknowledged_at: string | null;
};
export type PackageInfo = {
  format: "ipk" | "apk";
  name: string;
  version: string;
  arch: string;
  description: string;
  depends: string[];
  scripts: { name: string; body: string }[];
  installed_size: number;
  unpacked_size?: number;
};
export type PackageSource = {
  id: number;
  name: string;
  version: string;
  arch: string;
  format: "ipk" | "apk";
  sha256: string;
  size: number;
  origin: string;
  status: "pending" | "confirmed";
  info: PackageInfo;
  created_at: string;
  confirmed_at: string | null;
};
export type PackageUpdateCheck = { status: "up_to_date" | "newer"; tag: string; url?: string };
export type PackageInstall = {
  id: number;
  device_id: string;
  source_id: number | null;
  name: string;
  version: string;
  sha256: string;
  status: "running" | "done" | "failed";
  step: string;
  detail: string;
  checks: FirmwareUpgradeCheck[];
  created_at: string;
  finished_at: string | null;
};
export type PackageReinstallBatch = {
  id: number;
  device_id: string;
  source_ids: number[];
  completed: number;
  status: "running" | "done" | "stopped";
  detail: string;
  created_at: string;
  finished_at: string | null;
};
export type PackageReinstall = {
  name: string;
  source_id: number | null;
  version?: string;
  format?: string;
  reason?: string;
};

export type DevicePackageSetSource = {
  name: string;
  mode: "pinned" | "latest";
  source_id?: number;
  version?: string;
};
export type DevicePackageSetRevision = {
  revision: number;
  official_packages: string[];
  removed_defaults: string[];
  sources: DevicePackageSetSource[];
  created_by?: string;
  created_at: string;
  based_on_revision?: number | null;
};
export type DevicePackageSet = {
  device_id: string;
  current_revision: number;
  current?: DevicePackageSetRevision;
  revisions: DevicePackageSetRevision[];
};

export type FirmwareRolloutMember = {
  device_id: string;
  device_name: string;
  model: string;
  current_release: string;
  board_name: string;
  target: string;
  inventory_id: number;
  inventory_digest: string;
  inventory_verified_at: string;
  desired_package_set_revision: number;
  batch_number: number;
  position: number;
  status: string;
  plan?: FirmwarePlan | null;
  plan_digest?: string;
  upgrade_id?: number | null;
  requeued_count?: number;
  guidance?: string;
};
export type FirmwareRollout = {
  id: number;
  version: string;
  status: string;
  canary_device_id: string;
  created_by: string;
  created_at: string;
  updated_at: string;
  current_batch: number;
  max_concurrent_flashes: number;
  started_at?: string | null;
  completed_at?: string | null;
  pause_reason?: string;
  devices: FirmwareRolloutMember[];
};
export type FirmwareHardwareQualification = {
  id: number;
  board_name: string;
  model: string;
  source_release: string;
  target_release: string;
  tested_on: string;
  physical_hardware: boolean;
  upgrade_checks: string[];
  upgrade_outcome: string;
  recovery_method: string;
  recovery_outcome: string;
  evidence_reference: string;
  notes?: string;
  created_by: string;
  created_at: string;
  qualifies: boolean;
};
export type FirmwareRolloutQualificationGap = {
  device_ids: string[];
  board_name: string;
  model: string;
  source_release: string;
  target_release: string;
};
export type FirmwareRolloutQualificationStatus = {
  rollout_id: number;
  qualified: boolean;
  required_hardware: number;
  matched: FirmwareHardwareQualification[];
  missing: FirmwareRolloutQualificationGap[];
};
export type RoamingIssue = { level: "problem" | "note"; code: string; text: string };
export type RoamingMember = {
  device_id: string;
  device_name: string;
  section: string;
  band: string;
  channel: string;
  encryption: string;
  disabled: boolean;
  fast_roaming: boolean;
  neighbor_reports: boolean;
  bss_transition: boolean;
  mobility_domain: string;
};
export type RoamingNetwork = {
  ssid: string;
  members: RoamingMember[];
  issues: RoamingIssue[];
  uniform: boolean;
  excluded?: boolean;
};
export type RoamingStaleDevice = { device_name: string; captured_at: string | null };
export type RoamingReport = {
  networks: RoamingNetwork[];
  devices_without_snapshot: string[];
  oldest_snapshot_at: string | null;
  device_count: number;
  live?: boolean;
  checked_at?: string | null;
  live_devices?: number;
  stale_devices?: RoamingStaleDevice[];
};
export type GuestWifiAP = {
  section: string;
  ssid: string;
  network: string;
  radio: string;
  security: string;
  hidden: boolean;
  disabled: boolean;
  qr_supported: boolean;
  qr_unsupported_reason?: string;
};
export type GuestWifiList = {
  networks: GuestWifiAP[];
  snapshot_captured_at: string | null;
  note?: string;
};
export type GuestWifiGroupDevice = {
  device_id: string;
  device_name: string;
  section: string;
  qr_supported: boolean;
  qr_unsupported_reason?: string;
  snapshot_captured_at?: string | null;
};
export type GuestWifiGroup = {
  key: string;
  ssid: string;
  network: string;
  security: string;
  hidden: boolean;
  disabled: boolean;
  uniform: boolean;
  note?: string;
  devices: GuestWifiGroupDevice[];
  qr_device_id?: string;
  qr_section?: string;
};
export type GuestWifiGroups = { groups: GuestWifiGroup[]; note?: string };
// Shared guest network (E5). A run is one preview, apply or removal; entries carry the
// per-device plan (radio sections, never the passphrase).
export type GuestNetworkRadioPlan = { band: "2g" | "5g" | "6g"; radio: string; section: string };
export type GuestNetworkDevicePlan = {
  device_id: string;
  device_name: string;
  role: "access_point" | "router";
  status: "ready" | "skipped" | "applied" | "failed";
  reason?: string;
  detail?: string;
  radios: GuestNetworkRadioPlan[];
  off_air?: string[];
};
export type GuestNetworkRun = {
  id: number;
  status: "previewed" | "applying" | "applied" | "partial" | "failed" | "undone";
  ssid: string;
  entries: GuestNetworkDevicePlan[];
  detail?: string;
  summary?: string;
  created_at: string;
  started_at?: string;
  finished_at?: string;
  undone: boolean;
  can_undo: boolean;
  undo_blocked_reason?: string;
  disruptive: boolean;
};

export type IpamSubnet = {
  device_id: string;
  device_name: string;
  interface: string;
  router_address: string;
  cidr: string;
  pool_start?: string;
  pool_end?: string;
};
export type IpamAddress = {
  ip: string;
  hostname: string;
  mac_hint: string;
  mac_hints?: string[];
  /** Each MAC's own name in mac_hints order, only while two devices claim the address. */
  mac_names?: string[];
  /** Each of those MACs' own maker, in the same order. */
  mac_vendors?: string[];
  sources: string[];
  seen_on: string[];
  last_seen: string | null;
  subnet: string;
  in_pool: boolean;
  /** Maker and device-type marks, the same as on the Clients page. */
  vendor?: string;
  type?: string;
  label?: string;
  note?: string;
  fixed_ip: boolean;
  reservation_device_id?: string;
  /** Enrolled non-DHCP-host device at this address; offers one-click reserve (admin only). */
  managed_device_id?: string;
  macs?: string[];
  device_guess?: string;
  name_suggestion?: string;
  attachment?: string;
};
export type IpamFixOption = {
  key: string;
  action: "reserve" | "give" | "merge" | "rename" | "remove";
  device_id: string;
  op: "add" | "edit" | "remove";
  section?: string;
  target_ip?: string;
  target_mac?: string;
  target_name?: string;
  ip?: string;
  name?: string;
  from_ip?: string;
  from_ip_prefixes?: string[];
  add_macs?: boolean;
  mac_hints?: string[];
  other_ip?: string;
  live?: boolean;
  lease?: boolean;
};
export type IpamFix = { cause: string; options: IpamFixOption[]; recommended: string };
/** One device behind an address finding: what it is and where it connects (store data only). */
export type IpamHolder = {
  ip: string;
  name?: string;
  guess?: string;
  vendor?: string;
  mac_hint?: string;
  kind: "wifi" | "wired" | "managed" | "unknown";
  where?: string;
  connected?: boolean;
  last_seen?: string;
  client_id?: string;
  device_id?: string;
};
export type IpamConflict = {
  kind: string;
  ip?: string;
  subnet?: string;
  severity: "problem" | "warning" | "note";
  message: string;
  mac_hints?: string[];
  /** Full MACs behind mac_hints, admins only. */
  macs?: string[];
  ips?: string[];
  holders?: IpamHolder[];
  fix?: IpamFix;
};
export type DhcpHostView = { name: string; ip: string; mac_hints: string[]; macs?: string[] };
export type DhcpReservationRecord = {
  id: number;
  device_id: string;
  op: "add" | "edit" | "remove" | "pool";
  section: string;
  status: string;
  detail: string;
  pool?: {
    cidr?: string;
    old: { start: number; limit: number };
    new: { start: number; limit: number };
  };
  created_at: string;
  expires_at: string;
  finished_at: string | null;
  old: DhcpHostView | null;
  new: DhcpHostView | null;
  warnings: string[];
  client_impact: string[];
  client_impact_acknowledged: boolean;
  undo_of?: number;
  can_undo?: boolean;
};
export type IpamAutoRule = {
  device_id: string;
  name: string;
  enabled: boolean;
  action: "reservation" | "pool_exclusion";
  notify_destination_id: string | null;
  notify_label?: string;
  last_check?: string;
  last_check_at?: string;
};
export type IpamAutoChange = {
  id: number;
  device_id: string;
  device_name: string;
  ip: string;
  mac_hint: string;
  rule: "reservation" | "pool_exclusion" | "stale_removal";
  status:
    | "confirming"
    | "waiting"
    | "applying"
    | "applied"
    | "rolled_back"
    | "failed"
    | "undoing"
    | "undone";
  detail: string;
  created_at: string;
  updated_at: string;
  applied_at: string | null;
  undone_at: string | null;
  can_undo: boolean;
  can_rearm: boolean;
};
export type IpamStaleRule = {
  device_id: string;
  name: string;
  enabled: boolean;
  days: number;
  notify_destination_id: string | null;
};
export type IpamAuto = { rules: IpamAutoRule[]; changes: IpamAutoChange[]; daily_cap: number };
export type IpamPlanRole = {
  device_id: string;
  device_name: string;
  name: string;
  start: string;
  end: string;
  clients: number;
};
export type IpamPlanTag = { device_id: string; ip: string; mac_hint: string; role: string };
export type IpamPlanProposal = {
  device_id: string;
  role: string;
  current_ip: string;
  ip: string;
  mac_hint: string;
  moves: boolean;
  reason?: string;
};
export type IpamPlanSuggestion = { device_id: string; ip: string; mac_hint: string; role: string };
export type IpamPlan = {
  mode: "ask";
  roles: IpamPlanRole[];
  tagged: IpamPlanTag[];
  proposals: IpamPlanProposal[];
  suggestions: IpamPlanSuggestion[];
};
export type IpamPlanAutoRule = {
  device_id: string;
  name: string;
  enabled: boolean;
  notify_destination_id: string | null;
  notify_label?: string;
};
export type IpamPlanAutoChange = {
  id: number;
  device_id: string;
  device_name: string;
  ip: string;
  mac_hint: string;
  role: string;
  status: "applying" | "applied" | "failed" | "rolled_back";
  detail: string;
  created_at: string;
  updated_at: string;
  can_undo: boolean;
};
export type IpamPlanAuto = {
  rules: IpamPlanAutoRule[];
  changes: IpamPlanAutoChange[];
  daily_cap: number;
};
export type PoolRange = { start: string; end: string; size: number };
export type PoolSuggestion = {
  device_id: string;
  device_name: string;
  interface: string;
  cidr: string;
  status: "suggest" | "ok" | "none";
  reason?: string;
  current: PoolRange;
  suggested?: PoolRange;
  start_offset?: number;
  limit?: number;
  leases: number;
  fixed: number;
  why: string[];
  conflicts: string[];
  impact: string[];
};
export type IpamFree = { ip: string | null; reason?: string };
export type IpamRouter = {
  device_id: string;
  name: string;
  snapshot_captured_at: string | null;
  polled_at: string | null;
  has_leases: boolean;
};
export type IpamView = {
  network_mode?: NetworkMode;
  subnets: IpamSubnet[];
  addresses: IpamAddress[];
  routers: IpamRouter[];
  conflicts: IpamConflict[];
  notes: string[];
  live_as_of: string | null;
  live_stale: boolean;
  wol_unlocked?: boolean;
};
export type ChatDestination = {
  id: string;
  kind: "telegram" | "discord" | "ntfy" | "gotify";
  label: string;
  disabled: boolean;
  accept_commands: boolean;
  bot_key_text: boolean;
  token_rejected?: boolean;
  created_at: string;
};
export type BotChatRole = {
  id: string;
  role: "qr_only" | "qr_and_create";
  label: string;
  chat_id_masked: string;
  created_at: string;
};
export type GuestBotStatus = {
  killed: boolean;
  enabled_destinations: number;
  allowed_chats: number;
  running_pollers: number;
};
export type WifiPackagePreview = {
  package_manager: string;
  release: string;
  current_package: string;
  current_version: string;
  target_package: string;
  full: boolean;
  eligible: boolean;
  overlay_free_kb: number;
  overlay_total_kb: number;
  tmp_free_kb: number;
  min_flash_kb: number;
  min_tmp_kb: number;
  wifi_up: number;
  hostapd: number;
  bss_transition: number;
  // Packages the apk dependency set would add or upgrade besides the Wi-Fi package.
  also_upgraded: { name: string; from: string; to: string }[];
  checks: FirmwareUpgradeCheck[];
  // The device has no Wi-Fi radio, so there is nothing to offer.
  no_radios?: boolean;
};
export type WifiPackageUpgrade = {
  id: number;
  device_id: string;
  old_package: string;
  old_version: string;
  new_package: string;
  status: "running" | "done" | "failed" | "rolled_back" | "cancelled";
  step: string;
  detail: string;
  checks: FirmwareUpgradeCheck[];
  overlay_free_kb: number;
  tmp_free_kb: number;
  staged_new_kb: number;
  staged_old_kb: number;
  cancel_requested: boolean;
  swap_started_at: string | null;
  created_at: string;
  finished_at: string | null;
};
export type AdvisorFigure = { label: string; value: number; unit: string };
export type AdvisorFixItem = { kind: OptimizeItem["kind"]; device_id?: string; ssid?: string };
export type AdvisorFix = { items: AdvisorFixItem[]; why?: string };
export type AdvisorSuggestion = {
  code: string;
  kind: "setting" | "physical";
  severity: "warning" | "note";
  title: string;
  detail: string;
  setting?: string;
  devices: string[];
  fix?: AdvisorFix;
  evidence: {
    from: string;
    to: string;
    client_count: number;
    clients: { id: string; label: string; mac_hint: string; vendor?: string; mac?: string }[];
    figures: AdvisorFigure[];
  };
};
export type AdvisorReport = {
  generated_at: string;
  from: string;
  to: string;
  hours_seen: number;
  notes: string[];
  types: AdvisorTypeStat[];
  suggestions: AdvisorSuggestion[];
};
export type AdvisorRadioItem = {
  setting: string;
  label: string;
  old_value: string;
  new_value: string;
};
export type AdvisorRadioBatch = {
  device_id: string;
  device_name: string;
  role: string;
  changes: { setting: string; value: string }[];
  items: AdvisorRadioItem[];
};
export type AdvisorRadioSkip = { device_name: string; item: string; reason: string };
export type AdvisorRadioPlan = {
  generated_at: string;
  batches: AdvisorRadioBatch[];
  skipped: AdvisorRadioSkip[];
  physical: string[];
  notes: string[];
};
export type AdvisorTypeStat = {
  type: string;
  label: string;
  clients: number;
  connected_hours: number;
  sticky_hours: number;
  sticky_percent: number;
  roams: number;
  back_and_forth: number;
};
export type LearnedMetrics = {
  days: number;
  roams: number;
  clients: number;
  bounces: number;
  sticky_hours: number;
  connected_hours: number;
  weak_hours: number;
  roams_per_day: number;
  trouble_per_day: number;
  weak_share: number;
};
export type UsteerSettings = {
  enabled: boolean;
  band_steering: boolean;
  ask_to_move: boolean;
  hard_kick: boolean;
  hard_kick_acknowledged_at?: string;
  auto_tune: boolean;
  roam_scan_snr: number;
  roam_trigger_snr: number;
  min_snr: number;
  band_steering_min_snr: number;
  updated_at?: string;
  last_auto_tune_at?: string;
};
export type UsteerDeviceSetup = {
  device_id: string;
  device_name: string;
  status: "ok" | "partial" | "failed" | "pending";
  /** False until the device was read: the installed flags mean nothing then. */
  installed_known?: boolean;
  /** False only when the last read proves "Install & apply" would change nothing. */
  needs_setup?: boolean;
  needs_11k?: boolean;
  usteer_installed: boolean;
  usteer_running: boolean;
  nrsyncd_installed: boolean;
  nrsyncd_running: boolean;
  umdns_running?: boolean;
  config_applied: boolean;
  detail: string;
  checked_at: string | null;
};
export type UsteerTuningSuggestion = {
  setting: string;
  label: string;
  old_value: number;
  new_value: number;
  unit: string;
  reason: string;
  evidence: AdvisorFigure[];
};
export type UsteerTuningStep = {
  id: number;
  source: string;
  setting: string;
  old_value: string;
  new_value: string;
  reason: string;
  trouble_before?: number;
  status: string;
  undone_by_id?: number;
  created_at: string;
};
export type UsteerState = {
  settings: UsteerSettings;
  devices: UsteerDeviceSetup[];
  suggestion?: UsteerTuningSuggestion;
  history: UsteerTuningStep[];
  auto_tune_paused?: string;
  warning?: string;
};
export type WifiScheduleWindow = { days: number[]; start: string; end: string };
export type WifiScheduleApplyStatus = {
  device_id: string;
  device_name: string;
  status: "ok" | "failed" | "removed";
  detail: string;
  clock_warning?: string;
  applied_at?: string;
};
export type WifiSchedule = {
  ssid: string;
  enabled: boolean;
  windows: WifiScheduleWindow[];
  paused_until?: string;
  summary: string;
  consent: string;
  clock_warning?: string;
  warnings?: string[];
  updated_at?: string;
  devices: WifiScheduleApplyStatus[];
};
export type SmartHomePreview = {
  mode: "create" | "apply_existing";
  ssid: string;
  network: string;
  settings: Record<string, string>;
  devices: {
    device_id: string;
    device_name: string;
    radio?: string;
    sections_2g?: string[];
    disable_5g?: string[];
    summary: string;
  }[];
  warnings: string[];
};
export type SmartHomeApplyResult = {
  mode: "create" | "apply_existing";
  ssid: string;
  generated_password?: string;
  devices: { device_id: string; device_name: string; status: string; detail: string }[];
  warnings?: string[];
};
export type LearnedReport = {
  generated_at: string;
  progress: {
    ready: boolean;
    days: number;
    need_days: number;
    roams: number;
    need_roams: number;
    clients: number;
    need_clients: number;
  };
  overall: LearnedMetrics;
  suggestions: {
    ssid: string;
    title: string;
    detail: string;
    setting: string;
    access_points: string[];
    evidence: AdvisorFigure[];
  }[];
  comparisons: {
    ssid: string;
    run_id: number;
    applied_at: string;
    status: "waiting" | "better" | "worse" | "similar";
    detail: string;
    before: LearnedMetrics;
    after: LearnedMetrics;
    after_days: number;
    need_after_days: number;
  }[];
  notes: string[];
};
export type RoamingPackageUpgrade = { from: string; to: string; unlocks: string[] };
export type RoamingOptionChange = { option: string; before: string | null; after: string | null };
export type RoamingSectionPlan = { section: string; band?: string; changes: RoamingOptionChange[] };
export type RoamingEntry = {
  device_id: string;
  device_name: string;
  status: string;
  reason?: string;
  detail?: string;
  change_id?: number;
  variant: string;
  package?: string;
  package_upgrade?: RoamingPackageUpgrade;
  inventory_at?: string;
  space?: { flash_free_kb: number; flash_total_kb: number; tmp_free_kb: number };
  sections: RoamingSectionPlan[];
  warnings?: string[];
};
export type RoamingRun = {
  id: number;
  kind: "apply" | "undo";
  ssid: string;
  status: string;
  mobility_domain: string;
  source_run_id?: number;
  entries: RoamingEntry[];
  warnings: string[];
  detail: string;
  created_at: string;
  started_at: string | null;
  finished_at: string | null;
  undone: boolean;
  can_undo: boolean;
  undo_blocked_reason?: string;
};
export type RoomStayRoom = {
  room_id: string;
  room_name: string;
  entries: number;
  clients: number;
  seconds: number;
};
export type RoomStayClient = {
  id: string;
  label: string;
  mac_hint: string;
  vendor?: string;
  mac?: string;
  entries: number;
  seconds: number;
  rooms: { room_id: string; room_name: string; entries: number; seconds: number }[];
};
export type RoomStay = {
  room_id: string;
  room_name: string;
  started_at: string;
  ended_at: string | null;
  seconds: number;
};
export type RoomStays = {
  from: string;
  to: string;
  rooms: RoomStayRoom[];
  clients: RoomStayClient[];
  timeline: RoomStay[];
};
export type HomeAssistantSettings = {
  enabled: boolean;
  host: string;
  port: number;
  tls: boolean;
  ca_pem: string;
  username_set: boolean;
  password_set: boolean;
  topic_prefix: string;
  discovery_prefix: string;
  published_rooms: number;
  status: "" | "ok" | "error";
  message: string;
  last_attempt_at: string | null;
  last_success_at: string | null;
  updated_at: string;
};

export interface GuestPassChange {
  option: string;
  label: string;
  old_value: string;
  new_value: string;
}
export interface GuestPassNetwork {
  section: string;
  ssid: string;
  network: string;
  band?: string;
  available: boolean;
  unavailable_reason?: string;
  enabled: boolean;
  psk_file?: string;
  changes: GuestPassChange[];
}
export interface GuestPassKey {
  id: string;
  device_id: string;
  section: string;
  ssid: string;
  source: "ui" | "bot";
  status: "active" | "expired" | "removed";
  created_at: string;
  expires_at: string;
  removed_at: string | null;
}
export interface GuestPassPreview {
  networks: GuestPassNetwork[];
  snapshot_captured_at: string | null;
  note?: string;
  needs_hostapd_utils?: boolean;
  hostapd_utils_note?: string;
}
export type PracticeFinding = {
  device_id: string;
  device_name: string;
  code: string;
  severity: "problem" | "warning" | "note";
  title: string;
  reason: string;
  fix?: { summary: string; disruptive: boolean };
};
export type PracticeReport = {
  findings: PracticeFinding[];
  dismissed: PracticeFinding[];
  devices_without_snapshot: string[];
  oldest_snapshot_at: string | null;
  devices_checked: number;
  offline: { device_id: string; device_name: string; role: string; since: string | null }[];
  applied_fixes?: AppliedFix[];
};
export type AppliedFix = {
  change_id: number;
  device_id: string;
  device_name: string;
  code: string;
  applied_at: string;
  changes: { setting: string; label: string; old_value: string; new_value: string }[];
};
export type SharedKey = { key: string; label: string; kind: string; help: string };
export type SharedEntry = {
  key: string;
  scope_kind: "all" | "role" | "device";
  scope_ref: string;
  value: string;
  updated_at: string;
};
export type SharedItem = {
  setting: string;
  label: string;
  before: string | null;
  after: string | null;
};
export type SharedRunEntry = Omit<RoamingEntry, "items"> & { items?: SharedItem[] };
export type SharedRun = {
  id: number;
  kind: "apply" | "undo";
  status: string;
  entries: SharedRunEntry[];
  warnings: string[];
  detail: string;
  summary?: string;
  created_at: string;
  started_at: string | null;
  finished_at: string | null;
  undone: boolean;
  can_undo: boolean;
  undo_blocked_reason?: string;
  disruptive?: boolean;
};
export type WifiSharedNetwork = { key: string; ssid: string; band: string; device_names: string[] };
export type WifiSecretChange = {
  id: number;
  device_id: string;
  section: string;
  ssid: string;
  options: string[];
  generated: boolean;
  status: "previewed" | "applying" | "applied" | "rolled_back" | "failed" | "expired";
  detail: string;
  created_at: string;
  finished_at?: string | null;
};
export type SharedResolution = {
  device_id: string;
  device_name: string;
  key: string;
  label: string;
  value: string;
  scope_kind: string;
  scope_ref: string;
  reason: string;
};
export type SharedDriftItem = {
  key: string;
  label: string;
  profile: string;
  current: string | null;
};
export type SharedDriftEntry = {
  device_id: string;
  device_name: string;
  role: string;
  status: "in_sync" | "drifted" | "no_snapshot" | "no_profile" | "unreadable";
  reason?: string;
  snapshot_at?: string | null;
  items: SharedDriftItem[];
};
export type SharedWifiProfile = {
  key: string;
  ssid: string;
  band: string;
  encryption: string;
  scope_kind: string;
  scope_ref: string;
  has_secret: boolean;
};
export type SharedWifiRunEntry = {
  device_id: string;
  device_name: string;
  section: string;
  status: string;
  reason?: string;
  change_id?: number;
};
export type SharedWifiRun = {
  id: number;
  status: string;
  entries: SharedWifiRunEntry[];
  warnings: string[];
  detail: string;
  created_at: string;
  started_at?: string | null;
  finished_at?: string | null;
};
export type SharedWifiDriftItem = {
  device_id: string;
  device_name: string;
  key: string;
  ssid: string;
  band: string;
  section: string;
  status: string;
  reason?: string;
};
export type TemplateSettingItem = {
  key: string;
  group: string;
  label: string;
  before: string;
  after: string;
  section?: string;
};
export type TemplateWifiItem = {
  key: string;
  group: string;
  label: string;
  before: string;
  after: string;
  band: string;
  source_section: string;
  target_section: string;
  ssid: string;
  encryption: string;
};
export type TemplateSkipped = { label: string; reason: string };
export type TemplateResult = { key: string; status: string; detail?: string };
export type TemplatePlan = {
  source_id: string;
  source_name: string;
  target_id: string;
  target_name: string;
  settings: TemplateSettingItem[];
  wifi: TemplateWifiItem[];
  skipped: TemplateSkipped[];
  warnings: string[];
  results?: TemplateResult[];
};
export type TemplateRun = {
  id: number;
  status: string;
  detail: string;
  backup_id?: string | null;
  created_at: string;
  started_at?: string | null;
  finished_at?: string | null;
  backup_released_at?: string | null;
  plan: TemplatePlan;
};
export type AutoChannelSettings = {
  enabled: boolean;
  allow_dfs: boolean;
  quiet_enabled: boolean;
  quiet_start: string;
  quiet_end: string;
  window_enabled: boolean;
  window_start: string;
  window_end: string;
  window_tz: string;
  acknowledged_at?: string;
  last_run_at?: string;
};
export type AutoChannelRadio = {
  device_id: string;
  device_name: string;
  radio: string;
  band: string;
  channel: number;
  action: string;
  target?: number;
  cost_now: number;
  cost_best: number;
  reason: string;
  clients?: number;
  checked_at?: string;
  // Radar region from `iw reg get` (docs/dfs-india.md IN1). UNSET or unknown means the
  // country has no radar rules, so DFS channels cannot start.
  dfs_region?: string;
  country?: string;
  dfs_note?: string;
  // "available": a reviewed rule can fix it; "none": no rule, share a solution (dfs_issue_url).
  dfs_fix?: "available" | "none" | "";
  dfs_issue_url?: string;
};
export type AutoChannelChange = {
  id: number;
  device_id: string;
  device_name: string;
  radio: string;
  band: string;
  from: string;
  to: string;
  reason: string;
  status: string;
  detail?: string;
  kind: "auto" | "revert";
  reverted_at?: string;
  created_at: string;
};
export type AutoChannelStatus = {
  settings: AutoChannelSettings;
  radios: AutoChannelRadio[];
  changes: AutoChannelChange[];
  radar?: AutoChannelRadar[];
  paused: string;
  // Compile-time DFS gate from the server (docs/handoffs/ext-dfs.md). While false the page is
  // exactly as before and no DFS channel is offered anywhere.
  dfs_unlocked: boolean;
};
export type AutoChannelRadar = {
  device_id: string;
  device_name: string;
  channel: number;
  count: number;
  last_seen: string;
};
export type AutoChannelPreview = { radios: AutoChannelRadio[]; applied: number; note?: string };
export type AutoChannelRun = {
  id: number;
  status: "running" | "done" | "failed";
  created_at: string;
  finished_at?: string;
  detail?: string;
  result?: AutoChannelPreview;
};
export type ChannelCongestionBar = {
  channel: number;
  busy: number;
  measured: boolean;
  neighbours?: number;
  current?: boolean;
};
export type ChannelCongestionRadio = {
  band: string;
  channel?: number;
  measured: boolean;
  channels: ChannelCongestionBar[];
};
export type ChannelCongestionDevice = {
  device_id: string;
  device_name: string;
  scanned_at?: string;
  radios: ChannelCongestionRadio[];
};
export type ChannelCongestionReport = { devices: ChannelCongestionDevice[] };

export type DeviceActivity = {
  seq: number;
  time: string;
  label: string;
  class: "read" | "write";
  command: string;
  status: "running" | "ok" | "error";
  error?: string;
  duration_ms: number;
};

export type HAZigbeeHint = {
  entity_id: string;
  device_name: string;
  area_id: string;
  room_id: string | null;
  sensor_kind: "occupancy" | "motion" | "presence" | "zigbee";
  occupied: boolean;
  last_changed?: string;
};
export type HAPlacement = {
  enabled: boolean;
  url: string;
  ca_pem: string;
  token_set: boolean;
  status: "" | "ok" | "error";
  message: string;
  last_sync_at: string | null;
  areas: { area_id: string; name: string; room_id: string | null; devices: number }[];
  anchors: { id: string; name: string; area_id: string; excluded: boolean; matched: boolean }[];
  zigbee_hints?: HAZigbeeHint[];
  rooms: { id: string; name: string }[];
};
export type UsagePoint = { hour: string; rx_bytes: number; tx_bytes: number };
export type UsageInterface = {
  device_id: string;
  device_name: string;
  name: string;
  kind: "wan" | "wifi" | "bridge" | "port";
  rx_bytes: number;
  tx_bytes: number;
  port_count: number;
  uplink_kind: "auto" | "router" | "switch";
  uplink_name: string;
  uplink_port: string;
  uplink_local_port: string;
  label: string;
  channel?: number;
  series: UsagePoint[];
  clients: {
    id?: string;
    name: string;
    mac_hint: string;
    vendor?: string;
    mac?: string;
    ip?: string;
    attachment?: string;
  }[];
};
export type UsageView = {
  enabled: boolean;
  hours: number;
  interfaces: UsageInterface[];
  collecting?: boolean;
  offload_software?: boolean;
  offload_hardware?: boolean;
  live_connections_enabled?: boolean;
};
export type UsageFlowTop = {
  dst: string;
  dst_name?: string;
  owner?: string;
  port: number;
  proto: string;
  service?: string;
  up_bytes: number;
  down_bytes: number;
  offloaded: boolean;
  count?: number;
  country_code?: string;
  country_name?: string;
  country_lat?: number;
  country_lon?: number;
};
export type UsageFlowCountry = {
  code: string;
  name: string;
  lat: number;
  lon: number;
  connections: number;
  up_bytes: number;
  down_bytes: number;
  devices?: string[];
};
export type UsageFlowDevice = {
  name: string;
  ip: string;
  connections: number;
  up_bytes: number;
  down_bytes: number;
  total_down_bytes?: number;
  total_up_bytes?: number;
  total_hours?: number;
  top: UsageFlowTop[];
  countries?: UsageFlowCountry[];
};
export type UsageFlowsView = {
  available: boolean;
  accounting: boolean;
  total_connections: number;
  read_at: string;
  devices: UsageFlowDevice[];
  countries?: UsageFlowCountry[];
  geo_source?: string;
  router_id?: string;
  dns_log?: boolean;
  dns_server?: boolean;
  dns_server_error?: string;
  client_tracking_on?: boolean;
};
export type DnsServerSettings = {
  configured: boolean;
  url: string;
  username: string;
  names?: number;
};
export type GeoCountry = {
  code: string;
  name: string;
  lat: number;
  lon: number;
};
export type GeoCountriesView = {
  countries: GeoCountry[];
  attribution: string;
  attribution_url: string;
  source?: string;
};
export type GeoBlockEntry = {
  country_code: string;
  country_name: string;
  created_at: string;
  created_by_name?: string;
  applied_at?: string;
  last_error?: string;
};
export type GeoBlocksView = {
  available: boolean;
  router_id?: string;
  router_name?: string;
  blocks: GeoBlockEntry[];
  attribution: string;
  attribution_url: string;
  source?: string;
};
export type GeoBlockPreview = {
  country_code: string;
  country_name: string;
  block: boolean;
  cidr_count: number;
  ruleset_bytes: number;
  active_after: string[];
  warnings: string[];
  requires_ack: boolean;
  attribution: string;
  attribution_url: string;
  source?: string;
};
export type GeoBlockResult = {
  detail: string;
  blocks: GeoBlocksView;
};
export type ClientUsage = {
  id: string;
  name: string;
  mac_hint: string;
  type?: string;
  vendor?: string;
  mac?: string;
  ip?: string;
  up_bytes: number;
  down_bytes: number;
};
export type ClientUsageView = { enabled: boolean; hours: number; clients: ClientUsage[] };
export type DeviceUsage = {
  id: string;
  name: string;
  mac_hint: string;
  type?: string;
  vendor?: string;
  mac?: string;
  ip?: string;
  wifi: boolean;
  up_bytes: number;
  down_bytes: number;
};
export type DeviceUsageView = {
  enabled: boolean;
  available: boolean;
  hours: number;
  wan_bytes: number;
  matched_percent?: number;
  devices: DeviceUsage[];
};
export type NetworkPortVLAN = { id: number; tagged: boolean; pvid: boolean };
export type NetworkPort = {
  name: string;
  kind: string;
  present: boolean;
  up: boolean;
  speed_mbps?: number;
  vlans?: NetworkPortVLAN[];
  label?: string;
};
export type NetworkVLAN = {
  id: number;
  device?: string;
  ports: { port: string; tagged: boolean; pvid: boolean }[];
};
export type NetworkIface = { name: string; proto: string; device?: string; disabled: boolean };
export type NetworkSwitch = {
  id: string;
  name: string;
  address: string;
  port_count: number;
  managed?: boolean;
  notes: string;
  created_at: string;
  updated_at: string;
  uplink_kind?: "auto" | "router" | "switch";
  uplink_name?: string;
  uplink_port?: string;
  uplink_local_port?: string;
};
export type NetworkDevice = {
  device_id: string;
  device_name: string;
  address: string;
  role: "router" | "access_point" | "";
  status: "ready" | "unsupported" | "unreadable";
  reason?: string;
  read_at?: string;
  offline?: boolean;
  release?: string;
  switch: "dsa" | "swconfig" | "bridge" | "unknown";
  bridge?: string;
  uplink_kind: "auto" | "router" | "switch";
  uplink_name: string;
  uplink_port: string;
  uplink_local_port: string;
  ports: NetworkPort[];
  /** Internet ports that are not LAN bridge members. Read-only. */
  wan_ports?: NetworkPort[];
  vpn_ifaces?: {
    name: string;
    kind: "wireguard" | "tailscale" | "openvpn" | "zerotier";
    up: boolean;
  }[];
  vlans: NetworkVLAN[];
  networks: NetworkIface[];
  warnings?: string[];
};
export type NetworkLink = {
  device_id: string;
  device_name: string;
  behind_device_id?: string;
  behind_device_name?: string;
  port?: string;
  kind: "wired" | "wifi" | "unknown";
  medium?: "cable" | "wifi_backhaul" | "wifi" | string;
  speed_mbps?: number | null;
  retries_pct?: number | null;
  duplex?: string | null;
  hops?: number | null;
  mac_hint?: string;
  note?: string;
};
export type LinkEvent = {
  device_id: string;
  device_name: string;
  port: string;
  up: boolean;
  speed_mbps?: number;
  prev_up: boolean;
  prev_speed_mbps?: number;
  at: string;
};
export type NetworkTopology = {
  checked_at: string;
  source?: "store" | "live";
  devices: NetworkDevice[];
  links: NetworkLink[];
  warnings?: string[];
};
// ConnectionLink is one uplink row from the connections store (docs/connections.md section 2):
// the child sits behind the parent port, and the pair of ports plus state is all the graph needs.
// C3's API returns ids only; pages resolve names from the device and switch lists they already have.
export type ConnectionLink = {
  child_kind: "device" | "switch" | "client";
  child_id: string;
  child_port: string;
  parent_kind: "device" | "switch" | "internet";
  parent_id: string;
  parent_port: string;
  medium: "cable" | "wifi_backhaul" | "wifi";
  state: "confirmed" | "inferred" | "conflict" | "unknown";
  confidence: number;
  source: string;
  first_seen?: string;
  last_seen?: string;
};
export type ConnectionLinksResponse = { links: ConnectionLink[] };
export type PortProbeDeviceResult = {
  device_id: string;
  name: string;
  probed: boolean;
  reason?: string;
  seen_on: number;
};
export type PortProbeResponse = {
  ran_at: string;
  probed: number;
  not_probed: number;
  links_updated: number;
  devices: PortProbeDeviceResult[];
};
export type NetworkPlanFinding = {
  severity: "blocker" | "warning" | "note";
  code: string;
  device_id?: string;
  device_name?: string;
  text: string;
};
export type NetworkPlanDevice = {
  device_id: string;
  device_name: string;
  role: string;
  status: "ready" | "unchanged" | "blocked";
  reason?: string;
  /** "dhcp_duid": the UI offers a one-click reservation for this device. */
  reason_code?: string;
  summary: string[];
  changes: ConfigChange[];
};
export type NetworkSwitchInstruction = {
  device_id: string;
  device_name: string;
  router_device_id: string;
  router_name: string;
  router_port?: string;
  ap_port?: string;
  vlan_id: number;
  steps: string[];
};
export type NetworkSwitchRecipe = {
  name: string;
  address?: string;
  model_hint: string;
  untested: boolean;
  warning: string;
  steps: string[];
};
export type NetworkPlan = {
  preset: string;
  name: string;
  vlan_id: number;
  subnet: string;
  gateway: string;
  auto_id: boolean;
  auto_subnet: boolean;
  read_only: boolean;
  checked_at: string;
  findings: NetworkPlanFinding[];
  devices: NetworkPlanDevice[];
  switches: NetworkSwitchInstruction[];
  switch_recipe?: NetworkSwitchRecipe[];
};
export type NetworkPathTest = {
  id: number;
  vlan_id: number;
  router_device_id: string;
  router_name: string;
  ap_device_id: string;
  ap_name: string;
  router_port: string;
  ap_port: string;
  status: "previewed" | "running" | "passed" | "failed" | "blocked";
  cleanup?: string;
  detail?: string;
  findings: NetworkPlanFinding[];
  router_changes: ConfigChange[];
  ap_changes: ConfigChange[];
  created_at: string;
  expires_at: string;
  started_at?: string | null;
  finished_at?: string | null;
};
export type VlanApplyOp = {
  kind: "add_section" | "set_option" | "delete_section" | "delete_option";
  config: string;
  section: string;
  type?: string;
  option?: string;
  value?: string;
  list?: boolean;
  secret?: boolean;
};
export type VlanApplyRun = {
  id: number;
  vlan_id: number;
  name: string;
  preset: string;
  router_device_id: string;
  router_name: string;
  status: "previewed" | "applying" | "applied" | "failed" | "undoing" | "undone" | "rolled_back";
  detail?: string;
  ops: VlanApplyOp[];
  undo_ops?: VlanApplyOp[];
  changes: ConfigChange[];
  findings: NetworkPlanFinding[];
  created_at: string;
  expires_at: string;
  started_at?: string | null;
  finished_at?: string | null;
  undone_at?: string | null;
};
export type VlanSSIDRun = {
  id: number;
  ap_apply_id?: number;
  router_apply_id?: number;
  ap_device_id: string;
  ap_name: string;
  vlan_id: number;
  name: string;
  ssid: string;
  generated: boolean;
  mode?: "new" | "move";
  existing_section?: string;
  status: "previewed" | "applying" | "applied" | "failed" | "undoing" | "undone" | "expired";
  detail?: string;
  ops: VlanApplyOp[];
  undo_ops?: VlanApplyOp[];
  changes: ConfigChange[];
  created_at: string;
  expires_at: string;
  started_at?: string | null;
  finished_at?: string | null;
  undone_at?: string | null;
  passphrase?: string;
};
export type VlanAPApplyRun = {
  id: number;
  vlan_id: number;
  name: string;
  preset: string;
  ap_device_id: string;
  ap_name: string;
  status: "previewed" | "applying" | "applied" | "failed" | "undoing" | "undone" | "rolled_back";
  detail?: string;
  ops: VlanApplyOp[];
  undo_ops?: VlanApplyOp[];
  changes: ConfigChange[];
  findings: NetworkPlanFinding[];
  created_at: string;
  expires_at: string;
  started_at?: string | null;
  finished_at?: string | null;
  undone_at?: string | null;
};
export type WatchcatStatus = {
  device_id: string;
  device_name: string;
  role: string;
  installed: boolean;
  has_wan: boolean;
  default_ping_host?: string;
  enabled: boolean;
  section?: string;
  ping_host: string;
  period_minutes: number;
  ping_period_minutes: number;
  force_delay_seconds: number;
  restarts_24h: number;
  tripped: boolean;
  busy_reason?: string;
  block_reason?: string;
};
export type WatchcatPlan = {
  ops: VlanApplyOp[];
  undo_ops: VlanApplyOp[];
  changes: ConfigChange[];
  guards: Record<string, string>;
  summary: string;
};
export type AttentionSeverity = "problem" | "warning" | "note";
export type AttentionItem = {
  key: string;
  severity: AttentionSeverity;
  source: string;
  title: string;
  detail: string;
  devices?: { id?: string; name: string }[];
  evidence: {
    from?: string;
    to?: string;
    figures?: { label: string; value: number; unit?: string }[];
  };
  action: { kind: "navigate" | "preview" | "repair"; path: string; label?: string; radio?: string };
  since: string;
  dismissible: boolean;
  ask?: ConnectionAsk;
};
export type ConnectionAskSubject = { kind: "device" | "switch"; id: string; name: string };
export type ConnectionAskOption = {
  id: string;
  label: string;
  parent_kind?: "device" | "switch" | "internet";
  parent_id?: string;
  parent_port?: string;
  new_switch?: string;
  ports?: number;
};
export type ConnectionAsk = {
  key: string;
  kind: "device_where" | "switch_where" | "shared_switch" | "switch_port" | "moved";
  title: string;
  detail: string;
  subject: ConnectionAskSubject;
  recommended: string;
  options: ConnectionAskOption[];
  since: string;
};
export type ConnectionAsksView = { ask: ConnectionAsk | null; total: number };
export type AttentionView = {
  items: AttentionItem[];
  dismissed: (AttentionItem & { dismissed_until: string })[];
  unavailable?: string[];
  unavailable_reasons?: { source: string; label: string; reason: string }[];
  /** "on" is the only value where a missing firmware item means "up to date". */
  firmware_check?: "on" | "off" | "failed";
  generated_at: string;
};
export type DiagVerdict = {
  code: string;
  severity: "problem" | "warning" | "note";
  text: string;
  evidence: {
    from?: string;
    to?: string;
    figures?: { label: string; value: number; unit?: string }[];
  };
  action?: { kind: "navigate" | "preview"; path: string; label?: string };
};
export type ClientDiagnosis = {
  client_id: string;
  label: string;
  mac_hint: string;
  device_id: string;
  device_name: string;
  room_name: string;
  signal_dbm?: number;
  band?: string;
  channel?: number;
  confidence: string;
  connected_since?: string;
  roams_24h: number;
  ping_pong_24h: number;
  disconnects_24h: number;
  roams_7d: number;
  lease_known: boolean;
  verdicts: DiagVerdict[];
  next?: DiagVerdict;
};
export type Runbook = { id: string; title: string; description: string; needs_device: boolean };
export type RunbookDevice = { id: string; name: string; role: string; status: string };
export type RunbookCatalog = { runbooks: Runbook[]; devices: RunbookDevice[] };
export type TriageStep = {
  key: string;
  label: string;
  status: "pending" | "running" | "ok" | "failed";
  detail?: string;
};
export type TriageRun = {
  id: string;
  runbook: string;
  title: string;
  status: "running" | "done" | "failed";
  device_id?: string;
  device_name?: string;
  started_at: string;
  expires_at: string;
  steps: TriageStep[];
  verdict?: DiagVerdict;
  detail?: string;
};
export type CoverageAP = {
  device_id: string;
  name: string;
  median_dbm: number | null;
  samples: number;
};
export type CoverageRoom = {
  id: string;
  name: string;
  verdict: "good" | "fair" | "weak" | "none" | "unknown" | "uncalibrated";
  best?: CoverageAP;
  aps: CoverageAP[];
  samples: number;
  last_sample?: string;
  stale: boolean;
};
export type CoverageHint = { code: string; text: string; room_id?: string; device_id?: string };
export type CoverageView = { rooms: CoverageRoom[]; hints: CoverageHint[]; source: string };
// Estimated reach per access point (UX10c-UX10d). Rays are metres from the AP to each band edge,
// 72 per band, one every 5 degrees; the browser never sees the wall losses themselves.
export type ReachRays = { strong: number[]; usable: number[]; weak: number[] };
export type ReachAP = {
  device_id: string;
  p0_used: number;
  adjusted_by: number;
  rays: ReachRays;
  // An access point on the floor above or below (WD6); x and y are its place on that floor.
  other_floor?: boolean;
  floor?: string;
  x?: number;
  y?: number;
};
export type ReachFit = {
  level: "typical" | "p0" | "p0_n" | "full";
  points: number;
  rmse_db: number;
  p0: number;
  n: number;
  k: number;
};
export type MeshWpadNode = {
  device_id: string;
  name: string;
  package?: string;
  state: "ok" | "basic_or_mini" | "mixed_build" | "unknown";
  detail: string;
  /** Wi-Fi devices connected at the last stored poll; -1 or missing when unknown. */
  clients?: number;
};
export type MeshWpad = {
  ready: boolean;
  nodes: MeshWpadNode[];
  message: string;
  target?: string;
  target_build?: string;
  auto_swap?: boolean;
};
export type MeshNodeView = {
  device_id: string;
  name: string;
  role: string;
  radio_5g?: string;
  radio_2g?: string;
  channel_5g?: string;
  mesh_section?: string;
  mesh_id?: string;
  encryption?: string;
  mesh_fwding: boolean;
  stp: boolean;
  signal_dbm?: number;
  mesh_peers: number;
  wpad_package?: string;
  wpad_variant: string;
};
export type MeshLinkHealth = {
  status: "ok" | "weak" | "down" | "unknown";
  signal_dbm?: number;
  peers: number;
  detail: string;
};
export type MeshView = {
  ready: boolean;
  mesh_id: string;
  shared_channel: string;
  suggested_band: "5g" | "2g";
  blockers: string[];
  warnings: string[];
  wpad: MeshWpad;
  nodes: MeshNodeView[];
  link_health?: MeshLinkHealth;
  wifi_link_enabled?: boolean;
  /** Devices whose Wi-Fi link the app can still undo. */
  undoable_ids?: string[];
};
export type MeshPreview = {
  band: "5g" | "2g" | string;
  channel: string;
  mesh_id: string;
  nodes: MeshNodeView[];
  blockers: string[];
  warnings: string[];
  rollback_seconds: number;
  unplug_required: boolean;
  notes: string[];
};
export type MeshApplyNodeResult = {
  device_id: string;
  name: string;
  status: string;
  detail: string;
  mesh_peers: number;
  frames_seen: number;
  unplug_ready: boolean;
};
export type MeshApplyResponse = {
  status: string;
  mesh_id: string;
  channel: string;
  band: string;
  unplug_ready: boolean;
  no_cable?: boolean;
  passphrase?: string;
  nodes: MeshApplyNodeResult[];
};
export type MeshUndoResponse = {
  status: string;
  nodes: MeshApplyNodeResult[];
};
export type ReachGrid = {
  x0: number;
  y0: number;
  step: number;
  cols: number;
  rows: number;
  dbm: number[];
};
export type ReachView = {
  band: "5" | "2.4";
  floors: { strong: number; usable: number; weak: number };
  aps: ReachAP[];
  grid?: ReachGrid;
  note: string;
  fit?: ReachFit;
};
export type OptimizeChange = {
  setting: string;
  label: string;
  old_value: string;
  new_value: string;
};
export type OptimizeItem = {
  id: number;
  kind: "roaming" | "channel" | "power";
  title: string;
  notice: string;
  device_name: string;
  device_id?: string;
  ssid?: string;
  changes: OptimizeChange[];
  risk: "disconnect";
  selected: boolean;
  status: string;
  detail?: string;
};
export type OptimizeSkip = { device_name: string; item: string; reason: string };
export type OptimizeRun = {
  id: number;
  status:
    | "previewing"
    | "previewed"
    | "applying"
    | "applied"
    | "partially_applied"
    | "failed"
    | "undoing"
    | "undone"
    | "expired";
  detail?: string;
  expires_at: string;
  started_at?: string;
  items: OptimizeItem[];
  skipped: OptimizeSkip[];
  notes: string[];
};
export type WifiQualityWord = "good" | "fair" | "poor";

export type DayScore = {
  day: string;
  client_hours: number;
  bad_hours_pct: number;
  ping_pong_per_100: number;
  drops_per_100: number;
  score: number;
  enough: boolean;
  coverage?: number;
  stability?: number;
  speed?: number;
  retries?: number;
  quality?: number;
  partial?: boolean;
  weakest?: string;
  cause?: string;
  word?: WifiQualityWord;
};
export type PackageRemovalJob = {
  id: number;
  device_id: string;
  name: string;
  status: "running" | "done" | "failed";
  step: string;
  detail: string;
  checks: FirmwareUpgradeCheck[];
  created_at: string;
  finished_at: string | null;
};

export type DeviceChange = {
  id: number;
  device_id: string;
  device_name: string;
  summary: string;
  source: string;
  outside: boolean;
  reviewed: boolean;
  at: string;
};

// A device whose check for outside changes did not work on its last status check.
export type ConfigCheckProblem = {
  device_id: string;
  device_name: string;
  reason: string;
  detail: string;
  at: string;
};

export type ClaimQuestion = {
  device_id: string;
  device_name: string;
  kind: string;
  title: string;
  mine: string;
  seen: string;
  use_label: string;
  signature: string;
};

export type TidyItem = {
  kind: string;
  key: string;
  title: string;
  detail: string;
  remove_label: string;
};
export type IGMPBridgeState = {
  section: string;
  name: string;
  igmp_snooping: boolean;
  multicast_querier: boolean;
  is_management: boolean;
};
export type IGMPSnoopingStatus = {
  device_id: string;
  device_name: string;
  role: string;
  bridges: IGMPBridgeState[];
  querier_name?: string;
  has_querier: boolean;
  mdns_clients: string[];
  recommended: boolean;
  recommend_reason?: string;
  prefer_m2u_note: string;
  known_issues: string[];
  busy_reason?: string;
};
export type IGMPSnoopingPlan = {
  section: string;
  bridge_name: string;
  enabled: boolean;
  multicast_querier: boolean;
  ops: VlanApplyOp[];
  undo_ops: VlanApplyOp[];
  changes: ConfigChange[];
  guards: Record<string, string>;
  summary: string;
};
export type HTTPSCertStatus = {
  device_id: string;
  device_name: string;
  address: string;
  hostname?: string;
  acme_installed: boolean;
  acme_enabled: boolean;
  acme_domain?: string;
  acme_method?: string;
  redirect_https: boolean;
  https_verified: boolean;
  cert_path: string;
  key_path: string;
  source: string;
  subject?: string;
  issuer?: string;
  not_after?: string | null;
  fingerprint?: string;
  expiring_soon: boolean;
  expired: boolean;
  busy_reason?: string;
  redirect_block_msg?: string;
};
export type HTTPSCertPreview = {
  subject: string;
  issuer: string;
  not_before: string;
  not_after: string;
  fingerprint: string;
  cert_path: string;
  key_path: string;
  summary: string;
};

export type OffloadRecommendKind = "recommend_on" | "recommend_off" | "not_available";

export type OffloadRecord = {
  known: boolean;
  chip: string;
  engines_present: string[];
  engine_active: string[];
  build_supports: string[];
  flow_offloading: boolean;
  flow_offloading_hw: boolean;
  wifi_offload: boolean;
  sqm_active: boolean;
  read_at?: string;
};

export type OffloadRecommendation = {
  wired: OffloadRecommendKind;
  wifi: OffloadRecommendKind;
  reason: string;
  wifi_reason?: string;
  tradeoffs: string[];
  unsupported_reason?: string;
};

export type DeviceOffloadUserOptIn = {
  updated_at: string;
  updated_by?: string;
};

export type DeviceOffloadState = {
  device_id: string;
  device_name: string;
  role: "router" | "access_point";
  offload: OffloadRecord;
  recommendation: OffloadRecommendation;
  supports_wired_software: boolean;
  supports_wired_hardware: boolean;
  supports_wifi_hardware: boolean;
  sqm_config_enabled: boolean;
  usage_tracking_enabled: boolean;
  user_opt_in?: DeviceOffloadUserOptIn;
};

export type ApplyOffloadResponse = {
  status: "applied" | "rolled_back" | "failed";
  detail: string;
  state: DeviceOffloadState;
};

export type FirstContactAddressMode = "follow" | "static";
export type FirstContactDisconnect = "yes" | "no" | "unknown";

export type FirstContactPlan = {
  role: string;
  address: string;
  netmask: string;
  gateway?: string;
  subnet: string;
  subnets: string[];
  needs_command: boolean;
  ssh_command?: string;
  block?: string;
  undo_command: string;
  luci_paths: { version: string; steps: string[]; verified: boolean }[];
  pc_warning: boolean;
  notes: string[];
  // AE1 fields (omitted while apOnlyUnlocked is false on the server).
  address_mode?: FirstContactAddressMode;
  setup_run_id?: string;
  expires_at?: string;
  pc_needs_disconnect?: FirstContactDisconnect;
};

export type FirstContactFoundDevice = {
  address: string;
  mac: string;
  hostname: string;
  model: string;
  host_key_fingerprint: string;
};

export type FirstContactFindFallback = "type_address" | "need_subnet";

export type FirstContactFindResult = {
  found: FirstContactFoundDevice[];
  scanned: number;
  done: boolean;
  fallback?: FirstContactFindFallback;
  /** Network range the server searched (or is searching). */
  subnet?: string;
};

export type FirstContactAdoptResult = Device & {
  warning?: string;
};

export type SqmCpu = {
  cores: number;
  model: string;
};

export type SqmSpeedTest = {
  down_mbps: number;
  up_mbps: number;
  idle_ms: number;
  loaded_ms: number;
  host: string;
  metered: boolean;
  tested_at: string;
  varies?: boolean;
  /** Smart queue was on for the test, so it read the capped rate. */
  shaped?: boolean;
};

export type SqmTcStats = {
  known: boolean;
  interface?: string;
  sent_bytes: number;
  sent_packets: number;
  dropped: number;
  overlimits: number;
  requeues: number;
  backlog_bytes: number;
  backlog_packets: number;
  peak_delay_ms?: number;
};

export type SqmPlanItem = {
  key: string;
  group: string;
  label: string;
  before: string;
  after: string;
  reason: string;
  sealed?: boolean;
};

export type SqmPlan = {
  interface: string;
  download_kbps: number;
  upload_kbps: number;
  qdisc: string;
  script: string;
  overhead: number;
  link_layer: string;
  needs_packages: string[];
  warnings: string[];
  notes: string[];
  items: SqmPlanItem[];
};

export type SqmGrade = {
  letter: string;
  increase_ms: number;
  detail: string;
};

export type SqmOfferState = {
  enabled: boolean;
  installed: boolean;
  packages: string[];
  speed?: SqmSpeedTest;
  cpu: SqmCpu;
  stats: SqmTcStats;
  plan: SqmPlan;
  grade: SqmGrade;
  not_now: boolean;
  offload_on: boolean;
  warnings: string[];
  current_down_kbps?: number;
  current_up_kbps?: number;
};

export type SqmSpeedTestResponse = {
  speed: SqmSpeedTest;
  state: SqmOfferState;
};

export type SqmApplyResponse = {
  status: string;
  detail: string;
  change_id: number;
};

export type SqmTunerMode = "ask" | "auto";

export type SqmTunerSettings = {
  mode: SqmTunerMode;
  scheduled_tests: boolean;
  updated_at: string;
};

export type SqmTunerSuggestion = {
  action: "raise" | "lower" | "";
  current_kbps: number;
  recommended_kbps: number;
  min_kbps: number;
  max_kbps: number;
  reason: string;
  bounds: string;
};

export type SqmTunerState = {
  settings: SqmTunerSettings;
  suggestion: SqmTunerSuggestion;
  history: SqmSpeedTest[] | null;
};

export type SqmTunerRunResult = {
  mode: SqmTunerMode;
  applied: boolean;
  busy?: boolean;
  suggestion?: SqmTunerSuggestion;
  status?: string;
  detail?: string;
};

export type SqmNightCandidate = {
  fraction: number;
  down_kbps: number;
  up_kbps: number;
  down_mbps: number;
  idle_ms: number;
  loaded_ms: number;
  bloat_ms: number;
  error?: string;
};

export type SqmNightRunStatus =
  | "running"
  | "kept"
  | "unchanged"
  | "suggested"
  | "applied"
  | "superseded"
  | "failed"
  | "skipped"
  | "restore_failed";

export type SqmNightRun = {
  id: number;
  trigger: "schedule" | "manual";
  status: SqmNightRunStatus;
  started_at: string;
  finished_at: string | null;
  prior_down_kbps: number;
  prior_up_kbps: number;
  base_down_mbps: number;
  base_up_mbps: number;
  base_bloat_ms: number;
  chosen_down_kbps: number;
  chosen_up_kbps: number;
  candidates: SqmNightCandidate[];
  note: string;
};

export type SqmNightSettings = {
  night_tune: boolean;
  night_hour: number;
  night_tz: string;
  /** true: start in the quiet hours OpenManage learned; false: use night_hour. */
  night_hour_auto: boolean;
  /** Busy limit in kbit/s; 0 is automatic. */
  busy_limit_kbps: number;
  /** Speeds the ISP sells in kbit/s; 0 is not set. */
  plan_down_kbps: number;
  plan_up_kbps: number;
};

export type SqmQuietHours = {
  ok: boolean;
  /** Learned start hour (0-23) when ok. */
  hour: number;
  /** Days of usage history seen. */
  days: number;
};

export type SqmNightState = {
  settings: SqmNightSettings;
  quiet: SqmQuietHours;
  /** The hour a night run starts now (learned or fixed). */
  effective_hour: number;
  /** The busy limit in effect, kbit/s. */
  busy_limit_kbps: number;
  mode: SqmTunerMode;
  running: boolean;
  runs: SqmNightRun[];
  suggestion: SqmNightRun | null;
};

export type SqmTunerApplyResult = {
  status: string;
  detail: string;
};

export type RouterSetupProbe = {
  role: string;
  mode: "fresh" | "adopt";
  wan_type: "" | "dhcp" | "pppoe" | "static";
  wan_username?: string;
  lan_address: string;
  lan_netmask: string;
  dhcp_start?: string;
  dhcp_limit?: string;
  suggested_address?: string;
  suggested_netmask?: string;
  suggested_dhcp_start?: string;
  suggested_dhcp_limit?: string;
  backup_verified: boolean;
  first_contact: boolean;
  first_contact_detail?: string;
  blocked: string[];
  notes: string[];
};

export type RouterSetupAnswers = {
  wan_type: "dhcp" | "pppoe" | "static";
  wan_username?: string;
  address: string;
  lan_netmask: string;
  dhcp_start: string;
  dhcp_limit: string;
  name: string;
  country?: string;
  ssid?: string;
  timezone: string;
  zone_name: string;
  cpu_cores?: number;
  sqm_chosen?: boolean;
};

export type SetupStageRecord = {
  name: string;
  status: string;
  detail: string;
  change_id?: number;
};

export type SetupRunRecord = {
  id: number;
  device_id?: string;
  status: "applying" | "done" | "partial" | "failed";
  detail: string;
  stages: SetupStageRecord[];
  created_at?: string;
  finished_at?: string | null;
};

export type RouterSetupApplyResponse = {
  run: SetupRunRecord;
  passphrase?: string;
  device_password?: string;
};

export type ApSpeedLink = "wired" | "wifi" | "unknown";
export type ApSpeedResult = {
  peer_id: string;
  peer_name: string;
  link: ApSpeedLink;
  down_mbps: number;
  up_mbps: number;
  retransmits: number;
  verdict: string;
  tested_at: string;
};
export type ApSpeedState = {
  enabled: boolean;
  installed: boolean;
  results: ApSpeedResult[];
};

export type Vlan2Run = {
  id: number;
  kind: "mdns" | "ap_guest";
  device_id: string;
  device_name: string;
  network: string;
  vlan_id?: number;
  subnet?: string;
  ssid?: string;
  status:
    | "previewed"
    | "applying"
    | "applied"
    | "failed"
    | "undoing"
    | "undone"
    | "rolled_back"
    | "expired";
  detail?: string;
  changes: ConfigChange[];
  findings: NetworkPlanFinding[];
  /** Only on the ap-guest preview response; shown once, never stored. */
  passphrase?: string;
};

export type DeviceSSHKey = {
  fingerprint: string;
  type: string;
  comment: string;
  openmanage: boolean;
  has_options?: boolean;
};

export type DeviceAccess = {
  keys: DeviceSSHKey[];
  unreadable: number;
  password_set?: boolean;
  password_file_damaged?: boolean;
  known: boolean;
};

export type DevicePasswordResult = {
  password_set: boolean;
  password: string;
  warning?: string;
};

// L20 Scheduled tasks and Startup (Settings pages "tasks" and "startup").
export type CronKind = "service" | "script" | "reboot" | "custom";
export type CronTask = {
  id: string;
  schedule: string;
  command: string;
  label: string;
  kind: CronKind;
  name?: string;
  action?: string;
  path?: string;
  managed_by?: string;
};
export type DeviceTasks = {
  read_at: string;
  cron: CronTask[];
  cron_service: { present: boolean; enabled: boolean; running: boolean; clock: string };
  startup: { exists: boolean; size: number; hash: string };
  scripts: string[];
  // set only by a live read
  cron_raw?: string;
  cron_hash?: string;
};
export type CronChange = {
  op: "add" | "update" | "delete" | "raw";
  id?: string;
  schedule?: string;
  kind?: CronKind;
  name?: string;
  action?: string;
  path?: string;
  command?: string;
  label?: string;
  raw?: string;
  expect_hash?: string;
  confirm_name?: string;
  ack_risks?: boolean;
};
export type DnsProtocol = "plain" | "https" | "tls" | "quic";
export type DnsServer = { name: string; protocol: DnsProtocol; address: string; ip?: string };
export type DnsTools = {
  servers: DnsServer[];
  list_updated: string;
  custom: DnsServer[];
  router_address: string;
};
export type DnsSpeedResult = DnsServer & {
  median_ms: number | null;
  uncached_ms: number | null;
  connect_ms: number | null;
  answered: number;
  total: number;
  error: string;
  /** A plain server not asked, because something on the way would have answered for it. */
  hijacked?: boolean;
};
export type DnsInterceptCause = "router" | "beyond" | "";
export type DnsSpeedEvent =
  | { type: "step"; text: string }
  | {
      type: "plan";
      servers: DnsServer[];
      intercepted: boolean;
      cause: DnsInterceptCause;
      to: string;
    }
  | { type: "start"; index: number }
  | { type: "result"; index: number; result: DnsSpeedResult }
  | { type: "done" };
export type DnsFinding = {
  key: string;
  status: "ok" | "warn" | "unknown";
  title: string;
  detail: string;
};
export type DnsCheckEvent =
  { type: "step"; text: string } | { type: "finding"; finding: DnsFinding } | { type: "done" };
