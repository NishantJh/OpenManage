import { setActions, toRole } from "../permissions";
import { useState } from "react";
import type { FormEvent } from "react";
import { Router, LockKeyhole } from "lucide-react";
import { apiFetch, apiJSON } from "../api";
import { blockedCookieMessage } from "../loginCheck";
import { Button, TextInput, authLabels } from "./ui";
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
      // Confirm the browser kept the session cookie before entering the app.
      const check = await apiFetch("/api/auth/me");
      if (check.status === 401) {
        setError(blockedCookieMessage(window.location.protocol));
        return;
      }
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
        <div className="eyebrow">{authLabels.brand}</div>
        <h1>{authLabels.signInTitle}</h1>
        <p>{authLabels.signInSubtitle}</p>
        {notice && !error && <div className="auth-notice">{notice}</div>}
        {error && <div className="auth-error">{error}</div>}
        <TextInput
          label="Username"
          autoFocus
          autoComplete="username"
          required
          value={username}
          onChange={setUsername}
        />
        <TextInput
          label="Password"
          type="password"
          autoComplete="current-password"
          required
          value={password}
          onChange={setPassword}
        />
        {needCode && (
          <TextInput
            label="Two-step code (or a recovery code)"
            autoFocus
            autoComplete="one-time-code"
            required
            value={code}
            onChange={setCode}
          />
        )}
        <Button
          type="submit"
          variant="primary"
          className="auth-submit"
          busy={busy}
          icon={<LockKeyhole size={15} />}
        >
          {busy ? authLabels.signingIn : authLabels.signInAction}
        </Button>
        <small>{authLabels.sessionNote}</small>
      </form>
    </div>
  );
}
