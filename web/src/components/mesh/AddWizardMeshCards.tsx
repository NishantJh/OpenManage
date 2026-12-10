import {
  Button,
  Callout,
  Card,
  Disclosure,
  Field,
  RadioChoiceGroup,
  Skeleton,
  TextInput,
} from "../ui";
import type { Device, Role } from "../../types";
import SetupPreview from "../SetupPreview";
import RoamingProfile from "../RoamingProfile";
import LinkByWifiCard from "./LinkByWifiCard";
import {
  formatGroupSummary,
  hasWpadBlocker,
  plainStepSentence,
  splitPlanWarnings,
  type MeshGroupCommitResponse,
  type MeshGroupList,
  type MeshGroupPlan,
  type MeshGroupStep,
  type PartnerAPOption,
} from "./meshGroupTypes";

export function MeshJoinCard({
  list,
  selection,
  cablePresent = false,
  onSelect,
  onSkip,
  onContinue,
}: {
  list: MeshGroupList;
  cablePresent?: boolean;
  selection: string;
  onSelect: (value: string) => void;
  onSkip: () => void;
  onContinue: () => void;
}) {
  const options = [
    {
      value: "none",
      title: "No, just add it",
      description: cablePresent
        ? "Recommended. A cabled access point does not need a mesh."
        : "Finish adding without joining a mesh group.",
    },
    ...list.groups.map((g) => ({
      value: g.id,
      title: `Join ${g.name}`,
      description: formatGroupSummary(g),
    })),
    ...(list.can_start_new
      ? [
          {
            value: "new",
            title: "Start a new mesh",
            description: "Link this access point over Wi-Fi to one you already manage.",
          },
        ]
      : []),
  ];

  return (
    <div className="mesh-step-wrap">
      <h1 className="mesh-step-title">Join a mesh?</h1>
      <p className="muted mesh-step-sub">
        Optional. A mesh links access points to each other over Wi-Fi, for rooms a cable cannot
        reach.
      </p>
      <section className="ui-card mesh-step-card">
        {cablePresent && (
          <Callout tone="info">
            This access point is cabled, so it does not need a mesh. Roaming between rooms works
            anyway: use the same Wi-Fi name on every access point and turn on fast roaming under
            Wi-Fi, Roaming.
          </Callout>
        )}
        <RadioChoiceGroup
          legend="Mesh group"
          name="mesh-group-choice"
          value={selection}
          onChange={onSelect}
          options={options}
        />
        <div className="mesh-step-actions">
          <Button variant="secondary" onClick={onSkip}>
            Skip
          </Button>
          <Button variant="primary" onClick={onContinue}>
            Continue
          </Button>
        </div>
      </section>
    </div>
  );
}

export function MeshBackhaulCard({
  groupLabel,
  backhaul,
  cablePresent,
  busy,
  primaryLabel,
  onChange,
  onBack,
  onContinue,
}: {
  groupLabel: string;
  backhaul: "wired" | "wifi";
  cablePresent: boolean;
  busy: boolean;
  primaryLabel: string;
  onChange: (value: "wired" | "wifi") => void;
  onBack: () => void;
  onContinue: () => void;
}) {
  return (
    <div className="mesh-step-wrap">
      <h1 className="mesh-step-title">How is it connected?</h1>
      <p className="muted mesh-step-sub">{groupLabel}</p>
      <section className="ui-card mesh-step-card">
        <RadioChoiceGroup
          legend="Connection type"
          name="mesh-backhaul-choice"
          value={backhaul}
          onChange={onChange}
          disabled={busy}
          options={[
            {
              value: "wired",
              title: "By cable (best)",
              description: "Ethernet cable to your router or switch for full speed.",
              badge: "Recommended",
            },
            {
              value: "wifi",
              title: cablePresent ? "Cable now, Wi-Fi later" : "By Wi-Fi",
              description: cablePresent
                ? "Use a cable if you can. Wi-Fi uses half the speed per hop. The unplug step comes after the link is tested."
                : "Use a cable if you can. Wi-Fi uses half the speed per hop. No cable? Pick No cable at the link step; one access point must stay cabled.",
            },
          ]}
        />
        <div className="mesh-step-actions">
          <Button variant="secondary" disabled={busy} onClick={onBack}>
            Back
          </Button>
          <Button variant="primary" busy={busy} onClick={onContinue}>
            {primaryLabel}
          </Button>
        </div>
      </section>
    </div>
  );
}

