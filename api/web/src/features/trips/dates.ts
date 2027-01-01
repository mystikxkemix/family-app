// Calendar days ("YYYY-MM-DD") of a trip. They are read and written as local
// days, never through UTC, so a day cannot move with the time zone.
import { formatShortDayRange, toDateInput } from '../../lib/format';

const dayMs = 86_400_000;

/** Local midnight of a day. */
export function parseDay(day: string): Date {
  const [year, month, date] = day.split('-').map(Number);
  return new Date(year, month - 1, date);
}

export function today(): string {
  return toDateInput(new Date());
}

export function addDays(day: string, count: number): string {
  const date = parseDay(day);
  date.setDate(date.getDate() + count);
  return toDateInput(date);
}

/** Days from `from` to `to` (rounded: a day is 23 or 25 hours at a clock change). */
export function daysBetween(from: string, to: string): number {
  return Math.round((parseDay(to).getTime() - parseDay(from).getTime()) / dayMs);
}

/** Every day from `start` to `end`, both included. */
export function daysOf(start: string, end: string): string[] {
  if (!start || !end) return [];
  const days: string[] = [];
  for (let day = start; day <= end; day = addDays(day, 1)) days.push(day);
  return days;
}

/** "sam. 8 mai" / "Sat, May 8". */
export function dayLabel(day: string, locale: string): string {
  return new Intl.DateTimeFormat(locale, { weekday: 'short', day: 'numeric', month: 'short' }).format(parseDay(day));
}

/** "jeudi 13 mai" / "Thursday, May 13". */
export function longDayLabel(day: string, locale: string): string {
  return new Intl.DateTimeFormat(locale, { weekday: 'long', day: 'numeric', month: 'long' }).format(parseDay(day));
}

/** "8 – 17 mai 2027": the year is shown once. */
export function rangeLabel(start: string, end: string, locale: string): string {
  const format = new Intl.DateTimeFormat(locale, { day: 'numeric', month: 'short', year: 'numeric' });
  return end && end !== start ? format.formatRange(parseDay(start), parseDay(end)) : format.format(parseDay(start));
}

export function shortRangeLabel(start: string, end: string, locale: string): string {
  return formatShortDayRange(parseDay(start), parseDay(end || start), locale);
}

/** "9:20" / "9:20 AM" from "09:20". */
export function timeLabel(time: string, locale: string): string {
  const [hours, minutes] = time.split(':').map(Number);
  return new Intl.DateTimeFormat(locale, { hour: 'numeric', minute: '2-digit' }).format(new Date(2000, 0, 1, hours, minutes));
}
