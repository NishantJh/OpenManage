import React from "react";
import { createRoot } from "react-dom/client";
import App from "./App";
import "@fontsource/plus-jakarta-sans/latin-400.css";
import "@fontsource/plus-jakarta-sans/latin-500.css";
import "@fontsource/plus-jakarta-sans/latin-600.css";
import "@fontsource/plus-jakarta-sans/latin-700.css";
import "./styles.css";
import "./theme.css";
import "./components/ui/ui.css";
import "./components/ui/motion.css";
import { installDemo } from "./demo";
// Light is the default. A saved choice wins; the top-bar toggle writes it.
try {
  document.documentElement.dataset.theme =
    localStorage.getItem("om_theme") === "dark" ? "dark" : "light";
} catch {
  document.documentElement.dataset.theme = "light";
}
if (import.meta.env.VITE_DEMO === "1") installDemo();
createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>,
);
