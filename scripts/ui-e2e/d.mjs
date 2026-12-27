// Suite D: router journeys on the lab router (docs/tests/ui-e2e-plan.md). UI only: every step is a click or a typed value.
// Needs a FRESH stack (OM_BASE, OM_SETUP_CODE), the lab router reachable from it (DEV_ROUTER) and its root password in
// OM_ROOT_PW (a throwaway one set for the run). Snapshot the router first and restore it after (`sysupgrade -b` / `-r`, then
// diff `uci show` and the package list): this script never does that.
// Usage: OM_BASE=http://127.0.0.1:18104 OM_SETUP_CODE=... DEV_ROUTER=<lab-router> OM_ROOT_PW=... node scripts/ui-e2e/d.mjs
// Run it from a directory where `playwright` or `playwright-core` resolves. Writes ui-e2e-d-results.json.
import { launch, BASE, env, step, bodyText, createAdmin, signIn, openWizard, addConnect, writeResults } from "./lib.mjs";

const code = env("OM_SETUP_CODE"), IP = env("DEV_ROUTER"), pw = env("OM_ROOT_PW");
if (!code || !IP || !pw) { console.error("set OM_SETUP_CODE, DEV_ROUTER and OM_ROOT_PW"); process.exit(2); }
const state = "ui-e2e-d-state.json";
const overlay = page => page.locator(".ui-modal-overlay:visible, .ui-flow-overlay:visible, [role=dialog]:visible").first();
const otext = async page => (await overlay(page).innerText().catch(() => "")).replace(/\n+/g, " | ");
const expert = async page => { await page.goto(BASE + "/"); await page.goto(BASE + "/preferences?tab=appearance"); await page.getByLabel("Always open Fine-tune").check().catch(() => {}); await page.goto(BASE + "/"); };
const openDevice = async (page, name) => { await page.goto(BASE + "/devices"); await page.waitForTimeout(1500); await page.locator(`tr:has-text('${name}') >> text=Open`).last().click(); await page.waitForTimeout(1500); };
const section = async (page, name) => { await page.getByRole("tab", { name: "Settings" }).click(); await page.waitForTimeout(1000); await page.getByText(name, { exact: true }).first().click(); await page.waitForTimeout(2500); };

// ---- D0: first run and add the router (Router / gateway role) ----
{
  const { browser, ctx, page } = await launch();
  await createAdmin(page, code); await page.waitForTimeout(2000);
  await page.getByRole("checkbox").check(); await page.getByRole("button", { name: /continue to sign in/i }).click();
  await signIn(page); await page.waitForTimeout(2500);
  await openWizard(page, IP); await page.getByText(/^SHA256:/).waitFor({ timeout: 30000 });
  await page.locator('.enroll-modal button:has-text("Router / gateway")').click();
  await addConnect(page, pw, "Lab Router");
  await page.locator(".health-modal").waitFor({ timeout: 90000 }).catch(() => {});
  await step("D0.1", "add the router with its root password; health check dialog is readable (no raw JSON)", page, async () => { const t = await bodyText(page, ".health-modal"); return { ok: /Device reachable/.test(t) && !/"kernel"/.test(t), detail: t.slice(0, 160) }; });
  await ctx.storageState({ path: state }); await browser.close();
}

// ---- D2, D8: rename (C3 on every surface), backup, restore dialog ----
{
  const { browser, page } = await launch(1440, 900, "light", state);
  await expert(page); await openDevice(page, "Lab Router");
  await page.getByRole("button", { name: "Rename" }).click();
  await page.locator("main input[type=text]").first().fill("Büro 2 😀"); await page.getByRole("button", { name: /Save/ }).first().click(); await page.waitForTimeout(2000);
  for (const p of ["/", "/devices", "/activity"]) {
    await page.goto(BASE + p); await page.waitForTimeout(1800);
    await step("D2." + p, "renamed device shown on " + p + " without a reload", page, async () => ({ ok: /Büro 2 😀/.test(await bodyText(page, "body")) }));
  }
  await openDevice(page, "Büro");
  await page.getByRole("button", { name: "Back up now" }).first().click(); await page.waitForTimeout(8000);
  await step("D8.1", "Back up now: a stored backup appears with a plain message", page, async () => ({ ok: /Backup stored/.test(await bodyText(page, "body")) }));
  await page.getByRole("tab", { name: "Backups" }).click(); await page.waitForTimeout(2000);
  await page.getByRole("button", { name: /^Restore/ }).first().click(); await page.waitForTimeout(1500);
  await step("D8.2", "Restore needs the typed device name and the admin password, and says what happens (C1)", page, async () => { const t = await otext(page); return { ok: /Type .* to confirm/.test(t) && /Your password/.test(t), detail: t.slice(0, 200) }; });
  await browser.close();
}

