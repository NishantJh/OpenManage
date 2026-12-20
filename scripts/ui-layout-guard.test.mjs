// Layout rules self-test (run by CI inside the "UI layout guard" step):
//   NODE_PATH=<dir with playwright> node --test scripts/ui-layout-guard.test.mjs
// Every rule (g)-(n) gets a broken fixture that must fire and a clean fixture that must stay
// quiet; the existing layout rules (a)-(f) must also stay quiet on the clean fixtures. The
// mockup-map coverage check is covered with fixture maps.
import test from "node:test";
import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { consoleFinding, inspect, mapProblems } from "./ui-layout-rules.mjs";

const { chromium } = createRequire(process.cwd() + "/")("playwright");
const head =
  '<!doctype html><html><head><style>body{font:14px system-ui;margin:0;background:#fff}</style></head>';

async function findingsOf(browser, html, { width = 1440, title = null } = {}) {
  const ctx = await browser.newContext({ viewport: { width, height: 900 } });
  const page = await ctx.newPage();
  await page.setContent(head + "<body>" + html + "</body>");
  await page.waitForTimeout(120);
  const out = await page.evaluate(inspect, title);
  await ctx.close();
  return out;
}

// A clean page: one card, one primary, kit controls, a sentence that appears once.
const CLEAN = `
  <div class="ui-card" style="border:1px solid #ccc;padding:20px;width:520px">
    <h1>Fixture card</h1>
    <p>One short sentence about nothing in particular here.</p>
    <button class="ui-btn ui-btn-primary">Save the thing</button>
  </div>`;

let browser;
test.before(async () => {
  browser = await chromium.launch({ executablePath: process.env.OPENMANAGE_UI_CHROMIUM || undefined });
});
test.after(async () => {
  await browser.close();
});

test("clean fixture: no findings at all", async () => {
  const found = await findingsOf(browser, CLEAN);
  assert.deepEqual(found, []);
});

test("(g) one primary per card fires on a second primary", async () => {
  const bad = await findingsOf(
    browser,
    `<div class="ui-card" style="border:1px solid #ccc;padding:20px;width:520px">
      <button class="ui-btn ui-btn-primary">First action</button>
      <button class="ui-btn ui-btn-primary">Second action</button>
    </div>`,
  );
  assert.ok(bad.some((f) => f.startsWith("two primaries")), bad.join("; "));
  const clean = await findingsOf(
    browser,
    `<div class="ui-card" style="border:1px solid #ccc;padding:20px;width:520px">
      <button class="ui-btn ui-btn-primary">First action</button>
      <button class="ui-btn">Second action</button>
    </div>`,
  );
  assert.deepEqual(clean, []);
});

test("(h) raw controls outside the kit fire; kit controls stay quiet", async () => {
  const bad = await findingsOf(
    browser,
    `<button class="th-sort">Sort names now</button>
     <select class="raw"><option>a</option></select>
     <textarea class="raw"></textarea>
     <input type="file" />`,
  );
  assert.ok(bad.filter((f) => f.startsWith("raw control")).length >= 4, bad.join("; "));
  const clean = await findingsOf(
    browser,
    `<span class="ui-select-wrap"><select class="ui-select"><option>a</option></select></span>
     <textarea class="ui-textarea"></textarea>
     <button class="ui-btn">OK</button>`,
  );
  assert.deepEqual(clean, []);
});

test("(i) a card three levels deep fires; two levels stay quiet", async () => {
  const card = (inner, w) =>
    `<div class="ui-card" style="border:1px solid #ccc;padding:20px;width:${w}">${inner}</div>`;
  const bad = await findingsOf(
    browser,
    card(card(card("<p>Deep content that is quite long enough</p>", 440), 520), 640),
  );
  assert.ok(bad.some((f) => f.startsWith("card nested 3 deep")), bad.join("; "));
  const clean = await findingsOf(
    browser,
    card(card("<p>Second level content that is long enough</p>", 480), 640),
  );
  assert.deepEqual(clean, []);
});

test("(j) an h2 directly on the page root fires; inside a wrapper it stays quiet", async () => {
  const bad = await findingsOf(
    browser,
    `<section id="main-content"><h2>Loose heading outside any card</h2></section>`,
  );
  assert.ok(bad.some((f) => f.startsWith("h2 outside a card")), bad.join("; "));
  const clean = await findingsOf(
    browser,
    `<section id="main-content"><div><h2>Heading inside a wrapper</h2></div></section>`,
  );
  assert.deepEqual(clean, []);
});

