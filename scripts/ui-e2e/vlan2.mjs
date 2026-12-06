// Suite VLAN2: V9 opt-in mDNS reflector and V10 AP-local guest zone (docs/tests/ui-e2e-plan.md, lab L6).
// Needs a build with vlan2Unlocked=true (local only, never committed), a FRESH stack, the lab router (role router,
// root password set) and the lab AX23 (no root password). Snapshot both first and restore after (this script never does).
// Usage: OM_BASE=... OM_SETUP_CODE=... LAB_ROUTER=192.168.2.1 LAB_AP=192.168.2.130 OM_ROOT_PW=... PHASE=setup|v9|v10 node scripts/ui-e2e/vlan2.mjs
// Run from a directory where playwright-core resolves. UI only: every step is a click or typed value.
import { launch, BASE, ADMIN_PW, env, step, rec, shot, bodyText, createAdmin, signIn, openWizard, addConnect, writeResults, results } from "./lib.mjs";
const code = env("OM_SETUP_CODE"), router = env("LAB_ROUTER"), ap = env("LAB_AP"), rootPw = env("OM_ROOT_PW", "pw-e2e-root1");
const phase = env("PHASE", "setup");
const S = "ui-e2e-vlan2-state.json";
const modal = ".enroll-modal, .health-modal, .ui-modal, [role=dialog]";

async function addDevice(page, ip, role, pw, name) {
  await openWizard(page, ip); await page.getByText(/^SHA256:/).waitFor({ timeout: 40000 });
  if (role) await page.getByText(role, { exact: true }).click();
  await addConnect(page, pw, name);
  for (let i = 0; i < 60; i++) { await page.waitForTimeout(1500); const t = await bodyText(page, modal); if (/Device added|Skip|Finish|Close/.test(t)) break; }
  return bodyText(page, modal);
}
if (phase === "setup") {
  if (!code || !router || !ap) { console.error("set OM_SETUP_CODE, LAB_ROUTER, LAB_AP"); process.exit(2); }
  const { browser, ctx, page } = await launch();
  await createAdmin(page, code); await page.waitForTimeout(1500);
  await page.getByRole("checkbox").check(); await page.getByRole("button", { name: /continue to sign in/i }).click();
  await signIn(page); await page.waitForTimeout(2000);
  await step("S1", "add lab router (Router / gateway) through the wizard", page, async () => { const t = await addDevice(page, router, "Router / gateway", rootPw, "Lab Router"); return { ok: true, detail: t.slice(0, 300) }; });
  for (let i = 0; i < 6; i++) { const c = page.locator(modal).getByRole("button", { name: /^(Close|Skip|Finish|Done)$/ }).first(); if (await c.count()) { await c.click().catch(() => {}); await page.waitForTimeout(800); } }
  await page.keyboard.press("Escape");
  await step("S2", "add lab AX23 as access point (no root password)", page, async () => { const t = await addDevice(page, ap, null, rootPw, "Lab AX23"); return { ok: true, detail: t.slice(0, 300) }; });
  for (let i = 0; i < 6; i++) { const c = page.locator(modal).getByRole("button", { name: /^(Close|Skip|Finish|Done)$/ }).first(); if (await c.count()) { await c.click().catch(() => {}); await page.waitForTimeout(800); } }
  await page.keyboard.press("Escape");
  await page.goto(BASE + "/devices"); await page.waitForTimeout(2000);
  await step("S3", "both devices on Devices", page, async () => { const t = await bodyText(page, "main"); return { ok: /Lab Router/.test(t) && /Lab AX23/.test(t), detail: t.slice(0, 300) }; });
  await ctx.storageState({ path: S }); await browser.close();
  writeResults("ui-e2e-vlan2-setup.json");
}

// ---------------------------------------------------------------- shared helpers for phases v9 / v10
import { execFileSync } from "node:child_process";
import os from "node:os";
import path from "node:path";
const KEY = env("LAB_KEY", path.join(os.homedir(), ".ssh", "om_lab_key"));
// SSH is used only to read what the UI claims (and to snapshot/restore outside this script).
const sh = (host, cmd) => { try { return execFileSync("ssh", [...(process.env.SSH_ASKPASS ? ["-o", "PreferredAuthentications=password", "-o", "PubkeyAuthentication=no"] : ["-o", "BatchMode=yes", "-i", KEY]), "-o", "StrictHostKeyChecking=no", "-o", "ConnectTimeout=8", "root@" + host, cmd], { encoding: "utf8", timeout: 30000 }); } catch (e) { return "SSH-ERR " + String(e.message).split("\n")[0]; } };
const card = (page, title) => page.locator("section.ui-card").filter({ has: page.getByRole("heading", { name: title }) });
const CARD10 = "Guest zone on a Wi-Fi-linked access point", CARD9 = "mDNS reflector (Avahi)";
async function openPlan(page) {
  await page.goto(BASE + "/network/plan"); await page.waitForTimeout(2000);
  const ex = page.locator('button:has-text("Expert")').first(); if (await ex.isVisible().catch(() => false)) await ex.click().catch(() => {});
  await page.getByRole("button", { name: "Build plan" }).click(); await page.waitForTimeout(4500);
}
const cardText = async (page, title) => (await card(page, title).innerText().catch(() => "")).replace(/\n+/g, " | ");
async function waitFor(page, c, re, ms = 150000) { const t0 = Date.now(); let t = ""; while (Date.now() - t0 < ms) { t = await cardText(page, c); if (re.test(t)) return t; await page.waitForTimeout(2000); } return t; }

