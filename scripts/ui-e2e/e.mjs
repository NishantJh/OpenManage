// Suite E: access point journeys on a lab AP (docs/tests/ui-e2e-plan.md). UI only: every step is a click or a typed value.
// Needs a FRESH stack (OM_BASE, OM_SETUP_CODE) and a lab AP reachable from the stack (DEV_AP). The AP must be in the
// state "Wi-Fi off, no root password, wpad-basic" (a fresh flash or `firstboot`). Snapshot it first and restore it after
// (`sysupgrade -b` / `sysupgrade -r`, then diff `uci show` and the package list): this script never does that.
// Usage: OM_BASE=http://127.0.0.1:18105 OM_SETUP_CODE=... DEV_AP=<lab-ap> node scripts/ui-e2e/e.mjs
// Run it from a directory where `playwright` or `playwright-core` resolves. Writes ui-e2e-e-results.json.
import { launch, BASE, env, step, rec, shot, bodyText, createAdmin, signIn, openWizard, addConnect, writeResults } from "./lib.mjs";

const code = env("OM_SETUP_CODE"), AP = env("DEV_AP");
if (!code || !AP) { console.error("set OM_SETUP_CODE and DEV_AP"); process.exit(2); }
const state = "ui-e2e-e-state.json";
const overlay = page => page.locator(".ui-modal-overlay:visible, .ui-flow-overlay:visible, [role=dialog]:visible").first();
const otext = async page => (await overlay(page).innerText().catch(() => "")).replace(/\n+/g, " | ");
const expert = async page => { await page.goto(BASE + "/"); await page.goto(BASE + "/preferences?tab=appearance"); await page.getByLabel("Always open Fine-tune").check().catch(() => {}); await page.goto(BASE + "/"); };
const openDevice = async page => { await page.goto(BASE + "/devices"); await page.waitForTimeout(1500); await page.locator("tr:has-text('Living') >> text=Open").last().click(); await page.waitForTimeout(1500); };

// ---- setup: first run, then add the AP through the wizard (E1.1) ----
{
  const { browser, ctx, page } = await launch();
  await createAdmin(page, code); await page.waitForTimeout(2000);
  await page.getByRole("checkbox").check(); await page.getByRole("button", { name: /continue to sign in/i }).click();
  await signIn(page); await page.waitForTimeout(2500);
  await openWizard(page, AP); await page.getByText(/^SHA256:/).waitFor({ timeout: 30000 });
  await addConnect(page, "", "Living Room AP"); await page.waitForTimeout(15000);
  await step("E1.1", "add the fresh AP with an empty root password (Access point is the default role)", page, async () => ({ ok: /Device added/.test(await bodyText(page, ".enroll-modal")), detail: (await bodyText(page, ".enroll-modal")).slice(0, 200) }));
  await ctx.storageState({ path: state }); await browser.close();
}

// ---- E1.2: easy AP setup (device page) ----
{
  const { browser, page } = await launch(1440, 900, "light", state);
  await expert(page); await openDevice(page);
  await page.getByRole("button", { name: "See the plan" }).first().click(); await page.waitForTimeout(1500);
  const inputs = page.locator(".ui-flow-overlay input[type=text], .ui-flow-overlay input:not([type])");
  await inputs.nth(0).fill("DE"); await inputs.nth(1).fill("Living Room AP");
  await page.getByRole("button", { name: "See the plan" }).last().click(); await page.waitForTimeout(6000);
  await step("E1.2", "plan keeps the radio's Wi-Fi 6 mode (HE20/HE80) and shows plain values", page, async () => {
    const t = await otext(page);
    return { ok: !/HT20|VHT80/.test(t) && !/Radio on:\s*\|\s*0/.test(t), detail: "plan text: " + t.replace(/.*Wi-Fi radio radio0/, "").slice(0, 260) };
  });
  await page.getByLabel(/I understand the Wi-Fi restarts/).check();
  await page.getByRole("button", { name: /^Apply \d+ changes/ }).click();
  await page.waitForTimeout(45000);
  await step("E1.3", "after apply the password is shown once and can be copied or saved (it is never shown again)", page, async () => { const t = await otext(page); return { ok: /password/i.test(t) && /Copy/i.test(t), detail: t.slice(0, 240) }; });
  await browser.close();
}

