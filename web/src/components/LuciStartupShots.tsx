// Drawn illustrations of the OpenWrt web page (LuCI) for newbies: where System > Startup >
// Local Startup is, and where the pasted lines go (above "exit 0"). They are simplified
// drawings, not captures of a real device, so the menu can differ a little by version.

const BG = "#f4f5f7";
const INK = "#1f2933";
const MUTED = "#6b7785";
const ACCENT = "#e5484d";

function Frame({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <figure className="luci-shot">
      <svg
        viewBox="0 0 480 270"
        role="img"
        aria-label={label}
        width="100%"
        style={{ maxWidth: 480, border: "1px solid #c9d0d8", borderRadius: 8, background: BG }}
      >
        {children}
      </svg>
      <figcaption className="muted">{label}</figcaption>
    </figure>
  );
}

function Marker({ x, y, n }: { x: number; y: number; n: number }) {
  return (
    <g>
      <circle cx={x} cy={y} r={11} fill={ACCENT} />
      <text x={x} y={y + 4} textAnchor="middle" fontSize="12" fontWeight="700" fill="#fff">
        {n}
      </text>
    </g>
  );
}

export function LuciMenuShot() {
  return (
    <Frame label="1. Click System, then Startup. 2. Click the Local Startup tab.">
      <rect x="0" y="0" width="480" height="28" fill="#2d3640" />
      <text x="12" y="19" fontSize="12" fill="#fff">
        OpenWrt · http://192.168.1.1
      </text>
      {["Status", "System", "Network"].map((t, i) => (
        <text
          key={t}
          x={16 + i * 78}
          y={52}
          fontSize="13"
          fontWeight={t === "System" ? 700 : 400}
          fill={INK}
        >
          {t}
        </text>
      ))}
      <rect x="86" y="58" width="150" height="98" rx="4" fill="#fff" stroke="#c9d0d8" />
      {["Administration", "Software", "Startup", "Scheduled Tasks", "Reboot"].map((t, i) => (
        <g key={t}>
          {t === "Startup" && (
            <rect x="88" y={63 + i * 18} width="146" height="17" fill="#ffe3e3" />
          )}
          <text
            x="96"
            y={76 + i * 18}
            fontSize="12"
            fill={INK}
            fontWeight={t === "Startup" ? 700 : 400}
          >
            {t}
          </text>
        </g>
      ))}
      <Marker x={64} y={48} n={1} />
      <Marker x={250} y={112} n={1} />
      <rect x="260" y="120" width="200" height="22" fill="#fff" stroke="#c9d0d8" />
      <text x="270" y="135" fontSize="11" fill={MUTED}>
        Initscripts Startup Scripts Local Startup
      </text>
      <rect x="388" y="120" width="72" height="22" fill="#ffe3e3" stroke={ACCENT} />
      <text x="396" y="135" fontSize="11" fontWeight="700" fill={INK}>
        Local Startup
      </text>
      <Marker x={474} y={131} n={2} />
    </Frame>
  );
}

export function LuciPasteShot() {
  return (
    <Frame label="3. Paste into the box, in the empty space ABOVE the line exit 0. 4. Click Submit.">
      <rect x="0" y="0" width="480" height="28" fill="#2d3640" />
      <text x="12" y="19" fontSize="12" fill="#fff">
        System · Startup · Local Startup
      </text>
      <text x="16" y="52" fontSize="11" fill={MUTED}>
        This is the content of /etc/rc.local. Commands here run at every start.
      </text>
      <rect x="16" y="60" width="448" height="140" fill="#fff" stroke="#9aa5b1" />
      <text x="24" y="78" fontSize="11" fill={MUTED} fontFamily="monospace">
        # Put your custom commands here that should be executed once
      </text>
      <text x="24" y="92" fontSize="11" fill={MUTED} fontFamily="monospace">
        # the system init finished. By default this file does nothing.
      </text>
      <rect
        x="20"
        y="102"
        width="440"
        height="40"
        fill="#fff0f0"
        stroke={ACCENT}
        strokeDasharray="5 3"
      />
      <text x="30" y="126" fontSize="12" fontWeight="700" fill={ACCENT}>
        PASTE YOUR LINES HERE (above exit 0)
      </text>
      <text x="24" y="168" fontSize="12" fill={INK} fontFamily="monospace" fontWeight="700">
        exit 0
      </text>
      <Marker x={474} y={122} n={3} />
      <rect x="388" y="212" width="76" height="26" rx="4" fill="#2d6cdf" />
      <text x="426" y="229" textAnchor="middle" fontSize="12" fontWeight="700" fill="#fff">
        Submit
      </text>
      <Marker x={374} y={225} n={4} />
    </Frame>
  );
}

export function LuciStartupShots() {
  return (
    <div className="luci-shots">
      <LuciMenuShot />
      <LuciPasteShot />
      <p className="muted">
        Drawings of the device web page. Your version may look a little different; the names and the
        order stay the same.
      </p>
    </div>
  );
}
