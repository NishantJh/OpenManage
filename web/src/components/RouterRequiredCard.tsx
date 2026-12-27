import { useState } from "react";
import { navigate } from "../nav";
import {
  AP_ONLY_REASON_ITEMS,
  AP_WORKS_SUMMARY,
  capabilityFor,
  type ApOnlyReasonItem,
} from "../networkMode";
import type { Role, RouterCapabilityAction } from "../types";
import { DeviceArt, GuidedCard } from "./ui";
import { usePlain } from "../useUIPrefs";

// Exported for pure unit verification of deduplicated Expert reasons (rule (k) layout guard).
export function otherApOnlyReasons(
  action: RouterCapabilityAction,
  displayReason: string,
  excludeId?: string,
): ApOnlyReasonItem[] {
  return AP_ONLY_REASON_ITEMS.filter(
    (item) =>
      item.id !== excludeId &&
      (excludeId ? true : item.action !== action) &&
      item.reason !== displayReason,
  );
}

// Greyed placeholder card shown when a capability requires a managed OpenWrt router or DHCP host (AO1).
// Never rendered while network_mode === "router" unless a feature explicitly calls it for missing DHCP.
export default function RouterRequiredCard({
  action,
  title,
  reason,
  excludeReasonId,
  role,
  onAddRouter,
  secondary,
  primaryVariant = "primary",
  className = "",
}: {
  action: RouterCapabilityAction;
  title?: string;
  reason?: string;
  excludeReasonId?: string;
  role?: Role;
  onAddRouter?: () => void;
  secondary?: { label: string; onClick: () => void };
  primaryVariant?: "primary" | "secondary";
  className?: string;
}) {
  const plain = usePlain();
  const [whyOpen, setWhyOpen] = useState(false);
  const cap = capabilityFor(action);
  const heading = title ?? cap.feature;
  const bodyReason = reason ?? cap.reason;
  const canAdd = role !== "readonly";
  const handleAdd = onAddRouter ?? (() => navigate("/devices"));
  const requirementText =
    cap.requires === "dhcp"
      ? "Requires a managed device acting as DHCP host"
      : "Requires an enrolled router device running OpenWrt";
  const otherReasons = otherApOnlyReasons(action, bodyReason, excludeReasonId);

  const extra = plain ? (
    whyOpen ? (
      <div className="ap-only-why">
        <p className="muted">
          OpenManage shows access-point-only pages until your network has a managed OpenWrt router.{" "}
          {AP_WORKS_SUMMARY}
        </p>
      </div>
    ) : undefined
  ) : (
    <div className="ap-only-expert-reasons">
      <p className="muted">
        Requirement: <b>{requirementText}</b>.
      </p>
      <ul className="ap-only-reason-list">
        {otherReasons.map((item) => (
          <li key={item.id}>
            <b>{item.feature}:</b> {item.reason}
          </li>
        ))}
      </ul>
    </div>
  );

  const secondaryAction =
    secondary ??
    (plain
      ? {
          label: whyOpen ? "Hide explanation" : "Why?",
          ariaExpanded: whyOpen,
          onClick: () => setWhyOpen((open) => !open),
        }
      : undefined);

  return (
    <div className={className ? `router-required-wrap ${className}` : "router-required-wrap"}>
      <GuidedCard
        tone="muted"
        ariaLabel={heading}
        label={() => "Needs an OpenWrt router"}
        items={[
          {
            id: action,
            title: heading,
            body: <p>{bodyReason}</p>,
            primary: canAdd
              ? {
                  label: "Add an OpenWrt router",
                  variant: primaryVariant,
                  onClick: handleAdd,
                }
              : undefined,
            secondary: secondaryAction,
            extra,
            art: (
              <DeviceArt
                kind="router"
                state="unmanaged"
                size={88}
                label="Main router, not managed"
              />
            ),
          },
        ]}
      />
    </div>
  );
}
