// The port note editor as one state, so "editing", "saving" and "error" cannot overlap.
export type PortEdit =
  | { phase: "idle" }
  | { phase: "editing"; port: string; text: string }
  | { phase: "saving"; port: string; text: string }
  | { phase: "error"; port: string; text: string; message: string };
