import { askAdminPassword } from "./AdminPasswordPrompt";
import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { Plus, RefreshCw, KeyRound, UserX, UserCheck, Users } from "lucide-react";
import { apiJSON } from "../api";
import type { Role, UserRecord } from "../types";
import PasswordModal from "./PasswordModal";
import {
  Button,
  Callout,
  Card,
  DataTable,
  EmptyState,
  StatusPill,
  roleLabel,
  roleLabels,
  timeAgo,
  useAutoClear,
  useConfirm,
  Modal,
  Field,
  Select,
  TextInput,
} from "./ui";

// Object.keys returns strings; the closed role list keeps both role Selects typed.
const roleKeys: Role[] = ["admin", "operator", "readonly"];

// Administrator-only. The server enforces every rule here (including keeping one
// active administrator); the UI only avoids offering actions on your own account.
export default function UsersSection({
  currentUsername,
  onChanged,
}: {
  currentUsername: string;
  onChanged: () => void;
}) {
  const [users, setUsers] = useState<UserRecord[]>([]),
    [loading, setLoading] = useState(true),
    [message, setMessage] = useState<{ text: string; tone: "notice" | "error" } | null>(null),
    [busyId, setBusyId] = useState("");
  const [showAdd, setShowAdd] = useState(false),
    [addError, setAddError] = useState(""),
    [form, setForm] = useState<{ username: string; role: Role; password: string }>({
      username: "",
      role: "operator",
      password: "",
    }),
    [saving, setSaving] = useState(false),
    [resetTarget, setResetTarget] = useState<UserRecord | null>(null);
  const { confirm, dialog } = useConfirm();
  useAutoClear(message?.tone === "notice", () => setMessage(null));
  async function load() {
    setLoading(true);
    try {
      setUsers(
        await apiJSON<UserRecord[]>("/api/users", "GET", undefined, "Could not load people."),
      );
    } catch (e) {
      setMessage({
        tone: "error",
        text: e instanceof Error ? e.message : "Could not load people.",
      });
    } finally {
      setLoading(false);
    }
  }
  useEffect(() => {
    void load();
  }, []);
  async function update(u: UserRecord, change: { role?: Role; disabled?: boolean }, done: string) {
    setBusyId(u.id);
    setMessage(null);
    try {
      const pw = change.role
        ? await askAdminPassword("Changing a role changes what " + u.username + " can do.")
        : undefined;
      if (change.role && !pw) {
        setBusyId("");
        return;
      }
      const data = await apiJSON<UserRecord>(
        "/api/users/" + u.id,
        "PATCH",
        pw ? { ...change, admin_password: pw } : change,
        "Could not update " + u.username,
      );
      setUsers((prev) => prev.map((x) => (x.id === u.id ? data : x)));
      setMessage({ tone: "notice", text: done });
      onChanged();
    } catch (e) {
      setMessage({
        tone: "error",
        text: e instanceof Error ? e.message : "Could not update " + u.username,
      });
    } finally {
      setBusyId("");
    }
  }
  async function add(e: FormEvent) {
    e.preventDefault();
    setSaving(true);
    setAddError("");
    setMessage(null);
    try {
      const pw = await askAdminPassword("Adding a person gives them access.");
      if (!pw) {
        setSaving(false);
        return;
      }
      const data = await apiJSON<UserRecord>(
        "/api/users",
        "POST",
        { ...form, admin_password: pw },
        "Could not add person",
      );
      setUsers((prev) => [...prev, data]);
      setShowAdd(false);
      setForm({ username: "", role: "operator", password: "" });
      setMessage({ tone: "notice", text: data.username + " added." });
      onChanged();
    } catch (e) {
      setAddError(e instanceof Error ? e.message : "Could not add person");
    } finally {
      setSaving(false);
    }
  }
  return (
    <>
      <Card
        icon={<Users size={16} aria-hidden="true" />}
        tone="pink"
        title="People"
        subtitle="Who can sign in to OpenManage, and what they can do. Changes sign that person out."
        action={
          <div className="ui-card-actions">
            <Button
              size="sm"
              icon={<RefreshCw size={14} />}
              busy={loading}
              onClick={() => void load()}
            >
              Refresh
            </Button>
            <Button
              size="sm"
              variant="primary"
              icon={<Plus size={14} />}
              onClick={() => {
                setMessage(null);
                setShowAdd(true);
              }}
            >
              Add person
            </Button>
          </div>
        }
      >
        <div className="ui-stack">
          {message && (
            <Callout tone={message.tone === "error" ? "error" : "ok"}>
              {message.text}
              <Button variant="link" size="sm" onClick={() => setMessage(null)}>
                Dismiss
              </Button>
            </Callout>
          )}
          <DataTable
            rows={users}
            rowKey={(u) => u.id}
            empty={
              loading ? (
                <div className="muted">Loading people.</div>
              ) : (
                <EmptyState
                  picture="devices"
                  tone="pink"
                  title="No people yet."
                  action={
                    <Button
                      variant="primary"
                      icon={<Plus size={16} />}
                      onClick={() => setShowAdd(true)}
                    >
                      Add person
                    </Button>
                  }
                />
              )
            }
            columns={[
              {
                key: "user",
                label: "Person",
                className: "ui-table-name",
                render: (u) => {
                  const self = u.username === currentUsername;
                  return (
                    <div className="ui-home-device">
                      <span className="ui-avatar">{u.username.slice(0, 2).toUpperCase()}</span>
                      <span>
                        <b>{u.username}</b>
                        {self && <small>You</small>}
                      </span>
                    </div>
                  );
                },
              },
              {
                key: "role",
                label: "Role",
                render: (u) => {
                  const self = u.username === currentUsername;
                  return (
                    <Select
                      ariaLabel={"Role for " + u.username}
                      value={u.role}
                      disabled={self || busyId === u.id}
                      title={self ? "Ask another administrator to change your role" : undefined}
                      onChange={(next) => {
                        void (async () => {
                          if (
                            !(await confirm({
                              title: "Change role?",
                              body:
                                "Change " +
                                u.username +
                                "'s role to " +
                                roleLabel(next) +
                                "? Their sessions will be signed out.",
                              confirmLabel: "Change role",
                            }))
                          )
                            return;
                          void update(
                            u,
                            { role: next },
                            u.username + " is now " + roleLabel(next).toLowerCase() + ".",
                          );
                        })();
                      }}
                      options={roleKeys.map((r) => ({
                        value: r,
                        label: roleLabels[r],
                      }))}
                    />
                  );
                },
              },
              {
                key: "status",
                label: "Status",
                render: (u) => (
                  <>
                    <StatusPill tone={u.disabled ? "bad" : "ok"}>
                      {u.disabled ? "Disabled" : "Active"}
                    </StatusPill>
                    {u.two_step && <StatusPill tone="ok">Two-step on</StatusPill>}
                  </>
                ),
              },
              { key: "created", label: "Created", render: (u) => timeAgo(u.created_at) },
              {
                key: "actions",
                label: "",
                render: (u) => {
                  const self = u.username === currentUsername;
                  return (
                    <div className="row-actions">
                      {!self && (
                        <Button
                          variant="ghost"
                          size="sm"
                          className="row-action"
                          title="Reset password"
                          ariaLabel={"Reset password for " + u.username}
                          icon={<KeyRound size={15} />}
                          onClick={() => {
                            setMessage(null);
                            setResetTarget(u);
                          }}
                        />
                      )}
                      {!self && (
                        <Button
                          variant="ghost"
                          size="sm"
                          className="row-action"
                          title={u.disabled ? "Re-enable" : "Disable"}
                          ariaLabel={(u.disabled ? "Enable " : "Disable ") + u.username}
                          disabled={busyId === u.id}
                          icon={u.disabled ? <UserCheck size={15} /> : <UserX size={15} />}
                          onClick={() => {
                            void (async () => {
                              if (
                                !u.disabled &&
                                !(await confirm({
                                  title: "Disable " + u.username + "?",
                                  body:
                                    u.username +
                                    " is signed out and cannot sign in until you enable them again.",
                                  confirmLabel: "Disable",
                                }))
                              )
                                return;
                              void update(
                                u,
                                { disabled: !u.disabled },
                                u.username +
                                  (u.disabled ? " re-enabled." : " disabled and signed out."),
                              );
                            })();
                          }}
                        />
                      )}
                    </div>
                  );
                },
              },
            ]}
          />
        </div>
      </Card>
      {showAdd && (
        <Modal
          title="Add a person"
          subtitle="Share the password with them through a trusted channel."
          onClose={() => {
            setAddError("");
            setForm((prev) => ({ ...prev, password: "" }));
            setShowAdd(false);
          }}
          action={
            <Button
              variant="ghost"
              size="sm"
              className="close"
              ariaLabel="Close"
              onClick={() => {
                setAddError("");
                setForm((prev) => ({ ...prev, password: "" }));
                setShowAdd(false);
              }}
            >
              ×
            </Button>
          }
        >
          <form className="ui-stack" onSubmit={add}>
            {addError && <Callout tone="error">{addError}</Callout>}
            <Field label="Username" help="Letters, digits, dots, dashes and underscores.">
              <TextInput
                required
                autoFocus
                maxLength={64}
                pattern="[A-Za-z0-9][A-Za-z0-9._\-]*"
                value={form.username}
                onChange={(v) => setForm({ ...form, username: v })}
                placeholder="e.g. alex"
              />
            </Field>
            <Field label="Role">
              <Select
                value={form.role}
                onChange={(v) => setForm({ ...form, role: v })}
                options={roleKeys.map((r) => ({
                  value: r,
                  label: roleLabels[r],
                }))}
              />
            </Field>
            <Field
              label="Initial password"
              help="12 to 72 characters. They can change it after signing in."
            >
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
              <Button
                variant="secondary"
                onClick={() => {
                  setAddError("");
                  setForm((prev) => ({ ...prev, password: "" }));
                  setShowAdd(false);
                }}
              >
                Cancel
              </Button>
              <Button variant="primary" type="submit" busy={saving} icon={<Plus size={15} />}>
                {saving ? "Saving…" : "Add person"}
              </Button>
            </div>
          </form>
        </Modal>
      )}
      {resetTarget && (
        <PasswordModal
          target={resetTarget}
          onClose={() => setResetTarget(null)}
          onDone={(text) => {
            setResetTarget(null);
            setMessage({ tone: "notice", text });
            onChanged();
          }}
        />
      )}
      {dialog}
    </>
  );
}
