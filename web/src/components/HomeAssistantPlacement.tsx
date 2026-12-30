import {
  Button,
  Callout,
  Checkbox,
  Disclosure,
  Field,
  Select,
  StatusPill,
  TextInput,
  shortTime,
} from "./ui";
import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { RefreshCw, SlidersHorizontal } from "lucide-react";
import { apiJSON } from "../api";
import type { HAPlacement } from "../types";

const when = (s: string | null) => (s ? shortTime(s) : "never");
const path = "/api/home-assistant/api";

// Administrator-only. Read-only link to the Home Assistant API: areas and devices are read, and
// Home Assistant devices with a room that are on Wi-Fi become fixed anchors for room placement.
// Nothing is written to Home Assistant. The token is write-only: erased from this form after
// saving, and the server only says whether it is set.
export default function HomeAssistantPlacement({ onChanged }: { onChanged: () => void }) {
  const [s, setS] = useState<HAPlacement | null>(null),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(""),
    [notice, setNotice] = useState("");
  const [form, setForm] = useState({
    enabled: false,
    url: "",
    ca_pem: "",
    token: "",
    clear: false,
  });
  function fill(v: HAPlacement) {
    setS(v);
    setForm({
      enabled: !!v.enabled,
      url: v.url ?? "",
      ca_pem: v.ca_pem ?? "",
      token: "",
      clear: false,
    });
  }
  const unchanged =
    !!s &&
    form.enabled === !!s.enabled &&
    form.url === (s.url ?? "") &&
    form.ca_pem === (s.ca_pem ?? "") &&
    !form.token &&
    !form.clear;
  async function run(
    key: string,
    fn: () => Promise<HAPlacement>,
    ok: string,
    fallback: string,
    keepDraft = false,
  ) {
    setBusy(key);
    setError("");
    setNotice("");
    try {
      const v = await fn();
      if (keepDraft) setS(v);
      else fill(v);
      if (ok) setNotice(ok);
      onChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : fallback);
      if (!keepDraft) setForm((f) => ({ ...f, token: "" }));
    } finally {
      setBusy("");
    }
  }
  useEffect(() => {
    void run(
      "load",
      () =>
        apiJSON<HAPlacement>(
          path,
          "GET",
          undefined,
          "Could not load the Home Assistant placement settings",
        ),
      "",
      "Could not load the Home Assistant placement settings",
    );
  }, []);
  function save(e: FormEvent) {
    e.preventDefault();
    const body: Record<string, unknown> = {
      enabled: form.enabled,
      url: form.url.trim(),
      ca_pem: form.ca_pem,
    };
    if (form.clear) body.clear_token = true;
    else if (form.token !== "") body.token = form.token;
    void run(
      "save",
      () => apiJSON<HAPlacement>(path, "PUT", body, "Could not save the settings"),
      "Saved.",
      "Could not save the settings",
    );
  }
  const sync = () =>
    run(
      "sync",
      () => apiJSON<HAPlacement>(path + "/sync", "POST", {}, "Could not read Home Assistant"),
      "",
      "Could not read Home Assistant",
      true,
    );
  const mapArea = (id: string, room: string) =>
    void run(
      "area",
      () =>
        apiJSON<HAPlacement>(
          path + "/areas/" + encodeURIComponent(id),
          "PUT",
          { room_id: room },
          "Could not save the mapping",
        ),
      "",
      "Could not save the mapping",
      true,
    );
  const exclude = (id: string, excluded: boolean) =>
    void run(
      "anchor",
      () =>
        apiJSON<HAPlacement>(
          path + "/anchors/" + id,
          "PUT",
          { excluded },
          "Could not save the change",
        ),
      "",
      "Could not save the change",
      true,
    );
  const set = (k: string) => (v: string) => setForm((f) => ({ ...f, [k]: v }));
  const [guideOpen, setGuideOpen] = useState<boolean | null>(null);
  const areaName = new Map((s?.areas ?? []).map((a) => [a.area_id, a.name]));
  return (
    <form className="table-card settings-form" onSubmit={save}>
      <header className="ui-card-head">
        <span className="ui-tile ui-tile-teal">
          <SlidersHorizontal size={16} aria-hidden="true" />
        </span>
        <div className="ui-card-title">
          <h2>Home Assistant room hints</h2>
          <p>Read-only. Home Assistant devices with a room train the room map.</p>
        </div>
        <div className="ui-card-action">
          <StatusPill
            tone={!s?.url ? "mute" : s.status === "ok" ? "ok" : s.status === "" ? "info" : "bad"}
          >
            {!s?.url
              ? "Not set up"
              : s.enabled
                ? s.status === ""
                  ? "On"
                  : s.status === "ok"
                    ? "Connected"
                    : "Failed"
                : "Off"}
          </StatusPill>
        </div>
      </header>
      <Disclosure
        key={s ? "loaded" : "loading"}
        title="How to connect Home Assistant (3 steps)"
        plain
        open={s ? (guideOpen ?? false) : false}
        onToggle={(open) => {
          if (s) setGuideOpen(open);
        }}
      >
        <ol>
          <li>
            In Home Assistant, click your profile picture, then <b>Security</b>, then{" "}
            <b>Long-lived access tokens</b>, and create a token named <code>OpenManage</code>.
          </li>
          <li>
            Copy it immediately (Home Assistant shows it once). Paste it below with your Home
            Assistant address, then press <b>Save</b>.
          </li>
          <li>
            Press <b>Read areas now</b>, then match each Home Assistant area to a room on your floor
            plan.
          </li>
        </ol>
        <small>
          The token belongs to the user who created it. Use an administrator account so OpenManage
          can list areas and devices. Need help?{" "}
          <a
            href="https://www.home-assistant.io/docs/authentication/"
            target="_blank"
            rel="noopener noreferrer"
          >
            Home Assistant authentication guide
          </a>
          .
        </small>
      </Disclosure>
      <div className="table-meta">
        <span>
          Read-only: OpenManage reads your Home Assistant areas and devices and never writes to it.
          A device on Wi-Fi that has an area (a smart plug, a TV) trains that room by itself, so you
          do not have to walk around. Needs device tracking turned on and rooms on the floor plan.
        </span>
      </div>
      {error && <Callout tone="error">{error}</Callout>}
      {notice && <Callout tone="info">{notice}</Callout>}
      {s && s.status !== "" && (
        <Callout tone={s.status === "ok" ? "ok" : "error"}>
          {s.status === "ok" ? "Last read worked" : "Last read failed"}: {s.message}{" "}
          <small>(last success {when(s.last_sync_at)})</small>
        </Callout>
      )}
      <Checkbox
        checked={form.enabled}
        onChange={(v) => setForm((f) => ({ ...f, enabled: v }))}
        label="Use Home Assistant devices to place Wi-Fi devices in rooms"
      />
      <div className="form-grid">
        <Field label="Home Assistant address">
          <TextInput
            value={form.url}
            onChange={set("url")}
            placeholder="http://192.168.1.11:8123"
            maxLength={300}
          />
        </Field>
        {/^http:/i.test(form.url.trim()) && (
          <small className="field-help">
            Not encrypted: the access token crosses your network in plain text. Use https if Home
            Assistant offers it.
          </small>
        )}
        <Field label={<>Access token{s?.token_set && <span className="muted"> (set)</span>}</>}>
          <TextInput
            type="password"
            autoComplete="new-password"
            value={form.token}
            onChange={set("token")}
            placeholder={s?.token_set ? "leave empty to keep" : "long-lived access token"}
            disabled={form.clear}
          />
        </Field>
      </div>
      {s?.token_set && (
        <Checkbox
          checked={form.clear}
          onChange={(v) => setForm((f) => ({ ...f, clear: v }))}
          label="Remove the saved token"
        />
      )}
      {form.url.trim().startsWith("http://") && (
        <Callout tone="info">
          Without https the token crosses your network in clear text. Use it only on a trusted
          network.
        </Callout>
      )}
      <Disclosure title="Private CA certificate for room hints (optional)" plain>
        <Field label="Home Assistant CA certificate">
          <textarea
            className="ui-input ui-textarea"
            aria-label="Home Assistant CA certificate"
            rows={4}
            value={form.ca_pem}
            onChange={(e) => set("ca_pem")(e.target.value)}
            placeholder="-----BEGIN CERTIFICATE-----"
            spellCheck={false}
          />
        </Field>
        <small>
          For an https address whose certificate comes from your own authority. Certificates are
          always checked.
        </small>
      </Disclosure>
      <div className="row-actions">
        <Button variant="secondary" type="submit" disabled={busy !== "" || unchanged}>
          Save
        </Button>
        <Button
          variant="secondary"
          type="button"
          disabled={busy !== "" || !s?.url || !s?.token_set}
          onClick={sync}
        >
          <RefreshCw size={14} /> Read areas now
        </Button>
      </div>
      <p className="field-help">
        Create the token in Home Assistant under your profile, Security, Long-lived access tokens.
        It must belong to an administrator, because only administrators can list areas and devices.
        Areas and devices are read again about every hour.
      </p>
      {s && (s.areas ?? []).length > 0 && (
        <>
          <h3 className="ha-block-title">Match Home Assistant areas to rooms</h3>
          <p className="ha-block-help">
            Pick the floor plan room for each Home Assistant area. Devices in a matched area that
            OpenManage also sees on Wi-Fi train that room's Wi-Fi signature. Areas left on{" "}
            <b>Not used</b> are ignored.
          </p>
          {(s.rooms ?? []).length === 0 && (
            <p className="ha-block-help">Add rooms to the floor plan first.</p>
          )}
          <ul className="fp-cal-list">
            {(s.areas ?? []).map((a) => (
              <li key={a.area_id}>
                <span>{a.name}</span>
                <small>
                  {a.devices} device{a.devices === 1 ? "" : "s"}
                </small>
                <Select
                  ariaLabel={"Room for " + a.name}
                  disabled={busy !== ""}
                  value={a.room_id ?? ""}
                  onChange={(v) => mapArea(a.area_id, v)}
                  options={[
                    { value: "", label: "Not used" },
                    ...(s.rooms ?? []).map((r) => ({ value: r.id, label: r.name })),
                  ]}
                />
              </li>
            ))}
          </ul>
        </>
      )}
      {s && (s.anchors ?? []).length > 0 && (
        <>
          <h3 className="ha-block-title">Devices used to train rooms</h3>
          <p className="ha-block-help">
            These Home Assistant devices can train a room. Only ones OpenManage also sees on Wi-Fi
            are used. Untick a device that moves around, such as a phone or a laptop.
          </p>
          <ul className="fp-cal-list">
            {(s.anchors ?? []).map((n) => (
              <li key={n.id}>
                <Checkbox
                  disabled={busy !== ""}
                  checked={!n.excluded}
                  onChange={(checked) => exclude(n.id, !checked)}
                  label={n.name}
                />
                <small>
                  {areaName.get(n.area_id) ?? ""}
                  {n.matched ? "" : " · not seen on Wi-Fi"}
                </small>
              </li>
            ))}
          </ul>
        </>
      )}
      {s && (s.zigbee_hints ?? []).length > 0 && (
        <>
          <h3 className="ha-block-title">Zigbee presence hints</h3>
          <p className="ha-block-help">
            Zigbee motion and occupancy sensors give room presence hints on the Map only. They do
            not train Wi-Fi room calibration.
          </p>
          <ul className="fp-cal-list">
            {(s.zigbee_hints ?? []).map((z) => (
              <li key={z.entity_id}>
                <span>{z.device_name}</span>
                <small>
                  {[
                    areaName.get(z.area_id),
                    z.sensor_kind,
                    z.last_changed ? shortTime(z.last_changed) : "",
                  ]
                    .filter(Boolean)
                    .join(" · ")}
                </small>
                <StatusPill tone={z.occupied ? "ok" : "mute"}>
                  {z.occupied ? "Active" : "Clear"}
                </StatusPill>
              </li>
            ))}
          </ul>
        </>
      )}
    </form>
  );
}
