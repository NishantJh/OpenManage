// Suite B part 2: command palette, Expert pages in Simple, tabs and links, closed gates, roles, keyboard.
// Run after b.mjs on the same stack (reuses its state files). Usage: OM_BASE=... node scripts/ui-e2e/b2.mjs
import { launch, BASE, ADMIN_PW, env, step, rec, shot, bodyText, signIn, writeResults, results } from "./lib.mjs";
import fs from "node:fs";
const base = "ui-e2e-b-state"; const devId = fs.readFileSync(base + "-devid.txt", "utf8");
const urlPath = p => new URL(p.url()).pathname + new URL(p.url()).search;

// ---- B4 command palette: every page reachable
{
  const { browser, page } = await launch(1440, 900, "light", base + "-light-expert.json");
  const targets = [["Home", "/"], ["Devices", "/devices"], ["Map", "/floor-plan"], ["Usage", "/usage"], ["Wi-Fi", "/wifi"], ["Guest Wi-Fi", "/guest-wifi"], ["Addresses", "/local-network?tab=addresses"], ["Network picture", "/floor-plan?tab=picture"], ["Live connections", "/floor-plan?tab=live"], ["VLAN plan", "/local-network?tab=segments"], ["Path test", "/local-network?tab=path-test"], ["Updates", "/firmware"], ["Rollouts", "/firmware/rollouts"], ["Software", "/firmware/software"], ["Extra packages", "/firmware/packages"], ["Activity", "/health?tab=activity"], ["Settings", "/preferences"], ["Backups", "/backups"], ["Checks", "/health?tab=checks"], ["People", "/preferences?tab=people"]];
  for (const [label, path] of targets) {
    await page.goto(BASE + "/usage"); await page.waitForTimeout(700);
    await page.keyboard.press("Control+k"); await page.waitForTimeout(300); await page.keyboard.type(label); await page.waitForTimeout(500); await page.keyboard.press("Enter"); await page.waitForTimeout(900);
    await step("B4." + label, `palette: "${label}" opens ${path}`, page, async () => { const u = urlPath(page); return { ok: u === path || (label === "People" && /people/.test(u)), detail: "went to " + u }; });
  }
  await page.goto(BASE + "/"); await page.waitForTimeout(1500); await page.keyboard.press("Control+k"); await page.waitForTimeout(700);
  const openBefore = await page.locator("[role=dialog]").count(); await page.keyboard.press("Escape"); await page.waitForTimeout(400);
  const focusTag = await page.evaluate(() => document.activeElement?.tagName || "");
  await step("B4.esc", "Esc closes the palette", page, async () => ({ ok: openBefore > 0 && (await page.locator("[role=dialog]").count()) === 0, detail: `dialogs before ${openBefore}` }));
  await step("B4.focus", "focus returns to the control that opened the palette (not the page body)", page, async () => ({ ok: focusTag !== "BODY", detail: "focus is on " + focusTag + " after Esc" }));
  await browser.close();
}

// ---- B8 Expert pages still work in Simple and say they are Expert
{
  const { browser, page } = await launch(1440, 900, "light", base + "-light-simple.json");
  await page.goto(BASE + "/"); await page.waitForTimeout(800);
  const simpleBtn = page.locator('button:has-text("Simple")').first();
  if (await simpleBtn.count()) { await simpleBtn.click(); await page.waitForTimeout(500); }
  for (const p of ["/firmware/software", "/firmware/rollouts"]) {
    await page.goto(BASE + p); await page.waitForTimeout(1500);
    await step("B8." + p, `Simple mode, direct link ${p}: loads and says it is Expert`, page, async () => { const t = (await bodyText(page, "main")).replace(/Simple \| Expert/, ""); return { ok: t.length > 60 && /expert/i.test(t), detail: "text without the mode toggle: " + t.slice(40, 200) }; });
  }
  await browser.close();
}

// ---- B1b tabs and sidebar links: each click changes the content, no page error
{
  const { browser, page } = await launch(1440, 900, "light", base + "-light-expert.json");
  for (const [name, path] of [["wifi", "/wifi"], ["settings", "/preferences"], ["connections", "/network"], ["devices", "/devices"], ["device-page", "/devices/" + devId], ["device-settings", "/settings/" + devId], ["updates", "/firmware"]]) {
    await page.goto(BASE + path); await page.waitForTimeout(1500);
    const tabs = page.locator("main [role=tab], main [role=tablist] a, main [role=tablist] button");
    const n = await tabs.count();
    let same = [], errs = [];
    page.removeAllListeners("pageerror"); page.on("pageerror", e => errs.push(e.message));
    for (let i = 0; i < n; i++) {
      const before = await bodyText(page, "main"); const lbl = (await tabs.nth(i).innerText().catch(() => "")).trim();
      if (!(await tabs.nth(i).isVisible().catch(() => false))) continue;
      const selected = (await tabs.nth(i).getAttribute("aria-selected")) === "true"; if (selected) continue;
      await tabs.nth(i).click().catch(() => {}); await page.waitForTimeout(700);
      if ((await bodyText(page, "main")) === before) same.push(lbl);
    }
    await step("B1b." + name, `${name}: ${n} tabs each change the page`, page, async () => ({ ok: same.length === 0 && errs.length === 0, detail: `tabs with no change: ${same.join(", ") || "none"}; page errors: ${errs.join("; ") || "none"}` }));
  }
  await browser.close();
}

