import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import type { ReactNode } from "react";
import { apiJSON } from "./api";
import { setPlainErrors } from "./plainError";

export type UIPrefs = {
  /** Open every Fine-tune section and show technical names and errors. */
  fine_tune_open: boolean;
  pins: string[];
  home_order: string[];
  home_hidden: string[];
  table_cols: Record<string, string[]>;
};

const emptyPrefs: UIPrefs = {
  fine_tune_open: false,
  pins: [],
  home_order: [],
  home_hidden: [],
  table_cols: {},
};

// The old simple_mode value in a stored copy is ignored: there is one interface now.
function normalize(prefs: Partial<UIPrefs> | null | undefined): UIPrefs {
  return {
    fine_tune_open: prefs?.fine_tune_open === true,
    pins: Array.isArray(prefs?.pins) ? prefs.pins : [],
    home_order: Array.isArray(prefs?.home_order) ? prefs.home_order : [],
    home_hidden: Array.isArray(prefs?.home_hidden) ? prefs.home_hidden : [],
    table_cols: prefs?.table_cols && typeof prefs.table_cols === "object" ? prefs.table_cols : {},
  };
}

function withUnique(list: string[], id: string, on: boolean): string[] {
  return on ? (list.includes(id) ? list : [...list, id]) : list.filter((x) => x !== id);
}

// The signed-in user's display preferences. Loaded once; every change writes the caller's own
// row through PUT /api/preferences/ui and rolls back if the save fails. The context carries the
// controller to the sidebar, Home and tables so they all read the same loaded copy.
export function useUIPrefs() {
  const [prefs, setPrefs] = useState<UIPrefs>(emptyPrefs);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => setPlainErrors(!prefs.fine_tune_open), [prefs.fine_tune_open]);

  useEffect(() => {
    let alive = true;
    void apiJSON<UIPrefs>("/api/preferences/ui", "GET", undefined, "Could not load preferences")
      .then((loaded) => {
        if (alive) setPrefs(normalize(loaded));
      })
      .catch(() => {
        /* defaults stay when preferences cannot be read */
      });
    return () => {
      alive = false;
    };
  }, []);

  const prefsRef = useRef(prefs);
  prefsRef.current = prefs;
  const seqRef = useRef(0);
  const pendingRef = useRef(0);

  const save = useCallback(async (patch: Partial<UIPrefs>) => {
    const seq = ++seqRef.current;
    pendingRef.current += 1;
    const previous = prefsRef.current;
    setBusy(true);
    setError("");
    setPrefs((cur) => ({ ...cur, ...patch }));
    try {
      const saved = await apiJSON<UIPrefs>(
        "/api/preferences/ui",
        "PUT",
        patch,
        "Could not save preferences",
      );
      if (seq === seqRef.current) {
        setPrefs(normalize(saved));
      }
    } catch (e) {
      if (seq === seqRef.current) {
        setPrefs(previous);
        setError(e instanceof Error ? e.message : "Could not save preferences");
      }
    } finally {
      pendingRef.current = Math.max(0, pendingRef.current - 1);
      if (pendingRef.current === 0) setBusy(false);
    }
  }, []);

  const setFineTuneOpen = useCallback(
    async (next: boolean) => {
      await save({ fine_tune_open: next });
    },
    [save],
  );

  const togglePin = useCallback(
    async (id: string) => {
      const cur = prefsRef.current.pins;
      await save({ pins: withUnique(cur, id, !cur.includes(id)) });
    },
    [save],
  );

  const toggleHomeHidden = useCallback(
    async (id: string) => {
      const cur = prefsRef.current.home_hidden;
      await save({
        home_hidden: withUnique(cur, id, !cur.includes(id)),
      });
    },
    [save],
  );

  const setHomeOrder = useCallback(
    async (order: string[]) => {
      await save({ home_order: order });
    },
    [save],
  );

  const setTableCols = useCallback(
    async (table: string, columns: string[]) => {
      await save({ table_cols: { ...prefsRef.current.table_cols, [table]: columns } });
    },
    [save],
  );

  const isPinned = useCallback((id: string) => prefs.pins.includes(id), [prefs.pins]);

  return useMemo(
    () => ({
      prefs,
      setFineTuneOpen,
      busy,
      error,
      togglePin,
      isPinned,
      toggleHomeHidden,
      setHomeOrder,
      setTableCols,
    }),
    [
      prefs,
      setFineTuneOpen,
      busy,
      error,
      togglePin,
      isPinned,
      toggleHomeHidden,
      setHomeOrder,
      setTableCols,
    ],
  );
}

export type UIPrefsController = ReturnType<typeof useUIPrefs>;

const UIPrefsContext = createContext<UIPrefsController | null>(null);

export function UIPrefsProvider({
  value,
  children,
}: {
  value: UIPrefsController;
  children: ReactNode;
}) {
  return <UIPrefsContext.Provider value={value}>{children}</UIPrefsContext.Provider>;
}

export function useUIPrefsContext(): UIPrefsController {
  const value = useContext(UIPrefsContext);
  if (!value) throw new Error("useUIPrefsContext must be used inside UIPrefsProvider");
  return value;
}

export function useOptionalUIPrefs(): UIPrefsController | null {
  return useContext(UIPrefsContext);
}

// True while a person has not asked for the technical view: pages then use plain names and the
// short, guided version of a flow. "Always open Fine-tune" (Appearance) turns it off. Safe
// outside the provider (tests, the sign-in screens): plain.
export function usePlain(): boolean {
  return useContext(UIPrefsContext)?.prefs.fine_tune_open !== true;
}
