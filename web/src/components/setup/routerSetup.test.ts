import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import DeviceCards from "../devices/DeviceCards";
import DevicesTable from "../devices/DevicesTable";
import Home from "../Home";
import type { useAttention } from "../attention/useAttention";
import { NetworkStateContext, type NetworkStateValue } from "../../networkState";
import { UIPrefsProvider, type UIPrefsController } from "../../useUIPrefs";
import type {
  Device,
  DeviceBackup,
  DeviceCapabilities,
  DeviceSettings,
  DeviceSettingsSchema,
  NetworkState,
  RouterSetupProbe,
  SetupRunRecord,
} from "../../types";
import type { FirstContactPlan } from "../PrepareDevice";
import type { SetupPlanView } from "../SetupPreview";
import RouterSetupHomeCard from "./RouterSetupHomeCard";
import RouterSetupStep1Prepare from "./RouterSetupStep1Prepare";
import RouterSetupStep2Probe from "./RouterSetupStep2Probe";
import RouterSetupStep3Internet from "./RouterSetupStep3Internet";
import RouterSetupStep4Network from "./RouterSetupStep4Network";
import RouterSetupStep5Preview from "./RouterSetupStep5Preview";
import RouterSetupStep6Apply from "./RouterSetupStep6Apply";
import RouterSetupStep7Result from "./RouterSetupStep7Result";
import { hasRouterSetupGate } from "./routerSetupGate";
import {
  buildProbeChecks,
  buildRouterPlanAnswers,
  canApplyRouterSetup,
  deviceHasRadios,
  findRestorableBackup,
  setupFailedAtInternet,
  resumeRouterSetupStep,
  routerSetupResultState,
  summarizePlanGroup,
} from "./routerSetupHelpers";

const routerDevice: Device = {
  id: "r1",
  name: "Main router",
  address: "192.168.1.1",
  model: "GL.iNet GL-MT6000",
  firmware: "OpenWrt 24.10.4",
  status: "online",
  last_seen_at: "2026-11-29T10:00:00Z",
  enrollable: false,
  config_drift: false,
  role: "router",
  dhcp_host: true,
  has_key: true,
  wifi_absent: false,
};

const apDevice: Device = {
  ...routerDevice,
  id: "a1",
  name: "Living room AP",
  address: "192.168.1.2",
  role: "access_point",
  dhcp_host: false,
};

const netState: NetworkState = {
  generated_at: "2026-11-29T10:00:00Z",
  state_version: 1,
  read_at: "2026-11-29T10:00:00Z",
  read_source: "refresh",
  network_mode: "router",
  router_kind: "openwrt",
  devices: [routerDevice, apDevice],
  clients: [],
  user_facts: [],
};

const netValue: NetworkStateValue = {
  state: netState,
  loading: false,
  error: "",
  refresh: async () => {},
  version: 1,
};

const prefsValue: UIPrefsController = {
  prefs: { simple_mode: true, pins: [], home_order: [], home_hidden: [], table_cols: {} },
  simple: true,
  setSimple: async () => {},
  busy: false,
  error: "",
  togglePin: async () => {},
  isPinned: () => false,
  toggleHomeHidden: async () => {},
  setHomeOrder: async () => {},
  setTableCols: async () => {},
};

const idleAttention = {
  state: { phase: "loading" },
  reload: async () => {},
  dismiss: async () => {},
  restore: async () => {},
} as unknown as ReturnType<typeof useAttention>;

function wrapProviders(child: ReturnType<typeof createElement>) {
  return createElement(
    NetworkStateContext.Provider,
    { value: netValue },
    createElement(UIPrefsProvider, { value: prefsValue, children: child }),
  );
}

