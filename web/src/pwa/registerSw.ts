export type ServiceWorkerLike = {
  register?: (
    scriptURL: string,
    options?: { updateViaCache?: "imports" | "all" | "none" },
  ) => Promise<{
    waiting?: { postMessage?: (msg: unknown) => void } | null;
    update?: () => Promise<unknown>;
  }>;
};

export type RegisterServiceWorkerOptions = {
  prod: boolean;
  demo: boolean;
  serviceWorker?: ServiceWorkerLike;
};

/** Register the static-shell service worker safely in production non-demo builds. */
export async function registerServiceWorker(opts: RegisterServiceWorkerOptions): Promise<boolean> {
  if (!opts.prod || opts.demo) return false;
  const sw = opts.serviceWorker;
  if (!sw || typeof sw.register !== "function") return false;
  try {
    const reg = await sw.register("/sw.js", { updateViaCache: "none" });
    if (reg?.waiting && typeof reg.waiting.postMessage === "function") {
      reg.waiting.postMessage({ type: "SKIP_WAITING" });
    }
    if (typeof reg?.update === "function") {
      void reg.update().catch(() => {});
    }
    return true;
  } catch {
    // Non-HTTPS LAN deployments or restricted contexts must never fail app startup.
    return false;
  }
}