export function MeshPartnerCard({
  partners,
  partnerId,
  groupName,
  defaultName,
  busy,
  onPartnerChange,
  onGroupNameChange,
  onBack,
  onContinue,
}: {
  partners: PartnerAPOption[];
  partnerId: string;
  groupName: string;
  defaultName: string;
  busy: boolean;
  onPartnerChange: (id: string) => void;
  onGroupNameChange: (name: string) => void;
  onBack: () => void;
  onContinue: () => void;
}) {
  return (
    <div className="mesh-step-wrap">
      <h1 className="mesh-step-title">Pick the first device</h1>
      <p className="muted mesh-step-sub">
        Choose an existing device with Wi-Fi radios to start this mesh with, and name the group.
      </p>
      <section className="ui-card mesh-step-card">
        {partners.length === 0 ? (
          <Callout tone="warn">
            No other device with Wi-Fi radios is available yet. Add another one first.
          </Callout>
        ) : (
          <RadioChoiceGroup
            legend="Existing device"
            name="mesh-partner-choice"
            value={partnerId}
            onChange={onPartnerChange}
            disabled={busy}
            options={partners.map((ap) => ({
              value: ap.id,
              title: ap.name,
              description: ap.roomName ? `Room: ${ap.roomName} · ${ap.address}` : ap.address,
            }))}
          />
        )}
        <Field label="Mesh name" help="Up to 64 characters. Shown on your Wi-Fi and mesh cards.">
          <TextInput
            value={groupName}
            onChange={onGroupNameChange}
            maxLength={64}
            placeholder={defaultName || "Home Wi-Fi"}
            disabled={busy}
          />
        </Field>
        <div className="mesh-step-actions">
          <Button variant="secondary" disabled={busy} onClick={onBack}>
            Back
          </Button>
          <Button
            variant="primary"
            busy={busy}
            disabled={!partnerId || !groupName.trim() || busy}
            onClick={onContinue}
          >
            See the plan
          </Button>
        </div>
      </section>
    </div>
  );
}

export function MeshPlanCard({
  plan,
  groupName,
  backhaul,
  simple,
  loading,
  busy,
  error,
  onRetry,
  onBack,
  onCommit,
}: {
  plan: MeshGroupPlan | null;
  groupName: string;
  backhaul: "wired" | "wifi";
  simple: boolean;
  loading: boolean;
  busy: boolean;
  error: string;
  onRetry: () => void;
  onBack: () => void;
  onCommit: () => void;
}) {
  const { visible: visibleWarnings, technical: technicalWarnings } = splitPlanWarnings(
    plan?.warnings ?? [],
  );
  const wpadBlocked = hasWpadBlocker(plan?.blockers ?? []);
  const canCommit = Boolean(plan && plan.ready && plan.blockers.length === 0 && !busy && !loading);

  return (
    <div className="mesh-step-wrap">
      <h1 className="mesh-step-title">Review the mesh plan</h1>
      <p className="muted mesh-step-sub">
        Group: {plan?.group_name || groupName} ·{" "}
        {backhaul === "wifi" ? "By Wi-Fi (cable first)" : "By cable"}
      </p>
      <section className="ui-card mesh-step-card">
        {loading && !plan ? (
          <Skeleton rows={4} label="Building mesh plan" />
        ) : (
          <>
            {error && (
              <Callout tone="error">
                <div>{error}</div>
                {!plan && (
                  <div className="mesh-retry-row">
                    <Button variant="secondary" size="sm" onClick={onRetry}>
                      Retry
                    </Button>
                  </div>
                )}
              </Callout>
            )}
            {plan && (
              <>
                {plan.blockers.map((b) => (
                  <Callout key={b} tone="error" title="Cannot save yet">
                    {b}
                    {wpadBlocked && !/swap/i.test(b)
                      ? " Link by Wi-Fi updates the Wi-Fi software on the access point that differs for you; nothing to choose."
                      : ""}
                  </Callout>
                ))}
                {visibleWarnings.map((w) => (
                  <Callout key={w} tone={/halved|slower/i.test(w) ? "warn" : "info"}>
                    {w}
                  </Callout>
                ))}
                <ol className="mesh-plan-steps">
                  {plan.steps.map((s, idx) => (
                    <li key={s.step} className="mesh-plan-step">
                      <span className="mesh-plan-num">{idx + 1}</span>
                      <div className="mesh-plan-text">
                        <b>{s.label}</b>
                        <span>{plainStepSentence(s)}</span>
                      </div>
                    </li>
                  ))}
                </ol>
                <Disclosure title="Details">
                  <div className="mesh-details-list">
                    {plan.steps.map((s) => (
                      <p key={s.step}>{s.detail}</p>
                    ))}
                    {technicalWarnings.map((w) => (
                      <p key={w}>{w}</p>
                    ))}
                  </div>
                </Disclosure>
                {!simple && (
                  <Disclosure title="More choices" open>
                    <div className="mesh-details-list">
                      {plan.steps.map((s) => (
                        <div key={s.step} className="mesh-expert-step">
                          <b>{s.label}</b>
                          <code>{s.preview_route}</code>
                        </div>
                      ))}
                    </div>
                  </Disclosure>
                )}
                <p className="muted mesh-reassure">
                  Nothing changes on your devices until you run each next step.
                </p>
              </>
            )}
          </>
        )}
        <div className="mesh-step-actions">
          <Button variant="secondary" disabled={busy} onClick={onBack}>
            Back
          </Button>
          <Button variant="primary" busy={busy} disabled={!canCommit} onClick={onCommit}>
            Save and continue
          </Button>
        </div>
      </section>
    </div>
  );
}

