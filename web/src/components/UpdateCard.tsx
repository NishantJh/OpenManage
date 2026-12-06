import { useState } from "react";
import { Download } from "lucide-react";
import { apiJSON } from "../api";
import { Button, Callout, Card } from "./ui";

type UpdateInfo = {
  current: string;
  latest: string;
  update_available: boolean;
  kind: "docker" | "windows-installer" | "windows-portable" | "other";
  release_url: string;
  portable_url?: string;
  can_prepare: boolean;
  command?: string;
  checked_at: string;
};

// Manual update check (administrators). Nothing is checked or installed on its own.
export default function UpdateCard() {
  const [info, setInfo] = useState<UpdateInfo | null>(null);
  const [busy, setBusy] = useState(false);
  const [ready, setReady] = useState("");
  const [error, setError] = useState("");

  async function check() {
    setBusy(true);
    setError("");
    setReady("");
    try {
      setInfo(
        await apiJSON<UpdateInfo>(
          "/api/update?refresh=1",
          "GET",
          undefined,
          "Could not check for updates",
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not check for updates");
    } finally {
      setBusy(false);
    }
  }

  async function prepare() {
    setBusy(true);
    setError("");
    try {
      const r = await apiJSON<{ version: string; sha256: string }>(
        "/api/update/prepare",
        "POST",
        {},
        "Could not download the update",
      );
      setReady(r.sha256);
      window.location.assign("/api/update/installer");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not download the update");
    } finally {
      setBusy(false);
    }
  }

  const current = info?.current && info.current !== "dev" ? info.current : null;
  return (
    <Card
      title="Updates"
      subtitle="OpenManage never checks or updates on its own. Your data is kept on every update."
    >
      <div className="ui-stack">
        <Button
          variant="secondary"
          icon={<Download size={15} aria-hidden="true" />}
          busy={busy}
          onClick={check}
        >
          Check for updates
        </Button>
        {info && (
          <p>
            Installed: <b>{current ?? "development build"}</b>.
            {info.latest ? (
              <>
                {" "}
                Latest release: <b>{info.latest}</b>.
              </>
            ) : null}{" "}
            {info.update_available
              ? "A newer version is available."
              : current
                ? "You are up to date."
                : "Version checks need a release build."}
          </p>
        )}
        {info?.update_available && info.kind === "windows-installer" && (
          <>
            <p className="field-help">
              Downloads the installer from GitHub, checks it against the release checksum, then
              hands it to your browser. Run it and approve the Windows prompt; it replaces the old
              version and restarts OpenManage. The installer is not signed yet, so Windows may say
              the publisher is unknown.
            </p>
            {info.can_prepare ? (
              <Button variant="primary" busy={busy} onClick={prepare}>
                Download and verify {info.latest}
              </Button>
            ) : (
              <a href={info.release_url} target="_blank" rel="noreferrer">
                Open the release page
              </a>
            )}
            {ready && (
              <p className="field-help">Checksum verified (SHA-256 {ready.slice(0, 12)}…).</p>
            )}
          </>
        )}
        {info?.update_available && info.kind === "windows-portable" && (
          <p className="field-help">
            Close OpenManage, download{" "}
            <a href={info.portable_url || info.release_url} target="_blank" rel="noreferrer">
              the portable zip
            </a>
            , and unzip it over the old folder. The data folder is kept.
          </p>
        )}
        {info?.update_available && info.kind === "docker" && (
          <>
            <p className="field-help">Run this on the machine that hosts OpenManage:</p>
            <code>{info.command}</code>
          </>
        )}
        {info?.update_available && info.kind === "other" && (
          <a href={info.release_url} target="_blank" rel="noreferrer">
            Open the release page
          </a>
        )}
        {error && <Callout tone="warn">{error}</Callout>}
      </div>
    </Card>
  );
}
