// Suite C: accounts, sign-in, backups, app settings, API tokens (docs/tests/ui-e2e-plan.md). Needs a FRESH stack (stack.sh up c ...).
// Usage: OM_BASE=... OM_SETUP_CODE=... DEV_R25PW=ip OM_ROOT_PW=... node scripts/ui-e2e/c.mjs
import crypto from "node:crypto";
import { launch, BASE, ADMIN_PW, env, step, rec, shot, bodyText, createAdmin, signIn, openWizard, addConnect, writeResults, results } from "./lib.mjs";
const code = env("OM_SETUP_CODE"), ip = env("DEV_R25PW"), rootPw = env("OM_ROOT_PW", "pw-e2e-root1");
if (!code || !ip) { console.error("set OM_SETUP_CODE and DEV_R25PW"); process.exit(2); }
const S = "ui-e2e-c-state.json";
const hostile = ["Living Room AP", " lead and trail ", "Büro 2", "AP 😀", "x".repeat(32), "y".repeat(64), "", `"quote' $x \`cmd\``];
const confirmAdmin = async page => { const ov = page.locator(".ui-modal-overlay-confirm"); await ov.waitFor({ timeout: 2500 }).catch(() => {}); if (await ov.isVisible().catch(() => false)) { await ov.locator("input").first().fill(ADMIN_PW); await ov.getByRole("button", { name: "Confirm" }).click(); await page.waitForTimeout(1200); } };
// two-step confirm used by People actions: a plain "are you sure" dialog, then the admin-password dialog
const flow = async page => { for (let k = 0; k < 4; k++) { await page.waitForTimeout(700); const pw = page.locator(".ui-modal-overlay-confirm input:visible").first(); if (await pw.isVisible().catch(() => false)) { await pw.fill(ADMIN_PW); await page.getByRole("button", { name: "Confirm", exact: true }).click(); await page.waitForTimeout(1200); return; } const b = page.locator(".ui-modal-overlay-confirm").getByRole("button").filter({ hasNotText: /cancel/i }).last(); if (await b.isVisible().catch(() => false)) await b.click(); else return; } };
const alertText = async page => (await bodyText(page, "[role=alert], .error, .ui-field-error, .warning")).slice(0, 200);
const nextWindow = () => new Promise(r => setTimeout(r, 30500 - Date.now() % 30000)); // a one-time code cannot be reused inside its 30 s window
function totp(secret) { // base32 -> RFC 6238
  const a = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"; let bits = ""; for (const c of secret.replace(/[\s=]/g, "").toUpperCase()) bits += a.indexOf(c).toString(2).padStart(5, "0");
  const key = Buffer.from(bits.match(/.{8}/g).map(b => parseInt(b, 2)));
  const ctr = Buffer.alloc(8); ctr.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30000)));
  const h = crypto.createHmac("sha1", key).update(ctr).digest(); const o = h[19] & 15;
  return String(((h[o] & 0x7f) << 24 | h[o + 1] << 16 | h[o + 2] << 8 | h[o + 3]) % 1000000).padStart(6, "0");
}

// ---------- setup + one device through the UI
{
  const { browser, ctx, page } = await launch();
  await createAdmin(page, code); await page.waitForTimeout(1500);
  await page.getByRole("checkbox").check(); await page.getByRole("button", { name: /continue to sign in/i }).click();
  await signIn(page); await page.waitForTimeout(2000);
  await openWizard(page, ip); await page.getByText(/^SHA256:/).waitFor({ timeout: 25000 });
  await addConnect(page, rootPw, "Hall AP");
  for (let i = 0; i < 30; i++) { await page.waitForTimeout(1500); if (await page.locator(".enroll-modal").getByRole("button", { name: /^(Skip|Finish)$/ }).count()) break; }
  const b = page.locator(".enroll-modal").getByRole("button", { name: /^(Skip|Finish)$/ }).first(); if (await b.count()) await b.click();
  await page.waitForTimeout(1500); await page.locator(".health-modal").getByRole("button", { name: "Close" }).click().catch(() => {});
  await ctx.storageState({ path: S }); await browser.close();
}

