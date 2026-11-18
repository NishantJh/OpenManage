// What the signed-in user may do. The server sends the list of allowed action names with the
// sign-in and session replies (the same table the API enforces). This only shows or hides
// controls; the server still checks every request.
import type { Role } from "./types";

let allowed: Set<string> = new Set();
let everything = false;

// The server's role string, narrowed once where it enters the app; anything unexpected falls
// back to the least-privileged role so a payload drift can never widen a session's power.
export function toRole(s: unknown): Role {
  return s === "admin" || s === "operator" || s === "readonly" ? s : "readonly";
}

export function setActions(actions: string[] | undefined) {
  allowed = new Set(actions ?? []);
  everything = allowed.has("*"); // demo mode
}

export function can(action: string): boolean {
  return everything || allowed.has(action);
}
