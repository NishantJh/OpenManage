import { useState } from "react";
import { Trash2 } from "lucide-react";
import type { DnsServer } from "../../types";
import { Button, Callout, ListRow, TextInput } from "../ui";

/** The user's own saved servers, added one at a time. */
export default function DnsOwnServers({
  servers,
  onSave,
}: {
  servers: DnsServer[];
  onSave: (next: { name: string; address: string }[]) => Promise<void>;
}) {
  const [name, setName] = useState("");
  const [address, setAddress] = useState("");
  const [error, setError] = useState("");
  const saved = servers.map((s) => ({ name: s.name, address: s.address }));

  async function save(next: { name: string; address: string }[]) {
    setError("");
    try {
      await onSave(next);
      setName("");
      setAddress("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save your DNS servers");
    }
  }

  return (
    <>
      {servers.map((s, i) => (
        <ListRow
          key={s.address}
          title={s.name}
          subtitle={s.address}
          action={
            <Button
              variant="icon"
              ariaLabel={"Remove " + s.name}
              icon={<Trash2 size={15} />}
              onClick={() => save(saved.filter((_, at) => at !== i))}
            />
          }
        />
      ))}
      <div className="ui-controls-row">
        <TextInput label="Name (optional)" value={name} onChange={setName} maxLength={40} />
        <TextInput
          label="Address"
          value={address}
          onChange={setAddress}
          placeholder="192.168.1.5 or tls://dns.example.com"
          help="An IP address, or an https://, tls:// or quic:// address."
          maxLength={200}
        />
        <Button
          variant="secondary"
          disabled={address.trim() === ""}
          onClick={() => save([...saved, { name, address }])}
        >
          Add server
        </Button>
      </div>
      {error && <Callout tone="warn">{error}</Callout>}
    </>
  );
}
