import type { Role } from "../../types";

export const THEME_STORAGE_KEY = "om_theme";
export const DENSITY_STORAGE_KEY = "om_density";
export const LIGHT_BG_STORAGE_KEY = "om_bg_light";
export const DARK_BG_STORAGE_KEY = "om_bg_dark";
export const ACCENT_STORAGE_KEY = "om_accent";
export const MOTION_STORAGE_KEY = "om_motion";
export const APPEARANCE_EVENT = "om-appearance-change";

export type ThemeMode = "light" | "dark";
export const backgrounds = [
  { value: "white", label: "White", theme: "light" },
  { value: "gray", label: "Gray", theme: "light" },
  { value: "navy", label: "Navy", theme: "dark" },
  { value: "black", label: "Black", theme: "dark" },
] as const;
export type Background = (typeof backgrounds)[number]["value"];
export const accents = [
  { value: "standard", label: "Standard" },
  { value: "blue", label: "Blue" },
  { value: "teal", label: "Teal" },
  { value: "purple", label: "Purple" },
  { value: "pink", label: "Pink" },
] as const;
export type AccentColor = (typeof accents)[number]["value"];
export type DensityMode = "comfortable" | "compact";
export type MotionMode = "standard" | "reduce";
export type AppearancePrefs = {
  theme: ThemeMode;
  // Each side remembers its own background, so the top-bar toggle keeps both choices.
  lightBg: "white" | "gray";
  darkBg: "navy" | "black";
  accent: AccentColor;
  density: DensityMode;
  motion: MotionMode;
};

// "HomeWiFi · 5 GHz" -> "HomeWiFi (5 GHz)"; a label without a band is unchanged. Split on the
// last separator so an SSID that contains " · " keeps its own text.
export function wifiLabel(label: string): string {
  const i = label.lastIndexOf(" · ");
  return i < 0 ? label : `${label.slice(0, i)} (${label.slice(i + 3)})`;
}

export const roleLabels: Record<Role, string> = {
  admin: "Administrator",
  operator: "Operator",
  readonly: "Read-only",
};

export function roleLabel(role: string): string {
  if (role in roleLabels) return roleLabels[role as Role];
  return role || "Read-only";
}

export const authLabels = {
  brand: "OPENMANAGE",
  signInTitle: "Sign in to OpenManage",
  signInSubtitle: "Sign in with your administrator account.",
  signInAction: "Sign in",
  signingIn: "Signing in…",
  sessionNote: "Sessions expire after 12 hours. Keep this service on a trusted network.",
  setupTitle: "Set up OpenManage",
  setupAction: "Create administrator",
  settingUp: "Setting up…",
} as const;

export const appearanceLabels = {
  heading: "Appearance",
  subtitle: "How OpenManage looks on this device.",
  backgroundLabel: "Background",
  backgroundHelp: "The moon icon in the top bar switches between your light and dark background.",
  accentLabel: "Highlight color",
  accentHelp: "For buttons, links and highlights. Standard is blue in Light and teal in Dark.",
  densityLabel: "Spacing",
  densityHelp: "Compact fits more table rows and card details onto a screen.",
  densityComfortable: "Comfortable",
  densityCompact: "Compact",
  motionLabel: "Reduce motion",
  motionHelp: "Use simple fades and stop pulsing lights.",
  fineTuneLabel: "Always open Fine-tune",
  fineTuneHelp: "Open the extra settings on every card, with the OpenWrt names shown.",
} as const;

export function normalizeTheme(value: string | null | undefined): ThemeMode {
  return value === "dark" ? "dark" : "light";
}

export function normalizeAccent(value: string | null | undefined): AccentColor {
  return accents.find((a) => a.value === value)?.value ?? "standard";
}

export function currentBackground(prefs: AppearancePrefs): Background {
  return prefs.theme === "dark" ? prefs.darkBg : prefs.lightBg;
}

export function backgroundPatch(next: Background): Partial<AppearancePrefs> {
  if (next === "white" || next === "gray") return { theme: "light", lightBg: next };
  return { theme: "dark", darkBg: next };
}

export function normalizeDensity(value: string | null | undefined): DensityMode {
  return value === "compact" ? "compact" : "comfortable";
}

export function normalizeMotion(value: string | null | undefined): MotionMode {
  return value === "reduce" ? "reduce" : "standard";
}

export function readAppearancePrefs(): AppearancePrefs {
  try {
    return {
      theme: normalizeTheme(localStorage.getItem(THEME_STORAGE_KEY)),
      lightBg: localStorage.getItem(LIGHT_BG_STORAGE_KEY) === "gray" ? "gray" : "white",
      darkBg: localStorage.getItem(DARK_BG_STORAGE_KEY) === "black" ? "black" : "navy",
      accent: normalizeAccent(localStorage.getItem(ACCENT_STORAGE_KEY)),
      density: normalizeDensity(localStorage.getItem(DENSITY_STORAGE_KEY)),
      motion: normalizeMotion(localStorage.getItem(MOTION_STORAGE_KEY)),
    };
  } catch {
    return {
      theme: "light",
      lightBg: "white",
      darkBg: "navy",
      accent: "standard",
      density: "comfortable",
      motion: "standard",
    };
  }
}

