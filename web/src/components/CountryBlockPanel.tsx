import { useEffect, useState } from "react";
import { Lock, RefreshCw, ShieldBan } from "lucide-react";
import { apiJSON } from "../api";
import type {
  GeoBlockEntry,
  GeoBlockResult,
  GeoBlocksView,
  GeoCountriesView,
  GeoCountry,
} from "../types";
import { Button, Callout, Select, Skeleton } from "./ui";
import { timeAgo } from "./ui/time";
import CountryBlockDialog from "./CountryBlockDialog";
import { blockedCountryCodes } from "./geoBlock";

export type CountryBlockPanelProps = {
  unlocked: boolean;
  onBlocksChange?: (codes: string[]) => void;
};

type BlockDialogState = { code: string; name: string; block: boolean };

// Network-wide country blocking controls. The country list and the active blocks live in
// OpenManage; the router only gets runtime nftables rules. The panel is hidden behind the
// geo_block feature gate until the lab proof passes.
export default function CountryBlockPanel({ unlocked, onBlocksChange }: CountryBlockPanelProps) {
  const [blocksView, setBlocksView] = useState<GeoBlocksView | null>(null);
  const [countries, setCountries] = useState<GeoCountry[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [selectedCode, setSelectedCode] = useState("");
  const [dialog, setDialog] = useState<BlockDialogState | null>(null);
  const [busyReapply, setBusyReapply] = useState(false);

  function applyView(view: GeoBlocksView) {
    setBlocksView(view);
    const codes = blockedCountryCodes(view.blocks);
    onBlocksChange?.(codes);
    setSelectedCode((cur) => (codes.includes(cur) ? "" : cur));
  }

  useEffect(() => {
    if (!unlocked) return;
    let alive = true;
    setLoading(true);
    setError("");
    Promise.all([
      apiJSON<GeoBlocksView>(
        "/api/geo/blocks",
        "GET",
        undefined,
        "Could not read the country block list",
      ),
      apiJSON<GeoCountriesView>(
        "/api/geo/countries",
        "GET",
        undefined,
        "Could not read the country list",
      ),
    ])
      .then(([view, list]) => {
        if (!alive) return;
        applyView(view);
        setCountries(list.countries ?? []);
        setLoading(false);
      })
      .catch((e) => {
        if (!alive) return;
        setError(e instanceof Error ? e.message : "Could not read the country block list");
        setLoading(false);
      });
    return () => {
      alive = false;
    };
    // applyView is recreated each render; the fetch only depends on the gate.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [unlocked]);

  async function refresh() {
    try {
      const [view, list] = await Promise.all([
        apiJSON<GeoBlocksView>(
          "/api/geo/blocks",
          "GET",
          undefined,
          "Could not read the country block list",
        ),
        apiJSON<GeoCountriesView>(
          "/api/geo/countries",
          "GET",
          undefined,
          "Could not read the country list",
        ),
      ]);
      applyView(view);
      setCountries(list.countries ?? []);
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not read the country block list");
    }
  }

  async function reapply() {
    setBusyReapply(true);
    setError("");
    setNotice("");
    try {
      const result = await apiJSON<GeoBlockResult>(
        "/api/geo/blocks/reapply",
        "POST",
        {},
        "Could not re-apply the country blocks",
      );
      applyView(result.blocks);
      setNotice(result.detail);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not re-apply the country blocks");
    } finally {
      setBusyReapply(false);
    }
  }

  if (!unlocked) {
    return (
      <section className="geo-block-panel is-locked" aria-labelledby="geo-block-title">
        <div className="geo-block-head">
          <h3 id="geo-block-title" className="geo-block-title">
            <Lock size={15} aria-hidden="true" /> Country blocking
          </h3>
          <p className="geo-block-note muted">
            Country blocking is still being tested on real hardware. It turns on in a later release.
          </p>
        </div>
      </section>
    );
  }

  const blocks = blocksView?.blocks ?? [];
  const blocked = new Set(blockedCountryCodes(blocks));
  const options = [
    { value: "", label: "Choose a country" },
    ...countries.map((c) => ({
      value: c.code,
      label: `${c.name} (${c.code})`,
      disabled: blocked.has(c.code),
    })),
  ];
  const selectedCountry = countries.find((c) => c.code === selectedCode);

  return (
    <section className="geo-block-panel" aria-labelledby="geo-block-title">
      <div className="geo-block-head">
        <div>
          <h3 id="geo-block-title" className="geo-block-title">
            <ShieldBan size={15} aria-hidden="true" /> Country blocking
          </h3>
          <p className="geo-block-note muted">
            Network-wide on the main router. Rules live in the router's memory and are lost on
            reboot; use Re-apply after a reboot.
          </p>
        </div>
        {blocks.length > 0 && (
          <Button
            variant="secondary"
            size="sm"
            icon={<RefreshCw size={14} aria-hidden="true" />}
            busy={busyReapply}
            onClick={() => void reapply()}
          >
            {busyReapply ? "Re-applying…" : "Re-apply to router"}
          </Button>
        )}
      </div>

      {loading && <Skeleton rows={2} label="Reading the country block list" />}

      {!loading && error && (
        <Callout tone="error" title="Could not read the country block list">
          <p>{error}</p>
          <div className="ui-inline-actions">
            <Button size="sm" onClick={() => void refresh()}>
              Try again
            </Button>
          </div>
        </Callout>
      )}

      {notice && (
        <Callout tone="ok" title="Country blocking">
          <p>{notice}</p>
        </Callout>
      )}

      {!loading && blocksView && !blocksView.available && (
        <Callout tone="info" title="No main router yet">
          <p>
            No router with an Internet port has been read yet. Refresh the devices, then come back
            to block a country.
          </p>
        </Callout>
      )}

      {!loading && blocksView?.available && (
        <div className="ui-stack">
          {blocks.length === 0 ? (
            <p className="geo-block-empty muted">No countries are blocked.</p>
          ) : (
            <ul className="geo-block-list">
              {blocks.map((b: GeoBlockEntry) => (
                <li key={b.country_code} className="geo-block-row">
                  <div className="geo-block-row-main">
                    <span className="geo-block-row-name">
                      <b>{b.country_name}</b> <code>{b.country_code}</code>
                    </span>
                    <span className="geo-block-row-meta muted">
                      {b.created_by_name ? `Blocked by ${b.created_by_name}` : "Blocked"}
                      {b.applied_at ? ` · applied ${timeAgo(b.applied_at)}` : ""}
                    </span>
                    {b.last_error && (
                      <span className="geo-block-row-error">Last apply failed: {b.last_error}</span>
                    )}
                  </div>
                  <Button
                    variant="secondary"
                    size="sm"
                    onClick={() =>
                      setDialog({ code: b.country_code, name: b.country_name, block: false })
                    }
                  >
                    Unblock
                  </Button>
                </li>
              ))}
            </ul>
          )}

          <div className="geo-block-add">
            <Select
              value={selectedCode}
              onChange={setSelectedCode}
              options={options}
              label="Block a country"
              help="The list comes from the offline DB-IP database."
            />
            <Button
              variant="primary"
              disabled={!selectedCode}
              onClick={() => {
                if (!selectedCountry) return;
                setDialog({
                  code: selectedCountry.code,
                  name: selectedCountry.name,
                  block: true,
                });
              }}
            >
              Preview block
            </Button>
          </div>

          <p className="geo-block-attribution muted">
            IP Geolocation by{" "}
            <a href={blocksView.attribution_url} target="_blank" rel="noreferrer">
              DB-IP
            </a>
          </p>
        </div>
      )}

      {dialog && (
        <CountryBlockDialog
          countryCode={dialog.code}
          countryName={dialog.name}
          block={dialog.block}
          onClose={() => setDialog(null)}
          onDone={(message) => {
            setDialog(null);
            setNotice(message);
            void refresh();
          }}
        />
      )}
    </section>
  );
}
