import { useState } from "react";
import { Image as ImageIcon, LayoutTemplate, PencilRuler } from "lucide-react";
import { Button, Callout, Modal, Select, Stepper, TextInput, Toggle } from "../ui";
import type { Device, FloorPlan as Plan, FloorRoom } from "../../types";
import { FT } from "./geometry";
import { TEMPLATES, layoutRooms, suggestRoom, templateArea } from "./templates";
import { round1 } from "./units";
import type { Unit } from "./units";

type Step = "start" | "layout" | "aps" | "done";
type Choice = Record<string, { on: boolean; room: string }>;
const sqm = (v: number, u: Unit) => (u === "ft" ? v * FT * FT : v);

// A small picture of a template: its rooms to scale.
function Preview({ rooms }: { rooms: FloorRoom[] }) {
  const w = Math.max(...rooms.map((r) => r.x + r.w)),
    h = Math.max(...rooms.map((r) => r.y + r.h));
  return (
    <svg className="fp-tpl-prev" viewBox={`-0.2 -0.2 ${w + 0.4} ${h + 0.4}`} aria-hidden="true">
      {rooms.map((r, i) => (
        <rect
          key={r.id}
          x={r.x}
          y={r.y}
          width={r.w}
          height={r.h}
          className="fp-room"
          data-tint={i % 6}
        />
      ))}
    </svg>
  );
}

// Four steps: how to start, a layout and size, where the access points are, done. Nothing is saved until Finish.
export default function SetupWizard({
  devices,
  unit,
  hasRooms,
  onApply,
  onPicture,
  onEmpty,
  onFineTune,
  onClose,
}: {
  devices: Device[];
  unit: Unit;
  hasRooms: boolean;
  onApply: (p: Pick<Plan, "rooms" | "placements">) => void;
  onPicture: () => void;
  onEmpty: () => void;
  onFineTune: () => void;
  onClose: () => void;
}) {
  const [step, setStep] = useState<Step>("start"),
    [tplId, setTplId] = useState("b2"),
    tpl = TEMPLATES.find((t) => t.id === tplId)!;
  const base = templateArea(tpl),
    show = (m2: number) => String(round1(unit === "ft" ? m2 / (FT * FT) : m2));
  const [area, setArea] = useState<string | null>(null),
    areaText = area ?? show(base),
    target = Number(areaText);
  const k = target > 0 ? Math.sqrt(sqm(target, unit) / base) : 1,
    rooms = layoutRooms(tpl, Math.min(3, Math.max(0.4, k)));
  const [pick, setPick] = useState<Choice>({});
  const choose = (_id: string) =>
    setPick(
      Object.fromEntries(
        devices.map((d) => {
          const s = suggestRoom(d.name, rooms);
          return [d.id, { on: Boolean(s), room: s?.id ?? rooms[0].id }];
        }),
      ),
    );
  const steps = ["start", "layout", "aps", "done"] as Step[],
    at = steps.indexOf(step);
  const finish = () => {
    const placements = devices
      .filter((d) => pick[d.id]?.on)
      .map((d) => {
        const r = rooms.find((x) => x.id === pick[d.id].room)!;
        return { device_id: d.id, x: r.x + r.w / 2, y: r.y + r.h / 2 };
      });
    onApply({ rooms, placements });
    setStep("done");
  };
  return (
    <Modal
      wide
      title="Set up your map"
      subtitle="Takes about two minutes. Nothing is saved until you press Finish."
      onClose={onClose}
    >
      <Stepper
        steps={[["Start"], ["Layout"], ["Access points"], ["Done"]].map(([label], i) => ({
          label,
          state: i < at ? "done" : i === at ? "current" : "next",
        }))}
      />
      {step === "start" && (
        <div className="fp-wiz-opts">
          <Button variant="tile" onClick={() => setStep("layout")}>
            <LayoutTemplate size={22} />
            <b>Pick a layout</b>
            <span>Start from a typical home or office.</span>
          </Button>
          <Button variant="tile" onClick={onPicture}>
            <ImageIcon size={22} />
            <b>Upload a floor plan picture</b>
            <span>Trace your rooms over a picture.</span>
          </Button>
          <Button variant="tile" onClick={onEmpty}>
            <PencilRuler size={22} />
            <b>Start empty</b>
            <span>Draw every room yourself.</span>
          </Button>
        </div>
      )}
      {step === "layout" && (
        <>
          {hasRooms && (
            <Callout tone="warn">
              This replaces your current rooms. Access points are placed again in the next step.
            </Callout>
          )}
          <div className="fp-wiz-opts" role="radiogroup" aria-label="Layout">
            {TEMPLATES.map((t) => (
              <Button
                key={t.id}
                variant="tile"
                active={t.id === tplId}
                ariaPressed={t.id === tplId}
                onClick={() => {
                  setTplId(t.id);
                  setArea(null);
                }}
              >
                <Preview rooms={layoutRooms(t)} />
                <b>{t.label}</b>
                <span>{t.rooms.length} rooms</span>
              </Button>
            ))}
          </div>
          <TextInput
            label={"Your home is about (" + (unit === "ft" ? "ft²" : "m²") + ")"}
            type="number"
            inputMode="decimal"
            min={1}
            value={areaText}
            onChange={setArea}
          />
          <div className="fp-wiz-nav">
            <Button variant="secondary" onClick={() => setStep("start")}>
              Back
            </Button>
            <Button
              variant="primary"
              disabled={!(target > 0)}
              onClick={() => {
                choose(tplId);
                setStep("aps");
              }}
            >
              Next
            </Button>
          </div>
        </>
      )}
      {step === "aps" && (
        <>
          <p className="fp-note">
            Where are your access points? A device named after a room is placed in it. You can move
            them later.
          </p>
          {devices.length === 0 ? (
            <Callout>
              No devices are enrolled yet. Add them from Devices, then place them here.
            </Callout>
          ) : (
            <div className="fp-wiz-aps">
              {devices.map((d) => (
                <div key={d.id} className="fp-wiz-ap">
                  <Toggle
                    label={d.name}
                    checked={pick[d.id]?.on ?? false}
                    onChange={(on) => setPick((p) => ({ ...p, [d.id]: { ...p[d.id], on } }))}
                  />
                  <Select
                    size="sm"
                    ariaLabel={"Room of " + d.name}
                    disabled={!pick[d.id]?.on}
                    value={pick[d.id]?.room ?? rooms[0].id}
                    onChange={(room) => setPick((p) => ({ ...p, [d.id]: { ...p[d.id], room } }))}
                    options={rooms.map((r) => ({ value: r.id, label: r.name }))}
                  />
                </div>
              ))}
            </div>
          )}
          <div className="fp-wiz-nav">
            <Button variant="secondary" onClick={() => setStep("layout")}>
              Back
            </Button>
            <Button variant="primary" onClick={finish}>
              Finish
            </Button>
          </div>
        </>
      )}
      {step === "done" && (
        <>
          <Callout tone="ok" title="Your map is ready.">
            Devices appear as they connect.
          </Callout>
          <div className="fp-wiz-nav">
            <Button variant="secondary" onClick={onFineTune}>
              Fine-tune rooms
            </Button>
            <Button variant="primary" onClick={onClose}>
              View map
            </Button>
          </div>
        </>
      )}
    </Modal>
  );
}
