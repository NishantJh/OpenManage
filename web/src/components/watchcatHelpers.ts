import type { WatchcatStatus } from "../types";

export const WATCHCAT_MIN_PERIOD_MIN = 10;
export const WATCHCAT_MAX_PERIOD_MIN = 1440;
export const WATCHCAT_MIN_PING_MIN = 1;
export const WATCHCAT_MAX_PING_MIN = 15;
export const WATCHCAT_MIN_FORCE_SEC = 10;
export const WATCHCAT_MAX_FORCE_SEC = 300;
export const WATCHCAT_RESTART_LIMIT = 3;

export type WatchcatFormValues = {
  enabled: boolean;
  pingHost: string;
  periodMinutes: string;
  pingPeriodMinutes: string;
  forceDelaySeconds: string;
};

export function watchcatFormFromStatus(st: WatchcatStatus): WatchcatFormValues {
  return {
    enabled: st.enabled,
    pingHost: st.ping_host || st.default_ping_host || "",
    periodMinutes: String(st.period_minutes || 30),
    pingPeriodMinutes: String(st.ping_period_minutes || 1),
    forceDelaySeconds: String(st.force_delay_seconds || 60),
  };
}

export function validateWatchcatForm(
  form: WatchcatFormValues,
  status: WatchcatStatus,
): { ok: true; payload: Record<string, unknown> } | { ok: false; error: string } {
  if (!form.enabled) {
    return { ok: true, payload: { enabled: false } };
  }
  if (!status.installed) {
    return { ok: false, error: "Install the watchcat package on the Updates page first." };
  }
  if (status.tripped || status.restarts_24h >= WATCHCAT_RESTART_LIMIT) {
    return {
      ok: false,
      error: "Paused after 3 restarts in 24 hours. Check the connection before turning it back on.",
    };
  }
  const host = form.pingHost.trim();
  if (!host || /\s/.test(host)) {
    return { ok: false, error: "Enter a valid IPv4 address or hostname to ping." };
  }
  const period = Number(form.periodMinutes);
  if (
    !Number.isInteger(period) ||
    period < WATCHCAT_MIN_PERIOD_MIN ||
    period > WATCHCAT_MAX_PERIOD_MIN
  ) {
    return {
      ok: false,
      error: `Wait before restart must be ${WATCHCAT_MIN_PERIOD_MIN} to ${WATCHCAT_MAX_PERIOD_MIN} minutes.`,
    };
  }
  const pingPeriod = Number(form.pingPeriodMinutes);
  if (
    !Number.isInteger(pingPeriod) ||
    pingPeriod < WATCHCAT_MIN_PING_MIN ||
    pingPeriod > WATCHCAT_MAX_PING_MIN
  ) {
    return {
      ok: false,
      error: `Check interval must be ${WATCHCAT_MIN_PING_MIN} to ${WATCHCAT_MAX_PING_MIN} minutes.`,
    };
  }
  if (pingPeriod >= period) {
    return { ok: false, error: "Check interval must be shorter than the wait before restart." };
  }
  const forceDelay = Number(form.forceDelaySeconds);
  if (
    !Number.isInteger(forceDelay) ||
    forceDelay < WATCHCAT_MIN_FORCE_SEC ||
    forceDelay > WATCHCAT_MAX_FORCE_SEC
  ) {
    return {
      ok: false,
      error: `Reboot delay must be ${WATCHCAT_MIN_FORCE_SEC} to ${WATCHCAT_MAX_FORCE_SEC} seconds.`,
    };
  }
  return {
    ok: true,
    payload: {
      enabled: true,
      ping_host: host,
      period_minutes: period,
      ping_period_minutes: pingPeriod,
      force_delay_seconds: forceDelay,
    },
  };
}
