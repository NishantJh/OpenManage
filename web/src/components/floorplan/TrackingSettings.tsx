import { Settings } from "lucide-react";
import { Field, Menu, Segmented, Select, Toggle } from "../ui";
import { focusAttr } from "../../focus";
import type { MonitoringSettings } from "../../types";
import { keepChoices, pollChoices } from "./geometry";

// Tracking state for everyone; admins change it (on/off, poll interval, roam history) in a popover.
export default function TrackingSettings({
  tracking,
  isAdmin,
  settings,
  trackBusy,
  saveTracking,
}: {
  tracking: boolean;
  isAdmin: boolean;
  settings: MonitoringSettings | null;
  trackBusy: boolean;
  saveTracking: (enabled: boolean, interval: number, keepDays?: number) => Promise<void>;
}) {
  if (!isAdmin)
    return <span className="fp-track-state">{tracking ? "Tracking devices" : "Tracking off"}</span>;
  return (
    <span {...focusAttr("tracking")}>
      <Menu
        label="Tracking settings"
        icon={<Settings size={14} />}
        align="start"
        items={[]}
        footer={
          <div className="fp-track-pop">
            <Toggle
              label={tracking ? "Tracking devices" : "Tracking off"}
              checked={tracking}
              disabled={!settings || trackBusy}
              onChange={(next) =>
                settings && void saveTracking(next, settings.client_poll_interval_seconds)
              }
            />
            {settings && tracking && (
              <Segmented
                label="Poll interval"
                value={String(settings.client_poll_interval_seconds)}
                onChange={(v) => void saveTracking(true, Number(v))}
                options={pollChoices.map(([s, l]) => ({ value: String(s), label: l }))}
              />
            )}
            {settings && tracking && (
              <Field
                label="Keep roam history"
                help="How long roam history is kept before it is deleted."
              >
                <Select
                  size="sm"
                  value={String(settings.roam_history_days)}
                  disabled={trackBusy}
                  onChange={(v) =>
                    void saveTracking(true, settings.client_poll_interval_seconds, Number(v))
                  }
                  options={[
                    ...(keepChoices.some(([d]) => d === settings.roam_history_days)
                      ? []
                      : [
                          {
                            value: String(settings.roam_history_days),
                            label: settings.roam_history_days + " days",
                          },
                        ]),
                    ...keepChoices.map(([d, l]) => ({ value: String(d), label: l })),
                  ]}
                />
              </Field>
            )}
          </div>
        }
      />
    </span>
  );
}
