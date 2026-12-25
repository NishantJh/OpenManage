import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import {
  Plus,
  Trash2,
  AlertTriangle,
  Bell,
  Bot,
  MessageCircle,
  MoreHorizontal,
  Send,
  UserPlus,
} from "lucide-react";
import { apiFetch, apiJSON } from "../api";
import { focusAttr } from "../focus";
import GuestBotDevices from "./GuestBotDevices";
import type { BotChatRole, ChatDestination, GuestBotStatus, MonitoringSettings } from "../types";
import {
  Button,
  Callout,
  DataTable,
  Disclosure,
  Field,
  Menu,
  Modal,
  Select,
  TextInput,
  useConfirm,
  Loading,
} from "./ui";

type Kind = "telegram" | "discord" | "ntfy" | "gotify";
const KIND_NAME: Record<Kind, string> = {
  telegram: "Telegram",
  discord: "Discord",
  ntfy: "ntfy",
  gotify: "Gotify",
};
const KIND_ICON: Record<Kind, React.ReactNode> = {
  telegram: <Send size={13} />,
  discord: <MessageCircle size={13} />,
  ntfy: <Bell size={13} />,
  gotify: <Bell size={13} />,
};

type FoundChat = { chat_id: string; type: string; title: string };
const LAST_CHECKED = "2026-11-03";
const Ext = ({ href, children }: { href: string; children: React.ReactNode }) => (
  <a href={href} target="_blank" rel="noopener noreferrer">
    {children}
  </a>
);

// Short, plain-language setup steps. They link to the official, maintained pages so they
// stay accurate when the apps change menus.
function SetupGuide({ kind }: { kind: Kind }) {
  if (kind === "ntfy" || kind === "gotify")
    return (
      <Disclosure title="How do I set this up?" plain>
        <ol>
          {kind === "ntfy" ? (
            <>
              <li>
                Pick a hard-to-guess topic name, for example <code>openmanage-k3x9q2</code>. On
                ntfy.sh anyone who knows the topic can read it. Use your own ntfy server for
                privacy.
              </li>
              <li>
                Paste the topic address below, such as{" "}
                <code>https://ntfy.sh/openmanage-k3x9q2</code>. Subscribe to the topic in the ntfy
                app on your phone. <Ext href="https://docs.ntfy.sh/">Official guide</Ext>
              </li>
              <li>Only add an access token if your server needs a login.</li>
            </>
          ) : (
            <>
              <li>
                In your Gotify server, open <b>Apps</b> and create an application. Copy its token.{" "}
                <Ext href="https://gotify.net/docs/">Official guide</Ext>
              </li>
              <li>
                Paste the server address below, such as <code>https://gotify.lan</code>, and the
                application token.
              </li>
            </>
          )}
        </ol>
        <p className="field-help">Alerts name the device and its new status only.</p>
      </Disclosure>
    );
  return (
    <Disclosure title="How do I set this up?" plain>
      {kind === "telegram" ? (
        <ol>
          <li>
            Create a bot. In Telegram, search for <b>@BotFather</b> (the one with the blue check),
            send <code>/newbot</code>, then choose a name and a username that ends in "bot".{" "}
            <Ext href="https://core.telegram.org/bots/tutorial">Official guide</Ext> ·{" "}
            <Ext href="https://core.telegram.org/bots/features#botfather">About BotFather</Ext>
          </li>
          <li>
            BotFather replies with a <b>token</b>. Copy it and paste it below. Treat it like a
            password: anyone with it controls the bot.
          </li>
          <li>
            Choose where the QR goes. For a private chat, open your new bot and send it any message,
            such as <code>/start</code>. For a family group, add the bot to the group, then send any
            message in the group. A channel needs the bot added as an administrator.
          </li>
          <li>
            Paste the token below, then press <b>Find chat ID</b> and pick your chat from the list.
            (This is safer than opening a web address that contains the token.)
          </li>
          <li>
            To let a chat use <code>/guestqr</code>, turn on <b>Accept commands</b> for this
            destination afterwards, then add that chat to its allowlist. Only listed chats get an
            answer.
          </li>
        </ol>
      ) : (
        <ol>
          <li>
            You need the <b>Manage Webhooks</b> permission on the Discord server.
          </li>
          <li>
            Open the server's settings (or the channel's <b>Edit Channel</b>), then{" "}
            <b>Integrations</b>, then <b>Webhooks</b>, then <b>New Webhook</b>.{" "}
            <Ext href="https://support.discord.com/hc/en-us/articles/228383668-Intro-to-Webhooks">
              Official guide
            </Ext>
          </li>
          <li>
            Pick a normal text channel (not a forum channel), then choose <b>Copy Webhook URL</b>{" "}
            and paste it below.
          </li>
          <li>Treat the URL like a password: anyone who has it can post in that channel.</li>
        </ol>
      )}
      <p className="field-help">
        Privacy: the chat service keeps the picture, and the picture contains the Wi-Fi password.
        Prefer a private chat or a small family group.
      </p>
      <p className="field-help">
        Last checked against the official docs: {LAST_CHECKED}. Menus change over time; if a step
        looks different, follow the official link.
      </p>
    </Disclosure>
  );
}

