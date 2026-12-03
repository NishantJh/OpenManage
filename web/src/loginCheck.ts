// After a good password the server sets the session cookie. If the browser drops it (the server
// marks cookies Secure but the page was opened over plain http://), the next call fails with
// 401 and the app would say "session expired". Name the real cause instead.
export function blockedCookieMessage(protocol: string): string {
  return protocol === "http:"
    ? "Password accepted, but your browser would not keep the sign-in. This server needs a secure address: open it with https:// instead of http://."
    : "Password accepted, but your browser would not keep the sign-in. Allow cookies for this site, then try again.";
}