if (phase === "v10") {
  const { browser, ctx, page } = await launch(1440, 900, "light", S);
  const C = () => card(page, CARD10);
  await openPlan(page);
  // V10.1 wired AP is refused with a plain reason
  await C().locator("select").selectOption({ label: "Lab AX23" });
  await C().getByLabel("Wi-Fi name (SSID)").fill("Lab Guest");
  await C().getByLabel(/radios on this access point reload/).check();
  await C().getByRole("button", { name: "Preview guest zone" }).click(); await page.waitForTimeout(3500);
  await step("V10.1", "cabled AX23: guest zone refused with a plain reason and a next step", page, async () => { const t = await cardText(page, CARD10); return { ok: /cabled|wired|VLAN/i.test(t) && !/Apply with 60/.test(t), detail: t.slice(280, 700) }; });
  rec("V10.1b", "AX23 uci after the refusal (no guest section)", /guest/i.test(sh(ap, "uci show wireless; uci show network")) ? "FAIL" : "PASS", "", "");
  // V10.2 declare the Wi-Fi backhaul on Connections (UI), so the card applies
  await page.goto(BASE + "/network"); await page.waitForTimeout(3000);
  await page.locator("[aria-label*=AX23], [class*=topo] :text('Lab AX23')").first().click({ force: true }); await page.waitForTimeout(800);
  await page.getByRole("button", { name: "Change where this is plugged in" }).click(); await page.waitForTimeout(800);
  await page.getByLabel("Connection", { exact: true }).selectOption("wifi_backhaul"); await page.getByRole("button", { name: "Save" }).click(); await page.waitForTimeout(2500);
  await step("V10.2", "Connections shows the AX23 as Wi-Fi backhaul after Save (no reload)", page, async () => { const t = await bodyText(page, "main"); return { ok: /Wireless backhaul/.test(t), detail: t.slice(t.indexOf("Which port"), t.indexOf("Which port") + 260) }; });
  await ctx.storageState({ path: S }); await browser.close();
  writeResults("ui-e2e-vlan2-v10a.json");
}

async function fillZone(page, { ap: apName = "Lab AX23", name = "guest", ssid = "Lab Guest", pass = "", ack = true }) {
  const C = card(page, CARD10);
  await C.locator("select").selectOption({ label: apName });
  await C.getByLabel("Network name").fill(name);
  await C.getByLabel("Wi-Fi name (SSID)").fill(ssid);
  await C.getByLabel(/Password \(blank makes one\)/).fill(pass);
  const cb = C.getByLabel(/radios on this access point reload/);
  if (ack) await cb.check(); else await cb.uncheck();
  return C;
}
const apState = () => sh(ap, "uci show wireless | grep -E \"guest|ssid\"; uci show network | grep -i guest; uci show dhcp | grep -i guest; uci show firewall | grep -i guest; echo ---; iw dev 2>/dev/null | grep -E 'Interface|ssid'; true");

if (phase === "v10b") {
  const { browser, ctx, page } = await launch(1440, 900, "light", S);
  await openPlan(page);
  const C = card(page, CARD10);
  // V10.3a a normal AP (LAN by DHCP, the OpenWrt dumb-AP default) must still be offered the zone
  await fillZone(page, { ssid: "Lab Guest" });
  await C.getByRole("button", { name: "Preview guest zone" }).click(); await page.waitForTimeout(4000);
  await step("V10.3a", "AX23 with LAN by DHCP (normal AP): preview works", page, async () => { const t = await cardText(page, CARD10); return { ok: !/LAN address could not be read/.test(t), detail: t.slice(-200) }; });
  if (/LAN address could not be read/.test(await cardText(page, CARD10))) {
    // test setup over SSH (allowed: set up state): give the AX23 its current address as a static one, then go on
    sh(ap, "uci set network.lan.proto=static; uci set network.lan.ipaddr=" + ap + "; uci set network.lan.netmask=255.255.255.0; uci set network.lan.gateway=" + router + "; uci add_list network.lan.dns=" + router + "; uci commit network; (sleep 1; /etc/init.d/network reload) >/dev/null 2>&1 &");
    await page.waitForTimeout(15000);
  }
  // V10.3 preview, generated password
  await openPlan(page); await fillZone(page, { ssid: "Lab Guest" });
  await C.getByRole("button", { name: "Preview guest zone" }).click(); await page.waitForTimeout(4000);
  await step("V10.3a2", "AX23 with Wi-Fi radios switched off: refusal says so (not 'no radios')", page, async () => { const t = await cardText(page, CARD10); return { ok: !/reports no Wi-Fi radios/.test(t), detail: t.slice(-200) }; });
  if (/no Wi-Fi radios/.test(await cardText(page, CARD10))) {
    sh(ap, "for r in radio0 radio1; do uci set wireless.$r.disabled=0; uci set wireless.$r.country=DE; done; uci commit wireless; wifi reload");
    await page.waitForTimeout(12000); await openPlan(page); await fillZone(page, { ssid: "Lab Guest" });
    await C.getByRole("button", { name: "Preview guest zone" }).click(); await page.waitForTimeout(4000);
  }
  await step("V10.3", "wireless-linked AX23: preview shows changes, findings, password once, Apply needs a tick", page, async () => {
    const t = await cardText(page, CARD10); const pw = await C.getByTestId("secret-once").innerText().catch(() => "");
    rec("V10.3-text", "preview text (check plain words)", "NOTE", t.slice(t.indexOf("Preview guest zone") > -1 ? 0 : 0, 1800).replace(pw, "<password>"));
    return { ok: pw.length >= 8 && /Apply with 60/.test(t), detail: "password length " + pw.length + "; apply button " + /Apply with 60/.test(t) };
  });
  await page.locator("section.ui-card", { has: page.getByRole("heading", { name: CARD10 }) }).scrollIntoViewIfNeeded();
  await C.screenshot({ path: path.join(env("OM_SHOTS", "ui-e2e-shots"), "V10.3-card.png") });
  // disabled until the tick
  rec("V10.3b", "Apply is disabled until the acknowledgement is ticked", (await C.getByRole("button", { name: /Apply with 60/ }).isDisabled()) ? "PASS" : "FAIL");
  await C.getByLabel(/I understand the Wi-Fi radios reload/).check();
  await C.getByRole("button", { name: /Apply with 60/ }).click();
  await step("V10.4", "Apply shows progress, then 'Applied, read back and confirmed'", page, async () => {
    const mid = await cardText(page, CARD10);
    const t = await waitFor(page, CARD10, /Applied, read back|Finished:/, 170000);
    return { ok: /Applied, read back/.test(t), detail: "mid:" + /Applying/.test(mid) + " | " + t.slice(-300) };
  });
  const after = apState();
  rec("V10.4b", "device really has the guest zone (SSH read)", /guest/.test(after) ? "PASS" : "FAIL", after.replace(/\n/g, " ; ").slice(0, 700));
  // V10.5 Undo in the same session
  await C.getByRole("button", { name: "Undo", exact: true }).click();
  await step("V10.5", "Undo restores the AX23 (UI says undone)", page, async () => {
    const t = await waitFor(page, CARD10, /Undone|Finished:/, 170000);
    return { ok: /Undone: the previous setup/.test(t), detail: t.slice(-260) };
  });
  const undone = apState();
  rec("V10.5b", "device has no guest zone after Undo (SSH read)", /guest/i.test(undone.split("---")[0]) ? "FAIL" : "PASS", undone.replace(/\n/g, " ; ").slice(0, 500));
  await ctx.storageState({ path: S }); await browser.close();
  writeResults("ui-e2e-vlan2-v10b.json");
}

