import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { Button, Modal, TextInput } from "./ui";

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
      setAsk((prev) => {
        prev?.done(null);
        return a;
      });
    };
    return () => {
      open = null;
      setAsk((prev) => {
        prev?.done(null);
        return null;
      });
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
        <TextInput
          label="Your password"
          type="password"
          autoComplete="current-password"
          autoFocus
          required
          value={password}
          onChange={setPassword}
        />
        <div className="modal-actions">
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
