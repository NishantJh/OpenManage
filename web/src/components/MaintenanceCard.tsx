import { useEffect, useState } from "react";
import { Loading, Button, Callout, Checkbox, Field, TextInput } from "./ui";
import { Wrench } from "lucide-react";
import { apiJSON } from "../api";
import { askAdminPassword } from "./AdminPasswordPrompt";
import type { Device } from "../types";

type Op = {
  name: string;
  label: string;
  description: string;
  disruptive: boolean;
  needs_name: boolean;
  erases?: boolean;
};

// Named maintenance actions. The server owns the command list; this only picks a name.
export default function MaintenanceCard({ device }: { device: Device }) {
  const [ops, setOps] = useState<Op[]>([]),
    [open, setOpen] = useState(""),
    [tick, setTick] = useState(false),
    [eraseTick, setEraseTick] = useState(false),
    [physicalTick, setPhysicalTick] = useState(false),
    [backedUp, setBackedUp] = useState(false),
    [typed, setTyped] = useState(""),
    [busy, setBusy] = useState(false),
    [msg, setMsg] = useState(""),
    [error, setError] = useState(""),
    [loadError, setLoadError] = useState("");
  useEffect(() => {
    // Never leave the previous device's action selected (or its typed name) visible while
    // the next device's actions are loading.
    setOps([]);
    setOpen("");
    setTick(false);
    setEraseTick(false);
    setPhysicalTick(false);
    setBackedUp(false);
    setTyped("");
    setMsg("");
    setError("");
    setLoadError("");
    let live = true;
    apiJSON<Op[]>(
      "/api/devices/" + device.id + "/maintenance-ops",
      "GET",
      undefined,
      "Could not load maintenance actions",
    )
      .then((o) => {
        if (live) setOps(Array.isArray(o) ? o : []);
      })
      .catch((e) => {
        if (live)
          setLoadError(e instanceof Error ? e.message : "Could not load maintenance actions");
      });
    return () => {
      live = false;
    };
  }, [device.id]);
  if (!device.has_key) return null;
  if (ops.length === 0)
    return loadError ? (
      <section className="home-card">
        <h3>
          <Wrench size={18} /> Maintenance
        </h3>
        <Callout tone="error">{loadError}</Callout>
      </section>
    ) : null;
  const sel = ops.find((o) => o.name === open);
  function pick(n: string) {
    setOpen(open === n ? "" : n);
    setTick(false);
    setEraseTick(false);
    setPhysicalTick(false);
    setBackedUp(false);
    setTyped("");
    setMsg("");
    setError("");
  }
  async function backUp() {
    setBusy(true);
    setMsg("");
    setError("");
    try {
      await apiJSON(
        "/api/devices/" + device.id + "/backups",
        "POST",
        undefined,
        "Backup failed. Fix this before you erase the device.",
      );
      setBackedUp(true);
      setMsg("Encrypted backup stored. You can restore it after the reset from the Backups tab.");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Backup failed");
    } finally {
      setBusy(false);
    }
  }
  async function run(o: Op) {
    let adminPassword: string | undefined;
    if (o.name === "reboot" || o.erases) {
      const p = await askAdminPassword(
        o.erases
          ? "Resetting " + device.name + " erases it."
          : "Restarting " + device.name + " takes it offline.",
      );
      if (p === null) return;
      adminPassword = p;
    }
    setBusy(true);
    setMsg("");
    setError("");
    try {
      await apiJSON(
        "/api/devices/" + device.id + "/maintenance",
        "POST",
        {
          op: o.name,
          confirm_disruptive: tick,
          confirm_erase: eraseTick,
          confirm_physical: physicalTick,
          confirm_name: typed,
          admin_password: adminPassword,
        },
        "Action failed",
      );
      setMsg(o.label + ": sent.");
      setOpen("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Action failed");
    } finally {
      setBusy(false);
    }
  }
  const ready =
    !!sel &&
    (!sel.disruptive || tick) &&
    (!sel.erases || (eraseTick && physicalTick && backedUp)) &&
    (!sel.needs_name || typed === device.name);
  return (
    <section className="home-card">
      <h3>
        <Wrench size={18} /> Maintenance
      </h3>
      <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
        {ops.map((o) => (
          <button
            key={o.name}
            type="button"
            className={open === o.name ? "primary" : "secondary"}
            disabled={busy}
            onClick={() => pick(o.name)}
          >
            {o.label}
          </button>
        ))}
      </div>
      {sel && (
        <div style={{ marginTop: 12 }}>
          <p>{sel.description}</p>
          {sel.disruptive && (
            <Checkbox
              checked={tick}
              onChange={setTick}
              label="I understand clients will disconnect"
            />
          )}
          {sel.erases && (
            <>
              <Callout tone="warn">
                The device loses its settings, Wi-Fi networks and password, and OpenManage can no
                longer manage it until you add it again. Take an encrypted backup first so you can
                restore it.
              </Callout>
              <Button disabled={busy || backedUp} onClick={() => backUp()}>
                {backedUp ? "Backed up" : "Back up first"}
              </Button>
              <Callout tone="warn">
                A reset device comes back as 192.168.1.1 and starts its own DHCP server. On a home
                network that clashes with your main router. Reset only when you are at the device
                with its LAN cable unplugged.
              </Callout>
              <Checkbox
                checked={physicalTick}
                onChange={setPhysicalTick}
                label="I am at the device and its LAN cable is unplugged"
              />
              <Checkbox
                checked={eraseTick}
                onChange={setEraseTick}
                label="Erase this device and remove it from OpenManage management"
              />
            </>
          )}
          {sel.needs_name && (
            <Field
              label={
                <>
                  Type <b>{device.name}</b> to confirm
                </>
              }
            >
              <TextInput ariaLabel="Device name" value={typed} onChange={setTyped} />
            </Field>
          )}
          <button
            type="button"
            className="primary"
            disabled={busy || !ready}
            onClick={() => void run(sel)}
          >
            {busy ? <Loading label="Working…" /> : sel.label}
          </button>
        </div>
      )}
      {msg && <p>{msg}</p>}
      {error && <p className="health-error">{error}</p>}
    </section>
  );
}
