import { useState } from "react";
import { apiJSON } from "../api";
import { navigate } from "../nav";
import { Button, Callout, Field, TextInput } from "./ui";
import { usePlain } from "../useUIPrefs";

// Radar rules for a country the device's regulatory database does not cover (dfs-global G4-lite).
// "fix=available": OpenManage has a reviewed, cited rule and can set the one missing region.
// "fix=none": no reviewed rule exists; say why DFS is off and offer a prefilled GitHub issue so
// a solution can be shared. Nothing here changes the country or any power limit.

export type DfsRulesStatus = {
  state: string;
  country: string;
  region: string;
  fix_region?: string;
  reason: string;
  note?: { rule: string; rule_url: string; region_source: string; tpc: string; reviewed: string };
  issue_url?: string;
  phys_unset?: string[];
  done?: boolean;
  message?: string;
};

export type DfsRulesCardProps = {
  deviceId: string;
  deviceName: string;
  country: string;
  fix: string; // "available" | "none"
  issueUrl?: string;
  onChanged?: () => void;
  // When set, the caller shows one combined "rules are on" line for all devices, so this card
  // does not print its own.
  onApplied?: (message: string, deviceName: string) => void;
};

export function DfsRulesCard({
  deviceId,
  deviceName,
  country,
  fix,
  issueUrl,
  onChanged,
  onApplied,
}: DfsRulesCardProps) {
  const plain = usePlain();
  const [st, setSt] = useState<DfsRulesStatus | null>(null);
  const [typed, setTyped] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [done, setDone] = useState("");
  const path = `/api/devices/${deviceId}/wifi/dfs-rules`;

  async function load() {
    setBusy(true);
    setError("");
    try {
      setSt(
        await apiJSON<DfsRulesStatus>(path, "GET", undefined, "Could not read the radar rules"),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not read the radar rules");
    } finally {
      setBusy(false);
    }
  }

  async function act(action: "apply" | "undo") {
    setBusy(true);
    setError("");
    try {
      const r = await apiJSON<DfsRulesStatus>(
        path,
        "POST",
        { action, confirm_name: typed },
        "The device did not take the change",
      );
      setDone(r.message ?? "Done.");
      if (action === "apply") onApplied?.(r.message ?? "Radar rules are on.", deviceName);
      setSt(null);
      setTyped("");
      onChanged?.();
    } catch (e) {
      setError(e instanceof Error ? e.message : "The device did not take the change");
    } finally {
      setBusy(false);
    }
  }

  if (fix === "none") {
    return (
      <div className="dfs-rules-card">
        <small>
          {plain
            ? `${deviceName}: DFS channels are off for ${country}, OpenManage has no reviewed radar rule for it yet.`
            : `${deviceName}: country ${country} has DFS-flagged channels but no radar region in the device's regulatory database, and OpenManage has no reviewed rule for it.`}{" "}
          If you know which rules your country follows, tell us and it can be added.
        </small>
        {issueUrl && (
          <a
            className="ui-btn ui-btn-secondary ui-btn-sm"
            href={issueUrl}
            target="_blank"
            rel="noopener noreferrer"
          >
            Share a solution on GitHub
          </a>
        )}
      </div>
    );
  }

  if (fix !== "available" && !st && !done) return null;

  const ready = st && (st.state === "fix_available" || st.state === "reset");
  const applied = st?.state === "applied";
  return (
    <div className="dfs-rules-card">
      {done && !onApplied && (
        <Callout tone="ok">
          {done} Turn on DFS channels in{" "}
          <a
            href="/wifi?tab=channels"
            onClick={(e) => {
              e.preventDefault();
              navigate("/wifi?tab=channels");
            }}
          >
            Wi-Fi &gt; Channels
          </a>
          , then pick one.
        </Callout>
      )}
      {done && onApplied && <small>{done}</small>}
      {error && <Callout tone="error">{error}</Callout>}
      {!st && !done && (
        <>
          <small>
            {plain
              ? `${deviceName}: DFS channels are off for ${country} because this device has no radar rules for it. OpenManage can add them from the published rule.`
              : `${deviceName}, ${country}: no radar region in the device's regulatory database. A reviewed rule exists, so OpenManage can set it.`}
          </small>
          <Button variant="primary" size="sm" busy={busy} onClick={() => load()}>
            Turn on radar rules…
          </Button>
        </>
      )}
      {st && !ready && !applied && (
        <Callout tone={st.state === "blocked" ? "warn" : "info"}>{st.reason}</Callout>
      )}
      {st && (ready || applied) && (
        <>
          <small>{st.reason}</small>
          {st.note && (
            <small>
              Rule:{" "}
              <a href={st.note.rule_url} target="_blank" rel="noopener noreferrer">
                {st.note.rule}
              </a>
              . Region choice: {st.note.region_source}. {st.note.tpc}. Reviewed {st.note.reviewed}.
              OpenManage does not change your country or power limits. The original file is kept; if
              the device does not report the new rules, or loses power, it puts the original back by
              itself.
            </small>
          )}
          <Field label={`Type the device name (${deviceName}) to confirm`}>
            <TextInput ariaLabel="Device name" value={typed} onChange={setTyped} disabled={busy} />
          </Field>
          {ready && (
            <Button
              variant="primary"
              size="sm"
              busy={busy}
              disabled={typed !== deviceName}
              onClick={() => act("apply")}
            >
              Turn on radar rules
            </Button>
          )}
          {applied && (
            <Button
              variant="secondary"
              size="sm"
              busy={busy}
              disabled={typed !== deviceName}
              onClick={() => act("undo")}
            >
              Undo: restore the original
            </Button>
          )}
        </>
      )}
    </div>
  );
}
