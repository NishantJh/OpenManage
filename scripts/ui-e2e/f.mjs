// Suite F (reduced): multi-device journeys with one real AP (lab AX23) and one virtual router. Fresh stack (stack.sh up f ...).
// Usage: OM_BASE=... OM_SETUP_CODE=... DEV_R25PW=virtual-router-ip AX23_IP=ip OM_ROOT_PW=... node scripts/ui-e2e/f.mjs
// The lab router (<lab-router>) is NOT used. Snapshot the AX23 before and restore after (see the report).
import { launch, BASE, ADMIN_PW, env, step, rec, shot, bodyText, createAdmin, signIn, openWizard, addConnect, writeResults, results } from "./lib.mjs";
const code = env("OM_SETUP_CODE"), vip = env("DEV_R25PW"), ax = env("AX23_IP"), rootPw = env("OM_ROOT_PW", "pw-e2e-root1");
if (!code || !vip || !ax) { console.error("set OM_SETUP_CODE, DEV_R25PW, AX23_IP"); process.exit(2); }
const S = "ui-e2e-f-state.json";
const buttons = async (page, sel = "main") => (await page.locator(sel + " button").allInnerTexts()).map(x => x.trim().replace(/\s+/g, " ")).filter(Boolean).join(" / ");
const info = async (id, desc, page, sel = "main", n = 700) => rec(id, desc, "NOTE", (await bodyText(page, sel)).slice(0, n) + " || BUTTONS: " + (await buttons(page, sel)).slice(0, 400), await shot(page, id));
{ // setup + both devices through the UI
  const { browser, ctx, page } = await launch();
  await createAdmin(page, code); await page.waitForTimeout(1500);
  await page.getByRole("checkbox").check(); await page.getByRole("button", { name: /continue to sign in/i }).click();
  await signIn(page); await page.waitForTimeout(2000);
  // virtual router
  await openWizard(page, vip); await page.getByText(/^SHA256:/).waitFor({ timeout: 25000 });
  await page.getByText("Router / gateway", { exact: true }).click(); await addConnect(page, rootPw, "Lab Router (virtual)");
  for (let i = 0; i < 40; i++) { await page.waitForTimeout(1500); if (await page.locator(".health-modal").isVisible().catch(() => false)) break; }
  await page.locator(".health-modal").getByRole("button", { name: "Close" }).click().catch(() => {});
  // AX23 as access point
  await openWizard(page, ax); await page.getByText(/^SHA256:/).waitFor({ timeout: 40000 }).catch(() => {});
  await step("F1.1", "real AX23 found by IP in the wizard (host key shown)", page, async () => ({ ok: /SHA256:/.test(await bodyText(page, ".enroll-modal")), detail: (await bodyText(page, ".enroll-modal")).slice(0, 220) }));
  await addConnect(page, "", "AX23 AP");
  for (let i = 0; i < 60; i++) { await page.waitForTimeout(1500); const t = await bodyText(page, ".enroll-modal"); if (/Skip|Finish|Wi-Fi name|Set up/.test(t) || await page.locator(".health-modal").isVisible().catch(() => false)) break; }
  await info("F1.2", "after adding the AX23 as an access point: next steps shown", page, ".enroll-modal, .health-modal", 500);
  for (const nm of ["Skip", "Finish", "Close"]) { await page.locator(".enroll-modal, .health-modal").getByRole("button", { name: new RegExp("^" + nm + "$") }).first().click().catch(() => {}); await page.waitForTimeout(800); }
  await page.waitForTimeout(1500); await page.keyboard.press("Escape");
  await page.goto(BASE + "/devices"); await page.waitForTimeout(2000);
  await step("F1.3", "both devices on Devices, online", page, async () => { const t = await bodyText(page, "main"); return { ok: /Lab Router \(virtual\)/.test(t) && /AX23 AP/.test(t), detail: t.slice(0, 400) }; });
  await ctx.storageState({ path: S }); await browser.close();
}
{
  const { browser, ctx, page } = await launch(1440, 900, "light", S);
  const go = async p => { await page.goto(BASE + p); await page.waitForTimeout(1800); };
  // F3 Connections
  await go("/network"); await info("F3.1", "Connections page with two devices", page);
  const chk = page.getByRole("button", { name: /check connections|run check|check/i }).first();
  if (await chk.count()) { await chk.click(); await page.waitForTimeout(12000); await info("F3.2", "Check connections result (probe between the two devices)", page, "main", 900); } else rec("F3.2", "Check connections", "NOT-RUN", "no check button", "");
  // F4 fleet settings
  await go("/preferences?tab=general"); await info("F4.1", "Settings > General: shared (fleet) settings", page, "main", 900);
  // F5 firmware rollouts (Expert)
  await page.goto(BASE + "/preferences?tab=appearance"); await page.getByLabel("Always open Fine-tune").check().catch(() => {}); await page.goto(BASE + "/"); await page.waitForTimeout(800);
  await go("/firmware/rollouts"); await info("F5.1", "Rollouts page with two devices (Expert)", page, "main", 900);
  await go("/firmware"); await info("F5.2", "Updates page with two devices", page, "main", 900);
  // F7 map
  await go("/map"); await info("F7.1", "Map with two devices", page, "main", 700);
  // F2 AP speed test
  await go("/devices"); await page.getByText("AX23 AP").filter({ visible: true }).first().click(); await page.waitForTimeout(1800);
  const st = page.getByRole("button", { name: /AP speed test/i }).first();
  if (await st.count()) { await st.click(); await page.waitForTimeout(2000); await info("F2.1", "AP speed test dialog from the AX23", page, "[role=dialog], .ui-modal, main", 800); } else rec("F2.1", "AP speed test", "NOT-RUN", "no button", "");
  await ctx.storageState({ path: S }); await browser.close();
}
writeResults("ui-e2e-f-results.json");
console.log(`\n${results.filter(r => r.status === "FAIL").length} FAIL of ${results.length}`);