const sampleSettingsWithRadios: DeviceSettings = {
  device_id: "r1",
  captured_at: "2026-11-29T10:00:00Z",
  read_at: "2026-11-29T10:00:00Z",
  read_source: "poll",
  packages: {
    dhcp: {
      version: "1",
      sections: [
        {
          name: "lan",
          type: "dhcp",
          options: [
            { name: "ignore", value: "1", secret: false },
            { name: "start", value: "100", secret: false },
            { name: "limit", value: "150", secret: false },
          ],
        },
      ],
    },
    wireless: {
      version: "1",
      sections: [
        {
          name: "radio0",
          type: "wifi-device",
          options: [
            { name: "band", value: "5g", secret: false },
            { name: "channel", value: "36", secret: false },
          ],
        },
      ],
    },
  },
};

const sampleProbeFresh: RouterSetupProbe = {
  role: "router",
  mode: "fresh",
  wan_type: "pppoe",
  wan_username: "user@isp.example",
  lan_address: "192.168.1.1",
  lan_netmask: "255.255.255.0",
  dhcp_start: "100",
  dhcp_limit: "150",
  suggested_address: "192.168.1.1",
  suggested_netmask: "255.255.255.0",
  suggested_dhcp_start: "100",
  suggested_dhcp_limit: "100",
  backup_verified: false,
  first_contact: true,
  blocked: [],
  notes: [],
};

const samplePlan: SetupPlanView = {
  plan: {
    role: "router",
    mode: "fresh",
    items: [
      {
        key: "network.wan.proto",
        group: "Internet",
        label: "Internet type",
        before: "dhcp",
        after: "pppoe",
        reason: "Your provider uses a login.",
      },
      {
        key: "network.wan.password",
        group: "Internet",
        label: "Login password",
        before: "",
        after: "set from the sealed path when you apply",
        reason: "From your provider; never kept in the plan.",
        sealed: true,
      },
      {
        key: "network.lan.ipaddr",
        group: "Home network",
        label: "Router address",
        before: "192.168.1.1",
        after: "192.168.10.1",
        reason: "From your address plan.",
      },
      {
        key: "network.globals.packet_steering",
        group: "Speed",
        label: "Spread network work over cores",
        before: "0",
        after: "1",
        reason: "Faster routing on multi-core devices.",
      },
      {
        key: "wireless.default_radio0.key",
        group: "Wi-Fi network default_radio0",
        label: "Password",
        before: "",
        after: "set from the sealed path when you apply",
        reason: "Generated once.",
        sealed: true,
      },
    ],
    skipped: [],
    needs: [],
    blocked: [],
    notes: ["The device password is made at apply time and shown once."],
    kept: [{ label: "Firewall defaults", reason: "Nothing is opened to the internet." }],
  },
  conflicts: [],
};

