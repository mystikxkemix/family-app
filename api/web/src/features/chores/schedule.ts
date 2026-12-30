// Calendar helpers for the chores form. Days are YYYY-MM-DD; "today" is the
// household's day, sent by the API.

import type { ChoreEvery } from '../../lib/types';
import { addDays, parseDay, toDayString } from '../meals/week';

/** 1 = Monday ... 7 = Sunday, like the API. */
export function isoWeekday(day: string): number {
  return ((parseDay(day).getDay() + 6) % 7) + 1;
}

/** The first day matching the frequency, from `today` (same rule as the API). */
export function firstDue(every: ChoreEvery, today: string): string {
  const start = parseDay(today);
  if (every.unit === 'week') {
    return toDayString(addDays(start, ((every.weekday ?? 1) - isoWeekday(today) + 7) % 7));
  }
  if (every.unit === 'month') {
    const inMonth = (month: number) => {
      const last = new Date(start.getFullYear(), month + 1, 0).getDate();
      return toDayString(new Date(start.getFullYear(), month, Math.min(every.monthDay ?? 1, last)));
    };
    const current = inMonth(start.getMonth());
    return current >= today ? current : inMonth(start.getMonth() + 1);
  }
  return today;
}
