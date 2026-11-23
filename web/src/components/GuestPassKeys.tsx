import { focusAttr } from "../focus";
import { useCallback, useEffect, useState } from "react";
import { KeyRound, Trash2 } from "lucide-react";
import { apiJSON } from "../api";
import type { GuestPassKey } from "../types";
import { Button, EmptyState, StatusPill, shortTime } from "./ui";
import { navigate } from "../nav";

type TaggedKey = GuestPassKey & { deviceID: string; deviceName: string };

// Lists guest pass keys across the chosen network's devices in one section so empty states
// never repeat per device. Key material is never shown here. Hidden when the feature is off.
export default function GuestPassKeys({ devices }: { devices: [string, string][] }) {
  const [keys, setKeys] = useState<TaggedKey[] | null>(null),
    [error, setError] = useState(""),
    [off, setOff] = useState(false),
    [confirm, setConfirm] = useState(""),
    [busy, setBusy] = useState("");
  const devSig = devices.map(([id, name]) => id + ":" + name).join("|");
  const load = useCallback(async () => {
    if (devices.length === 0) {
      setKeys([]);
      setOff(false);
      return;
    }
    try {
      const results = await Promise.all(
        devices.map(async ([id, name]) => {
          try {
            const d = await apiJSON<{ keys: GuestPassKey[] }>(
              "/api/devices/" + encodeURIComponent(id) + "/guest-pass-keys",
              "GET",
              undefined,
              "Could not load guest passes",
            );
            return {
              off: false,
              items: d.keys.map((k) => ({ ...k, deviceID: id, deviceName: name })),
            };
          } catch (e) {
            const m = e instanceof Error ? e.message : "";
            if (m === "not found") return { off: true, items: [] as TaggedKey[] };
            throw e;
          }
        }),
      );
      if (results.every((r) => r.off)) {
        setOff(true);
        setKeys([]);
      } else {
        setOff(false);
        setKeys(results.flatMap((r) => r.items));
      }
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load guest passes");
    }
  }, [devSig]);

  useEffect(() => {
    setKeys(null);
    setError("");
    setConfirm("");
    void load();
  }, [load]);

  async function remove(k: TaggedKey) {
    setBusy(k.deviceID + ":" + k.id);
    setError("");
    try {
      await apiJSON(
        "/api/devices/" +
          encodeURIComponent(k.deviceID) +
          "/guest-pass-keys/" +
          encodeURIComponent(k.id),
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

  if (off || devices.length === 0) return null;
  const live = (keys ?? []).filter((k) => k.status === "active"),
    past = (keys ?? []).filter((k) => k.status !== "active");
  const tone = (s: string) => (s === "active" ? "ok" : "warn");
  return (
    <div className="guest-pass-keys" {...focusAttr("guest_keys:" + devices[0][0])}>
      <h3>
        <KeyRound size={14} aria-hidden="true" /> Guest passes
      </h3>
      {error && <div className="error">{error}</div>}
      {keys === null && !error && <small>Loading…</small>}
      {keys !== null && keys.length === 0 && (
        <EmptyState
          picture="guest"
          title="No guest passes yet."
          action={
            <Button variant="secondary" onClick={() => navigate("/preferences?tab=notifications")}>
              Configure chat bot
            </Button>
          }
        />
      )}
      {live.length > 0 && (
        <div className="notice">
          Removing a pass stops new joins with it. Guests already connected stay on until they
          reconnect. The guest Wi-Fi restarts, so guests may reconnect once.
        </div>
      )}
      {[...live, ...past].map((k) => {
        const rowKey = k.deviceID + ":" + k.id;
        return (
          <div className="guest-network-head" key={rowKey}>
            <div>
              <b>{k.ssid || "(no name)"}</b>
              <small>
                {devices.length > 1 ? k.deviceName + " · " : ""}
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
              (confirm === rowKey ? (
                <span className="tools">
                  <Button
                    variant="danger"
                    size="sm"
                    disabled={busy !== ""}
                    onClick={() => void remove(k)}
                  >
                    {busy === rowKey ? "Removing…" : "Yes, remove"}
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
                  onClick={() => setConfirm(rowKey)}
                >
                  Remove
                </Button>
              ))}
          </div>
        );
      })}
    </div>
  );
}