test("(k) the same long sentence twice fires; different sentences stay quiet", async () => {
  const sentence = "This exact sentence is repeated on purpose for the guard test.";
  const bad = await findingsOf(browser, `<p>${sentence}</p><p>${sentence}</p>`);
  assert.ok(bad.some((f) => f.startsWith("sentence twice")), bad.join("; "));
  const clean = await findingsOf(
    browser,
    `<p>This exact sentence is repeated on purpose for the guard test.</p>
     <p>A different sentence entirely, also long enough to be counted.</p>`,
  );
  assert.deepEqual(clean, []);
});

test("(l) two tab rows on one page fire; one tab row stays quiet", async () => {
  const bad = await findingsOf(
    browser,
    `<div role="tablist"><button role="tab">First row</button></div>
     <div role="tablist"><button role="tab">Second row</button></div>`,
  );
  assert.ok(bad.some((f) => f.startsWith("two tab rows")), bad.join("; "));
  const clean = await findingsOf(
    browser,
    `<div class="ui-tabs" role="tablist"><button role="tab">Only row</button></div>`,
  );
  assert.deepEqual(clean, []);
});

test("(m) an interactive target under 44 px fires at 390; a 48 px one stays quiet", async () => {
  const bad = await findingsOf(
    browser,
    `<button class="ui-btn" style="width:30px;height:30px">Go</button>`,
    { width: 390 },
  );
  assert.ok(bad.some((f) => f.startsWith("small target")), bad.join("; "));
  const clean = await findingsOf(
    browser,
    `<button class="ui-btn" style="width:48px;height:48px">Go</button>`,
    { width: 390 },
  );
  assert.deepEqual(clean, []);
});

test("(r) a table clipped by its box fires; one that scrolls stays quiet", async () => {
  const table = `<table style="width:600px"><tr><td>wide</td></tr></table>`;
  const bad = await findingsOf(browser, `<div style="width:300px;overflow:hidden">${table}</div>`, { width: 390 });
  assert.ok(bad.some((f) => f.startsWith("table clipped")), bad.join("; "));
  const clean = await findingsOf(browser, `<div style="width:300px;overflow-x:auto">${table}</div>`, { width: 390 });
  assert.ok(!clean.some((f) => f.startsWith("table clipped")), clean.join("; "));
});

test("(n) the page h1 must name the sidebar item", async () => {
  const bad = await findingsOf(browser, `<h1>Something else entirely</h1>`, {
    title: "Fixture page",
  });
  assert.ok(bad.some((f) => f.startsWith("page title is not the sidebar name")), bad.join("; "));
  const missing = await findingsOf(browser, `<p>No heading at all in this fixture page.</p>`, {
    title: "Fixture page",
  });
  assert.ok(missing.some((f) => f.startsWith("no page title")), missing.join("; "));
  const clean = await findingsOf(browser, `<h1>Fixture page</h1>`, { title: "Fixture page" });
  assert.deepEqual(clean, []);
});

test("mockup map coverage: a missing or incomplete entry is a problem", () => {
  const routes = ["/", "/usage"];
  const bad = mapProblems(routes, { routes: { "/": { name: "Home", mockup: null } } });
  assert.equal(bad.length, 2, bad.join("; ")); // /usage missing + / missing the reason
  const good = mapProblems(routes, {
    routes: {
      "/": { name: "Home", mockup: "docs/mockups/ui-v3/home-light-1440.png" },
      "/usage": { name: "Usage", mockup: null, reason: "no mockup" },
    },
  });
  assert.deepEqual(good, []);
});

test("(o) side-by-side controls with different tops fire; aligned fields stay quiet", async () => {
  const field = (help) =>
    `<label class="f"><span class="l">Label</span><input class="ui-input" style="height:40px;width:200px">${help ? `<span>${help}</span>` : ""}</label>`;
  // Broken: a stretched grid item whose rows stretch, so the shorter field's label row grows.
  const css = `<style>.row{display:grid;grid-template-columns:1fr 1fr;gap:12px}.f{display:grid;gap:5px}.l{line-height:20px}</style>`;
  const bad = await findingsOf(browser, css + `<div class="row">${field("")}${field("Help text under it")}</div>`);
  assert.ok(bad.some((f) => f.startsWith("controls misaligned")), bad.join("; "));
  const fixed = css + `<style>.f{align-content:start}</style>`;
  const clean = await findingsOf(browser, fixed + `<div class="row">${field("")}${field("Help text under it")}</div>`);
  assert.ok(!clean.some((f) => f.startsWith("controls misaligned")), clean.join("; "));
});

