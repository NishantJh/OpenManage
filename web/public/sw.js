// Safe service worker for the OpenManage static app shell.
// Strict policy:
// - Cache ONLY hashed /assets/* and static public shell files (icons, manifest, /offline.html).
// - NEVER cache /api/*, non-GET requests, cross-origin requests, Authorization requests,
//   Set-Cookie / Cache-Control: no-store|private / non-200 / opaque responses, or post-login HTML.
// - Navigations are always network-first (never cached) with a fallback to pre-cached /offline.html.

const CACHE_NAME = "openmanage-shell-v1";
const OFFLINE_URL = "/offline.html";

const PRECACHE_URLS = [
  OFFLINE_URL,
  "/manifest.webmanifest",
  "/icon-192.png",
  "/icon-512.png",
  "/apple-touch-icon.png",
  "/favicon.svg",
  "/favicon-32.png",
  "/favicon-16.png",
  "/favicon.ico",
];

const STATIC_PUBLIC_PATHS = new Set(PRECACHE_URLS);

function isApiPath(pathname) {
  return pathname === "/api" || pathname.startsWith("/api/");
}

function isStaticShellPath(pathname) {
  if (STATIC_PUBLIC_PATHS.has(pathname)) return true;
  if (pathname.startsWith("/assets/") && pathname.length > "/assets/".length) {
    return !pathname.endsWith(".html") && !pathname.endsWith(".htm");
  }
  return false;
}

function hasForbiddenCacheControl(cacheControl) {
  if (!cacheControl) return false;
  const directives = String(cacheControl)
    .toLowerCase()
    .split(",")
    .map((part) => part.trim().split("=")[0].trim());
  return directives.includes("no-store") || directives.includes("private");
}

function isCacheableStaticResponse(pathname, response) {
  if (!response || response.status !== 200 || response.redirected) return false;
  // Reject opaque, opaqueredirect, cors, and error responses.
  if (response.type && response.type !== "basic" && response.type !== "default") {
    return false;
  }
  if (response.headers && typeof response.headers.has === "function") {
    if (response.headers.has("set-cookie")) return false;
    if (hasForbiddenCacheControl(response.headers.get("cache-control"))) return false;
    const contentType = (response.headers.get("content-type") || "").toLowerCase();
    // Never cache SPA HTML fallback if a stale /assets/* path misses on the server.
    if (pathname !== OFFLINE_URL && contentType.includes("text/html")) {
      return false;
    }
  }
  return true;
}

function classifyFetch(request, selfOrigin) {
  if (!request || request.method !== "GET") return "bypass";
  let url;
  try {
    url = new URL(request.url, selfOrigin || undefined);
  } catch {
    return "bypass";
  }
  if (url.protocol !== "http:" && url.protocol !== "https:") return "bypass";
  if (!selfOrigin || url.origin !== selfOrigin) return "bypass";
  if (isApiPath(url.pathname) || url.pathname === "/sw.js") return "bypass";
  if (request.headers && typeof request.headers.has === "function") {
    if (request.headers.has("Authorization")) return "bypass";
  }
  if (request.cache === "no-store") return "bypass";
  if (request.mode === "navigate" || request.destination === "document") return "navigate";
  if (isStaticShellPath(url.pathname) && url.search === "") return "static";
  return "bypass";
}

async function networkFirstNavigation(request) {
  try {
    return await fetch(request);
  } catch {
    const cache = await caches.open(CACHE_NAME);
    const offlinePage = await cache.match(OFFLINE_URL);
    if (offlinePage) return offlinePage;
    return new Response("You are offline.", {
      status: 503,
      headers: { "Content-Type": "text/plain; charset=utf-8" },
    });
  }
}

async function cacheFirstStatic(pathname, request) {
  const cache = await caches.open(CACHE_NAME);
  const cached = await cache.match(request);
  if (cached) return cached;

  const response = await fetch(request);
  if (isCacheableStaticResponse(pathname, response)) {
    await cache.put(request, response.clone());
  }
  return response;
}

function handleFetch(request, selfOrigin) {
  const kind = classifyFetch(request, selfOrigin);
  if (kind === "bypass") return null;
  if (kind === "navigate") return networkFirstNavigation(request);
  const url = new URL(request.url, selfOrigin);
  return cacheFirstStatic(url.pathname, request);
}

async function installShell() {
  const cache = await caches.open(CACHE_NAME);
  const origin = self.location && self.location.origin ? self.location.origin : "";
  await Promise.all(
    PRECACHE_URLS.map(async (url) => {
      const response = await fetch(origin ? origin + url : url, { cache: "reload" });
      if (!isCacheableStaticResponse(url, response)) {
        if (url === OFFLINE_URL) {
          throw new Error("Failed to precache offline fallback");
        }
        return;
      }
      await cache.put(url, response);
    }),
  );
  if (typeof self.skipWaiting === "function") {
    await self.skipWaiting();
  }
}

async function activateShell() {
  const keys = await caches.keys();
  await Promise.all(keys.filter((key) => key !== CACHE_NAME).map((key) => caches.delete(key)));
  if (self.clients && typeof self.clients.claim === "function") {
    await self.clients.claim();
  }
}

if (typeof self !== "undefined" && typeof self.addEventListener === "function") {
  self.addEventListener("install", (event) => {
    event.waitUntil(installShell());
  });

  self.addEventListener("activate", (event) => {
    event.waitUntil(activateShell());
  });

  self.addEventListener("message", (event) => {
    if (
      event &&
      event.data &&
      event.data.type === "SKIP_WAITING" &&
      typeof self.skipWaiting === "function"
    ) {
      self.skipWaiting();
    }
  });

  self.addEventListener("fetch", (event) => {
    const origin = self.location ? self.location.origin : "";
    const responsePromise = handleFetch(event.request, origin);
    if (responsePromise) {
      event.respondWith(responsePromise);
    }
  });
}