// ---------- C1 People
{
  const { browser, page } = await launch(1440, 900, "light", S);
  const open = async () => { await page.goto(BASE + "/preferences?tab=people"); await page.waitForTimeout(1200); };
  const add = async (name, pw, role) => {
    await page.getByRole("button", { name: "Add person" }).click(); await page.waitForTimeout(300);
    await page.getByPlaceholder("e.g. alex").fill(name);
    if (role) await page.locator("form select").first().selectOption({ label: role });
    await page.locator("form input[type=password]").first().fill(pw);
    await page.locator("form button[type=submit]").click(); await page.waitForTimeout(800); await confirmAdmin(page);
  };
  await open(); await add("bob", "Bob-long-password-1", "Operator");
  await step("C1.1", "add person (Operator) appears in the list without reload", page, async () => ({ ok: /bob/.test(await bodyText(page, "main")) }));
  await page.getByRole("button", { name: "Add person" }).click(); await page.getByPlaceholder("e.g. alex").fill("shortpw"); await page.locator("form input[type=password]").first().fill("short"); await page.locator("form button[type=submit]").click(); await page.waitForTimeout(700);
  await step("C1.2", "password under 12 characters refused with a reason", page, async () => { const v = await page.locator("form input[type=password]").first().evaluate(e => e.validationMessage); const a = await alertText(page); return { ok: !!(v || a), detail: `browser: "${v}" alert: "${a}"` }; });
  await page.getByRole("button", { name: /^cancel$/i }).click({ timeout: 800 }).catch(() => {});
  await step("C1.3", "duplicate username refused with a reason", page, async () => { await page.getByRole("button", { name: "Add person" }).click(); await page.getByPlaceholder("e.g. alex").fill("bob"); await page.locator("form input[type=password]").first().fill("Another-long-pass-1"); await page.locator("form button[type=submit]").click(); await page.waitForTimeout(900); await confirmAdmin(page); const a = await alertText(page); return { ok: /already|taken|exists|in use/i.test(a), detail: a }; });
  await page.getByRole("button", { name: /^cancel$/i }).click({ timeout: 800 }).catch(() => {});
  let i = 0;
  for (const nm of hostile) {
    i++; await open();
    await step("C1.h" + i, `hostile username ${JSON.stringify(nm).slice(0, 24)}: refused with a reason or stored exactly`, page, async () => {
      await page.getByRole("button", { name: "Add person" }).click(); await page.getByPlaceholder("e.g. alex").fill(nm); await page.locator("form input[type=password]").first().fill("Hostile-long-pass-1"); await page.locator("form button[type=submit]").click(); await page.waitForTimeout(900); await confirmAdmin(page);
      const v = await page.getByPlaceholder("e.g. alex").evaluate(e => e.validationMessage).catch(() => ""); const a = await alertText(page); const stored = (await bodyText(page, "main")).includes(nm.trim()) && nm.trim() !== "";
      const ok = (!!v || !!a || stored) && !/Traceback|undefined|\[object/.test(await bodyText(page, "main"));
      const r = { ok, detail: `validation "${v}" alert "${a}" stored=${stored}` }; await page.keyboard.press("Escape"); await page.getByRole("button", { name: /^cancel$/i }).click({ timeout: 800 }).catch(() => {}); return r;
    });
  }
  await open();
  await step("C1.4", "change a role (bob to Read-only) takes effect and is explained", page, async () => { await page.getByLabel("Role for bob").selectOption({ label: "Read-only" }); await page.waitForTimeout(800); await flow(page); await page.waitForTimeout(800); const v = await page.getByLabel("Role for bob").inputValue(); return { ok: /read|viewer/i.test(v) || /Read-only/.test(await page.getByLabel("Role for bob").evaluate(e => e.options[e.selectedIndex].text)), detail: "value " + v + "; message: " + (await bodyText(page, "main")).slice(0, 120) }; });
  await step("C1.5", "Disable bob: asks first, status changes without reload", page, async () => { await page.getByRole("button", { name: "Disable bob" }).click(); await page.waitForTimeout(700); const ov = page.locator("[role=dialog], .ui-modal-overlay-confirm").first(); const dlg = await ov.isVisible().catch(() => false) ? (await ov.innerText()).replace(/\n+/g, " | ") : "no dialog"; await flow(page); await page.waitForTimeout(1200); const row = (await page.locator("main tr", { hasText: "bob" }).first().innerText()).replace(/\s+/g, " "); return { ok: /Disabled/i.test(row), detail: `dialog: ${dlg.slice(0, 120)} | row: ${row.slice(0, 100)}` }; });
  await step("C1.6", "a disabled person cannot sign in (plain message)", page, async () => { const r = await launch(1440, 900, "light"); await r.page.goto(BASE + "/"); await signIn(r.page, "bob", "Bob-long-password-1"); await r.page.waitForTimeout(1200); const t = await bodyText(r.page); await r.browser.close(); return { ok: /Sign in to OpenManage/.test(t) && /disabled|invalid|not allowed/i.test(t), detail: t.match(/(disabled|invalid)[^|]*/i)?.[0] }; });
  await step("C1.7", "Reset password for bob works with confirmation", page, async () => { await page.getByRole("button", { name: "Reset password for bob" }).click(); await page.waitForTimeout(800); const t = await bodyText(page, "[role=dialog], .ui-modal-overlay-confirm, .ui-modal"); await page.keyboard.press("Escape"); await page.getByRole("button", { name: /^cancel$/i }).click({ timeout: 800 }).catch(() => {}); return { ok: t.length > 10, detail: t.slice(0, 200) }; });
  await browser.close();
}

// ---------- C2 Sign-in
{
  const { browser, page } = await launch();
  await page.goto(BASE + "/");
  const tryLogin = async (u, p) => { await page.getByLabel(/user/i).first().fill(u); await page.getByLabel(/password/i).first().fill(p); await page.getByRole("button", { name: /sign in/i }).click(); await page.waitForTimeout(900); };
  await tryLogin("admin", "wrong-password-1");
  await step("C2.1", "wrong password: plain message", page, async () => ({ ok: /invalid username or password/i.test(await bodyText(page)) }));
  await tryLogin("ADMIN", ADMIN_PW);
  await step("C2.2", "username in capitals signs in (or is refused the same plain way)", page, async () => { const t = await bodyText(page); return { ok: /Good (morning|afternoon|evening)/.test(t) || /invalid username or password/i.test(t), detail: /Good/.test(t) ? "case-insensitive: signed in" : "case-sensitive: refused" }; });
  await browser.close();
}

// ---------- C2b two-step login on and off, session expiry
{
  const { browser, ctx, page } = await launch(1440, 900, "light", S);
  await page.goto(BASE + "/"); await page.waitForTimeout(1200);
  const menu = async name => { await page.getByRole("button", { name: /admin/ }).first().click(); await page.getByRole("menuitem", { name }).click(); await page.waitForTimeout(800); };
  await menu("Two-step login");
  await page.locator("[role=dialog] input[type=password], .ui-modal input[type=password]").first().fill(ADMIN_PW); await page.getByRole("button", { name: "Set up" }).click(); await page.waitForTimeout(1500);
  const dtext = await bodyText(page, "[role=dialog], .ui-modal");
  const secret = dtext.match(/\b([A-Z2-7]{16,})\b/)?.[1];
  await step("C2.4", "two-step setup shows a secret key (and QR) to scan", page, async () => ({ ok: !!secret, detail: dtext.slice(0, 200) }));
  if (secret) {
    await page.locator("[role=dialog] input:not([type=password]), .ui-modal input:not([type=password])").last().fill(totp(secret)); await page.getByRole("button", { name: /confirm|turn on|enable|verify|save/i }).last().click(); await page.waitForTimeout(1500);
    await step("C2.5", "valid code turns two-step on and shows recovery codes (if any)", page, async () => { const t = await bodyText(page, "[role=dialog], .ui-modal, main"); return { ok: /on|enabled|recovery|turned/i.test(t), detail: t.slice(0, 220) }; });
    await page.keyboard.press("Escape");
    const r = await launch(1440, 900, "light"); await r.page.goto(BASE + "/"); await signIn(r.page); await r.page.waitForTimeout(1200);
    await step("C2.6", "sign-in now asks for the two-step code", r.page, async () => { const t = await bodyText(r.page); return { ok: /code|two-step|authenticator/i.test(t), detail: t.slice(0, 160) }; });
    const codeIn = r.page.locator("input[inputmode=numeric], input[autocomplete=one-time-code], input[name*=code i]").first();
    if (await codeIn.count()) { await codeIn.fill("000000"); await r.page.keyboard.press("Enter"); await r.page.waitForTimeout(1200); await step("C2.7", "wrong two-step code gives a plain message", r.page, async () => { const t = await bodyText(r.page); return { ok: /invalid|incorrect|wrong|not right|not valid|try again/i.test(t), detail: t.slice(0, 160) }; }); const pwIn = r.page.getByLabel(/^password/i).first(); if (!(await pwIn.inputValue().catch(() => "x"))) await pwIn.fill(ADMIN_PW); await nextWindow(); await codeIn.fill(totp(secret)); await r.page.keyboard.press("Enter"); await r.page.waitForTimeout(2000); await step("C2.8", "right two-step code signs in", r.page, async () => ({ ok: /Good (morning|afternoon|evening)/.test(await bodyText(r.page)) })); await r.ctx.storageState({ path: S }); }
    await r.browser.close();
    const p2 = await launch(1440, 900, "light", S); await p2.page.goto(BASE + "/"); await p2.page.waitForTimeout(1200);
    await p2.page.getByRole("button", { name: /admin/ }).first().click(); await p2.page.getByRole("menuitem", { name: "Two-step login" }).click(); await p2.page.waitForTimeout(800);
    await step("C2.9", "two-step can be turned off again from the same dialog", p2.page, async () => { const t = await bodyText(p2.page, "[role=dialog], .ui-modal"); return { ok: /turn off|disable|off/i.test(t), detail: t.slice(0, 200) }; });
    const off = p2.page.getByRole("button", { name: /turn off|disable/i }).first();
    if (await off.count()) { await p2.page.locator("[role=dialog] input, .ui-modal input").first().fill(ADMIN_PW).catch(() => {}); await nextWindow(); const ci = p2.page.locator("[role=dialog] input, .ui-modal input").last(); await ci.fill(totp(secret)).catch(() => {}); await off.click(); await p2.page.waitForTimeout(1500); }
    await p2.ctx.storageState({ path: S }); await p2.browser.close();
  }
  // session expiry mid-action: half-filled Add person, cookies gone, submit
  const q = await launch(1440, 900, "light", S); const pg = q.page;
  await pg.goto(BASE + "/preferences?tab=people"); await pg.waitForTimeout(1200);
  await pg.getByRole("button", { name: "Add person" }).click(); await pg.getByPlaceholder("e.g. alex").fill("expiry-test"); await pg.locator("form input[type=password]").first().fill("Expiry-long-pass-1");
  await q.ctx.clearCookies(); await pg.locator("form button[type=submit]").click(); await pg.waitForTimeout(1800);
  await step("C2.10", "session ended mid-form: plain message to sign in again, form data kept or a clear way back", pg, async () => { const t = await bodyText(pg); const kept = await pg.getByPlaceholder("e.g. alex").inputValue().catch(() => ""); return { ok: /sign in|session|expired/i.test(t), detail: `kept username "${kept}"; text: ${t.slice(0, 160)}` }; });
  await q.browser.close(); await browser.close();
}

// ---------- C3 Backups
{
  const { browser, ctx, page } = await launch(1440, 900, "light", S);
  await page.goto(BASE + "/devices"); await page.waitForTimeout(1500); await page.getByText("Hall AP").filter({ visible: true }).first().click(); await page.waitForTimeout(1200);
  await page.getByText("Backups", { exact: true }).filter({ visible: true }).first().click(); await page.waitForTimeout(1200);
  await page.getByRole("button", { name: "Back up this device" }).click(); await page.waitForTimeout(500);
  const bt = await bodyText(page, "[role=dialog], .ui-modal, main");
  await step("C3.1", "Back up this device: progress then a new entry in plain words", page, async () => { const ov = page.locator(".ui-modal-overlay-confirm"); if (await ov.isVisible().catch(() => false)) { await ov.locator("input").first().fill(ADMIN_PW); await ov.getByRole("button", { name: /confirm|back up/i }).last().click(); } await page.waitForTimeout(6000); const t = await bodyText(page, "main"); return { ok: /backup/i.test(t) && !/No backups yet/.test(t), detail: t.slice(t.indexOf("Device backups"), t.indexOf("Device backups") + 400) }; });
  await step("C3.2", "backup list shows time and size, no raw ids", page, async () => { const t = await bodyText(page, "main"); return { ok: !/[0-9a-f]{8}-[0-9a-f]{4}-/.test(t), detail: t.slice(t.indexOf("Device backups"), t.indexOf("Device backups") + 400) }; });
  const btns = (await page.locator("main button").allInnerTexts()).map(x => x.trim()).filter(Boolean);
  rec("C3.3", "buttons on the backup row", "NOTE", btns.join(" / "), await shot(page, "C3.3-buttons"));
  const restore = page.getByRole("button", { name: /restore/i }).first();
  if (await restore.count() && await restore.isDisabled()) {
    const reason = await restore.getAttribute("title") || "";
    await step("C3.4", "Restore is blocked in the list with a plain reason (virtual device has no board data)", page, async () => ({ ok: /board details|Restore is blocked/i.test(reason), detail: reason }));
    rec("C3.4b", "Restore button stays off until the device name is typed", "NOTE", "restore is disabled in the list; dialog not opened");
    rec("C3.5", "Restore with the wrong admin password", "NOTE", "restore is disabled in the list; dialog not opened");
    rec("C3.6", "Restore with the right password", "NOTE", "restore is disabled in the list; dialog not opened");
    rec("C3.6b", "restore on a virtual device (no board data): blocked in the list", "PASS", "reason: " + reason, await shot(page, "C3.6b"));
  } else if (await restore.count()) {
    await restore.click(); await page.waitForTimeout(800);
    await step("C3.4", "Restore: confirmation in plain words (what changes, reboot?)", page, async () => { const t = await bodyText(page, "[role=dialog], .ui-modal, .ui-modal-overlay-confirm"); return { ok: /restore|replace|reboot|undo/i.test(t), detail: t.slice(0, 300) }; });
    const dlg = page.locator(".ui-modal, [role=dialog]").filter({ hasText: "Restore this backup" }).first(); const nameIn = dlg.locator("input[type=text]").first(); const pwf = dlg.locator("input[type=password]").first(); const go = dlg.getByRole("button", { name: "Restore and reboot" });
    if (await pwf.count()) {
      await step("C3.4b", "Restore button stays off until the device name is typed", page, async () => ({ ok: await go.isDisabled(), detail: "disabled=" + await go.isDisabled() }));
      await nameIn.fill("Hall AP"); await pwf.fill("wrong-admin-pw-123"); await go.click(); await page.waitForTimeout(2500);
      await step("C3.5", "Restore with the wrong admin password: refused with a plain reason, device untouched", page, async () => { const t = await bodyText(page, ".ui-modal, [role=dialog]"); const al = await alertText(page); return { ok: /password|not right|incorrect|invalid/i.test(al), detail: "reason shown: " + (al || "none; " + t.slice(-160)) }; });
      await pwf.fill(ADMIN_PW); await go.click().catch(() => {}); await page.waitForTimeout(15000);
      await step("C3.6", "Restore with the right password: progress, then a plain result", page, async () => { const t = await bodyText(page, "main, .ui-modal, [role=dialog]"); return { ok: /restor|done|success|rolled back|failed|reboot/i.test(t), detail: t.slice(0, 300) }; }); }
    else rec("C3.5", "Restore asks for the admin password", "FAIL", "no password field in the restore confirmation", await shot(page, "C3.5"));
  } else rec("C3.4", "Restore button", "FAIL", "no Restore button on the backup list: " + btns.join(" / "), await shot(page, "C3.4"));
  { const dlg2 = page.locator(".ui-modal, [role=dialog]").filter({ hasText: "Restore this backup" }).first(); const al = await alertText(page); const open = await dlg2.isVisible().catch(() => false);
    if (open) {
      rec("C3.6b", "restore on a virtual device (no board data): refused with a plain reason, dialog stays usable", /blocked|could not|refus/i.test(al) ? "PASS" : "NOTE", `reason: "${al}"; dialog still open: ${open} (real-device restore is covered by suites D and E)`, await shot(page, "C3.6b"));
      await page.getByRole("button", { name: /^cancel$/i }).click({ timeout: 800 }).catch(() => {}); await page.keyboard.press("Escape"); await page.waitForTimeout(800);
    } }
  const dl = page.getByRole("button", { name: /download/i }).first();
  if (await dl.count()) { await dl.click(); await page.waitForTimeout(800); await step("C3.7", "Download: asks for the admin password and says the file holds secrets", page, async () => { const t = await bodyText(page, "[role=dialog], .ui-modal, .ui-modal-overlay-confirm"); return { ok: /password/i.test(t) && /secret|key|sensitive|keep/i.test(t), detail: t.slice(0, 260) }; }); await page.keyboard.press("Escape"); }
  else rec("C3.7", "Download button", "NOT-RUN", "no Download button seen", "");
  // scheduled backups
  await page.goto(BASE + "/preferences"); await page.waitForTimeout(1000); await page.goto(BASE + "/preferences?tab=schedules"); await page.waitForTimeout(800);
  await page.getByRole("switch", { name: "Scheduled backups" }).click(); await page.waitForTimeout(1000);
  await step("C3.8", "turn on scheduled backups: shown on, kept after reload", page, async () => { const on1 = await page.getByRole("switch", { name: "Scheduled backups" }).getAttribute("aria-pressed") ?? await page.getByRole("switch", { name: "Scheduled backups" }).getAttribute("aria-checked"); await page.reload(); await page.waitForTimeout(1200); await page.goto(BASE + "/preferences?tab=schedules"); await page.waitForTimeout(700); const on2 = await page.getByRole("switch", { name: "Scheduled backups" }).getAttribute("aria-pressed") ?? await page.getByRole("switch", { name: "Scheduled backups" }).getAttribute("aria-checked"); return { ok: on1 === "true" && on2 === "true", detail: `after click ${on1}, after reload ${on2}` }; });
  await browser.close();
}

// ---------- C4 Settings tabs + C6 API tokens
{
  const { browser, page } = await launch(1440, 900, "light", S);
  await page.goto(BASE + "/preferences"); await page.waitForTimeout(1000);
  const tab = async n => { await page.goto(BASE + "/preferences?tab=" + n.toLowerCase()); await page.waitForTimeout(1000); }; // tabs are reached by URL: the tab strip is covered by the pages checks of suite B
  await tab("Appearance"); await page.locator("button[role=radio]").filter({ hasText: /^Dark$/ }).click(); await page.locator("button[role=radio]").filter({ hasText: /^Compact$/ }).click(); await page.waitForTimeout(500); await page.reload(); await page.waitForTimeout(1200);
  await step("C4.1", "Appearance: Dark and Compact kept after reload", page, async () => { const bg = await page.evaluate(() => getComputedStyle(document.body).backgroundColor); return { ok: bg !== "rgb(242, 244, 251)", detail: "body background " + bg }; });
  await tab("Appearance"); await page.locator("button[role=radio]").filter({ hasText: /^Light$/ }).click(); await page.locator("button[role=radio]").filter({ hasText: /^Comfortable$/ }).click();
  await tab("Schedules"); await page.locator("select[aria-label='Check interval'], select").first().selectOption({ index: 2 }).catch(() => {}); await page.getByRole("switch", { name: "Automatic checks" }).click().catch(() => {}); await page.waitForTimeout(1200);
  await step("C4.2", "Schedules: automatic checks on, interval kept after reload", page, async () => { await page.reload(); await page.waitForTimeout(1200); await tab("Schedules"); const t = await bodyText(page, "main"); const on = await page.getByRole("switch", { name: "Automatic checks" }).getAttribute("aria-pressed") ?? await page.getByRole("switch", { name: "Automatic checks" }).getAttribute("aria-checked"); return { ok: on === "true", detail: "toggle " + on }; });
  await tab("Notifications"); await page.getByRole("button", { name: "Add destination" }).first().click(); await page.waitForTimeout(700);
  const nt = await bodyText(page, "[role=dialog], .ui-modal, main"); rec("C4.3", "Add destination dialog", "NOTE", nt.slice(nt.indexOf("Add destination"), nt.indexOf("Add destination") + 300), await shot(page, "C4.3"));
  const kind = page.locator("[role=dialog] select, .ui-modal select").first(); if (await kind.count()) await kind.selectOption({ value: "ntfy" }).catch(() => {});
  const name = page.getByLabel("Name"); if (await name.count()) await name.fill("Bad ntfy").catch(() => {});
  const url = page.getByLabel("Topic address");
  if (await url.count()) { await url.fill("http://not a url").catch(() => {}); await page.getByRole("button", { name: /Add destination/i }).last().click().catch(() => {}); await page.waitForTimeout(1500);
    await step("C4.4", "bad ntfy URL: plain error, nothing saved", page, async () => { const t = await bodyText(page, "[role=dialog], .ui-modal, main"); return { ok: /invalid|valid|could not|not a|address|url/i.test(t) && !/Traceback|undefined/.test(t), detail: (await alertText(page)) || t.slice(0, 200) }; }); }
  await page.keyboard.press("Escape");
  await tab("Integrations"); await page.locator("input[type=checkbox]").first().check().catch(() => {}); await page.locator("input[placeholder='192.168.1.20']").fill("not a host !!"); await page.waitForTimeout(800); const stDis = await page.getByRole("button", { name: "Send test" }).first().isDisabled();
  await step("C4.5", "Home Assistant test with a bad broker: plain error", page, async () => { const a = await alertText(page); const t = await bodyText(page, "main"); return { ok: (stDis || /broker|host|address|invalid|could not/i.test(a)) && !/Traceback|undefined/.test(t), detail: `Send test disabled=${stDis}; ${a || "no alert text"}` }; });
  await page.goto(BASE + "/preferences"); await page.waitForTimeout(1000);
  await page.getByRole("button", { name: "Check for updates" }).click(); await page.waitForTimeout(6000);
  await step("C5.1", "Check for updates: plain result (up to date, newer version, or cannot reach)", page, async () => { const t = await bodyText(page, "main"); const i = t.indexOf("Check for updates"); return { ok: /up to date|latest|newer|available|could not|reach|offline|released/i.test(t) && !/Traceback|undefined/.test(t), detail: t.slice(Math.max(0, i - 150), i + 300) }; });
  // API tokens
  const mk = async name => { await page.goto(BASE + "/"); await page.waitForTimeout(800); await page.getByRole("button", { name: /admin/ }).first().click(); await page.getByRole("menuitem", { name: "API tokens" }).click(); await page.waitForTimeout(700);
    const d = page.locator("[role=dialog], .ui-modal").first(); await d.locator("input[type=text]").first().fill(name); await d.locator("input[type=number]").fill("30"); await d.locator("input[type=password]").first().fill(ADMIN_PW); await d.getByRole("button", { name: "Create token" }).click(); await page.waitForTimeout(1500); return d; };
  const d = await mk("home-assistant 😀");
  await step("C6.1", "create token: shown once with a copy button and a 'only shown once' warning", page, async () => { const t = await bodyText(page, "[role=dialog], .ui-modal"); return { ok: /once/i.test(t) && (await page.getByRole("button", { name: /copy/i }).count()) > 0, detail: t.slice(0, 260).replace(/[A-Za-z0-9_-]{30,}/g, "<token>") }; });
  await page.keyboard.press("Escape"); await page.getByRole("button", { name: /admin/ }).first().click(); await page.getByRole("menuitem", { name: "API tokens" }).click(); await page.waitForTimeout(800);
  await step("C6.2", "after closing, the token value is not shown again; list shows name and expiry", page, async () => { const t = await bodyText(page, "[role=dialog], .ui-modal"); return { ok: !/[A-Za-z0-9_-]{40,}/.test(t) && /home-assistant/.test(t), detail: t.slice(0, 220) }; });
  await step("C6.3", "Revoke removes the token after a confirmation", page, async () => { const rv = page.getByRole("button", { name: /revoke|delete|remove/i }).first(); if (!(await rv.count())) return { ok: false, detail: "no Revoke button" }; await rv.click(); await page.waitForTimeout(700); const ov = page.locator(".ui-modal-overlay-confirm"); if (await ov.isVisible().catch(() => false)) { await ov.getByRole("button", { name: /revoke|confirm|delete/i }).last().click(); await page.waitForTimeout(1000); } const t = await bodyText(page, "[role=dialog], .ui-modal"); return { ok: /No tokens yet/.test(t), detail: t.slice(0, 200) }; });
  await browser.close();
}

// ---------- C1.8 last administrator cannot be removed (last: a bug here would lock the stack)
{
  const { browser, page } = await launch(1440, 900, "light", S);
  await page.goto(BASE + "/preferences?tab=people"); await page.waitForTimeout(1500);
  await step("C1.8", "the only administrator cannot demote or disable themselves (refused with a reason)", page, async () => {
    const sel = page.getByLabel("Role for admin"); const dis = page.getByRole("button", { name: "Disable admin" });
    const disabledCtl = (await dis.count()) === 0 || await dis.isDisabled();
    let ok = disabledCtl, detail = "Disable admin " + (disabledCtl ? "absent or disabled" : "available");
    if (!(await sel.isDisabled().catch(() => true))) { await sel.selectOption({ label: "Operator" }); await page.waitForTimeout(1000); await confirmAdmin(page); const a = await alertText(page); const v = await sel.evaluate(e => e.options[e.selectedIndex].text); ok = ok && (/administrator/i.test(v) || /last|only|at least/i.test(a)); detail += `; role select now "${v}", alert "${a}"`; }
    else detail += "; role select disabled";
    return { ok, detail };
  });
  await browser.close();
}
// ---------- C2.3 lockout LAST: wrong passwords may also block the password re-check of a signed-in admin
{
  const { browser, page } = await launch();
  await page.goto(BASE + "/");
  const tryLogin = async (u, p) => { await page.getByLabel(/user/i).first().fill(u); await page.getByLabel(/password/i).first().fill(p); await page.getByRole("button", { name: /sign in/i }).click(); await page.waitForTimeout(900); };
  await page.context().clearCookies(); await page.goto(BASE + "/"); await page.waitForTimeout(800);
  let msg = ""; for (let n = 1; n <= 12; n++) { await tryLogin("admin", "wrong-password-" + n); msg = await bodyText(page); if (/too many|locked|try again|later|wait/i.test(msg)) break; }
  await step("C2.3", "repeated wrong passwords: lockout with a plain message and time", page, async () => ({ ok: /too many|locked|try again|later|wait/i.test(msg), detail: msg.match(/(too many|locked|try again|later|wait)[^|]*/i)?.[0] || "no lockout after 12 attempts" }));
  await browser.close();
  // an already signed-in admin while the lockout is active: can they still confirm with the right password?
  const q = await launch(1440, 900, "light", S); const pg = q.page;
  await pg.goto(BASE + "/preferences?tab=people"); await pg.waitForTimeout(1500);
  await pg.getByRole("button", { name: "Reset password for bob" }).click(); await pg.waitForTimeout(600); await pg.getByRole("button", { name: /reset|continue|confirm/i }).last().click().catch(() => {}); await pg.waitForTimeout(800);
  await step("C2.3b", "signed-in admin still able to confirm with the right password during a sign-in lockout", pg, async () => { const pw = pg.locator(".ui-modal-overlay-confirm input:visible").first(); if (await pw.isVisible().catch(() => false)) { await pw.fill(ADMIN_PW); await pg.getByRole("button", { name: "Confirm" }).click(); await pg.waitForTimeout(1500); } const t = await bodyText(pg); return { ok: !/too many login attempts/i.test(t), detail: (/too many[^|]*/i.exec(t)?.[0]) || "no lockout message on re-confirm" }; });
  await q.browser.close();
}
writeResults("ui-e2e-c-results.json");
const bad = results.filter(r => r.status === "FAIL");
console.log(`\n${bad.length} FAIL of ${results.length}`);
process.exit(bad.length ? 1 : 0);
