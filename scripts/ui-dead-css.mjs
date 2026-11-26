// Dead CSS report (UX15). Read-only: lists class selectors in the three global style sheets that
// no web/src/**/*.{ts,tsx} string mentions. It never edits a file.
// Usage: node scripts/ui-dead-css.mjs [--json]
// A class counts as used when a string literal contains it as a whole token, or when a
// template-literal prefix builds it (`` `ui-pill ui-pill-${tone}` `` keeps every `ui-pill-*`).
// "Only via a prefix" classes are listed separately so a dynamic name is never removed by mistake.
import { readFileSync, readdirSync, statSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const cssFiles = [
  "web/src/styles.css",
  "web/src/theme.css",
  "web/src/settings.css",
  "web/src/components/ui/parts.css",
  "web/src/components/ui/motion.css",
];
const sourceRoot = resolve(root, "web/src");
// Documented classes that no .ts/.tsx string names (docs/ui.md motion kit). One per line:
// `name reason`; `#` starts a comment. Allow-listed names are never reported.
const allow = new Set(
  readFileSync(resolve(root, "scripts/ui-dead-css.allow"), "utf8")
    .split("\n")
    .map((l) => l.replace(/#.*/, "").trim().split(/\s+/)[0])
    .filter(Boolean),
);
const asJson = process.argv.includes("--json");

// --- CSS: class selectors with their line numbers -------------------------------------------
// Comments are blanked out (keeping newlines) so a class named in prose never counts.
function stripComments(text) {
  return text.replace(/\/\*[\s\S]*?\*\//g, (block) =>
    block.replace(/[^\n]/g, ""),
  );
}

function classSelectors(text) {
  const clean = stripComments(text);
  const found = [];
  let line = 1;
  let prelude = "";
  let preludeLine = 1;
  for (let i = 0; i < clean.length; i++) {
    const ch = clean[i];
    if (ch === "\n") line++;
    if (ch === "{") {
      const sel = prelude.trim();
      if (
        sel &&
        !sel.startsWith("@") &&
        !/^[0-9%]/.test(sel) &&
        !/^(from|to)$/.test(sel)
      ) {
        for (const m of sel.matchAll(/\.(-?[_a-zA-Z][\w-]*)/g)) {
          found.push({
            name: m[1],
            line:
              preludeLine + (sel.slice(0, m.index).match(/\n/g)?.length ?? 0),
          });
        }
      }
      prelude = "";
      continue;
    }
    if (ch === "}" || ch === ";") {
      prelude = "";
      continue;
    }
    if (!prelude.trim() && ch.trim()) preludeLine = line;
    prelude += ch;
  }
  return found;
}

// --- TS/TSX: every string literal, plus template-literal prefixes --------------------------
function sources(dir, out = []) {
  for (const entry of readdirSync(dir)) {
    const path = join(dir, entry);
    if (statSync(path).isDirectory()) sources(path, out);
    else if (/\.(ts|tsx)$/.test(entry)) out.push(path);
  }
  return out;
}

const tokens = new Set();
const prefixes = [];
for (const file of sources(sourceRoot)) {
  const text = readFileSync(file, "utf8");
  // Template literals: extract static words around interpolations and dynamic prefixes.
  for (const m of text.matchAll(/`((?:[^`\\]|\\.)*)`/g)) {
    const raw = m[1];
    const staticParts = raw.replace(/\$\{[^}]*\}/g, " ");
    for (const w of staticParts.split(/[^A-Za-z0-9_-]+/)) {
      if (w) tokens.add(w);
    }
    for (const pm of raw.matchAll(/([A-Za-z0-9_-]{2,}[-_])\$\{/g)) {
      prefixes.push(pm[1]);
    }
  }
  // Plain quoted strings (JSX attributes, arrays, ternaries).
  for (const m of text.matchAll(
    /"((?:[^"\\\n]|\\.)*)"|'((?:[^'\\\n]|\\.)*)'/g,
  )) {
    for (const w of (m[1] ?? m[2] ?? "").split(/[^A-Za-z0-9_-]+/))
      if (w) tokens.add(w);
  }
  // Concatenation: "fp-cov-" + verdict keeps every fp-cov-* class.
  for (const m of text.matchAll(/(["'])((?:[^"'\\\n]|\\.)*)\1\s*\+/g)) {
    const words = m[2]
      .trimEnd()
      .split(/[^A-Za-z0-9_-]+/)
      .filter(Boolean);
    const last = words[words.length - 1] ?? "";
    if (last.length >= 3 && /[-_]$/.test(last)) prefixes.push(last);
  }
}

// --- Report ---------------------------------------------------------------------------------
const files = [];
for (const rel of cssFiles) {
  const selectors = classSelectors(readFileSync(resolve(root, rel), "utf8"));
  const seen = new Set();
  const unique = selectors.filter((s) =>
    seen.has(s.name) ? false : seen.add(s.name),
  );
  const dead = [];
  const dynamic = [];
  for (const s of unique) {
    if (tokens.has(s.name) || allow.has(s.name)) continue;
    const by = prefixes.find((p) => s.name.startsWith(p));
    if (by) dynamic.push({ ...s, prefix: by });
    else dead.push(s);
  }
  files.push({ file: rel, total: unique.length, dead, dynamic });
}

if (asJson) {
  console.log(JSON.stringify(files, null, 2));
} else {
  console.log(
    `Dead CSS report (read-only) - checked against web/src/**/*.{ts,tsx}\n`,
  );
  let deadTotal = 0;
  let dynamicTotal = 0;
  for (const f of files) {
    deadTotal += f.dead.length;
    dynamicTotal += f.dynamic.length;
    console.log(
      `${f.file}: ${f.total} class selectors, ${f.dead.length} unused`,
    );
    for (const s of f.dead)
      console.log(
        `  dead  ${f.file.replace(/^web\/src\//, "")}:${s.line} .${s.name}`,
      );
    for (const s of f.dynamic)
      console.log(
        `  prefix ${f.file.replace(/^web\/src\//, "")}:${s.line} .${s.name} (built by "${s.prefix}")`,
      );
  }
  console.log(
    `\n${deadTotal} unused class selectors, ${dynamicTotal} used through a template prefix.`,
  );
  console.log(
    "Remove only the 'dead' lines, after `grep -rn \"<name>\" web/` confirms no other file uses the name.",
  );
}
