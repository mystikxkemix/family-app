// Small helpers for dates, sizes, links and files. Locale-aware where it shows text.
import type { useI18n } from '../i18n';

/** Local date "YYYY-MM-DD" for <input type="date">. */
export function toDateInput(date: Date): string {
  const pad = (value: number) => String(value).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

/** Local date-time "YYYY-MM-DDTHH:mm" for <input type="datetime-local">. */
export function toDateTimeInput(date: Date): string {
  const pad = (value: number) => String(value).padStart(2, '0');
  return `${toDateInput(date)}T${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

/** Parses the value of a date or datetime-local input as local time. */
export function fromInput(value: string): Date {
  return value.length <= 10 ? new Date(`${value}T00:00`) : new Date(value);
}

export function startOfDay(date: Date): Date {
  return new Date(date.getFullYear(), date.getMonth(), date.getDate());
}

/** A date in the past, with its year: "12 March 2025". */
export function formatDate(date: Date, locale: string): string {
  return new Intl.DateTimeFormat(locale, { day: 'numeric', month: 'long', year: 'numeric' }).format(date);
}

/** Short day and month: "Nov 12" / "12 nov.". */
export function formatShortDay(date: Date, locale: string): string {
  return new Intl.DateTimeFormat(locale, { day: 'numeric', month: 'short' }).format(date);
}

/** Two days as a short range: "Nov 3 – 17" / "3–17 nov." (one day when they are the same). */
export function formatShortDayRange(start: Date, end: Date, locale: string): string {
  const format = new Intl.DateTimeFormat(locale, { day: 'numeric', month: 'short' });
  if (start.getTime() >= end.getTime()) return format.format(end);
  return format.formatRange(start, end);
}

export function formatDay(date: Date, locale: string): string {
  return new Intl.DateTimeFormat(locale, { weekday: 'long', day: 'numeric', month: 'long' }).format(date);
}

export function formatTime(date: Date, locale: string): string {
  return new Intl.DateTimeFormat(locale, { hour: 'numeric', minute: '2-digit' }).format(date);
}

export function formatDateTime(date: Date, locale: string): string {
  return new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short' }).format(date);
}

/** "3 days ago", "in 2 hours"... */
export function formatRelative(date: Date, locale: string): string {
  const seconds = (date.getTime() - Date.now()) / 1000;
  const units: [Intl.RelativeTimeFormatUnit, number][] = [
    ['year', 31_536_000],
    ['month', 2_592_000],
    ['day', 86_400],
    ['hour', 3_600],
    ['minute', 60],
  ];
  const format = new Intl.RelativeTimeFormat(locale, { numeric: 'auto' });
  for (const [unit, size] of units) {
    if (Math.abs(seconds) >= size) return format.format(Math.round(seconds / size), unit);
  }
  return format.format(Math.round(seconds), 'second');
}

/** Cents as euros in the page language: "1 234,50 €" / "€1,234.50" (no ",00" for whole euros). */
export function formatEuros(cents: number, locale: string): string {
  const whole = cents % 100 === 0;
  return new Intl.NumberFormat(locale, {
    style: 'currency',
    currency: 'EUR',
    minimumFractionDigits: whole ? 0 : 2,
    maximumFractionDigits: 2,
  }).format(cents / 100);
}

/** Cents as the text of an euro input: "1234,5" in French, "1234.5" in English. */
export function centsToInput(cents: number, locale: string): string {
  const text = String(cents / 100);
  return locale.startsWith('fr') ? text.replace('.', ',') : text;
}

/**
 * Parses an euro input ("1 234,50", "1234.5", "12") into cents.
 * Returns undefined when the text is not a positive amount.
 */
export function parseEuros(text: string): number | undefined {
  const clean = text.replace(/[\s\u00a0\u202f€]/g, '').replace(',', '.');
  if (clean === '') return 0;
  if (!/^\d+(\.\d{0,2})?$/.test(clean)) return undefined;
  return Math.round(Number(clean) * 100);
}

/** "March 2026" / "mars 2026" for a "YYYY-MM" month. */
export function formatMonth(month: string, locale: string): string {
  const [year, number] = month.split('-').map(Number);
  return new Intl.DateTimeFormat(locale, { month: 'long', year: 'numeric' }).format(new Date(year, number - 1, 1));
}

export function formatBytes(bytes: number, locale: string): string {
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }
  return `${new Intl.NumberFormat(locale, { maximumFractionDigits: unit >= 3 ? 2 : 0 }).format(value)} ${units[unit]}`;
}

/** A length: "1 h 56 min" or "45 min". */
export function formatRuntime(total: number, t: ReturnType<typeof useI18n>['t']): string {
  const hours = Math.floor(total / 60);
  const minutes = total % 60;
  return hours > 0 ? t('details.runtimeHours', { hours, minutes }) : t('details.runtimeMinutes', { minutes });
}

/** Names joined the local way: "Alex and Sam" / "Alex et Sam". */
export function formatNames(names: string[], locale: string): string {
  return new Intl.ListFormat(locale, { type: 'conjunction' }).format(names);
}

/** Apple Maps search for a name and an address (opens Google Maps elsewhere). */
export function mapsLink(name: string, address: string): string {
  const query = [name, address].filter(Boolean).join(', ');
  return `https://maps.apple.com/?q=${encodeURIComponent(query)}`;
}

/** Copies text, with a fallback for plain-http pages where the Clipboard API is off. */
export async function copyText(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    // Fall back below.
  }
  const area = document.createElement('textarea');
  area.value = text;
  area.setAttribute('readonly', '');
  area.style.position = 'fixed';
  area.style.opacity = '0';
  document.body.appendChild(area);
  area.select();
  const copied = document.execCommand('copy');
  document.body.removeChild(area);
  return copied;
}

/** Saves a file built in the page (for example an .ics event). */
export function downloadFile(name: string, content: string, type: string) {
  const url = URL.createObjectURL(new Blob([content], { type }));
  const link = document.createElement('a');
  link.href = url;
  link.download = name;
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

/** Whole days from today to a calendar day (YYYY-MM-DD), read as local time. */
function daysFromToday(day: string): number {
  // Rounded: a day with a clock change is not 24 hours long.
  return Math.round((fromInput(day).getTime() - startOfDay(new Date()).getTime()) / 86_400_000);
}

/**
 * The day of an episode: "Today", "Tomorrow", the weekday within 6 days, else
 * a short date. `long` is used for that date (with the year when it is not
 * this one).
 */
export function formatEpisodeDay(
  day: string,
  locale: string,
  words: { today: string; tomorrow: string },
  long: Intl.DateTimeFormatOptions = { day: 'numeric', month: 'short' },
): string {
  const days = daysFromToday(day);
  if (days === 0) return words.today;
  if (days === 1) return words.tomorrow;
  const date = fromInput(day);
  const options: Intl.DateTimeFormatOptions =
    days > 1 && days <= 6
      ? { weekday: 'long' }
      : { ...long, year: date.getFullYear() === new Date().getFullYear() ? undefined : 'numeric' };
  const text = new Intl.DateTimeFormat(locale, options).format(date);
  return text.charAt(0).toLocaleUpperCase(locale) + text.slice(1);
}

/** Text without accents and case, to compare what people type. */
export function searchKey(text: string): string {
  return text.normalize('NFD').replace(/\p{Diacritic}/gu, '').toLocaleLowerCase().trim();
}