describe("OB3 Dark Gate (routerSetupUnlocked)", () => {
  it("reads the gate strictly from network.globals.packet_steering in /api/config-schema", () => {
    const offSchema: DeviceSettingsSchema = {
      pages: [
        { key: "interfaces", label: "Interfaces", group: "Network", packages: [], fields: [] },
      ],
    };
    const onSchema: DeviceSettingsSchema = {
      pages: [
        {
          key: "interfaces",
          label: "Interfaces",
          group: "Network",
          packages: ["network"],
          fields: [
            {
              key: "network.globals.packet_steering",
              label: "Packet steering",
              kind: "bool",
              editable: true,
              unlock_required: false,
              secret: false,
              risk: "safe",
              help: "",
              config: "network",
              section: "globals",
              option: "packet_steering",
            },
          ],
        },
      ],
    };
    expect(hasRouterSetupGate(null)).toBe(false);
    expect(hasRouterSetupGate(offSchema)).toBe(false);
    expect(hasRouterSetupGate(onSchema)).toBe(true);
  });

  it("hides Home card, Devices entry, and non-admin views completely when gate is off", () => {
    expect(
      renderToStaticMarkup(
        createElement(RouterSetupHomeCard, {
          role: "admin",
          unlocked: false,
          devices: [routerDevice],
          onStart: () => {},
        }),
      ),
    ).toBe("");
    expect(
      renderToStaticMarkup(
        createElement(RouterSetupHomeCard, {
          role: "operator",
          unlocked: true,
          devices: [routerDevice],
          onStart: () => {},
        }),
      ),
    ).toBe("");

    const homeOff = renderToStaticMarkup(
      wrapProviders(
        createElement(Home, {
          username: "admin",
          role: "admin",
          devices: [routerDevice],
          monitoring: true,
          history: [],
          audit: [],
          loading: false,
          onAdd: () => {},
          onPrepare: () => {},
          simple: true,
          attention: idleAttention,
          onReviewChanges: () => {},
          routerSetupUnlocked: false,
          onSetupRouter: () => {},
        }),
      ),
    );
    const homeDefault = renderToStaticMarkup(
      wrapProviders(
        createElement(Home, {
          username: "admin",
          role: "admin",
          devices: [routerDevice],
          monitoring: true,
          history: [],
          audit: [],
          loading: false,
          onAdd: () => {},
          onPrepare: () => {},
          simple: true,
          attention: idleAttention,
          onReviewChanges: () => {},
        }),
      ),
    );
    expect(homeOff).toBe(homeDefault);
    expect(homeOff).not.toContain("Set up this router");

    const homeOn = renderToStaticMarkup(
      wrapProviders(
        createElement(Home, {
          username: "admin",
          role: "admin",
          devices: [routerDevice],
          monitoring: true,
          history: [],
          audit: [],
          loading: false,
          onAdd: () => {},
          onPrepare: () => {},
          simple: true,
          attention: idleAttention,
          onReviewChanges: () => {},
          routerSetupUnlocked: true,
          onSetupRouter: () => {},
        }),
      ),
    );
    expect(homeOn).toContain("Set up this router");
    expect(homeOn).toContain("Guided router setup");

    const cardsOff = renderToStaticMarkup(
      createElement(DeviceCards, {
        devices: [routerDevice],
        visible: [routerDevice],
        ready: new Set<string>(),
        clients: [],
        loading: false,
        filterActive: false,
        onOpen: () => {},
        onAdd: () => {},
        onShowAll: () => {},
        role: "admin",
        routerSetupUnlocked: false,
        onSetupRouter: () => {},
      }),
    );
    expect(cardsOff).not.toContain("Set up this router");

    const tableOff = renderToStaticMarkup(
      wrapProviders(
        createElement(DevicesTable, {
          devices: [routerDevice],
          filtered: [routerDevice],
          loading: false,
          query: "",
          chip: "all",
          updateReady: new Set<string>(),
          needs: new Set<string>(),
          onChip: () => {},
          onAdd: () => {},
          onQuery: () => {},
          role: "admin",
          routerSetupUnlocked: false,
          onSetupRouter: () => {},
        }),
      ),
    );
    expect(tableOff).not.toContain("Set up this router");

    const tableOnAdmin = renderToStaticMarkup(
      wrapProviders(
        createElement(DevicesTable, {
          devices: [routerDevice],
          filtered: [routerDevice],
          loading: false,
          query: "",
          chip: "all",
          updateReady: new Set<string>(),
          needs: new Set<string>(),
          onChip: () => {},
          onAdd: () => {},
          onQuery: () => {},
          role: "admin",
          routerSetupUnlocked: true,
          onSetupRouter: () => {},
        }),
      ),
    );
    expect(tableOnAdmin).toContain("Set up this router");
  });
});