// BotChats manages the allowlist for one Telegram destination. A chat ID is write-only: it
// is sealed by the server and only ever shown masked. The Find chat ID button reuses the
// stored bot token, so the token never has to be pasted again.
function BotChats({ dest, onChanged }: { dest: ChatDestination; onChanged: () => void }) {
  const [items, setItems] = useState<BotChatRole[]>([]),
    [loading, setLoading] = useState(true),
    [error, setError] = useState(""),
    [busy, setBusy] = useState("");
  const [chatID, setChatID] = useState(""),
    [name, setName] = useState(""),
    [role, setRole] = useState<"qr_only" | "qr_and_create">("qr_and_create");
  const [found, setFound] = useState<FoundChat[] | null>(null),
    [findMsg, setFindMsg] = useState("");
  const { confirm, dialog } = useConfirm();
  async function load() {
    setLoading(true);
    setError("");
    try {
      setItems(
        await apiJSON<BotChatRole[]>(
          "/api/bot-chats/" + dest.id,
          "GET",
          undefined,
          "Could not load the allowed chats",
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load the allowed chats");
    } finally {
      setLoading(false);
    }
  }
  useEffect(() => {
    void load();
  }, [dest.id]);
  async function add(e: FormEvent) {
    e.preventDefault();
    setBusy("add");
    setError("");
    try {
      await apiJSON<BotChatRole>(
        "/api/bot-chats/" + dest.id,
        "POST",
        { chat_id: chatID.trim(), role, label: name.trim() },
        "Could not add the chat",
      );
      setChatID("");
      setName("");
      setFound(null);
      onChanged();
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not add the chat");
    } finally {
      setBusy("");
    }
  }
  async function remove(r: BotChatRole) {
    if (
      !(await confirm({
        title: "Remove allowed chat?",
        body: 'Remove "' + r.label + '" from the allowlist? It will stop getting replies.',
        confirmLabel: "Remove chat",
        danger: true,
      }))
    )
      return;
    setBusy(r.id);
    setError("");
    try {
      const res = await apiFetch("/api/bot-chats/" + dest.id + "/" + r.id, "DELETE");
      if (!res.ok) {
        let m = "Could not remove the chat";
        try {
          m = (await res.json()).error || m;
        } catch {
          /* keep default */
        }
        throw Error(m);
      }
      onChanged();
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not remove the chat");
    } finally {
      setBusy("");
    }
  }
  async function find() {
    setBusy("find");
    setFindMsg("");
    setFound(null);
    try {
      setFound(
        await apiJSON<FoundChat[]>(
          "/api/chat-destinations/telegram/find-chats",
          "POST",
          { destination_id: dest.id },
          "Could not look up chats",
        ),
      );
    } catch (e) {
      setFindMsg(e instanceof Error ? e.message : "Could not look up chats");
    } finally {
      setBusy("");
    }
  }
  return (
    <div className="audit-section">
      <div className="section-head">
        <div>
          <h3>
            <Bot size={16} /> Allowed chats
          </h3>
          <p>Only a chat on this list gets a reply. Others are ignored without an answer.</p>
        </div>
      </div>
      {error && <Callout tone="error">{error}</Callout>}
      {loading ? (
        <small>
          <Loading />
        </small>
      ) : items.length === 0 ? (
        <Callout tone="info">
          No chats are allowed yet. Add the private chat or small family group that may ask for a
          guest QR.
        </Callout>
      ) : (
        <DataTable<(typeof items)[number]>
          rowKey={(r) => r.id}
          rows={items}
          columns={[
            { key: "name", label: "Name", render: (r) => r.label },
            { key: "chat", label: "Chat", render: (r) => <code>{r.chat_id_masked}</code> },
            {
              key: "role",
              label: "Can create keys",
              render: (r) => (r.role === "qr_and_create" ? "Yes" : "No, QR only"),
            },
            {
              key: "actions",
              label: "",
              render: (r) => (
                <Button
                  size="sm"
                  variant="secondary"
                  disabled={busy === r.id}
                  onClick={() => remove(r)}
                  ariaLabel={"Remove " + r.label}
                  icon={<Trash2 size={14} />}
                >
                  Remove
                </Button>
              ),
            },
          ]}
        />
      )}
      <form onSubmit={add} autoComplete="off">
        <div className="form-row">
          <Field
            label="Chat ID"
            help="The numeric ID Telegram reports. Use Find chat ID if you do not know it."
          >
            <TextInput
              type="password"
              autoComplete="off"
              required
              value={chatID}
              onChange={setChatID}
              placeholder="-1001234567890"
            />
          </Field>
          <Field label="Name">
            <TextInput
              required
              maxLength={60}
              value={name}
              onChange={setName}
              placeholder="e.g. Family group"
            />
          </Field>
        </div>
        <Field label="Permission" help="Temporary keys are removed automatically when they expire.">
          <Select
            value={role}
            onChange={(v) => setRole(v as "qr_only" | "qr_and_create")}
            options={[
              { value: "qr_only", label: "Guest QR only" },
              { value: "qr_and_create", label: "Guest QR and temporary keys" },
            ]}
          />
        </Field>
        <div className="tools">
          <Button
            busy={busy === "find"}
            variant="secondary"
            disabled={busy === "find"}
            onClick={() => find()}
          >
            {busy === "find" ? "Looking…" : "Find chat ID"}
          </Button>
          <Button busy={busy === "add"} variant="primary" type="submit" disabled={busy === "add"}>
            {busy === "add" ? (
              "Saving…"
            ) : (
              <>
                <UserPlus size={15} /> Allow chat
              </>
            )}
          </Button>
        </div>
        {findMsg && <Callout tone="error">{findMsg}</Callout>}
        {found && found.length === 0 && (
          <Callout tone="info">
            No chats yet. Send a message to the bot or in the group, then try again.
          </Callout>
        )}
        {found && (
          <div className="chat-found" role="group" aria-label="Chats found">
            {found.map((c) => (
              <Button
                key={c.chat_id}
                variant="secondary"
                onClick={() => {
                  setChatID(c.chat_id);
                  setFound(null);
                }}
              >
                {c.title || "(no name)"} · {c.type}
              </Button>
            ))}
          </div>
        )}
      </form>
      {dialog}
    </div>
  );
}

// Administrator-only. Where a guest Wi-Fi QR may be sent. The bot token, chat ID and
// webhook URL are write-only: they are cleared after saving and never shown again.
export default function ChatDestinations({ onChanged }: { onChanged: () => void }) {
  const [items, setItems] = useState<ChatDestination[]>([]),
    [loading, setLoading] = useState(true),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(""),
    [showAdd, setShowAdd] = useState(false),
    [addError, setAddError] = useState("");
  const [bot, setBot] = useState<GuestBotStatus | null>(null),
    [openBot, setOpenBot] = useState("");
  const empty = {
    kind: "telegram" as Kind,
    label: "",
    bot_token: "",
    chat_id: "",
    webhook_url: "",
    token: "",
  };
  const [form, setForm] = useState(empty);
  const [found, setFound] = useState<FoundChat[] | null>(null),
    [findMsg, setFindMsg] = useState("");
  const { confirm, dialog } = useConfirm();
  async function load() {
    setLoading(true);
    setError("");
    try {
      setItems(
        await apiJSON<ChatDestination[]>(
          "/api/chat-destinations",
          "GET",
          undefined,
          "Could not load chat destinations",
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load chat destinations");
    } finally {
      setLoading(false);
    }
  }
  const [mon, setMon] = useState<MonitoringSettings | null>(null),
    [alertMsg, setAlertMsg] = useState("");
  async function loadMon() {
    try {
      setMon(
        await apiJSON<MonitoringSettings>(
          "/api/monitoring/settings",
          "GET",
          undefined,
          "Could not load monitoring settings",
        ),
      );
    } catch {
      setMon(null);
    }
  }
  async function loadBot() {
    try {
      setBot(
        await apiJSON<GuestBotStatus>(
          "/api/guest-bot",
          "GET",
          undefined,
          "Could not load the bot status",
        ),
      );
    } catch {
      setBot(null);
    }
  }
  async function setAlertDest(id: string) {
    if (!mon) return;
    setAlertMsg("");
    try {
      setMon(
        await apiJSON<MonitoringSettings>(
          "/api/monitoring/settings",
          "PUT",
          {
            enabled: mon.enabled,
            interval_seconds: mon.interval_seconds,
            alert_destination_id: id,
          },
          "Could not save the alert destination",
        ),
      );
      setAlertMsg(id ? "Alerts on." : "Alerts off.");
    } catch (e) {
      setAlertMsg(e instanceof Error ? e.message : "Could not save the alert destination");
    }
  }
  useEffect(() => {
    void load();
    void loadMon();
    void loadBot();
  }, []);
  async function add(e: FormEvent) {
    e.preventDefault();
    setBusy("add");
    setAddError("");
    setError("");
    const label = form.label.trim();
    const body =
      form.kind === "telegram"
        ? { kind: form.kind, label, bot_token: form.bot_token.trim(), chat_id: form.chat_id.trim() }
        : form.kind === "discord"
          ? { kind: form.kind, label, webhook_url: form.webhook_url.trim() }
          : {
              kind: form.kind,
              label,
              webhook_url: form.webhook_url.trim(),
              token: form.token.trim(),
            };
    try {
      await apiJSON<ChatDestination>(
        "/api/chat-destinations",
        "POST",
        body,
        "Could not add the chat destination",
      );
      setForm(empty);
      setShowAdd(false);
      onChanged();
      await load();
    } catch (err) {
      setAddError(err instanceof Error ? err.message : "Could not add the chat destination");
    } finally {
      setBusy("");
    }
  }
  async function findChats() {
    setBusy("find");
    setFindMsg("");
    setFound(null);
    try {
      const r = await apiJSON<FoundChat[]>(
        "/api/chat-destinations/telegram/find-chats",
        "POST",
        { bot_token: form.bot_token.trim() },
        "Could not look up chats",
      );
      setFound(r);
    } catch (e) {
      setFindMsg(e instanceof Error ? e.message : "Could not look up chats");
    } finally {
      setBusy("");
    }
  }
  async function toggle(d: ChatDestination) {
    setBusy(d.id);
    setError("");
    try {
      await apiJSON(
        "/api/chat-destinations/" + d.id,
        "PATCH",
        { disabled: !d.disabled },
        "Could not update the chat destination",
      );
      onChanged();
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not update the chat destination");
    } finally {
      setBusy("");
    }
  }
  async function patchDest(d: ChatDestination, body: Record<string, unknown>, fallback: string) {
    setBusy(d.id);
    setError("");
    try {
      await apiJSON("/api/chat-destinations/" + d.id, "PATCH", body, fallback);
      await loadBot();
      onChanged();
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : fallback);
    } finally {
      setBusy("");
    }
  }
  async function toggleCommands(d: ChatDestination) {
    await patchDest(d, { accept_commands: !d.accept_commands }, "Could not change the bot setting");
    if (!d.accept_commands) setOpenBot(d.id);
  }
  async function toggleKeyText(d: ChatDestination) {
    await patchDest(d, { bot_key_text: !d.bot_key_text }, "Could not change the bot setting");
  }
  async function toggleKill() {
    if (!bot) return;
    if (
      !bot.killed &&
      !(await confirm({
        title: "Stop every bot?",
        body: "Stop every bot and remove all bot-created guest keys now? People with a live temporary key will lose it.",
        confirmLabel: "Stop bots and remove keys",
        danger: true,
      }))
    )
      return;
    setBusy("kill");
    setError("");
    try {
      await apiJSON<{ killed: boolean; expired_bot_keys: number }>(
        "/api/guest-bot",
        "PUT",
        { killed: !bot.killed },
        "Could not change the bot setting",
      );
      await loadBot();
      await load();
      onChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not change the bot setting");
    } finally {
      setBusy("");
    }
  }
  async function remove(d: ChatDestination) {
    if (
      !(await confirm({
        title: "Delete chat destination?",
        body:
          'Delete the chat destination "' + d.label + '"? Its saved token or webhook is erased.',
        confirmLabel: "Delete destination",
        danger: true,
      }))
    )
      return;
    setBusy(d.id);
    setError("");
    try {
      const r = await apiFetch("/api/chat-destinations/" + d.id, "DELETE");
      if (!r.ok) {
        let m = "Could not delete the chat destination";
        try {
          m = (await r.json()).error || m;
        } catch {
          /* keep default */
        }
        throw Error(m);
      }
      onChanged();
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not delete the chat destination");
    } finally {
      setBusy("");
    }
  }
  const botDest = openBot ? items.find((d) => d.id === openBot) : undefined;
  return (
    <div className="table-card chat-destinations" {...focusAttr("guest-bot")}>
      <header className="ui-card-head">
        <span className="ui-tile ui-tile-amber">
          <Bell size={16} aria-hidden="true" />
        </span>
        <div className="ui-card-title">
          <h2>Notifications</h2>
          <p>Device alerts and the chats a guest Wi-Fi QR can be sent to.</p>
        </div>
        <div className="ui-card-action">
          <Button variant="secondary" onClick={() => setShowAdd(true)}>
            <Plus size={14} /> Add destination
          </Button>
        </div>
      </header>
      <div className="table-meta">
        <span>
          Telegram and Discord chats a guest Wi-Fi QR can be sent to, and ntfy or Gotify for device
          alerts. A Telegram destination can also answer <code>/guestqr</code> for allowlisted
          chats.
        </span>
      </div>
      {mon && (
        <Field
          label="Send device alerts to"
          help={
            "One message when a device goes offline or degraded, and one when it recovers. Needs persistent monitoring on. " +
            alertMsg
          }
        >
          <Select
            value={mon.alert_destination_id ?? ""}
            onChange={(v) => void setAlertDest(v)}
            options={[
              { value: "", label: "Nowhere (alerts off)" },
              ...items
                .filter((d) => !d.disabled)
                .map((d) => ({
                  value: String(d.id),
                  label: d.label + " (" + KIND_NAME[d.kind] + ")",
                })),
            ]}
          />
        </Field>
      )}
      {error ? (
        <Callout tone="error">{error}</Callout>
      ) : bot ? (
        <Callout tone={bot.killed ? "error" : "info"} icon={<Bot size={14} />}>
          <span>
            {bot.killed ? "Bot commands are stopped." : "Bot commands are allowed."}{" "}
            {bot.running_pollers} of {bot.enabled_destinations} enabled destination
            {bot.enabled_destinations === 1 ? " is" : "s are"} polling; {bot.allowed_chats} chat
            {bot.allowed_chats === 1 ? " is" : "s are"} allowed.
          </span>
          <Button variant="secondary" disabled={busy === "kill"} onClick={() => toggleKill()}>
            {bot.killed ? "Resume bot commands" : "Stop all bot commands"}
          </Button>
        </Callout>
      ) : null}
      <GuestBotDevices />
      {items
        .filter((d) => d.token_rejected && !d.disabled)
        .map((d) => (
          <Callout key={d.id} tone="error">
            Telegram rejected the bot token for {d.label}, so it stopped listening. Paste a new
            token from BotFather to turn it back on.
          </Callout>
        ))}
      {loading ? (
        <small>
          <Loading />
        </small>
      ) : items.length === 0 ? (
        <div className="chat-empty">
          <Bell size={20} />
          <b>No notification destinations yet</b>
          <p>Add Telegram, Discord, ntfy or Gotify to receive guest QR codes and device alerts.</p>
          <Button variant="primary" onClick={() => setShowAdd(true)}>
            <Plus size={14} /> Add destination
          </Button>
        </div>
      ) : (
        <DataTable<(typeof items)[number]>
          rowKey={(d) => d.id}
          rows={items}
          columns={[
            { key: "name", label: "Name", render: (d) => d.label },
            {
              key: "service",
              label: "Service",
              render: (d) => (
                <span className={"chat-kind kind-" + d.kind}>
                  {KIND_ICON[d.kind]}
                  {KIND_NAME[d.kind]}
                </span>
              ),
            },
            {
              key: "status",
              label: "Status",
              render: (d) =>
                d.disabled ? (
                  <span className="ui-pill ui-pill-mute">Turned off</span>
                ) : (
                  <span className="ui-pill ui-pill-ok">Ready</span>
                ),
            },
            {
              key: "cmds",
              label: "Bot commands",
              render: (d) =>
                d.kind === "telegram" ? (
                  <Button
                    variant="secondary"
                    disabled={busy === d.id}
                    onClick={() => toggleCommands(d)}
                  >
                    {d.accept_commands ? "Accepting" : "Off"}
                  </Button>
                ) : (
                  <span className="muted">Not available</span>
                ),
            },
            {
              key: "actions",
              label: "",
              render: (d) => (
                <Menu
                  label=""
                  icon={<MoreHorizontal size={16} />}
                  ariaLabel={"Actions for " + d.label}
                  items={[
                    ...(d.kind === "telegram"
                      ? [
                          {
                            label: openBot === d.id ? "Hide chats" : "Allowed chats",
                            onSelect: () => setOpenBot(openBot === d.id ? "" : d.id),
                            disabled: busy === d.id,
                          },
                        ]
                      : []),
                    {
                      label: d.disabled ? "Turn on" : "Turn off",
                      onSelect: () => void toggle(d),
                      disabled: busy === d.id,
                    },
                    {
                      label: "Delete",
                      onSelect: () => void remove(d),
                      danger: true,
                      disabled: busy === d.id,
                    },
                  ]}
                />
              ),
            },
          ]}
        />
      )}
      {botDest && botDest.kind === "telegram" && (
        <div className="audit-section">
          <div className="section-head">
            <div>
              <h3>
                <Bot size={16} /> {botDest.label} bot
              </h3>
              <p>
                {botDest.accept_commands
                  ? "Answering /guestqr for the chats below."
                  : "Turn on Accept commands to start answering /guestqr."}
              </p>
            </div>
            <Button
              variant="secondary"
              disabled={busy === botDest.id}
              onClick={() => toggleKeyText(botDest)}
            >
              {botDest.bot_key_text
                ? "Stop sending keys as text"
                : "Also send temporary keys as text"}
            </Button>
          </div>
          {botDest.bot_key_text && (
            <Callout tone="info" icon={<AlertTriangle size={14} />}>
              Temporary keys will also be sent as text. The QR already contains the key; text makes
              it easier to copy.
            </Callout>
          )}
          <BotChats dest={botDest} onChanged={onChanged} />
        </div>
      )}
      {showAdd && (
        <Modal
          title="Add a destination"
          subtitle="The token, webhook or topic address is stored encrypted and is never shown again."
          onClose={() => {
            setAddError("");
            setShowAdd(false);
          }}
          action={
            <Button
              variant="secondary"
              type="button"
              className="close"
              ariaLabel="Close"
              onClick={() => {
                setAddError("");
                setShowAdd(false);
              }}
            >
              ×
            </Button>
          }
        >
          <form className="ui-stack" onSubmit={add} autoComplete="off">
            {addError && <Callout tone="error">{addError}</Callout>}
            <Field label="Service">
              <Select
                value={form.kind}
                onChange={(v) => {
                  setFound(null);
                  setFindMsg("");
                  setForm({ ...empty, label: form.label, kind: v as Kind });
                }}
                options={[
                  { value: "telegram", label: "Telegram" },
                  { value: "discord", label: "Discord" },
                  { value: "ntfy", label: "ntfy (alerts)" },
                  { value: "gotify", label: "Gotify (alerts)" },
                ]}
              />
            </Field>
            <SetupGuide kind={form.kind} />
            <Field label="Name">
              <TextInput
                required
                autoFocus
                maxLength={60}
                value={form.label}
                onChange={(v) => setForm({ ...form, label: v })}
                placeholder="e.g. Family chat"
              />
            </Field>
            {form.kind === "telegram" ? (
              <>
                <Field
                  label="Bot token"
                  help="From @BotFather. The bot must be a member of the chat."
                >
                  <TextInput
                    type="password"
                    autoComplete="off"
                    required
                    value={form.bot_token}
                    onChange={(v) => setForm({ ...form, bot_token: v })}
                    placeholder="123456789:AA..."
                  />
                </Field>
                <Field
                  label="Chat ID"
                  help="Send a message to the bot (or in the group) first, then press Find chat ID."
                >
                  <div className="ui-controls-row">
                    <TextInput
                      type="password"
                      autoComplete="off"
                      required
                      value={form.chat_id}
                      onChange={(v) => setForm({ ...form, chat_id: v })}
                      placeholder="-1001234567890 or @channelname"
                    />
                    <Button
                      busy={busy === "find"}
                      variant="secondary"
                      disabled={!form.bot_token.trim() || busy === "find"}
                      onClick={() => findChats()}
                    >
                      {busy === "find" ? "Looking…" : "Find chat ID"}
                    </Button>
                  </div>
                </Field>
                {findMsg && <Callout tone="error">{findMsg}</Callout>}
                {found && found.length === 0 && (
                  <Callout tone="info">
                    No chats yet. Send a message to the bot or in the group, then try again.
                  </Callout>
                )}
                {found && (
                  <div className="chat-found" role="group" aria-label="Chats found">
                    {found.map((c) => (
                      <Button
                        key={c.chat_id}
                        variant="secondary"
                        onClick={() => {
                          setForm((f) => ({ ...f, chat_id: c.chat_id }));
                          setFound(null);
                        }}
                      >
                        {c.title || "(no name)"} · {c.type}
                      </Button>
                    ))}
                  </div>
                )}
              </>
            ) : form.kind === "ntfy" || form.kind === "gotify" ? (
              <>
                <Field label={form.kind === "ntfy" ? "Topic address" : "Server address"}>
                  <TextInput
                    type="password"
                    autoComplete="off"
                    required
                    value={form.webhook_url}
                    onChange={(v) => setForm({ ...form, webhook_url: v })}
                    placeholder={
                      form.kind === "ntfy" ? "https://ntfy.sh/your-topic" : "https://gotify.lan"
                    }
                  />
                </Field>
                <Field
                  label={form.kind === "ntfy" ? "Access token (optional)" : "Application token"}
                >
                  <TextInput
                    type="password"
                    autoComplete="off"
                    required={form.kind === "gotify"}
                    value={form.token}
                    onChange={(v) => setForm({ ...form, token: v })}
                  />
                </Field>
              </>
            ) : (
              <Field label="Webhook URL" help="Channel settings, Integrations, Webhooks.">
                <TextInput
                  type="password"
                  autoComplete="off"
                  required
                  value={form.webhook_url}
                  onChange={(v) => setForm({ ...form, webhook_url: v })}
                  placeholder="https://discord.com/api/webhooks/..."
                />
              </Field>
            )}
            {(form.kind === "telegram" || form.kind === "discord") && (
              <Callout tone="info" icon={<AlertTriangle size={14} />}>
                Anyone who can read the chat will see every Wi-Fi QR sent to it.
              </Callout>
            )}
            <div className="modal-actions">
              <Button variant="secondary" onClick={() => setShowAdd(false)}>
                Cancel
              </Button>
              <Button
                busy={busy === "add"}
                variant="primary"
                type="submit"
                disabled={busy === "add"}
              >
                {busy === "add" ? (
                  "Saving…"
                ) : (
                  <>
                    <Plus size={15} /> Add destination
                  </>
                )}
              </Button>
            </div>
          </form>
        </Modal>
      )}
      {dialog}
    </div>
  );
}
