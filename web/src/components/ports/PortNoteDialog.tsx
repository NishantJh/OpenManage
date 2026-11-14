import { useState } from "react";
import { Button, TextInput } from "../ui";

// Editor for one port's note. Keeps its own text; the card owns saving.
export default function PortNoteDialog({ port, initial, busy, onSave, onCancel }:
  { port: string; initial: string; busy: boolean; onSave: (text: string) => void; onCancel: () => void }) {
  const [text, setText] = useState(initial);
  return <div className="port-note-edit device-port-note">
    <code className="device-port-note-port">{port}</code>
    <TextInput size="sm" autoFocus ariaLabel={`Note for ${port}`} value={text} maxLength={80} disabled={busy}
      placeholder="e.g. Living room TV" onChange={setText}
      onKeyDown={e => { if (e.key === "Escape" && !busy) onCancel(); if (e.key === "Enter") { e.preventDefault(); onSave(text.trim()) } }} />
    <Button size="sm" onClick={() => onSave(text.trim())} busy={busy}>Save</Button>
    <Button size="sm" variant="ghost" onClick={onCancel} disabled={busy}>Cancel</Button>
  </div>;
}
