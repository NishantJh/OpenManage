import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { Server } from "lucide-react";
import { apiJSON } from "../api";
import type { DnsServerSettings } from "../types";
import { Button, Callout, Card, Field, StatusPill, TextInput } from "./ui";

// Optional read-only AdGuard Home or Pi-hole connection, for site names when devices do not ask the router.
export default function DnsServerCard() {
  const [saved, setSaved] = useState<DnsServerSettings | null>(null),
    [url, setURL] = useState(""),
    [username, setUsername] = useState(""),
    [password, setPassword] = useState(""),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [notice, setNotice] = useState("");
  function fill(v: DnsServerSettings) {
    setSaved(v);
    setURL(v.url);
    setUsername(v.username);
    setPassword("");
  }
  useEffect(() => {
    apiJSON<DnsServerSettings>(
      "/api/dns-server",
      "GET",
      undefined,
      "Could not load the DNS server settings",
    )
      .then(fill)
      .catch((e) =>
        setError(e instanceof Error ? e.message : "Could not load the DNS server settings"),
      );
  }, []);
  async function save(next: { url: string; username: string; password: string }) {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const v = await apiJSON<DnsServerSettings>(
        "/api/dns-server",
        "PUT",
        next,
        "Could not save the DNS server",
      );
      fill(v);
      setNotice(
        !v.configured
          ? "Removed."
          : v.names
            ? "Connected."
            : "Connected, but the query log has no answers yet. Check that it is on.",
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save the DNS server");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Card
      icon={<Server size={20} />}
      title="Site names from your DNS server"
      tone="blue"
      action={
        <StatusPill tone={saved?.configured ? "ok" : "mute"}>
          {saved?.configured ? "Connected" : "Not set up"}
        </StatusPill>
      }
    >
      <p>
        Works with AdGuard Home and Pi-hole 6 or newer. AdGuard Home on your main router is read
        automatically. Fill this in for a server on another device. Pi-hole shares only its newest
        lookups, so fewer names show. Read only, and nothing leaves your network.
      </p>
      <form
        className="ui-stack"
        onSubmit={(e: FormEvent) => {
          e.preventDefault();
          void save({ url: url.trim(), username, password });
        }}
      >
        <Field label="DNS server address">
          <TextInput value={url} onChange={setURL} placeholder="http://192.168.1.1:3000" />
        </Field>
        <Field label="User name">
          <TextInput
            value={username}
            onChange={setUsername}
            autoComplete="off"
            placeholder="Leave empty for Pi-hole"
          />
        </Field>
        <Field label="Password">
          <TextInput
            type="password"
            value={password}
            onChange={setPassword}
            autoComplete="new-password"
            placeholder={saved?.configured ? "Saved. Leave empty to keep it." : ""}
          />
        </Field>
        {error && <Callout tone="error">{error}</Callout>}
        {notice && <Callout tone="ok">{notice}</Callout>}
        <div className="ui-cluster">
          <Button type="submit" busy={busy} disabled={!url.trim()}>
            Test and save
          </Button>
          {saved?.configured && (
            <Button
              variant="ghost"
              disabled={busy}
              onClick={() => save({ url: "", username: "", password: "" })}
            >
              Remove
            </Button>
          )}
        </div>
      </form>
    </Card>
  );
}
