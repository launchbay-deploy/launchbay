import type { UserSettingsResponseModel } from '../generated/src/models';
import {
  UserSettingsResponseModelDateFormatEnum as DateFormat,
  UserSettingsResponseModelClockFormatEnum as ClockFormat,
  UserSettingsResponseModelTimezoneEnum as Timezone,
} from '../generated/src/models';

type Settings = Pick<UserSettingsResponseModel, 'date_format' | 'clock_format' | 'timezone' | 'timezone_offset_hours'>;

function applyTimezone(d: Date, settings: Settings): Date {
  if (settings.timezone === Timezone.Utc) {
    return d; // we'll use UTC methods
  }
  if (settings.timezone === Timezone.Offset) {
    // Shift to the target offset
    const targetOffsetMs = settings.timezone_offset_hours * 60 * 60 * 1000;
    const localOffsetMs = d.getTimezoneOffset() * -60 * 1000;
    return new Date(d.getTime() + targetOffsetMs - localOffsetMs);
  }
  // browser - use local time
  return d;
}

function useUtc(settings: Settings): boolean {
  return settings.timezone === Timezone.Utc;
}

function useShifted(settings: Settings): boolean {
  return settings.timezone === Timezone.Offset;
}

function formatTimePart(d: Date, settings: Settings): string {
  const utc = useUtc(settings);
  const shifted = useShifted(settings);
  const src = shifted ? applyTimezone(d, settings) : d;

  const h = utc ? src.getUTCHours() : src.getHours();
  const m = utc ? src.getUTCMinutes() : src.getMinutes();
  const s = utc ? src.getUTCSeconds() : src.getSeconds();

  if (settings.clock_format === ClockFormat._24h) {
    return `${pad(h)}:${pad(m)}:${pad(s)}`;
  }
  if (settings.clock_format === ClockFormat._12h) {
    const period = h >= 12 ? 'PM' : 'AM';
    const h12 = h % 12 || 12;
    return `${h12}:${pad(m)}:${pad(s)} ${period}`;
  }
  // browser default
  if (utc) {
    return src.toLocaleTimeString(undefined, { timeZone: 'UTC' });
  }
  return src.toLocaleTimeString();
}

function formatDatePart(d: Date, settings: Settings): string {
  const utc = useUtc(settings);
  const shifted = useShifted(settings);
  const src = shifted ? applyTimezone(d, settings) : d;

  const y = utc ? src.getUTCFullYear() : src.getFullYear();
  const m = (utc ? src.getUTCMonth() : src.getMonth()) + 1;
  const day = utc ? src.getUTCDate() : src.getDate();

  switch (settings.date_format) {
    case DateFormat.Iso8601:
      return `${y}-${pad(m)}-${pad(day)}`;
    case DateFormat.Us:
      return `${m}/${day}/${y}`;
    case DateFormat.Eu:
      return `${pad(day)}/${pad(m)}/${y}`;
    case DateFormat.Dot:
      return `${pad(day)}.${pad(m)}.${y}`;
    case DateFormat.Friendly:
      return formatFriendlyDate(d);
    case DateFormat.Browser:
    default:
      if (utc) {
        return src.toLocaleDateString(undefined, { timeZone: 'UTC' });
      }
      return src.toLocaleDateString();
  }
}

function tzSuffix(settings: Settings): string {
  if (settings.timezone === Timezone.Utc) return ' UTC';
  if (settings.timezone === Timezone.Offset) {
    const h = settings.timezone_offset_hours;
    if (h === 0) return ' UTC';
    const sign = h > 0 ? '+' : '';
    return ` UTC${sign}${h}`;
  }
  return '';
}

export function formatDateTime(date: Date | string | null | undefined, settings: Settings): string {
  if (!date) return '-';
  const d = typeof date === 'string' ? new Date(date) : date;
  if (isNaN(d.getTime())) return '-';

  if (settings.date_format === DateFormat.Friendly) {
    return formatFriendly(d) + tzSuffix(settings);
  }

  return `${formatDatePart(d, settings)} ${formatTimePart(d, settings)}${tzSuffix(settings)}`;
}

export function formatDate(date: Date | string | null | undefined, settings: Settings): string {
  if (!date) return '-';
  const d = typeof date === 'string' ? new Date(date) : date;
  if (isNaN(d.getTime())) return '-';

  return formatDatePart(d, settings);
}

function pad(n: number): string {
  return n < 10 ? `0${n}` : `${n}`;
}

function formatFriendly(d: Date): string {
  const now = new Date();
  const diffMs = now.getTime() - d.getTime();
  const diffSec = Math.floor(diffMs / 1000);
  const diffMin = Math.floor(diffSec / 60);
  const diffHr = Math.floor(diffMin / 60);
  const diffDays = Math.floor(diffHr / 24);

  if (diffSec < 60) return 'just now';
  if (diffMin < 60) return `${diffMin}m ago`;
  if (diffHr < 24) return `${diffHr}h ago`;
  // Days stay days for a couple of months. "38d ago" answers "is this stale?"
  // at a glance, where a date makes the reader do the subtraction.
  if (diffDays < 60) return `${diffDays}d ago`;
  return formatFriendlyDate(d);
}

function formatFriendlyDate(d: Date): string {
  return d.toLocaleDateString('en-US', { month: 'short', day: 'numeric', year: 'numeric' });
}

/**
 * How long ago something happened, in the shortest form that is still exact
 * enough: "just now", "12m ago", "3h ago", "2d ago", then a date.
 *
 * Separate from formatDateTime's "friendly" date format, which is a preference
 * about how dates are written. This is used where only the age matters - a
 * deploy's start, the last time anything was deployed - and it reads the same
 * whatever date format the user has chosen.
 */
export function timeAgo(date: Date | string | null | undefined): string {
  if (!date) return '—';
  const d = typeof date === 'string' ? new Date(date) : date;
  if (Number.isNaN(d.getTime())) return '—';
  return formatFriendly(d);
}

/**
 * How long something took, as minutes and seconds: "3m 04s", "0m 22s".
 *
 * An unfinished deploy is measured against now, which is what makes a running
 * deploy's elapsed time tick up as the page re-reads it.
 */
export function duration(started: Date | string | null | undefined, finished?: Date | string | null): string {
  if (!started) return '—';
  const from = typeof started === 'string' ? new Date(started) : started;
  const to = finished ? (typeof finished === 'string' ? new Date(finished) : finished) : new Date();
  if (Number.isNaN(from.getTime()) || Number.isNaN(to.getTime())) return '—';

  const seconds = Math.max(0, Math.floor((to.getTime() - from.getTime()) / 1000));
  const minutes = Math.floor(seconds / 60);
  if (minutes >= 60) {
    const hours = Math.floor(minutes / 60);
    return `${hours}h ${pad(minutes % 60)}m`;
  }
  return `${minutes}m ${pad(seconds % 60)}s`;
}

/**
 * The same age without the word "ago", for places that already say what the
 * time refers to: "healthy · 18d", "failed · 41m".
 */
export function age(date: Date | string | null | undefined): string {
  const said = timeAgo(date);
  if (said === 'just now' || said === '—') return said;
  return said.endsWith(' ago') ? said.slice(0, -4) : said;
}