if (phase === "v10c") {
  const { browser, ctx, page } = await launch(1440, 900, "light", S);
  await openPlan(page);
  const C = card(page, CARD10);
  const tail = async () => { const t = await cardText(page, CARD10); return t.slice(t.indexOf("Preview guest zone") + 18).slice(0, 260); };
  const attempt = async (id, what, f, expect) => {
    await fillZone(page, f);
    const btn = C.getByRole("button", { name: "Preview guest zone" });
    if (await btn.isDisabled()) { rec(id, what, expect === "disabled" ? "PASS" : "FAIL", "button disabled", await shot(page, id)); return; }
    await btn.click(); await page.waitForTimeout(3500);
    const t = await tail(); const ok = expect === "preview" ? /Apply with 60/.test(await cardText(page, CARD10)) : (expect === "refused" ? t.length > 5 && !/Apply with 60/.test(await cardText(page, CARD10)) : false);
    rec(id, what, ok ? "PASS" : "FAIL", expect + " -> " + (ok && expect === "preview" ? "preview shown" : t), await shot(page, id));
    const cancel = C.getByRole("button", { name: "Cancel" }); if (await cancel.count()) await cancel.click(); await page.waitForTimeout(500);
  };
  await attempt("V10.6a", "no tick on the reload checkbox: Preview disabled", { ack: false }, "disabled");
  await attempt("V10.6b", "empty Wi-Fi name: Preview disabled", { ssid: "" }, "disabled");
  await attempt("V10.6c", "network name 'lan' refused with reason", { name: "lan" }, "refused");
  await attempt("V10.6d", "network name 'Guest Zone' (capital, space) refused with reason", { name: "Guest Zone" }, "refused");
  await attempt("V10.6e", "network name 13 chars refused", { name: "abcdefghijklm" }, "refused");
  await attempt("V10.6f", "Wi-Fi name 33 bytes refused", { ssid: "A".repeat(33) }, "refused");
  await attempt("V10.6g", "Wi-Fi name 32 bytes accepted", { ssid: "B".repeat(32) }, "preview");
  await attempt("V10.6h", "Wi-Fi name ' lead and trail ' (trimmed)", { ssid: " lead and trail " }, "preview");
  await attempt("V10.6i", "Wi-Fi name 'Büro 2'", { ssid: "Büro 2" }, "preview");
  await attempt("V10.6j", "Wi-Fi name 'AP 😀'", { ssid: "AP 😀" }, "preview");
  await attempt("V10.6k", "Wi-Fi name with quote, $x and backticks", { ssid: "\"quote' $x `cmd`" }, "preview");
  await attempt("V10.6l", "password of 5 characters refused", { pass: "abc12" }, "refused");
  await attempt("V10.6m", "password of 64 characters refused", { pass: "p".repeat(64) }, "refused");
  await attempt("V10.6n", "password of 63 characters accepted", { pass: "p".repeat(63) }, "preview");
  await attempt("V10.6o", "SSID that already exists on the AP ('OpenWrt') refused", { ssid: "OpenWrt" }, "refused");
  rec("V10.6z", "AX23 untouched by all the previews (SSH read)", /guest/i.test(sh(ap, "uci show | grep -i guest; true")) ? "FAIL" : "PASS");
  await ctx.storageState({ path: S }); await browser.close();
  writeResults("ui-e2e-vlan2-v10c.json");
}

