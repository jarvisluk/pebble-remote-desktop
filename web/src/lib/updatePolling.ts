export const UPDATE_POLL_INTERVAL_MS = 1000;

/**
 * Matches server-side internal/update/manager.go IsApplyingState().
 * Controls in-flight apply UI (progress bar, cancel button, disabled channel selector).
 */
export const UPDATE_APPLYING_STATES = new Set<string>([
  'downloading',
  'staging',
  'ready_to_install',
  'applying',
]);

/**
 * States that warrant 1000ms status polling.
 * Terminal/idle states ('idle', 'up_to_date', 'available', 'error', 'pending_restart')
 * never start or keep a 1000ms interval.
 */
export const UPDATE_ACTIVE_POLL_STATES = new Set<string>([
  'checking',
  'downloading',
  'staging',
  'ready_to_install',
  'applying',
]);

export function isApplyingUpdateState(state: string | null | undefined): boolean {
  return typeof state === 'string' && UPDATE_APPLYING_STATES.has(state);
}

export function shouldPollUpdateStatus(
  status: { state?: string | null } | null | undefined,
): boolean {
  return typeof status?.state === 'string' && UPDATE_ACTIVE_POLL_STATES.has(status.state);
}
