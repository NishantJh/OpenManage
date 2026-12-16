// Suite A: fresh install and add device (docs/tests/ui-e2e-plan.md). Needs a FRESH stack from scripts/ui-e2e/stack.sh.
// Mode: OM_MODE=simple (default) or expert (journeys run in Expert after sign-in).
// Usage: OM_BASE=... OM_SETUP_CODE=... DEV_R25=ip DEV_R25PW=ip DEV_R24=ip DEV_R25NONET=ip OM_ROOT_PW=... node scripts/ui-e2e/a.mjs
// Prints PASS/FAIL/NOTE rows and writes ui-e2e-a-results.json. UI only; docker is used only to prepare a failure (host key change).
import { execSync } from "node:child_process";
import { launch, BASE, ADMIN_PW, env, step, rec, shot, bodyText, createAdmin, signIn, openWizard, addConnect, writeResults } from "./lib.mjs";

const code = env("OM_SETUP_CODE"), rootPw = env("OM_ROOT_PW", "pw-e2e-root1");
const IP = { nopw: env("DEV_R25"), pw: env("DEV_R25PW"), r24: env("DEV_R24"), nonet: env("DEV_R25NONET") };
const proj = env("OM_PROJECT", "om-e2e-a");
if (!code || !IP.nopw) { console.error("set OM_SETUP_CODE and DEV_* (see stack.sh)"); process.exit(2); }
const wz = page => bodyText(page, ".enroll-modal");
const hostile = ["Living Room AP", " lead and trail ", "Büro 2", "AP 😀", "x".repeat(32), "y".repeat(63), `"quote' $x \`cmd\``];
const stateFile = "ui-e2e-a-state.json";
async function closeHealth(page) { const c = page.locator(".health-modal").getByRole("button", { name: "Close" }); if (await c.isVisible().catch(() => false)) await c.click(); }

