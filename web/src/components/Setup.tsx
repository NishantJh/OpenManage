import { useState } from "react";
import type { FormEvent } from "react";
import { Router, KeyRound, Copy, Check } from "lucide-react";
import { apiJSON } from "../api";
import { Button } from "./ui";

// First-run setup (N1a): setup code from the server log, then the administrator, then the
// recovery key shown once. Nothing here touches a device.
export default function Setup({ onDone }: { onDone: () => void }) {
  const [code, setCode] = useState(""),
    [username, setUsername] = useState("admin"),
    [password, setPassword] = useState(""),
    [again, setAgain] = useState(""),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false),
    [recovery, setRecovery] = useState<string | null>(null),
    [saved, setSaved] = useState(false),
    [copied, setCopied] = useState(false);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setError("");
    if (password !== again) {
      setError("The two passwords are not the same.");
      return;
    }
    setBusy(true);
    try {
      const data = await apiJSON<{ recovery_key: string }>(
        "/api/setup",
        "POST",
        { code: code.trim(), username: username.trim(), password },
        "Setup failed",
        { csrf: false },
      );
      setPassword("");
      setAgain("");
      if (data.recovery_key) setRecovery(data.recovery_key);
      else onDone();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Setup failed");
    } finally {
      setBusy(false);
    }
  }

  async function copy() {
    try {
      await navigator.clipboard.writeText(recovery ?? "");
      setCopied(true);
    } catch {
      setCopied(false);
    }
  }

  if (recovery !== null)
    return (
      <div className="auth-screen">
        <div className="auth-card" role="group" aria-label="Recovery key">
          <div className="auth-mark">
            <KeyRound size={23} />
          </div>
          <div className="eyebrow">STEP 2 OF 2</div>
          <h1>Save your recovery key</h1>
          <p>
            This key protects the device logins OpenManage stores. It is shown once. Keep it in a
            password manager. You need it to restore OpenManage on another computer.
          </p>
          <code className="auth-key" data-testid="recovery-key">
            {recovery}
          </code>
          <Button
            type="button"
            variant="secondary"
            icon={copied ? <Check size={15} /> : <Copy size={15} />}
            onClick={copy}
          >
            {copied ? "Copied" : "Copy key"}
          </Button>
          <label className="auth-check">
            <input type="checkbox" checked={saved} onChange={(e) => setSaved(e.target.checked)} />I
            saved the recovery key
          </label>
          <Button type="button" variant="primary" disabled={!saved} onClick={onDone}>
            Continue to sign in
          </Button>
        </div>
      </div>
    );

  return (
    <div className="auth-screen">
      <form className="auth-card" onSubmit={submit}>
        <div className="auth-mark">
          <Router size={23} />
        </div>
        <div className="eyebrow">WELCOME · STEP 1 OF 2</div>
        <h1>Set up OpenManage</h1>
        <p>
          Make the administrator account. The setup code is in the server log: run{" "}
          <code>docker compose logs app</code> and look for “setup code”.
        </p>
        {error && <div className="auth-error">{error}</div>}
        <label>
          Setup code
          <input
            autoFocus
            autoComplete="off"
            required
            value={code}
            onChange={(e) => setCode(e.target.value)}
          />
        </label>
        <label>
          Your name for signing in
          <input
            autoComplete="username"
            required
            value={username}
            onChange={(e) => setUsername(e.target.value)}
          />
        </label>
        <label>
          Password (at least 12 characters)
          <input
            type="password"
            autoComplete="new-password"
            required
            minLength={12}
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
        </label>
        <label>
          Password again
          <input
            type="password"
            autoComplete="new-password"
            required
            minLength={12}
            value={again}
            onChange={(e) => setAgain(e.target.value)}
          />
        </label>
        <Button type="submit" variant="primary" className="auth-submit" busy={busy}>
          {busy ? "Setting up." : "Create administrator"}
        </Button>
        <small>The setup code works once. Keep this service on a trusted network.</small>
      </form>
    </div>
  );
}
