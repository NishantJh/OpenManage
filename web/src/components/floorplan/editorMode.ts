import type { ImageCrop } from "../../types";
import type { Tool } from "./useDragEdit";

export type EditorMode = {
  tool: Tool;
  adjust: boolean;
  draft: ImageCrop | null;
};

/** Switch the active editor tool, exiting image adjust and crop modes. */
export function selectEditorTool(next: Tool): EditorMode {
  return { tool: next, adjust: false, draft: null };
}

/** Toggle image move/scale mode; enabling it returns to Select and clears any crop draft. */
export function setImageAdjustMode(state: EditorMode, next: boolean): EditorMode {
  return next ? { tool: "select", adjust: true, draft: null } : { ...state, adjust: false };
}

/** Enter image crop mode with an initial crop rectangle, leaving adjust mode and other tools. */
export function startImageCropMode(crop: ImageCrop): EditorMode {
  return { tool: "select", adjust: false, draft: { ...crop } };
}

/** Whether left-drag on the SVG should be reserved for editing instead of pan/zoom. */
export function isPanBlocked({
  adjust,
  cropping,
  editing,
  tool,
  canEdit,
  hitEditable,
}: {
  adjust: boolean;
  cropping: boolean;
  editing: boolean;
  tool: Tool;
  canEdit: boolean;
  hitEditable: boolean;
}): boolean {
  return adjust || cropping || (editing && tool !== "select") || (canEdit && hitEditable);
}

/** Whether pointerdown on the floor-plan image itself should start dragging the image. */
export function canDragPlanImage({
  adjust,
  cropping,
  tool,
}: {
  adjust: boolean;
  cropping: boolean;
  tool: Tool;
}): boolean {
  return adjust && !cropping && tool === "select";
}