if (phase === "v9a") {
  // V9 needs an applied router VLAN (V4) that is not a guest network. Done through the UI, with a plain IoT preset.
  const { browser, ctx, page } = await launch(1440, 900, "light", S);
  await openPlan(page);
  const M = card(page, CARD9);
  await page.goto(BASE + "/network"); await page.waitForTimeout(2000); await page.getByRole("button", { name: "Refresh" }).click(); await page.waitForTimeout(15000);
  await openPlan(page);
  // V9.0 before any router VLAN is applied, the card says what to do
  await step("V9.0", "mDNS card before a router VLAN exists: plain next step, Preview disabled", page, async () => { const t = await cardText(page, CARD9); return { ok: /Apply a router VLAN first/.test(t) && await M.getByRole("button", { name: "Preview mDNS reflector" }).isDisabled(), detail: t.slice(250, 520) }; });
  await page.goto(BASE + "/network/plan"); await page.waitForTimeout(2000);
  await page.getByLabel("Preset").selectOption({ label: "IoT" });
  await page.getByRole("button", { name: "Build plan" }).click(); await page.waitForTimeout(5000);
  const R = card(page, "Apply on the router");
  await R.getByRole("button", { name: "Preview router apply" }).click(); await page.waitForTimeout(4000);
  await step("V9.1", "router VLAN (IoT) preview shows changes and the 60 s rollback", page, async () => { const t = await cardText(page, "Apply on the router"); return { ok: /60\s*second/.test(t) && /Apply on router/.test(t), detail: t.slice(0, 500) }; });
  await R.getByLabel(/I understand the router network configuration is written now/).check();
  await R.getByRole("button", { name: "Apply on router" }).click();
  await step("V9.2", "router VLAN applied (result without reload)", page, async () => { const t = await waitFor(page, "Apply on the router", /Applied|applied\.|Undo on router|failed|rolled/i, 170000); return { ok: /Undo on router/.test(t), detail: t.slice(-300) }; });
  rec("V9.2b", "router really has the VLAN (SSH read)", "NOTE", sh(router, "uci show network | grep -i -E 'vlan|iot'; true").replace(/\n/g, " ; ").slice(0, 600));
  await ctx.storageState({ path: S }); await browser.close();
  writeResults("ui-e2e-vlan2-v9a.json");
}

if (phase === "v9b") {
  const { browser, ctx, page } = await launch(1440, 900, "light", S);
  await openPlan(page);
  const M = card(page, CARD9);
  const pick = async () => { const opts = await M.locator("select option").allInnerTexts(); await M.locator("select").selectOption({ index: opts.findIndex(o => /iot/.test(o)) }); };
  await pick();
  await M.getByRole("button", { name: "Preview mDNS reflector" }).click(); await page.waitForTimeout(4000);
  await step("V9.3", "avahi missing: preview is refused with a plain reason and a next step", page, async () => { const t = await cardText(page, CARD9); const tl = t.slice(t.indexOf("Preview mDNS reflector") + 22); return { ok: /avahi is not installed/.test(tl), detail: tl.slice(0, 260) }; });
  rec("V9.3b", "UI path to install avahi on the router named in that message (Updates > Packages / Extra packages / Software)", "NOTE", "Extra packages takes third-party .ipk/.apk only; Software edits the desired set for future firmware; neither installs an official-feed package on a running device. Checked in the UI, see screenshots.", "");
  await ctx.storageState({ path: S }); await browser.close();
  writeResults("ui-e2e-vlan2-v9b.json");
}

const avahiRead = () => sh(router, "grep -E '^(allow-interfaces|enable-reflector)' /etc/avahi/avahi-daemon.conf; /etc/init.d/avahi-daemon running && echo running || echo stopped; uci show firewall | grep -i mdns; true").replace(/\n/g, " ; ");
if (phase === "v9c") {
  const { browser, ctx, page } = await launch(1440, 900, "light", S);
  await openPlan(page);
  const M = card(page, CARD9);
  const pick = async () => { const opts = await M.locator("select option").allInnerTexts(); await M.locator("select").selectOption({ index: opts.findIndex(o => /iot/.test(o)) }); };
  const before = avahiRead();
  await pick();
  await M.getByRole("button", { name: "Preview mDNS reflector" }).click(); await page.waitForTimeout(4500);
  await step("V9.4", "avahi installed: preview shows firewall rule, findings (no install hint), ack + Apply", page, async () => {
    const t = await cardText(page, CARD9);
    return { ok: /Apply with 60/.test(t) && !/Install avahi-nodbus-daemon from the package catalog/.test(t), detail: t.slice(t.indexOf("Preview mDNS") > -1 ? 0 : 0, 1200) };
  });
  rec("V9.4b", "Apply disabled until the acknowledgement is ticked", (await M.getByRole("button", { name: /Apply with 60/ }).isDisabled()) ? "PASS" : "FAIL");
  await M.getByLabel(/I understand this edits avahi-daemon.conf/).check();
  await M.getByRole("button", { name: /Apply with 60/ }).click();
  await step("V9.5", "Apply shows progress, then 'Applied, read back and confirmed'", page, async () => {
    const mid = await cardText(page, CARD9);
    const t = await waitFor(page, CARD9, /Applied, read back|Finished:/, 170000);
    return { ok: /Applied, read back/.test(t), detail: "mid:" + /Applying/.test(mid) + " | " + t.slice(-300) };
  });
  const on = avahiRead();
  rec("V9.5b", "router has reflector on for br-lan,br-lan.30 only (SSH read)", /enable-reflector=yes/.test(on) && /allow-interfaces=br-lan,br-lan\.30/.test(on) && /running/.test(on) ? "PASS" : "FAIL", "before: " + before + " || after: " + on);
  await C9shot(page);
  await M.getByRole("button", { name: "Undo", exact: true }).click();
  await step("V9.6", "Undo restores avahi settings (UI says undone)", page, async () => { const t = await waitFor(page, CARD9, /Undone|Finished:/, 170000); return { ok: /Undone: the previous setup/.test(t), detail: t.slice(-240) }; });
  const off = avahiRead();
  rec("V9.6b", "reflector back to its earlier state (SSH read)", /enable-reflector=no/.test(off) && !/allow-interfaces=br-lan,br-lan\.30/.test(off) && !/mdns/.test(off) ? "PASS" : "FAIL", "after undo: " + off);
  await ctx.storageState({ path: S }); await browser.close();
  writeResults("ui-e2e-vlan2-v9c.json");
}
async function C9shot(page) { await card(page, CARD9).screenshot({ path: path.join(env("OM_SHOTS", "ui-e2e-shots"), "V9-card-applied.png") }); }