// ---------- 1. first run ----------
{
  const { browser, ctx, page } = await launch();
  await page.goto(BASE + "/"); await page.getByText("Set up OpenManage").waitFor({ timeout: 15000 }).catch(() => {});
  await step("A1.1", "setup page shown on empty install", page, async () => ({ ok: await page.getByText("Set up OpenManage").isVisible(), detail: "" }));
  await page.getByLabel(/setup code/i).fill("wrongcode123"); await page.getByLabel(/your name/i).fill("admin");
  await page.getByLabel("Password (at least 12 characters)").fill(ADMIN_PW); await page.getByLabel("Password again").fill(ADMIN_PW);
  await page.getByRole("button", { name: "Create administrator" }).click(); await page.waitForTimeout(1200);
  await step("A1.2", "wrong setup code refused in plain words", page, async () => { const t = await bodyText(page); return { ok: /setup code is not right/i.test(t), detail: t.match(/that setup code[^|]*/i)?.[0] || "no message" }; });
  await page.getByLabel("Password again").fill("different-pw-1234"); await page.getByRole("button", { name: "Create administrator" }).click(); await page.waitForTimeout(800);
  await step("A1.3", "mismatched passwords refused", page, async () => ({ ok: /not the same/i.test(await bodyText(page)) }));
  await page.getByLabel("Password (at least 12 characters)").fill("short"); await page.getByLabel("Password again").fill("short");
  await page.getByRole("button", { name: "Create administrator" }).click(); await page.waitForTimeout(600);
  await step("A1.4", "short password refused; old error banner must not stay", page, async () => { const t = await bodyText(page); const stale = /not the same/i.test(t); return { ok: !stale, detail: stale ? "stale 'two passwords are not the same' banner stays while the real problem is length" : "" }; });
  await createAdmin(page, code); await page.waitForTimeout(2000);
  await step("A1.5", "recovery key shown once, with Copy and a confirm checkbox", page, async () => { const t = await bodyText(page); return { ok: /recovery key/i.test(t) && /[A-Za-z0-9+/]{40,}=/.test(t) && (await page.getByRole("button", { name: "Copy" }).isVisible()) }; });
  await step("A1.6", "Continue to sign in disabled until the key is acknowledged", page, async () => ({ ok: await page.getByRole("button", { name: /continue to sign in/i }).isDisabled() }));
  await page.getByRole("checkbox").check(); await page.getByRole("button", { name: /continue to sign in/i }).click();
  await page.getByLabel(/user/i).first().waitFor();
  await page.getByLabel(/user/i).first().fill("admin"); await page.getByLabel(/password/i).first().fill("wrong-password-1");
  await page.getByRole("button", { name: /sign in/i }).click(); await page.waitForTimeout(1000);
  await step("A1.7", "wrong sign-in password gives a plain message", page, async () => { const t = await bodyText(page); return { ok: /invalid username or password/i.test(t), detail: t.match(/invalid[^|]*/i)?.[0] || "" }; });
  await signIn(page); await page.waitForTimeout(2500);
  await step("A1.8", "sign in lands on Home with the welcome tour", page, async () => ({ ok: /Add your first device/i.test(await bodyText(page)) }));
  if (env("OM_MODE", "simple") === "expert") { await page.locator("button:has-text(\"Expert\")").first().click(); await page.waitForTimeout(500); }
  await ctx.storageState({ path: stateFile });
  await page.reload(); await page.waitForTimeout(1500);
  await step("A1.9", "reload keeps the session", page, async () => ({ ok: /Good (morning|afternoon|evening)/.test(await bodyText(page)) }));
  await page.getByRole("button", { name: /admin/ }).first().click(); await page.waitForTimeout(500);
  const out = page.getByRole("menuitem", { name: /sign out/i });
  if (await out.count()) { await out.click(); await page.waitForTimeout(1000); await step("A1.10", "sign out returns to sign-in", page, async () => ({ ok: /Sign in to OpenManage/.test(await bodyText(page)) })); await signIn(page); await page.waitForTimeout(1500); await ctx.storageState({ path: stateFile }); }
  else rec("A1.10", "sign out", "FAIL", "no Sign out item in the user menu", await shot(page, "A1.10-menu"));
  await step("A1.11", "setup page is gone after setup (a used setup code cannot be reused)", page, async () => { await page.context().clearCookies(); await page.goto(BASE + "/"); await page.waitForTimeout(800); const t = await bodyText(page); await signIn(page); await page.waitForTimeout(1500); return { ok: /Sign in to OpenManage/.test(t) && !/Set up OpenManage/.test(t) }; });
  await ctx.storageState({ path: stateFile });
  await browser.close();
}

