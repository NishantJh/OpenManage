import React from "react";
import { createRoot } from "react-dom/client";
import App from "./App";
import "@fontsource/plus-jakarta-sans/latin-400.css";
import "@fontsource/plus-jakarta-sans/latin-500.css";
import "@fontsource/plus-jakarta-sans/latin-600.css";
import "@fontsource/plus-jakarta-sans/latin-700.css";
import "./styles.css";
import "./theme.css";
import "./accents.css";
import "./backgrounds.css";
import "./components/ui/ui.css";
import "./components/ui/motion.css";
import "./components/ui/parts.css";
import { applyAppearancePrefs, readAppearancePrefs } from "./components/ui";
import { installDemo } from "./demo";
import { registerServiceWorker } from "./pwa/registerSw";
// Light is the default. Saved theme, density and reduce-motion choices apply before render.
applyAppearancePrefs(readAppearancePrefs());
if (import.meta.env.VITE_DEMO === "1") installDemo();
// Demo-only kit gallery at /kit (UX1). Not reachable in a real build.
const Gallery =
  import.meta.env.VITE_DEMO === "1" && location.pathname === "/kit"
    ? React.lazy(() => import("./components/ui/Gallery"))
    : null;
createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    {Gallery ? (
      <React.Suspense fallback={null}>
        <Gallery />
      </React.Suspense>
    ) : (
      <App />
    )}
  </React.StrictMode>,
);
void registerServiceWorker({
  prod: import.meta.env.PROD,
  demo: import.meta.env.VITE_DEMO === "1",
  serviceWorker: typeof navigator !== "undefined" ? navigator.serviceWorker : undefined,
});