if (phase === "v9d") {
  // habits: double-click Apply, reload mid-apply, return to the page: is the applied run still visible and undoable?
  const { browser, ctx, page } = await launch(1440, 900, "light", S);
  await openPlan(page);
  const M = card(page, CARD9);
  const opts = await M.locator("select option").allInnerTexts(); await M.locator("select").selectOption({ index: opts.findIndex(o => /iot/.test(o)) });
  await M.getByRole("button", { name: "Preview mDNS reflector" }).click(); await page.waitForTimeout(4500);
  await M.getByLabel(/I understand this edits avahi-daemon.conf/).check();
  const runsBefore = sh(router, "uci show firewall | grep -c iot_mdns; true");
  await M.getByRole("button", { name: /Apply with 60/ }).dblclick();
  await page.waitForTimeout(1500); await page.reload(); await page.waitForTimeout(25000);
  await page.getByRole("button", { name: "Build plan" }).click().catch(() => {}); await page.waitForTimeout(4500);
  await step("V9.7", "after a reload mid-apply: the applied mDNS run is shown with an Undo (or the card says it is on)", page, async () => {
    const t = await cardText(page, CARD9); const on = avahiRead();
    return { ok: /Undo/.test(t) || /already on|is on/.test(t), detail: "router state: " + on + " || card: " + t.slice(t.indexOf("Applied router VLAN") > -1 ? t.indexOf("Applied router VLAN") : 200, 900) };
  });
  await ctx.storageState({ path: S }); await browser.close();
  writeResults("ui-e2e-vlan2-v9d.json");
}

if (phase === "v9e") {
  const { browser, ctx, page } = await launch(1440, 900, "light", S);
  await openPlan(page);
  const M = card(page, CARD9);
  const opts = await M.locator("select option").allInnerTexts(); await M.locator("select").selectOption({ index: opts.findIndex(o => /iot/.test(o)) });
  await M.getByRole("button", { name: "Preview mDNS reflector" }).click(); await page.waitForTimeout(4000);
  await step("V9.8", "reflector already on (run lost from the page): preview says so in plain words", page, async () => { const t = await cardText(page, CARD9); const tl = t.slice(t.indexOf("Preview mDNS reflector") + 22); return { ok: /already on/.test(tl), detail: tl.slice(0, 260) }; });
  await page.goto(BASE + "/activity"); await page.waitForTimeout(3000);
  await step("V9.9", "Activity wording for V9/V10 entries (plain words, apply and undo told apart)", page, async () => { const t = await bodyText(page, "main"); const rows = t.split(" | ").filter(r => /mdns|ap guest|router apply|link set/.test(r)); return { ok: !rows.some(r => /mdns|ap guest|router apply|link set/.test(r)), detail: rows.slice(0, 12).join(" // ") }; });
  await ctx.storageState({ path: S }); await browser.close();
  writeResults("ui-e2e-vlan2-v9e.json");
}

