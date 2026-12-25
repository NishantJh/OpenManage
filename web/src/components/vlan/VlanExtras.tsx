import { useEffect, useRef, useState } from "react";
import { Network, Play, Undo2, Wifi } from "lucide-react";
import { apiJSON } from "../../api";
import { startPoll } from "../../useApi";
import { notAvailableReason, useFeatureGates } from "../../featureGates";
import type { Device, Vlan2Run } from "../../types";
import {
  Button,
  Callout,
  Card,
  Checkbox,
  Select,
  SecretOnceCard,
  Skeleton,
  TextInput,
  Loading,
} from "../ui";
import ConfigDiff from "../ConfigDiff";

type RouterRun = {
  id: number;
  name: string;
  vlan_id: number;
  preset: string;
  router_name?: string;
};

const done = ["applied", "failed", "rolled_back", "undone", "expired"];

// Shared preview, apply and undo flow for the two VLAN phase 2 cards (V9 mDNS, V10 AP guest).
function useVlan2Run(kind: Vlan2Run["kind"]) {
  const [run, setRun] = useState<Vlan2Run | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const stop = useRef<(() => void) | null>(null);
  useEffect(() => () => stop.current?.(), []);

  // Come back to an applied (or running) change after a reload or a visit elsewhere, so
  // its Undo stays reachable. Only the newest unfinished or applied run of this kind.
  useEffect(() => {
    let live = true;
    void (async () => {
      try {
        const list = await apiJSON<Vlan2Run[]>(
          "/api/network/vlan2/runs",
          "GET",
          undefined,
          "Could not load runs",
        );
        if (!live) return;
        const row = (list ?? []).find(
          (x) => x.kind === kind && ["applied", "applying", "undoing"].includes(x.status),
        );
        if (!row) return;
        setRun(
          (prev) => prev ?? { ...row, changes: row.changes ?? [], findings: row.findings ?? [] },
        );
        if (row.status === "applying" || row.status === "undoing") {
          stop.current = startPoll(() => void check(row.id), 2000);
        }
      } catch {
        /* the card still works without it */
      }
    })();
    return () => {
      live = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [kind]);

  async function check(id: number) {
    try {
      const list = await apiJSON<Vlan2Run[]>(
        "/api/network/vlan2/runs",
        "GET",
        undefined,
        "Could not load runs",
      );
      const row = list.find((x) => x.id === id);
      if (!row) return;
      setRun((prev) => ({
        ...row,
        changes: row.changes ?? [],
        findings: row.findings ?? [],
        passphrase: prev?.passphrase,
      }));
      if (done.includes(row.status)) {
        stop.current?.();
        stop.current = null;
        setNotice(
          row.status === "applied"
            ? "Applied, read back and confirmed."
            : row.status === "undone"
              ? "Undone: the previous setup was restored."
              : "Finished: " + (row.detail || row.status),
        );
      }
    } catch {
      /* retry on the next tick */
    }
  }

  async function call(path: string, body: unknown, fallback: string, begin: boolean) {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const r = await apiJSON<Vlan2Run>(path, "POST", body, fallback);
      setRun((prev) => ({ ...r, passphrase: r.passphrase ?? prev?.passphrase }));
      if (begin) {
        stop.current = startPoll(() => void check(r.id), 2000);
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : fallback);
    } finally {
      setBusy(false);
    }
  }

  return {
    kind,
    run,
    busy,
    error,
    notice,
    reset: () => {
      setRun(null);
      setNotice("");
      setError("");
    },
    preview: (path: string, body: unknown) =>
      call(path, body, "Could not preview the change", false),
    apply: (body?: unknown) =>
      run &&
      call(
        `/api/network/vlan2/runs/${run.id}/apply`,
        body ?? {},
        "Could not start the apply",
        true,
      ),
    undo: (body?: unknown) =>
      run &&
      call(`/api/network/vlan2/runs/${run.id}/undo`, body ?? {}, "Could not start the undo", true),
  };
}

function RunActions({
  flow,
  ack,
  ackLabel,
  setAck,
  body,
}: {
  flow: ReturnType<typeof useVlan2Run>;
  ack: boolean;
  ackLabel: string;
  setAck: (v: boolean) => void;
  body?: unknown;
}) {
  const { run } = flow;
  const [confirmUndo, setConfirmUndo] = useState(false);
  if (!run) return null;
  const working = run.status === "applying" || run.status === "undoing";
  return (
    <div className="ui-stack">
      {run.findings.length > 0 && (
        <ul className="muted">
          {run.findings.map((f, i) => (
            <li key={i}>{f.text}</li>
          ))}
        </ul>
      )}
      {run.changes.length > 0 && <ConfigDiff changes={run.changes} />}
      {run.status === "previewed" && (
        <>
          <Checkbox label={ackLabel} checked={ack} onChange={setAck} />
          <div className="ui-controls-row">
            <Button
              icon={<Play size={15} />}
              disabled={!ack}
              busy={flow.busy}
              onClick={() => flow.apply(body)}
            >
              Apply with 60 s rollback
            </Button>
            <Button variant="secondary" onClick={flow.reset}>
              Cancel
            </Button>
          </div>
        </>
      )}
      {working && (
        <Callout tone="info">
          {run.status === "applying" ? <Loading label="Applying…" /> : <Loading label="Undoing…" />}
        </Callout>
      )}
      {run.status === "applied" && (
        <div className="ui-controls-row">
          <Checkbox
            label="I understand Undo restores the earlier setup and reloads the device's Wi-Fi or avahi, so clients may reconnect."
            checked={confirmUndo}
            onChange={setConfirmUndo}
          />
          <Button
            variant="secondary"
            icon={<Undo2 size={15} />}
            disabled={!confirmUndo}
            busy={flow.busy}
            onClick={() => flow.undo(body)}
          >
            Undo
          </Button>
        </div>
      )}
      {done.includes(run.status) && run.status !== "applied" && (
        <Button variant="secondary" onClick={flow.reset}>
          Start again
        </Button>
      )}
      {flow.notice && <Callout tone="info">{flow.notice}</Callout>}
      {flow.error && <Callout tone="error">{flow.error}</Callout>}
    </div>
  );
}

function NotAvailable({ what }: { what: string }) {
  return (
    <Callout tone="info" title="Not available yet">
      {notAvailableReason(what)}
    </Callout>
  );
}

function MDNSCard({ unlocked, routerRuns }: { unlocked: boolean; routerRuns: RouterRun[] }) {
  const flow = useVlan2Run("mdns");
  const [source, setSource] = useState("");
  const [ack, setAck] = useState(false);
  const eligible = routerRuns.filter((r) => r.preset !== "guest" && r.preset !== "isolated");
  const [installName, setInstallName] = useState("");
  const [installing, setInstalling] = useState(false);
  const [installMsg, setInstallMsg] = useState("");
  const chosen = eligible.find((r) => String(r.id) === source);
  const needsAvahi = flow.error.includes("avahi is not installed");
  async function installAvahi() {
    setInstalling(true);
    setInstallMsg("");
    try {
      await apiJSON(
        "/api/network/vlan2/mdns/install-avahi",
        "POST",
        { router_run_id: Number(source), confirm_name: installName.trim() },
        "Could not install avahi",
      );
      setInstallMsg("Avahi installed. Preview the mDNS reflector again.");
      setInstallName("");
      flow.reset();
    } catch (e) {
      setInstallMsg(e instanceof Error ? e.message : "Could not install avahi");
    } finally {
      setInstalling(false);
    }
  }
  return (
    <Card
      icon={<Network size={18} />}
      title="mDNS reflector (Avahi)"
      tone="green"
      subtitle="Lets phones find printers, Chromecasts and AirPlay across the main network and one VLAN. Off unless you turn it on here."
    >
      {!unlocked ? (
        <NotAvailable what="The mDNS reflector" />
      ) : (
        <div className="ui-stack">
          <p className="muted">
            Needs <code>avahi-nodbus-daemon</code> (recommended, no D-Bus needed) or{" "}
            <code>avahi-daemon</code> on the router. If it is missing, an Install button appears
            after you press Preview. Only the main network and the chosen VLAN are bridged. Not
            offered for guest or isolated networks.
          </p>
          {!flow.run && (
            <>
              {eligible.length === 0 ? (
                <Callout tone="info">
                  Apply a router VLAN first (not guest) to offer mDNS on it.
                </Callout>
              ) : (
                <Select
                  label="Applied router VLAN"
                  value={source}
                  onChange={setSource}
                  options={[
                    { value: "", label: "Choose an applied router run" },
                    ...eligible.map((r) => ({
                      value: String(r.id),
                      label: "#" + r.id + " · " + r.name + " · VLAN " + r.vlan_id,
                    })),
                  ]}
                />
              )}
              <Button
                variant="secondary"
                icon={<Play size={15} />}
                disabled={!source}
                busy={flow.busy}
                onClick={() =>
                  flow.preview("/api/network/vlan2/mdns/preview", {
                    router_run_id: Number(source),
                  })
                }
              >
                Preview mDNS reflector
              </Button>
              {flow.error && <Callout tone="error">{flow.error}</Callout>}
              {needsAvahi && chosen && (
                <div className="ui-stack">
                  <p className="muted">
                    Install <code>avahi-nodbus-daemon</code> from the router's own package feed (it
                    needs internet on the router). Type the device name to confirm:{" "}
                    <strong>{chosen.router_name ?? "the router"}</strong>.
                  </p>
                  <TextInput label="Device name" value={installName} onChange={setInstallName} />
                  <Button
                    variant="secondary"
                    disabled={!installName.trim()}
                    busy={installing}
                    onClick={() => installAvahi()}
                  >
                    Install avahi
                  </Button>
                </div>
              )}
              {installMsg && <Callout tone="info">{installMsg}</Callout>}
            </>
          )}
          <RunActions
            flow={flow}
            ack={ack}
            setAck={setAck}
            ackLabel="I understand this edits avahi-daemon.conf and restarts avahi on the router. It rolls back on its own after 60 s if the router stops answering."
          />
        </div>
      )}
    </Card>
  );
}

