// Layout guard (UXG): opens the demo build on every main page at three widths, light and dark,
// Simple and Expert, normal and stress data, and fails on broken layout.
// Usage: node scripts/ui-layout-guard.mjs <base-url | --serve dist-dir> [out-dir] [--quick] [--shots]
// `--serve <dir>` serves a built `dist` itself on a free port (single-page fallback), so CI needs no
// background server and parallel jobs on one host cannot collide on a port.
// Screenshots are written for pages with findings; --shots writes every page.
// Base URL serves a `VITE_DEMO=1` build (`npm run build` in web/, then `npx vite preview`).
// Needs the `playwright` package and a Chromium (OPENMANAGE_UI_CHROMIUM may point at one).
// The rules live in scripts/ui-layout-rules.mjs (shared with ui-layout-guard.test.mjs); every
// route must have an entry in scripts/ui-mockup-map.json (name + mockup, or null with reason).
// Known findings live in scripts/ui-layout-baseline.txt (ratchet: new findings fail; fixed ones
// should be dropped with `--update-baseline`, which only ever shrinks it in a PR).
import { createRequire } from "node:module";
import { mkdirSync, readFileSync, writeFileSync, existsSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { consoleFinding, inspect, mapProblems } from "./ui-layout-rules.mjs";

const args = process.argv.slice(2);
const serveAt = args.indexOf("--serve");
const serveDir = serveAt >= 0 ? args.splice(serveAt, 2)[1] : "";
const flags = args.filter((a) => a.startsWith("--"));
let [baseUrl, outDir = "layout-guard-out"] = args.filter((a) => !a.startsWith("--"));
if (serveDir) {
  // With --serve the first positional is the out dir.
  outDir = baseUrl ?? "layout-guard-out";
  const { createServer } = await import("node:http");
  const { extname, join, normalize } = await import("node:path");
  const types = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".woff2": "font/woff2", ".woff": "font/woff", ".svg": "image/svg+xml", ".png": "image/png", ".json": "application/json" };
  const root = resolve(serveDir);
  const server = createServer((req, res) => {
    const path = normalize(decodeURIComponent((req.url ?? "/").split("?")[0])).replace(/^(\.\.[/\\])+/, "");
    let file = join(root, path);
    if (!file.startsWith(root) || !existsSync(file) || !extname(file)) file = join(root, "index.html");
    res.setHeader("Content-Type", types[extname(file)] ?? "application/octet-stream");
    res.end(readFileSync(file));
  });
  await new Promise((ok) => server.listen(0, "127.0.0.1", ok));
  baseUrl = `http://127.0.0.1:${server.address().port}`;
  process.on("exit", () => server.close());
}
if (!baseUrl) {
  console.error("usage: ui-layout-guard.mjs <base-url | --serve dist-dir> [out-dir] [--quick] [--shots] [--update-baseline]");
  process.exit(2);
}
const quick = flags.includes("--quick");
const update = flags.includes("--update-baseline");
const { chromium } = createRequire(process.cwd() + "/")("playwright");
const baselinePath = resolve(dirname(fileURLToPath(import.meta.url)), "ui-layout-baseline.txt");

