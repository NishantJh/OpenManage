import { describe, expect, it, vi } from "vitest";
import manifestRaw from "../../public/manifest.webmanifest?raw";
import offlineHtml from "../../public/offline.html?raw";
import swSource from "../../public/sw.js?raw";
import { registerServiceWorker } from "./registerSw";

type Listener = (event: unknown) => void;

type MockRequestInit = {
  url: string;
  method?: string;
  mode?: string;
  destination?: string;
  cache?: string;
  headers?: Record<string, string>;
};

function makeRequest(init: MockRequestInit) {
  return {
    url: init.url,
    method: init.method ?? "GET",
    mode: init.mode ?? "cors",
    destination: init.destination ?? "",
    cache: init.cache ?? "default",
    headers: new Headers(init.headers),
  };
}

function createWorkerHarness(options?: {
  origin?: string;
  initialCaches?: Record<string, Record<string, Response>>;
  fetchImpl?: (req: unknown) => Promise<Response>;
}) {
  const origin = options?.origin ?? "https://openmanage.home.arpa";
  const stores = new Map<string, Map<string, Response>>();
  for (const [bucket, entries] of Object.entries(options?.initialCaches ?? {})) {
    stores.set(bucket, new Map(Object.entries(entries)));
  }

  const keyFor = (req: unknown) => {
    if (typeof req === "string") return req;
    const rawUrl = (req as { url: string }).url;
    const u = new URL(rawUrl, origin);
    return u.origin === origin ? u.pathname + u.search : u.toString();
  };

  const cacheOpenCount = vi.fn();
  const cachePutCalls: string[] = [];

  const openBucket = async (name: string) => {
    cacheOpenCount(name);
    let map = stores.get(name);
    if (!map) {
      map = new Map();
      stores.set(name, map);
    }
    return {
      match: async (req: unknown) => map.get(keyFor(req)),
      put: async (req: unknown, res: Response) => {
        const k = keyFor(req);
        cachePutCalls.push(k);
        map.set(k, res);
      },
      addAll: async (urls: string[]) => {
        for (const u of urls) {
          const res = new Response(`cached:${u}`, {
            status: 200,
            headers: {
              "Content-Type": u.endsWith(".html") ? "text/html" : "application/octet-stream",
            },
          });
          cachePutCalls.push(u);
          map.set(u, res);
        }
      },
    };
  };

  const cachesMock = {
    open: openBucket,
    keys: async () => [...stores.keys()],
    delete: async (name: string) => stores.delete(name),
  };

  const fetchMock = vi.fn(
    options?.fetchImpl ??
      (async (req: unknown) => {
        const rawUrl = typeof req === "string" ? req : (req as { url: string }).url;
        const pathname = new URL(rawUrl, origin).pathname;
        return new Response(`cached:${pathname}`, {
          status: 200,
          headers: {
            "Content-Type": pathname.endsWith(".html") ? "text/html; charset=utf-8" : "text/plain",
          },
        });
      }),
  );
  const skipWaitingMock = vi.fn(async () => {});
  const claimMock = vi.fn(async () => {});
  const listeners = new Map<string, Listener[]>();

  const sandbox: Record<string, unknown> = {
    URL,
    Headers,
    Response,
    Request,
    Set,
    Promise,
    String,
    caches: cachesMock,
    fetch: fetchMock,
    location: { origin },
    skipWaiting: skipWaitingMock,
    clients: { claim: claimMock },
    addEventListener: (type: string, fn: Listener) => {
      const list = listeners.get(type) ?? [];
      list.push(fn);
      listeners.set(type, list);
    },
  };
  sandbox.self = sandbox;

  const initWorker = new Function("self", "caches", "fetch", swSource);
  initWorker(sandbox, cachesMock, fetchMock);

  async function dispatchFetch(req: unknown) {
    let responsePromise: Promise<Response> | undefined;
    const event = {
      request: req,
      respondWith: (p: Promise<Response>) => {
        responsePromise = p;
      },
    };
    for (const fn of listeners.get("fetch") ?? []) fn(event);
    if (!responsePromise) return { intercepted: false as const, response: undefined };
    return { intercepted: true as const, response: await responsePromise };
  }

  async function dispatchLifecycle(type: "install" | "activate") {
    const waits: Promise<unknown>[] = [];
    const event = { waitUntil: (p: Promise<unknown>) => waits.push(p) };
    for (const fn of listeners.get(type) ?? []) fn(event);
    await Promise.all(waits);
  }

  return {
    stores,
    cacheOpenCount,
    cachePutCalls,
    fetchMock,
    skipWaitingMock,
    claimMock,
    listeners,
    dispatchFetch,
    dispatchLifecycle,
  };
}

