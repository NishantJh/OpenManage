import { useEffect, useState } from "react";
import { navigate } from "../nav";
import { useUIPrefsContext } from "../useUIPrefs";
import type { Device, Role } from "../types";
import { isApOnlyMode, routerKindOf } from "../networkMode";
import { useNetworkState } from "../networkState";
import DeviceCards from "./devices/DeviceCards";
import DevicesTable from "./devices/DevicesTable";
import SqmOfferCard from "./sqm/SqmOfferCard";
import {
  chipCounts,
  deviceChips,
  filterByChip,
  parseDevicesView,
  type DeviceChip,
  type DevicesView,
} from "./devices/deviceFilters";
import { Callout, Chips, Segmented } from "./ui";

export default function DeviceTable({
  devices,
  filtered,
  loading,
  query,
  updateReady,
  needs,
  firmwareChecked = true,
  role = "readonly",
  error,
  onRefresh,
  onAdd,
  onAddRouter,
  onQuery,
  routerSetupUnlocked = false,
  onSetupRouter,
}: {
  devices: Device[];
  filtered: Device[];
  loading: boolean;
  query: string;
  updateReady: Set<string>;
  needs: Set<string>;
  firmwareChecked?: boolean;
  role?: Role;
  error?: string;
  onRefresh?: () => void;
  onAdd: () => void;
  onAddRouter?: () => void;
  onQuery: (query: string) => void;
  routerSetupUnlocked?: boolean;
  onSetupRouter?: (device: Device | null) => void;
}) {
  const ui = useUIPrefsContext();
  const [status, setStatus] = useState<DeviceChip>("all");
  const [view, setViewState] = useState<DevicesView>(() =>
    parseDevicesView(window.location.search, window.matchMedia("(max-width: 760px)").matches),
  );
  const { state: networkState } = useNetworkState();
  const apOnly = isApOnlyMode(networkState);
  const routerKind = routerKindOf(networkState);

  // The width picks the default; an explicit ?view= sticks. Back/forward re-reads the URL.
  useEffect(() => {
    const phone = window.matchMedia("(max-width: 760px)");
    const onWidth = () => {
      if (!new URLSearchParams(window.location.search).get("view"))
        setViewState(phone.matches ? "cards" : "table");
    };
    const onPop = () => setViewState(parseDevicesView(window.location.search, phone.matches));
    phone.addEventListener("change", onWidth);
    window.addEventListener("popstate", onPop);
    return () => {
      phone.removeEventListener("change", onWidth);
      window.removeEventListener("popstate", onPop);
    };
  }, []);

  function chooseView(next: DevicesView) {
    setViewState(next);
    const url = new URL(window.location.href);
    url.searchParams.set("view", next);
    window.history.replaceState(null, "", url.pathname + url.search + url.hash);
  }

  const counts = chipCounts(devices, updateReady, needs);

  return (
    <div className="ui-page-stack">
      <div className="devices-toolbar">
        <Chips
          items={deviceChips.map((chip) => ({ ...chip, count: counts[chip.key] }))}
          value={status}
          onChange={setStatus}
        />
        <Segmented
          label="View"
          value={view}
          onChange={chooseView}
          options={[
            { value: "cards", label: "Cards" },
            { value: "table", label: "Table" },
          ]}
        />
      </div>

      <SqmOfferCard
        role={role}
        devices={devices}
        networkState={networkState}
        variant="devices"
        onApplied={onRefresh}
      />

      {view === "cards" ? (
        <DeviceCards
          devices={devices}
          visible={filterByChip(devices, status, updateReady, needs)}
          ready={updateReady}
          firmwareChecked={firmwareChecked}
          clients={networkState?.clients ?? []}
          loading={loading}
          filterActive={status !== "all"}
          onOpen={(id) => navigate("/devices/" + id)}
          onAdd={onAdd}
          onAddRouter={onAddRouter}
          onShowAll={() => setStatus("all")}
          apOnly={apOnly}
          routerKind={routerKind}
          role={role}
          routerSetupUnlocked={routerSetupUnlocked}
          onSetupRouter={onSetupRouter}
        />
      ) : (
        <DevicesTable
          devices={devices}
          filtered={filtered}
          loading={loading}
          query={query}
          chip={status}
          updateReady={updateReady}
          needs={needs}
          onChip={setStatus}
          onRefresh={onRefresh}
          onAdd={onAdd}
          onAddRouter={onAddRouter}
          onQuery={onQuery}
          columns={ui.prefs.table_cols["devices"]}
          onColumns={(cols) => void ui.setTableCols("devices", cols)}
          expert={!ui.simple}
          apOnly={apOnly}
          routerKind={routerKind}
          role={role}
          routerSetupUnlocked={routerSetupUnlocked}
          onSetupRouter={onSetupRouter}
        />
      )}
      {error && <Callout tone="error">{error}</Callout>}
    </div>
  );
}
