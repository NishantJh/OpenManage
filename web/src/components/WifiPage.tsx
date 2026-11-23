import { useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import type { Device, RoamingReport, Role } from "../types";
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
import { Callout, Tabs, WidgetBoundary } from "./ui";

type Tab = "networks" | "clients" | "roaming" | "channels";

const tabs: { key: Tab; label: string }[] = [
  { key: "networks", label: "Networks" },
  { key: "clients", label: "Clients" },
  { key: "roaming", label: "Roaming" },
  { key: "channels", label: "Channels" },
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
  simple = false,
}: {
  devices: Device[];
  role: Role;
  onChanged: () => void;
  simple?: boolean;
}) {
  const [tab, setTab] = useState<Tab>(tabFromURL);
  const [autoFixTick, setAutoFixTick] = useState(0);
  const checksRef = useRef<HTMLDetailsElement>(null);
  const [report, setReport] = useState<RoamingReport | null>(null),
    [reportError, setReportError] = useState(""),
    [reportLoading, setReportLoading] = useState(true);
  const isAdmin = role === "admin",
    canWrite = isAdmin || role === "operator";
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
          items={tabs.map((t) => ({ ...t, href: "/wifi?tab=" + t.key }))}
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
            <WifiSnapshotNotice
              report={report}
              devices={devices}
              onCaptured={() => void loadReport()}
            />
            {isAdmin && (
              <WifiSuggestions
                report={report}
                onOpenRoaming={() => changeTab("roaming")}
                onAutoFixRoaming={() => {
                  setAutoFixTick((n) => n + 1);
                  changeTab("roaming");
                }}
                onOpenChecks={() => {
                  if (checksRef.current) {
                    checksRef.current.open = true;
                    checksRef.current.scrollIntoView({ block: "start" });
                  }
                }}
              />
            )}
            <div className="ui-home-split wifi-split">
              <div className="ui-device-col">
                <WifiNetworks
                  isAdmin={isAdmin}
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
                  <WifiAccessPoints devices={devices} report={report} />
                </div>
              )}
            </div>
            {isAdmin ? (
              <>
                <details className="table-card plan-details" ref={checksRef}>
                  <summary className="table-meta">
                    <span className="plan-details-title">Best-practice checks</span>
                    <span className="plan-details-hint">
                      <span className="plan-details-copy">
                        Risky or unusual settings. Simple problems have a Fix button with a preview.
                      </span>
                    </span>
                  </summary>
                  <BestPractice onChanged={onChanged} />
                </details>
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
                    </a>{" "}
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
                  </p>
                </div>
                <WifiSection devices={devices} onChanged={onChanged} />
              </>
            ) : (
              <Callout tone="info">
                Advanced Wi-Fi settings are available to administrators.
              </Callout>
            )}
            {canWrite && <WifiScore />}
          </>
        )}

        {tab === "clients" && <WifiClients devices={devices} />}

        {tab === "roaming" && (
          <>
            {/* The advisor's one primary action leads the tab (audit P9); the sections below
                are the evidence. */}
            <Section
              title="Roaming advisor"
              desc="Where devices cling to a weak access point, bounce between two, or where the Wi-Fi is weak or crowded. This only suggests."
            >
              <WidgetBoundary name="Roaming advisor">
                <WifiAdvisor
                  role={role}
                  simple={simple}
                  autoFixTrigger={autoFixTick}
                  onAutoFixTriggered={() => setAutoFixTick(0)}
                />
              </WidgetBoundary>
            </Section>
            <Section
              title="Steering and 802.11k neighbour sharing"
              desc="Share 802.11k neighbour reports across access points (nrsyncd) and guide roaming with usteer. Observe-only and soft hints by default; hard disconnect is opt-in."
            >
              <WidgetBoundary name="Steering and 802.11k neighbour sharing">
                <WifiUsteerCard role={role} onChanged={onChanged} />
              </WidgetBoundary>
            </Section>
            <Section
              title="Roaming check"
              desc="Do all access points offer the same Wi-Fi, so phones can move between them? This only checks. Nothing is changed."
            >
              {isAdmin ? (
                <WidgetBoundary name="Roaming check">
                  <WifiRoaming
                    report={report}
                    error={reportError}
                    loading={reportLoading}
                    onRefresh={() => void loadReport(true)}
                    onExclude={(ssid, next) => void excludeNetwork(ssid, next)}
                  />
                </WidgetBoundary>
              ) : (
                <Callout tone="info">The roaming check is available to administrators.</Callout>
              )}
            </Section>
            {isAdmin && (
              <Section
                title="Roaming profile"
                desc="Turn on the standard roaming helpers for one network on all access points at once, with a backup and one-click undo."
              >
                <WidgetBoundary name="Roaming profile">
                  <RoamingProfile onChanged={onChanged} />
                </WidgetBoundary>
              </Section>
            )}
            {isAdmin && (
              <Section
                title="Learned roaming settings"
                desc="Waits until enough roaming data is collected, then suggests turning on fast roaming and later shows whether it helped. This only suggests."
              >
                <WidgetBoundary name="Learned roaming settings">
                  <LearnedRoaming />
                </WidgetBoundary>
              </Section>
            )}
          </>
        )}

        {tab === "channels" && (
          <Section
            title="Auto channel"
            desc="Optional, off by default. Re-picks 5 GHz and 6 GHz channels every hour by congestion, with a 60 second rollback on every change."
          >
            <AutoChannel onChanged={onChanged} />
          </Section>
        )}
      </div>
    </>
  );
}
