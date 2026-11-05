import React from "react";
import { createRoot } from "react-dom/client";
import App from "./App";
import "./styles.css";
import { installDemo } from "./demo";
if(import.meta.env.VITE_DEMO==="1")installDemo();
createRoot(document.getElementById("root")!).render(<React.StrictMode><App /></React.StrictMode>);
