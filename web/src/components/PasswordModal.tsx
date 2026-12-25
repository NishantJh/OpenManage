import { useId, useState } from "react";
import type { FormEvent } from "react";
import { KeyRound } from "lucide-react";
import { apiJSON } from "../api";
import { Callout, Button, Field, TextInput, useDialog } from "./ui";

// One modal for the password flows: a user changing their own password (needs the
// current one), and an administrator resetting someone else's or a Wi-Fi user's.
export default function PasswordModal({
  target,
  network = false,
  onClose,
  onDone,
}: {
  target: { id: string; username: string } | null;
  network?: boolean;
  onClose: () => void;
  onDone: (message: string) => void;
}) {
  const titleId = useId(),
    dialogRef = useDialog<HTMLFormElement>(onClose);
  const own = target === null;
  const [current, setCurrent] = useState(""),
    [next, setNext] = useState(""),
    [confirm, setConfirm] = useState(""),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  async function submit(e: FormEvent) {
    e.preventDefault();
    setError("");
    if (next !== confirm) {
      setError("The new passwords do not match.");
      return;
    }
    setBusy(true);
    try {
      if (own) {
        await apiJSON(
          "/api/auth/password",
          "POST",
          { current_password: current, new_password: next },
          "Could not change your password",
        );
        onDone("Password changed. Your other sessions were signed out.");
      } else {
        await apiJSON(
          (network ? "/api/network-users/" : "/api/users/") + target.id + "/password",
          "POST",
          network ? { password: next } : { password: next, admin_password: current },
          "Could not reset the password",
        );
        onDone(
          "Password reset for " +
            target.username +
            "." +
            (network
              ? " Their devices need the new password to rejoin Wi-Fi."
              : " Their sessions were signed out."),
        );
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not change the password");
    } finally {
      setBusy(false);
      setCurrent("");
    }
  }
  return (
    <div
      className="overlay"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <form
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
        className="modal"
        onSubmit={submit}
      >
        <div className="modal-head">
          <div>
            <div className="eyebrow">ACCESS</div>
            <h2 id={titleId}>{own ? "Change your password" : "Reset password"}</h2>
            <p>
              {own
                ? "Other sessions for your account will be signed out."
                : network
                  ? "Sets a new Wi-Fi password for " + target.username + "."
                  : "Sets a new password for " + target.username + " and signs them out."}
            </p>
          </div>
          <button type="button" className="close" aria-label="Close" onClick={onClose}>
            ×
          </button>
        </div>
        {(own || !network) && (
          <Field label={own ? "Current password" : "Your password"}>
            <TextInput
              type="password"
              autoComplete="current-password"
              required
              autoFocus
              value={current}
              onChange={setCurrent}
            />
          </Field>
        )}
        <Field label="New password" help="12 to 72 characters.">
          <TextInput
            type="password"
            autoComplete="new-password"
            required
            minLength={12}
            maxLength={72}
            autoFocus={!own && network}
            value={next}
            onChange={setNext}
          />
        </Field>
        <Field label="Confirm new password">
          <TextInput
            type="password"
            autoComplete="new-password"
            required
            value={confirm}
            onChange={setConfirm}
          />
        </Field>
        {error && <Callout tone="error">{error}</Callout>}
        <div className="modal-actions">
          <Button variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button busy={busy} variant="primary" type="submit" disabled={busy}>
            {busy ? (
              "Saving…"
            ) : (
              <>
                <KeyRound size={15} /> {own ? "Change password" : "Reset password"}
              </>
            )}
          </Button>
        </div>
      </form>
    </div>
  );
}