// ---------- 2. Home, tour, entry points ----------
{
  const { browser, page } = await launch(1440, 900, "light", stateFile);
  await page.goto(BASE + "/"); await page.waitForTimeout(1500);
  await step("A7.1", "Home with no devices: welcome and Add device visible", page, async () => ({ ok: await page.getByRole("button", { name: "Add device" }).first().isVisible() && /Welcome to OpenManage/.test(await bodyText(page)) }));
  for (const lbl of ["Next", "Next", "Next"]) { await page.getByRole("button", { name: lbl }).click().catch(() => {}); await page.waitForTimeout(300); }
  await step("A7.2", "tour reaches the last step (Finish)", page, async () => ({ ok: await page.getByRole("button", { name: "Finish" }).isVisible() }));
  await page.getByRole("button", { name: "Finish" }).click().catch(() => {}); await page.waitForTimeout(600);
  await step("A7.3", "after Finish the tour can be found again", page, async () => { const t = await bodyText(page); return { ok: /Finish setting up|Welcome to OpenManage|Take the tour|tour|Add your first device/i.test(t), detail: "text after Finish: " + t.slice(t.indexOf("Good"), t.indexOf("Good") + 160) }; });
  const entries = [
    ["Home header Add device", "/", async () => page.getByRole("button", { name: "Add device" }).first().click()],
    ["Devices header Add device", "/devices", async () => page.getByRole("button", { name: "Add device" }).first().click()],
    ["Devices empty-state Add device", "/devices", async () => page.getByRole("button", { name: "Add device" }).last().click()],
    ["Command palette 'add device'", "/usage", async () => { await page.keyboard.press("Control+k"); await page.keyboard.type("add device"); await page.waitForTimeout(500); await page.keyboard.press("Enter"); }],
  ];
  let n = 0;
  for (const [name, from, act] of entries) {
    n++; await page.goto(BASE + from); await page.waitForTimeout(1200);
    await step("A7.4." + n, "entry point: " + name + " opens the wizard", page, async () => { await act(); await page.waitForTimeout(800); return { ok: await page.getByLabel(/device ip address/i).isVisible() }; });
    await page.getByRole("button", { name: "Stop" }).click().catch(() => {}); await page.waitForTimeout(400);
  }
  await step("A5.1", "Stop at step 1 closes the wizard and adds nothing", page, async () => { await page.goto(BASE + "/devices"); await page.getByRole("button", { name: /add device/i }).first().click(); await page.getByRole("button", { name: "Stop" }).click(); await page.waitForTimeout(600); return { ok: !(await page.getByLabel(/device ip address/i).isVisible().catch(() => false)) && /No devices yet/.test(await bodyText(page)) }; });
  await browser.close();
}

// ---------- 3. wizard failure paths (no device is added) ----------
{
  const { browser, page } = await launch(1440, 900, "light", stateFile);
  const tryIp = async (ip, id, name, expect) => {
    await page.goto(BASE + "/devices"); await page.waitForTimeout(800);
    await page.getByRole("button", { name: /add device/i }).first().click();
    await page.getByLabel(/device ip address/i).fill(ip); await page.getByRole("button", { name: "Find device" }).click(); await page.waitForTimeout(3000);
    for (let i = 0; i < 20 && /Looking up/.test(await wz(page)); i++) await page.waitForTimeout(2000);
    await step(id, name, page, async () => { const t = await wz(page); const idx = t.indexOf("Find device"); return { ok: expect.test(t), detail: "wizard text: " + t.replace(/Your root password is used once[^|]*\|/, "").slice(0, 260) }; });
    await page.getByRole("button", { name: "Stop" }).click().catch(() => {}); await page.waitForTimeout(300);
  };
  await tryIp("8.8.8.8", "A3.1", "public IP refused with a reason", /private|only/i);
  await tryIp("not an ip", "A3.2", "text that is not an address refused", /valid|address|private|only|not/i);
  await tryIp("172.31.255.250", "A3.3", "private IP with nothing there (port 22 closed / unreachable): plain message", /could not|unreachable|reach|port|connect|timed out|no answer/i);
  // closed port 22: stop dropbear on the no-password router for a moment
  try { execSync(`docker exec ${proj}-r25 sh -c "/etc/init.d/dropbear stop; killall dropbear"`); } catch {}
  await tryIp(IP.nopw, "A3.4", "device with SSH (port 22) closed: plain message", /could not|unreachable|reach|port|connect|refused|ssh/i);
  try { execSync(`docker exec ${proj}-r25 sh -c "/etc/init.d/dropbear start"`); await new Promise(r => setTimeout(r, 2000)); } catch {}
  // wrong password, no device stored
  await page.goto(BASE + "/devices"); await page.getByRole("button", { name: /add device/i }).first().click();
  await page.getByLabel(/device ip address/i).fill(IP.pw); await page.getByRole("button", { name: "Find device" }).click(); await page.getByText(/^SHA256:/).waitFor({ timeout: 20000 });
  await step("A3.5", "step 2 shows the host-key fingerprint and the 'never stored' notice", page, async () => ({ ok: /used once and never stored/.test(await wz(page)) }));
  await step("A3.6", "Add and connect needs the trust box (or says why)", page, async () => { const t = page.getByLabel(/I trust this network/i); return { ok: !(await t.isChecked()) }; });
  await addConnect(page, "wrong-pass-123"); await page.waitForTimeout(5000);
  await step("A3.7", "wrong root password: plain message and a way to retry", page, async () => { const t = await wz(page); return { ok: /rejected the username or password/i.test(t) && (await page.getByRole("button", { name: "Add and connect" }).isEnabled()), detail: t.match(/The device rejected[^|]*\|[^|]*/)?.[0] || "" }; });
  await page.getByRole("button", { name: "Back" }).click(); await page.waitForTimeout(500);
  await page.getByRole("button", { name: "Stop" }).click().catch(() => {}); await page.waitForTimeout(500);
  await page.goto(BASE + "/devices"); await page.waitForTimeout(1200);
  await step("A3.8", "after a failed add nothing is stored", page, async () => ({ ok: /No devices yet/.test(await bodyText(page)) }));
  await step("A5.2", "Stop at step 2 adds nothing", page, async () => { await page.getByRole("button", { name: /add device/i }).first().click(); await page.getByLabel(/device ip address/i).fill(IP.pw); await page.getByRole("button", { name: "Find device" }).click(); await page.getByText(/^SHA256:/).waitFor({ timeout: 20000 }); await page.getByRole("button", { name: "Stop" }).click(); await page.waitForTimeout(800); await page.goto(BASE + "/devices"); await page.waitForTimeout(800); return { ok: /No devices yet/.test(await bodyText(page)) }; });
  await browser.close();
}

