const logTimeFormatter = new Intl.DateTimeFormat(undefined, {
  hour12: false,
  hour: '2-digit',
  minute: '2-digit',
  second: '2-digit',
});

const shortTimeFormatter = new Intl.DateTimeFormat(undefined, {
  hour: '2-digit',
  minute: '2-digit',
});

/** Formats a unix millisecond timestamp as HH:MM:SS using a cached Intl.DateTimeFormat. */
export function formatLogTime(tsMs: number): string {
  return logTimeFormatter.format(tsMs);
}

/** Formats a timestamp or ISO string as HH:MM using a cached Intl.DateTimeFormat. */
export function formatShortTime(value: number | string | Date): string {
  const ts = typeof value === 'number' ? value : value instanceof Date ? value.getTime() : Date.parse(value);
  return shortTimeFormatter.format(ts);
}
