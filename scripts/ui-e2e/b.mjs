// Suite B: every page x mode x theme x width (docs/tests/ui-e2e-plan.md). Needs a FRESH stack from stack.sh.
// Usage: OM_BASE=... OM_SETUP_CODE=... DEV_R25=ip DEV_R25PW=ip OM_ROOT_PW=... node scripts/ui-e2e/b.mjs
// Per page and combination: no horizontal overflow, no page error or console error, no raw tokens
// (undefined, NaN, [object, uci paths, om_ names), page not empty. Screenshots go to OM_SHOTS.
import { launch, BASE, env, step, rec, shot, bodyText, createAdmin, signIn, openWizard, addConnect, writeResults, results } from "./lib.mjs";
import fs from "node:fs";
const code = env("OM_SETUP_CODE"), rootPw = env("OM_ROOT_PW", "pw-e2e-root1");
const IP = { router: env("DEV_R25"), ap: env("DEV_R25PW") };
if (!code || !IP.router) { console.error("set OM_SETUP_CODE and DEV_* (see stack.sh)"); process.exit(2); }
const base = "ui-e2e-b-state";

// ---- setup: admin, router (no password) and AP (with password), all through the UI
{
  const { browser, ctx, page } = await launch();
  await createAdmin(page, code); await page.waitForTimeout(1500);
  await page.getByRole("checkbox").check(); await page.getByRole("button", { name: /continue to sign in/i }).click();
  await signIn(page); await page.waitForTimeout(2000);
  const add = async (ip, pw, name, router) => {
    await openWizard(page, ip); await page.getByText(/^SHA256:/).waitFor({ timeout: 25000 });
    if (router) await page.getByText("Router / gateway", { exact: true }).click();
    await addConnect(page, pw, name);
    for (let i = 0; i < 40; i++) { await page.waitForTimeout(1500); if (await page.locator(".health-modal").isVisible().catch(() => false) || await page.locator(".enroll-modal").getByRole("button", { name: /^(Skip|Finish)$/ }).count()) break; }
    const b = page.locator(".enroll-modal").getByRole("button", { name: /^(Skip|Finish)$/ }).first(); if (await b.count()) await b.click();
    await page.waitForTimeout(800);
    const c = page.locator(".health-modal").getByRole("button", { name: "Close" }); if (await c.isVisible().catch(() => false)) await c.click();
  };
  await add(IP.router, "", "Main Router", true);
  await add(IP.ap, rootPw, "Hall AP", false);
  await page.goto(BASE + "/devices"); await page.waitForTimeout(1500);
  await step("B0.1", "two devices added through the UI (router, AP)", page, async () => { const t = await bodyText(page, "main"); return { ok: /Main Router/.test(t) && /Hall AP/.test(t), detail: t.slice(0, 200) }; });
  // one state file per theme x mode, made by clicking the toggles
  for (const theme of ["light", "dark"]) for (const mode of ["simple", "expert"]) {
    await page.goto(BASE + "/"); await page.waitForTimeout(1000);
    if (mode === "expert") { await page.goto(BASE + "/preferences?tab=appearance"); await page.getByLabel("Always open Fine-tune").check().catch(() => {}); await page.goto(BASE + "/"); }
    const dark = await page.locator("button[aria-label='Switch to light theme']").count();
    if ((theme === "dark") !== (dark > 0)) await page.locator("button[aria-label^='Switch to']").first().click();
    await page.waitForTimeout(500);
    await ctx.storageState({ path: `${base}-${theme}-${mode}.json` });
  }
  const devId = (await page.evaluate(async () => (await (await fetch("/api/devices")).json())[0]?.id).catch(() => "")) || "";
  fs.writeFileSync(base + "-devid.txt", devId);
  await browser.close();
}
const devId = fs.readFileSync(base + "-devid.txt", "utf8");

const pagesList = [
  ["home", "/"], ["devices", "/devices"], ["checks", "/checks"], ["device-settings", "/settings"], ["backups", "/backups"],
  ["addresses", "/addresses"], ["usage", "/usage"], ["map", "/floor-plan"], ["wifi", "/wifi"], ["guest-wifi", "/guest-wifi"],
  ["connections", "/network"], ["vlan-plan", "/network/plan"], ["path-test", "/network/path-test"],
  ["updates", "/firmware"], ["rollouts", "/firmware/rollouts"], ["software", "/firmware/software"], ["extra-packages", "/firmware/packages"],
  ["activity", "/activity"], ["settings", "/preferences"], ["people", "/preferences?tab=people"],
  ["device-page", "/devices/" + devId], ["device-settings-page", "/settings/" + devId],
];
const rawAlways = /\bundefined\b|\bNaN\b|\[object |\bnull\b|\bom_[a-z_]+|Traceback|\{"[a-z_]+":/;
const rawSimple = /\bwireless\.[a-z_]+|network\.[a-z_]+\.|\/etc\/config/;
const combos = [];
for (const [w, h] of [[1440, 900], [390, 844]]) for (const theme of ["light", "dark"]) for (const mode of ["simple", "expert"]) combos.push({ w, h, theme, mode });
for (const c of combos) {
  const tag = `${c.w}-${c.theme}-${c.mode}`;
  const { browser, page } = await launch(c.w, c.h, c.theme, `${base}-${c.theme}-${c.mode}.json`);
  await page.goto(BASE + "/"); await page.waitForTimeout(800);
  if (c.mode === "expert") { await page.goto(BASE + "/preferences?tab=appearance"); await page.getByLabel("Always open Fine-tune").check().catch(() => {}); await page.goto(BASE + "/"); await page.waitForTimeout(500); }
  for (const [name, path] of pagesList) {
    page.consoleErrors.length = 0;
    await page.goto(BASE + path); await page.waitForTimeout(1800);
    const errs = [...page.consoleErrors].filter(e => !/401|404|favicon/.test(e));
    const id = `B1.${name}.${tag}`;
    await step(id, `${name} @ ${tag}`, page, async () => {
      const over = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
      const t = await bodyText(page, "main");
      const dark = await page.evaluate(() => getComputedStyle(document.body).backgroundColor);
      const problems = [];
      if (over > 1) problems.push(`horizontal overflow ${over}px`);
      if (errs.length) problems.push("console: " + errs.slice(0, 2).join("; "));
      if (t.length < 20) problems.push("page empty");
      const m = t.match(rawAlways) || (c.mode === "simple" ? t.match(rawSimple) : null); if (m) problems.push("raw token: " + m[0]);
      return { ok: problems.length === 0, detail: problems.join(" / ") };
    });
  }
  await browser.close();
}
writeResults("ui-e2e-b-results.json");
const bad = results.filter(r => r.status === "FAIL");
console.log(`\n${bad.length} FAIL of ${results.length}`);
process.exit(bad.length ? 1 : 0);
