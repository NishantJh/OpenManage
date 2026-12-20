export function formatGeoSize(bytes: number): string {
  const n = Math.max(0, Math.floor(Number.isFinite(bytes) ? bytes : 0));
  if (n < 1024) return `${n} bytes`;
  if (n < 1024 * 1024) return `${Math.ceil(n / 1024)} KB`;
  return `${(n / (1024 * 1024)).toFixed(1)} MB`;
}

export function blockedCountryCodes(blocks: { country_code: string }[]): string[] {
  return blocks.map((b) => b.country_code);
}

export function canApplyGeoBlock(
  preview: { requires_ack: boolean } | null,
  ack: boolean,
  busy: boolean,
): boolean {
  return Boolean(preview) && !busy && (!preview?.requires_ack || ack);
}
