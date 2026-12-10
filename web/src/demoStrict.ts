import schemas from "./demoBodySchemas.generated.json";

// The demo backend must reject unknown JSON fields like the real server. The allowed keys come
// from web/src/demoBodySchemas.generated.json, which is generated from the server's
// decodeJSONBody call sites by cmd/openmanage/demo_schema_gen_test.go. Do not hand-edit the
// schema; run `go test ./cmd/openmanage -run TestDemoSchema -update` instead.

type FieldSchema = {
  type?: "object" | "array";
  fields?: Record<string, FieldSchema>;
  items?: FieldSchema;
  open?: boolean;
};

type RouteSchema = {
  allowEmpty?: boolean;
  open?: boolean;
  fields?: Record<string, FieldSchema>;
};

const routes = schemas as Record<string, RouteSchema>;

function matchPattern(pattern: string, path: string): boolean {
  const pp = pattern.split("/");
  const sp = path.split("/");
  if (pp.length !== sp.length) return false;
  for (let i = 0; i < pp.length; i++) {
    if (pp[i].startsWith("{") && pp[i].endsWith("}")) continue;
    if (pp[i] !== sp[i]) return false;
  }
  return true;
}

function routeSchema(method: string, path: string): RouteSchema | null {
  const clean = path.split("?")[0].replace(/\/+$/, "") || "/";
  const exact = routes[`${method} ${clean}`];
  if (exact) return exact;
  for (const [key, schema] of Object.entries(routes)) {
    const space = key.indexOf(" ");
    if (space < 0 || key.slice(0, space) !== method) continue;
    if (matchPattern(key.slice(space + 1), clean)) return schema;
  }
  return null;
}

function checkValue(value: unknown, schema: FieldSchema, path: string): string | null {
  if (schema.open) return null;
  if (schema.type === "array") {
    if (!Array.isArray(value)) return `${path} must be an array`;
    const items = schema.items ?? { open: true };
    for (let i = 0; i < value.length; i++) {
      const err = checkValue(value[i], items, `${path}[${i}]`);
      if (err) return err;
    }
    return null;
  }
  if (schema.type === "object" || schema.fields) {
    if (value === null || typeof value !== "object" || Array.isArray(value)) {
      return `${path} must be an object`;
    }
    const fields = schema.fields ?? {};
    for (const [key, child] of Object.entries(value as Record<string, unknown>)) {
      if (!(key in fields)) return `unknown field "${key}" at ${path}`;
      const err = checkValue(child, fields[key], `${path}.${key}`);
      if (err) return err;
    }
    return null;
  }
  return null;
}

// checkBody returns null when the body matches the server's decoded struct, or the first
// problem in plain words. Routes without a schema pass through (demo-only or GET).
export function checkBody(method: string, path: string, body: unknown): string | null {
  const schema = routeSchema(method.toUpperCase(), path);
  if (!schema || schema.open) return null;
  if (body === undefined || body === null) {
    return schema.allowEmpty ? null : "empty body";
  }
  if (typeof body !== "object" || Array.isArray(body)) {
    return "body must be a JSON object";
  }
  return checkValue(body, { type: "object", fields: schema.fields }, "body");
}
