import { apiJSON } from "./api";
import type { ConnectionLink, ConnectionLinksResponse, PortProbeResponse } from "./types";

// The connections store over HTTP (C4, docs/connections.md section 2). One place builds the
// request shapes, so the topology form and a later ask card (C5) cannot drift. C3 owns the read
// endpoint and returns a bare array; the demo returns {links}. Both are the same rows.

export type ConnectionLinkInput = Pick<
  ConnectionLink,
  "child_kind" | "child_id" | "child_port" | "parent_kind" | "parent_id" | "parent_port" | "medium"
>;

export function toLinkInput(link: ConnectionLink): ConnectionLinkInput {
  return {
    child_kind: link.child_kind,
    child_id: link.child_id,
    child_port: link.child_port,
    parent_kind: link.parent_kind,
    parent_id: link.parent_id,
    parent_port: link.parent_port,
    medium: link.medium,
  };
}

// The endpoint answers {links}; an older or newer build may answer a bare array. Both are the
// same rows, so accept either instead of breaking the page.
export function normalizeConnectionLinks(body: unknown): ConnectionLink[] {
  if (Array.isArray(body)) return body as ConnectionLink[];
  const links = (body as ConnectionLinksResponse | null)?.links;
  return Array.isArray(links) ? links : [];
}

export async function fetchConnectionLinks(): Promise<ConnectionLink[] | null> {
  try {
    return normalizeConnectionLinks(await apiJSON<unknown>("/api/network/links"));
  } catch {
    return null;
  }
}

export async function saveConnectionLink(input: ConnectionLinkInput): Promise<void> {
  await apiJSON<{ ok: boolean }>(
    "/api/network/links",
    "PUT",
    input,
    "Could not save the connection",
  );
}

export async function clearConnectionLink(kind: "device" | "switch", id: string): Promise<void> {
  await apiJSON<{ ok: boolean }>(
    `/api/network/links/${encodeURIComponent(kind)}/${encodeURIComponent(id)}`,
    "DELETE",
    undefined,
    "Could not clear the connection",
  );
}

export async function runConnectionProbe(): Promise<PortProbeResponse> {
  return apiJSON<PortProbeResponse>(
    "/api/network/probe",
    "POST",
    undefined,
    "Could not check connections",
  );
}
