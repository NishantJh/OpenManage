import type { Role } from "./types";

// The first welcome flow is shown once per browser, on a fresh database with no devices, and
// only to an administrator. A read-only user never sees it.
export const WELCOME_KEY = "om_welcome";

export function shouldShowWelcome({
  role,
  deviceCount,
  loading,
  stored,
}: {
  role: Role;
  deviceCount: number;
  loading: boolean;
  stored: string | null;
}): boolean {
  return role === "admin" && !loading && deviceCount === 0 && !stored;
}

// A browser that closed the flow part way resumes on the same step; "done" stays closed.
export function welcomeStep(stored: string | null): number {
  if (!stored) return 1;
  const n = Number(stored);
  return Number.isInteger(n) && n >= 1 && n <= 4 ? n : 1;
}

// A fresh database has no devices and no stored first-run flag.
export function welcomeDone(stored: string | null): boolean {
  return stored === "done";
}