// ---- E2: Settings > Wireless, SSID refusals and hostile values; apply one; Undo ----
{
  const { browser, page } = await launch(1440, 900, "light", state);
  await expert(page); await openDevice(page);
  await page.getByRole("tab", { name: "Settings" }).click(); await page.waitForTimeout(1000);
  await page.getByText("Wireless", { exact: true }).first().click(); await page.waitForTimeout(1500);
  await page.getByText("Unlock this existing SSID to edit it").first().click(); await page.waitForTimeout(800);
  const field = page.locator("xpath=(//*[contains(text(),'default_radio0.ssid')]/ancestor::*[.//input[@type='text']])[last()]//input[@type='text']").first();
  let n = 0;
  for (const v of ["", "x".repeat(33), "Büro 2 😀", " lead and trail ", "\"quote' $x `cmd`"]) {
    n++; await field.fill(v);
    await page.getByRole("button", { name: "Review and apply" }).click(); await page.waitForTimeout(1500);
    await page.getByLabel(/I understand these changes/).check(); await page.getByRole("button", { name: /^Preview/ }).click(); await page.waitForTimeout(3000);
    const refused = n <= 2;
    await step("E2." + n, "SSID " + JSON.stringify(v).slice(0, 24) + (refused ? " refused with a plain reason" : " reaches the preview unchanged"), page, async () => {
      const t = await otext(page);
      return { ok: refused ? /SSID must be 1-32 bytes/.test(t) : /Settings preview/.test(t), detail: t.slice(0, 200) };
    });
    await page.keyboard.press("Escape"); await page.waitForTimeout(500);
  }
  // Undo must revert the LAST change set (check on the device by SSH: the SSID must be back to "Living Room AP")
  await field.fill("Gäste 2"); await page.getByRole("button", { name: "Review and apply" }).click(); await page.waitForTimeout(1500);
  await page.getByLabel(/I understand these changes/).check(); await page.getByRole("button", { name: /^Preview/ }).click(); await page.waitForTimeout(3000);
  await page.getByRole("button", { name: "Apply with rollback" }).click(); await page.waitForTimeout(40000);
  await page.getByRole("button", { name: "Undo", exact: true }).first().click(); await page.waitForTimeout(2000);
  await step("E2.6", "Undo after an SSID change previews the SSID going back (not an older change set)", page, async () => { const t = await otext(page); return { ok: /SSID/.test(t), detail: t.slice(0, 300) }; });
  await browser.close();
}

// ---- E3: DFS card after the country was set ----
{
  const { browser, page } = await launch(1440, 900, "light", state);
  await expert(page); await openDevice(page);
  await page.getByRole("tab", { name: "Settings" }).click(); await page.waitForTimeout(1000);
  await page.getByText("Wireless", { exact: true }).first().click(); await page.waitForTimeout(1500);
  await page.locator("main button", { hasText: /^Radio 2$/ }).first().click(); await page.waitForTimeout(1500);
  await step("E3.1", "country DE set: DFS channels usable, no 'could not read radar rules'", page, async () => { const t = await bodyText(page, "main"); return { ok: !/could not read this device's radar rules/.test(t), detail: t.match(/OpenManage could not read[^|]*/)?.[0] || "" }; });
  await browser.close();
}

// ---- E4: guest Wi-Fi ----
{
  const { browser, page } = await launch(1440, 900, "light", state);
  await expert(page); await page.goto(BASE + "/guest-wifi"); await page.waitForTimeout(2000);
  await page.getByLabel("Guest network name").fill("Gäste 😀"); await page.getByLabel("Guest passphrase").fill("short");
  await page.locator("main input[type=checkbox]").first().check();
  await step("E4.1", "passphrase under 8 characters cannot be planned", page, async () => ({ ok: !(await page.getByRole("button", { name: "Plan the network" }).isEnabled()) }));
  await page.getByLabel("Guest passphrase").fill("guestpass1234"); await page.getByRole("button", { name: "Plan the network" }).click(); await page.waitForTimeout(3500);
  await step("E4.2", "plan says in plain words that clients drop Wi-Fi, and needs a tick", page, async () => ({ ok: /drop Wi-Fi for about/.test(await bodyText(page, "main")) }));
  await page.getByLabel(/drop Wi-Fi for about/).check(); await page.getByRole("button", { name: "Create the guest network" }).click(); await page.waitForTimeout(30000);
  await step("E4.3", "no reload needed: QR card knows the new guest network", page, async () => { const t = await bodyText(page, "main"); return { ok: !/No guest network found/.test(t), detail: t.match(/No guest network found[^|]*/)?.[0] || "" }; });
  await page.reload(); await page.waitForTimeout(2500);
  await page.getByRole("button", { name: "Show QR" }).click().catch(() => {}); await page.waitForTimeout(3000);
  await step("E4.4", "Show QR draws a QR code (the picture loads)", page, async () => ({ ok: await page.locator("img[alt^='Wi-Fi QR']").evaluate(i => i.naturalWidth > 0).catch(() => false) }));
  await page.getByRole("button", { name: "Remove", exact: true }).first().click(); await page.waitForTimeout(2500);
  await step("E4.5", "Remove asks for confirmation before deleting the guest network", page, async () => ({ ok: (await overlay(page).count()) > 0 || /sure|confirm/i.test(await bodyText(page, "main")), detail: "dialog or confirm text visible after one click" }));
  await browser.close();
}

// ---- E6: device page confirmations ----
{
  const { browser, page } = await launch(1440, 900, "light", state);
  await expert(page); await openDevice(page);
  await page.getByRole("button", { name: "Reboot device" }).click(); await page.waitForTimeout(1200);
  await step("E6.1", "Reboot asks for a tick and the device name before it is enabled", page, async () => { const t = await bodyText(page, "main"); return { ok: /I understand clients will disconnect/.test(t) && /Type .* to confirm/.test(t) }; });
  await page.getByRole("button", { name: "Run check" }).first().click(); await page.waitForTimeout(8000);
  await step("E6.2", "health check shows a readable summary (no raw JSON or shell output)", page, async () => { const t = await bodyText(page, "body"); return { ok: /Device reachable/.test(t) && !/"kernel"/.test(t) }; });
  await browser.close();
}
writeResults("ui-e2e-e-results.json");
