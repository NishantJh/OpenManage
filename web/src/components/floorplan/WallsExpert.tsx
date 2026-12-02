import { useState } from "react";
import { Button, Field, Select, Table, TextInput } from "../ui";
import type { LossOverride, MapFloor, ReachFit } from "../../types";
import ReadAPSignals from "./ReadAPSignals";
import { DEFAULT_LOSS, SLAB_LOSS, wallChoices } from "./geometry";

const rows: { key: string; label: string }[] = [
  ...wallChoices.filter((c) => c.value !== "open").map((c) => ({ key: c.value, label: c.label })),
  { key: "door:wood", label: "Wood door (shut)" },
  { key: "door:solid_wood", label: "Heavy wood door (shut)" },
  { key: "door:glass", label: "Glass door (shut)" },
  { key: "door:metal", label: "Metal or fire door (shut)" },
];

// One plain sentence about how well the estimate matches the building.
export function fitText(fit?: ReachFit): string {
  if (!fit || fit.level === "typical" || fit.points === 0) return "Using typical values.";
  const n = fit.points + (fit.points === 1 ? " reading" : " readings");
  return fit.level === "p0"
    ? `Checked against ${n}. Signal strength nudged.`
    : `Checked against ${n}, typical error ${Math.round(fit.rmse_db)} dB.`;
}

// Expert part of the Walls tab (WD3, WD5, WD6): how well the estimate fits, the loss table, and the floors between storeys.
export default function WallsExpert({
  fit,
  overrides,
  onOverrides,
  floors,
  onSlab,
  canEdit,
  placed = 0,
  nameOf = () => "",
  onRead,
}: {
  fit?: ReachFit;
  overrides?: Record<string, LossOverride>;
  onOverrides: (next: Record<string, LossOverride> | undefined) => void;
  floors: MapFloor[];
  onSlab: (id: string, slab: "concrete" | "wood") => void;
  canEdit: boolean;
  placed?: number;
  nameOf?: (id: string) => string;
  onRead?: () => void;
}) {
  const [draft, setDraft] = useState<Record<string, string>>({});
  const value = (key: string, band: 0 | 1) => {
    const d = draft[key + band];
    if (d !== undefined) return d;
    const o = overrides?.[key];
    return String(o ? (band === 0 ? o.l24 : o.l5) : DEFAULT_LOSS[key][band]);
  };
  function commit(key: string, band: 0 | 1) {
    const raw = draft[key + band];
    if (raw === undefined) return;
    const next = { ...draft };
    delete next[key + band];
    setDraft(next);
    const v = Number(raw);
    if (!Number.isFinite(v)) return;
    const cur = overrides?.[key] ?? { l24: DEFAULT_LOSS[key][0], l5: DEFAULT_LOSS[key][1] };
    const clamped = Math.min(40, Math.max(0, v));
    const upd: LossOverride = band === 0 ? { ...cur, l24: clamped } : { ...cur, l5: clamped };
    const out = { ...(overrides ?? {}) };
    if (upd.l24 === DEFAULT_LOSS[key][0] && upd.l5 === DEFAULT_LOSS[key][1]) delete out[key];
    else out[key] = upd;
    onOverrides(Object.keys(out).length ? out : undefined);
  }
  const lower = floors.slice(0, -1);
  return (
    <div className="fp-walls-expert" aria-label="Expert wall settings">
      <b>Fit to your building</b>
      <p className="fp-note">{fitText(fit)}</p>
      {fit && fit.level !== "typical" && (
        <p className="fp-note fp-fit-numbers">
          Signal at 1 m {fit.p0} dBm · fade rate n {fit.n} · wall scale k {fit.k} · error{" "}
          {fit.rmse_db} dB
        </p>
      )}
      {onRead && (
        <ReadAPSignals placed={placed} nameOf={nameOf} canEdit={canEdit} onDone={onRead} />
      )}
      <b>Loss per wall (dB)</b>
      <Table className="fp-loss-table">
        <thead>
          <tr>
            <th scope="col">Material</th>
            <th scope="col">2.4 GHz</th>
            <th scope="col">5 GHz</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.key}>
              <th scope="row">{r.label}</th>
              {([0, 1] as const).map((band) => (
                <td key={band}>
                  <TextInput
                    type="number"
                    size="sm"
                    min={0}
                    max={40}
                    step={1}
                    ariaLabel={`${r.label} loss at ${band === 0 ? "2.4" : "5"} GHz`}
                    disabled={!canEdit}
                    value={value(r.key, band)}
                    onChange={(v) => setDraft({ ...draft, [r.key + band]: v })}
                    onBlur={() => commit(r.key, band)}
                  />
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </Table>
      {overrides && canEdit && (
        <Button variant="secondary" onClick={() => onOverrides(undefined)}>
          Use typical values
        </Button>
      )}
      {lower.length > 0 && (
        <>
          <b>Floors between storeys</b>
          {lower.map((f, i) => (
            <Field
              key={f.id}
              label={`${f.name} to ${floors[i + 1].name}`}
              help={`Concrete about ${SLAB_LOSS.concrete[0]} / ${SLAB_LOSS.concrete[1]} dB, wood about ${SLAB_LOSS.wood[0]} / ${SLAB_LOSS.wood[1]} dB (2.4 / 5 GHz).`}
            >
              <Select<"concrete" | "wood">
                value={f.slab ?? "concrete"}
                onChange={(v) => onSlab(f.id, v)}
                disabled={!canEdit}
                options={[
                  { value: "concrete", label: "Concrete slab" },
                  { value: "wood", label: "Wood floor" },
                ]}
                ariaLabel={`Floor between ${f.name} and ${floors[i + 1].name}`}
              />
            </Field>
          ))}
        </>
      )}
    </div>
  );
}
