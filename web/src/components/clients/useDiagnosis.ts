import { useCallback, useEffect, useRef, useState } from "react";
import { apiJSON } from "../../api";
import type { ClientDiagnosis } from "../../types";

export type DiagnosisLoad =
  | { phase: "loading" }
  | { phase: "error"; message: string }
  | { phase: "ready"; data: ClientDiagnosis };

export function useDiagnosis(clientId: string, enabled: boolean) {
  const [state, setState] = useState<DiagnosisLoad>({ phase: "loading" });
  const seq = useRef(0);
  const mounted = useRef(true);

  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);

  const reload = useCallback(async () => {
    if (!clientId) return;
    const id = ++seq.current;
    setState({ phase: "loading" });
    try {
      const data = await apiJSON<ClientDiagnosis>(
        `/api/wifi-clients/${encodeURIComponent(clientId)}/diagnosis`,
        "GET",
        undefined,
        "Could not diagnose this device",
      );
      if (mounted.current && id === seq.current) setState({ phase: "ready", data });
    } catch (e) {
      if (mounted.current && id === seq.current) {
        setState({
          phase: "error",
          message: e instanceof Error ? e.message : "Could not diagnose this device",
        });
      }
    }
  }, [clientId]);

  useEffect(() => {
    if (enabled) void reload();
  }, [enabled, reload]);

  return { state, reload };
}
