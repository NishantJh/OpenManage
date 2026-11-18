// Layout guard (UXG): opens the demo build on every main page at three widths, light and dark,
// Simple and Expert, normal and stress data, and fails on broken layout.
// Usage: node scripts/ui-layout-guard.mjs <base-url | --serve dist-dir> [out-dir] [--quick] [--shots]
// `--serve <dir>` serves a built `dist` itself on a free port (single-page fallback), so CI needs no
// background server and parallel jobs on one host cannot collide on a port.
// Screenshots are written for pages with findings; --shots writes every page.
// Base URL serves a `VITE_DEMO=1` build (`npm run build` in web/, then `npx vite preview`).
// Needs the `playwright` package and a Chromium (OPENMANAGE_UI_CHROMIUM may point at one).
// Known findings live in scripts/ui-layout-baseline.txt (ratchet: new findings fail; fixed ones
// should be dropped with `--update-baseline`, which only ever shrinks it in a PR).
import { createRequire } from "node:module";
import { mkdirSync, readFileSync, writeFileSync, existsSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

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
const extraPages = [
  ["usage", "/usage"],
  ["guest", "/guest-wifi"],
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
  ["device-settings", "/devices/d2/settings"],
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

// Runs inside the page. Returns findings as short strings.
function inspect() {
  const out = [];
  const vis = (el) => {
    const r = el.getBoundingClientRect();
    if (r.width < 1 || r.height < 1) return false;
    // checkVisibility also covers closed <details> content (content-visibility: hidden).
    if (!el.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true, contentVisibilityAuto: true }))
      return false;
    return true;
  };
  const label = (el) => {
    const t = (el.textContent || "").trim().replace(/\s+/g, " ").replace(/\d+/g, "#").slice(0, 28);
    const c = typeof el.className === "string" ? el.className : (el.className?.baseVal ?? "");
    return `${el.tagName.toLowerCase()}${c ? "." + c.trim().split(/\s+/)[0] : ""}"${t}"`;
  };
  // Leaf text boxes: elements that own non-empty text nodes (HTML and SVG).
  const boxes = [];
  const all = document.querySelectorAll("body *");
  for (const el of all) {
    if (["SCRIPT", "STYLE", "SVG", "PATH"].includes(el.tagName.toUpperCase())) continue;
    let own = "";
    for (const n of el.childNodes) if (n.nodeType === 3) own += n.textContent;
    if (!own.trim() || !vis(el) || el.classList.contains("sr-only")) continue;
    // Fixed and sticky bars (phone bottom bar, top bar) float over content on purpose.
    let floats = false;
    for (let p = el; p && p !== document.body; p = p.parentElement) {
      const pos = getComputedStyle(p).position;
      if (pos === "fixed" || pos === "sticky") floats = true;
    }
    if (floats) continue;
    const range = document.createRange();
    range.selectNodeContents(el);
    // Text an ellipsis, overflow clip or scroller hides is not drawn: keep only the visible part,
    // clipped by the element itself and by every ancestor that clips (overflow not visible).
    const clips = [];
    for (let q = el; q && q !== document.body; q = q.parentElement) {
      const c = getComputedStyle(q);
      if (c.overflowX !== "visible" || c.overflowY !== "visible") clips.push(q.getBoundingClientRect());
    }
    const rects = [];
    for (const r of range.getClientRects()) {
      let l = r.left, rt = r.right, t = r.top, bt = r.bottom;
      for (const c of clips) {
        l = Math.max(l, c.left);
        rt = Math.min(rt, c.right);
        t = Math.max(t, c.top);
        bt = Math.min(bt, c.bottom);
      }
      if (rt - l > 1 && bt - t > 1) rects.push({ left: l, right: rt, top: t, bottom: bt, width: rt - l, height: bt - t });
    }
    if (!rects.length) continue;
    const r = el.getBoundingClientRect();
    // Skip text a scroller or overflow clip hides (it is not drawn there).
    boxes.push({ el, rects, r });
  }
  // (a) two text boxes intersecting
  const inter = (a, b) => {
    const w = Math.min(a.right, b.right) - Math.max(a.left, b.left);
    const h = Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top);
    return w > 2 && h > 2 ? w * h : 0;
  };
  for (let i = 0; i < boxes.length; i++)
    for (let j = i + 1; j < boxes.length; j++) {
      const A = boxes[i], B = boxes[j];
      if (A.el.contains(B.el) || B.el.contains(A.el)) continue;
      let hit = 0;
      for (const ra of A.rects) for (const rb of B.rects) hit = Math.max(hit, inter(ra, rb));
      if (hit > 6) out.push(`overlap: ${label(A.el)} x ${label(B.el)}`);
    }
  // (b) clipped text: overflow hidden, content wider than box, no ellipsis
  for (const { el } of boxes) {
    const cs = getComputedStyle(el);
    if (cs.overflowX === "visible") continue;
    if (el.scrollWidth > el.clientWidth + 1 && cs.textOverflow !== "ellipsis" && cs.overflowX === "hidden")
      out.push(`clipped: ${label(el)}`);
    else if (cs.textOverflow === "ellipsis" && el.scrollWidth > el.clientWidth + 1 && !el.title && !el.getAttribute("aria-label"))
      out.push(`ellipsis without title: ${label(el)}`);
  }
  // (c) element outside its card box
  for (const card of document.querySelectorAll('[class*="card"], [class*="panel"]')) {
    if (!vis(card)) continue;
    const cs = getComputedStyle(card);
    if (cs.overflowX !== "visible") continue;
    const cr = card.getBoundingClientRect();
    for (const { el, r } of boxes) {
      if (!card.contains(el) || el === card) continue;
      if (r.right > cr.right + 2 || r.left < cr.left - 2) {
        // a scroller between card and element may legitimately hold it
        let scrolled = false;
        for (let p = el.parentElement; p && p !== card; p = p.parentElement)
          if (getComputedStyle(p).overflowX !== "visible") scrolled = true;
        if (!scrolled) out.push(`outside card: ${label(el)} in ${label(card)}`);
      }
    }
  }
  // (d) sideways page scroll
  const se = document.scrollingElement;
  if (se && se.scrollWidth > window.innerWidth + 1) out.push("sideways scroll");
  // (e) narrow text block with more than 3 lines
  for (const { el, r } of boxes) {
    const cs = getComputedStyle(el);
    const lh = parseFloat(cs.lineHeight) || parseFloat(cs.fontSize) * 1.3;
    if (r.width < 120 && r.height / lh > 3.5 && el.textContent.trim().split(/\s+/).length > 3)
      out.push(`narrow wrap: ${label(el)}`);
  }
  // (f) side padding: text and nested boxes keep MIN_SIDE px of space to the left and right edge of
  // the nearest bordered or filled box around them (design rule: every bubble/box has empty space
  // on its sides). Small controls (pills, buttons, inputs) are not containers.
  const MIN_SIDE = 12;
  const bodyBg = getComputedStyle(document.body).backgroundColor;
  const surfaceCache = new Map();
  const isSurface = (el) => {
    if (surfaceCache.has(el)) return surfaceCache.get(el);
    let yes = false;
    if (el !== document.body && !["BUTTON", "INPUT", "SELECT", "TEXTAREA", "A", "SPAN", "LABEL", "TR", "TD", "TH", "LI", "TABLE", "THEAD", "TBODY"].includes(el.tagName)) {
      const cs = getComputedStyle(el);
      const r = el.getBoundingClientRect();
      if (r.width >= 160 && r.height >= 40 && cs.display !== "inline" && cs.position !== "fixed") {
        const bw = parseFloat(cs.borderLeftWidth) + parseFloat(cs.borderRightWidth);
        const bc = cs.borderLeftColor;
        const bordered = bw > 0 && !/rgba\(\d+, \d+, \d+, 0\)|transparent/.test(bc);
        const m = cs.backgroundColor.match(/rgba?\(([^)]+)\)/);
        const a = m ? (m[1].split(",")[3] ?? "1") : "0";
        const filled = m && parseFloat(a) > 0.05 && cs.backgroundColor !== bodyBg;
        yes = bordered || !!filled;
      }
    }
    surfaceCache.set(el, yes);
    return yes;
  };
  const surfaceOf = (el) => {
    for (let p = el.parentElement; p && p !== document.body; p = p.parentElement) if (isSurface(p)) return p;
    return null;
  };
  const sideGap = (child, host) => {
    const hr = host.getBoundingClientRect();
    const hs = getComputedStyle(host);
    const inL = hr.left + parseFloat(hs.borderLeftWidth);
    const inR = hr.right - parseFloat(hs.borderRightWidth);
    return { l: child.left - inL, r: inR - child.right };
  };
  for (const { el, rects } of boxes) {
    // Full-bleed tables and SVG drawings run to the card edge on purpose; their cells scroll or wrap.
    if (el.closest("table, svg")) continue;
    const host = surfaceOf(el);
    if (!host) continue;
    const hs = getComputedStyle(host);
    if (hs.overflowX === "auto" || hs.overflowX === "scroll") continue;
    const left = Math.min(...rects.map((x) => x.left));
    const right = Math.max(...rects.map((x) => x.right));
    const g = sideGap({ left, right }, host);
    if (g.l < MIN_SIDE - 0.5 || g.r < MIN_SIDE - 0.5)
      out.push(`side padding: ${label(el)} in ${label(host)} (${Math.round(Math.min(g.l, g.r))}px)`);
  }
  for (const el of document.querySelectorAll("body *")) {
    if (!isSurface(el) || !vis(el)) continue;
    const host = surfaceOf(el);
    if (!host) continue;
    const hs = getComputedStyle(host);
    if (hs.overflowX === "auto" || hs.overflowX === "scroll") continue;
    const g = sideGap(el.getBoundingClientRect(), host);
    // Boxes may sit flush (full-bleed table, layout column); they must never poke out of the host.
    if (g.l < -1 || g.r < -1)
      out.push(`side padding: box ${label(el)} in ${label(host)} (${Math.round(Math.min(g.l, g.r))}px)`);
  }
  return [...new Set(out)];
}

