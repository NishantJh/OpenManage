import type { ReactNode } from "react";

// Two-tone spot pictures for empty states, first run, success and error. Built from tokens.
export type IllustrationName = "empty" | "setup" | "success" | "error" | "offline" | "search";

const shapes: Record<IllustrationName, ReactNode> = {
  empty: (
    <>
      <rect className="ui-ill-a" x="22" y="34" width="76" height="52" rx="10" />
      <path className="ui-ill-b" d="M22 52h24l6 8h20l6-8h20" />
    </>
  ),
  setup: (
    <>
      <rect className="ui-ill-a" x="18" y="52" width="84" height="30" rx="9" />
      <path className="ui-ill-line" d="M40 52 34 30M80 52l6-22" />
      <circle className="ui-ill-b" cx="38" cy="67" r="4" />
      <circle className="ui-ill-b" cx="52" cy="67" r="4" />
    </>
  ),
  success: (
    <>
      <circle className="ui-ill-a" cx="60" cy="60" r="34" />
      <path className="ui-ill-tick" d="m44 61 11 11 21-23" />
    </>
  ),
  error: (
    <>
      <path className="ui-ill-a" d="M60 24 98 90H22Z" />
      <path className="ui-ill-tick" d="M60 48v20M60 78v2" />
    </>
  ),
  offline: (
    <>
      <circle className="ui-ill-a" cx="60" cy="60" r="34" />
      <path className="ui-ill-tick" d="M42 78 78 42" />
    </>
  ),
  search: (
    <>
      <circle className="ui-ill-a" cx="54" cy="54" r="28" />
      <path className="ui-ill-tick" d="m76 76 20 20" />
    </>
  ),
};

export function Illustration({ name, size = 120 }: { name: IllustrationName; size?: number }) {
  return (
    <svg className="ui-ill" width={size} height={size} viewBox="0 0 120 120" aria-hidden="true">
      {shapes[name]}
    </svg>
  );
}
