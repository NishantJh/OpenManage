import { useEffect } from "react";

// Deep links name an exact spot with ?focus=<id>. Any element can be a target by carrying
// data-focus="<id>" (use focusAttr). The page then scrolls there and flashes it once.
export const FOCUS_PARAM = "focus";
const FLASH_MS = 2600;
const WAIT_MS = 6000;

export function focusAttr(id: string | undefined) {
  return id ? { "data-focus": id } : {};
}

export function focusIdFromURL(search = window.location.search): string {
  return new URLSearchParams(search).get(FOCUS_PARAM) ?? "";
}

function findTarget(id: string): HTMLElement | null {
  for (const el of document.querySelectorAll<HTMLElement>("[data-focus]"))
    if (el.dataset.focus === id) return el;
  return null;
}

// Mounted once in the page shell. Waits (the page may still be loading its data) for the
// target to appear, then scrolls to it. The param is dropped afterwards so a reload or a
// tab change does not jump again.
export function useFocusTarget() {
  useEffect(() => {
    let timer = 0;
    let flash = 0;
    const run = () => {
      window.clearInterval(timer);
      const id = focusIdFromURL();
      if (!id) return;
      const started = Date.now();
      const attempt = () => {
        const el = findTarget(id);
        if (el) {
          window.clearInterval(timer);
          el.scrollIntoView?.({ behavior: "smooth", block: "center" });
          el.classList.add("focus-flash");
          window.clearTimeout(flash);
          flash = window.setTimeout(() => el.classList.remove("focus-flash"), FLASH_MS);
          const u = new URL(window.location.href);
          u.searchParams.delete(FOCUS_PARAM);
          window.history.replaceState(null, "", u);
        } else if (Date.now() - started > WAIT_MS) {
          window.clearInterval(timer);
        }
      };
      timer = window.setInterval(attempt, 200);
      attempt();
    };
    run();
    window.addEventListener("popstate", run);
    return () => {
      window.clearInterval(timer);
      window.clearTimeout(flash);
      window.removeEventListener("popstate", run);
    };
  }, []);
}
