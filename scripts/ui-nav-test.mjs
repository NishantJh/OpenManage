// Browser check for sidebar navigation against a running OpenManage.
// Usage: node scripts/ui-nav-test.mjs <base-url> <username> <password>
// Needs the `playwright` package (resolved from NODE_PATH or cwd) and a Chromium.
// OPENMANAGE_UI_CHROMIUM may point at a Chromium binary.
import { createRequire } from "node:module";
import assert from "node:assert/strict";

// The shell reads devices and clients from the network state snapshot (N5), so a test that wants
// its own device or client list overlays them on the real snapshot.
const snapshotOverlays = new WeakMap();
async function resetRoutes(ctx) {
  snapshotOverlays.delete(ctx); // unrouteAll removes the overlay route too
  await ctx.unrouteAll({ behavior: "ignoreErrors" });
}
async function overlaySnapshot(ctx, patch) {
  let cur = snapshotOverlays.get(ctx);
  if (!cur) {
    cur = {};
    snapshotOverlays.set(ctx, cur);
    await ctx.route("**/api/network-state", async r => {
      if (r.request().method() !== "GET") return r.continue();
      const res = await r.fetch();
      await r.fulfill({ response: res, json: { ...(await res.json()), ...cur } });
    });
  }
  Object.assign(cur, patch);
}

const [baseUrl, username, password] = process.argv.slice(2);
if (!baseUrl || !username || !password) {
  console.error("usage: ui-nav-test.mjs <base-url> <username> <password>");
  process.exit(2);
}
const { chromium } = createRequire(process.cwd() + "/")("playwright");

// Each page: sidebar section, optional tab inside that section, URL path, and an h1 / h2 headings.
// "absent" lists headings that belong to OTHER pages and must not render here.
const pages = [
  { section: "Home", label: "Home", path: "/", h1: /Good (morning|afternoon|evening), /, has: [], absent: ["All devices", "Monitoring history", "Configuration snapshots"] },
  { section: "Devices", label: "Devices", path: "/devices", h1: "Devices", has: ["All devices"], absent: ["Monitoring history"] },
  { section: "Devices", direct: true, label: "Device settings", path: "/settings", h1: "Device settings", has: ["Pick a device to see its settings"], absent: ["All devices", "Monitoring history"] },
  { section: "Devices", direct: true, label: "Backups", path: "/backups", h1: "Backups", has: ["Pick a device to back up"], absent: ["All devices", "Monitoring history"] },
  { section: "Local network", label: "Local network", path: "/local-network", h1: "Local network", has: ["Networks", "Check my addresses"], absent: ["All devices", "Monitoring history"] },
  { section: "Internet", label: "Internet", path: "/internet", h1: "Internet", has: [], absent: ["All devices", "Monitoring history"] },
  { section: "Security", label: "Security", path: "/security", h1: "Security", has: [], absent: ["All devices", "Monitoring history"] },
  // A fresh install has no usage data, so /usage is one empty state (tracking off) with no
  // section headings; the "Tracking"/"Internet traffic" headings exist only with data.
  { section: "Usage", label: "Usage", path: "/usage", h1: "Usage", has: [], absent: ["All devices", "Monitoring history"] },
  { section: "Map", label: "Map", path: "/floor-plan", h1: "Map", has: [], absent: ["All devices", "Monitoring history"] },
  { section: "Updates", label: "Updates", path: "/firmware", h1: "Updates", has: ["Update one device"], absent: ["All devices", "Monitoring history", "Software on this device", "Update several devices"] },
  { section: "Updates", tab: "Rollouts", label: "Rollouts", path: "/firmware/rollouts", h1: "Rollouts", has: ["Update several devices"], absent: ["All devices", "Monitoring history", "Update a device", "Software on this device", "Desired package set"] },
  { section: "Updates", tab: "Software", label: "Software", path: "/firmware/software", h1: "Software", has: ["Software on this device"], absent: ["All devices", "Monitoring history", "Update a device", "Update several devices"] },
  { section: "Updates", tab: "Extra packages", label: "Extra packages", path: "/firmware/packages", h1: "Extra packages", has: [], absent: ["All devices", "Monitoring history", "Update a device", "Update several devices", "Software on this device"] },
  { section: "Wi-Fi & mesh", label: "Wi-Fi & mesh", path: "/wifi", h1: "Wi-Fi & mesh", has: ["Your Wi-Fi networks"], absent: ["All devices", "Monitoring history"] },
  { section: "Guest Wi-Fi", label: "Guest Wi-Fi", path: "/guest-wifi", h1: "Guest Wi-Fi", has: ["Guest Wi-Fi QR"], absent: ["All devices", "Monitoring history"] },
  { section: "Settings", label: "Settings", path: "/preferences", h1: "Settings", has: [], absent: ["All devices", "Monitoring history"] },
  { section: "Settings", tab: "People", label: "People", path: "/preferences", h1: "Settings", has: ["People"], absent: ["All devices", "Monitoring history"] },
  { section: "Health & logs", label: "Checks", path: "/health", h1: "Health & logs", has: ["Monitoring history"], absent: ["All devices"] },
  { section: "Health & logs", tab: "Activity", label: "Activity", path: "/health", h1: "Health & logs", has: [], absent: ["All devices", "Monitoring history"] },
];
// Sidebar item for a page: its section. Pages that are tabs are reached through the section's first page.
const sectionFirst = Object.fromEntries(pages.filter(p => !p.tab && !p.direct).map(p => [p.section, p]));

