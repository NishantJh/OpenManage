// DFS channel lists for the pickers. Mirrors autochannel.StaticDFS in
// cmd/openmanage/autochannel/plan.go: 5 GHz 52-144 needs a radar check. Weather-radar
// channels 120-128 are never offered (docs/wifi.md).

export const DFS_CHANNELS: number[] = Array.from({ length: 24 }, (_, i) => 52 + i * 4).filter(
  (ch) => !(ch >= 120 && ch <= 128),
);

export const NON_DFS_5GHZ_CHANNELS = [36, 40, 44, 48, 149, 153, 157, 161, 165];

export function isDFSChannel(value: string | number | undefined | null): boolean {
  const ch = typeof value === "number" ? value : Number(value);
  return Number.isInteger(ch) && ch >= 52 && ch <= 144;
}

export type ChannelChoice = { channel: number; dfs: boolean };

// channelChoices lists the common channels for one radio band. Other bands keep the free-text
// field: 2.4 GHz and 6 GHz never need a radar check.
export function channelChoices(band: string): ChannelChoice[] {
  if (band !== "5g") return [];
  return [
    ...NON_DFS_5GHZ_CHANNELS.map((channel) => ({ channel, dfs: false })),
    ...DFS_CHANNELS.map((channel) => ({ channel, dfs: true })),
  ];
}

// dfsApplySeconds is the plain "about a minute" the preview and the apply card say. The
// server window is dfsRollbackSeconds (180 s) and the lab tunes it; the browser only shows
// the radar check itself, which is about 60 s.
export const DFS_CHECK_SECONDS = 60;

// dfsApplyText is the apply card's countdown line. It never claims the change is done.
export function dfsApplyText(secondsLeft: number): string {
  if (secondsLeft > 0) return `Checking for radar, about ${secondsLeft} s`;
  return "Still checking for radar. The radio stays off until the check finishes.";
}

export type DfsRegionInfo = {
  region: string;
  note: string;
  country: string;
  fix: string;
  issueUrl: string;
};

// A radio's stored radar region only exists after the auto channel run has seen it, and it can
// be older than a country change or a radar-rules fix. Those stored words are not proof.
export function dfsRegionIsKnown(info: DfsRegionInfo | undefined): boolean {
  return info?.region === "ETSI" || info?.region === "FCC" || info?.region === "JP";
}

// regionFromLive turns one live read of the device's radar rules (GET .../wifi/dfs-rules) into
// the picker's per-radio info, so a radio with no stored state is not shown as unreadable.
export function regionFromLive(st: {
  state: string;
  country: string;
  region: string;
  reason: string;
  issue_url?: string;
}): DfsRegionInfo {
  const base = { country: st.country, note: "", fix: "", issueUrl: "" };
  switch (st.state) {
    case "ready":
    case "applied":
      return { ...base, region: st.region };
    case "fix_available":
    case "reset":
      return { ...base, region: "UNSET", fix: "available" };
    case "blocked":
      return { ...base, region: "UNSET", fix: "available", note: st.reason };
    case "no_info":
      return { ...base, region: "UNSET", fix: "none", issueUrl: st.issue_url ?? "" };
    case "no_country":
      return { ...base, region: "UNSET", note: st.reason };
    default:
      return { ...base, region: "unknown" };
  }
}
