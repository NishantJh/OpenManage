import {
  DoorOpen,
  Minus,
  Image as ImageIcon,
  CornerDownRight,
  MousePointer2,
  Redo2,
  Square,
  Undo2,
  Wifi,
} from "lucide-react";
import { Button, Menu, Segmented } from "../ui";
import type { Device } from "../../types";
import type { SaveStatus } from "./usePlan";
import type { Tool } from "./useDragEdit";
import type { Unit } from "./units";

// The toolbar of the map editor: tools, Undo/Redo, units and the save status. Changes save by themselves.
export default function EditorToolbar({
  tool,
  setTool,
  canUndo,
  canRedo,
  undo,
  redo,
  unit,
  setUnit,
  status,
  dirty,
  retry,
  done,
  unplaced,
  placeDevice,
  addLRoom,
  showPicture,
}: {
  tool: Tool;
  setTool: (t: Tool) => void;
  canUndo: boolean;
  canRedo: boolean;
  undo: () => void;
  redo: () => void;
  unit: Unit;
  setUnit: (u: Unit) => void;
  status: SaveStatus;
  dirty: boolean;
  retry: () => void;
  done: () => void;
  unplaced: Device[];
  placeDevice: (id: string) => void;
  addLRoom: () => void;
  showPicture: () => void;
}) {
  const text =
    status === "error"
      ? "Could not save"
      : status === "saving" || dirty
        ? "Saving…"
        : "All changes saved";
  return (
    <div className="fp-toolbar fp-editor" role="toolbar" aria-label="Map editor">
      <div className="fp-tools">
        <Button
          variant="secondary"
          active={tool === "select"}
          ariaPressed={tool === "select"}
          title="Select and move (V)"
          onClick={() => setTool("select")}
          icon={<MousePointer2 size={15} />}
        >
          Select
        </Button>
        <Button
          variant="secondary"
          active={tool === "draw"}
          ariaPressed={tool === "draw"}
          title="Drag on the map to draw a room (R)"
          onClick={() => setTool("draw")}
          icon={<Square size={15} />}
        >
          Draw room
        </Button>
        <Button
          variant="secondary"
          title="Add an L-shaped room; drag its two parts to reshape it"
          onClick={addLRoom}
          icon={<CornerDownRight size={15} />}
        >
          L-shaped room
        </Button>
        <Button
          variant="secondary"
          active={tool === "door"}
          ariaPressed={tool === "door"}
          title="Click a wall to place a door (D)"
          onClick={() => setTool("door")}
          icon={<DoorOpen size={15} />}
        >
          Door
        </Button>
        <Button
          variant="secondary"
          active={tool === "wall"}
          ariaPressed={tool === "wall"}
          title="Drag to draw a wall that is not a room edge (W)"
          onClick={() => setTool("wall")}
          icon={<Minus size={15} />}
        >
          Wall
        </Button>
        <Menu
          label="Add access point"
          icon={<Wifi size={15} />}
          items={
            unplaced.length
              ? unplaced.map((d) => ({
                  label: d.wifi_absent ? d.name + " (no Wi-Fi)" : d.name,
                  onSelect: () => placeDevice(d.id),
                }))
              : [{ label: "All devices are on the map", onSelect: () => {}, disabled: true }]
          }
        />
        <Button
          variant="secondary"
          title="Upload, crop, scale or remove the plan picture"
          onClick={showPicture}
          icon={<ImageIcon size={15} />}
        >
          Picture
        </Button>
        <Button
          variant="icon"
          ariaLabel="Undo"
          title="Undo (Ctrl+Z)"
          disabled={!canUndo}
          onClick={undo}
          icon={<Undo2 size={16} />}
        />
        <Button
          variant="icon"
          ariaLabel="Redo"
          title="Redo (Ctrl+Shift+Z)"
          disabled={!canRedo}
          onClick={redo}
          icon={<Redo2 size={16} />}
        />
      </div>
      <div className="fp-tools">
        <Segmented
          label="Units"
          value={unit}
          onChange={(v) => setUnit(v as Unit)}
          options={[
            { value: "m", label: "m" },
            { value: "ft", label: "ft" },
          ]}
        />
        <span className={"fp-save-status" + (status === "error" ? " err" : "")} role="status">
          {text}
          {status === "error" && (
            <>
              {" "}
              ·{" "}
              <Button variant="link" onClick={retry}>
                Retry
              </Button>
            </>
          )}
        </span>
        <Button variant="primary" onClick={done}>
          Done
        </Button>
      </div>
    </div>
  );
}
