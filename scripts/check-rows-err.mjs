#!/usr/bin/env node
// Scans cmd/openmanage/*.go (non-test files) for SQL `for <v>.Next()` loops that are
// not followed by `<v>.Err()` check (AUD-035). Exits 1 on any finding.
import fs from "node:fs";
import path from "node:path";

const dir = process.argv[2] || path.join(process.cwd(), "cmd", "openmanage");
const files = fs
  .readdirSync(dir)
  .filter((f) => f.endsWith(".go") && !f.endsWith("_test.go"))
  .sort();

const findings = [];

for (const f of files) {
  const full = path.join(dir, f);
  const lines = fs.readFileSync(full, "utf8").split(/\r?\n/);
  for (let i = 0; i < lines.length; i += 1) {
    const m = lines[i].match(/\bfor\s+(\w+)\.Next\(\)/);
    if (!m) continue;
    const v = m[1];
    // Skip reflect.MapIter loops (e.g. `iter := v.MapRange(); for iter.Next()`).
    const before = lines.slice(Math.max(0, i - 5), i).join("\n");
    if (new RegExp(`\\b${v}\\s*:=.*MapRange\\(`).test(before)) continue;

    let depth = 0;
    let started = false;
    let end = i;
    for (let j = i; j < lines.length; j += 1) {
      for (const ch of lines[j]) {
        if (ch === "{") {
          depth += 1;
          started = true;
        } else if (ch === "}") {
          depth -= 1;
        }
      }
      if (started && depth === 0) {
        end = j;
        break;
      }
    }
    const after = lines.slice(end + 1, Math.min(lines.length, end + 12)).join("\n");
    if (!new RegExp(`\\b${v}\\.Err\\(\\)`).test(after)) {
      findings.push(`${path.relative(process.cwd(), full)}:${i + 1} (${v}.Next() ends L${end + 1}): missing ${v}.Err()`);
    }
  }
}

if (findings.length > 0) {
  for (const line of findings) {
    console.error(line);
  }
  console.error(`check-rows-err: ${findings.length} loop(s) missing rows.Err()`);
  process.exit(1);
}

console.log(`check-rows-err: scanned ${files.length} Go file(s), 0 missing rows.Err()`);
