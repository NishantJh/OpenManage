import { useEffect, useId, useState } from "react";
import { ShieldBan, ShieldCheck, TriangleAlert, X } from "lucide-react";
import { apiJSON } from "../api";
import type { GeoBlockPreview, GeoBlockResult } from "../types";
import { Button, Callout, Checkbox, Skeleton, useDialog } from "./ui";
import { canApplyGeoBlock, formatGeoSize } from "./geoBlock";

export type CountryBlockDialogProps = {
  countryCode: string;
  countryName: string;
  block: boolean;
  onClose: () => void;
  onDone: (message: string) => void;
};

// Preview, warn, then apply one country block or unblock on the main router. The warning
// about CDN, VPN and shared-hosting addresses is shown before the apply button turns on.
export default function CountryBlockDialog({
  countryCode,
  countryName,
  block,
  onClose,
  onDone,
}: CountryBlockDialogProps) {
  const titleId = useId();
  const [busy, setBusy] = useState(false);
  const dialogRef = useDialog<HTMLDivElement>(() => {
    if (!busy) onClose();
  });
  const [preview, setPreview] = useState<GeoBlockPreview | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [ack, setAck] = useState(false);

  useEffect(() => {
    let alive = true;
    setLoading(true);
    setError("");
    setPreview(null);
    setAck(false);
    apiJSON<GeoBlockPreview>(
      "/api/geo/blocks/preview",
      "POST",
      { country_code: countryCode, block },
      "Could not preview the country block",
    )
      .then((p) => {
        if (!alive) return;
        setPreview(p);
        setLoading(false);
      })
      .catch((e) => {
        if (!alive) return;
        setError(e instanceof Error ? e.message : "Could not preview the country block");
        setLoading(false);
      });
    return () => {
      alive = false;
    };
  }, [countryCode, block]);

  async function apply() {
    if (!preview) return;
    setBusy(true);
    setError("");
    try {
      const result = await apiJSON<GeoBlockResult>(
        "/api/geo/blocks/apply",
        "POST",
        { country_code: countryCode, block, acknowledge: ack },
        "Could not apply the country block",
      );
      onDone(result.detail);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not apply the country block");
    } finally {
      setBusy(false);
    }
  }

  const title = block ? `Block ${countryName}?` : `Unblock ${countryName}?`;
  const canApply = canApplyGeoBlock(preview, ack, busy);

  return (
    <div
      className="overlay"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget && !busy) onClose();
      }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
        className="modal geo-block-dialog"
      >
        <div className="modal-head">
          <div>
            <div className="eyebrow">COUNTRY BLOCKING</div>
            <h2 id={titleId}>{title}</h2>
            <p>
              {block
                ? "This applies to the whole network on the main router."
                : "Traffic to this country will be allowed again."}
            </p>
          </div>
          <Button
            variant="icon"
            ariaLabel="Close"
            icon={<X size={16} aria-hidden="true" />}
            onClick={onClose}
            disabled={busy}
          />
        </div>

        {loading && <Skeleton rows={3} label="Checking the country ranges" />}

        {!loading && error && !preview && (
          <Callout tone="error" title="Could not preview this change">
            <p>{error}</p>
          </Callout>
        )}

        {preview && (
          <div className="ui-stack geo-block-preview">
            <p className="geo-block-summary">
              <b>{preview.country_name}</b> <code>{preview.country_code}</code> ·{" "}
              {preview.cidr_count.toLocaleString()} IPv4{" "}
              {preview.cidr_count === 1 ? "range" : "ranges"}
              {preview.block ? ` · about ${formatGeoSize(preview.ruleset_bytes)} of rules` : ""}
            </p>
            <Callout
              tone={block ? "warn" : "info"}
              title={block ? "Before you block" : "Before you unblock"}
              icon={block ? <TriangleAlert size={16} aria-hidden="true" /> : undefined}
            >
              <ul className="geo-block-warnings">
                {preview.warnings.map((w, i) => (
                  <li key={i}>{w}</li>
                ))}
              </ul>
            </Callout>
            {preview.requires_ack && (
              <div className="geo-block-ack">
                <Checkbox
                  checked={ack}
                  onChange={setAck}
                  label="I understand that blocking a country can break apps and websites whose CDN, VPN or shared-hosting IP addresses are in that country."
                />
              </div>
            )}
            {error && <Callout tone="error">{error}</Callout>}
            <p className="geo-block-attribution muted">
              IP Geolocation by{" "}
              <a href={preview.attribution_url} target="_blank" rel="noreferrer">
                DB-IP
              </a>
              {preview.source ? ` · ${preview.source}` : ""}
            </p>
          </div>
        )}

        <div className="modal-actions">
          <Button variant="secondary" onClick={onClose} disabled={busy}>
            Cancel
          </Button>
          <Button
            variant={block ? "danger" : "primary"}
            busy={busy}
            disabled={!canApply}
            onClick={() => void apply()}
            icon={
              busy ? undefined : block ? (
                <ShieldBan size={15} aria-hidden="true" />
              ) : (
                <ShieldCheck size={15} aria-hidden="true" />
              )
            }
          >
            {busy ? "Applying…" : block ? `Block ${countryName}` : `Unblock ${countryName}`}
          </Button>
        </div>
      </div>
    </div>
  );
}
