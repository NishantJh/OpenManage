import type { ReactNode } from "react";
import { navigate } from "../nav";

export type SettingsTab =
  "general" | "schedules" | "notifications" | "integrations" | "appearance" | "people";

export default function SettingsLink({ tab, children }: { tab: SettingsTab; children: ReactNode }) {
  const href = "/preferences?tab=" + tab;
  return (
    <p className="settings-moved">
      <span>
        {children}
        {typeof children === "string" && !/[.!?]$/.test(children.trim()) ? "." : ""}
      </span>
      <a
        href={href}
        onClick={(e) => {
          if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
          e.preventDefault();
          navigate(href);
        }}
      >
        Change in Settings
      </a>
    </p>
  );
}
