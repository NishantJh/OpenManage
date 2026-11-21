import { useEffect, useState } from "react";
import { Plus, Trash2 } from "lucide-react";
import { Button, Modal, Tabs, TextInput } from "../ui";
import type { MapFloor } from "../../types";

// Floor tabs in the Map header (UX10d follow-up). A plan with no floors list shows one Ground
// floor, so old plans open unchanged; adding the first floor keeps every existing room on Ground.
export default function FloorBar({
  floors,
  active,
  canManage,
  roomCount,
  onSelect,
  onAdd,
  onRename,
  onRemove,
}: {
  floors: MapFloor[];
  active: string;
  canManage: boolean;
  roomCount: (id: string) => number;
  onSelect: (id: string) => void;
  onAdd: () => void;
  onRename: (id: string, name: string) => void;
  onRemove: (id: string) => void;
}) {
  const [renaming, setRenaming] = useState(false);
  const [name, setName] = useState("");
  const floor = floors.find((f) => f.id === active);
  useEffect(() => setName(floor?.name ?? ""), [floor?.id, floor?.name]);
  return (
    <div className="fp-floor-bar">
      <Tabs
        label="Floors"
        value={active}
        onChange={onSelect}
        items={floors.map((f) => ({ key: f.id, label: f.name, count: roomCount(f.id) }))}
      />
      {canManage && (
        <div className="fp-floor-actions">
          {floors.length > 1 && floor && (
            <>
              <Button variant="ghost" size="sm" onClick={() => setRenaming(true)}>
                Rename floor
              </Button>
              <Button
                variant="ghost"
                size="sm"
                icon={<Trash2 size={14} />}
                onClick={() => onRemove(floor.id)}
              >
                Remove floor
              </Button>
            </>
          )}
          {floors.length < 6 && (
            <Button variant="secondary" size="sm" icon={<Plus size={14} />} onClick={onAdd}>
              Add floor
            </Button>
          )}
        </div>
      )}
      {renaming && floor && (
        <Modal
          title="Rename floor"
          subtitle="The name is only used on this page."
          onClose={() => setRenaming(false)}
          action={
            <Button variant="ghost" onClick={() => setRenaming(false)}>
              Close
            </Button>
          }
        >
          <TextInput
            label="Floor name"
            value={name}
            maxLength={60}
            autoFocus
            onChange={setName}
            onKeyDown={(e) => {
              if (e.key !== "Enter" || !name.trim()) return;
              onRename(floor.id, name.trim());
              setRenaming(false);
            }}
          />
          <div className="fp-floor-modal-actions">
            <Button
              variant="primary"
              disabled={!name.trim() || name.trim() === floor.name}
              onClick={() => {
                onRename(floor.id, name.trim());
                setRenaming(false);
              }}
            >
              Save name
            </Button>
          </div>
        </Modal>
      )}
    </div>
  );
}
