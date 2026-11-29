// Small SVG drawings of a device by kind. LEDs follow live state (docs/ui-redesign.md 3.4).
// No per-model photos. Colours come from tokens, so both themes work.
export type ArtKind = "router" | "ap-disc" | "ap-desk" | "switch" | "unknown";
export type ArtState = "online" | "attention" | "offline";
export type DeviceArtState = ArtState | "unmanaged";

// Ceiling/disc only on a clear model-name match, else desk. Word boundaries stop
// part numbers (JioRouter AX6000 "JIDU6801" has "u6") matching.
const ceilingModel =
  /\b(?:eap\d{3}\w*|u6[- ](?:lite|lr|pro|plus|mesh|enterprise)|u7[- ]\w+|nano ?hd|ac[- ]pro|ceiling|disc)\b/i;
export const isCeilingModel = (model = "") => ceilingModel.test(model);

// Picks the drawing from the device role and model words.
export function artKind(role: string | undefined, model = ""): ArtKind {
  if (role === "router") return "router";
  if (role === "switch" || /switch/i.test(model)) return "switch";
  if (role === "ap" || role === "access_point") {
    return isCeilingModel(model) ? "ap-disc" : "ap-desk";
  }
  return "unknown";
}

const stateLabel: Record<DeviceArtState, string> = {
  online: "online",
  attention: "needs you",
  offline: "offline",
  unmanaged: "not managed",
};

export function DeviceArt({
  kind,
  state = "online",
  size = 64,
  traffic = false,
  label,
}: {
  kind: ArtKind;
  state?: DeviceArtState;
  size?: number;
  traffic?: boolean;
  label?: string;
}) {
  const showLeds = state !== "unmanaged";
  const led = `ui-art-led ui-art-led-${state}${traffic && state === "online" ? " ui-art-pulse" : ""}`;
  return (
    <svg
      className={`ui-art${state === "unmanaged" ? " ui-art-unmanaged" : ""}`}
      width={size}
      height={size}
      viewBox="0 0 64 64"
      role="img"
      aria-label={`${label ?? kind.replace("-", " ")}, ${stateLabel[state]}`}
    >
      {kind === "router" && (
        <>
          <rect className="ui-art-body" x="6" y="30" width="52" height="20" rx="6" />
          <path className="ui-art-line" d="M16 30 14 12M48 30l2-18" />
          {showLeds && (
            <>
              <circle className={led} cx="16" cy="40" r="2.4" />
              <circle className="ui-art-led ui-art-led-offline" cx="24" cy="40" r="2.4" />
            </>
          )}
          <rect className="ui-art-port" x="36" y="36" width="5" height="8" rx="1.5" />
          <rect className="ui-art-port" x="44" y="36" width="5" height="8" rx="1.5" />
        </>
      )}
      {kind === "ap-disc" && (
        <>
          <ellipse className="ui-art-body" cx="32" cy="36" rx="25" ry="12" />
          <ellipse className="ui-art-body2" cx="32" cy="32" rx="25" ry="12" />
          {showLeds && <circle className={led} cx="32" cy="32" r="3" />}
        </>
      )}
      {kind === "ap-desk" && (
        <>
          <rect className="ui-art-body" x="12" y="24" width="40" height="26" rx="7" />
          <path className="ui-art-line" d="M22 24V10M42 24V10" />
          {showLeds && <circle className={led} cx="32" cy="38" r="2.6" />}
        </>
      )}
      {kind === "switch" && (
        <>
          <rect className="ui-art-body" x="5" y="26" width="54" height="22" rx="5" />
          {[0, 1, 2, 3, 4, 5].map((i) => (
            <rect
              key={i}
              className="ui-art-port"
              x={11 + i * 8}
              y="34"
              width="5"
              height="7"
              rx="1.2"
            />
          ))}
          {showLeds && <circle className={led} cx="11" cy="30" r="1.8" />}
        </>
      )}
      {kind === "unknown" && (
        <>
          <rect className="ui-art-body" x="10" y="20" width="44" height="28" rx="8" />
          {showLeds && <circle className={led} cx="32" cy="34" r="3" />}
        </>
      )}
    </svg>
  );
}