const browser = await chromium.launch({ executablePath: process.env.OPENMANAGE_UI_CHROMIUM || undefined });
const errors = [];
try {
  const page = await browser.newPage();
  page.on("pageerror", e => errors.push(e.message));
  await page.goto(baseUrl + "/");
  await page.getByLabel(/username/i).fill(username);
  await page.getByLabel(/password/i).first().fill(password);
  await page.getByRole("button", { name: /sign in|log in/i }).click();
  await page.locator("aside nav a", { hasText: "Home" }).waitFor();
  // A fresh install starts in simple mode, which hides advanced pages and tabs. This test
  // covers the full navigation, so leave simple mode first. On an older database this is a
  // no-op because the preference is already off.
  await page.evaluate(async () => {
    const csrf = document.cookie.split("; ").find(c => c.startsWith("om_csrf="))?.slice("om_csrf=".length) ?? "";
    const res = await fetch("/api/preferences/ui", {
      method: "PUT",
      headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
      body: JSON.stringify({ fine_tune_open: true }),
    });
    if (!res.ok) throw new Error("could not leave simple mode");
  });
  await page.reload();
  await page.locator("aside nav a", { hasText: "Home" }).waitFor();

  const headings = async () => page.locator("h2").allInnerTexts();
  const check = async p => {
    assert.equal(new URL(page.url()).pathname, p.path, `${p.label}: URL`);
    await page.locator("h1", { hasText: p.h1 }).waitFor();
    assert.equal((await page.locator("aside nav a.active").allInnerTexts()).length, 1, `${p.label}: one active item`);
    assert.match(await page.locator("aside nav a.active").innerText(), new RegExp(p.section), `${p.label}: active item`);
    if (p.tab) assert.ok(await page.locator(".page-tabs a.on", { hasText: p.label }).count() > 0, `${p.label}: active tab`);
    // Pages load as separate chunks: wait for the expected headings instead of reading once.
    for (const h of p.has) await page.locator("h2", { hasText: h }).first().waitFor();
    const hs = await headings();
    for (const h of p.has) assert.ok(hs.includes(h), `${p.label}: missing "${h}"`);
    for (const h of p.absent) assert.ok(!hs.includes(h), `${p.label}: "${h}" belongs to another page`);
    if (p.path === "/")
      await page
        .getByRole("heading", { name: /^(Needs you|Add your first device|Welcome to OpenManage)$/ })
        .waitFor();
    console.log("PASS: sidebar → " + p.label);
  };

  for (const p of pages) {
    if (p.direct) await page.goto(baseUrl + p.path);
    else {
      await page.locator(`aside nav a[data-label="${p.section}"]`).click();
      if (p.tab) await page.locator(".page-tabs a", { hasText: p.label }).click();
    }
    await check(p);
  }
  await page.goBack();
  await check(pages.find(p => p.label === "Checks"));
  await page.goto(baseUrl + "/checks"); // deep link / reload redirects to /health?tab=checks
  await page.locator("aside nav a.active", { hasText: "Health & logs" }).waitFor();
  await check(pages.find(p => p.label === "Checks"));
  await page.goto(baseUrl + "/monitoring"); // old address redirects to /health?tab=checks
  await page.locator("aside nav a.active", { hasText: "Health & logs" }).waitFor();
  await check(pages.find(p => p.label === "Checks"));
  // Phone width hides the sidebar; the page switcher must still reach every page. Four sections
  // are anchors in the bottom bar; the rest open from the More sheet.
  await page.setViewportSize({ width: 390, height: 800 });
  assert.ok(!(await page.locator("aside.sidebar").isVisible()), "sidebar hidden on mobile");
  const goMobile = async p => {
    const anchor = page.locator(`.mobile-nav a[data-label="${p.section}"]`);
    if (await anchor.count()) await anchor.click();
    else {
      await page.locator(".mobile-nav .ui-btn-nav").click();
      const sheet = page.locator(".ui-bottom-sheet");
      await sheet.waitFor();
      await sheet.getByRole("button", { name: p.section, exact: true }).click();
      await sheet.waitFor({ state: "detached" });
    }
    await page.locator("h1", { hasText: p.h1 }).waitFor();
    assert.equal(new URL(page.url()).pathname, p.path, `mobile ${p.label}: URL`);
  };
  for (const p of pages.filter(p => !p.tab && sectionFirst[p.section] === p)) await goMobile(p);
  await page.locator(`.mobile-nav a[data-label="Devices"]`).click();
  await page.goto(baseUrl + "/backups");
  await page.locator("h1", { hasText: "Backups" }).waitFor();
  console.log("PASS: mobile page switcher reaches every page");
  // Device page: a device in the list opens its own page with tabs; all four tabs have their own address.
  await page.setViewportSize({ width: 1280, height: 900 });
  const deviceJson = [{ id: "d1", name: "Hall AP", address: "192.168.1.9", model: "Test Model", firmware: "OpenWrt 25.12.6", status: "online", last_seen_at: new Date().toISOString(), enrollable: true, config_drift: true, role: "access_point", dhcp_host: false, has_key: false, wifi_absent: false }];
  await page.route("**/api/devices", r => r.request().method() === "GET" ? r.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(deviceJson) }) : r.continue());
  await overlaySnapshot(page, { devices: deviceJson });
  await page.goto(baseUrl + "/devices");
  await page.locator("main").getByText("Hall AP", { exact: true }).first().click();
  await page.locator("h1", { hasText: "Hall AP" }).waitFor();
  assert.equal(new URL(page.url()).pathname, "/devices/d1", "device page URL");
  assert.equal(await page.locator("aside nav a.active").innerText().then(t => t.includes("Devices")), true, "Devices stays active on the device page");
  await page.getByText("Changed outside OpenManage").waitFor();
  for (const [tab, path] of [["Status", "/devices/d1/status"], ["Tools", "/devices/d1/tools"], ["Backups", "/devices/d1/backups"], ["Firmware", "/devices/d1/updates"], ["Settings", "/settings/d1"], ["Overview", "/devices/d1"]]) {
    await page.locator(".device-page .page-tabs a", { hasText: tab }).click();
    assert.equal(new URL(page.url()).pathname, path, `device tab ${tab}`);
    await page.locator("h1", { hasText: "Hall AP" }).waitFor();
  }
  await page.goto(baseUrl + "/devices/d1/backups"); // deep link keeps the tab
  await page.locator(".device-page .page-tabs a.on", { hasText: "Backups" }).waitFor();
  await page.getByRole("link", { name: "All devices" }).click();
  await page.locator("h2", { hasText: "All devices" }).waitFor();
  await resetRoutes(page);
  console.log("PASS: device page with Overview, Settings, Status, Tools, Backups and Firmware tabs");
  // Settings editor: secret fields stay hidden, disruptive changes require explicit
  // acknowledgement, and preview/apply send only the edited curated field.
  await page.setViewportSize({ width: 1280, height: 900 });
  const settingsDeviceId = "550e8400-e29b-41d4-a716-446655440000";
  const settingsDevice = { id: settingsDeviceId, name: "Editor AP", address: "192.0.2.10", model: "test-model", firmware: "test-release", status: "online", last_seen_at: new Date().toISOString(), enrollable: false, config_drift: false, role: "access_point", dhcp_host: false, has_key: true, wifi_absent: false };
  const settingsPages = { pages: [
    { key: "system", label: "System", group: "Status", packages: ["system"], fields: [
      { key: "system.timezone", label: "Timezone", kind: "string", editable: true, unlock_required: false, secret: false, risk: "safe", help: "POSIX timezone", config: "system", section: "@system[0]", option: "timezone", group: "@system[0]" },
    ] },
    { key: "wireless", label: "Wireless", group: "Network", packages: ["wireless"], fields: [] },
  ] };
  const settingsJson = body => ({ status: 200, contentType: "application/json", body: JSON.stringify(body) });
  let ssidValue = "old-network", settingsVersion = "version-one", previewRequest;
  const settingsResponse = () => ({ device_id: settingsDeviceId, captured_at: new Date().toISOString(), read_at: new Date().toISOString(), read_source: "poll", fields: [
    { key: "wireless.@wifi-iface[0].ssid", label: "SSID", kind: "string", editable: true, unlock_required: true, secret: false, risk: "disruptive", help: "Network name", config: "wireless", section: "@wifi-iface[0]", option: "ssid", group: "@wifi-iface[0]" },
  ], packages: { system: { version: "tz-one", sections: [
    { name: "@system[0]", type: "system", options: [{ name: "timezone", value: "UTC-5:30", secret: false }] },
  ] }, wireless: { version: settingsVersion, sections: [
    { name: "radio0", type: "wifi-device", options: [] },
    { name: "@wifi-iface[0]", type: "wifi-iface", options: [
      { name: "ssid", value: ssidValue, secret: false }, { name: "key", secret: true },
    ] },
  ] } } });
  const batchRecord = (status, id = 41) => ({ id, device_id: settingsDeviceId, setting: "settings.batch", label: "Settings batch", old_value: "", new_value: "", status, detail: "", created_at: new Date().toISOString(), expires_at: new Date(Date.now() + 600000).toISOString(), finished_at: null, disruption_acknowledged: true, changes: [{ setting: "wireless.@wifi-iface[0].ssid", label: "SSID", old_value: "old-network", new_value: "new-network" }] });
  await page.route("**/api/devices", r => r.fulfill(settingsJson([settingsDevice])));
  await overlaySnapshot(page, { devices: [settingsDevice] });
  await page.route("**/api/config-schema", r => r.fulfill(settingsJson(settingsPages)));
  await page.route(`**/api/devices/${settingsDeviceId}/settings`, r => r.fulfill(settingsJson(settingsResponse())));
  await page.route(`**/api/devices/${settingsDeviceId}/config-change-batches`, async r => {
    if (r.request().method() === "POST") {
      previewRequest = r.request().postDataJSON();
      return r.fulfill(settingsJson(batchRecord("previewed")));
    }
    return r.fulfill(settingsJson([]));
  });
  await page.route(`**/api/devices/${settingsDeviceId}/config-change-batches/*/apply`, async r => {
    ssidValue = "new-network";
    settingsVersion = "version-two";
    return r.fulfill(settingsJson(batchRecord("applied")));
  });
  await page.goto(baseUrl + "/settings/" + settingsDeviceId);
  await page.getByRole("button", { name: "System", exact: true }).click();
  const timezone = page.getByLabel("Time zone (city or UTC offset)", { exact: true }).first();
  await timezone.fill("UTC+5:30");
  await timezone.press("Tab");
  assert.equal(await timezone.inputValue(), "UTC-5:30", "typed UTC+5:30 stores the POSIX UTC-5:30");
  await timezone.focus();
  await page.keyboard.press("Tab");
  assert.equal(await timezone.inputValue(), "UTC-5:30", "an unchanged POSIX value keeps its sign on blur");
  await page.getByRole("button", { name: "Wireless", exact: true }).click();
  const ssidInput = page.getByRole("textbox", { name: "SSID", exact: true });
  assert.ok(await ssidInput.isDisabled(), "existing SSID stays locked until explicit unlock");
  await page.getByLabel("Unlock this existing SSID to edit it").check();
  await page.getByRole("textbox", { name: "SSID", exact: true }).fill("new-network");
  await page.getByRole("button", { name: "Review and apply" }).click(); // the basket bar opens the review form
  const previewButton = page.getByRole("button", { name: /Preview 1 change/ });
  assert.ok(await previewButton.isDisabled(), "disruptive edit requires an explicit acknowledgement");
  await page.getByLabel(/I understand these changes/).check();
  await previewButton.click();
  await page.getByText("Settings preview · 1 change").waitFor();
  assert.deepEqual(previewRequest.changes, [{ setting: "wireless.@wifi-iface[0].ssid", value: "new-network", unlock_existing: true }]);
  assert.equal(previewRequest.acknowledge_disruption, true);
  assert.equal(previewRequest.base_versions.wireless, "version-one");
  assert.ok(!(await page.locator("body").innerText()).includes("secret-fixture"), "secret values must not appear in the settings UI");
  await page.getByRole("button", { name: "Apply with rollback" }).click();
  await page.getByText("Settings were applied, verified over a fresh connection, and confirmed.").waitFor();
  await page.getByRole("textbox", { name: "SSID", exact: true }).waitFor();
  assert.equal(await page.getByRole("textbox", { name: "SSID", exact: true }).inputValue(), "new-network");
  await resetRoutes(page);
  console.log("PASS: settings batch preview, disruption acknowledgement, secret redaction and apply flow");
  // Floor plan rooms: sizes in feet (units follow the browser language), rename from the map, canvas follows the rooms (nothing is saved).
  await page.goto(baseUrl + "/floor-plan");
  await page.locator("h1", { hasText: "Map" }).waitFor();
  const box = async () => (await page.locator("svg.fp-svg").getAttribute("viewBox")).split(" ").map(Number);
  await page.getByRole("button", { name: /add room/i }).click(); // the empty map offers it; it opens the editor with a 12 x 10 ft room selected
  await page.locator(".fp-room-size", { hasText: "120 ft²" }).waitFor();
  const small = await box();
  await page.getByLabel(/width/i).first().fill("60");
  await page.locator(".fp-room-size", { hasText: "600 ft²" }).waitFor();
  const wide = await box();
  assert.ok(wide[2] > small[2], "canvas grows with the room");
  await page.getByLabel(/width/i).first().fill("12");
  const back = await box();
  assert.ok(back[2] < wide[2], "canvas shrinks with the room");
  // Resize steps are a quarter foot, not a whole foot; a plain drag lands on a quarter, Shift drags freely.
  const handle = page.locator("rect.fp-h-e");
  const dragHandle = async (dx, dy, shift) => {
    const hb = await handle.boundingBox();
    await page.mouse.move(hb.x + hb.width / 2, hb.y + hb.height / 2);
    if (shift) await page.keyboard.down("Shift");
    await page.mouse.down();
    await page.mouse.move(hb.x + hb.width / 2 + dx, hb.y + hb.height / 2 + dy, { steps: 6 });
    await page.mouse.up();
    if (shift) await page.keyboard.up("Shift");
    return page.locator("rect.fp-room").first().evaluate(e => Number(e.getAttribute("width")) / 0.3048);
  };
  const quarter = await dragHandle(await page.evaluate(() => {
    const svg = document.querySelector("svg.fp-svg"), r = svg.getBoundingClientRect(), vb = svg.viewBox.baseVal;
    return (0.35 * 0.3048) / (vb.width / r.width); // 0.35 ft in screen pixels, whatever the map width
  }), 0, false);
  assert.ok(Math.abs(quarter * 4 - Math.round(quarter * 4)) < 1e-6 && Math.abs(quarter - Math.round(quarter)) > 0.1, `plain drag should land on a quarter foot, got ${quarter} ft`);
  const free = await dragHandle(3, 0, true);
  assert.ok(Math.abs(free * 4 - Math.round(free * 4)) > 0.01, `Shift drag should not snap, got ${free} ft`);
  await page.getByLabel(/width/i).first().fill("12");
  await page.locator(".fp-room-size", { hasText: "120 ft²" }).waitFor();
  // A second room is drawn beside the first with the Draw tool, never on top of it.
  const toScreen0 = (x, y) => page.evaluate(([px, py]) => {
    const svg = document.querySelector("svg.fp-svg"), r = svg.getBoundingClientRect(), vb = svg.viewBox.baseVal;
    return { x: r.left + (px - vb.x) / vb.width * r.width, y: r.top + (py - vb.y) / vb.height * r.height };
  }, [x, y]);
  await page.locator("svg.fp-svg").scrollIntoViewIfNeeded();
  await page.getByRole("button", { name: "Draw room" }).click(); // (the R key is ignored while a field has focus)
  const from = await toScreen0(4.5, 0.5), to = await toScreen0(5.9, 2.5);
  await page.mouse.move(from.x, from.y);
  await page.mouse.down();
  await page.mouse.move(to.x, to.y, { steps: 6 });
  await page.mouse.up();
  await page.waitForFunction(() => document.querySelectorAll("rect.fp-room").length === 2);
  const rects = await page.locator("rect.fp-room").evaluateAll(els => els.map(e => ["x", "y", "width", "height"].map(k => Number(e.getAttribute(k)))));
  const [[ax, ay, aw, ah], [bx, by, bw, bh]] = rects;
  assert.ok(!(ax < bx + bw - 0.01 && ax + aw > bx + 0.01 && ay < by + bh - 0.01 && ay + ah > by + 0.01), "new room overlaps the first");
  await page.getByRole("button", { name: "Delete room" }).click(); // the drawn room was selected
  await page.locator(".fp-room-name").first().dblclick();
  await page.waitForFunction(() => document.activeElement?.getAttribute("data-room"), null, { timeout: 5000 });
  await page.keyboard.type("Kitchen");
  await page.locator(".fp-room-name", { hasText: "KITCHEN" }).waitFor();
  console.log("PASS: floor plan rooms in feet, renamable, canvas fits rooms");
  await page.getByRole("button", { name: "Delete room" }).click(); // rooms would hold the corner; start the image test without any
  // Plan image: upload a PNG (it lands on the top-left corner), scale it by typing a width in feet,
  // crop it to its top-left quarter, then remove it again.
  const png = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/q842iQAAAABJRU5ErkJggg==", "base64");
  await page.locator('input[aria-label="Upload plan image"]').setInputFiles({ name: "plan.png", mimeType: "image/png", buffer: png });
  const planImg = page.locator("svg.fp-plan-image");
  await planImg.waitFor();
  // Removing the picture asks in the in-app confirm dialog, not window.confirm.
  const removePlanImage = async () => {
    await page.getByRole("button", { name: "Remove plan image" }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Remove image", exact: true }).click();
    await planImg.waitFor({ state: "detached" });
  };
  const geom = () => planImg.evaluate(e => ["x", "y", "width", "height"].map(k => Number(e.getAttribute(k))));
  const [ix, iy] = await geom();
  assert.ok(ix === 0 && iy === 0, `plan image should sit on the top-left corner, got ${ix},${iy}`);
  await page.getByLabel("Plan image width").fill("30");
  await page.getByLabel("Plan image width").press("Enter");
  await page.waitForFunction(() => Math.abs(Number(document.querySelector("svg.fp-plan-image").getAttribute("width")) - 30 * 0.3048) < 0.01);
  // Dragging the picture away from the corner and saving: the next load pulls it back (snap on load).
  await planImg.scrollIntoViewIfNeeded(); // the page may be scrolled so the picture's centre is off screen
  const ib = await planImg.boundingBox();
  await page.mouse.move(ib.x + ib.width / 2, ib.y + ib.height / 2);
  await page.mouse.down();
  await page.mouse.move(ib.x + ib.width / 2 + 120, ib.y + ib.height / 2 + 80, { steps: 5 });
  await page.mouse.up();
  const [mx] = await geom();
  assert.ok(mx > 1, `dragging should move the picture off the corner, got x=${mx}`);
  // Changes save by themselves 800 ms after the last one.
  await page.waitForTimeout(1200);
  await page.getByText("All changes saved").waitFor();
  await page.reload();
  await planImg.waitFor();
  await page.getByRole("button", { name: "Edit map" }).click();
  const [sx, sy] = await geom();
  assert.ok(sx === 0 && sy === 0, `plan image should snap back to the corner on load, got ${sx},${sy}`);
  await page.getByRole("button", { name: "Crop" }).click();
  const [tl, br] = await page.locator("rect.fp-handle.img").all();
  await br.scrollIntoViewIfNeeded(); // the 30 ft picture is taller than the viewport, so its bottom handle can start off-screen
  const a = await tl.boundingBox(), z = await br.boundingBox();
  await page.mouse.move(z.x + z.width / 2, z.y + z.height / 2);
  await page.mouse.down();
  await page.mouse.move((a.x + z.x) / 2 + z.width / 2, (a.y + z.y) / 2 + z.height / 2, { steps: 5 });
  await page.mouse.up();
  await page.getByRole("button", { name: "Apply crop" }).click();
  await planImg.waitFor();
  const [cx, cy, cw, ch] = await geom();
  assert.ok(cx === 0 && cy === 0, `cropped image should stay on the corner, got ${cx},${cy}`);
  assert.ok(Math.abs(cw - 15 * 0.3048) < 0.3 && Math.abs(ch - cw) < 0.01, `crop should keep about half the width, got ${cw}x${ch}`);
  await removePlanImage();
  // The scale bar stays after the picture is gone, and a new upload reuses the width that was set.
  assert.match(await page.locator("svg.fp-svg g.fp-scale text").textContent(), /^\d+ ft$/, "scale bar should show after the image is removed");
  await page.locator('input[aria-label="Upload plan image"]').setInputFiles({ name: "plan.png", mimeType: "image/png", buffer: png });
  await planImg.waitFor();
  const [, , rw] = await geom();
  assert.ok(Math.abs(rw - cw) < 0.01, `re-upload should reuse the removed width ${cw}, got ${rw}`);
  await removePlanImage();
  console.log("PASS: floor plan image upload on the corner, scale, crop and removal");
  // Client dots follow the room of their AP. An AP on the wall shared by two rooms serves both, so its
  // clients are spread over both rooms rather than all landing in the first (API answers are mocked).
  const mocked = page;
  const json = body => ({ status: 200, contentType: "application/json", body: JSON.stringify(body) });
  const dev = (id, name) => ({ id, name, address: "192.0.2." + id, model: "", firmware: "", status: "online", last_seen_at: new Date().toISOString(), enrollable: false, config_drift: false, role: "access_point", dhcp_host: false, has_key: true });
  const planRoute = plan => r => r.fulfill(json(r.request().method() === "PUT" ? JSON.parse(r.request().postData()) : plan)); // autosave PUTs echo what was sent
  const clients = [];
  for (let i = 0; i < 8; i++) clients.push({ id: "c" + i, label: "", name: "Phone " + i, mac_hint: "aa:0" + i, hidden: false, device_id: i < 4 ? "1" : "2", interface: "wlan0", signal_dbm: -50, connected: true, last_seen: new Date().toISOString() });
  await mocked.route("**/api/devices", r => r.fulfill(json([dev("1", "AP-One"), dev("2", "AP-Two")])));
  await overlaySnapshot(mocked, { devices: [dev("1", "AP-One"), dev("2", "AP-Two")] });
  await mocked.route("**/api/floor-plan", planRoute({
    rooms: [{ id: "a", name: "Living", x: 0, y: 0, w: 6, h: 5 }, { id: "b", name: "Office", x: 6, y: 0, w: 4, h: 5 }],
    placements: [{ device_id: "1", x: 3, y: 0 }, { device_id: "2", x: 6, y: 2.5 }] }));
  await mocked.route("**/api/wifi-clients", r => r.fulfill(json(clients)));
  await overlaySnapshot(mocked, { clients: clients });
  await mocked.route("**/api/wifi-client-events**", r => r.fulfill(json([])));
  await mocked.goto(baseUrl + "/floor-plan");
  await mocked.locator("circle.fp-client").first().waitFor();
  await mocked.getByRole("button", { name: "Actions for Phone 0" }).click();
  await mocked.getByRole("menuitem", { name: "Hide from map" }).waitFor();
  await mocked.keyboard.press("Escape");
  const perRoom = await mocked.evaluate(() => {
    const rooms = [...document.querySelectorAll("rect.fp-room")].map(r => ["x", "y", "width", "height"].map(k => Number(r.getAttribute(k))));
    const n = [0, 0];
    document.querySelectorAll("circle.fp-client").forEach(c => { const x = Number(c.getAttribute("cx")), y = Number(c.getAttribute("cy")); rooms.forEach(([rx, ry, rw, rh], i) => { if (x >= rx && x <= rx + rw && y >= ry && y <= ry + rh) n[i]++; }); });
    return n;
  });
  assert.ok(perRoom[0] >= 4 && perRoom[1] >= 1, `clients of AP-One stay in Living and the shared-wall AP-Two reaches Office, got ${perRoom}`);
  // Moving an AP into a room next to the shared wall puts it inside that room, and its clients follow it.
  const toScreen = (px, py) => mocked.evaluate(([x, y]) => {
    const svg = document.querySelector("svg.fp-svg"), r = svg.getBoundingClientRect(), vb = svg.viewBox.baseVal;
    return { x: r.left + (x - vb.x) / vb.width * r.width, y: r.top + (y - vb.y) / vb.height * r.height };
  }, [px, py]);
  // The drag can land before the page has settled and miss the AP, so retry it a few times
  // from the AP's start position and only fail when no attempt moves the clients.
  const split = () => mocked.evaluate(() => {
    const rooms = [...document.querySelectorAll("rect.fp-room")].map(r => ["x", "y", "width", "height"].map(k => Number(r.getAttribute(k))));
    const n = [0, 0];
    document.querySelectorAll("circle.fp-client").forEach(c => { const x = Number(c.getAttribute("cx")), y = Number(c.getAttribute("cy")); rooms.forEach(([rx, ry, rw, rh], i) => { if (x >= rx && x <= rx + rw && y >= ry && y <= ry + rh) n[i]++; }); });
    return n;
  });
  await mocked.waitForLoadState("networkidle");
  await mocked.getByRole("button", { name: "Edit map" }).click(); // access points move only in the editor
  let moved = false;
  for (let attempt = 0; attempt < 4 && !moved; attempt++) {
    const from = await toScreen(6, 2.5), to = await toScreen(6.4, 2.5);
    await mocked.mouse.move(from.x, from.y);
    await mocked.mouse.down();
    await mocked.mouse.move(to.x, to.y, { steps: 6 });
    await mocked.mouse.up();
    for (let i = 0; i < 20 && !moved; i++) { const n = await split(); moved = n[0] === 4 && n[1] === 4; if (!moved) await mocked.waitForTimeout(250); }
  }
  assert.ok(moved, `dragging AP-Two into Office moves its clients with it, got ${await split()}`);
  await resetRoutes(mocked);
  console.log("PASS: client dots follow their AP into its room, shared-wall AP spreads over both rooms");
  // A device name can suggest a room (br1 -> Bedroom 1, a name ending in br2 -> Bedroom 2) until the
  // administrator pins another room (API answers are mocked).
  const namedClients = [
    { id: "n1", label: "", name: "br1-clock", mac_hint: "aa:11", hidden: false, device_id: "1", interface: "wlan0", signal_dbm: -50, connected: false, last_seen: new Date().toISOString() },
    { id: "n2", label: "", name: "speaker-br2", mac_hint: "aa:12", hidden: false, device_id: "1", interface: "wlan0", signal_dbm: -50, connected: false, last_seen: new Date().toISOString() },
    { id: "n3", label: "", name: "kitchen-radio", mac_hint: "aa:13", hidden: false, device_id: "1", interface: "wlan0", signal_dbm: -50, connected: false, last_seen: new Date().toISOString(), room_source: "calibrated", room_id: "living" },
  ];
  await mocked.route("**/api/devices", r => r.fulfill(json([dev("1", "AP-One")])));
  await overlaySnapshot(mocked, { devices: [dev("1", "AP-One")] });
  await mocked.route("**/api/floor-plan", planRoute({
    rooms: [{ id: "living", name: "Living", x: 0, y: 0, w: 6, h: 5 }, { id: "b1", name: "Bedroom 1", x: 6, y: 0, w: 4, h: 5 }, { id: "b2", name: "Bedroom 2", x: 10, y: 0, w: 4, h: 5 }],
    placements: [{ device_id: "1", x: 3, y: 2.5 }] }));
  await mocked.route("**/api/wifi-clients", r => r.fulfill(json(namedClients)));
  await overlaySnapshot(mocked, { clients: namedClients });
  await mocked.route("**/api/wifi-client-events**", r => r.fulfill(json([])));
  await mocked.goto(baseUrl + "/floor-plan");
  await mocked.locator("circle.fp-client").first().waitFor();
  const usualRoom = async name => {
    await mocked.getByRole("button", { name: "Actions for " + name }).click();
    await mocked.getByRole("menuitem", { name: "Move to room" }).click();
    return mocked.getByLabel("Room for " + name).inputValue();
  };
  assert.equal(await usualRoom("br1-clock"), "b1", "br1 defaults to Bedroom 1");
  assert.equal(await usualRoom("speaker-br2"), "b2", "a name ending in br2 defaults to Bedroom 2");
  assert.equal(await usualRoom("kitchen-radio"), "", "an unrelated name has no guessed room");
  const roomDots = await mocked.evaluate(() => {
    const rooms = [...document.querySelectorAll("rect.fp-room")].map(r => ["x", "y", "width", "height"].map(k => Number(r.getAttribute(k))));
    const n = rooms.map(() => 0);
    document.querySelectorAll("circle.fp-client").forEach(c => { const x = Number(c.getAttribute("cx")), y = Number(c.getAttribute("cy")); rooms.forEach(([rx, ry, rw, rh], i) => { if (x >= rx && x <= rx + rw && y >= ry && y <= ry + rh) n[i]++; }); });
    return n;
  });
  assert.deepEqual(roomDots.slice(1), [1, 1], `br1 and br2 clients land in their bedrooms, got ${roomDots}`);
  // Moving a device with no guessed room from the row menu puts its dot in the chosen room, even
  // though it is connected to an access point in another room.
  await mocked.route("**/api/wifi-clients/*", r => {
    if (r.request().method() !== "PATCH") return r.continue();
    const body = JSON.parse(r.request().postData());
    const id = new URL(r.request().url()).pathname.split("/").pop();
    Object.assign(namedClients.find(c => c.id === id), body);
    return r.fulfill(json(namedClients.find(c => c.id === id)));
  });
  await mocked.getByRole("button", { name: "Actions for kitchen-radio" }).click();
  await mocked.getByRole("menuitem", { name: "Move to room" }).click();
  await mocked.getByLabel("Room for kitchen-radio").selectOption("b2");
  await mocked.waitForFunction(() => { const c = document.querySelector('circle[data-client="n3"]'); return c && Number(c.getAttribute("cx")) >= 10; });
  await mocked.locator(".fp-devices li", { hasText: "kitchen-radio" }).getByText(/Bedroom 2/).waitFor();
  console.log("PASS: moving a device to another room moves its dot");
  await mocked.getByText("Room guessed from its name").first().waitFor();
  await resetRoutes(mocked);
  console.log("PASS: device names suggest a bedroom until the user pins a room");
  // An empty map offers the setup wizard: a layout template, then access points named after a room land in it (API answers are mocked).
  await mocked.route("**/api/devices", r => r.fulfill(json([dev("1", "Living room AP"), dev("2", "AP-Two")])));
  await overlaySnapshot(mocked, { devices: [dev("1", "Living room AP"), dev("2", "AP-Two")] });
  await mocked.route("**/api/floor-plan", planRoute({ rooms: [], placements: [] }));
  await mocked.route("**/api/wifi-clients", r => r.fulfill(json([])));
  await overlaySnapshot(mocked, { clients: [] });
  await mocked.route("**/api/wifi-client-events**", r => r.fulfill(json([])));
  await mocked.goto(baseUrl + "/floor-plan");
  await mocked.getByText("Set up your map in 2 minutes").waitFor();
  await mocked.getByRole("button", { name: "Set up map" }).click();
  await mocked.getByRole("button", { name: /Pick a layout/ }).click();
  await mocked.getByRole("button", { name: /1 bedroom/ }).click();
  await mocked.getByRole("button", { name: "Next" }).click();
  await mocked.getByRole("button", { name: "Finish" }).click();
  await mocked.getByText("Your map is ready.").waitFor();
  await mocked.getByRole("button", { name: "View map" }).click();
  await mocked.waitForFunction(() => document.querySelectorAll("rect.fp-room").length === 4);
  assert.equal(await mocked.locator(".fp-ap-g").count(), 1, "only the access point named after a room is placed");
  await resetRoutes(mocked);
  console.log("PASS: setup wizard builds rooms from a template and places the named access point");
  // The old /floor-plan?tab=calibration address opens the dialog of the first room that is not calibrated yet (API answers are mocked).
  await mocked.route("**/api/devices", r => r.fulfill(json([dev("1", "AP-One")])));
  await overlaySnapshot(mocked, { devices: [dev("1", "AP-One")] });
  await mocked.route("**/api/floor-plan", planRoute({ rooms: [{ id: "a", name: "Living", x: 0, y: 0, w: 6, h: 5 }, { id: "b", name: "Office", x: 6, y: 0, w: 4, h: 5 }], placements: [{ device_id: "1", x: 3, y: 2 }] }));
  await mocked.route("**/api/wifi-clients", r => r.fulfill(json([])));
  await overlaySnapshot(mocked, { clients: [] });
  await mocked.route("**/api/wifi-client-events**", r => r.fulfill(json([])));
  await mocked.route("**/api/wifi/calibration", r => r.fulfill(json([{ room_id: "a", room_name: "Living", samples: 3, last_at: null, ready: true }])));
  await mocked.goto(baseUrl + "/floor-plan?tab=calibration");
  await mocked.getByRole("dialog").getByRole("heading", { name: "Calibrate Office" }).waitFor();
  assert.ok(!mocked.url().includes("tab=calibration"), "the old tab address is dropped once the dialog opens");
  await mocked.keyboard.press("Escape");
  await mocked.getByText("1 of 2 rooms calibrated").waitFor();
  await resetRoutes(mocked);
  console.log("PASS: calibration opens as a dialog from the old address and the panel counts calibrated rooms");
  // Phone: the map is view-only, the device panel is a bottom sheet, and a pinch zooms the plan
  // (API answers are mocked).
  await mocked.setViewportSize({ width: 390, height: 800 });
  await mocked.route("**/api/devices", r => r.fulfill(json([dev("1", "AP-One"), dev("2", "AP-Two")])));
  await overlaySnapshot(mocked, { devices: [dev("1", "AP-One"), dev("2", "AP-Two")] });
  await mocked.route("**/api/floor-plan", planRoute({
    rooms: [{ id: "a", name: "Living", x: 0, y: 0, w: 6, h: 5 }, { id: "b", name: "Office", x: 6, y: 0, w: 4, h: 5 }],
    placements: [{ device_id: "1", x: 3, y: 0 }, { device_id: "2", x: 6, y: 2.5 }] }));
  await mocked.route("**/api/wifi-clients", r => r.fulfill(json(clients)));
  await overlaySnapshot(mocked, { clients: clients });
  await mocked.route("**/api/wifi-client-events**", r => r.fulfill(json([])));
  await mocked.route("**/api/wifi/calibration", r => r.fulfill(json([])));
  await mocked.goto(baseUrl + "/floor-plan");
  await mocked.locator("circle.fp-client").first().waitFor();
  const noSideScroll = () => mocked.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth + 1);
  assert.ok(await noSideScroll(), "no sideways scroll on a phone");
  const sheet = mocked.locator(".fp-sheet"), sheetHandle = sheet.getByRole("button", { name: /8 devices/ });
  await sheetHandle.waitFor();
  await sheetHandle.click();
  await sheet.getByRole("radio", { name: /Devices/ }).waitFor();
  const sheetBox = await sheet.boundingBox(), navBox = await mocked.locator(".mobile-nav").boundingBox();
  assert.ok(sheetBox.y + sheetBox.height <= navBox.y + 1, "the sheet clears the page switcher");
  assert.ok(await noSideScroll(), "no sideways scroll with the sheet open");
  await sheet.getByRole("radio", { name: /Roaming/ }).click();
  await sheet.getByText("No roaming yet. Moves between access points appear here.").waitFor();
  await sheetHandle.click();
  await sheet.getByRole("radio", { name: /Devices/ }).waitFor({ state: "hidden" });
  console.log("PASS: phone map uses a bottom sheet for devices");
  const plan = mocked.locator("svg.fp-svg"), before = await plan.getAttribute("viewBox"), svgBox = await plan.boundingBox();
  const at = (fx, fy) => ({ clientX: svgBox.x + svgBox.width * fx, clientY: svgBox.y + svgBox.height * fy });
  await plan.dispatchEvent("pointerdown", { pointerId: 1, pointerType: "touch", isPrimary: true, button: 0, buttons: 1, ...at(.35, .5) });
  await plan.dispatchEvent("pointerdown", { pointerId: 2, pointerType: "touch", isPrimary: false, button: 0, buttons: 1, ...at(.65, .5) });
  await plan.dispatchEvent("pointermove", { pointerId: 1, pointerType: "touch", isPrimary: true, buttons: 1, ...at(.25, .5) });
  await plan.dispatchEvent("pointermove", { pointerId: 2, pointerType: "touch", isPrimary: false, buttons: 1, ...at(.75, .5) });
  await plan.dispatchEvent("pointerup", { pointerId: 1, pointerType: "touch", isPrimary: true, ...at(.25, .5) });
  await plan.dispatchEvent("pointerup", { pointerId: 2, pointerType: "touch", isPrimary: false, ...at(.75, .5) });
  await mocked.waitForFunction(view => document.querySelector("svg.fp-svg")?.getAttribute("viewBox") !== view, before);
  await mocked.getByRole("button", { name: "Edit map" }).click();
  await mocked.getByText("Editing works best on a larger screen.").waitFor();
  assert.ok(await noSideScroll(), "no sideways scroll with the edit callout");
  assert.equal(await mocked.getByRole("button", { name: "Done" }).count(), 0, "the editor stays closed on a phone");
  await mocked.getByRole("button", { name: "Edit anyway" }).click();
  await mocked.getByRole("button", { name: "Done" }).waitFor();
  await resetRoutes(mocked);
  await mocked.setViewportSize({ width: 1280, height: 900 });
  console.log("PASS: phone map pinches, warns before editing and opens the editor only on request");
  // S16a: a room name zooms the camera to that room; Escape, the breadcrumb, Back and Fit return home.
  await mocked.route("**/api/devices", r => r.fulfill(json([dev("1", "AP-One"), dev("2", "AP-Two")])));
  await overlaySnapshot(mocked, { devices: [dev("1", "AP-One"), dev("2", "AP-Two")] });
  await mocked.route("**/api/floor-plan", planRoute({
    rooms: [{ id: "a", name: "Living", x: 0, y: 0, w: 6, h: 5 }, { id: "b", name: "Office", x: 6, y: 0, w: 4, h: 5 }],
    placements: [{ device_id: "1", x: 3, y: 0 }, { device_id: "2", x: 6, y: 2.5 }] }));
  await mocked.route("**/api/wifi-clients", r => r.fulfill(json(clients)));
  await overlaySnapshot(mocked, { clients: clients });
  await mocked.route("**/api/wifi-client-events**", r => r.fulfill(json([])));
  await mocked.route("**/api/wifi/calibration", r => r.fulfill(json([])));
  await mocked.goto(baseUrl + "/floor-plan");
  await mocked.locator("circle.fp-client").first().waitFor();
  const planSvg = mocked.locator("svg.fp-svg"), homeBox = await planSvg.getAttribute("viewBox");
  const living = mocked.getByRole("button", { name: /Living, room. Press Enter to zoom in/ });
  // The camera flies for 600 ms. Wait until the viewBox stops changing (10 frames in a row), so a
  // step never fires Escape, Back or a breadcrumb click in the middle of a fly-in.
  const settled = () => mocked.evaluate(() => new Promise(resolve => {
    const box = () => document.querySelector("svg.fp-svg")?.getAttribute("viewBox");
    let last = box(), still = 0;
    const tick = () => {
      const now = box();
      still = now === last ? still + 1 : 0;
      last = now;
      if (still >= 10) resolve(now); else requestAnimationFrame(tick);
    };
    requestAnimationFrame(tick);
  }));
  const openLiving = async () => {
    await living.click({ position: { x: 12, y: 12 } });
    await mocked.getByRole("button", { name: /Whole home/ }).waitFor();
    await settled();
  };
  const dragFrom = await living.boundingBox();
  await mocked.mouse.move(dragFrom.x + 20, dragFrom.y + 20);
  await mocked.mouse.down();
  await mocked.mouse.move(dragFrom.x + 44, dragFrom.y + 38, { steps: 4 });
  await mocked.mouse.up();
  await mocked.waitForTimeout(250);
  assert.equal(await mocked.locator(".fp-crumb").count(), 0, "dragging on a room does not zoom");
  const homeAgain = async () => {
    await mocked.locator(".fp-crumb").waitFor({ state: "detached" });
    await mocked.waitForFunction(box => document.querySelector("svg.fp-svg")?.getAttribute("viewBox") === box, homeBox);
    await mocked.waitForFunction(() => !window.location.search.includes("room="));
  };
  await openLiving();
  await mocked.getByRole("button", { name: /Whole home/ }).waitFor();
  assert.ok(mocked.url().includes("room=a"), "the zoomed room is in the URL");
  assert.equal(await mocked.locator(".fp-room-g.dim").count(), 1, "the other room fades back");
  await mocked.waitForFunction(box => document.querySelector("svg.fp-svg")?.getAttribute("viewBox") !== box, homeBox);
  assert.notEqual(await planSvg.getAttribute("viewBox"), homeBox, "the camera moved to the room");
  await mocked.keyboard.press("Escape");
  await homeAgain();
  await openLiving();
  await mocked.locator(".fp-crumb").click();
  await homeAgain();
  await openLiving();
  await mocked.goBack();
  await homeAgain();
  await openLiving();
  await mocked.getByRole("button", { name: "Fit to plan" }).click();
  await homeAgain();
  await mocked.emulateMedia({ reducedMotion: "reduce" });
  const firstRoom = mocked.locator("rect.fp-room").first();
  await firstRoom.focus();
  await mocked.keyboard.press("Enter");
  // Reduced motion must land at the destination at once. Check within 150 ms, well before the
  // 600 ms animation could finish, that the viewBox is already stable and not the home box.
  // Waiting for the button first is not enough: on a loaded runner that wait can outlast the
  // animation, so a check made after it would pass even when reduced motion was ignored.
  const landedBox = await mocked.evaluate(async (home) => {
    const box = () => document.querySelector("svg.fp-svg")?.getAttribute("viewBox");
    const start = performance.now();
    let last = box(), still = 0;
    while (performance.now() - start < 150) {
      await new Promise((r) => requestAnimationFrame(r));
      const now = box();
      if (now === last) still++;
      else { still = 0; last = now; }
      if (still >= 3 && now !== home) return now;
    }
    return box();
  }, homeBox);
  assert.notEqual(landedBox, homeBox, "reduced motion lands at the room at once");
  await mocked.getByRole("button", { name: /Whole home/ }).waitFor();
  await mocked.waitForTimeout(900);
  assert.equal(await planSvg.getAttribute("viewBox"), landedBox, "reduced motion lands without the 600 ms camera animation");
  assert.equal(await mocked.evaluate(() => document.activeElement?.tagName), "rect", "focus stays on the room");
  await mocked.keyboard.press("Escape");
  await mocked.locator(".fp-crumb").waitFor({ state: "detached" });
  await mocked.emulateMedia({ reducedMotion: "no-preference" });
  await resetRoutes(mocked);
  console.log("PASS: room names zoom, Escape/breadcrumb/Back/Fit return, keyboard focus stays on the room");
  // Dark theme: the map surface stays light, so labels must keep their dark ink and the range
  // discs must never fall back to black. Coverage tints stay visible on the light surface.
  await mocked.route("**/api/devices", r => r.fulfill(json([dev("1", "AP-One"), dev("2", "AP-Two")])));
  await overlaySnapshot(mocked, { devices: [dev("1", "AP-One"), dev("2", "AP-Two")] });
  await mocked.route("**/api/floor-plan", planRoute({
    rooms: [{ id: "a", name: "Living", x: 0, y: 0, w: 6, h: 5 }, { id: "b", name: "Office", x: 6, y: 0, w: 4, h: 5 }],
    placements: [{ device_id: "1", x: 3, y: 2.5 }, { device_id: "2", x: 8, y: 2.5 }] }));
  await mocked.route("**/api/wifi-clients", r => r.fulfill(json([])));
  await overlaySnapshot(mocked, { clients: [] });
  await mocked.route("**/api/wifi-client-events**", r => r.fulfill(json([])));
  await mocked.route("**/api/wifi/calibration", r => r.fulfill(json([])));
  await mocked.route("**/api/wifi/coverage", r => r.fulfill(json({ source: "Test estimate", hints: [], rooms: [
    { id: "a", name: "Living", verdict: "good", aps: [], samples: 3, stale: false },
    { id: "b", name: "Office", verdict: "uncalibrated", aps: [], samples: 0, stale: false }] })));
  await mocked.evaluate(() => localStorage.setItem("om_theme", "dark"));
  await mocked.reload();
  const roomName = mocked.locator("text.fp-room-name").first();
  await roomName.waitFor();
  assert.equal(await mocked.evaluate(() => document.documentElement.dataset.theme), "dark", "the dark theme is active");
  const nameFill = await roomName.evaluate(e => getComputedStyle(e).fill);
  assert.ok(nameFill !== "rgb(255, 255, 255)" && nameFill !== "rgb(0, 0, 0)", `room names keep dark map ink, got ${nameFill}`);
  await mocked.getByRole("switch", { name: /Show coverage/i }).click();
  await mocked.locator(".fp-coverage-layer").waitFor();
  const goodFill = await mocked.locator(".fp-cov-good").first().evaluate(e => getComputedStyle(e).fill);
  assert.ok(goodFill !== "rgb(0, 0, 0)" && goodFill !== "rgba(0, 0, 0, 0)", `coverage tint must be visible, got ${goodFill}`);
  assert.equal(await roomName.evaluate(e => getComputedStyle(e).fill), nameFill, "coverage does not hide room names");
  await mocked.locator(".fp-coverage-legend").getByText("Good", { exact: true }).waitFor();
  await mocked.evaluate(() => localStorage.setItem("om_theme", "light"));
  await mocked.reload();
  await resetRoutes(mocked);
  console.log("PASS: dark map labels and coverage tints stay readable");
  // An AP whose Wi-Fi poll failed is named in the Devices panel instead of silently having no devices
  // (API answers are mocked).
  const mockJson = body => ({ status: 200, contentType: "application/json", body: JSON.stringify(body) });
  const apDev = (id, name) => ({ id, name, address: "192.0.2." + id, model: "", firmware: "", status: "online", last_seen_at: new Date().toISOString(), enrollable: false, config_drift: false, role: "access_point", dhcp_host: false, has_key: true });
  await page.route("**/api/devices", r => r.fulfill(mockJson([apDev("1", "AP-One"), apDev("2", "AP-Two")])));
  await overlaySnapshot(page, { devices: [apDev("1", "AP-One"), apDev("2", "AP-Two")] });
  await page.route("**/api/monitoring/settings", r => r.fulfill(mockJson({ enabled: true, interval_seconds: 300, client_tracking_enabled: true, client_poll_interval_seconds: 300 })));
  await page.route("**/api/wifi-clients/status", r => r.fulfill(mockJson([
    { device_id: "1", polled_at: new Date().toISOString(), ok: true, clients: 4 },
    { device_id: "2", polled_at: new Date().toISOString(), ok: false, error: "poll failed: device output exceeded the allowed limit", clients: 0 }])));
  await page.goto(baseUrl + "/floor-plan");
  const problems = page.getByRole("alert").filter({ hasText: "AP-Two could not be read" });
  await problems.waitFor();
  assert.match(await problems.innerText(), /AP-Two could not be read: poll failed: device output exceeded/);
  assert.ok(!/AP-One/.test(await problems.innerText()), "a healthy AP is not listed");
  await resetRoutes(page);
  console.log("PASS: an AP whose Wi-Fi poll failed is shown in the Devices panel");
  assert.deepEqual(errors, [], "uncaught page errors");
  console.log("PASS: back button, deep link, no page errors");
} finally {
  await browser.close();
}
