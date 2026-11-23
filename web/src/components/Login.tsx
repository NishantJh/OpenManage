import { setActions, toRole } from "../permissions";
import { useState } from "react";
import type { FormEvent } from "react";
import { Router, LockKeyhole } from "lucide-react";
import { apiJSON } from "../api";
import { Button } from "./ui";
import type { Role } from "../types";

export default function Login({
  onLogin,
  notice,
}: {
  onLogin: (username: string, role: Role) => void;
  notice?: string;
}) {
  const [username, setUsername] = useState(""),
    [password, setPassword] = useState(""),
    [code, setCode] = useState(""),
    [needCode, setNeedCode] = useState(false),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const data = await apiJSON<{ user: { username: string; role: string }; actions?: string[] }>(
        "/api/auth/login",
        "POST",
        { username, password, code },
        "Sign-in failed",
        { csrf: false },
      );
      setActions(data.actions);
      onLogin(data.user.username, toRole(data.user.role));
    } catch (e) {
      const msg = e instanceof Error ? e.message : "Sign-in failed";
      if (/two-step/i.test(msg)) setNeedCode(true);
      setError(msg === "two-step code required" ? "" : msg);
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="auth-screen">
      <form className="auth-card" onSubmit={submit}>
        <div className="auth-mark">
          <Router size={23} />
        </div>
        <div className="eyebrow">NETWORK CONTROL PLANE</div>
        <h1>Sign in to OpenManage</h1>
        <p>Use your local administrator account to manage your network.</p>
        {notice && !error && <div className="auth-notice">{notice}</div>}
        {error && <div className="auth-error">{error}</div>}
        <label>
          Username
          <input
            autoFocus
            autoComplete="username"
            required
            value={username}
            onChange={(e) => setUsername(e.target.value)}
          />
        </label>
        <label>
          Password
          <input
            type="password"
            autoComplete="current-password"
            required
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
        </label>
        {needCode && (
          <label>
            Two-step code (or a recovery code)
            <input
              autoFocus
              autoComplete="one-time-code"
              required
              value={code}
              onChange={(e) => setCode(e.target.value)}
            />
          </label>
        )}
        <Button
          type="submit"
          variant="primary"
          className="auth-submit"
          busy={busy}
          icon={<LockKeyhole size={15} />}
        >
          {busy ? "Signing in." : "Sign in"}
        </Button>
        <small>Sessions expire after 12 hours. Keep this service on a trusted network.</small>
      </form>
    </div>
  );
}