export function MeshDoneCard({
  deviceName,
  commitResult,
  backhaul,
  nextIndex,
  onFinishLater,
  onStartStep,
}: {
  deviceName: string;
  commitResult: MeshGroupCommitResponse;
  backhaul: "wired" | "wifi";
  nextIndex: number;
  onFinishLater: () => void;
  onStartStep: (index: number) => void;
}) {
  const safeIndex = Math.min(nextIndex, Math.max(0, commitResult.steps.length - 1));
  const nextStep: MeshGroupStep | undefined = commitResult.steps[safeIndex];
  const backhaulLabel = backhaul === "wifi" ? "By Wi-Fi" : "By cable";

  return (
    <div className="mesh-step-wrap">
      <h1 className="mesh-step-title">
        Saved. Next: {nextStep?.label ?? "Set up this access point"}
      </h1>
      <p className="muted mesh-step-sub">
        Your mesh choice is saved. Run each step below in order, or finish later from Home.
      </p>
      <section className="ui-card mesh-step-card">
        <Callout tone="ok" title="Mesh group saved">
          {deviceName} is queued in {commitResult.group_name} ({backhaulLabel}).
        </Callout>
        <ol className="mesh-plan-steps">
          {commitResult.steps.map((s, idx) => (
            <li key={s.step} className="mesh-plan-step">
              <span className="mesh-plan-num">{idx + 1}</span>
              <div className="mesh-plan-text">
                <b>{s.label}</b>
                <span>
                  {idx === safeIndex ? "Next step. " : ""}
                  {plainStepSentence(s)}
                </span>
              </div>
            </li>
          ))}
        </ol>
        <div className="mesh-step-actions">
          <Button variant="secondary" onClick={onFinishLater}>
            Finish later
          </Button>
          {nextStep && (
            <Button variant="primary" onClick={() => onStartStep(safeIndex)}>
              Start: {nextStep.label}
            </Button>
          )}
        </div>
      </section>
    </div>
  );
}

export function MeshHandoffView({
  device,
  steps,
  stepIndex,
  role,
  simple,
  finishLabel,
  onBackToSummary,
  onNextStep,
  onFinish,
}: {
  device: Device;
  steps: MeshGroupStep[];
  stepIndex: number;
  role: Role;
  simple: boolean;
  finishLabel: string;
  onBackToSummary: () => void;
  onNextStep: () => void;
  onFinish: () => void;
}) {
  const current = steps[stepIndex];
  const next = steps[stepIndex + 1];
  if (!current) return null;

  return (
    <div className="mesh-step-wrap">
      <div className="mesh-handoff-bar">
        <Button variant="secondary" size="sm" onClick={onBackToSummary}>
          Back to mesh summary
        </Button>
        {next ? (
          <Button variant="secondary" size="sm" onClick={onNextStep}>
            Next: {next.label}
          </Button>
        ) : (
          <Button variant="primary" size="sm" onClick={onFinish}>
            {finishLabel}
          </Button>
        )}
      </div>
      {current.step === "ap_setup" && (
        <Card
          title="Set up this access point"
          subtitle="Review the settings OpenManage will copy from your network."
        >
          <SetupPreview
            device={device}
            inline
            simple={simple}
            onDone={next ? onNextStep : onFinish}
          />
        </Card>
      )}
      {current.step === "roaming_profile" && (
        <Card
          title="Turn on fast roaming"
          subtitle="Apply the shared roaming profile across your access points."
        >
          <RoamingProfile />
        </Card>
      )}
      {current.step === "link_by_wifi" && <LinkByWifiCard role={role} simple={simple} />}
    </div>
  );
}
