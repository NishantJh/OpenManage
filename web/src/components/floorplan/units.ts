import { FT } from "./geometry";

// Plans are stored in metres. People pick metres or feet; the choice is remembered per browser,
// and starts from the browser language (US English: feet, everything else: metres).
export type Unit = "m" | "ft";
const KEY = "om_units";
export function defaultUnit(): Unit {
  try {
    const s = localStorage.getItem(KEY);
    if (s === "m" || s === "ft") return s;
  } catch {
    /* private mode */
  }
  return (navigator.language || "").toLowerCase() === "en-us" ? "ft" : "m";
}
export function saveUnit(u: Unit) {
  try {
    localStorage.setItem(KEY, u);
  } catch {
    /* private mode */
  }
}
export const fromMetres = (m: number, u: Unit) => (u === "ft" ? m / FT : m);
export const toMetres = (v: number, u: Unit) => (u === "ft" ? v * FT : v);
export const round1 = (v: number) => Math.round(v * 10) / 10;
export const lenText = (m: number, u: Unit) => round1(fromMetres(m, u)) + " " + u;
// Area of w x h metres in the chosen unit, one decimal ("14.7 m²").
export const areaText = (w: number, h: number, u: Unit) =>
  round1(u === "ft" ? (w * h) / (FT * FT) : w * h) + (u === "ft" ? " ft²" : " m²");
// Round lengths a scale bar can show.
export const scaleChoices = (u: Unit) =>
  u === "ft" ? [100, 50, 20, 10, 5, 2, 1] : [50, 20, 10, 5, 2, 1];
