import { createContext, useContext, useState, type DragEvent, type HTMLAttributes } from "react";
import { Move } from "lucide-react";
import { canDropOn, canMove } from "../../infraMove";
import type { InfraModel } from "../../infraModel";
import { Button } from "../ui";

// Pick-and-drop state shared by Board and Tree. Cards drag, plugs and switch or access-point
// cards accept. Everything also works from the Move button, so phones and keyboards can fix a
// wrong connection too.
export type Dnd = {
  canEdit: boolean;
  dragId: string | null;
  overId: string | null;
  start: (id: string) => void;
  end: () => void;
  over: (id: string | null) => void;
  drop: (targetId: string) => void;
  ask: (id: string) => void;
};

export const DndContext = createContext<Dnd | null>(null);

export function useDndState(
  move: (dragId: string, targetId: string) => void,
  ask: (id: string) => void,
  canEdit: boolean,
): Dnd {
  const [dragId, setDragId] = useState<string | null>(null);
  const [overId, setOverId] = useState<string | null>(null);
  return {
    canEdit,
    dragId,
    overId,
    start: setDragId,
    end: () => {
      setDragId(null);
      setOverId(null);
    },
    over: setOverId,
    drop: (targetId) => {
      if (dragId) move(dragId, targetId);
      setDragId(null);
      setOverId(null);
    },
    ask,
  };
}

export function useDnd() {
  return useContext(DndContext);
}

export function dragProps(
  d: Dnd | null,
  model: InfraModel,
  id: string,
): HTMLAttributes<HTMLElement> {
  if (!d?.canEdit || !canMove(model, id)) return {};
  return {
    draggable: true,
    onDragStart: (e: DragEvent) => {
      e.dataTransfer.setData("text/plain", id);
      e.dataTransfer.effectAllowed = "move";
      d.start(id);
    },
    onDragEnd: d.end,
  };
}

export function dropProps(
  d: Dnd | null,
  model: InfraModel,
  id: string,
): HTMLAttributes<HTMLElement> {
  if (!d?.canEdit || !d.dragId || !canDropOn(model, d.dragId, id)) return {};
  return {
    onDragOver: (e: DragEvent) => {
      e.preventDefault();
      e.stopPropagation();
      e.dataTransfer.dropEffect = "move";
      if (d.overId !== id) d.over(id);
    },
    onDragLeave: () => d.over(null),
    onDrop: (e: DragEvent) => {
      e.preventDefault();
      e.stopPropagation();
      d.drop(id);
    },
  };
}

// Class names that show what is being dragged and where it may land.
export function dndClass(d: Dnd | null, model: InfraModel, id: string) {
  if (!d?.dragId) return "";
  if (d.dragId === id) return " is-drag";
  if (!canDropOn(model, d.dragId, id)) return "";
  return d.overId === id ? " is-drop is-over" : " is-drop";
}

export function MoveButton({ id, title, model }: { id: string; title: string; model: InfraModel }) {
  const d = useDnd();
  if (!d?.canEdit || !canMove(model, id)) return null;
  return (
    <Button
      size="sm"
      variant="icon"
      ariaLabel={`Move ${title}`}
      title="Move to another port"
      icon={<Move size={14} />}
      onClick={() => d.ask(id)}
    />
  );
}