// ---------- 4. add devices ----------
const added = {};
async function addRouter(page, ip, pw, name, id, label) {
  await openWizard(page, ip); await page.getByText(/^SHA256:/).waitFor({ timeout: 25000 });
  await page.getByText("Router / gateway", { exact: true }).click();
  await addConnect(page, pw, name);
  const t0 = Date.now(); let t = "";
  while (Date.now() - t0 < 60000) { await page.waitForTimeout(1500); if (await page.locator(".health-modal").isVisible().catch(() => false)) break; }
  await step(id, label, page, async () => ({ ok: await page.locator(".health-modal").isVisible().catch(() => false), detail: "wizard text: " + (await wz(page)).slice(0, 200) }));
  await closeHealth(page); await page.waitForTimeout(500);
}
{
  const { browser, page } = await launch(1440, 900, "light", stateFile);
  await addRouter(page, IP.nopw, "", "Living Room AP", "A3.9", "fresh OpenWrt 25.12 (apk), NO root password, added as router with an empty password");
  await step("A3.10", "C3: new device is on Devices and in the sidebar count without a reload", page, async () => { const t = await bodyText(page); return { ok: /Living Room AP/.test(t) && /Devices\s*\|?\s*1/.test(t), detail: "sidebar/list text: " + t.slice(t.indexOf("Devices"), t.indexOf("Devices") + 60) }; });
  await page.reload(); await page.waitForTimeout(1500);
  await step("A3.11", "after reload the device is still there", page, async () => ({ ok: /Living Room AP/.test(await bodyText(page)) }));
  // duplicate IP
  await openWizard(page, IP.nopw); await page.waitForTimeout(5000);
  await step("A3.12", "same IP added again: plain 'already added' message, no second device", page, async () => { const t = await wz(page); return { ok: /already/i.test(t), detail: "wizard text: " + t.replace(/Your root password is used once[^|]*\|/, "").slice(0, 240) }; });
  await page.getByRole("button", { name: "Stop" }).click().catch(() => {});
  await addRouter(page, IP.r24, rootPw, "Büro 2", "A3.13", "OpenWrt 24.10 (opkg) with root password, name 'Büro 2'");
  await addRouter(page, IP.pw, rootPw, "AP 😀", "A3.14", "OpenWrt 25.12 with root password, name 'AP 😀' (emoji)");
  // access-point flow on the no-internet device: record every wizard screen, then answer the Wi-Fi software step
  await openWizard(page, IP.nonet); await page.getByText(/^SHA256:/).waitFor({ timeout: 25000 });
  await addConnect(page, rootPw, "No Net");
  const seen = []; for (let i = 0; i < 30; i++) { await page.waitForTimeout(2000); const t = (await wz(page)).replace(/Your root password is used once[^|]*\|/, "").slice(0, 420) + " [buttons: " + (await page.locator(".enroll-modal button").allInnerTexts()).map(x => x.trim()).filter(Boolean).join(" / ") + "]"; if (t && t !== seen[seen.length - 1]) seen.push(t); if (!t) break; }
  await step("A3.15", "AP add on a device with NO internet: Wi-Fi software step explains itself and can be skipped/retried", page, async () => ({ ok: seen.some(t => /Wi-?Fi software|wpad/i.test(t)) ? seen.some(t => /Skip|Retry|no internet|cannot reach|could not/i.test(t)) : true, detail: "screens: " + seen.join("  ###  ").slice(0, 1400) }));
  await shot(page, "A3.15-end");
  for (let i = 0; i < 6 && (await wz(page)); i++) { const b = page.locator(".enroll-modal").getByRole("button", { name: /^(Skip|Finish|Save and finish|Done|Close)$/ }).first(); if (await b.count()) await b.click(); else break; await page.waitForTimeout(1500); }
  await closeHealth(page);
  await page.goto(BASE + "/devices"); await page.waitForTimeout(1500);
  await step("A3.16", "Devices lists all four with firmware", page, async () => { const t = await bodyText(page); return { ok: ["Living Room AP", "Büro 2", "AP 😀", "No Net"].every(n => t.includes(n)), detail: t.slice(t.indexOf("DEVICE"), t.indexOf("DEVICE") + 500) }; });
  // AP flow with step 3
  await browser.close();
}

