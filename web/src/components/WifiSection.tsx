import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import {
  Info,
  Plus,
  KeyRound,
  UserX,
  UserCheck,
  RotateCw,
  Trash2,
  Copy,
  Download,
} from "lucide-react";
import { apiFetch, apiJSON } from "../api";
import type { Device, NetworkUser, RadiusStatus } from "../types";
import PasswordModal from "./PasswordModal";
import RadiusSetupSteps, { wideModal } from "./RadiusSetupSteps";
import {
  Button,
  DataTable,
  Callout,
  Field,
  RefreshButton,
  Select,
  TextInput,
  shortDate,
  shortTime,
  useAutoClear,
  useConfirm,
  useDialog,
  Loading,
} from "./ui";

// Administrator-only. Wi-Fi users are checked by the built-in RADIUS listener and
// cannot sign in to OpenManage. AP secrets are shown once, when created or rotated.
export default function WifiSection({
  devices,
  onChanged,
}: {
  devices: Device[];
  onChanged: () => void;
}) {
  const [users, setUsers] = useState<NetworkUser[]>([]),
    [status, setStatus] = useState<RadiusStatus | null>(null),
    [loading, setLoading] = useState(true),
    [message, setMessage] = useState<{ text: string; tone: "notice" | "error" } | null>(null),
    [busyId, setBusyId] = useState("");
  const [showAdd, setShowAdd] = useState(false),
    [form, setForm] = useState({ username: "", password: "" }),
    [saving, setSaving] = useState(false),
    [resetTarget, setResetTarget] = useState<NetworkUser | null>(null),
    [shownSecret, setShownSecret] = useState<{
      device: string;
      address: string;
      secret: string;
    } | null>(null),
    [copied, setCopied] = useState(false),
    [profileSSID, setProfileSSID] = useState(""),
    [profileUser, setProfileUser] = useState(""),
    [adv, setAdv] = useState<boolean | null>(null);
  useAutoClear(message?.tone === "notice", () => setMessage(null));
  const { confirm, dialog } = useConfirm();
  const addDialogRef = useDialog<HTMLFormElement>(() => setShowAdd(false), showAdd);
  const secretDialogRef = useDialog<HTMLDivElement>(() => {
    setShownSecret(null);
    setCopied(false);
  }, Boolean(shownSecret));
  async function load() {
    setLoading(true);
    try {
      const [u, s] = await Promise.all([apiFetch("/api/network-users"), apiFetch("/api/radius")]);
      if (!u.ok || !s.ok) throw Error();
      setUsers(await u.json());
      setStatus(await s.json());
    } catch {
      setMessage({ tone: "error", text: "Could not load Wi-Fi sign-in settings." });
    } finally {
      setLoading(false);
    }
  }
  useEffect(() => {
    void load();
  }, []);
  function fail(e: unknown, fallback: string) {
    setMessage({ tone: "error", text: e instanceof Error ? e.message : fallback });
  }
  async function toggle(u: NetworkUser) {
    setBusyId(u.id);
    setMessage(null);
    try {
      const data = await apiJSON<NetworkUser>(
        "/api/network-users/" + u.id,
        "PATCH",
        { disabled: !u.disabled },
        "Could not update " + u.username,
      );
      setUsers((prev) => prev.map((x) => (x.id === u.id ? data : x)));
      setMessage({
        tone: "notice",
        text: u.username + (u.disabled ? " can join Wi-Fi again." : " can no longer join Wi-Fi."),
      });
      onChanged();
    } catch (e) {
      fail(e, "Could not update " + u.username);
    } finally {
      setBusyId("");
    }
  }
  async function add(e: FormEvent) {
    e.preventDefault();
    setSaving(true);
    setMessage(null);
    try {
      const data = await apiJSON<NetworkUser>(
        "/api/network-users",
        "POST",
        form,
        "Could not add Wi-Fi user",
      );
      setUsers((prev) => [...prev, data].sort((a, b) => a.username.localeCompare(b.username)));
      setShowAdd(false);
      setForm({ username: "", password: "" });
      setMessage({ tone: "notice", text: "Wi-Fi user " + data.username + " added." });
      onChanged();
    } catch (e) {
      fail(e, "Could not add Wi-Fi user");
    } finally {
      setSaving(false);
      setForm((prev) => ({ ...prev, password: "" }));
    }
  }
  async function rotate(d: Device, existing: boolean) {
    if (
      existing &&
      !(await confirm({
        title: "Replace RADIUS secret?",
        body:
          "Replace the RADIUS secret for " +
          d.name +
          "? The AP stops authenticating Wi-Fi users until you enter the new secret on it.",
        confirmLabel: "Replace secret",
        danger: true,
      }))
    )
      return;
    setBusyId(d.id);
    setMessage(null);
    setCopied(false);
    try {
      const data = await apiJSON<{ secret: string }>(
        "/api/devices/" + d.id + "/radius-secret",
        "POST",
        undefined,
        "Could not create the RADIUS secret",
      );
      setShownSecret({ device: d.name, address: d.address, secret: data.secret });
      void load();
      onChanged();
    } catch (e) {
      fail(e, "Could not create the RADIUS secret");
    } finally {
      setBusyId("");
    }
  }
  async function remove(d: Device) {
    if (
      !(await confirm({
        title: "Remove RADIUS secret?",
        body:
          "Remove the RADIUS secret for " + d.name + "? OpenManage will stop answering this AP.",
        confirmLabel: "Remove secret",
        danger: true,
      }))
    )
      return;
    setBusyId(d.id);
    setMessage(null);
    try {
      await apiJSON(
        "/api/devices/" + d.id + "/radius-secret",
        "DELETE",
        undefined,
        "Could not remove the RADIUS secret",
      );
      setMessage({ tone: "notice", text: "RADIUS secret removed for " + d.name + "." });
      void load();
      onChanged();
    } catch (e) {
      fail(e, "Could not remove the RADIUS secret");
    } finally {
      setBusyId("");
    }
  }
  async function copy() {
    if (!shownSecret) return;
    try {
      await navigator.clipboard.writeText(shownSecret.secret);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  }
  // A picked user who has since been disabled falls back to "Ask on the device".
  const pickedUser = users.some((u) => u.username === profileUser && !u.disabled)
    ? profileUser
    : "";
  const clients = new Map((status?.clients ?? []).map((c) => [c.device_id, c]));
  const withSecret = devices.flatMap((d) => {
    const c = clients.get(d.id);
    return c ? [{ d, c }] : [];
  });
  const withoutSecret = devices.filter((d) => !clients.has(d.id));
  return (
    <div className="audit-section">
      <details
        className="advanced-block"
        open={adv ?? true}
        onToggle={(e) => setAdv(e.currentTarget.open)}
      >
        <summary>
          <h2>Advanced: Wi-Fi sign-in (RADIUS)</h2>
          <span className="adv-tag">ADVANCED</span>
          <span className="adv-line">
            Optional per-person Wi-Fi logins instead of one shared password; off by default.
          </span>
        </summary>
        <div className="advanced-body">
          <Callout tone="info" icon={<Info size={16} />}>
            <div>
              <b>What is RADIUS for?</b>
              <p>
                Normally everyone joins Wi-Fi with one shared password. RADIUS lets each person or
                device join with their own username and password instead, so you can switch one
                person off without changing the password for everyone else. It is off unless you
                turn it on in the server settings.
              </p>
              <p>
                Your existing Wi-Fi names and passwords are not changed by anything on this page,
                and nobody is disconnected unless you set RADIUS up on an access point yourself.
              </p>
            </div>
          </Callout>
          <div className="section-head">
            <div>
              <p>
                Wi-Fi users and the access points allowed to check them. Wi-Fi users cannot sign in
                to OpenManage.
              </p>
            </div>
            <div className="tools">
              <RefreshButton readDevices onRefresh={() => load()} disabled={loading} />
              <Button
                variant="primary"
                onClick={() => {
                  setMessage(null);
                  setShowAdd(true);
                }}
                icon={<Plus size={15} />}
              >
                Add Wi-Fi user
              </Button>
            </div>
          </div>
          {status && (
            <Callout tone="info">
              {status.enabled ? (
                <>
                  RADIUS is listening on UDP <b>{status.listen_addr}</b>.{" "}
                  {status.dropped_packets > 0 && (
                    <>Ignored packets since start: {status.dropped_packets}.</>
                  )}
                </>
              ) : (
                <>
                  Wi-Fi sign-in is turned off in the server settings, so nothing here affects your
                  Wi-Fi.
                </>
              )}
            </Callout>
          )}
          {status?.certificate && (
            <div className="table-card cert-card">
              <div className="table-meta">
                <span>● &nbsp; Server certificate</span>
                <a className="secondary" href="/api/radius/ca.pem" download>
                  <Download size={15} /> Download CA certificate
                </a>
              </div>
              <dl>
                <dt>Server name</dt>
                <dd>
                  <code>{status.certificate.server_name}</code>
                </dd>
                <dt>CA fingerprint (SHA-256)</dt>
                <dd>
                  <code>{status.certificate.ca_fingerprint_sha256}</code>
                </dd>
                <dt>Server certificate valid until</dt>
                <dd>{shortDate(status.certificate.server_not_after)}</dd>
              </dl>
              <p>
                When a phone or laptop asks whether to trust the server, check that this fingerprint
                and name match. Trusting an unchecked certificate lets a fake access point collect
                Wi-Fi passwords.
              </p>
              <div className="profile-row">
                <Field label="iPhone, iPad and Mac: Wi-Fi network name">
                  <TextInput
                    ariaLabel="Wi-Fi network name for the Apple profile"
                    maxLength={32}
                    value={profileSSID}
                    onChange={setProfileSSID}
                    placeholder="e.g. Home-Secure"
                  />
                </Field>
                <Field label="Wi-Fi user">
                  <Select
                    ariaLabel="Wi-Fi user for the Apple profile"
                    value={pickedUser}
                    onChange={setProfileUser}
                    options={[
                      { value: "", label: "Ask on the device" },
                      ...users
                        .filter((u) => !u.disabled)
                        .map((u) => ({ value: u.username, label: u.username })),
                    ]}
                  />
                </Field>
                <a
                  className={"secondary" + (profileSSID.trim() ? "" : " disabled")}
                  aria-disabled={!profileSSID.trim()}
                  href={
                    profileSSID.trim()
                      ? "/api/radius/apple-profile?ssid=" +
                        encodeURIComponent(profileSSID.trim()) +
                        (pickedUser ? "&username=" + encodeURIComponent(pickedUser) : "")
                      : undefined
                  }
                  download
                >
                  <Download size={15} /> Download setup profile
                </a>
              </div>
              <p>
                The profile trusts only this server and uses EAP-TTLS with PAP. It never contains a
                password: the device asks for the Wi-Fi user's password when joining, and for the
                username too unless you pick one here. The username is the Wi-Fi user, not the
                network name.
              </p>
            </div>
          )}
          {message && (
            <Callout tone={message.tone === "error" ? "error" : "ok"}>
              {message.text}
              <Button size="sm" variant="ghost" onClick={() => setMessage(null)}>
                Dismiss
              </Button>
            </Callout>
          )}
          <div className="table-card">
            <div className="table-meta">
              <span>
                ● &nbsp; Wi-Fi users &nbsp; <b>{users.length}</b>
              </span>
              <span>Disabled users are kept for the audit trail</span>
            </div>
            <DataTable<NetworkUser>
              ariaLabel="Wi-Fi users"
              rowKey={(u) => u.id}
              rows={users}
              empty={loading ? <Loading label="Loading Wi-Fi users…" /> : "No Wi-Fi users yet."}
              columns={[
                { key: "user", label: "Wi-Fi user", render: (u) => <b>{u.username}</b> },
                {
                  key: "status",
                  label: "Status",
                  render: (u) => (
                    <span className={"status " + (u.disabled ? "offline" : "online")}>
                      <i />
                      {u.disabled ? "DISABLED" : "ACTIVE"}
                    </span>
                  ),
                },
                {
                  key: "created",
                  label: "Created",
                  className: "last-seen",
                  render: (u) => shortTime(u.created_at),
                },
                {
                  key: "actions",
                  label: "",
                  render: (u) => (
                    <div className="row-actions">
                      <Button
                        variant="secondary"
                        className="row-action"
                        title="Reset Wi-Fi password"
                        ariaLabel={"Reset Wi-Fi password for " + u.username}
                        onClick={() => {
                          setMessage(null);
                          setResetTarget(u);
                        }}
                      >
                        <KeyRound size={15} />
                      </Button>
                      <Button
                        variant="secondary"
                        className="row-action"
                        title={u.disabled ? "Re-enable" : "Disable"}
                        ariaLabel={
                          (u.disabled ? "Enable Wi-Fi user " : "Disable Wi-Fi user ") + u.username
                        }
                        disabled={busyId === u.id}
                        onClick={() => toggle(u)}
                      >
                        {u.disabled ? <UserCheck size={15} /> : <UserX size={15} />}
                      </Button>
                    </div>
                  ),
                },
              ]}
            />
          </div>
          <div className="table-card">
            <div className="table-meta">
              <span>
                ● &nbsp; Access points with a secret &nbsp; <b>{withSecret.length}</b>
              </span>
              <span>Requests are accepted only from the device's address</span>
            </div>
            <DataTable<(typeof withSecret)[number]>
              ariaLabel="Devices with a RADIUS secret"
              rowKey={(r) => r.d.id}
              rows={withSecret}
              empty="No device has a RADIUS secret yet."
              columns={[
                { key: "device", label: "Device", render: ({ d }) => <b>{d.name}</b> },
                {
                  key: "address",
                  label: "Address",
                  className: "last-seen",
                  render: ({ d }) => d.address,
                },
                {
                  key: "secret",
                  label: "Secret",
                  className: "last-seen",
                  render: ({ c }) => "Set " + shortTime(c.rotated_at),
                },
                {
                  key: "actions",
                  label: "",
                  render: ({ d }) => (
                    <div className="row-actions">
                      <Button
                        variant="secondary"
                        className="row-action"
                        title="Rotate secret"
                        ariaLabel={"Rotate RADIUS secret for " + d.name}
                        disabled={busyId === d.id}
                        onClick={() => rotate(d, true)}
                      >
                        <RotateCw size={15} />
                      </Button>
                      <Button
                        variant="secondary"
                        className="row-action"
                        title="Remove secret"
                        ariaLabel={"Remove RADIUS secret for " + d.name}
                        disabled={busyId === d.id}
                        onClick={() => remove(d)}
                      >
                        <Trash2 size={15} />
                      </Button>
                    </div>
                  ),
                },
              ]}
            />
          </div>
          {status?.enabled && withoutSecret.length > 0 && (
            <details className="table-card">
              <summary className="table-meta">
                <span>
                  ● &nbsp; Devices without a secret &nbsp; <b>{withoutSecret.length}</b>
                </span>
                <span>Only needed for devices that check Wi-Fi users here</span>
              </summary>
              <DataTable<(typeof withoutSecret)[number]>
                ariaLabel="Devices without a RADIUS secret"
                rowKey={(d) => d.id}
                rows={withoutSecret}
                columns={[
                  { key: "device", label: "Device", render: (d) => <b>{d.name}</b> },
                  {
                    key: "address",
                    label: "Address",
                    className: "last-seen",
                    render: (d) => d.address,
                  },
                  {
                    key: "actions",
                    label: "",
                    render: (d) => (
                      <div className="row-actions">
                        {d.enrollable ? (
                          <Button
                            variant="secondary"
                            className="row-action"
                            title="Create secret"
                            ariaLabel={"Create RADIUS secret for " + d.name}
                            disabled={busyId === d.id}
                            onClick={() => rotate(d, false)}
                          >
                            <Plus size={15} />
                          </Button>
                        ) : (
                          <span className="last-seen">Needs a private IP address</span>
                        )}
                      </div>
                    ),
                  },
                ]}
              />
            </details>
          )}
        </div>
      </details>
      {showAdd && (
        <div
          className="overlay"
          onMouseDown={(e) => {
            if (e.target === e.currentTarget) setShowAdd(false);
          }}
        >
          <form
            ref={addDialogRef}
            className="modal"
            role="dialog"
            aria-modal="true"
            aria-label="Add a Wi-Fi user"
            tabIndex={-1}
            onSubmit={add}
          >
            <div className="modal-head">
              <div>
                <div className="eyebrow">WI-FI</div>
                <h2>Add a Wi-Fi user</h2>
                <p>This account joins Wi-Fi only; it cannot sign in to OpenManage.</p>
              </div>
              <Button
                variant="secondary"
                type="button"
                className="close"
                ariaLabel="Close"
                onClick={() => setShowAdd(false)}
              >
                ×
              </Button>
            </div>
            <Field label="Username" help="Letters, digits, dots, dashes and underscores.">
              <TextInput
                required
                pattern="[A-Za-z0-9][A-Za-z0-9._\-]*"
                autoFocus
                maxLength={64}
                value={form.username}
                onChange={(v) => setForm({ ...form, username: v })}
                placeholder="e.g. alex-phone"
              />
            </Field>
            <Field label="Wi-Fi password" help="12 to 72 characters.">
              <TextInput
                type="password"
                autoComplete="new-password"
                required
                minLength={12}
                maxLength={72}
                value={form.password}
                onChange={(v) => setForm({ ...form, password: v })}
              />
            </Field>
            <div className="modal-actions">
              <Button variant="secondary" onClick={() => setShowAdd(false)}>
                Cancel
              </Button>
              <Button busy={saving} variant="primary" type="submit" disabled={saving}>
                {saving ? (
                  "Saving…"
                ) : (
                  <>
                    <Plus size={15} /> Add Wi-Fi user
                  </>
                )}
              </Button>
            </div>
          </form>
        </div>
      )}
      {resetTarget && (
        <PasswordModal
          target={resetTarget}
          network
          onClose={() => setResetTarget(null)}
          onDone={(text) => {
            setResetTarget(null);
            setMessage({ tone: "notice", text });
            onChanged();
          }}
        />
      )}
      {shownSecret && (
        <div
          className="overlay"
          onMouseDown={(e) => {
            if (e.target === e.currentTarget) {
              setShownSecret(null);
              setCopied(false);
            }
          }}
        >
          <div
            ref={secretDialogRef}
            className="modal"
            style={wideModal}
            role="dialog"
            aria-modal="true"
            aria-label={`RADIUS secret for ${shownSecret.device}`}
            tabIndex={-1}
          >
            <div className="modal-head">
              <div>
                <div className="eyebrow">WI-FI</div>
                <h2>RADIUS secret for {shownSecret.device}</h2>
                <p>Set up RADIUS on the AP with the steps below.</p>
              </div>
            </div>
            <RadiusSetupSteps
              deviceName={shownSecret.device}
              deviceAddress={shownSecret.address}
              secret={shownSecret.secret}
            />
            <div className="modal-actions">
              <Button variant="secondary" onClick={() => copy()} icon={<Copy size={15} />}>
                {copied ? "Copied" : "Copy secret"}
              </Button>
              <Button
                variant="primary"
                onClick={() => {
                  setShownSecret(null);
                  setCopied(false);
                }}
              >
                I have saved it
              </Button>
            </div>
          </div>
        </div>
      )}
      {dialog}
    </div>
  );
}