describe("public/sw.js fetch handler safety", () => {
  it("never intercepts or caches /api/* requests", async () => {
    const h = createWorkerHarness();
    for (const pathName of ["/api", "/api/devices", "/api/auth/me", "/api/network-state?v=1"]) {
      const res = await h.dispatchFetch(
        makeRequest({ url: `https://openmanage.home.arpa${pathName}` }),
      );
      expect(res.intercepted).toBe(false);
    }
    const apiNav = await h.dispatchFetch(
      makeRequest({ url: "https://openmanage.home.arpa/api/floor-plan/image", mode: "navigate" }),
    );
    expect(apiNav.intercepted).toBe(false);
    expect(h.cacheOpenCount).not.toHaveBeenCalled();
    expect(h.cachePutCalls).toEqual([]);
  });

  it("never intercepts or caches non-GET requests", async () => {
    const h = createWorkerHarness();
    for (const method of ["POST", "PUT", "PATCH", "DELETE", "HEAD"]) {
      const res = await h.dispatchFetch(
        makeRequest({ url: "https://openmanage.home.arpa/assets/app-123.js", method }),
      );
      expect(res.intercepted).toBe(false);
    }
    expect(h.cacheOpenCount).not.toHaveBeenCalled();
    expect(h.cachePutCalls).toEqual([]);
  });

  it("never intercepts or caches cross-origin requests", async () => {
    const h = createWorkerHarness();
    const crossAsset = await h.dispatchFetch(
      makeRequest({ url: "https://cdn.example/assets/app-123.js" }),
    );
    const crossNav = await h.dispatchFetch(
      makeRequest({ url: "https://other.example/", mode: "navigate" }),
    );
    expect(crossAsset.intercepted).toBe(false);
    expect(crossNav.intercepted).toBe(false);
    expect(h.cacheOpenCount).not.toHaveBeenCalled();
    expect(h.cachePutCalls).toEqual([]);
  });

  it("never intercepts or caches requests carrying an Authorization header or no-store cache mode", async () => {
    const h = createWorkerHarness({
      initialCaches: {
        "openmanage-shell-v1": {
          "/assets/app-123.js": new Response("stale", { status: 200 }),
        },
      },
    });
    const authRes = await h.dispatchFetch(
      makeRequest({
        url: "https://openmanage.home.arpa/assets/app-123.js",
        headers: { Authorization: "Bearer secret-token" },
      }),
    );
    const noStoreRes = await h.dispatchFetch(
      makeRequest({
        url: "https://openmanage.home.arpa/assets/app-123.js",
        cache: "no-store",
      }),
    );
    expect(authRes.intercepted).toBe(false);
    expect(noStoreRes.intercepted).toBe(false);
    expect(h.cacheOpenCount).not.toHaveBeenCalled();
  });

  it("never caches /sw.js or non-shell paths such as /index.html subresource fetches", async () => {
    const h = createWorkerHarness();
    expect(
      (await h.dispatchFetch(makeRequest({ url: "https://openmanage.home.arpa/sw.js" })))
        .intercepted,
    ).toBe(false);
    expect(
      (await h.dispatchFetch(makeRequest({ url: "https://openmanage.home.arpa/index.html" })))
        .intercepted,
    ).toBe(false);
    expect(
      (await h.dispatchFetch(makeRequest({ url: "https://openmanage.home.arpa/devices" })))
        .intercepted,
    ).toBe(false);
    expect(h.cachePutCalls).toEqual([]);
  });

  it("never stores responses with Set-Cookie, private/no-store Cache-Control, non-200, opaque, or HTML fallback", async () => {
    const badResponses = [
      new Response("js", {
        status: 200,
        headers: { "Content-Type": "text/javascript", "Set-Cookie": "om_session=secret" },
      }),
      new Response("js", {
        status: 200,
        headers: { "Content-Type": "text/javascript", "Cache-Control": "no-store" },
      }),
      new Response("js", {
        status: 200,
        headers: { "Content-Type": "text/javascript", "Cache-Control": "private, max-age=60" },
      }),
      new Response("err", { status: 500, headers: { "Content-Type": "text/plain" } }),
      new Response("not found", { status: 404, headers: { "Content-Type": "text/plain" } }),
      new Response("<!doctype html>", {
        status: 200,
        headers: { "Content-Type": "text/html; charset=utf-8" },
      }),
      {
        status: 0,
        type: "opaque",
        headers: new Headers(),
        clone() {
          return this;
        },
      } as unknown as Response,
      {
        status: 200,
        type: "basic",
        redirected: true,
        headers: new Headers({ "Content-Type": "text/javascript" }),
        clone() {
          return this;
        },
      } as unknown as Response,
    ];

    for (const [idx, bad] of badResponses.entries()) {
      const h = createWorkerHarness({ fetchImpl: async () => bad });
      const res = await h.dispatchFetch(
        makeRequest({ url: `https://openmanage.home.arpa/assets/bundle-${idx}.js` }),
      );
      expect(res.intercepted).toBe(true);
      expect(res.response).toBe(bad);
      expect(h.cachePutCalls).toEqual([]);
      expect(h.stores.get("openmanage-shell-v1")?.size ?? 0).toBe(0);
    }
  });

  it("serves navigations network-first, never caches HTML, and falls back to /offline.html when offline", async () => {
    let online = true;
    const h = createWorkerHarness({
      fetchImpl: async (req) => {
        if (!online) throw new TypeError("Failed to fetch");
        const rawUrl = typeof req === "string" ? req : (req as { url: string }).url;
        const pathname = new URL(rawUrl, "https://openmanage.home.arpa").pathname;
        if (pathname === "/offline.html") {
          return new Response("cached:/offline.html", {
            status: 200,
            headers: { "Content-Type": "text/html; charset=utf-8" },
          });
        }
        return new Response("<html>authenticated app</html>", {
          status: 200,
          headers: { "Content-Type": "text/html; charset=utf-8" },
        });
      },
    });
    await h.dispatchLifecycle("install");
    expect(h.stores.get("openmanage-shell-v1")?.has("/offline.html")).toBe(true);
    expect(h.stores.get("openmanage-shell-v1")?.has("/icon-192.png")).toBe(false);

    const liveNav = await h.dispatchFetch(
      makeRequest({
        url: "https://openmanage.home.arpa/devices/d1",
        mode: "navigate",
        destination: "document",
      }),
    );
    expect(liveNav.intercepted).toBe(true);
    expect(await liveNav.response?.text()).toBe("<html>authenticated app</html>");
    expect(h.stores.get("openmanage-shell-v1")?.has("/devices/d1")).toBe(false);

    online = false;
    const offlineNav = await h.dispatchFetch(
      makeRequest({
        url: "https://openmanage.home.arpa/devices/d1",
        mode: "navigate",
        destination: "document",
      }),
    );
    expect(offlineNav.intercepted).toBe(true);
    expect(await offlineNav.response?.text()).toBe("cached:/offline.html");
  });

  it("caches valid hashed /assets/* and static shell assets and serves hits from cache", async () => {
    const h = createWorkerHarness({
      fetchImpl: async (req) => {
        const u = new URL((req as { url: string }).url);
        return new Response(`asset:${u.pathname}`, {
          status: 200,
          headers: {
            "Content-Type": u.pathname.endsWith(".css") ? "text/css" : "application/javascript",
          },
        });
      },
    });

    const first = await h.dispatchFetch(
      makeRequest({ url: "https://openmanage.home.arpa/assets/index-ABC123.js" }),
    );
    expect(first.intercepted).toBe(true);
    expect(await first.response?.text()).toBe("asset:/assets/index-ABC123.js");
    expect(h.fetchMock).toHaveBeenCalledTimes(1);
    expect(h.cachePutCalls).toEqual(["/assets/index-ABC123.js"]);

    const second = await h.dispatchFetch(
      makeRequest({ url: "https://openmanage.home.arpa/assets/index-ABC123.js" }),
    );
    expect(second.intercepted).toBe(true);
    expect(await second.response?.text()).toBe("asset:/assets/index-ABC123.js");
    expect(h.fetchMock).toHaveBeenCalledTimes(1);
  });

  it("installs precache and skipWaiting, and activate removes stale cache buckets and claims clients", async () => {
    const h = createWorkerHarness({
      initialCaches: {
        "openmanage-shell-v0": { "/assets/old.js": new Response("old") },
        "legacy-cache": { "/": new Response("stale") },
      },
    });
    await h.dispatchLifecycle("install");
    expect(h.skipWaitingMock).toHaveBeenCalledTimes(1);
    expect(h.stores.get("openmanage-shell-v1")?.has("/offline.html")).toBe(true);
    expect(h.stores.get("openmanage-shell-v1")?.has("/icon-192.png")).toBe(true);
    expect(h.stores.get("openmanage-shell-v1")?.has("/manifest.webmanifest")).toBe(true);

    await h.dispatchLifecycle("activate");
    expect(h.claimMock).toHaveBeenCalledTimes(1);
    expect([...h.stores.keys()]).toEqual(["openmanage-shell-v1"]);
  });
});

