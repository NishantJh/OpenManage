import { useState } from "react";
import type { ReactNode } from "react";
import { SlidersHorizontal } from "lucide-react";
import { useOptionalUIPrefs } from "../../useUIPrefs";
import { Disclosure } from "./kit";

// The one closed section for the settings most people leave alone. It names what is inside and
// how many values are set, so nothing is hidden silently. The personal setting "Always open Fine-tune" starts it open.
export function FineTune({
  items,
  count = 0,
  countWord = "set",
  force = false,
  children,
}: {
  /** Names of what is inside, shown beside the title. */
  items: string[];
  count?: number;
  countWord?: "set" | "changed";
  /** Keeps it open: an unsaved edit, an error or a search match is inside. */
  force?: boolean;
  children: ReactNode;
}) {
  const expert = useOptionalUIPrefs()?.prefs.fine_tune_open === true;
  const [picked, setPicked] = useState<boolean | null>(null);
  const open = force || (picked ?? expert);
  const names = [...new Set(items)];
  const hint = names.slice(0, 3).join(", ") + (names.length > 3 ? " and more" : "");
  return (
    <Disclosure
      className="ui-fine-tune"
      icon={<SlidersHorizontal size={16} />}
      open={open}
      // The browser also fires "toggle" for the open state we set ourselves; only a change the
      // person made is remembered.
      onToggle={(next) => {
        if (next !== open) setPicked(next);
      }}
      title={
        <>
          <b>Fine-tune</b>
          <small>{hint}</small>
          {count > 0 && (
            <span className="ui-fine-tune-count">
              {count} {countWord}
            </span>
          )}
        </>
      }
    >
      <div className="ui-page-stack">{children}</div>
    </Disclosure>
  );
}