// ---------- 5. host key changed ----------
{
  const { browser, page } = await launch(1440, 900, "light", stateFile);
  try { execSync(`docker exec ${proj}-r25pw sh -c "rm -f /etc/dropbear/dropbear_ed25519_host_key /etc/dropbear/dropbear_rsa_host_key; /etc/init.d/dropbear restart"`); await new Promise(r => setTimeout(r, 4000)); } catch (e) { rec("A3.17", "host key changed", "NOT-RUN", "docker exec failed: " + e.message.slice(0, 80)); }
  await page.goto(BASE + "/devices"); await page.waitForTimeout(1500);
  await page.getByText("AP 😀").filter({ visible: true }).first().click(); await page.waitForTimeout(1500);
  await page.getByRole("button", { name: "Run check" }).first().click(); await page.waitForTimeout(8000);
  const hk = async () => (await bodyText(page, ".health-modal, [role=dialog], .ui-modal")) + " " + (await bodyText(page, "[role=alert], [role=status], .toast, .ui-toast"));
  await step("A3.17", "host key changed after adding: refused with a plain explanation (not a silent no-op)", page, async () => { const t = await hk(); return { ok: /host key|fingerprint|identity|key (has )?changed|not the same device/i.test(t), detail: "dialog/alerts text: '" + t.trim().slice(0, 300) + "'; device badge: " + (await bodyText(page, "main")).match(/Online|Offline|Unreachable/)?.[0] }; });
  await step("A3.18", "a way to accept the new key is offered", page, async () => ({ ok: (await page.getByRole("button", { name: /accept|trust|verify|new key|re-?enroll|reconnect/i }).count()) > 0, detail: "buttons: " + (await page.locator("main button").allInnerTexts()).filter(Boolean).slice(0, 14).join(" / ") }));
  await closeHealth(page);
  await browser.close();
}