describe("OB3 Cards 1-4 (Prepare, Probe, Internet type, LAN & Wi-Fi)", () => {
  it("Card 1 renders read-only IPAM address, server SSH command, and LuCI path", () => {
    const fc: FirstContactPlan = {
      role: "router",
      address: "192.168.10.1",
      netmask: "255.255.255.0",
      subnet: "192.168.10.0/24",
      subnets: ["192.168.10.0/24"],
      needs_command: true,
      ssh_command: "ssh root@192.168.1.1 'uci set network.lan.ipaddr=192.168.10.1'",
      block: "uci set network.lan.ipaddr='192.168.10.1'",
      undo_command: "ssh root@192.168.1.1 'uci set network.lan.ipaddr=192.168.1.1'",
      luci_paths: [{ version: "24.10", steps: ["Click System, then Startup"], verified: false }],
      pc_warning: false,
      notes: [],
    };
    const html = renderToStaticMarkup(
      createElement(RouterSetupStep1Prepare, {
        devices: [],
        selectedDevice: null,
        onSelectDeviceId: () => {},
        ipam: {
          subnets: [
            {
              device_id: "r1",
              device_name: "Main router",
              interface: "lan",
              router_address: "192.168.10.1",
              cidr: "192.168.10.0/24",
            },
          ],
          addresses: [],
          routers: [],
          conflicts: [],
          notes: [],
          live_as_of: null,
          live_stale: false,
        },
        firstContact: fc,
        loading: false,
        error: "",
        onReloadPlan: () => {},
        onCheckFirstContact: async () => {},
        checkedOk: false,
        onAddRouter: () => {},
        onContinue: () => {},
        onCancel: () => {},
      }),
    );
    expect(html).toContain("Main router");
    expect(html).toContain("192.168.10.1");
    expect(html).not.toContain('value="192.168.10.1"');
    expect(html).toContain("ssh root@192.168.1.1");
    expect(html).toContain("Click System, then Startup");
    expect(html).toContain("Check device answers");
  });

  it("Card 2 names every passed check and names any failed step plainly", () => {
    const okChecks = buildProbeChecks(sampleProbeFresh, routerDevice, sampleSettingsWithRadios);
    expect(okChecks.every((c) => c.ok)).toBe(true);

    const failedProbe: RouterSetupProbe = {
      ...sampleProbeFresh,
      first_contact: false,
      first_contact_detail: "No answer at 192.168.1.1.",
      wan_type: "",
      mode: "adopt",
      backup_verified: false,
      blocked: ["This device has no WAN interface, so it cannot be set up as a router."],
    };
    const html = renderToStaticMarkup(
      createElement(RouterSetupStep2Probe, {
        device: routerDevice,
        probe: failedProbe,
        settings: null,
        busy: false,
        error: "",
        needsRead: false,
        onReadDevice: async () => {},
        onBackupNow: async () => {},
        backupBusy: false,
        onReprobe: async () => {},
        onBack: () => {},
        onNext: () => {},
      }),
    );
    expect(html).toContain("Failed: Device found at planned address");
    expect(html).toContain("Failed: DHCP off");
    expect(html).toContain("Failed: SSH on");
    expect(html).toContain("Failed: Internet port (WAN) detected");
    expect(html).toContain("Failed: Verified backup present");
    expect(html).toContain("Back up now");
  });

  it("Card 3 handles DHCP/PPPoE/Fixed and never leaks secrets into setup-plan answers", () => {
    const pppoeHtml = renderToStaticMarkup(
      createElement(RouterSetupStep3Internet, {
        detectedWan: "pppoe",
        wanType: "pppoe",
        onWanTypeChange: () => {},
        wanUsername: "alice@isp",
        onWanUsernameChange: () => {},
        wanPassword: "",
        onWanPasswordChange: () => {},
        onBack: () => {},
        onNext: () => {},
      }),
    );
    expect(pppoeHtml).toContain("Sealed login");
    expect(pppoeHtml).toContain('type="password"');
    expect(pppoeHtml).toContain('autoComplete="off"');

    const staticHtml = renderToStaticMarkup(
      createElement(RouterSetupStep3Internet, {
        detectedWan: "static",
        wanType: "static",
        onWanTypeChange: () => {},
        wanUsername: "",
        onWanUsernameChange: () => {},
        wanPassword: "",
        onWanPasswordChange: () => {},
        onBack: () => {},
        onNext: () => {},
      }),
    );
    expect(staticHtml).toContain("Fixed internet address");

    const payload = buildRouterPlanAnswers({
      wanType: "pppoe",
      wanUsername: "alice@isp",
      address: "192.168.1.1",
      lanNetmask: "255.255.255.0",
      dhcpStart: "100",
      dhcpLimit: "150",
      name: "Main router",
      country: "GB",
      ssid: "HomeWiFi",
      hasRadios: true,
      adoptHasWifi: false,
      timezone: "GMT0BST,M3.5.0/1,M10.5.0",
      zoneName: "Europe/London",
      sqmChosen: false,
    });
    expect(Object.keys(payload)).not.toContain("wan_password");
    expect(Object.keys(payload)).not.toContain("passphrase");
  });

  it("Card 4 shows Wi-Fi inputs only when the router has radios", () => {
    const noRadioCaps: DeviceCapabilities = {
      bands: [],
      full_wpad: false,
      wpad_known: true,
      hostapd_utils: false,
      switch_known: true,
    };
    const noRadioSettings: DeviceSettings = {
      ...sampleSettingsWithRadios,
      packages: { wireless: { version: "1", sections: [] } },
    };
    expect(deviceHasRadios(noRadioSettings, noRadioCaps, routerDevice)).toBe(false);
    expect(deviceHasRadios(sampleSettingsWithRadios, null, routerDevice)).toBe(true);

    const withoutRadiosHtml = renderToStaticMarkup(
      createElement(RouterSetupStep4Network, {
        simple: true,
        hasRadios: false,
        adoptHasWifi: false,
        existingSsids: [],
        deviceName: "Wired router",
        onDeviceNameChange: () => {},
        address: "192.168.1.1",
        onAddressChange: () => {},
        lanNetmask: "255.255.255.0",
        onLanNetmaskChange: () => {},
        dhcpStart: "100",
        onDhcpStartChange: () => {},
        dhcpLimit: "150",
        onDhcpLimitChange: () => {},
        zoneName: "UTC",
        onTimezonePick: () => {},
        country: "",
        onCountryChange: () => {},
        ssid: "",
        onSsidChange: () => {},
        wifiPassphrase: "",
        onWifiPassphraseChange: () => {},
        sqmChosen: false,
        onSqmChosenChange: () => {},
        busy: false,
        error: "",
        onBack: () => {},
        onPreview: () => {},
      }),
    );
    expect(withoutRadiosHtml).toContain("no Wi-Fi radios");
    expect(withoutRadiosHtml).not.toContain("Wi-Fi name");
    expect(withoutRadiosHtml).not.toContain("Wi-Fi password");
    expect(withoutRadiosHtml).not.toContain("Country code");

    const withRadiosHtml = renderToStaticMarkup(
      createElement(RouterSetupStep4Network, {
        simple: true,
        hasRadios: true,
        adoptHasWifi: false,
        existingSsids: [],
        deviceName: "Home router",
        onDeviceNameChange: () => {},
        address: "192.168.1.1",
        onAddressChange: () => {},
        lanNetmask: "255.255.255.0",
        onLanNetmaskChange: () => {},
        dhcpStart: "100",
        onDhcpStartChange: () => {},
        dhcpLimit: "150",
        onDhcpLimitChange: () => {},
        zoneName: "UTC",
        onTimezonePick: () => {},
        country: "GB",
        onCountryChange: () => {},
        ssid: "Home",
        onSsidChange: () => {},
        wifiPassphrase: "",
        onWifiPassphraseChange: () => {},
        sqmChosen: false,
        onSqmChosenChange: () => {},
        busy: false,
        error: "",
        onBack: () => {},
        onPreview: () => {},
      }),
    );
    expect(withRadiosHtml).toContain("Wi-Fi name");
    expect(withRadiosHtml).toContain("Wi-Fi password (optional)");
  });
});

