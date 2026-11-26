import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { Button, Modal } from "./ui";

// One shared "enter your password" step for destructive admin actions (flash, package
// install, user admin). askAdminPassword resolves to the password, or null if cancelled.
// The password goes in the request body only and is never stored.
type Ask = { reason: string; done: (password: string | null) => void };
let open: ((ask: Ask) => void) | null = null;

export function askAdminPassword(reason: string): Promise<string | null> {
  return new Promise((resolve) => {
    if (open) open({ reason, done: resolve });
    else resolve(null);
  });
}

export default function AdminPasswordPrompt() {
  const [ask, setAsk] = useState<Ask | null>(null),
    [password, setPassword] = useState("");
  useEffect(() => {
    open = (a) => {
      setPassword("");
      setAsk(a);
    };
    return () => {
      open = null;
    };
  }, []);
  if (!ask) return null;
  const finish = (value: string | null) => {
    ask.done(value);
    setAsk(null);
    setPassword("");
  };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (password) finish(password);
  };
  return (
    <Modal
      confirm
      title="Confirm with your password"
      subtitle={ask.reason}
      onClose={() => finish(null)}
    >
      <form onSubmit={submit}>
        <label>
          Your password
          <input
            type="password"
            autoComplete="current-password"
            autoFocus
            required
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
        </label>
        <div className="tools">
          <Button variant="primary" type="submit" disabled={!password}>
            Confirm
          </Button>
          <Button variant="ghost" onClick={() => finish(null)}>
            Cancel
          </Button>
        </div>
      </form>
    </Modal>
  );
}
