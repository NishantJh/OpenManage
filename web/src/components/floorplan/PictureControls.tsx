import { Check, Crop, Image as ImageIcon, Move, Trash2, Upload } from "lucide-react";
import { Button } from "../ui";
import type { FloorPlan as Plan } from "../../types";
import SizeInput from "./SizeInput";
import type { Unit } from "./units";

// Upload, crop, move/scale and remove the plan picture.
export default function PictureControls({
  unit,
  plan,
  imgBusy,
  uploadImage,
  cropping,
  applyCrop,
  setDraft,
  canEdit,
  startCrop,
  change,
  latch,
  adjust,
  setAdjust,
  removeImage,
}: {
  unit: Unit;
  plan: Plan;
  imgBusy: boolean;
  uploadImage: (f: File) => Promise<void>;
  cropping: boolean;
  applyCrop: () => void;
  setDraft: (d: null) => void;
  canEdit: boolean;
  startCrop: () => void;
  change: (p: Plan) => void;
  latch: (p: Plan) => Plan;
  adjust: boolean;
  setAdjust: (v: boolean) => void;
  removeImage: () => Promise<void>;
}) {
  return (
    <div className="fp-image-row">
      <span className="fp-image-title">
        <ImageIcon size={14} /> Plan image
      </span>
      <label className={"secondary fp-file" + (imgBusy ? " disabled" : "")}>
        <Upload size={14} /> {plan.image ? "Replace image" : "Upload image"}
        <input
          type="file"
          accept="image/png,image/jpeg"
          disabled={imgBusy}
          aria-label="Upload plan image"
          onChange={(e) => {
            const f = e.target.files?.[0];
            e.target.value = "";
            if (f) void uploadImage(f);
          }}
        />
      </label>
      {plan.image && (
        <>
          {cropping ? (
            <>
              <Button variant="primary" onClick={applyCrop}>
                <Check size={14} /> Apply crop
              </Button>
              <Button variant="secondary" onClick={() => setDraft(null)}>
                Cancel crop
              </Button>
            </>
          ) : (
            canEdit && (
              <>
                <Button variant="secondary" onClick={startCrop}>
                  <Crop size={14} /> Crop image
                </Button>
                <Button
                  variant="secondary"
                  onClick={() => change(latch({ ...plan }))}
                  title="Move the picture, rooms and access points to the top-left corner of the canvas"
                >
                  Snap to corner
                </Button>
              </>
            )
          )}
          <Button
            variant="secondary"
            active={adjust}
            ariaPressed={adjust}
            disabled={cropping}
            onClick={() => setAdjust(!adjust)}
          >
            <Move size={14} /> {adjust ? "Done adjusting" : "Move and scale"}
          </Button>
          <span className="fp-image-width">
            Width ({unit})
            <SizeInput
              unit={unit}
              label="Plan image width"
              minM={1}
              value={plan.image.width_m}
              onCommit={(w) => change({ ...plan, image: { ...plan.image!, width_m: w } })}
            />
          </span>
          <Button
            variant="secondary"
            ariaLabel="Remove plan image"
            title="Remove the picture only; rooms and access points stay"
            disabled={imgBusy}
            onClick={() => void removeImage()}
          >
            <Trash2 size={14} /> Remove image
          </Button>
        </>
      )}
      <small>
        PNG or JPEG, up to 5 MB. Set the width of the whole picture (or drag its corner) so it
        matches your real rooms.
      </small>
    </div>
  );
}
