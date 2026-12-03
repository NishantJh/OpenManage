import { useEffect, useRef, useState } from "react";
import { Check, Copy, Eye, EyeOff } from "lucide-react";

// A secret that LuCI would show an admin: hidden until asked, then shown for a short time.
// `load` fetches the value on demand (the server audits each fetch); it is held in memory
// only while shown, never in storage or the URL. One pattern for every revealed secret.
export function SecretReveal({
  label = "Password",
  load,
  ttl = 30000,
  resetKey = "",
}: {
  label?: string;
  load: () => Promise<string>;
  ttl?: number;
  // Hides the value when this changes (another network chosen).
  resetKey?: string;
}) {
  const [value, setValue] = useState<string | null>(null),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [copied, setCopied] = useState(false);
  const timer = useRef(0),
    gen = useRef(0);
  const hide = () => {
    window.clearTimeout(timer.current);
    setValue(null);
    setCopied(false);
  };
  useEffect(() => () => window.clearTimeout(timer.current), []);
  // Any reply from a request started before a reset or unmount is dropped.
  useEffect(() => {
    gen.current++;
    setBusy(false);
    return () => {
      gen.current++;
      hide();
    };
  }, [resetKey]);
  async function fetchValue(): Promise<string | null> {
    const mine = ++gen.current;
    setBusy(true);
    setError("");
    try {
      const v = await load();
      return mine === gen.current ? v : null;
    } catch (e) {
      if (mine === gen.current)
        setError(e instanceof Error ? e.message : "Could not read the password");
      return null;
    } finally {
      if (mine === gen.current) setBusy(false);
    }
  }
  async function toggle() {
    if (value !== null) return hide();
    const v = await fetchValue();
    if (v === null) return;
    setValue(v);
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(hide, ttl);
  }
  async function copy() {
    const v = value ?? (await fetchValue());
    if (v === null) return;
    try {
      await navigator.clipboard.writeText(v);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 2000);
    } catch {
      setError("The browser would not copy. Show the password and copy it by hand.");
    }
  }
  return (
    <div className="ui-secret-reveal">
      <span className="ui-secret-label">{label}</span>
      <div className="ui-secret-row">
        <code
          className="ui-secret-value"
          aria-label={value === null ? label + " hidden" : label}
          data-shown={value !== null}
        >
          {value ?? "••••••••••"}
        </code>
        <button
          type="button"
          className="ui-pw-toggle ui-secret-btn"
          aria-label={
            value === null ? "Show " + label.toLowerCase() : "Hide " + label.toLowerCase()
          }
          aria-pressed={value !== null}
          title={value === null ? "Show" : "Hide"}
          disabled={busy}
          onClick={() => void toggle()}
        >
          {value === null ? <Eye size={16} /> : <EyeOff size={16} />}
        </button>
        <button
          type="button"
          className="ui-pw-toggle ui-secret-btn"
          aria-label={"Copy " + label.toLowerCase()}
          title={copied ? "Copied" : "Copy"}
          disabled={busy}
          onClick={() => void copy()}
        >
          {copied ? <Check size={16} /> : <Copy size={16} />}
        </button>
      </div>
      {error && (
        <small className="ui-secret-error" role="alert">
          {error}
        </small>
      )}
    </div>
  );
}
