// Reads `npm audit --json` output (file argument) and fails on high or critical advisories
// that are not in the allowlist below. Each allowlisted ID needs a reason and a removal condition.
import { readFileSync } from "node:fs";

const allow = new Map([
  // TODO remove once a patched picomatch ships: ReDoS in extglobs, no fixed version on
  // 2026-11-17. Only reached through vite/vitest (build and test time), never in the app.
  ["GHSA-fc5q-39xc-vjpf", "picomatch ReDoS, dev tooling only, no patch yet"],
]);

const report = JSON.parse(readFileSync(process.argv[2], "utf8"));
const bad = new Map();
for (const [name, v] of Object.entries(report.vulnerabilities ?? {})) {
  for (const via of v.via ?? []) {
    if (typeof via !== "object" || !["high", "critical"].includes(via.severity)) continue;
    const id = (via.url ?? "").split("/").pop();
    if (allow.has(id)) continue;
    bad.set(id || name, `${name}: ${via.title ?? "vulnerability"} (${via.url ?? "no advisory url"})`);
  }
}
for (const id of allow.keys()) console.log(`allowed: ${id} (${allow.get(id)})`);
if (bad.size) {
  console.error("Unallowed high or critical advisories:");
  for (const line of bad.values()) console.error("  " + line);
  process.exit(1);
}
console.log("npm audit gate: OK");
