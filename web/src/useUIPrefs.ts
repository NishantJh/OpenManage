import { useCallback, useEffect, useState } from "react";
import { apiJSON } from "./api";
import { setPlainErrors } from "./plainError";

type UIPrefs = { simple_mode: boolean };

// The signed-in user's display preferences. Loaded once; the toggle writes the caller's own
// row through PUT /api/preferences/ui. A failed save puts the toggle back where it was.
export function useUIPrefs() {
  const [simple, setSimpleState] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => setPlainErrors(simple), [simple]);

  useEffect(() => {
    let alive = true;
    void apiJSON<UIPrefs>("/api/preferences/ui", "GET", undefined, "Could not load preferences")
      .then((prefs) => {
        if (alive) setSimpleState(Boolean(prefs.simple_mode));
      })
      .catch(() => {
        /* simple mode stays off when preferences cannot be read */
      });
    return () => {
      alive = false;
    };
  }, []);

  const setSimple = useCallback(
    async (next: boolean) => {
      const previous = simple;
      setBusy(true);
      setError("");
      setSimpleState(next);
      try {
        const prefs = await apiJSON<UIPrefs>(
          "/api/preferences/ui",
          "PUT",
          { simple_mode: next },
          "Could not save preferences",
        );
        setSimpleState(Boolean(prefs.simple_mode));
      } catch (e) {
        setSimpleState(previous);
        setError(e instanceof Error ? e.message : "Could not save preferences");
      } finally {
        setBusy(false);
      }
    },
    [simple],
  );

  return { simple, setSimple, busy, error };
}
