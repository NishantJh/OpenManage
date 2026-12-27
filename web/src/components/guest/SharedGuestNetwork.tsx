import { LongJobProgress } from "../LongJob";
import { useCallback, useEffect, useRef, useState } from "react";
import { Home, Trash2, Wifi } from "lucide-react";
import { apiJSON } from "../../api";
import { radioRestartOutcome } from "../../outcomes";
import type { Device, GuestNetworkRun, Role } from "../../types";
import {
  Button,
  Callout,
  Card,
  Checkbox,
  EmptyState,
  Field,
  TextInput,
  useConfirm,
  Loading,
  StatusPill,
} from "../ui";

// Shared guest network (E5, docs/guest-wi-fi.md). A guest SSID on the home LAN with client
// isolation on. No VLAN, no zone, no new subnet; guests share the home network, and the card
// says so plainly. The SSID's section carries a user fact that makes the QR and pass keys
// treat it as a guest network.
export default function SharedGuestNetwork({
  devices,
  role,
  onChanged,
}: {
  devices: Device[];
  role: Role;
  onChanged?: () => void;
}) {
  const isAdmin = role === "admin";
  const [runs, setRuns] = useState<GuestNetworkRun[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [ssid, setSsid] = useState("Guests");
  const [passphrase, setPassphrase] = useState("");
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [preview, setPreview] = useState<GuestNetworkRun | null>(null);
  const [busy, setBusy] = useState(false);
  const [ack, setAck] = useState(false);
  const [notice, setNotice] = useState<{ tone: "ok" | "error"; text: string } | null>(null);
  const { confirm, dialog } = useConfirm();
  const seeded = useRef(false);

  const loadRuns = useCallback(async () => {
    setRuns(
      await apiJSON<GuestNetworkRun[]>(
        "/api/guest-wifi/shared/runs",
        "GET",
        undefined,
        "Could not load the shared guest network history",
      ),
    );
  }, []);

  useEffect(() => {
    if (!isAdmin) return;
    let live = true;
    setLoading(true);
    void loadRuns()
      .catch(() => {})
      .finally(() => {
        if (live) setLoading(false);
      });
    return () => {
      live = false;
    };
  }, [isAdmin, loadRuns]);

  // The user picks each device: a guest network goes only where it was asked for. With one
  // device there is nothing to choose, so it starts ticked.
  useEffect(() => {
    if (seeded.current) return;
    const ids = devices.filter((d) => d.status !== "unknown").map((d) => d.id);
    if (ids.length) {
      if (ids.length === 1) setSelected(new Set(ids));
      seeded.current = true;
    }
  }, [devices]);

  const inEffect = runs.find(
    (r) => (r.status === "applied" || r.status === "partial") && !r.undone,
  );

  async function doPreview() {
    setBusy(true);
    setError("");
    setNotice(null);
    setPreview(null);
    try {
      const run = await apiJSON<GuestNetworkRun>(
        "/api/guest-wifi/shared",
        "POST",
        { ssid, passphrase, device_ids: [...selected] },
        "Could not plan the shared guest network",
      );
      setPreview(run);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not plan the shared guest network");
    } finally {
      setBusy(false);
    }
  }

  async function doApply() {
    if (!preview) return;
    setBusy(true);
    setError("");
    try {
      const run = await apiJSON<GuestNetworkRun>(
        "/api/guest-wifi/shared/" + preview.id + "/apply",
        "POST",
        { acknowledge_disruption: true },
        "Could not create the shared guest network",
      );
      setPreview(null);
      setAck(false);
      setPassphrase("");
      setRuns((prev) => [run, ...prev.filter((r) => r.id !== run.id)]);
      onChanged?.();
      // The apply response does not carry the undo state; read the run list again so Remove
      // is enabled without a page reload.
      void loadRuns();
      if (run.status === "applied") {
        const on = run.entries.filter((e) => e.status === "applied").map((e) => e.device_name);
        setNotice({
          tone: "ok",
          text: "The guest network " + run.ssid + " is broadcasting on " + on.join(", ") + ".",
        });
      } else {
        setNotice({
          tone: "error",
          text: "The run stopped: " + (run.detail || "not every device could take the network."),
        });
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not create the shared guest network");
    } finally {
      setBusy(false);
    }
  }

  async function doUndo(run: GuestNetworkRun) {
    const names = run.entries
      .filter((e) => e.status === "applied")
      .map((e) => e.device_name)
      .join(", ");
    const ok = await confirm({
      title: "Remove guest network?",
      body:
        "Remove " +
        run.ssid +
        (names ? " from " + names : "") +
        "? Guests on it lose Wi-Fi, and the QR code and pass keys stop working.",
      confirmLabel: "Remove network",
      danger: true,
    });
    if (!ok) return;
    setBusy(true);
    setError("");
    setNotice(null);
    try {
      const done = await apiJSON<GuestNetworkRun>(
        "/api/guest-wifi/shared/" + run.id + "/undo",
        "POST",
        {},
        "Could not remove the shared guest network",
      );
      setRuns((prev) => prev.map((r) => (r.id === done.id ? done : r)));
      onChanged?.();
      void loadRuns();
      setNotice({ tone: "ok", text: "The guest network " + run.ssid + " was removed." });
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not remove the shared guest network");
    } finally {
      setBusy(false);
    }
  }

  if (!isAdmin) return null;
  const canWrite = !inEffect && !loading;
  const chosen = devices.filter((d) => selected.has(d.id));

  return (
    <section className="audit-section">
      {dialog}
      {error ? (
        <Callout tone="error">
          {error.replace(/^[a-z]/, (c) => c.toUpperCase()) + (/[.!?]$/.test(error) ? "" : ".")}
        </Callout>
      ) : notice ? (
        <Callout tone={notice.tone === "error" ? "error" : "ok"}>
          <span>{notice.text}</span>
          <Button variant="secondary" size="sm" onClick={() => setNotice(null)}>
            Dismiss
          </Button>
        </Callout>
      ) : null}
      <LongJobProgress kind="guest_apply" active={busy} />
      <LongJobProgress kind="guest_undo" active={busy} />
      {inEffect ? (
        <Card
          icon={<Wifi size={17} />}
          tone="teal"
          title={"Shared guest network: " + inEffect.ssid + " is on"}
          subtitle={
            (inEffect.summary || "Live") +
            " · Guests share your home network; use VLANs for a separate network."
          }
          action={
            <Button
              variant="danger"
              size="sm"
              disabled={busy || !inEffect.can_undo}
              title={inEffect.undo_blocked_reason}
              onClick={() => doUndo(inEffect)}
              icon={<Trash2 size={14} />}
            >
              Remove
            </Button>
          }
        >
          {inEffect.entries
            .filter((e) => e.status === "applied")
            .map((e) => (
              <div key={e.device_id} className="shared-guest-device">
                <b>{e.device_name}</b>
                <small>
                  {e.radios
                    .map((r) => (r.band === "2g" ? "2.4" : r.band === "5g" ? "5" : "6") + " GHz")
                    .join(" · ")}
                </small>
                {e.off_air?.length ? (
                  <StatusPill tone="warn">Not broadcasting on {e.off_air.join(", ")}</StatusPill>
                ) : null}
              </div>
            ))}
          {inEffect.status === "partial" && inEffect.detail && (
            <small className="muted">Stopped: {inEffect.detail}</small>
          )}
        </Card>
      ) : canWrite ? (
        <Card
          icon={<Home size={17} />}
          tone="blue"
          title="Shared guest network"
          subtitle="Guests share your home network and can reach your devices and the router's page. For a separate guest network, use VLANs."
        >
          <div className="shared-guest-form">
            <Field label="Network name">
              <TextInput
                value={ssid}
                maxLength={32}
                ariaLabel="Guest network name"
                onChange={setSsid}
              />
            </Field>
            <Field label="Passphrase" help="8 to 63 characters. Guests type this to join.">
              <TextInput
                value={passphrase}
                maxLength={63}
                ariaLabel="Guest passphrase"
                onChange={setPassphrase}
              />
            </Field>
          </div>
          <p className="muted">Pick the devices that will broadcast the guest network:</p>
          <div className="shared-guest-devices">
            {devices
              .filter((d) => d.status !== "unknown")
              .map((d) => (
                <div key={d.id} className="shared-guest-device-pick">
                  <Checkbox
                    checked={selected.has(d.id)}
                    onChange={(v) => {
                      setSelected((prev) => {
                        const next = new Set(prev);
                        if (v) next.add(d.id);
                        else next.delete(d.id);
                        return next;
                      });
                    }}
                    label={d.name}
                    help={d.role === "router" ? "Router" : "Access point"}
                  />
                </div>
              ))}
          </div>
          <Button
            variant={preview ? "secondary" : "primary"}
            disabled={busy || !ssid || passphrase.length < 8 || selected.size === 0}
            onClick={() => doPreview()}
          >
            {preview ? "Update plan" : "Plan the network"}
          </Button>
          {preview && (
            <div className="shared-guest-preview">
              <b>
                {preview.summary} · {preview.entries.length} device
                {preview.entries.length === 1 ? "" : "s"} · {preview.ssid}
              </b>
              {preview.entries.map((e) => (
                <div key={e.device_id} className="shared-guest-device">
                  <b>{e.device_name}</b>
                  <small>
                    {e.status === "ready"
                      ? e.radios
                          .map(
                            (r) => (r.band === "2g" ? "2.4" : r.band === "5g" ? "5" : "6") + " GHz",
                          )
                          .join(" · ")
                      : e.reason}
                  </small>
                </div>
              ))}
              {chosen.length > 0 && (
                <div className="shared-guest-ack">
                  <Checkbox
                    label={radioRestartOutcome(chosen.map((d) => d.name)).notice}
                    checked={ack}
                    onChange={setAck}
                  />
                </div>
              )}
              <Button variant="primary" disabled={busy || !ack} onClick={() => doApply()}>
                Create the guest network
              </Button>
              <Button variant="ghost" size="sm" onClick={() => setPreview(null)}>
                Cancel
              </Button>
            </div>
          )}
        </Card>
      ) : loading ? (
        <Card
          icon={<Home size={17} />}
          tone="blue"
          title="Shared guest network"
          subtitle="Guests share your home network and can reach your devices and the router's page. For a separate guest network, use VLANs."
        >
          <p className="muted">
            <Loading label="Loading the shared guest network…" />
          </p>
        </Card>
      ) : (
        <Card
          icon={<Home size={17} />}
          tone="blue"
          title="Shared guest network"
          subtitle="Guests share your home network and can reach your devices and the router's page. For a separate guest network, use VLANs."
        >
          <EmptyState icon={<Home size={22} />} title="The shared guest network was removed." />
        </Card>
      )}
    </section>
  );
}
