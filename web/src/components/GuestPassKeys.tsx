import { focusAttr } from "../focus";
import { useCallback, useEffect, useState } from "react";
import { KeyRound, Trash2 } from "lucide-react";
import { apiJSON } from "../api";
import type { GuestPassKey } from "../types";
import { Button, StatusPill, shortTime } from "./ui";

// Lists a device's guest pass keys and lets an admin or operator remove one now.
// Key material is never shown here. Hidden when the feature is off on the server.
export default function GuestPassKeys({
  deviceID,
  deviceName,
}: {
  deviceID: string;
  deviceName: string;
}) {
  const [keys, setKeys] = useState<GuestPassKey[] | null>(null),
    [error, setError] = useState(""),
    [off, setOff] = useState(false),
    [confirm, setConfirm] = useState(""),
    [busy, setBusy] = useState("");
  const base = "/api/devices/" + encodeURIComponent(deviceID) + "/guest-pass-keys";
  const load = useCallback(
    () =>
      apiJSON<{ keys: GuestPassKey[] }>(base, "GET", undefined, "Could not load guest passes")
        .then((d) => {
          setKeys(d.keys);
          setOff(false);
        })
        .catch((e) => {
          const m = e instanceof Error ? e.message : "";
          if (m === "not found") setOff(true);
          else setError(m || "Could not load guest passes");
        }),
    [base],
  );
  useEffect(() => {
    setKeys(null);
    setError("");
    setConfirm("");
    void load();
  }, [load]);

  async function remove(k: GuestPassKey) {
    setBusy(k.id);
    setError("");
    try {
      await apiJSON(
        base + "/" + encodeURIComponent(k.id),
        "DELETE",
        undefined,
        "Could not remove the guest pass",
      );
      setConfirm("");
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not remove the guest pass");
    } finally {
      setBusy("");
    }
  }

  if (off) return null;
  const live = (keys ?? []).filter((k) => k.status === "active"),
    past = (keys ?? []).filter((k) => k.status !== "active");
  const tone = (s: string) => (s === "active" ? "ok" : "warn");
  return (
    <div className="guest-pass-keys" {...focusAttr("guest_keys:" + deviceID)}>
      <h3>
        <KeyRound size={14} /> Guest passes on {deviceName}
      </h3>
      {error && <div className="error">{error}</div>}
      {keys === null && !error && <small>Loading...</small>}
      {keys !== null && keys.length === 0 && (
        <p className="guest-wifi-empty">No guest passes yet.</p>
      )}
      {live.length > 0 && (
        <div className="notice">
          Removing a pass stops new joins with it. Guests already connected stay on until they
          reconnect. The guest Wi-Fi restarts, so guests may reconnect once.
        </div>
      )}
      {[...live, ...past].map((k) => (
        <div className="guest-network-head" key={k.id}>
          <div>
            <b>{k.ssid || "(no name)"}</b>
            <small>
              {k.source === "bot" ? "Made by chat bot" : "Made in OpenManage"} · made{" "}
              {shortTime(k.created_at)} ·{" "}
              {k.status === "active"
                ? "ends"
                : k.status === "removed" && k.removed_at
                  ? "removed"
                  : "ended"}{" "}
              {shortTime(k.status === "removed" && k.removed_at ? k.removed_at : k.expires_at)}
            </small>
          </div>
          <StatusPill tone={tone(k.status)}>{k.status}</StatusPill>
          {k.status === "active" &&
            (confirm === k.id ? (
              <span className="tools">
                <Button
                  variant="danger"
                  size="sm"
                  disabled={busy !== ""}
                  onClick={() => void remove(k)}
                >
                  {busy === k.id ? "Removing…" : "Yes, remove"}
                </Button>
                <Button
                  variant="secondary"
                  size="sm"
                  disabled={busy !== ""}
                  onClick={() => setConfirm("")}
                >
                  Keep
                </Button>
              </span>
            ) : (
              <Button
                variant="secondary"
                size="sm"
                icon={<Trash2 size={14} />}
                disabled={busy !== ""}
                onClick={() => setConfirm(k.id)}
              >
                Remove
              </Button>
            ))}
        </div>
      ))}
    </div>
  );
}
