// The Add-AP wizard adds the device at step 2; steps 3 and 4 only collect optional details.
// Closing after that must hand the added device to the page (so the list and health check
// update) instead of dropping it with the modal.
export function shouldFinishOnClose(added: unknown | null, step: number): boolean {
  return added !== null && step >= 3;
}
