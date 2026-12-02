import { useState } from "react";
import { COMMON_ZONES } from "../../timezone";
import { Button, Callout, Checkbox, Disclosure, Field, Select, TextInput } from "../ui";

export default function RouterSetupStep4Network({
  simple,
  hasRadios,
  adoptHasWifi,
  existingSsids,
  deviceName,
  onDeviceNameChange,
  address,
  onAddressChange,
  lanNetmask,
  onLanNetmaskChange,
  dhcpStart,
  onDhcpStartChange,
  dhcpLimit,
  onDhcpLimitChange,
  zoneName,
  onTimezonePick,
  country,
  onCountryChange,
  ssid,
  onSsidChange,
  wifiPassphrase,
  onWifiPassphraseChange,
  sqmChosen,
  onSqmChosenChange,
  busy,
  error,
  onBack,
  onPreview,
}: {
  simple: boolean;
  hasRadios: boolean;
  adoptHasWifi: boolean;
  existingSsids: string[];
  deviceName: string;
  onDeviceNameChange: (v: string) => void;
  address: string;
  onAddressChange: (v: string) => void;
  lanNetmask: string;
  onLanNetmaskChange: (v: string) => void;
  dhcpStart: string;
  onDhcpStartChange: (v: string) => void;
  dhcpLimit: string;
  onDhcpLimitChange: (v: string) => void;
  zoneName: string;
  onTimezonePick: (zoneId: string, posix: string) => void;
  country: string;
  onCountryChange: (v: string) => void;
  ssid: string;
  onSsidChange: (v: string) => void;
  wifiPassphrase: string;
  onWifiPassphraseChange: (v: string) => void;
  sqmChosen: boolean;
  onSqmChosenChange: (v: boolean) => void;
  busy: boolean;
  error: string;
  onBack: () => void;
  onPreview: () => void;
}) {
  const [moreOpen, setMoreOpen] = useState(!simple);
  const [touched, setTouched] = useState(false);

  const needWifiInputs = hasRadios && !adoptHasWifi;
  const badCountry = needWifiInputs && touched && !/^[A-Za-z]{2}$/.test(country.trim());
  const badSsid = needWifiInputs && touched && !ssid.trim();
  const badPass =
    needWifiInputs &&
    wifiPassphrase.length > 0 &&
    (wifiPassphrase.length < 8 ||
      wifiPassphrase.length > 63 ||
      /[^\x20-\x7e]/.test(wifiPassphrase));
  const badName = touched && !deviceName.trim();
  const badAddr = touched && !address.trim();

  function handleNext() {
    setTouched(true);
    if (!deviceName.trim() || !address.trim()) return;
    if (needWifiInputs && (!/^[A-Za-z]{2}$/.test(country.trim()) || !ssid.trim() || badPass)) {
      return;
    }
    onPreview();
  }

  return (
    <div className="router-setup-step">
      <div className="ui-controls-row">
        <TextInput
          label="Router name"
          required
          invalid={badName}
          value={deviceName}
          onChange={onDeviceNameChange}
          help={badName ? "Enter a host name for this router." : "Shown across OpenManage."}
        />
        <TextInput
          label="Home network address (LAN)"
          required
          invalid={badAddr}
          value={address}
          onChange={onAddressChange}
          placeholder="192.168.1.1"
          help={badAddr ? "Enter a private IPv4 address." : "From your IPAM address plan."}
        />
      </div>

      {!hasRadios && (
        <Callout tone="info">
          This router has no Wi-Fi radios, so wireless network settings are skipped.
        </Callout>
      )}

      {hasRadios && adoptHasWifi && (
        <Callout tone="info" title="Existing Wi-Fi kept">
          Keeping your active Wi-Fi networks ({existingSsids.join(", ")}). Setup never overwrites
          working names or passwords.
        </Callout>
      )}

      {needWifiInputs && (
        <div className="router-setup-box">
          <h3>Wi-Fi</h3>
          <div className="ui-controls-row">
            <TextInput
              label="Country code"
              required
              maxLength={2}
              invalid={badCountry}
              value={country}
              placeholder="GB"
              onChange={onCountryChange}
              help={
                badCountry
                  ? "Use a two-letter country code like GB or US."
                  : "Sets legal radio power and channels."
              }
            />
            <TextInput
              label="Wi-Fi name"
              required
              invalid={badSsid}
              value={ssid}
              placeholder="HomeWiFi"
              onChange={onSsidChange}
              help={badSsid ? "Enter a Wi-Fi network name." : "What phones and laptops join."}
            />
          </div>
          <Field
            label="Wi-Fi password (optional)"
            help={
              badPass
                ? "Must be 8 to 63 printable characters, or leave empty to generate one."
                : "Leave blank to let OpenManage make a strong password and show it once."
            }
          >
            <TextInput
              type="password"
              autoComplete="new-password"
              invalid={badPass}
              value={wifiPassphrase}
              onChange={onWifiPassphraseChange}
            />
          </Field>
        </div>
      )}

      <Disclosure title="More choices" open={moreOpen} onToggle={setMoreOpen}>
        <div className="ui-stack">
          <div className="ui-controls-row">
            <TextInput
              label="Subnet mask"
              value={lanNetmask}
              onChange={onLanNetmaskChange}
              placeholder="255.255.255.0"
            />
            <TextInput
              label="First address handed out"
              value={dhcpStart}
              onChange={onDhcpStartChange}
              placeholder="100"
            />
            <TextInput
              label="Addresses handed out"
              value={dhcpLimit}
              onChange={onDhcpLimitChange}
              placeholder="150"
            />
          </div>
          <Select
            label="Time zone"
            value={zoneName}
            onChange={(nextId) => {
              const match = COMMON_ZONES.find((z) => z.id === nextId);
              onTimezonePick(nextId, match?.posix ?? "UTC0");
            }}
            options={COMMON_ZONES.map((z) => ({ value: z.id, label: `${z.label} (${z.id})` }))}
          />
          <Checkbox
            checked={sqmChosen}
            onChange={onSqmChosenChange}
            label="Keep flow offloading off for speed shaping (SQM)"
            help="Leave unticked for maximum throughput unless you plan to enable Smooth internet later."
          />
        </div>
      </Disclosure>

      {error && <Callout tone="error">{error}</Callout>}

      <div className="modal-actions">
        <Button onClick={onBack}>Back</Button>
        <Button variant="primary" busy={busy} onClick={handleNext}>
          See the preview
        </Button>
      </div>
    </div>
  );
}