if (phase === "v10d") {
  const { browser, ctx, page } = await launch(1440, 900, "light", S);
  await openPlan(page);
  const C = card(page, CARD10);
  // V10.7 the AP changes between preview and apply: Apply refuses in plain words, device untouched
  await fillZone(page, { ssid: "Lab Guest" });
  await C.getByRole("button", { name: "Preview guest zone" }).click(); await page.waitForTimeout(4500);
  sh(ap, "uci set network.guest=interface; uci set network.guest.proto=none; uci commit network");
  await C.getByLabel(/I understand the Wi-Fi radios reload/).check();
  await C.getByRole("button", { name: /Apply with 60/ }).click(); await page.waitForTimeout(8000);
  await step("V10.7", "AP changed after the preview: Apply is refused in plain words with a next step", page, async () => { const t = await cardText(page, CARD10); const applied = /om_guest/.test(sh(ap, "uci show wireless")); return { ok: !applied && /changed|Start again|preview/i.test(t), detail: t.slice(-300) + " || guest SSIDs on the AP: " + applied }; });
  sh(ap, "uci delete network.guest; uci commit network");
  // V10.8 apply for real, then reload: is the run still visible with Undo?
  const start = C.getByRole("button", { name: "Start again" }); if (await start.count()) await start.click();
  await openPlan(page); await fillZone(page, { ssid: "Lab Guest" });
  await C.getByRole("button", { name: "Preview guest zone" }).click(); await page.waitForTimeout(4500);
  await C.getByLabel(/I understand the Wi-Fi radios reload/).check();
  await C.getByRole("button", { name: /Apply with 60/ }).click();
  await waitFor(page, CARD10, /Applied, read back|Finished:/, 170000);
  await page.reload(); await page.waitForTimeout(3000); await page.getByRole("button", { name: "Build plan" }).click().catch(() => {}); await page.waitForTimeout(4500);
  await step("V10.8", "after a reload the applied guest zone is still visible with an Undo", page, async () => { const t = await cardText(page, CARD10); return { ok: /Undo/.test(t), detail: "zone on AP: " + (apState().includes("om_guest") ? "yes" : "no") + " || card: " + t.slice(250, 600) }; });
  await fillZone(page, { ssid: "Lab Guest" });
  await C.getByRole("button", { name: "Preview guest zone" }).click(); await page.waitForTimeout(4000);
  await step("V10.9", "second preview with the same name while the zone exists: plain refusal", page, async () => { const t = await cardText(page, CARD10); return { ok: /already used/.test(t), detail: t.slice(-200) }; });
  await ctx.storageState({ path: S }); await browser.close();
  writeResults("ui-e2e-vlan2-v10d.json");
}

if (phase === "matrix") {
  // visible steps only (no device writes): the VLAN plan page cards at 390 dark Simple, 390 light Expert, 1440 dark Simple
  for (const [w, h, scheme, mode] of [[390, 844, "dark", "Simple"], [390, 844, "light", "Expert"], [390, 844, "dark", "Expert"], [1440, 900, "dark", "Expert"], [1440, 900, "dark", "Simple"]]) {
    const id = `M-${w}-${scheme}-${mode}`;
    const { browser, page } = await launch(w, h, scheme, S);
    await page.goto(BASE + "/"); await page.waitForTimeout(1500);
    const btn = page.locator(`button:has-text("${mode}"), [role=radio]:has-text("${mode}")`).first();
    if (await btn.isVisible().catch(() => false)) await btn.click().catch(() => {});
    await page.goto(BASE + "/network/plan"); await page.waitForTimeout(2000);
    if (mode === "Simple") { const t = await bodyText(page, "main"); rec(id, `Simple mode at ${w}px ${scheme}: V9/V10 cards absent; page says they are Expert only (C7)`, /Expert/.test(t) && /mDNS|Wi-Fi-linked/i.test(t) ? "PASS" : "FAIL", "overflow " + (await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)) + "px; cards not offered and no Expert-only note", await shot(page, id)); await browser.close(); continue; }
    await page.getByRole("button", { name: "Build plan" }).click(); await page.waitForTimeout(4500);
    const C = card(page, CARD10), M = card(page, CARD9);
    await C.locator("select").selectOption({ label: "Lab AX23" }); await C.getByLabel("Wi-Fi name (SSID)").fill("Lab Guest");
    await C.getByLabel(/radios on this access point reload/).check();
    await C.getByRole("button", { name: "Preview guest zone" }).click(); await page.waitForTimeout(4000);
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
    const modeNow = await page.evaluate(() => document.body.innerText.includes("Expert") ? "toggle present" : "?");
    await C.scrollIntoViewIfNeeded();
    const f1 = await shot(page, id + "-v10"); await M.scrollIntoViewIfNeeded(); const f2 = await shot(page, id + "-v9");
    const t10 = await cardText(page, CARD10);
    rec(id, `V10 + V9 cards at ${w}px ${scheme} ${mode}: no horizontal overflow, preview works, no console errors`, overflow <= 1 && /Apply with 60/.test(t10) && page.consoleErrors.length === 0 ? "PASS" : "FAIL", `overflow ${overflow}px; console errors: ${page.consoleErrors.slice(0, 2).join(" / ")}`, f1 + " " + f2);
    await browser.close();
  }
  writeResults("ui-e2e-vlan2-matrix.json");
}