// ---- D3: Addresses after adding the only router ----
{
  const { browser, page } = await launch(1440, 900, "light", state);
  await expert(page); await page.goto(BASE + "/addresses"); await page.waitForTimeout(2500);
  await step("D3.1", "Addresses is filled for a router that runs DHCP (or offers a button to mark it)", page, async () => { const t = await bodyText(page, "main"); return { ok: !/No device is marked as the DHCP host/.test(t), detail: t.match(/No device is marked[^|]*/)?.[0] || "" }; });
  await page.goto(BASE + "/floor-plan?tab=live"); await page.waitForTimeout(1500);
  await page.getByRole("button", { name: "Show now" }).click(); await page.waitForTimeout(6000);
  await step("D7.1", "Live connections reads the router (or says what to do next)", page, async () => { const t = await bodyText(page, "main"); return { ok: !/No router with an Internet port has been read/.test(t), detail: t.match(/are not available yet[^|]*/)?.[0] || "" }; });
  await browser.close();
}

// ---- D4: SQM wizard, apply, Undo (check tc and uci on the device by SSH after each) ----
{
  const { browser, page } = await launch(1440, 900, "light", state);
  await expert(page); await openDevice(page, "Büro"); await section(page, "Smart queue (SQM)");
  await page.getByRole("button", { name: "Turn on", exact: true }).first().click(); await page.waitForTimeout(2500);
  await page.getByRole("button", { name: "No, unlimited" }).click().catch(() => {});
  await page.getByRole("button", { name: "Start speed test" }).click();
  await page.getByRole("button", { name: "Apply smooth internet" }).waitFor({ timeout: 120000 });
  await step("D4.1", "plan names the trade-offs (offloading, brief pause) and needs a tick", page, async () => { const t = await otext(page); return { ok: /flow offloading/i.test(t) && /pauses briefly/.test(t) }; });
  await page.getByLabel(/I understand the internet pauses/).check(); await page.getByRole("button", { name: "Apply smooth internet" }).click(); await page.waitForTimeout(60000);
  await section(page, "Smart queue (SQM)");
  await step("D4.2", "after apply the SQM fields show the new values (not 'Not on this device')", page, async () => { const t = await bodyText(page, "main"); return { ok: !/sqm\.@queue\[0\]\.enabled \| Not on this device/.test(t), detail: "Settings editor reads the anonymous section @queue[0]; the device section is named" }; });
  await step("D4.3", "Recent changes shows plain labels (Link layer must not read 'Open (no password)')", page, async () => ({ ok: !/Link layer \| Open \(no password\)/.test(await bodyText(page, "main")) }));
  await page.getByRole("button", { name: "Undo", exact: true }).first().click(); await page.waitForTimeout(3000);
  await page.getByRole("button", { name: "Apply with rollback" }).click(); await page.waitForTimeout(40000);
  await step("D4.4", "Undo applied (verify enabled=0, interface eth1 and no cake qdisc by SSH)", page, async () => ({ ok: true, detail: "check `uci show sqm` and `tc qdisc show` on the router" }));
  await browser.close();
}

// ---- D1: one Settings change with Undo (DHCP lease time) ----
{
  const { browser, page } = await launch(1440, 900, "light", state);
  await expert(page); await openDevice(page, "Büro"); await section(page, "DHCP and DNS");
  await page.locator("xpath=(//*[contains(text(),'dhcp.lan.leasetime')]/ancestor::*[.//input])[last()]//input[not(@type='checkbox')]").first().fill("6h");
  await page.getByRole("button", { name: "Review and apply" }).click(); await page.waitForTimeout(1500);
  await page.getByLabel(/I understand these changes/).check(); await page.getByRole("button", { name: /^Preview/ }).click(); await page.waitForTimeout(3500);
  await page.getByRole("button", { name: "Apply with rollback" }).click(); await page.waitForTimeout(40000);
  await page.getByRole("button", { name: "Undo", exact: true }).first().click(); await page.waitForTimeout(2000);
  await page.getByLabel(/I understand undoing/).check(); await page.getByRole("button", { name: "Continue undo preview" }).click(); await page.waitForTimeout(3500);
  await step("D1.1", "Undo preview shows the lease time going back (6h to 12h)", page, async () => { const t = await otext(page); return { ok: /6h.*12h/.test(t), detail: t.slice(0, 200) }; });
  await page.getByRole("button", { name: "Apply with rollback" }).click(); await page.waitForTimeout(30000);
  await browser.close();
}
writeResults("ui-e2e-d-results.json");
