// Duplicate selector report (W5). Read-only: lists every selector written in both
// web/src/styles.css (base, loaded first) and web/src/theme.css (later visual layer) and says
// whether the earlier copy can be dropped without changing the cascade.
// Usage: node scripts/ui-css-dupes.mjs [--json]
// SAFE = one copy per file, both top level or in the same at-rule, every property of the earlier
//   copy is set again by the later copy (same or higher importance, same property name), and no rule
//   between them could match the same element and set one of those properties. Dropping the earlier copy (only that selector, when the rule is a
//   selector list) then leaves the cascade result unchanged.
// RISK = everything else, and every name in KEEP (base element and shell rules, never merged).
// Needs `postcss` from web/node_modules (`cd web && npm ci`).
import { createRequire } from "node:module";
import { readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const postcss = createRequire(resolve(root, "web/package.json"))("postcss");
const BASE = "web/src/styles.css";
const LATER = "web/src/theme.css";
// Never merged, even when they look safe (decision W5 option c).
const KEEP = new Set(
  "* body a h1 h2 h3 table td summary label textarea warning error notice topbar sidebar mobile-nav".split(
    " ",
  ),
);

// Cascade-ordered rules of one file; keyframe steps are not selectors.
function rulesOf(rel) {
  const out = [];
  postcss.parse(readFileSync(resolve(root, rel), "utf8")).walkRules((r) => {
    if (r.parent.type === "atrule" && /keyframes$/.test(r.parent.name)) return;
    const ctx = [];
    for (let p = r.parent; p && p.type === "atrule"; p = p.parent)
      ctx.unshift(`@${p.name} ${p.params}`);
    const decls = new Map();
    r.each((d) => {
      if (d.type === "decl")
        decls.set(d.prop, { value: d.value, important: !!d.important });
    });
    out.push({
      file: rel,
      line: r.source.start.line,
      ctx: ctx.join(" | "),
      selectors: r.selectors.map((s) => s.trim()),
      decls,
    });
  });
  return out;
}

const names = (sel) =>
  [...sel.matchAll(/[.#]?-?[_a-zA-Z*][\w-]*|\*/g)].map((m) =>
    m[0].replace(/^[.#]/, ""),
  );
const lastCompound = (sel) => sel.split(/\s*[>+~\s]\s*/).pop();
const simples = (sel) =>
  lastCompound(sel).match(/[.#]?-?[_a-zA-Z][\w-]*|\*/g) ?? [];

const base = rulesOf(BASE);
const later = rulesOf(LATER);
const all = [...base, ...later];
const bySel = new Map();
for (const r of all)
  for (const s of r.selectors)
    (bySel.get(s) ?? bySel.set(s, []).get(s)).push(r);

const report = [];
for (const [sel, rules] of bySel) {
  const a = rules.filter((r) => r.file === BASE);
  const b = rules.filter((r) => r.file === LATER);
  if (!a.length || !b.length) continue;
  const why = [];
  const hit = names(sel).find((n) => KEEP.has(n));
  if (hit) why.push(`protected name "${hit}"`);
  if (a.length > 1 || b.length > 1)
    why.push(`${a.length}x in styles.css, ${b.length}x in theme.css`);
  const [e, l] = [a[0], b[b.length - 1]];
  if (e.ctx !== l.ctx)
    why.push(`different media/at-rule ("${e.ctx}" vs "${l.ctx}")`);
  const conflicts = [];
  for (const [p, v] of e.decls) {
    const w = l.decls.get(p);
    if (w && (w.value !== v.value || w.important !== v.important))
      conflicts.push(p);
  }
  const notOverridden = [...e.decls]
    .filter(([p, v]) => {
      const w = l.decls.get(p);
      return !w || (v.important && !w.important);
    })
    .map(([p]) => p);
  if (notOverridden.length)
    why.push(`earlier-only properties: ${notOverridden.join(", ")}`);
  if (!why.length) {
    const from = all.indexOf(e);
    const to = all.indexOf(l);
    const mine = new Set(simples(sel));
    const touch = all
      .slice(from + 1, to)
      .find(
        (r) =>
          r.ctx === e.ctx &&
          r.selectors.some(
            (s) =>
              simples(s).length &&
              [...mine].every((x) => simples(s).includes(x)),
          ) &&
          [...e.decls.keys()].some((p) => r.decls.has(p)),
      );
    if (touch)
      why.push(
        `between rule ${touch.file.replace("web/src/", "")}:${touch.line} sets the same property`,
      );
  }
  report.push({
    selector: sel,
    earlier: `${BASE}:${e.line}`,
    later: `${LATER}:${l.line}`,
    conflict: conflicts.length ? conflicts : false,
    class: why.length ? "RISK" : "SAFE",
    why: why.join("; "),
  });
}

if (process.argv.includes("--json")) {
  console.log(JSON.stringify(report, null, 2));
} else {
  for (const r of report)
    console.log(
      `${r.class.padEnd(4)}  ${r.selector}  ${r.earlier} -> ${r.later}  conflict: ${r.conflict ? r.conflict.join(",") : "no"}${r.why ? `  (${r.why})` : ""}`,
    );
  const safe = report.filter((r) => r.class === "SAFE").length;
  console.log(
    `\n${report.length} duplicate selectors: ${safe} SAFE, ${report.length - safe} RISK.`,
  );
}
