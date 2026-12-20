// Layout rules the guard checks on every walked view (docs/ui-redesign.md 3.4). Kept in one
// module so scripts/ui-layout-guard.mjs and scripts/ui-layout-guard.test.mjs run the exact
// same code: the guard imports inspect() and evaluates it in the page; the test loads the
// same function into inline fixture pages and proves each rule fires on a broken fixture
// and stays quiet on a clean one.

// Map helpers (Node side): every route the guard walks must have an entry in
// scripts/ui-mockup-map.json — its sidebar name (the h1 rule) and its mockup under
// docs/mockups/ui-v3/, or null with a reason when none exists (rule 9: a new route must be
// added to the map).
export function mapProblems(routes, map) {
  const out = [];
  for (const path of routes) {
    const entry = map?.routes?.[path];
    if (!entry) {
      out.push(`route ${path} is missing from scripts/ui-mockup-map.json`);
      continue;
    }
    if (typeof entry.name !== "string" || !entry.name) out.push(`route ${path}: "name" is required`);
    if (entry.mockup === undefined) out.push(`route ${path}: "mockup" (path or null) is required`);
    if (entry.mockup === null && !entry.reason) out.push(`route ${path}: null mockup needs a "reason"`);
  }
  return out;
}

// Runs inside the page. `expectedTitle` is the route's sidebar name from the map; the guard
// passes it for the h1 rule, the fixtures pass their own or null to skip that rule.
// Returns findings as short strings. Rules: (a) overlap, (b) clipped text, (c) outside its
// card, (d) sideways scroll, (e) narrow one-word wrap, (f) side padding, then the mockup-plan
// rules (g)-(n): one primary per card, raw controls outside the kit, card nesting, headings
// outside cards, a sentence twice, one tab row, 44 px touch targets, the page h1.
export function inspect(expectedTitle) {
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
  // (g) at most one primary action per card or page header area (ui.md Hierarchy, audit P9).
  for (const host of document.querySelectorAll(".ui-card, .ui-page-head")) {
    if (!vis(host)) continue;
    const primaries = [...host.querySelectorAll(".ui-btn-primary")].filter(vis);
    if (primaries.length > 1) out.push(`two primaries: ${primaries.length} in ${label(host)}`);
  }
  // (h) raw controls outside the .ui- kit (visible DOM; the source gate counts source files).
  // Floating shell chrome (sticky top bar, fixed phone bar) is styled by the shell and is
  // exempt here exactly as it is from the text rules above.
  const floats = (el) => {
    for (let p = el; p && p !== document.body; p = p.parentElement) {
      const pos = getComputedStyle(p).position;
      if (pos === "fixed" || pos === "sticky") return true;
    }
    return false;
  };
  const kitClass = (el) => {
    if (typeof el.className !== "string") return false;
    return /(^|\s)ui-/.test(el.className);
  };
  for (const el of document.querySelectorAll("button, select, textarea, input[type=file]")) {
    if (!vis(el) || floats(el)) continue;
    let wrapped = kitClass(el);
    for (let p = el.parentElement; p && !wrapped; p = p.parentElement) wrapped = kitClass(p);
    if (!wrapped) out.push(`raw control: ${label(el)}`);
  }
  // (i) a card nested more than two levels deep (audit P9: max card > row).
  for (const card of document.querySelectorAll(".ui-card .ui-card .ui-card")) {
    if (vis(card)) out.push(`card nested 3 deep: ${label(card)}`);
  }
  // (j) heading outside a card on pages the plan puts inside (A15): h2 whose parent is the
  // page root element.
  for (const h of document.querySelectorAll("#main-content > h2, main > h2")) {
    if (vis(h)) out.push(`h2 outside a card: ${label(h)}`);
  }
  // (k) the same sentence twice in one view (audit P8; ignore tables and navigation).
  // Case-insensitive and whitespace-collapsed, but digits stay: two different addresses or
  // timestamps are not the same sentence.
  const sentence = new Map();
  for (const { el } of boxes) {
    if (el.closest("td, th, table, aside, nav")) continue;
    const t = (el.textContent || "").trim().replace(/\s+/g, " ").toLowerCase();
    if (t.length <= 25) continue;
    if (sentence.has(t)) out.push(`sentence twice: ${label(el)}`);
    else sentence.set(t, true);
  }
  // (l) two tab rows on one page (ui-redesign 1.3 rule 4: one tab row per page).
  const lists = [...document.querySelectorAll('[role="tablist"]')].filter(vis);
  for (let i = 0; i < lists.length; i++)
    for (let j = i + 1; j < lists.length; j++) {
      if (lists[i].contains(lists[j]) || lists[j].contains(lists[i])) continue;
      out.push(`two tab rows: ${label(lists[i])} and ${label(lists[j])}`);
    }
  // (r) a table wider than its box must scroll sideways, not be clipped: the nearest ancestor
  // that is narrower than the table needs overflow-x auto/scroll.
  for (const tb of document.querySelectorAll("table")) {
    if (!vis(tb)) continue;
    const tw = tb.getBoundingClientRect().width;
    for (let p = tb.parentElement; p && p !== document.body; p = p.parentElement) {
      if (p.getBoundingClientRect().width >= tw - 1) continue;
      const ox = getComputedStyle(p).overflowX;
      if (ox !== "auto" && ox !== "scroll") out.push(`table clipped, no sideways scroll: ${label(tb)} in ${label(p)}`);
      break;
    }
  }
  // (m) phone touch rule: interactive targets are at least 44x44 at phone widths. Inline text
  // links inside a sentence are the standard WCAG exception; an input inside its <label>
  // taps as the whole label, so the label is the target; skip links are keyboard-first
  // a11y chrome; floating shell bars are exempt like everywhere above.
  if (Math.round(window.innerWidth) <= 400) {
    const targets = document.querySelectorAll(
      "button, a, select, summary, input, [role='switch'], [role='radio'], [role='tab']",
    );
    for (const el of targets) {
      if (!vis(el) || floats(el)) continue;
      if (el.closest(".sr-only") || el.classList.contains("skip-link")) continue;
      if (el.tagName === "A" && getComputedStyle(el).display === "inline") continue;
      let t = el;
      if ((el.tagName === "INPUT" || el.tagName === "SELECT") && el.closest("label")) t = el.closest("label");
      const r = t.getBoundingClientRect();
      if (r.width < 44 || r.height < 44) out.push(`small target: ${label(el)}`);
    }
  }
  // (n) the page h1 names the sidebar item (the phone top bar shows the page name).
  // The message carries no page text: Home's greeting is time-of-day dependent, and the
  // ratchet baseline must stay stable across platforms and runs.
  if (expectedTitle !== null && expectedTitle !== undefined) {
    const h1 = document.querySelector("h1");
    if (!h1 || !vis(h1)) out.push(`no page title: expected "${expectedTitle}"`);
    else {
      const t = (h1.textContent || "").trim().replace(/\s+/g, " ");
      if (t !== expectedTitle) out.push("page title is not the sidebar name");
    }
  }
  // (o) controls in one visual row share a top and a height. Label, help or error text above
  // or below a control must never push a sibling control down or stretch it: two inputs or
  // selects that sit side by side (same row, no horizontal overlap) differ by at most 1 px.
  const ctls = [...document.querySelectorAll(".ui-input, .ui-select")].filter(
    (el) => vis(el) && !floats(el) && el.tagName !== "TEXTAREA",
  );
  for (let i = 0; i < ctls.length; i++)
    for (let j = i + 1; j < ctls.length; j++) {
      const a = ctls[i].getBoundingClientRect();
      const b = ctls[j].getBoundingClientRect();
      if (a.right > b.left + 1 && b.right > a.left + 1) continue; // stacked, not side by side
      const overlap = Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top);
      if (overlap < Math.min(a.height, b.height) * 0.1) continue; // different rows
      if (Math.abs(a.top - b.top) > 1 || Math.abs(a.height - b.height) > 1)
        out.push(`controls misaligned in a row: ${label(ctls[i])} and ${label(ctls[j])}`);
    }
  // (s) field rows: labels in one visual row share a top, and buttons or switches beside a
  // field line up with its control, not its label. Catches a field wrapped in an extra div
  // (which loses the row's label offset) and an action left on the label line.
  const rowSel = ".ui-controls-row, .snapshot-controls, .form-grid, .tools";
  const sideBySide = (a, b) => a.right <= b.left + 1 || b.right <= a.left + 1;
  const verticalOverlap = (a, b) => Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top);
  for (const row of document.querySelectorAll(rowSel)) {
    if (!vis(row)) continue;
    const fields = [...row.querySelectorAll(".ui-field")]
      .filter(vis)
      .map((field) => {
        const labelEl = field.querySelector(".ui-field-label");
        const ctl = field.querySelector(".ui-input, .ui-select, textarea, .ui-switch > button, .ui-btn");
        return {
          field,
          label: labelEl ? labelEl.getBoundingClientRect() : null,
          ctl: ctl ? ctl.getBoundingClientRect() : null,
        };
      })
      .filter((f) => f.ctl);
    for (let i = 0; i < fields.length; i++)
      for (let j = i + 1; j < fields.length; j++) {
        const a = fields[i],
          b = fields[j];
        if (!sideBySide(a.ctl, b.ctl)) continue;
        if (verticalOverlap(a.ctl, b.ctl) < Math.min(a.ctl.height, b.ctl.height) * 0.1) continue;
        if (a.label && b.label && Math.abs(a.label.top - b.label.top) > 2)
          out.push(`field labels misaligned in a row: ${label(a.field)} and ${label(b.field)}`);
      }
    const actions = [...row.querySelectorAll(".ui-btn, .ui-switch")].filter((el) => {
      if (!vis(el) || floats(el)) return false;
      if (el.closest(".ui-field")) return false;
      return el.closest(rowSel) === row;
    });
    for (const action of actions) {
      const act = action.matches(".ui-switch") ? action.querySelector("button") : action;
      if (!act || !vis(act)) continue;
      const ar = act.getBoundingClientRect();
      for (const f of fields) {
        if (!sideBySide(ar, f.ctl)) continue;
        if (verticalOverlap(ar, f.ctl) < Math.min(ar.height, f.ctl.height) * 0.1) continue;
        const ac = ar.top + ar.height / 2;
        const fc = f.ctl.top + f.ctl.height / 2;
        if (Math.abs(ac - fc) > 2)
          out.push(`action misaligned with field control: ${label(action)} and ${label(f.field)}`);
      }
    }
  }
  // (p) one page-stack gap: sibling blocks (cards, tables, stat-tile grids, callouts) and every
  // in-flow child of the page container stack with exactly --page-gap between them. A gap that
  // differs (0 = blocks touching, or a stray margin) is a finding. Side-by-side blocks are skipped.
  const pageGap = parseFloat(getComputedStyle(document.documentElement).getPropertyValue("--page-gap")) || 0;
  if (pageGap > 0) {
    const BLOCK = ".ui-card, .ui-table-wrap, .table-card, .ui-home-kpis, .ui-callout, table.ui-table";
    const inFlow = (el) => {
      const pos = getComputedStyle(el).position;
      return pos !== "fixed" && pos !== "absolute" && pos !== "sticky" && vis(el);
    };
    for (const g of document.querySelectorAll(".ui-home-kpis")) {
      if (!vis(g)) continue;
      const cs = getComputedStyle(g);
      if (Math.abs(parseFloat(cs.columnGap) - pageGap) > 1 || Math.abs(parseFloat(cs.rowGap) - pageGap) > 1)
        out.push(`stat tile gap ${cs.columnGap}/${cs.rowGap} (want ${pageGap}): ${label(g)}`);
    }
    const hosts = new Set([document.querySelector("#main-content")].filter(Boolean));
    for (const b of document.querySelectorAll(BLOCK)) if (b.parentElement && !b.parentElement.closest("table")) hosts.add(b.parentElement);
    for (const host of hosts) {
      if (getComputedStyle(host).display === "contents") continue; // children lay out in an ancestor grid
      const page = host.id === "main-content";
      const kids = [...host.children].filter((k) => inFlow(k) && !k.classList.contains("sr-only"))
        .sort((x, y) => x.getBoundingClientRect().top - y.getBoundingClientRect().top); // visual order (CSS order)
      for (let i = 1; i < kids.length; i++) {
        const a = kids[i - 1].getBoundingClientRect();
        const c = kids[i].getBoundingClientRect();
        if (!page && !(kids[i - 1].matches(BLOCK) && kids[i].matches(BLOCK))) continue;
        if (c.left >= a.right - 1 || a.left >= c.right - 1) continue; // side by side
        if (c.top < a.bottom - 1) continue; // overlapping layers
        const gap = Math.round((c.top - a.bottom) * 10) / 10;
        if (Math.abs(gap - pageGap) > 1)
          out.push(`stack gap ${gap}px (want ${pageGap}): ${label(kids[i - 1])} then ${label(kids[i])} in ${host.tagName.toLowerCase()}.${String(host.className).split(" ")[0]}`);
      }
    }
  }
  // (q) dialog action rows keep a gap under the field above. A button inside a dialog that sits
  // less than 12 px below an input, select, textarea or password box it overlaps horizontally
  // (flush or overlapping) is a finding: the Confirm-under-password regression.
  for (const dlg of document.querySelectorAll("[role='dialog'], .ui-modal")) {
    if (!vis(dlg)) continue;
    const fields = [...dlg.querySelectorAll(".ui-input, .ui-select, textarea, .ui-pw-wrap")].filter(vis);
    for (const btn of dlg.querySelectorAll("button, .ui-btn")) {
      if (!vis(btn) || btn.closest(".ui-pw-wrap") || btn.closest(".ui-modal-head")) continue;
      const b = btn.getBoundingClientRect();
      for (const f of fields) {
        const r = f.getBoundingClientRect();
        if (b.left >= r.right || r.left >= b.right) continue; // not stacked
        if (b.bottom <= r.top) continue; // button above the field
        if (b.top - r.bottom < 12 && b.top >= r.top)
          out.push(`dialog button too close to field (${Math.round(b.top - r.bottom)}px): ${label(btn)} under ${label(f)}`);
      }
    }
  }
  return [...new Set(out)];
}

// consoleFinding turns a page or console error into a layout finding. The demo's strict body
// check logs "[demo-strict] ..." as a console error, so a UI request with an unknown field
// fails the guard like any other console error.
export function consoleFinding(text) {
  return `console error: ${String(text).slice(0, 80)}`;
}
