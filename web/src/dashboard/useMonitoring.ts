import { useState } from "react";
import { apiFetch } from "../api";
import type { MonitoringCheck, MonitoringSettings } from "../types";

export function useMonitoring() {
  const [monitoring, setMonitoring] = useState(false),
    [monitorError, setMonitorError] = useState(""),
    [monitorHistory, setMonitorHistory] = useState<MonitoringCheck[]>([]),
    [savedSettings, setSavedSettings] = useState<MonitoringSettings | null>(null);
  async function loadMonitoring() {
    try {
      const [settingsResponse, historyResponse] = await Promise.all([
        apiFetch("/api/monitoring/settings"),
        apiFetch("/api/monitoring/history?limit=50"),
      ]);
      if (!settingsResponse.ok || !historyResponse.ok) throw Error();
      const settings = (await settingsResponse.json()) as MonitoringSettings;
      setSavedSettings(settings);
      setMonitoring(Boolean(settings.enabled));
      setMonitorHistory(await historyResponse.json());
      setMonitorError("");
    } catch {
      setMonitorError("Could not load the check schedule and history.");
    }
  }
  return {
    monitoring,
    setMonitoring,
    monitorError,
    monitorHistory,
    savedSettings,
    setSavedSettings,
    loadMonitoring,
  };
}