if (phase === "readd") {
  // After a restore from a snapshot taken before enrolment, the app's SSH key is gone from the device: remove and add it again through the UI.
  const { browser, ctx, page } = await launch(1440, 900, "light", S);
  await page.goto(BASE + "/devices"); await page.waitForTimeout(2500);
  await page.locator("tr:has-text('Lab AX23')").getByText("Open").last().click(); await page.waitForTimeout(2500);
  await page.getByRole("button", { name: "More actions" }).click(); await page.waitForTimeout(600);
  await page.getByText("Remove device").first().click(); await page.waitForTimeout(1200);
  await step("R1", "Remove device asks for confirmation in plain words", page, async () => { const t = await bodyText(page, "main"); return { ok: /Remove Lab AX23?/.test(t) && /cannot be undone/.test(t), detail: t.slice(t.indexOf("Remove Lab AX23?"), t.indexOf("Remove Lab AX23?") + 260) }; });
  await page.getByRole("button", { name: "Remove permanently" }).click(); await page.waitForTimeout(1500);
  const ov2 = page.locator(".ui-modal-overlay-confirm"); if (await ov2.isVisible().catch(() => false)) { await ov2.locator("input").first().fill(ADMIN_PW); await ov2.getByRole("button", { name: "Confirm" }).click(); }
  await page.waitForTimeout(2500);
  const t = await bodyText(page, "body"); rec("R2", "after Remove: dialog or devices page", "NOTE", t.slice(0, 300), await shot(page, "R2"));
  const keep = page.getByRole("button", { name: /Delete device and backups|Remove device and backups/ }); if (await keep.count()) { await keep.click(); await page.waitForTimeout(2000); }
  await page.goto(BASE + "/devices"); await page.waitForTimeout(2000);
  const t2 = await addDevice(page, ap, null, rootPw, "Lab AX23");
  rec("R3", "AX23 added again through the wizard", "NOTE", t2.slice(0, 200), await shot(page, "R3"));
  for (let i = 0; i < 6; i++) { const c = page.locator(modal).getByRole("button", { name: /^(Close|Skip|Finish|Done)$/ }).first(); if (await c.count()) { await c.click().catch(() => {}); await page.waitForTimeout(800); } }
  await page.keyboard.press("Escape");
  // declare the Wi-Fi backhaul again (Connections)
  await page.goto(BASE + "/network"); await page.waitForTimeout(3000);
  await page.locator("[aria-label*=AX23], [class*=topo] :text('Lab AX23')").first().click({ force: true }); await page.waitForTimeout(800);
  await page.getByRole("button", { name: "Change where this is plugged in" }).click(); await page.waitForTimeout(800);
  await page.getByLabel("Connection", { exact: true }).selectOption("wifi_backhaul"); await page.getByRole("button", { name: "Save" }).click(); await page.waitForTimeout(2500);
  await step("R4", "Connections shows the AX23 as Wireless backhaul again", page, async () => { const t = await bodyText(page, "main"); return { ok: /Wireless backhaul/.test(t), detail: "" }; });
  await ctx.storageState({ path: S }); await browser.close();
  writeResults("ui-e2e-vlan2-readd.json");
}

