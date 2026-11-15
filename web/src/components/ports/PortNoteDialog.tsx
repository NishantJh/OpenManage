import { useState } from "react";
import { Button, Callout, Modal, TextInput } from "../ui";

// Editor for one port's note. Keeps its own text; the card owns saving. Empty text removes
// the note. The note is display metadata only, so nothing is sent to the device.
export default function PortNoteDialog({
  port,
  initial,
  busy,
  error,
  onSave,
  onCancel,
}: {
  port: string;
  initial: string;
  busy: boolean;
  error?: string;
  onSave: (text: string) => void;
  onCancel: () => void;
}) {
  const [text, setText] = useState(initial);
  const removing = !text.trim() && Boolean(initial);
  const unchanged = text.trim() === initial.trim();
  const close = () => {
    if (!busy) onCancel();
  };
  return (
    <Modal title="Name this port" subtitle={<code>{port}</code>} onClose={close}>
      <form
        className="port-note-form"
        onSubmit={(e) => {
          e.preventDefault();
          if (!busy && !unchanged) onSave(text.trim());
        }}
      >
        <TextInput
          label="What is plugged into this port?"
          placeholder="e.g. Living room TV"
          maxLength={80}
          value={text}
          onChange={setText}
          disabled={busy}
          help="Shown on the port card. Nothing is sent to the device."
        />
        {error && <Callout tone="error">{error}</Callout>}
        <div className="port-note-actions">
          <Button
            variant={removing ? "danger" : "primary"}
            type="submit"
            busy={busy}
            disabled={unchanged}
          >
            {removing ? "Remove note" : "Save note"}
          </Button>
          <Button variant="ghost" onClick={close} disabled={busy}>
            Cancel
          </Button>
        </div>
      </form>
    </Modal>
  );
}
