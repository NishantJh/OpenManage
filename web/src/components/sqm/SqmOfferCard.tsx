import { useEffect, useState } from "react";
import { Gauge } from "lucide-react";
import type { Device, NetworkState, Role, SqmOfferState } from "../../types";
import { Button, Callout, Card, Disclosure, RefreshButton, StatusPill } from "../ui";
import SqmOfferFlow from "./SqmOfferFlow";
import {
  SQM_OFFER_COPY,
  eligibleSqmRouter,
  fetchSqmGate,
  fetchSqmState,
  isSqmAlreadyOn,
  postSqmCheck,
  postSqmNotNow,
  shouldShowSqmOffer,
  sqmStaleInterface,
} from "./sqmHelpers";
import { navigate } from "../../nav";

export type SqmOfferCardProps = {
  role: Role;
  devices: Device[];
  device?: Device;
  networkState?: NetworkState | null;
  variant?: "home" | "devices" | "device" | "settings";
  onApplied?: () => void;
  initialGateOpen?: boolean;
  initialState?: SqmOfferState | null;
  initialExplainOpen?: boolean;
  initialDetailsOpen?: boolean;
};

export default function SqmOfferCard({
  role,
  devices,
  device,
  networkState,
  variant = "home",
  onApplied,
  initialGateOpen,
  initialState,
  initialExplainOpen = false,
  initialDetailsOpen = false,
}: SqmOfferCardProps) {
  const router = eligibleSqmRouter(role, devices, networkState, device);
  const [gateOpen, setGateOpen] = useState(initialGateOpen ?? false);
  const [state, setState] = useState<SqmOfferState | null>(initialState ?? null);
  const [dismissed, setDismissed] = useState(false);
  const [notNowBusy, setNotNowBusy] = useState(false);
  const [notNowError, setNotNowError] = useState("");
  const [checkError, setCheckError] = useState("");
  const [explainOpen, setExplainOpen] = useState(initialExplainOpen);
  const [flowOpen, setFlowOpen] = useState(false);

  useEffect(() => {
    setDismissed(false);
    setNotNowError("");
  }, [router?.id]);

  // Step 1: check server feature gate only when an eligible online router exists.
  useEffect(() => {
    if (initialGateOpen !== undefined || !router) {
      if (!router && initialGateOpen === undefined) setGateOpen(false);
      return;
    }
    const controller = new AbortController();
    void fetchSqmGate(controller.signal).then((open) => {
      if (!controller.signal.aborted) setGateOpen(open);
    });
    return () => controller.abort();
  }, [router?.id, initialGateOpen]);

  // Step 2: only fetch /api/devices/{id}/sqm when gateOpen is confirmed true.
  useEffect(() => {
    if (initialState !== undefined || !gateOpen || !router) return;
    const controller = new AbortController();
    void fetchSqmState(router.id, controller.signal)
      .then((next) => {
        if (!controller.signal.aborted) setState(next);
      })
      .catch(() => {
        if (!controller.signal.aborted) setState(null);
      });
    return () => controller.abort();
  }, [gateOpen, router?.id, initialState]);

  const visible = shouldShowSqmOffer({
    role,
    gateOpen,
    router,
    networkState,
    state,
    dismissed,
    flowOpen,
    force: variant === "settings",
  });

  if (!visible || !router || !state) return null;

  // SQM is already on: offer the tuner instead of a "Turn on" button that would re-apply
  // the same queue. A queue on the wrong interface is not "on" (isSqmAlreadyOn returns
  // false), so the repair card below still shows.
  if (isSqmAlreadyOn(state)) {
    return (
      <Card
        className={`sqm-offer-card${variant === "devices" ? " sqm-offer-devices" : ""}`}
        icon={<Gauge size={16} aria-hidden="true" />}
        tone="violet"
        title={SQM_OFFER_COPY.title}
        subtitle={`Router · ${router.name}`}
        action={<StatusPill tone="ok">On</StatusPill>}
      >
        <p className="sqm-offer-copy">
          Smooth internet is on. Adjust the speed limit in the tuner.
        </p>
        <div className="sqm-offer-actions">
          {variant === "settings" ? (
            <span className="muted">Use the tuner below.</span>
          ) : (
            <Button
              variant="primary"
              onClick={() => navigate(`/settings/${encodeURIComponent(router.id)}?page=sqm`)}
            >
              Open the tuner
            </Button>
          )}
        </div>
      </Card>
    );
  }

  const stale = sqmStaleInterface(state);

  async function checkAgain() {
    if (!router) return;
    setCheckError("");
    try {
      const next = await postSqmCheck(router.id);
      setState(next);
    } catch (e) {
      setCheckError(e instanceof Error ? e.message : "Could not check router queue status");
      throw e;
    }
  }

  async function handleNotNow() {
    if (!router) return;
    setNotNowBusy(true);
    setNotNowError("");
    try {
      const res = await postSqmNotNow(router.id);
      if (res.not_now) {
        setDismissed(true);
        setState((prev) => (prev ? { ...prev, not_now: true } : prev));
      }
    } catch (e) {
      setNotNowError(e instanceof Error ? e.message : "Could not remember your choice.");
    } finally {
      setNotNowBusy(false);
    }
  }

  return (
    <>
      <Card
        className={`sqm-offer-card${variant === "devices" ? " sqm-offer-devices" : ""}`}
        icon={<Gauge size={16} aria-hidden="true" />}
        tone="violet"
        title={SQM_OFFER_COPY.title}
        subtitle={`Router · ${router.name}`}
        action={<RefreshButton label="Check again" onRefresh={() => checkAgain()} />}
      >
        <p className="sqm-offer-copy">{SQM_OFFER_COPY.body}</p>

        {stale && (
          <Callout tone="warn">
            The existing smart queue is set to <code>{stale.before}</code>, which is not your
            internet interface. Fixing it changes it to <code>{stale.after}</code>.
          </Callout>
        )}
        {checkError && <Callout tone="error">{checkError}</Callout>}
        {notNowError && <Callout tone="error">{notNowError}</Callout>}

        <div className="sqm-offer-actions">
          <Button variant="primary" onClick={() => setFlowOpen(true)}>
            {stale ? "Fix" : SQM_OFFER_COPY.turnOnLabel}
          </Button>
          {variant !== "settings" && (
            <Button
              variant="secondary"
              busy={notNowBusy}
              disabled={notNowBusy}
              onClick={() => void handleNotNow()}
            >
              {SQM_OFFER_COPY.notNowLabel}
            </Button>
          )}
          <Button
            variant="ghost"
            ariaExpanded={explainOpen}
            onClick={() => setExplainOpen((v) => !v)}
          >
            {SQM_OFFER_COPY.whatDoesThisDoLabel}
          </Button>
        </div>

        {explainOpen && (
          <div className="sqm-offer-explain">
            <p>
              Large downloads can fill up your router&apos;s queue, causing video calls to stutter
              and games to spike in delay. Setting a smooth limit leaves breathing room so smaller
              interactive traffic goes first.
            </p>
            <p className="muted">
              Nothing goes onto your phone or PC, and you review every setting before turning it on.
            </p>
            <Disclosure title="Details" open={initialDetailsOpen}>
              <p className="sqm-details-intro">Technical details (SQM with cake on OpenWrt):</p>
              <ul className="sqm-details-list">
                <li>
                  Uses SQM with <code>cake</code> (<code>piece_of_cake.qos</code>) on{" "}
                  <code>{state.plan.interface || "your WAN port"}</code>.
                </li>
                <li>
                  Sets download and upload caps at 90% of measured speed (85% when speed test runs
                  vary by more than 10%).
                </li>
                <li>
                  Accounts for 44-byte framing overhead (about 1–3% speed cost) and turns off flow
                  offloading so traffic passes through the shaper.
                </li>
                <li>
                  Installs <code>sqm-scripts</code> and <code>kmod-sched-cake</code> if missing.
                </li>
              </ul>
            </Disclosure>
          </div>
        )}
      </Card>

      {flowOpen && (
        <SqmOfferFlow
          router={router}
          initialState={state}
          initialDetailsOpen={initialDetailsOpen}
          onApplied={(next) => {
            setState(next);
            onApplied?.();
          }}
          onClose={() => {
            setFlowOpen(false);
            if (initialState === undefined && router) {
              void fetchSqmState(router.id)
                .then(setState)
                .catch(() => {});
            }
          }}
        />
      )}
    </>
  );
}