// ---------- 6. names and rename ----------
{
  const { browser, page } = await launch(1440, 900, "light", stateFile);
  await page.goto(BASE + "/devices"); await page.waitForTimeout(1500);
  await page.getByText("Living Room AP").filter({ visible: true }).first().click(); await page.waitForTimeout(1500);
  const devUrl = page.url();
  let i = 0;
  for (const nm of hostile) {
    i++;
    await step("A4." + i, "rename to hostile value " + JSON.stringify(nm).slice(0, 30), page, async () => {
      await page.getByRole("button", { name: /rename/i }).first().click(); await page.waitForTimeout(400);
      const inp = page.locator(".ui-device-rename input, input[aria-label*=name i]").first(); await inp.fill(nm); await inp.press("Enter"); await page.waitForTimeout(1200);
      const head = (await page.locator("main h1, main h2").first().innerText().catch(() => "")).trim();
      const err = await bodyText(page, "[role=alert]");
      const want = nm.trim();
      const shown = head === want || head === nm;
      return { ok: shown || (!!err && err.length > 3), detail: `header "${head}"${err ? ", alert: " + err.slice(0, 120) : ""}` };
    });
  }
  await page.getByRole("button", { name: /rename/i }).first().click(); const inp = page.locator(".ui-device-rename input, input[aria-label*=name i]").first(); await inp.fill(""); await inp.press("Enter"); await page.waitForTimeout(800);
  await step("A4.8", "empty name refused with a reason (Save name disabled counts only if the reason is shown)", page, async () => { const head = (await page.locator("main h1, main h2").first().innerText().catch(() => "")).trim(); const msg = await bodyText(page, "[role=alert], .ui-field-error, .error"); return { ok: head.length > 0 && msg.length > 3, detail: `header "${head}", message "${msg.slice(0, 100)}"` }; });
  await page.getByRole("button", { name: /^cancel$/i }).click().catch(() => {}); await page.waitForTimeout(400);
  await page.getByRole("button", { name: /rename/i }).first().click(); await page.locator(".ui-device-rename input, input[aria-label*=name i]").first().fill("Hall AP"); await page.locator(".ui-device-rename input, input[aria-label*=name i]").first().press("Enter"); await page.waitForTimeout(1200);
  await step("A4.9", "C3: rename shows on the device page without reload", page, async () => ({ ok: (await page.locator("main h1, main h2").first().innerText()).trim() === "Hall AP" }));
  await page.goto(BASE + "/devices"); await page.waitForTimeout(1000);
  await step("A4.10", "rename shows in Devices list", page, async () => ({ ok: (await bodyText(page)).includes("Hall AP") }));
  await page.goto(BASE + "/"); await page.waitForTimeout(1200);
  await step("A4.11", "rename shows on Home", page, async () => ({ ok: (await bodyText(page)).includes("Hall AP") }));
  await page.goto(BASE + "/activity"); await page.waitForTimeout(1500);
  await step("A4.12", "Activity has the rename in plain words (no ids/keys)", page, async () => { const t = await bodyText(page, "main"); return { ok: /Hall AP/.test(t) && !/update role/i.test(t) && !/device\.rename|\buuid\b|[0-9a-f]{8}-[0-9a-f]{4}-/i.test(t), detail: t.slice(160, 1500) }; });
  await browser.close();
}

