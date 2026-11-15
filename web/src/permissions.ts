// What the signed-in user may do. The server sends the list of allowed action names with the
// sign-in and session replies (the same table the API enforces). This only shows or hides
// controls; the server still checks every request.
let allowed: Set<string> = new Set();
let everything = false;

export function setActions(actions: string[] | undefined) {
  allowed = new Set(actions ?? []);
  everything = allowed.has("*"); // demo mode
}

export function can(action: string): boolean {
  return everything || allowed.has(action);
}
