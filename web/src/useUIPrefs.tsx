import { createContext, useCallback, useContext, useEffect, useState } from "react";
import type { ReactNode } from "react";
import { apiJSON } from "./api";
import { setPlainErrors } from "./plainError";

export type UIPrefs = {
  simple_mode: boolean;
  pins: string[];
  home_order: string[];
  home_hidden: string[];
  table_cols: Record<string, string[]>;
};

const emptyPrefs: UIPrefs = {
  simple_mode: false,
  pins: [],
  home_order: [],
  home_hidden: [],
  table_cols: {},
};

function normalize(prefs: Partial<UIPrefs> | null | undefined): UIPrefs {
  return {
    simple_mode: Boolean(prefs?.simple_mode),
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

  useEffect(() => setPlainErrors(prefs.simple_mode), [prefs.simple_mode]);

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

  const save = useCallback(
    async (patch: Partial<UIPrefs>) => {
      const previous = prefs;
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
        setPrefs(normalize(saved));
      } catch (e) {
        setPrefs(previous);
        setError(e instanceof Error ? e.message : "Could not save preferences");
      } finally {
        setBusy(false);
      }
    },
    [prefs],
  );

  const setSimple = useCallback(
    async (next: boolean) => {
      await save({ simple_mode: next });
    },
    [save],
  );

  const togglePin = useCallback(
    async (id: string) => {
      await save({ pins: withUnique(prefs.pins, id, !prefs.pins.includes(id)) });
    },
    [prefs.pins, save],
  );

  const toggleHomeHidden = useCallback(
    async (id: string) => {
      await save({
        home_hidden: withUnique(prefs.home_hidden, id, !prefs.home_hidden.includes(id)),
      });
    },
    [prefs.home_hidden, save],
  );

  const setHomeOrder = useCallback(
    async (order: string[]) => {
      await save({ home_order: order });
    },
    [save],
  );

  const setTableCols = useCallback(
    async (table: string, columns: string[]) => {
      await save({ table_cols: { ...prefs.table_cols, [table]: columns } });
    },
    [prefs.table_cols, save],
  );

  return {
    prefs,
    simple: prefs.simple_mode,
    setSimple,
    busy,
    error,
    togglePin,
    isPinned: (id: string) => prefs.pins.includes(id),
    toggleHomeHidden,
    setHomeOrder,
    setTableCols,
  };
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
