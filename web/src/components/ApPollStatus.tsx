import { plainError } from "../plainError";
import { useApi } from "../useApi";
import { Callout } from "./ui";
import type { Device } from "../types";

type PollStatus = {
  device_id: string;
  polled_at: string;
  ok: boolean;
  error?: string;
  clients: number;
  usteer?: boolean;
  usteer_clients?: number;
  usteer_truncated?: boolean;
};

// Lists access points whose latest Wi-Fi poll failed, so an AP with no devices on the map is
// explained instead of silently empty. The status lives in server memory and refills after the
// next poll; it shows nothing while every AP is read fine.
export default function ApPollStatus({
  devices,
  tracking,
}: {
  devices: Device[];
  tracking: boolean;
}) {
  const { data: status = [], error } = useApi<PollStatus[]>("/api/wifi-clients/status", {
    pollMs: 60000,
    enabled: tracking,
    fallback: "Could not read the access-point poll status.",
  });
  const absent = new Set(devices.filter((d) => d.wifi_absent).map((d) => d.id));
  const visible = status.filter((s) => !absent.has(s.device_id));
  const bad = visible.filter((s) => !s.ok),
    good = visible.filter((s) => s.ok);
  if (!tracking) return null;
  const name = (id: string) => devices.find((d) => d.id === id)?.name ?? "Unknown access point";
  const withU = good.filter((s) => s.usteer && !s.usteer_truncated),
    withoutU = good.filter((s) => !s.usteer),
    cutU = good.filter((s) => s.usteer_truncated);
  // Polls succeed but every access point reports 0 stations while usteer hears some: the device
  // list is empty because hostapd gave no station list, not because nobody is connected.
  const silent = good.length > 0 && good.every((s) => s.clients === 0);
  const heard = good.reduce((n, s) => n + (s.usteer_clients ?? 0), 0);
  return (
    <>
      {silent && heard > 0 && (
        <Callout tone="warn">
          The access points answered, but none listed a connected device, while usteer hears{" "}
          {heard}. Check that Wi-Fi is on and hostapd is running on each access point (Wi-Fi page),
          then wait for the next poll.
        </Callout>
      )}
      {error && <Callout tone="warn">{error}</Callout>}
      {bad.map((s) => (
        <Callout key={s.device_id} tone="error">
          <b>{name(s.device_id)}</b> could not be read: {plainError(s.error || "unknown problem")}.
          Its devices are not updating.
        </Callout>
      ))}
      {good.length > 0 && (
        <Callout tone="info">
          {withU.length > 0 && (
            <>
              <b>usteer</b> data from {withU.map((s) => name(s.device_id)).join(", ")}.{" "}
            </>
          )}
          {cutU.length > 0 && (
            <>
              usteer data from {cutU.map((s) => name(s.device_id)).join(", ")} was too large and was
              skipped this time.{" "}
            </>
          )}
          {withoutU.length > 0 && (
            <>
              No usteer on {withoutU.map((s) => name(s.device_id)).join(", ")}
              {withU.length === 0
                ? ": devices are placed in the room of the access point they are connected to. Install usteer on your access points for better placement."
                : "."}
            </>
          )}
        </Callout>
      )}
    </>
  );
}