const pages = [
  ["home", "/"],
  ["devices", "/devices"],
  ["device", "/devices/d2"],
  ["wifi", "/wifi"],
  ["map", "/floor-plan"],
  ["updates", "/firmware"],
  ["addresses", "/addresses"],
  ["settings", "/preferences"],
];
// P18 / 5.3: every other route and in-page tab, and `?empty` on the key pages. To keep CI time
// flat these run at 390 + 1440, light only, both modes; routes and tabs with stress data only.
// The Status and Tools device tabs are not walked: their only 390 px findings are the shared
// device header's known small targets, and re-keying those per route would add baseline lines.
// `ui-click-audit.mjs` and `ui-nav-test.mjs` cover both tabs and their content.
const extraPages = [
  ["usage", "/usage"],
  ["guest", "/guest-wifi"],
  ["internet", "/internet"],
  ["internet-dual-wan", "/internet?tab=dual-wan"],
  ["internet-sqm", "/internet?tab=sqm"],
  ["internet-ddns", "/internet?tab=ddns"],
  ["internet-ipv6", "/internet?tab=ipv6"],
  ["local-network", "/local-network"],
  ["local-network-dhcp", "/local-network?tab=dhcp"],
  ["local-network-segments", "/local-network?tab=segments"],
  ["security", "/security"],
  ["security-firewall", "/security?tab=firewall"],
  ["security-upnp", "/security?tab=upnp"],
  ["security-vpn", "/security?tab=vpn"],
  ["security-blocked", "/security?tab=blocked"],
  ["health", "/health"],
  ["health-activity", "/health?tab=activity"],
  ["health-diagnostics", "/health?tab=diagnostics"],
  ["map-picture", "/floor-plan?tab=picture"],
  ["activity", "/activity"],
  ["checks", "/checks"],
  ["backups", "/backups"],
  ["devicepicker", "/settings"],
  ["connections", "/network"],
  ["vlanplan", "/network/plan"],
  ["pathtest", "/network/path-test"],
  ["rollouts", "/firmware/rollouts"],
  ["software", "/firmware/software"],
  ["packages", "/firmware/packages"],
  ["people", "/people"],
  ["router", "/devices/d1"],
  ["wifi-clients", "/wifi?tab=clients"],
  ["wifi-roaming", "/wifi?tab=roaming"],
  ["wifi-channels", "/wifi?tab=channels"],
  ["addr-addresses", "/addresses?tab=addresses"],
  ["addr-reservations", "/addresses?tab=reservations"],
  ["addr-plan", "/addresses?tab=plan"],
  ["addr-auto", "/addresses?tab=auto"],
  ["device-settings", "/settings/d2"],
  ["port-forwarding", "/port-forwarding"],
  ["internet-backup", "/internet-backup"],
  ["device-settings-routes", "/settings/d2?page=routes"],
  ["device-settings-firewall", "/settings/d2?page=firewall"],
  ["device-settings-access", "/settings/d2?page=access"],
  ["device-backups", "/devices/d2/backups"],
  ["device-firmware", "/devices/d2/updates"],
  ["settings-schedules", "/preferences?tab=schedules"],
  ["settings-notifications", "/preferences?tab=notifications"],
  ["settings-integrations", "/preferences?tab=integrations"],
];
const emptyPages = ["home", "devices", "wifi", "addresses", "usage", "map"].map((n) => {
  const hit = [...pages, ...extraPages].find(([k]) => k === n);
  return hit ?? ["map", "/floor-plan"];
});
// [name, path, data, widths, themes]
const jobs = [];
for (const [n, p] of pages) for (const d of ["normal", "stress"]) jobs.push([n, p, d, "full"]);
for (const [n, p] of extraPages) jobs.push([n, p, "stress", "lite"]);
for (const [n, p] of emptyPages) jobs.push([n, p, "empty", "lite"]);
const widths = quick ? [390, 1440] : [390, 1000, 1440];
const themes = quick ? ["light"] : ["light", "dark"];
const modes = ["simple", "expert"];

// Rule 9: every walked route must have a mockup-map entry (name + mockup, or null with
// reason). A new route without an entry fails here, so it is always decided where it maps.
const mockupMap = JSON.parse(
  readFileSync(resolve(dirname(fileURLToPath(import.meta.url)), "ui-mockup-map.json"), "utf8"),
);
const mapIssues = mapProblems([...pages, ...extraPages].map(([, p]) => p), mockupMap);
if (mapIssues.length) {
  console.error(`mockup map is missing entries:\n  ${mapIssues.join("\n  ")}`);
  process.exit(1);
}