const browser = await chromium.launch({ executablePath: process.env.OPENMANAGE_UI_CHROMIUM || undefined });
mkdirSync(outDir, { recursive: true });
const found = new Set();
let shots = 0;
try {
  for (const theme of ["light", "dark"])
    for (const width of [390, 1000, 1440]) {
      const fullRun = themes.includes(theme) && widths.includes(width);
      const liteRun = theme === "light" && (width === 390 || width === 1440);
      if (!fullRun && !liteRun) continue;
      const ctx = await browser.newContext({ viewport: { width, height: 900 } });
      await ctx.addInitScript((t) => localStorage.setItem("om_theme", t), theme);
      for (const mode of modes)
        for (const [name, path, data, scope] of jobs) {
          if (scope === "full" ? !fullRun : !liteRun) continue;
          const id = `${name}-${mode}-${data}-${theme}-${width}`;
          const page = await ctx.newPage();
          const errs = [];
          page.on("pageerror", (e) => errs.push(e.message));
          page.on("console", (m) => m.type() === "error" && errs.push(m.text()));
          const q = [data === "normal" ? "" : data, mode === "expert" ? "expert" : ""].filter(Boolean);
          await page.goto(baseUrl + path + (q.length ? (path.includes("?") ? "&" : "?") + q.join("&") : ""));
          await page.locator("h1").first().waitFor({ timeout: 15000 }).catch(() => {});
          await page.waitForTimeout(400);
          // Open every <details> so content hidden in a collapsed section is checked too.
          await page.evaluate(() => document.querySelectorAll("details").forEach((d) => (d.open = true)));
          const findings = await page.evaluate(inspect);
          for (const e of errs) findings.push(`console error: ${e.slice(0, 80)}`);
          for (const f of findings) found.add(`${name} ${mode} ${data} ${theme} ${width}: ${f}`);
          if (findings.length || flags.includes("--shots")) {
            await page.screenshot({ path: `${outDir}/${id}.png`, fullPage: true });
            shots++;
          }
          await page.close();
        }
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
