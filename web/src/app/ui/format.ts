// Display formatting shared by pages. Times are always shown in IST.

const rupees = new Intl.NumberFormat('en-IN', {
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
});
const counts = new Intl.NumberFormat('en-IN');
const istTime = new Intl.DateTimeFormat('en-IN', {
  timeZone: 'Asia/Kolkata',
  hour: '2-digit',
  minute: '2-digit',
  second: '2-digit',
  hourCycle: 'h23',
});
const istDateTime = new Intl.DateTimeFormat('en-IN', {
  timeZone: 'Asia/Kolkata',
  day: '2-digit',
  month: 'short',
  hour: '2-digit',
  minute: '2-digit',
  hourCycle: 'h23',
});

const istLogTime = new Intl.DateTimeFormat('en-IN', {
  timeZone: 'Asia/Kolkata',
  day: '2-digit',
  month: 'short',
  hour: '2-digit',
  minute: '2-digit',
  second: '2-digit',
  fractionalSecondDigits: 3,
  hourCycle: 'h23',
});

const istDate = new Intl.DateTimeFormat('en-IN', {
  timeZone: 'Asia/Kolkata',
  day: '2-digit',
  month: 'short',
  year: 'numeric',
});
const istDateMinute = new Intl.DateTimeFormat('en-IN', {
  timeZone: 'Asia/Kolkata',
  day: '2-digit',
  month: 'short',
  year: 'numeric',
  hour: '2-digit',
  minute: '2-digit',
  hourCycle: 'h23',
});

/** 245012345 → "24,50,123.45" (paise to rupees, Indian digit grouping). */
export function formatPaise(paise: number): string {
  return rupees.format(paise / 100);
}

/** Like formatPaise, with a plus sign for a profit. */
export function formatSignedPaise(paise: number): string {
  return `${paise > 0 ? '+' : ''}${formatPaise(paise)}`;
}

/** The colour class of a profit or loss; none for zero. */
export function toneOf(paise: number): string {
  return paise === 0 ? '' : paise > 0 ? 'up' : 'down';
}

/** 1284330 → "12,84,330". */
export function formatCount(n: number): string {
  return counts.format(n);
}

/** "11:42:07 IST". */
export function formatTimeIST(iso: string): string {
  return `${istTime.format(new Date(iso))} IST`;
}

/** "28 Nov, 11:42 IST". */
export function formatDateTimeIST(iso: string): string {
  return `${istDateTime.format(new Date(iso))} IST`;
}

/** "28 Nov, 11:42:07.123" in IST, for log records (the column says IST). */
export function formatLogTimeIST(iso: string): string {
  return istLogTime.format(new Date(iso));
}

/** How long ago iso was, as of now: "0.4 s", "12 s", "5 m", "3 h", "2 d". */
export function formatAge(iso: string, now: number = Date.now()): string {
  const s = Math.max(0, (now - new Date(iso).getTime()) / 1000);
  if (s < 10) {
    return `${s.toFixed(1)} s`;
  }
  if (s < 60) {
    return `${Math.floor(s)} s`;
  }
  if (s < 3600) {
    return `${Math.floor(s / 60)} m`;
  }
  if (s < 86400) {
    return `${Math.floor(s / 3600)} h`;
  }
  return `${Math.floor(s / 86400)} d`;
}

/**
 * A candle's start in IST (the column says IST): "25 Nov 2026" for a day
 * candle, "25 Nov 2026, 09:15" otherwise.
 */
export function formatCandleTimeIST(iso: string, daily: boolean): string {
  return (daily ? istDate : istDateMinute).format(new Date(iso));
}

/**
 * "2026-11-28T10:15:30" (or without seconds) in IST → the next second in UTC,
 * "2026-11-28T04:45:31.000Z"; '' stays ''. For upTo()'s value sent as an
 * exclusive before: the whole second typed is included.
 */
export function istToRFC3339(local: string): string {
  if (!local) {
    return '';
  }
  const t = new Date(`${local.length === 16 ? `${local}:00` : local}+05:30`);
  return new Date(t.getTime() + 1000).toISOString();
}