const browser = await chromium.launch({ executablePath: process.env.OPENMANAGE_UI_CHROMIUM || undefined });
mkdirSync(outDir, { recursive: true });
const found = new Set();
let shots = 0;
// Page loads are independent, so run a few at once. The guard walks ~340 pages; sequential
// loads take 20-35 minutes on a loaded shared runner. Keep the pool small so it does not
// starve the runner.
const concurrency = Number(process.env.OPENMANAGE_LAYOUT_CONCURRENCY || 4);
async function runPool(items, worker) {
  let next = 0;
  const runners = Array.from({ length: Math.min(concurrency, items.length) }, async () => {
    while (next < items.length) {
      const item = items[next++];
      await worker(item);
    }
  });
  await Promise.all(runners);
}
try {
  for (const theme of ["light", "dark"])
    for (const width of [390, 1000, 1440]) {
      const fullRun = themes.includes(theme) && widths.includes(width);
      const liteRun = theme === "light" && (width === 390 || width === 1440);
      if (!fullRun && !liteRun) continue;
      const ctx = await browser.newContext({ viewport: { width, height: 900 } });
      await ctx.addInitScript((t) => localStorage.setItem("om_theme", t), theme);
      const tasks = [];
      for (const mode of modes)
        for (const [name, path, data, scope] of jobs) {
          if (scope === "full" ? !fullRun : !liteRun) continue;
          tasks.push({ name, path, data, mode });
        }
      await runPool(tasks, async ({ name, path, data, mode }) => {
        const id = `${name}-${mode}-${data}-${theme}-${width}`;
        const page = await ctx.newPage();
        const errs = [];
        page.on("pageerror", (e) => errs.push(e.message));
        page.on("console", (m) => m.type() === "error" && errs.push(m.text()));
        const q = [data === "normal" ? "" : data, mode === "expert" ? "expert" : ""].filter(Boolean);
        await page.goto(baseUrl + path + (q.length ? (path.includes("?") ? "&" : "?") + q.join("&") : ""));
        // The session check renders a transient "OpenManage" h1. Wait for the app shell so a
        // loaded runner does not read that h1 as the page title.
        await page.locator(".shell").first().waitFor({ timeout: 30000 }).catch(() => {});
        await page.locator("h1").first().waitFor({ timeout: 15000 }).catch(() => {});
        // Four pages share the runner's CPU, so wait for the layout to stop changing instead
        // of a fixed delay. Fonts first, then the body height stable for three checks.
        await page.evaluate(async () => {
          await document.fonts.ready;
          let last = -1;
          let stable = 0;
          for (let i = 0; i < 30; i++) {
            const h = document.body.scrollHeight;
            if (h === last) stable++;
            else {
              stable = 0;
              last = h;
            }
            if (stable >= 3) break;
            await new Promise((r) => setTimeout(r, 100));
          }
        });
        // Open every <details> so content hidden in a collapsed section is checked too.
        await page.evaluate(() => document.querySelectorAll("details").forEach((d) => (d.open = true)));
        const findings = await page.evaluate(inspect, mockupMap.routes[path]?.name ?? null);
        for (const e of errs) findings.push(consoleFinding(e));
        for (const f of findings) found.add(`${name} ${mode} ${data} ${theme} ${width}: ${f}`);
        if (findings.length || flags.includes("--shots")) {
          await page.screenshot({ path: `${outDir}/${id}.png`, fullPage: true });
          shots++;
        }
        await page.close();
      });
      await ctx.close();
    }
} finally {
  await browser.close();
}

// Findings are compared without the viewport details so a baseline stays stable: key = page,
// mode, data, theme, width and finding text.
const known = new Set(
  existsSync(baselinePath)
    ? readFileSync(baselinePath, "utf8").split("\n").filter((l) => l && !l.startsWith("#"))
    : [],
);
if (update) {
  writeFileSync(
    baselinePath,
    "# Known layout findings (ratchet). Remove a line when its cause is fixed; never add by hand.\n" +
      [...found].sort().join("\n") + "\n",
  );
  console.log(`baseline updated: ${found.size} findings`);
  process.exit(0);
}
const fresh = [...found].filter((f) => !known.has(f)).sort();
const fixed = [...known].filter((f) => !found.has(f)).sort();
console.log(`${shots} screenshots in ${outDir}; ${found.size} findings, ${known.size} in baseline`);
if (fixed.length && !quick) {
  console.log(`\n${fixed.length} baseline findings no longer happen; run --update-baseline to drop them.`);
}
if (fresh.length) {
  console.error(`\n${fresh.length} NEW layout findings:`);
  for (const f of fresh) console.error("  " + f);
  process.exit(1);
}
console.log("layout guard: OK");
process.exit(0);