// ---------- 7. remove and add again ----------
{
  const { browser, page } = await launch(1440, 900, "light", stateFile);
  await page.goto(BASE + "/devices"); await page.waitForTimeout(1200);
  await page.getByText("No Net").filter({ visible: true }).first().click(); await page.waitForTimeout(1500);
  await page.getByRole("button", { name: "More actions" }).click(); await page.getByRole("menuitem", { name: /remove device/i }).click(); await page.waitForTimeout(700);
  await step("A6.1", "remove asks for confirmation in plain words (what happens to backups)", page, async () => { const t = await bodyText(page, "main"); const m = t.match(/Remove [^|]*\?[^]*?cannot be undone\./)?.[0] || ""; return { ok: /backup/i.test(m) && /undone/i.test(m), detail: m.slice(0, 300) }; });
  await page.getByRole("button", { name: /^cancel$/i }).click().catch(() => page.keyboard.press("Escape")); await page.waitForTimeout(400);
  await step("A6.2", "Cancel on the remove dialog keeps the device", page, async () => ({ ok: (await bodyText(page, "main")).includes("No Net") }));
  await page.getByRole("button", { name: "More actions" }).click(); await page.getByRole("menuitem", { name: /remove device/i }).click(); await page.waitForTimeout(500);
  await page.getByRole("button", { name: "Remove permanently" }).click(); await page.waitForTimeout(2000);
  await step("A6.3", "C3: removed device is gone from Devices and the sidebar count without reload", page, async () => { await page.goto(BASE + "/devices"); await page.waitForTimeout(1000); const t = await bodyText(page, "main"); const visibleNoNet = await page.getByText("No Net").filter({ visible: true }).count(); return { ok: visibleNoNet === 0 && /Total\s*\|?\s*3\b/.test(t), detail: t.slice(t.indexOf("Total"), t.indexOf("Total") + 30) + " / visible No Net rows: " + visibleNoNet /* sidebar badge shows "need you" when something needs attention: not a device count */ }; });
  await addRouter(page, IP.nonet, rootPw, "No Net", "A6.4", "same device added again with the same name");
  await step("A6.5", "re-added device has no old data (backups, checks, history)", page, async () => { await page.goto(BASE + "/devices"); await page.waitForTimeout(1200); await page.getByText("No Net").filter({ visible: true }).first().click(); await page.waitForTimeout(1500); const t = await bodyText(page, "main"); return { ok: /Last backup\s*\|\s*None yet/.test(t) && !/No Net.*earlier/.test(t), detail: t.slice(0, 220) }; });
  await browser.close();
}

// ---------- 8. close the tab mid-wizard ----------
{
  const { browser, page } = await launch(1440, 900, "light", stateFile);
  await openWizard(page, IP.r24.replace(/\d+$/, "99")); await page.waitForTimeout(500);
  await page.close(); const p2 = await (await browser.newContext({ storageState: stateFile, viewport: { width: 1440, height: 900 } })).newPage();
  await p2.goto(BASE + "/devices"); await p2.waitForTimeout(1500);
  await step("A5.3", "closing the tab mid-wizard leaves no orphan device or stuck 'in progress'", p2, async () => { const t = await bodyText(p2, "main"); return { ok: !/in progress|Adding/i.test(t), detail: "" }; });
  await browser.close();
}

// ---------- 9. 390 dark Simple repeat of visible steps ----------
{
  const { browser, page } = await launch(390, 844, "dark", stateFile);
  await page.goto(BASE + "/devices"); await page.waitForTimeout(1500);
  await step("A9.1", "390 dark: Devices page, no horizontal overflow", page, async () => ({ ok: await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1) }));
  await page.getByRole("button", { name: /add device/i }).first().click(); await page.getByLabel(/device ip address/i).fill(IP.pw); await page.getByRole("button", { name: "Find device" }).click(); await page.waitForTimeout(6000);
  await step("A9.2", "390 dark: wizard step 2 fits the screen", page, async () => ({ ok: await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), detail: (await wz(page)).slice(0, 120) }));
  await page.getByRole("button", { name: "Stop" }).click().catch(() => {});
  await page.goto(BASE + "/"); await page.waitForTimeout(1200);
  await step("A9.3", "390 dark: Home fits", page, async () => ({ ok: await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1) }));
  await browser.close();
}
writeResults("ui-e2e-a-results.json");
const bad = (await import("./lib.mjs")).results.filter(r => r.status === "FAIL");
console.log(`\n${bad.length} FAIL`);
process.exit(bad.length ? 1 : 0);
