import { plainError } from "./plainError";

// Every API call goes through here so state-changing requests always carry the CSRF token.
export function csrfToken() {
  return (
    document.cookie
      .split("; ")
      .find((c) => c.startsWith("om_csrf="))
      ?.slice("om_csrf=".length) ?? ""
  );
}

// The app listens for this to return to the sign-in screen when a session expires.
export const unauthorizedEvent = "om:unauthorized";
export function onUnauthorized(fn: () => void) {
  window.addEventListener(unauthorizedEvent, fn);
  return () => window.removeEventListener(unauthorizedEvent, fn);
}

type Method = "GET" | "POST" | "PUT" | "PATCH" | "DELETE";

function noteUnauthorized(r: Response, path: string) {
  if (r.status === 401 && !path.startsWith("/api/auth/login") && !path.startsWith("/api/auth/me"))
    window.dispatchEvent(new Event(unauthorizedEvent));
}

// No wait is endless: every request gives up, so every spinner ends in an answer.
// Uploads are left alone, since a slow link can take very long.
// Each limit is longer than the server's own for those routes (route_limits_test.go): giving
// up first would cancel work the server, and the device, are still doing.
export const requestLimitMs = { read: 2 * 60_000, write: 16 * 60_000, mesh: 45 * 60_000 };
function withTimeout(path: string, method: Method, signal?: AbortSignal) {
  if (!AbortSignal.timeout || !AbortSignal.any) return signal;
  const kind = method === "GET" ? "read" : path.startsWith("/api/network/mesh/") ? "mesh" : "write";
  const limit = AbortSignal.timeout(requestLimitMs[kind]);
  return signal ? AbortSignal.any([signal, limit]) : limit;
}

// apiFetch sends a request with the CSRF header on every non-GET call and a JSON body when given one.
// FormData and Blob bodies are passed through directly without overriding Content-Type.
export function apiFetch(
  path: string,
  method: Method = "GET",
  body?: unknown,
  { csrf = true, signal }: { csrf?: boolean; signal?: AbortSignal } = {},
) {
  const headers: Record<string, string> = {};
  const isRaw = body instanceof FormData || body instanceof Blob;
  if (body !== undefined && !isRaw) headers["Content-Type"] = "application/json";
  if (method !== "GET" && csrf) headers["X-CSRF-Token"] = csrfToken();
  const request = fetch(path, {
    method,
    headers,
    body: body === undefined ? undefined : isRaw ? body : JSON.stringify(body),
    signal: isRaw ? signal : withTimeout(path, method, signal),
  }).catch((e) => {
    if (e?.name === "TimeoutError")
      throw Error(
        "No answer in time. The work may still be running: check the result before trying again.",
      );
    throw e;
  });
  request.then((r) => noteUnauthorized(r, path)).catch(() => {});
  return request.then(plainFailure);
}

// In simple mode a failed JSON answer carries a plain-words error. Other answers pass through.
async function plainFailure(r: Response): Promise<Response> {
  if (r.ok || !r.headers.get("Content-Type")?.includes("json")) return r;
  try {
    const data = await r.clone().json();
    if (typeof data?.error !== "string") return r;
    const error = plainError(data.error);
    if (error === data.error) return r;
    const headers = new Headers(r.headers);
    headers.delete("Content-Length");
    return new Response(JSON.stringify({ ...data, error }), {
      status: r.status,
      statusText: r.statusText,
      headers,
    });
  } catch {
    return r;
  }
}

// apiJSON returns the parsed body, or throws an Error carrying the server's message (or fallback).
export async function apiJSON<T>(
  path: string,
  method: Method = "GET",
  body?: unknown,
  fallback = "Request failed",
  opts?: { csrf?: boolean; signal?: AbortSignal },
): Promise<T> {
  const r = await apiFetch(path, method, body, opts);
  const text = await r.text();
  let data: { error?: string; code?: string } = {};
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      /* an empty or non-JSON body is allowed for 204 responses */
    }
  }
  if (!r.ok) {
    // The sign-in call itself answers 401 for a wrong password or a missing two-step code:
    // keep its own message, which is not an expired session.
    if (r.status === 401 && !path.startsWith("/api/auth/login"))
      throw Object.assign(Error("Your session expired. Sign in again."), { status: r.status });
    throw Object.assign(Error(data.error || fallback), { status: r.status, code: data.code });
  }
  return data as T;
}

// apiStream reads an answer of one JSON object per line, handing over each as it arrives.
// The server ends a good run with a "done" line; anything else is a failed run.
export async function apiStream<E extends { type: string }>(
  path: string,
  method: Method,
  body: unknown,
  onEvent: (event: E) => void,
  fallback = "Request failed",
) {
  const r = await apiFetch(path, method, body);
  if (!r.ok || !r.body) {
    const data = await r.json().catch(() => ({}));
    throw Error(data.error || fallback);
  }
  const reader = r.body.getReader();
  const text = new TextDecoder();
  let rest = "";
  let done = false;
  for (;;) {
    const chunk = await reader.read().catch(() => ({ done: true, value: undefined }));
    rest += text.decode(chunk.value, { stream: !chunk.done });
    const lines = rest.split("\n");
    rest = lines.pop() ?? "";
    for (const line of lines) {
      if (!line) continue;
      const event = JSON.parse(line) as E | { type: "error"; error: string };
      if (event.type === "error") throw Error((event as { error: string }).error || fallback);
      done ||= event.type === "done";
      onEvent(event as E);
    }
    if (chunk.done) break;
  }
  if (!done) throw Error(fallback + ": the connection ended before it finished. Try again.");
}
