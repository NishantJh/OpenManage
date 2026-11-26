package main

// routerSetupUnlocked gates OB3 "Set up this router" (docs/one-button-setup.md section 6).
// It is a compile-time constant, never read from the environment or the browser. While
// false, applying setup to a router keeps today's refusal and the router probe route is
// not registered; access-point setup is unchanged. Claude flips it after the lab step in
// docs/handoffs/lab-launch.md (L10).
const routerSetupUnlocked = false