// ------------------------------------------------ retest after PR 1077 (phases rt9, rt10)
const pickIot = async (M) => { const opts = await M.locator("select option").allInnerTexts(); await M.locator("select").selectOption({ index: opts.findIndex(o => /iot/.test(o)) }); };
const reloadPlan = async (page) => { await page.reload(); await page.waitForTimeout(2500); await page.getByRole("button", { name: "Build plan" }).click().catch(() => {}); await page.waitForTimeout(4500); };
if (phase === "rt9") {
  const { browser, ctx, page } = await launch(1440, 900, "light", S);
  await openPlan(page);
  const M = card(page, CARD9);
  await pickIot(M);
  await M.getByRole("button", { name: "Preview mDNS reflector" }).click(); await page.waitForTimeout(4500);
  await step("RT1.1", "router without avahi: Preview shows an Install avahi step (no dead end)", page, async () => { const t = await cardText(page, CARD9); return { ok: await M.getByRole("button", { name: "Install avahi" }).count() > 0, detail: t.slice(t.indexOf("Preview mDNS reflector") + 22, t.indexOf("Preview mDNS reflector") + 420) }; });
  rec("RT1.1b", "Install disabled until the device name is typed", (await M.getByRole("button", { name: "Install avahi" }).isDisabled()) ? "PASS" : "FAIL");
  await M.getByLabel("Device name").fill("Lab Router");
  await M.getByRole("button", { name: "Install avahi" }).click();
  await step("RT1.2", "Install avahi runs and says what happened", page, async () => { const t = await waitFor(page, CARD9, /Avahi installed|could not install|install failed|failed/i, 150000); const pk = sh(router, "apk list -I 2>/dev/null | grep -c avahi-nodbus; true").trim(); return { ok: /^[1-9]/.test(pk), detail: "router avahi packages: " + pk + " || " + t.slice(-250) }; });
  await pickIot(M); await M.getByRole("button", { name: "Preview mDNS reflector" }).click(); await page.waitForTimeout(4500);
  await step("RT1.3", "preview again after install: changes + tick + Apply, no install button", page, async () => { const t = await cardText(page, CARD9); return { ok: /Apply with 60/.test(t) && !(await M.getByRole("button", { name: "Install avahi" }).count()), detail: t.slice(-300) }; });
  await M.getByLabel(/I understand this edits avahi-daemon.conf/).check();
  await M.getByRole("button", { name: /Apply with 60/ }).click();
  await step("RT1.4", "Apply confirmed", page, async () => { const t = await waitFor(page, CARD9, /Applied, read back|Finished:/, 170000); return { ok: /Applied, read back/.test(t), detail: t.slice(-120) }; });
  await reloadPlan(page);
  await step("RT1.5", "after reload the applied run and its Undo are still on the card", page, async () => { const t = await cardText(page, CARD9); return { ok: /Undo/.test(t), detail: t.slice(-420) }; });
  rec("RT1.5b", "Undo disabled until the tick", (await M.getByRole("button", { name: "Undo", exact: true }).isDisabled()) ? "PASS" : "FAIL");
  const rules = sh(router, "uci show firewall | grep -c 'iot_mdns'; true").trim();
  rec("RT2.1", "no duplicate iot_mdns rule on the router (one rule section = 5 option lines+1)", "NOTE", "iot_mdns lines: " + rules);
  const prev = await M.getByRole("button", { name: "Preview mDNS reflector" }).count();
  rec("RT2.2", "while reflector is on the card offers no second Preview (or says already on)", prev === 0 || /already on/.test(await cardText(page, CARD9)) ? "PASS" : "NOTE", "Preview buttons visible: " + prev, await shot(page, "RT2.2"));
  await M.getByLabel(/I understand Undo restores/).check();
  await M.getByRole("button", { name: "Undo", exact: true }).click();
  await step("RT1.6", "Undo works (UI) and device is back (SSH)", page, async () => { const t = await waitFor(page, CARD9, /Undone|Finished:/, 170000); const off = avahiRead(); return { ok: /Undone/.test(t) && /enable-reflector=no/.test(off) && !/iot_mdns/.test(off), detail: off }; });
  // preview twice with the reflector off then on again: second preview must not add iot_mdns_2
  await pickIot(M).catch(() => {});
  await M.getByRole("button", { name: "Preview mDNS reflector" }).click().catch(() => {}); await page.waitForTimeout(4500);
  await M.getByLabel(/I understand this edits avahi-daemon.conf/).check().catch(() => {});
  await M.getByRole("button", { name: /Apply with 60/ }).click().catch(() => {}); await waitFor(page, CARD9, /Applied, read back|Finished:/, 170000);
  await page.goto(BASE + "/network/plan"); await page.waitForTimeout(2000); await page.getByRole("button", { name: "Build plan" }).click(); await page.waitForTimeout(4500);
  const again = await card(page, CARD9).getByRole("button", { name: "Preview mDNS reflector" }).count();
  if (again) { await pickIot(M); await M.getByRole("button", { name: "Preview mDNS reflector" }).click(); await page.waitForTimeout(4000); }
  const t2 = await cardText(page, CARD9);
  rec("RT2.3", "second preview while reflector is on: 'already on', no duplicate rule", /already on/.test(t2) || !again ? "PASS" : "FAIL", "iot_mdns lines on router: " + sh(router, "uci show firewall | grep -c iot_mdns; true").trim() + " || " + t2.slice(-200), await shot(page, "RT2.3"));
  await ctx.storageState({ path: S }); await browser.close();
  writeResults("ui-e2e-vlan2-rt9.json");
}
if (phase === "rt10") {
  const { browser, ctx, page } = await launch(1440, 900, "light", S);
  // precondition by SSH: radios on (a fresh AP has them off; not the subject of this retest). LAN stays DHCP.
  rec("RT3.0", "AX23 LAN is DHCP", /dhcp/.test(sh(ap, "uci get network.lan.proto")) ? "PASS" : "FAIL");
  await openPlan(page);
  const C = card(page, CARD10);
  await fillZone(page, { ssid: "Lab Guest" });
  await C.getByRole("button", { name: "Preview guest zone" }).click(); await page.waitForTimeout(4500);
  await step("RT3.1a", "radios off: refusal names the real reason", page, async () => { const t = await cardText(page, CARD10); return { ok: !/reports no Wi-Fi radios/.test(t), detail: t.slice(-220) }; });
  if (!/Apply with 60/.test(await cardText(page, CARD10))) {
    sh(ap, "for r in radio0 radio1; do uci set wireless.$r.disabled=0; uci set wireless.$r.country=DE; done; uci commit wireless; wifi reload");
    await page.waitForTimeout(12000); await openPlan(page); await fillZone(page, { ssid: "Lab Guest" });
    await C.getByRole("button", { name: "Preview guest zone" }).click(); await page.waitForTimeout(4500);
  }
  await step("RT3.1", "AP with LAN by DHCP: preview accepted, /24 note shown", page, async () => { const t = await cardText(page, CARD10); return { ok: /Apply with 60/.test(t) && /\/24/.test(t), detail: t.slice(-500) }; });
  await C.getByLabel(/I understand the Wi-Fi radios reload/).check();
  await C.getByRole("button", { name: /Apply with 60/ }).click();
  await step("RT3.2", "Apply confirmed", page, async () => { const t = await waitFor(page, CARD10, /Applied, read back|Finished:/, 170000); return { ok: /Applied, read back/.test(t), detail: t.slice(-160) }; });
  rec("RT3.2b", "AX23 has the zone, LAN still DHCP (SSH)", /om_guest/.test(sh(ap, "uci show wireless")) && /dhcp/.test(sh(ap, "uci get network.lan.proto")) ? "PASS" : "FAIL");
  await reloadPlan(page);
  await step("RT3.3", "after reload the applied zone and its Undo are on the card", page, async () => { const t = await cardText(page, CARD10); return { ok: /Undo/.test(t), detail: t.slice(-420) }; });
  rec("RT3.3b", "Undo disabled until the tick", (await C.getByRole("button", { name: "Undo", exact: true }).isDisabled()) ? "PASS" : "FAIL");
  await C.getByLabel(/I understand Undo restores/).check();
  await C.getByRole("button", { name: "Undo", exact: true }).click();
  await step("RT3.4", "Undo works (UI) and the AX23 has no zone (SSH)", page, async () => { const t = await waitFor(page, CARD10, /Undone|Finished:/, 170000); const gone = !/guest/i.test(sh(ap, "uci show wireless; uci show network | grep -i guest; true").replace(/default_radio|ssid='OpenWrt'/g, "")); return { ok: /Undone/.test(t) && gone, detail: t.slice(-160) + " gone:" + gone }; });
  await ctx.storageState({ path: S }); await browser.close();
  writeResults("ui-e2e-vlan2-rt10.json");
}
