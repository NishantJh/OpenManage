// Shared helpers for the UI e2e suites (docs/tests/ui-e2e-plan.md). UI only: every action is a click or typed value.
// Needs the `playwright-core` (or `playwright`) package and a Chromium (OPENMANAGE_UI_CHROMIUM or Playwright's own).
import { createRequire } from "node:module";
import fs from "node:fs";
import path from "node:path";
const req = createRequire(process.cwd() + "/");
let pw;
try { pw = req("playwright"); } catch { pw = req("playwright-core"); }
export const { chromium } = pw;
export const env = (k, d) => process.env[k] ?? d;
export const BASE = env("OM_BASE", "http://127.0.0.1:18101");
export const ADMIN_USER = "admin";
export const ADMIN_PW = env("OM_ADMIN_PW", "Sup3r-secret-pw!");
export const SHOTS = env("OM_SHOTS", "ui-e2e-shots");
fs.mkdirSync(SHOTS, { recursive: true });
export const results = [];
let shotN = 0;

export async function launch(w = 1440, h = 900, scheme = "light", state) {
  const browser = await chromium.launch({ executablePath: env("OPENMANAGE_UI_CHROMIUM") || undefined });
  const ctx = await browser.newContext({ viewport: { width: w, height: h }, colorScheme: scheme, storageState: state });
  const page = await ctx.newPage();
  page.consoleErrors = [];
  page.on("pageerror", e => page.consoleErrors.push("pageerror: " + e.message));
  page.on("console", m => { if (m.type() === "error") page.consoleErrors.push(m.text().slice(0, 160)); });
  return { browser, ctx, page };
}
export const shot = async (page, name) => { const f = path.join(SHOTS, `${String(++shotN).padStart(3, "0")}-${name.replace(/[^A-Za-z0-9._-]+/g, "_")}.png`); await page.screenshot({ path: f }); return f; };
export const bodyText = async (page, sel = "body") => (await page.locator(sel).first().innerText().catch(() => "")).replace(/\n+/g, " | ");
// Record one row: id, step, status (PASS|FAIL|NOTE|NOT-RUN), detail.
export function rec(id, step, status, detail = "", file = "") { results.push({ id, step, status, detail, file }); console.log(`${status.padEnd(7)} ${id} ${step}${detail ? " :: " + detail : ""}`); }
export async function step(id, name, page, fn) {
  try { const r = await fn(); if (r !== undefined) rec(id, name, r.ok ? "PASS" : "FAIL", r.detail || "", await shot(page, id)); else rec(id, name, "PASS", "", await shot(page, id)); }
  catch (e) { let f = ""; try { f = await shot(page, id + "-fail"); } catch {} rec(id, name, "FAIL", String(e.message).split("\n")[0].slice(0, 220), f); }
}
export function writeResults(file) { fs.writeFileSync(file, JSON.stringify(results, null, 1)); }

export async function createAdmin(page, code) {
  await page.goto(BASE + "/");
  await page.getByLabel(/setup code/i).fill(code);
  await page.getByLabel(/your name/i).fill(ADMIN_USER);
  await page.getByLabel("Password (at least 12 characters)").fill(ADMIN_PW);
  await page.getByLabel("Password again").fill(ADMIN_PW);
  await page.getByRole("button", { name: "Create administrator" }).click();
}
export async function signIn(page, user = ADMIN_USER, pw = ADMIN_PW) {
  await page.getByLabel(/user/i).first().fill(user);
  await page.getByLabel(/password/i).first().fill(pw);
  await page.getByRole("button", { name: /sign in/i }).click();
}
export async function openWizard(page, ip, from = "/devices") {
  await page.goto(BASE + from); await page.waitForTimeout(1200);
  await page.getByRole("button", { name: /add device/i }).first().click();
  await page.getByLabel(/device ip address/i).fill(ip);
  await page.getByRole("button", { name: "Find device" }).click();
}
// Fill step 2 and press Add and connect; answers the admin-password confirmation.
export async function addConnect(page, rootPw, name) {
  if (name !== undefined) await page.getByPlaceholder(/e\.g\. .*/).fill(name);
  const t = page.getByLabel(/I trust this network/i); if (!(await t.isChecked())) await t.check();
  if (rootPw !== null) await page.getByLabel("Device root password").fill(rootPw);
  await page.getByRole("button", { name: "Add and connect" }).click();
  const ov = page.locator(".ui-modal-overlay-confirm");
  await ov.waitFor({ timeout: 8000 }).catch(() => {});
  if (await ov.isVisible().catch(() => false)) { await ov.locator("input").first().fill(ADMIN_PW); await ov.getByRole("button", { name: "Confirm" }).click(); }
}