function APGuestCard({ unlocked, apDevices }: { unlocked: boolean; apDevices: Device[] }) {
  const flow = useVlan2Run("ap_guest");
  const [ap, setAP] = useState("");
  const [name, setName] = useState("guest");
  const [ssid, setSSID] = useState("");
  const [pass, setPass] = useState("");
  const [ack, setAck] = useState(false);
  const [reconnect, setReconnect] = useState(false);
  const [pwSaved, setPwSaved] = useState(false);
  return (
    <Card
      icon={<Wifi size={18} />}
      title="Guest zone on a Wi-Fi-linked access point"
      tone="green"
      subtitle="For an access point connected by Wi-Fi (no cable). Guests get their own network on that AP only. Guests behind it get a second NAT and no fast roaming."
    >
      {!unlocked ? (
        <NotAvailable what="The guest zone on a Wi-Fi-linked access point" />
      ) : (
        <div className="ui-stack">
          <p className="muted">
            Only for an access point on a wireless backhaul. For a cabled access point, use the
            guest VLAN above instead. Guests cannot reach the home network.
          </p>
          {!flow.run && (
            <>
              <div className="ui-controls-row">
                <Select
                  label="Access point"
                  value={ap}
                  onChange={setAP}
                  options={[
                    { value: "", label: "Choose an access point" },
                    ...apDevices.map((d) => ({ value: d.id, label: d.name })),
                  ]}
                />
                <TextInput label="Network name" value={name} onChange={setName} />
                <TextInput label="Wi-Fi name (SSID)" value={ssid} onChange={setSSID} />
                <TextInput
                  label="Password (blank makes one)"
                  value={pass}
                  onChange={setPass}
                  type="password"
                />
              </div>
              <Checkbox
                label="Wi-Fi radios on this access point reload and clients may reconnect"
                checked={reconnect}
                onChange={setReconnect}
              />
              <Button
                variant="secondary"
                icon={<Play size={15} />}
                disabled={!ap || !ssid.trim() || !reconnect}
                busy={flow.busy}
                onClick={() =>
                  flow.preview("/api/network/vlan2/ap-guest/preview", {
                    ap_device_id: ap,
                    name: name.trim(),
                    ssid: ssid.trim(),
                    passphrase: pass || undefined,
                    acknowledge_reconnect: reconnect,
                  })
                }
              >
                Preview guest zone
              </Button>
              {flow.error && <Callout tone="error">{flow.error}</Callout>}
            </>
          )}
          {flow.run?.passphrase && (
            <SecretOnceCard value={flow.run.passphrase} saved={pwSaved} onSaved={setPwSaved} />
          )}
          <RunActions
            flow={flow}
            ack={ack}
            setAck={setAck}
            body={{ acknowledge_reconnect: true }}
            ackLabel="I understand the Wi-Fi radios reload and clients may reconnect. It rolls back on its own after 60 s if the access point stops answering."
          />
        </div>
      )}
    </Card>
  );
}

// Network > VLANs extras: opt-in mDNS reflector (V9) and AP-local guest zone (V10).
export default function VlanExtras({
  routerRuns,
  apDevices,
}: {
  routerRuns: RouterRun[];
  apDevices: Device[];
}) {
  const gates = useFeatureGates();
  const unlocked = gates?.vlan2 ?? false;
  if (!gates)
    return (
      <Card icon={<Network size={18} />} title="Extra VLAN tools" tone="green">
        <Skeleton rows={2} />
      </Card>
    );
  return (
    <>
      <MDNSCard unlocked={unlocked} routerRuns={routerRuns} />
      <APGuestCard unlocked={unlocked} apDevices={apDevices} />
    </>
  );
}
