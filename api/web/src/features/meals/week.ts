// Date and text helpers for the meal planner. Days are LOCAL calendar days
// written YYYY-MM-DD. Never use toISOString() for a day: it shifts to UTC.

const pad = (value: number) => String(value).padStart(2, '0');

/** YYYY-MM-DD from the local date. */
export function toDayString(date: Date): string {
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

/** The local date (at midnight) of a YYYY-MM-DD string. */
export function parseDay(day: string): Date {
  const [year, month, date] = day.split('-').map(Number);
  return new Date(year, month - 1, date);
}

export function addDays(date: Date, count: number): Date {
  // Built from the parts, so a daylight saving change cannot shift the day.
  return new Date(date.getFullYear(), date.getMonth(), date.getDate() + count);
}

/** The Monday (local, at midnight) of the week that holds `date`. */
export function mondayOf(date: Date): Date {
  const sinceMonday = (date.getDay() + 6) % 7;
  return addDays(date, -sinceMonday);
}

/** The 7 days of a week, Monday first. */
export function weekDays(monday: Date): Date[] {
  return Array.from({ length: 7 }, (_, index) => addDays(monday, index));
}

/** Text used to compare ingredient lines: lower case, no accents, trimmed, single spaces. */
export function fold(text: string): string {
  return text
    .normalize('NFD')
    .replace(/\p{Mn}/gu, '') // the accents, like foldText in the API
    .toLowerCase()
    .trim()
    .replace(/\s+/g, ' ');
}

/** Lines without duplicates (compared with fold()), in order. The first spelling wins. */
export function uniqueLines(lines: string[]): string[] {
  const seen = new Set<string>();
  const result: string[] = [];
  for (const line of lines) {
    const key = fold(line);
    if (key === '' || seen.has(key)) continue;
    seen.add(key);
    result.push(line.trim());
  }
  return result;
}

/** One ingredient per line: split, trim, drop the empty lines. */
export function parseIngredients(text: string): string[] {
  return text
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line !== '');
}