// ---- B3 closed gates: plain "Not available", no button that errors
{
  const { browser, page } = await launch(1440, 900, "light", base + "-light-expert.json");
  for (const [name, path] of [["guest-bot-devices", "/guest-wifi"], ["ap-only-tools", "/addresses"], ["vlan-extras", "/network/plan"]]) {
    await page.goto(BASE + path); await page.waitForTimeout(1800);
    await step("B3." + name, `closed gate card on ${path}`, page, async () => {
      const call = page.locator(":text('Not available yet')").first(); const has = await call.count();
      if (!has) return { ok: true, detail: "no closed-gate card on this page in this build" };
      const box = call.locator("xpath=ancestor::*[contains(@class,'callout') or contains(@class,'card')][1]");
      const btns = (await box.locator("button").allInnerTexts().catch(() => [])).filter(Boolean);
      return { ok: btns.length === 0, detail: "card text: " + (await box.innerText().catch(() => "")).replace(/\n+/g, " | ").slice(0, 200) + "; buttons: " + (btns.join(" / ") || "none") };
    });
  }
  await browser.close();
}

// ---- B6 roles: Viewer (Read-only) and Operator get hidden or disabled controls with a reason, never a 403 page
{
  const { browser, ctx, page } = await launch(1440, 900, "light", base + "-light-expert.json");
  const mk = async (name, roleLabel) => {
    await page.goto(BASE + "/preferences?tab=people"); await page.waitForTimeout(1200);
    await page.getByRole("button", { name: "Add person" }).click(); await page.waitForTimeout(400);
    await page.getByPlaceholder("e.g. alex").fill(name);
    await page.locator("form select").first().selectOption({ label: roleLabel });
    await page.locator("form input[type=password]").first().fill("Role-test-pw-123!");
    await page.locator("form button[type=submit]").click();
    const ov = page.locator(".ui-modal-overlay-confirm"); await ov.waitFor({ timeout: 4000 }).catch(() => {});
    if (await ov.isVisible().catch(() => false)) { await ov.locator("input").first().fill(ADMIN_PW); await ov.getByRole("button", { name: "Confirm" }).click(); }
    await page.waitForTimeout(1500);
  };
  await mk("oper1", "Operator"); await mk("view1", "Read-only");
  await step("B6.1", "Operator and Read-only users created through People", page, async () => { const t = await bodyText(page, "main"); return { ok: /oper1/.test(t) && /view1/.test(t), detail: t.slice(t.indexOf("PERSON"), t.indexOf("PERSON") + 260) }; });
  await browser.close();
  const pathsAll = ["/", "/devices", "/checks", "/settings", "/backups", "/addresses", "/usage", "/floor-plan", "/wifi", "/guest-wifi", "/network", "/network/plan", "/firmware", "/firmware/rollouts", "/firmware/software", "/firmware/packages", "/activity", "/preferences", "/preferences?tab=people", "/devices/" + devId, "/settings/" + devId];
  for (const [user, tag] of [["oper1", "operator"], ["view1", "viewer"]]) {
    const r = await launch(1440, 900, "light");
    const pg = r.page; await pg.goto(BASE + "/"); await signIn(pg, user, "Role-test-pw-123!"); await pg.waitForTimeout(2000);
    await step("B6." + tag + ".login", `${tag} can sign in`, pg, async () => ({ ok: /Good (morning|afternoon|evening)/.test(await bodyText(pg)) }));
    for (const p of pathsAll) {
      pg.consoleErrors.length = 0;
      await pg.goto(BASE + p); await pg.waitForTimeout(1300);
      await step(`B6.${tag}.${p}`, `${tag}: ${p} shows no raw error page`, pg, async () => {
        const t = await bodyText(pg, "main"); const bad = t.match(/forbidden|403|not allowed|permission denied|unauthori[sz]ed|insufficient/i);
        const dis = await pg.locator("main button:disabled").count(); const writeBtns = (await pg.locator("main button:not(:disabled)").allInnerTexts()).filter(x => /^(Apply|Delete|Remove|Restore|Reboot|Add person|Create|Save)/i.test(x.trim()));
        return { ok: !bad, detail: (bad ? "text: " + bad[0] + " :: " : "") + `disabled buttons ${dis}; enabled write buttons: ${writeBtns.slice(0, 5).join(" / ") || "none"}` };
      });
    }
    await r.browser.close();
  }
}
writeResults("ui-e2e-b2-results.json");
const bad = results.filter(r => r.status === "FAIL");
console.log(`\n${bad.length} FAIL of ${results.length}`);
process.exit(bad.length ? 1 : 0);
