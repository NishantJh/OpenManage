import { useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import type { Device, RadiusStatus, RoamingReport, Role } from "../types";
import { apiJSON } from "../api";
import { navigate } from "../nav";
import WifiRoaming from "./WifiRoaming";
import { setRoamingExcluded } from "./roamingExclude";
import WifiNetworks from "./WifiNetworks";
import WifiSnapshotNotice from "./WifiSnapshotNotice";
import WifiAdvisor from "./WifiAdvisor";
import RoamingProfile from "./RoamingProfile";
import LearnedRoaming from "./LearnedRoaming";
import AutoChannel from "./AutoChannel";
import BestPractice from "./BestPractice";
import WifiSection from "./WifiSection";
import WifiClients from "./WifiClients";
import WifiSuggestions from "./WifiSuggestions";
import WifiAccessPoints from "./WifiAccessPoints";
import WifiScore from "./WifiScore";
import WifiUsteerCard from "./WifiUsteerCard";
import MeshExtendTab from "./mesh/MeshExtendTab";
import ChannelCongestion from "./ChannelCongestion";
import { Callout, Disclosure, Tabs, WidgetBoundary } from "./ui";

type Tab = "networks" | "mesh" | "clients" | "roaming" | "channels" | "users";

const tabs: { key: Tab; label: string }[] = [
  { key: "networks", label: "Networks" },
  { key: "mesh", label: "Mesh & extend" },
  { key: "clients", label: "Clients" },
  { key: "roaming", label: "Roaming" },
  { key: "channels", label: "Channels" },
  { key: "users", label: "Wi-Fi users" },
];
const tabKeys = tabs.map((t) => t.key);
function tabFromURL(): Tab {
  const t = new URLSearchParams(window.location.search).get("tab") ?? "";
  return (tabKeys.includes(t as Tab) ? t : "networks") as Tab;
}

function Section({ title, desc, children }: { title: string; desc: string; children: ReactNode }) {
  return (
    <section className="audit-section">
      <div className="section-head">
        <div>
          <h2>{title}</h2>
          <p>{desc}</p>
        </div>
      </div>
      {children}
    </section>
  );
}

// One page for the Wi-Fi work, split by job. The long single scroll mixed roaming,
// channels, Home Assistant, fleet settings and RADIUS; each tab now owns one job.
// Guest Wi-Fi has its own sidebar page.
export default function WifiPage({
  devices,
  role,
  onChanged,
  onAddDevice,
  simple = false,
}: {
  devices: Device[];
  role: Role;
  onChanged: () => void;
  onAddDevice?: () => void;
  simple?: boolean;
}) {
  const isAdmin = role === "admin",
    canWrite = isAdmin || role === "operator";
  const [tab, setTab] = useState<Tab>(() => {
      const t = tabFromURL();
      return !isAdmin && t === "users" ? "networks" : t;
    }),
    [moreOpen, setMoreOpen] = useState(false);
  const [autoFixTick, setAutoFixTick] = useState(0);
  const [channelScanTick, setChannelScanTick] = useState(0);
  const moreRef = useRef<HTMLDivElement>(null);
  const [report, setReport] = useState<RoamingReport | null>(null),
    [reportError, setReportError] = useState(""),
    [reportLoading, setReportLoading] = useState(true);
  const [radiusOff, setRadiusOff] = useState(false);
  useEffect(() => {
    if (!isAdmin) return;
    apiJSON<RadiusStatus>("/api/radius", "GET")
      .then((r) => setRadiusOff(r.enabled === false))
      .catch(() => {});
  }, [isAdmin, tab]);
  async function loadReport(live = false) {
    setReportLoading(true);
    setReportError("");
    try {
      const path = live ? "/api/wifi/roaming-check/refresh" : "/api/wifi/roaming-check";
      setReport(
        await apiJSON<RoamingReport>(
          path,
          live ? "POST" : "GET",
          undefined,
          "Could not run the roaming check",
        ),
      );
    } catch (e) {
      setReportError(e instanceof Error ? e.message : "Could not run the roaming check");
    } finally {
      setReportLoading(false);
    }
  }
  async function excludeNetwork(ssid: string, excluded: boolean) {
    setReportError("");
    try {
      await setRoamingExcluded(ssid, excluded);
      setReport((r) =>
        r
          ? {
              ...r,
              networks: r.networks.map((n) => (n.ssid === ssid ? { ...n, excluded } : n)),
            }
          : r,
      );
      // Issues are hidden for an excluded network; read them again when it is allowed back.
      if (!excluded) void loadReport();
    } catch (e) {
      setReportError(e instanceof Error ? e.message : "Could not save the choice");
    }
  }
  useEffect(() => {
    if (isAdmin) void loadReport();
    else setReportLoading(false);
  }, [isAdmin]);
  useEffect(() => {
    const onPop = () => setTab(tabFromURL());
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, []);
  function changeTab(next: Tab) {
    if (next === tab) return;
    setTab(next);
    const u = new URL(window.location.href);
    u.searchParams.set("tab", next);
    window.history.pushState(null, "", u);
  }
  return (
    <>
      <div className="wifi-page">
        <Tabs
          items={tabs
            .filter((t) => isAdmin || t.key !== "users")
            .map((t) => ({
              ...t,
              off: t.key === "users" && radiusOff,
              href: "/wifi?tab=" + t.key,
            }))}
          value={tab}
          onChange={changeTab}
          label="Wi-Fi sections"
        />
        {tab !== "networks" && (
          <WifiSnapshotNotice
            compact
            report={report}
            devices={devices}
            onCaptured={() => void loadReport()}
            onOpenNetworks={() => changeTab("networks")}
          />
        )}

        {tab === "networks" && (
          <>
            {isAdmin && (
              <WifiSuggestions
                report={report}
                onOpenRoaming={() => changeTab("roaming")}
                onAutoFixRoaming={() => {
                  setAutoFixTick((n) => n + 1);
                  changeTab("roaming");
                }}
                onOpenChecks={() => {
                  setMoreOpen(true);
                  requestAnimationFrame(() => moreRef.current?.scrollIntoView({ block: "start" }));
                }}
              />
            )}
            <div className="ui-home-split wifi-split">
              <div className="ui-device-col">
                <WifiNetworks
                  isAdmin={isAdmin}
                  devices={devices}
                  report={report}
                  loading={reportLoading}
                  error={reportError}
                  onRefresh={() => void loadReport()}
                  onOpenRoaming={() => changeTab("roaming")}
                  onChanged={onChanged}
                />
              </div>
              {isAdmin && (
                <div className="ui-device-col">
                  <WifiAccessPoints
                    devices={devices}
                    report={report}
                    onCaptured={() => void loadReport()}
                  />
                </div>
              )}
            </div>
            {!isAdmin && (
              <Callout tone="info">
                Advanced Wi-Fi settings are available to administrators.
              </Callout>
            )}
            <div className="wifi-more-checks" ref={moreRef}>
              <Disclosure title="More checks" open={moreOpen} onToggle={setMoreOpen}>
                {isAdmin && <BestPractice onChanged={onChanged} />}
                {canWrite && <WifiScore />}
                {isAdmin && (
                  <div className="tools">
                    <span className="muted">Related settings:</span>
                    <p className="settings-moved">
                      <a
                        href="/preferences?tab=general"
                        onClick={(e) => {
                          if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
                          e.preventDefault();
                          navigate("/preferences?tab=general");
                        }}
                      >
                        Time zone and NTP
                      </a>
                      <>
                        {" "}
                        ·{" "}
                        <a
                          href="/preferences?tab=integrations"
                          onClick={(e) => {
                            if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
                            e.preventDefault();
                            navigate("/preferences?tab=integrations");
                          }}
                        >
                          Home Assistant
                        </a>
                      </>
                    </p>
                  </div>
                )}
              </Disclosure>
            </div>
          </>
        )}

        {tab === "mesh" && (
          <MeshExtendTab
            devices={devices}
            role={role}
            simple={simple}
            report={report}
            onAddDevice={onAddDevice}
            onOpenRoaming={() => changeTab("roaming")}
            onChanged={onChanged}
          />
        )}

        {tab === "clients" && <WifiClients devices={devices} role={role} simple={simple} />}

        {tab === "roaming" && (
          <>
            {/* The advisor's one primary action leads the tab (audit P9); the sections below
                are the evidence. */}
            <Section
              title="Make roaming better"
              desc="Where devices cling to a weak access point, bounce between two, or where the Wi-Fi is weak or crowded. Nothing changes until you apply."
            >
              <WidgetBoundary name="Make roaming better">
                <WifiAdvisor
                  role={role}
                  autoFixTrigger={autoFixTick}
                  onAutoFixTriggered={() => setAutoFixTick(0)}
                />
              </WidgetBoundary>
            </Section>
            <Section
              title="Help phones switch access points"
              desc="Phones move to the strongest access point by themselves."
            >
              <div id="steering-setup">
                <WidgetBoundary name="Help phones switch access points">
                  <WifiUsteerCard
                    role={role}
                    onChanged={onChanged}
                    moreSettings={
                      <>
                        {isAdmin && (
                          <Disclosure title="Roaming check">
                            <p className="muted">
                              Do all access points offer the same Wi-Fi, so phones can move between
                              them? This only checks. Nothing is changed.
                            </p>
                            <WidgetBoundary name="Roaming check">
                              <WifiRoaming
                                report={report}
                                error={reportError}
                                loading={reportLoading}
                                onRefresh={() => void loadReport(true)}
                                onExclude={(ssid, next) => void excludeNetwork(ssid, next)}
                              />
                            </WidgetBoundary>
                          </Disclosure>
                        )}
                        {isAdmin && (
                          <Disclosure title="Roaming profile">
                            <p className="muted">
                              Turn on the standard roaming helpers for one network on all access
                              points at once, with a backup and one-click undo.
                            </p>
                            <WidgetBoundary name="Roaming profile">
                              <RoamingProfile onChanged={onChanged} />
                            </WidgetBoundary>
                          </Disclosure>
                        )}
                        {isAdmin && (
                          <Disclosure title="Learned roaming settings">
                            <p className="muted">
                              Waits until enough roaming data is collected, then suggests turning on
                              fast roaming and later shows whether it helped. This only suggests.
                            </p>
                            <WidgetBoundary name="Learned roaming settings">
                              <LearnedRoaming />
                            </WidgetBoundary>
                          </Disclosure>
                        )}
                      </>
                    }
                  />
                </WidgetBoundary>
              </div>
            </Section>
          </>
        )}

        {tab === "channels" && (
          <section className="audit-section ui-stack">
            <WidgetBoundary name="Channel congestion">
              <ChannelCongestion refreshTick={channelScanTick} />
            </WidgetBoundary>
            <AutoChannel
              onChanged={onChanged}
              onChecked={() => setChannelScanTick((n) => n + 1)}
              simple={simple}
            />
          </section>
        )}

        {tab === "users" && isAdmin && (
          <section className="audit-section">
            <WifiSection devices={devices} onChanged={onChanged} />
          </section>
        )}
      </div>
    </>
  );
}
