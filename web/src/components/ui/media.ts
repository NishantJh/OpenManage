import { useEffect, useState } from "react";

// The phone breakpoint also used by the map CSS. Keep the two in sync.
export const PHONE_QUERY = "(max-width: 760px)";

// Tracks a CSS media query in React. The map uses it to switch to the phone layout.
export function useMediaQuery(query: string) {
  const [matches, setMatches] = useState(
    () => typeof window !== "undefined" && window.matchMedia(query).matches,
  );
  useEffect(() => {
    const mql = window.matchMedia(query);
    const update = () => setMatches(mql.matches);
    update();
    mql.addEventListener("change", update);
    return () => mql.removeEventListener("change", update);
  }, [query]);
  return matches;
}