test("(s) field labels and actions in a row line up; a wrapped field or label-line button fires", async () => {
  const css = `<style>
    .ui-controls-row{display:flex;gap:12px;align-items:flex-start}
    .ui-field{display:grid;gap:5px}
    .ui-field-label{line-height:20px}
    .ui-input{height:40px;width:160px;box-sizing:border-box;border:1px solid #ccc;padding:0}
    .ui-btn{height:38px;box-sizing:border-box;border:0;padding:0}
  </style>`;
  const field = (label) =>
    `<label class="ui-field"><span class="ui-field-label">${label}</span><input class="ui-input"></label>`;
  const clean = await findingsOf(
    browser,
    css +
      `<div class="ui-controls-row">${field("One")}${field("Two")}<button class="ui-btn" style="margin-top:25px">Save</button></div>`,
  );
  assert.ok(
    !clean.some((f) => f.startsWith("field labels misaligned") || f.startsWith("action misaligned")),
    clean.join("; "),
  );
  const bad = await findingsOf(
    browser,
    css +
      `<div class="ui-controls-row">${field("One")}<div style="margin-top:25px">${field("Two")}</div><button class="ui-btn" style="margin-top:25px">Save</button></div>`,
  );
  assert.ok(bad.some((f) => f.startsWith("field labels misaligned")), bad.join("; "));
  const badAction = await findingsOf(
    browser,
    css + `<div class="ui-controls-row">${field("One")}<button class="ui-btn">Save</button></div>`,
  );
  assert.ok(badAction.some((f) => f.startsWith("action misaligned")), badAction.join("; "));
});

test("(p) sibling blocks must stack with the page gap; tile grids use it too", async () => {
  const css = `<style>:root{--page-gap:20px}.w{width:520px}.c{border:1px solid #ccc;padding:10px;height:40px}.g{display:grid;grid-template-columns:1fr 1fr}</style>`;
  const card = (t) => `<section class="ui-card c">${t}</section>`;
  // Cards touching, a stray 8 px margin, and tables stacked with no gap all fire.
  const touch = await findingsOf(browser, css + `<div class="w">${card("One block")}${card("Two block")}</div>`);
  assert.ok(touch.some((f) => f.startsWith("stack gap 0")), touch.join("; "));
  const off = await findingsOf(
    browser,
    css + `<div class="w" style="display:flex;flex-direction:column;gap:20px">${card("One block")}<section class="ui-card c" style="margin-top:8px">Two block</section></div>`,
  );
  assert.ok(off.some((f) => f.startsWith("stack gap 28")), off.join("; "));
  const tables = await findingsOf(
    browser,
    css + `<div class="w"><div class="ui-table-wrap c">Rooms table</div><div class="ui-table-wrap c">Devices table</div></div>`,
  );
  assert.ok(tables.some((f) => f.startsWith("stack gap 0")), tables.join("; "));
  const tiles = await findingsOf(browser, css + `<div class="w ui-home-kpis g" style="gap:12px"><div class="c">A tile</div><div class="c">B tile</div></div>`);
  assert.ok(tiles.some((f) => f.startsWith("stat tile gap")), tiles.join("; "));
  // Clean: container owns the gap token.
  const clean = await findingsOf(
    browser,
    css + `<div class="w" style="display:flex;flex-direction:column;gap:20px">${card("One block")}<div class="ui-home-kpis g" style="gap:20px"><div class="c">A tile</div><div class="c">B tile</div></div><div class="ui-table-wrap c">Table block</div></div>`,
  );
  assert.ok(!clean.some((f) => f.startsWith("stack gap") || f.startsWith("stat tile")), clean.join("; "));
});

test("(o) a [demo-strict] console error becomes a finding", () => {
  assert.equal(
    consoleFinding('[demo-strict] POST /api/x: unknown field "nope" at body'),
    'console error: [demo-strict] POST /api/x: unknown field "nope" at body',
  );
});

test("(q) dialog button flush under a field fires; a gap stays quiet", async () => {
  const dlg = (gap) =>
    `<div role="dialog" style="width:400px;padding:20px"><label class="ui-field"><span>Your password</span><input class="ui-input" style="height:40px;width:300px;display:block"></label><div style="margin-top:${gap}px"><button class="ui-btn">Confirm</button></div></div>`;
  const bad = await findingsOf(browser, dlg(0));
  assert.ok(bad.some((f) => f.startsWith("dialog button too close")), bad.join("; "));
  const clean = await findingsOf(browser, dlg(20));
  assert.ok(!clean.some((f) => f.startsWith("dialog button too close")), clean.join("; "));
});
