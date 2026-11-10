// Scripted click audit for the OpenManage UI. It walks every page, opens every internal
// navigation link and every tab button, and fails when a click changes the URL but leaves the
// page content unchanged, or when a tab does not change the content. It also fails on any
// uncaught page error or console error.
//
// Usage: node scripts/ui-click-audit.mjs <base-url> [username] [password]
// Needs the `playwright` package (resolved from NODE_PATH or cwd) and Chromium.
// OPENMANAGE_UI_CHROMIUM may point at a Chromium binary.
import { createRequire } from "node:module";
import assert from "node:assert/strict";

const [baseUrl, username, password] = process.argv.slice(2);
if (!baseUrl) {
  console.error("usage: ui-click-audit.mjs <base-url> [username] [password]");
  process.exit(2);
}
const { chromium } = createRequire(process.cwd() + "/")("playwright");

const states = [
  { path: "/", name: "Home", sidebar: true },
  { path: "/devices", name: "Devices" },
  { path: "/usage", name: "Usage" },
  { path: "/floor-plan", name: "Map" },
  { path: "/floor-plan", name: "Map / edit", tab: "Edit rooms and access points" },
  { path: "/floor-plan", name: "Map / calibration", tab: "Room calibration" },
  { path: "/configuration", name: "Wi-Fi / networks" },
  { path: "/configuration", name: "Wi-Fi / clients", tab: "Clients" },
  { path: "/configuration", name: "Wi-Fi / roaming", tab: "Roaming" },
  { path: "/configuration", name: "Wi-Fi / channels", tab: "Channels" },
  { path: "/guest-wifi", name: "Guest Wi-Fi" },
  { path: "/network", name: "Network" },
  { path: "/network/plan", name: "Network / VLAN plan" },
  { path: "/network/path-test", name: "Network / path test" },
  { path: "/preferences", name: "Settings / general" },
  { path: "/preferences", name: "Settings / schedules", tab: "Schedules" },
  { path: "/preferences", name: "Settings / notifications", tab: "Notifications" },
  { path: "/preferences", name: "Settings / integrations", tab: "Integrations" },
  { path: "/people", name: "People" },
  { path: "/activity", name: "Activity" },
  { path: "/monitoring", name: "Checks" },
  { path: "/addresses", name: "Addresses" },
  { path: "/backups", name: "Backups" },
  { path: "/firmware", name: "Firmware" },
  { path: "/firmware/rollouts", name: "Firmware / rollouts" },
  { path: "/firmware/software", name: "Firmware / software" },
  { path: "/firmware/packages", name: "Firmware / packages" },
];

const browser = await chromium.launch({ executablePath: process.env.OPENMANAGE_UI_CHROMIUM || undefined });
const failures = [];
const errors = [];
const checked = new Set();
let clicks = 0, links = 0, tabs = 0;

const samePage = (a, b) => new URL(a).pathname === new URL(b).pathname && new URL(a).search === new URL(b).search;
const clean = s => s.replace(/\s+/g, " ").trim();

async function login(page) {
  if (!username) return;
  if (!(await page.getByLabel(/username/i).count())) return;
  await page.getByLabel(/username/i).fill(username);
  await page.getByLabel(/password/i).fill(password || "");
  await page.getByRole("button", { name: /sign in|log in/i }).click();
  await page.locator("aside nav a").first().waitFor();
}

async function auditState(page, state) {
  await page.goto(baseUrl + state.path);
  await page.locator("main").waitFor();
  if (state.tab) {
    await page.locator("[role=tab]", { hasText: state.tab }).first().click();
    await page.waitForTimeout(250);
  }
  const targets = [];  const scope = state.sidebar ? "main, aside" : "main";
  const anchors = page.locator(`${scope} a[href^="/"]:visible`);
  for (let i = 0; i < await anchors.count(); i++) {
    const a = anchors.nth(i);
    const href = await a.getAttribute("href");
    if (!href || href.startsWith("/api/") || href.startsWith("//")) continue;
    targets.push({ kind: "link", locator: a, name: clean(await a.innerText().catch(() => "")) || href, href });
  }
  const tabButtons = page.locator('main [role=tab]:visible');
  for (let i = 0; i < await tabButtons.count(); i++) {
    const b = tabButtons.nth(i);
    if (await b.getAttribute("aria-selected") === "true") continue;
    targets.push({ kind: "tab", locator: b, name: clean(await b.innerText()) });
  }
  for (const t of targets) {
    if (!(await t.locator.isVisible().catch(() => false))) continue;
    const key = state.name + "|" + t.kind + "|" + (t.href || t.name);
    if (checked.has(key)) continue;
    checked.add(key);
    const beforeUrl = page.url();
    const beforeText = clean(await page.locator("main").innerText());
    const errorStart = errors.length;
    try {
      await t.locator.click({ timeout: 5000 });
      await page.waitForTimeout(350);
      clicks++;
      if (t.kind === "link") links++; else tabs++;
      const afterUrl = page.url();
      const afterText = clean(await page.locator("main").innerText());
      if (!samePage(beforeUrl, afterUrl)) {
        assert.notEqual(afterText, beforeText, `${state.name}: ${t.name} changed the URL (${new URL(afterUrl).pathname}) but the content did not change`);
      } else if (t.kind === "tab") {
        assert.notEqual(afterText, beforeText, `${state.name}: tab "${t.name}" did not change the content`);
      }
      assert.equal(errors.length, errorStart, `${state.name}: ${t.name} produced a page/console error`);
    } catch (e) {
      failures.push(`${state.name}: ${t.kind} "${t.name}": ${e.message}`);
    } finally {
      await page.goto(baseUrl + state.path).catch(() => {});
      await page.locator("main").waitFor().catch(() => {});
      if (state.tab) {
        await page.locator("[role=tab]", { hasText: state.tab }).first().click().catch(() => {});
        await page.waitForTimeout(150).catch(() => {});
      }
    }
  }
  console.log(`PASS: ${state.name} (${targets.length} controls)`);
}

try {
  const page = await browser.newPage();
  page.on("pageerror", e => errors.push(e.message));
  // Failed HTTP requests are surfaced by Chromium as console errors. Pages handle those API
  // rejections (401 before login, 409/422 for unavailable data); only uncaught JavaScript is a
  // page failure here.
  page.on("console", m => {
    if (m.type() === "error" && !m.text().startsWith("Failed to load resource:")) errors.push(m.text());
  });
  await page.goto(baseUrl + "/");
  await login(page);

  // Device pages exist only when the inventory has a device; add each tab as its own deep link.
  await page.goto(baseUrl + "/devices");
  await page.locator("main").waitFor();
  const inventory = await page.evaluate(() => fetch("/api/devices").then(r => r.ok ? r.json() : []).catch(() => []));
  const device = Array.isArray(inventory) ? inventory[0] : null;
  if (device?.id) {
    states.push({ path: "/devices/" + device.id, name: "Device / overview" });
    states.push({ path: "/devices/" + device.id + "/backups", name: "Device / backups" });
    states.push({ path: "/devices/" + device.id + "/updates", name: "Device / firmware" });
    states.push({ path: "/settings/" + device.id, name: "Device / settings" });
  }

  for (const state of states) await auditState(page, state);
} finally {
  await browser.close();
}

for (const e of errors) failures.push("page/console error: " + e);
console.log(`\nChecked ${clicks} clicks: ${links} links, ${tabs} tabs.`);
if (failures.length) {
  console.error("\nFAILURES:\n" + failures.map(f => " - " + f).join("\n"));
  process.exit(1);
}
console.log("PASS: every clicked link and tab changed the page without an error.");
