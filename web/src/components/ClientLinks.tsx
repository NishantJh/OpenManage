import { useState, type ReactNode } from "react";
import { navigate } from "../nav";
import DeviceDetailDrawer from "./clients/DeviceDetailDrawer";

type Client = { id: string; type?: string; vendor?: string };

// An inline link inside a list row. It stays inline (the span keeps it so inside a flex line),
// so a row does not grow to button height on a phone.
function InlineLink({
  href,
  title,
  onOpen,
  children,
}: {
  href: string;
  title: string;
  onOpen: () => void;
  children: ReactNode;
}) {
  return (
    <span>
      <a
        className="ui-inline-link"
        href={href}
        title={title}
        onClick={(e) => {
          if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
          e.preventDefault();
          onOpen();
        }}
      >
        {children}
      </a>
    </span>
  );
}

// The names in a client list are links: the client opens its details, the access point opens
// its device page. Every client list uses these, so none of them can lose the links alone.
export function useClientDetails() {
  const [open, setOpen] = useState<(Client & { label: string }) | null>(null);
  const clientLink = (c: Client, label: string) => (
    <InlineLink
      href="/wifi?tab=clients"
      title={"Show details of " + label}
      onOpen={() => setOpen({ id: c.id, type: c.type, vendor: c.vendor, label })}
    >
      {label}
    </InlineLink>
  );
  const drawer: ReactNode = open && (
    <DeviceDetailDrawer
      clientId={open.id}
      label={open.label}
      type={open.type}
      vendor={open.vendor}
      initialTab="signal"
      onClose={() => setOpen(null)}
    />
  );
  return { clientLink, drawer };
}

export function ApLink({ id, name }: { id: string; name: string }) {
  const href = "/devices/" + encodeURIComponent(id);
  return (
    <InlineLink href={href} title={"Open " + name} onOpen={() => navigate(href)}>
      {name}
    </InlineLink>
  );
}