describe("OB3 Cards 5-7 (Preview refusals, Apply shown-once password, Result & resume)", () => {
  it("Card 5 refuses replace without BOTH verified backup and exact typed device name", () => {
    const adoptProbeNoBackup: RouterSetupProbe = {
      ...sampleProbeFresh,
      mode: "adopt",
      backup_verified: false,
    };
    const adoptPlan = {
      ...samplePlan.plan,
      mode: "adopt" as const,
    };

    expect(
      canApplyRouterSetup({
        plan: adoptPlan,
        probe: adoptProbeNoBackup,
        off: {},
        ackDisruption: true,
        confirmName: "Main router",
        deviceName: "Main router",
      }).allowed,
    ).toBe(false);

    const adoptProbeWithBackup: RouterSetupProbe = { ...adoptProbeNoBackup, backup_verified: true };
    expect(
      canApplyRouterSetup({
        plan: adoptPlan,
        probe: adoptProbeWithBackup,
        off: {},
        ackDisruption: true,
        confirmName: "main router",
        deviceName: "Main router",
      }).allowed,
    ).toBe(false);

    expect(
      canApplyRouterSetup({
        plan: adoptPlan,
        probe: adoptProbeWithBackup,
        off: {},
        ackDisruption: true,
        confirmName: "Main router",
        deviceName: "Main router",
      }).allowed,
    ).toBe(true);

    const blockedHtml = renderToStaticMarkup(
      createElement(RouterSetupStep5Preview, {
        device: routerDevice,
        simple: true,
        probe: adoptProbeNoBackup,
        view: { ...samplePlan, plan: adoptPlan },
        off: {},
        onToggleItem: () => {},
        ackDisruption: true,
        onAckDisruptionChange: () => {},
        confirmName: "Main router",
        onConfirmNameChange: () => {},
        backupBusy: false,
        onBackupNow: async () => {},
        applyBusy: false,
        applyError: "",
        onBack: () => {},
        onApply: () => {},
      }),
    );
    expect(blockedHtml).toContain("Verified backup required before replace");
    expect(blockedHtml).toMatch(/disabled=""[^>]*>Apply setup/);
    expect(summarizePlanGroup("Internet", samplePlan.plan.items)).toContain("internet");
    expect(blockedHtml).toContain("Details");
    expect(blockedHtml).toContain("More choices");
  });

  it("Card 6 shows generated device password once and disables Continue until I saved it is ticked", () => {
    const doneRun: SetupRunRecord = {
      id: 7,
      status: "done",
      detail: "The router is set up.",
      stages: [
        { name: "Device and radios", status: "applied", detail: "" },
        { name: "Device password", status: "applied", detail: "Shown once" },
      ],
    };

    const unsavedHtml = renderToStaticMarkup(
      createElement(RouterSetupStep6Apply, {
        run: doneRun,
        devicePassword: "TempRouterPass20Chars",
        devicePwSaved: false,
        onDevicePwSaved: () => {},
        wifiPassphraseOnce: "",
        wifiPwSaved: false,
        onWifiPwSaved: () => {},
        onContinue: () => {},
      }),
    );
    expect(unsavedHtml).toContain("TempRouterPass20Chars");
    expect(unsavedHtml).toContain("I saved it");
    expect(unsavedHtml).toMatch(/disabled=""[^>]*>Continue to result/);

    const savedHtml = renderToStaticMarkup(
      createElement(RouterSetupStep6Apply, {
        run: doneRun,
        devicePassword: "TempRouterPass20Chars",
        devicePwSaved: true,
        onDevicePwSaved: () => {},
        wifiPassphraseOnce: "",
        wifiPwSaved: false,
        onWifiPwSaved: () => {},
        onContinue: () => {},
      }),
    );
    expect(savedHtml).not.toMatch(/disabled=""[^>]*>Continue to result/);

    const failedRun: SetupRunRecord = {
      id: 8,
      status: "failed",
      detail: "Stage 1 failed",
      stages: [
        { name: "Device and radios", status: "failed", detail: "SSH timeout" },
        { name: "Device password", status: "skipped", detail: "not run" },
      ],
    };
    const failedHtml = renderToStaticMarkup(
      createElement(RouterSetupStep6Apply, {
        run: failedRun,
        devicePassword: "UnusedPassword20Chars",
        devicePwSaved: false,
        onDevicePwSaved: () => {},
        wifiPassphraseOnce: "",
        wifiPwSaved: false,
        onWifiPwSaved: () => {},
        onContinue: () => {},
      }),
    );
    expect(failedHtml).not.toContain("UnusedPassword20Chars");
    expect(failedHtml).not.toMatch(/disabled=""[^>]*>Continue to result/);
  });

  it("Card 7 shows Internet not up yet instead of All good when WAN check is not internet_ok", () => {
    const doneRun: SetupRunRecord = {
      id: 7,
      status: "done",
      detail: "Applied.",
      stages: [],
      created_at: "2026-11-29T10:15:00Z",
    };

    const wanDownHtml = renderToStaticMarkup(
      createElement(RouterSetupStep7Result, {
        device: routerDevice,
        run: doneRun,
        wanCheck: {
          phase: "done",
          run: {
            id: "t1",
            runbook: "internet_down",
            title: "Internet down",
            status: "done",
            started_at: "2026-11-29T10:15:05Z",
            expires_at: "2026-11-29T10:25:05Z",
            steps: [
              { key: "ping", label: "Reach internet", status: "failed", detail: "Timed out" },
            ],
            verdict: {
              code: "no_internet",
              severity: "warning",
              text: "No response from internet.",
              evidence: {},
            },
          },
        },
        restoreLookupBusy: false,
        restoreError: "",
        restoreTarget: null,
        restoreStartedMsg: "",
        onClearRestoreTarget: () => {},
        onRestoreStarted: () => {},
        onCheckInternet: () => {},
        onCheckLogin: () => {},
        onStartRestore: () => {},
        onStartOver: () => {},
        onDone: () => {},
      }),
    );
    expect(wanDownHtml).toContain("Internet not up yet");
    expect(wanDownHtml).not.toContain("All good");
    expect(wanDownHtml).toContain("Check the login");
    expect(wanDownHtml).toContain("Put the old settings back");

    const wanUpState = routerSetupResultState(doneRun, {
      phase: "done",
      run: {
        id: "t2",
        runbook: "internet_down",
        title: "Internet check",
        status: "done",
        started_at: "2026-11-29T10:15:05Z",
        expires_at: "2026-11-29T10:25:05Z",
        steps: [],
        verdict: { code: "internet_ok", severity: "note", text: "Online.", evidence: {} },
      },
    });
    expect(wanUpState).toBe("all_good");
  });

  it("resumes active setup-runs step on reload and selects restorable backup safely", () => {
    expect(
      resumeRouterSetupStep([
        {
          id: 5,
          status: "applying",
          detail: "",
          stages: [{ name: "Check", status: "waiting", detail: "" }],
        },
      ]).step,
    ).toBe(6);
    expect(
      resumeRouterSetupStep([{ id: 5, status: "done", detail: "Done", stages: [] }]).step,
    ).toBe(7);

    const backups: DeviceBackup[] = [
      {
        id: "b-bad",
        device_id: "r1",
        captured_at: "2026-11-29T10:16:00Z",
        last_verified_at: "2026-11-29T10:16:00Z",
        scheduled: false,
        source: "manual",
        pinned: false,
        size_bytes: 100,
        file_count: 1,
        board_name: "mt6000",
        target: "mediatek",
        release: "24.10",
        hardware_id: "h1",
        host_key_fingerprint: "",
        cannot_restore: "No host key",
      },
      {
        id: "b-good",
        device_id: "r1",
        captured_at: "2026-11-29T10:10:00Z",
        last_verified_at: "2026-11-29T10:10:00Z",
        scheduled: true,
        source: "scheduled",
        pinned: false,
        size_bytes: 100,
        file_count: 1,
        board_name: "mt6000",
        target: "mediatek",
        release: "24.10",
        hardware_id: "h1",
        host_key_fingerprint: "SHA256:abc",
      },
    ];
    expect(findRestorableBackup(backups, null)?.id).toBe("b-good");
  });

  it("shows internet actions only when the internet step failed", () => {
    const run = (name: string) =>
      ({ stages: [{ name, status: "failed", detail: "x" }] }) as unknown as SetupRunRecord;
    expect(setupFailedAtInternet(run("Device and radios"))).toBe(false);
    expect(setupFailedAtInternet(run("Internet and home network"))).toBe(true);
    expect(setupFailedAtInternet(null)).toBe(true);
  });
});
