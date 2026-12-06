// Browser guard: a user can place a device on the Map through the UI (demo build, no device needed).
// Usage: (cd web && VITE_DEMO=1 npx vite --port 5199) ; node scripts/ui-map-place-test.mjs http://localhost:5199
import { createRequire } from "node:module";
import assert from "node:assert/strict";
const base = process.argv[2] || "http://localhost:5199";
const { chromium } = createRequire(process.cwd() + "/")("playwright");
const b = await chromium.launch({ executablePath: process.env.OPENMANAGE_UI_CHROMIUM || undefined });
for (const [w, h] of [[1440, 900], [390, 844]]) {
  const p = await b.newPage({ viewport: { width: w, height: h } });
  await p.goto(base + "/map");
  // Findable without Edit map: the unplaced notice offers Place on map.
  await p.getByRole("button", { name: "Place on map" }).waitFor({ timeout: 10000 });
  await p.getByRole("button", { name: "Place on map" }).click();
  if (w < 600) await p.getByRole("button", { name: /Edit anyway/ }).click();
  await p.getByRole("button", { name: /Add access point/ }).click();
  await p.getByRole("menuitem", { name: "Garage AP" }).click();
  await p.getByText("In Living room").waitFor({ timeout: 5000 });
  assert.equal(await p.getByRole("button", { name: /Add access point/ }).count(), 1);
  console.log("ok", w);
  await p.close();
}
await b.close();
