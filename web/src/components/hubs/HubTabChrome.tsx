import { Compass } from "lucide-react";
import { Card } from "../ui";

// Compact per-tab header for task hubs (H6). The page header and tab row already name the
// hub and tab, so this keeps only the one-line purpose.
export function HubTabHeader({ purpose }: { purpose: string }) {
  return (
    <div className="hub-tab-head">
      <p className="muted hub-tab-purpose">{purpose}</p>
    </div>
  );
}

// Expert-only folded "Where to see this in LuCI" card at the bottom of each hub tab (H6).
export function LuciFold({
  simple,
  luciPath,
  note,
}: {
  simple: boolean;
  luciPath: string;
  note?: string;
}) {
  if (simple) return null;
  return (
    <Card
      collapsible={{
        id: "luci-" + luciPath.toLowerCase().replace(/[^a-z0-9]+/g, "-"),
        defaultOpen: false,
      }}
      icon={<Compass size={16} />}
      tone="slate"
      title="Where to see this in LuCI"
    >
      <p>
        In OpenWrt LuCI, open <code>{luciPath}</code>.
      </p>
      {note && <p className="muted">{note}</p>}
    </Card>
  );
}