describe("registerServiceWorker", () => {
  it("skips registration in dev, demo, and unsupported environments", async () => {
    const register = vi.fn(async () => ({}));
    expect(
      await registerServiceWorker({ prod: false, demo: false, serviceWorker: { register } }),
    ).toBe(false);
    expect(
      await registerServiceWorker({ prod: true, demo: true, serviceWorker: { register } }),
    ).toBe(false);
    expect(await registerServiceWorker({ prod: true, demo: false })).toBe(false);
    expect(register).not.toHaveBeenCalled();
  });

  it("registers /sw.js with updateViaCache none, nudges waiting worker, and swallows failures", async () => {
    const postMessage = vi.fn();
    const update = vi.fn(async () => {});
    const register = vi.fn(async () => ({ waiting: { postMessage }, update }));

    expect(
      await registerServiceWorker({ prod: true, demo: false, serviceWorker: { register } }),
    ).toBe(true);
    expect(register).toHaveBeenCalledWith("/sw.js", { updateViaCache: "none" });
    expect(postMessage).toHaveBeenCalledWith({ type: "SKIP_WAITING" });
    expect(update).toHaveBeenCalledTimes(1);

    const failing = vi.fn(async () => {
      throw new Error("SecurityError: insecure origin");
    });
    expect(
      await registerServiceWorker({
        prod: true,
        demo: false,
        serviceWorker: { register: failing },
      }),
    ).toBe(false);
  });
});

describe("public PWA shell assets", () => {
  it("provides a CSP-safe light/dark offline fallback page and installable manifest", () => {
    expect(offlineHtml).toContain("You are offline");
    expect(offlineHtml).toContain('name="color-scheme" content="light dark"');
    expect(offlineHtml.toLowerCase()).not.toContain("<script");
    expect(offlineHtml).not.toMatch(/\son[a-z]+\s*=/i);

    const manifest = JSON.parse(manifestRaw) as {
      id?: string;
      start_url?: string;
      display?: string;
      icons?: { src: string; sizes: string }[];
    };
    expect(manifest.id).toBe("/");
    expect(manifest.start_url).toBe("/");
    expect(manifest.display).toBe("standalone");
    expect(manifest.icons?.some((i) => i.src === "/icon-192.png" && i.sizes === "192x192")).toBe(
      true,
    );
    expect(manifest.icons?.some((i) => i.src === "/icon-512.png" && i.sizes === "512x512")).toBe(
      true,
    );
  });
});
