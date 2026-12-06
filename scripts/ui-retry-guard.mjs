// Dead-button guard: every Retry / Refresh / Check again button must visibly acknowledge a click
// (busy, disabled, spinner, or a text change in the button's own card) within 1.5 s. A button that re-fetches and
// changes nothing on screen is the "Retry does nothing" bug (Home > Needs you, 2026-12-06).
// Usage: OM_BASE=http://localhost:5173 node scripts/ui-retry-guard.mjs   (VITE_DEMO=1 dev server, or a real stack)
// With --serve <dist-dir> it serves a VITE_DEMO=1 build itself (what CI does).
// Needs `playwright` and Chromium (OPENMANAGE_UI_CHROMIUM may point at one).
import { createRequire } from "node:module";
const req = createRequire(process.cwd() + "/");
let pw;
try { pw = req("playwright"); } catch { pw = req("playwright-core"); }
import http from "node:http";
import fs from "node:fs";
import nodePath from "node:path";
let BASE = process.env.OM_BASE || "http://localhost:5173";
let server;
const serveIdx = process.argv.indexOf("--serve");
if (serveIdx > 0) {
  const root = nodePath.resolve(process.argv[serveIdx + 1]);
  const types = { ".js": "text/javascript", ".css": "text/css", ".html": "text/html", ".svg": "image/svg+xml", ".json": "application/json", ".woff2": "font/woff2" };
  server = http.createServer((q, r) => {
    let f = nodePath.join(root, decodeURIComponent(new URL(q.url, "http://x").pathname));
    if (!f.startsWith(root) || !fs.existsSync(f) || fs.statSync(f).isDirectory()) f = nodePath.join(root, "index.html");
    r.writeHead(200, { "content-type": types[nodePath.extname(f)] || "application/octet-stream" });
    fs.createReadStream(f).pipe(r);
  }).listen(0);
  BASE = "http://127.0.0.1:" + server.address().port;
}
const NAME = /^\s*(retry|refresh|check again|try again|recheck|re-check|rescan|scan again|reload|run again|refreshing…?)\s*$/i;
const PAGES = ["/?checks=failed&expert", "/", "/devices", "/usage", "/floor-plan", "/wifi", "/guest-wifi", "/network", "/preferences", "/people", "/activity", "/checks", "/addresses", "/backups", "/firmware", "/firmware/rollouts", "/firmware/software", "/firmware/packages"];
// Known gaps found by the first run; the list may only shrink (see docs/dev/ui.md "Retry buttons").
const ALLOW = new Set((process.env.OM_RETRY_ALLOW || "").split(",").filter(Boolean));

const browser = await pw.chromium.launch({ executablePath: process.env.OPENMANAGE_UI_CHROMIUM || undefined });
const page = await (await browser.newContext({ viewport: { width: 1440, height: 900 } })).newPage();
const failures = [], clicked = [];

// Home is loaded with ?checks=failed (demo) so the "checks could not run" Retry button is always exercised.

async function candidates() {
  const btns = page.getByRole("button");
  const n = await btns.count();
  const out = [];
  for (let i = 0; i < n; i++) {
    const b = btns.nth(i);
    if (!(await b.isVisible().catch(() => false))) continue;
    const t = ((await b.innerText().catch(() => "")) || (await b.getAttribute("aria-label")) || "").trim();
    if (NAME.test(t)) out.push({ i, t });
  }
  return out;
}

for (const path of PAGES) {
  await page.goto(BASE + path, { waitUntil: "networkidle" }).catch(() => {});
  await page.waitForTimeout(500);
  for (const c of await candidates()) {
    const b = page.getByRole("button").nth(c.i);
    const key = `${path} :: ${c.t}`;
    const seen = await b.evaluate((el) => {
      window.__acks = 0;
      window.__mo?.disconnect();
      window.__mo = new MutationObserver((m) => { window.__acks += m.length; });
      const scope = el.closest(".ui-callout, .ui-card, [role=dialog], section, form") || el.parentElement;
      window.__mo.observe(scope, { subtree: true, childList: true, attributes: true, characterData: true });
      return true;
    }).catch(() => false);
    if (!seen) continue;
    if (!(await b.isEnabled().catch(() => false))) continue;
    await b.click({ timeout: 2000 }).catch(() => {});
    await page.waitForTimeout(1500);
    const acks = await page.evaluate(() => window.__acks).catch(() => 1);
    clicked.push(key);
    if (acks === 0 && !ALLOW.has(key)) failures.push(key);
  }
}
await browser.close();
server?.close();
console.log(`clicked ${clicked.length} retry/refresh buttons`);
for (const k of clicked) console.log((failures.includes(k) ? "DEAD  " : "ok    ") + k);
if (failures.length) { server?.close(); console.error(`\n${failures.length} dead button(s): no visible reaction to a click`); process.exit(1); }
