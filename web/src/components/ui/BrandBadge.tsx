import type { ReactNode } from "react";

// Small maker badge for a connected client. The maker comes from the curated OUI table on the
// server (the masked MAC prefix), so it is a hint, not a fingerprint. Unknown makers get a
// neutral initial badge instead of an empty space.
const BRANDS: Record<string, { className: string; glyph: ReactNode }> = {
  Apple: {
    className: "ui-brand-apple",
    glyph: (
      <svg viewBox="0 0 24 24" aria-hidden="true">
        <path
          fill="currentColor"
          d="M16.4 12.7c0-2.2 1.8-3.3 1.9-3.4-1-1.5-2.6-1.7-3.2-1.7-1.4-.1-2.7.8-3.4.8-.7 0-1.8-.8-3-.8-1.5 0-3 .9-3.8 2.3-1.6 2.8-.4 7 1.2 9.3.8 1.1 1.7 2.3 2.9 2.3 1.2 0 1.6-.8 3.1-.8 1.4 0 1.8.8 3 .8 1.2 0 2-1.1 2.8-2.2.9-1.3 1.3-2.6 1.3-2.7-.1 0-2.8-1.1-2.8-4.2ZM14.2 5.9c.6-.8 1.1-1.9 1-3-1 0-2.2.7-2.9 1.5-.6.7-1.1 1.8-1 2.9 1.1.1 2.2-.6 2.9-1.4Z"
        />
      </svg>
    ),
  },
  Google: { className: "ui-brand-google", glyph: <span>G</span> },
  Samsung: { className: "ui-brand-samsung", glyph: <span>S</span> },
  Amazon: { className: "ui-brand-amazon", glyph: <span>a</span> },
  Sonos: { className: "ui-brand-sonos", glyph: <span>S</span> },
  Roku: { className: "ui-brand-roku", glyph: <span>R</span> },
  "TP-Link": { className: "ui-brand-tplink", glyph: <span>TP</span> },
  Ubiquiti: { className: "ui-brand-ubiquiti", glyph: <span>U</span> },
  Intel: { className: "ui-brand-intel", glyph: <span>i</span> },
  "Raspberry Pi": { className: "ui-brand-raspberry", glyph: <span>R</span> },
  "Philips Hue": { className: "ui-brand-philips", glyph: <span>H</span> },
  Xiaomi: { className: "ui-brand-xiaomi", glyph: <span>mi</span> },
  Epson: { className: "ui-brand-epson", glyph: <span>E</span> },
  "HP or Brother": { className: "ui-brand-hp", glyph: <span>HP</span> },
  Hikvision: { className: "ui-brand-hikvision", glyph: <span>H</span> },
  Espressif: { className: "ui-brand-espressif", glyph: <span>ESP</span> },
};

export function BrandBadge({ vendor, size = 18 }: { vendor?: string; size?: number }) {
  if (!vendor) return null;
  const brand = BRANDS[vendor] ?? {
    className: "ui-brand-generic",
    glyph: <span>{vendor.slice(0, 1).toUpperCase()}</span>,
  };
  return (
    <span
      className={`ui-brand-badge ${brand.className}`}
      title={vendor}
      aria-label={vendor}
      style={{ width: size, height: size, fontSize: Math.max(8, Math.round(size * 0.48)) }}
    >
      {brand.glyph}
    </span>
  );
}