export function applyAppearancePrefs(prefs: AppearancePrefs): void {
  if (typeof document === "undefined") return;
  const root = document.documentElement;
  root.dataset.theme = prefs.theme;
  const background = currentBackground(prefs);
  if (background === "gray" || background === "black") root.dataset.bg = background;
  else delete root.dataset.bg;
  if (prefs.accent === "standard") delete root.dataset.accent;
  else root.dataset.accent = prefs.accent;
  if (prefs.density === "compact") root.dataset.density = "compact";
  else delete root.dataset.density;
  if (prefs.motion === "reduce") root.dataset.motion = "reduce";
  else delete root.dataset.motion;
  const themeColor = { white: "#f4f6fb", gray: "#e2e2e2", navy: "#080c12", black: "#000000" };
  document
    .querySelector('meta[name="theme-color"]')
    ?.setAttribute("content", themeColor[background]);
}

export function saveAppearancePrefs(patch: Partial<AppearancePrefs>): AppearancePrefs {
  const next: AppearancePrefs = { ...readAppearancePrefs(), ...patch };
  try {
    localStorage.setItem(THEME_STORAGE_KEY, next.theme);
    localStorage.setItem(LIGHT_BG_STORAGE_KEY, next.lightBg);
    localStorage.setItem(DARK_BG_STORAGE_KEY, next.darkBg);
    if (next.accent === "standard") localStorage.removeItem(ACCENT_STORAGE_KEY);
    else localStorage.setItem(ACCENT_STORAGE_KEY, next.accent);
    if (next.density === "compact") localStorage.setItem(DENSITY_STORAGE_KEY, "compact");
    else localStorage.removeItem(DENSITY_STORAGE_KEY);
    if (next.motion === "reduce") localStorage.setItem(MOTION_STORAGE_KEY, "reduce");
    else localStorage.removeItem(MOTION_STORAGE_KEY);
  } catch {
    /* storage may be unavailable */
  }
  applyAppearancePrefs(next);
  if (typeof window !== "undefined") window.dispatchEvent(new Event(APPEARANCE_EVENT));
  return next;
}

export function firmwareCardStatus(
  firmware: string,
  hasUpdate: boolean,
  // False when no release list was read, so "Latest" would be a guess.
  checked = true,
): { label: string; tone: "ok" | "warn" | "mute" | "info" } {
  if (hasUpdate) return { label: "Update ready", tone: "info" };
  const clean = firmware.trim();
  if (!clean) return { label: "Not checked", tone: "mute" };
  // A snapshot build has no release to compare with, so it is never "latest".
  if (/\bSNAPSHOT\b/.test(clean)) return { label: "Snapshot", tone: "mute" };
  const match = /\b(\d{2})\.(\d{2})\b/.exec(clean);
  if (match && Number(match[1]) < 24) return { label: "Old", tone: "warn" };
  if (!checked) return { label: "Not checked", tone: "mute" };
  return { label: "Latest", tone: "ok" };
}

const rolloutStatusTexts: Record<string, string> = {
  draft: "Draft",
  previewed: "Ready to check",
  awaiting_canary: "Waiting for first device",
  canary_running: "Updating first device",
  awaiting_batch: "Waiting for next group",
  batch_running: "Updating group",
  paused: "Paused",
  complete: "Complete",
  cancelled: "Cancelled",
  queued: "Queued",
  ready: "Ready to update",
  done: "Done",
  done_with_warnings: "Done, needs a look",
  needs_attention: "Needs attention",
  failed: "Failed",
};

export function rolloutStatusLabel(status: string): string {
  if (status in rolloutStatusTexts) return rolloutStatusTexts[status];
  return status.replaceAll("_", " ");
}

const upgradeStatusTexts: Record<string, string> = {
  preparing: "Getting ready",
  ready: "Ready to install",
  stopped: "Stopped",
  flashing: "Installing",
  verifying: "Checking device",
  done: "Done",
  done_with_warnings: "Done, needs a look",
  needs_attention: "Needs attention",
};

export function upgradeStatusLabel(status: string): string {
  return upgradeStatusTexts[status] ?? status.replaceAll("_", " ");
}

const installStatusTexts: Record<string, string> = {
  running: "Working",
  done: "Done",
  failed: "Failed",
  stopped: "Stopped",
  ok: "OK",
  warning: "Needs a look",
};

export function installStatusLabel(status: string, step?: string): string {
  if (status === "running" && step) return step.replaceAll("_", " ");
  return installStatusTexts[status] ?? status.replaceAll("_", " ");
}

export function actorLabel(createdBy?: string | null): string {
  const actor = createdBy?.trim();
  return actor ? "Saved by " + actor : "Saved automatically";
}
