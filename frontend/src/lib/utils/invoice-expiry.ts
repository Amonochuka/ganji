const SECONDS_PER_MILLISECOND = 1000;
const EXPIRY_SAFETY_BUFFER_SECONDS = 60;

export function getInvoiceExpirySeconds(deadlineMs: number, nowMs = Date.now()): number {
  if (!Number.isFinite(deadlineMs) || !Number.isFinite(nowMs)) return 0;

  const remainingSeconds = Math.ceil((deadlineMs - nowMs) / SECONDS_PER_MILLISECOND);
  return remainingSeconds > 0
    ? remainingSeconds + EXPIRY_SAFETY_BUFFER_SECONDS
    : 0;
}
