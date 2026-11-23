import type { ReactNode } from "react";

// Two-tone spot pictures for empty states, first run, success and error. Built from tokens.
export type IllustrationName =
  | "empty"
  | "setup"
  | "success"
  | "error"
  | "offline"
  | "search"
  | "devices"
  | "map"
  | "usage"
  | "activity"
  | "guest"
  | "addresses"
  | "wifi";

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
  devices: (
    <>
      <rect className="ui-ill-a" x="22" y="42" width="76" height="40" rx="8" />
      <path className="ui-ill-line" d="M36 42 30 24M84 42l6-18" />
      <circle className="ui-ill-b" cx="40" cy="62" r="4" />
      <circle className="ui-ill-b" cx="54" cy="62" r="4" />
    </>
  ),
  map: (
    <>
      <path
        className="ui-ill-a"
        d="M24 32h30v28H24zM54 32h42v28H54zM24 60h48v28H24zM72 60h24v28H72z"
      />
      <path className="ui-ill-line" d="M24 46h72M54 32v56" />
      <circle className="ui-ill-b" cx="66" cy="74" r="4" />
    </>
  ),
  usage: (
    <>
      <path className="ui-ill-a" d="M26 84V54h14v30zM53 84V38h14v46zM80 84V48h14v36z" />
      <path className="ui-ill-line" d="M20 90h80" />
    </>
  ),
  activity: (
    <>
      <circle className="ui-ill-a" cx="60" cy="60" r="32" />
      <path className="ui-ill-line" d="M60 44v18l12 8" />
    </>
  ),
  guest: (
    <>
      <rect className="ui-ill-a" x="34" y="30" width="52" height="60" rx="8" />
      <path className="ui-ill-line" d="M46 46h28M46 58h28M46 70h18" />
      <path className="ui-ill-b" d="M74 78l10 8-10 2z" />
    </>
  ),
  addresses: (
    <>
      <rect className="ui-ill-a" x="24" y="34" width="72" height="52" rx="8" />
      <path className="ui-ill-line" d="M36 50h48M36 64h30" />
      <circle className="ui-ill-b" cx="84" cy="64" r="5" />
    </>
  ),
  wifi: (
    <>
      <path className="ui-ill-line" d="M14 34a20 20 0 0 1 28 0M20 43a12 12 0 0 1 16 0" />
      <path className="ui-ill-line" d="M78 34a20 20 0 0 1 28 0M84 43a12 12 0 0 1 16 0" />
      <circle className="ui-ill-b" cx="28" cy="60" r="5" />
      <circle className="ui-ill-b" cx="92" cy="60" r="5" />
      <path className="ui-ill-line" d="M33 66 52 80M87 66 68 80" strokeDasharray="3 5" />
      <rect className="ui-ill-a" x="50" y="76" width="20" height="22" rx="5" />
      <path className="ui-ill-line" d="M57 84h6" />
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
