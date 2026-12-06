// Suite G: Map L-shaped room button. Fresh stack, no devices needed. UI only.
// Usage: OM_BASE=http://127.0.0.1:18107 OM_SETUP_CODE=... node scripts/ui-e2e/g.mjs
import { launch, BASE, env, step, shot, bodyText, createAdmin, signIn, writeResults } from "./lib.mjs";

const code = env("OM_SETUP_CODE");
if (!code) { console.error("set OM_SETUP_CODE"); process.exit(2); }
const { browser, page } = await launch();
await createAdmin(page, code); await page.waitForTimeout(2000);
await page.getByRole("checkbox").check(); await page.getByRole("button", { name: /continue to sign in/i }).click();
await signIn(page); await page.waitForTimeout(2500);
await page.goto(BASE + "/map"); await page.waitForTimeout(2000);
await page.getByRole("button", { name: /^Edit/ }).first().click(); await page.waitForTimeout(500);
await step("G1.1", "Map editor shows an L-shaped room button", page, async () => ({ ok: (await page.getByRole("button", { name: "L-shaped room" }).count()) === 1 }));
await page.getByRole("button", { name: "L-shaped room" }).click(); await page.waitForTimeout(1500);
await step("G1.2", "one click makes a joined shape (inspector says Joined parts, Split offered)", page, async () => {
  const t = await bodyText(page);
  return { ok: /2 joined parts/.test(t) && (await page.getByRole("button", { name: "Split" }).count()) > 0, detail: t.slice(0, 200) };
});
await shot(page, "g-l-room");
await page.waitForTimeout(2500);
await page.reload(); await page.waitForTimeout(2500);
await page.getByRole("button", { name: /^Edit/ }).first().click(); await page.waitForTimeout(500);
await step("G1.3", "the L-shaped room is saved: still there after reload", page, async () => {
  const t = await bodyText(page);
  return { ok: /Room 1/.test(t), detail: t.slice(0, 160) };
});
await page.mouse.click(475, 600); await page.waitForTimeout(600); // the tall part of the L at 1440x900
await step("G1.4", "Split separates the parts again", page, async () => {
  const b = page.getByRole("button", { name: "Split" }); if (!(await b.count())) return { ok: false, detail: "no Split" };
  await b.first().click(); await page.waitForTimeout(1500);
  return { ok: !/joined parts/.test(await bodyText(page)) && (await page.getByRole("button", { name: "Join into one room" }).count()) > 0 };
});
writeResults("ui-e2e-g-results.json"); await browser.close();
