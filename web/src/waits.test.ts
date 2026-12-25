// Every wait shows a spinner (docs/dev/ui.md, "Waits"). This test reads all TSX files so a
// new wait cannot ship as bare text, or as a button that drops the promise of its work.
import { describe, expect, it } from "vitest";
import { parseAst } from "vite";

type Node = { type: string; start: number; [key: string]: any };

const sources = import.meta.glob<string>(
  ["./**/*.tsx", "!./**/*.test.tsx", "!./components/ui/kit.tsx"],
  {
    query: "?raw",
    import: "default",
    eager: true,
  },
);
// "Saving…", "Reading access points…": an -ing word first and an ellipsis last.
const waiting = /^\s*[A-Z][\w-]*ing\b[\s\S]*(…|\.\.\.)\s*$/;
// Text the reader does not see as a line of its own: names, hints and menu entries.
const exempt = /^(placeholder|aria-label|title|items)$/;

function walk(node: unknown, visit: (n: Node, up: Node[]) => void, up: Node[] = []) {
  if (Array.isArray(node)) return node.forEach((n) => walk(n, visit, up));
  const n = node as Node;
  if (!n || typeof n !== "object") return;
  if (typeof n.type === "string") {
    visit(n, up);
    up = [...up, n];
  }
  for (const value of Object.values(n))
    if (value && typeof value === "object") walk(value, visit, up);
}

const tag = (n: Node): string => n.openingElement?.name?.name ?? "";
const attr = (opening: Node, name: string): Node | undefined =>
  opening.attributes.find((a: Node) => a.name?.name === name);

export function findSilentWaits(file: string, source: string): string[] {
  const found: string[] = [];
  const at = (n: Node) => `${file}:${source.slice(0, n.start).split("\n").length}`;
  walk(parseAst(source, { lang: "tsx" }, file), (n, up) => {
    if (n.type === "JSXOpeningElement" && n.name.name === "Button") {
      const click = attr(n, "onClick")?.value?.expression;
      if (click?.body?.type === "UnaryExpression" && click.body.operator === "void")
        found.push(`${at(n)} Button onClick drops the promise: remove "void"`);
    }
    if (n.type === "Property" && n.key.name === "onSelect") {
      const body = n.value.body;
      if (body?.type === "UnaryExpression" && body.operator === "void")
        found.push(`${at(n)} menu onSelect drops the promise: remove "void"`);
    }
    const text =
      n.type === "JSXText" || (n.type === "Literal" && typeof n.value === "string")
        ? String(n.value)
        : n.type === "TemplateLiteral"
          ? n.quasis.map((q: Node) => q.value.cooked).join("x")
          : "";
    if (!waiting.test(text)) return;
    const elements = up.filter((p) => p.type === "JSXElement");
    if (!elements.length) return;
    if (up.some((p) => p.type === "JSXAttribute" && exempt.test(p.name.name))) return;
    // CheckButton spins by itself; its label is only words.
    if (elements.some((e) => tag(e) === "Loading" || tag(e) === "CheckButton")) return;
    if (elements.some((e) => tag(e) === "Button" && attr(e.openingElement, "busy"))) return;
    found.push(`${at(n)} "${text.trim()}": use <Loading> or <Button busy>`);
  });
  return found;
}

describe("waits", () => {
  it("shows a spinner for every wait in the app", () => {
    const files = Object.entries(sources);
    expect(files.length).toBeGreaterThan(100);
    expect(files.flatMap(([file, source]) => findSilentWaits(file, source))).toEqual([]);
  });

  it("catches bare wait text and dropped promises", () => {
    const bad = `const a = <div><p>Loading…</p><Button onClick={() => void x()}>Go</Button></div>;`;
    expect(findSilentWaits("bad.tsx", bad)).toHaveLength(2);
    const good = `const a = <div><Loading /><Button busy={b}>{b ? "Saving…" : "Save"}</Button></div>;`;
    expect(findSilentWaits("good.tsx", good)).toEqual([]);
  });
});
