import { useEffect, useState } from "react";
import { Router } from "lucide-react";
import { apiFetch, onUnauthorized } from "./api";
import { AppBoundary } from "./components/AppBoundary";
import Dashboard from "./components/Dashboard";
import { ToastProvider, Loading } from "./components/ui";
import { NetworkStateProvider } from "./networkState";
import Login from "./components/Login";
import Setup from "./components/Setup";
import { setActions, toRole } from "./permissions";
import type { Role } from "./types";

export default function App() {
  return (
    <AppBoundary>
      <AppRoot />
    </AppBoundary>
  );
}

function AppRoot() {
  const [username, setUsername] = useState<string | null>(null),
    [role, setRole] = useState<Role | null>(null),
    [checking, setChecking] = useState(true),
    [authNotice, setAuthNotice] = useState(""),
    [needsSetup, setNeedsSetup] = useState(false);
  useEffect(() => {
    let alive = true;
    apiFetch("/api/auth/me")
      .then(async (r) => {
        if (!r.ok) throw Error("not signed in");
        return r.json();
      })
      .then((data) => {
        if (alive) {
          setActions(data.actions as string[] | undefined);
          setUsername(data.user.username as string);
          setRole(toRole(data.user.role));
        }
      })
      .catch(() => {
        if (alive) setUsername(null);
        // A fresh install has no user yet: show first-run setup instead of sign-in.
        return apiFetch("/api/setup/status")
          .then((r) => (r.ok ? r.json() : { needs_setup: false }))
          .then((s) => alive && setNeedsSetup(Boolean(s.needs_setup)))
          .catch(() => {});
      })
      .finally(() => {
        if (alive) setChecking(false);
      });
    return () => {
      alive = false;
    };
  }, []);
  useEffect(
    () =>
      onUnauthorized(() => {
        setActions([]);
        setUsername(null);
        setRole(null);
        setAuthNotice("Your session expired. Sign in again.");
      }),
    [],
  );
  async function logout() {
    try {
      await apiFetch("/api/auth/logout", "POST");
    } finally {
      setActions([]);
      setUsername(null);
      setRole(null);
      setAuthNotice("");
    }
  }
  if (checking)
    return (
      <div className="auth-screen">
        <div className="auth-card">
          <div className="brand-icon">
            <Router size={21} />
          </div>
          <h1>OpenManage</h1>
          <p>
            <Loading label="Checking your session…" />
          </p>
        </div>
      </div>
    );
  if (!username && needsSetup)
    return (
      <Setup
        onDone={() => {
          setAuthNotice("Setup finished. Sign in with the account you just made.");
          setNeedsSetup(false);
        }}
      />
    );
  if (!username)
    return (
      <Login
        onLogin={(name, userRole) => {
          setAuthNotice("");
          setUsername(name);
          setRole(userRole);
        }}
        notice={authNotice}
      />
    );
  return (
    <ToastProvider>
      <NetworkStateProvider>
        <Dashboard username={username} role={role ?? "readonly"} onLogout={logout} />
      </NetworkStateProvider>
    </ToastProvider>
  );
}
