import { useState } from "react";
import { apiFetch } from "../api";
import type { AuditEvent } from "../types";

export function useAudit() {
  const [audit, setAudit] = useState<AuditEvent[]>([]),
    [auditLoading, setAuditLoading] = useState(true),
    [auditError, setAuditError] = useState("");
  async function loadAudit() {
    setAuditLoading(true);
    setAuditError("");
    try {
      const r = await apiFetch("/api/audit");
      if (!r.ok) throw Error();
      setAudit(await r.json());
    } catch {
      setAuditError("Could not load audit events.");
    } finally {
      setAuditLoading(false);
    }
  }
  return { audit, auditLoading, auditError, loadAudit };
}
