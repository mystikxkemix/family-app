// Constants and small helpers shared by the trip screens.
import { formatEuros, parseEuros } from '../../lib/format';
import type { SightCategory, TransportMode, TripDetail, TripOption, TripStop, TaskSection } from '../../lib/types';

export const modeEmoji: Record<TransportMode, string> = {
  plane: '✈️',
  train: '🚆',
  bus: '🚌',
  car: '🚗',
  boat: '⛴️',
  other: '🧭',
};

export const sightEmoji: Record<SightCategory, string> = {
  sight: '🏛️',
  museum: '🖼️',
  nature: '🌳',
  food: '🍽️',
  activity: '🎯',
  shop: '🛍️',
  other: '📍',
};

export const sectionEmoji: Record<TaskSection, string> = {
  papers: '🪪',
  home: '🏠',
  luggage: '🧳',
};

export const stayEmoji = '🛏️';

/** The tabs of a trip, with their part of the path. */
export const tripTabs = ['steps', 'see', 'programme', 'prepare', 'budget'] as const;
export type TripTab = (typeof tripTabs)[number] | 'today';

export function tripPath(tripId: string, ...parts: string[]): string {
  return ['', 'trips', tripId, ...parts].join('/');
}

/** The chosen or booked option of a stop. */
export function selectedStay(detail: TripDetail, stopId: string): TripOption | undefined {
  return detail.options.find((option) => option.kind === 'stay' && option.stopId === stopId && option.status !== 'option');
}

export function staysOf(detail: TripDetail, stopId: string): TripOption[] {
  return detail.options.filter((option) => option.kind === 'stay' && option.stopId === stopId);
}

export function transportsOf(detail: TripDetail, fromStopId: string, toStopId: string): TripOption[] {
  return detail.options.filter((option) => option.kind === 'transport' && option.fromStopId === fromStopId && option.toStopId === toStopId);
}

export function legKey(fromStopId: string, toStopId: string): string {
  return `${fromStopId || 'home'}_${toStopId || 'home'}`;
}

/** The name of one end of a journey; "" is home. */
export function placeName(detail: TripDetail, stopId: string, home: string): string {
  if (!stopId) return detail.trip.homeCity || home;
  return detail.stops.find((stop) => stop.id === stopId)?.name ?? '';
}

export function stopById(stops: TripStop[], id: string): TripStop | undefined {
  return stops.find((stop) => stop.id === id);
}

/** "1 h 35" from 95. */
export function durationLabel(minutes: number): string {
  const hours = Math.floor(minutes / 60);
  const rest = minutes % 60;
  if (hours === 0) return `${rest} min`;
  return rest === 0 ? `${hours} h` : `${hours} h ${String(rest).padStart(2, '0')}`;
}

/** An amount in any currency, without decimals when they are zero. */
export function formatMoney(cents: number, currency: string, locale: string): string {
  if (currency === 'EUR') return formatEuros(cents, locale);
  return new Intl.NumberFormat(locale, {
    style: 'currency',
    currency,
    minimumFractionDigits: cents % 100 === 0 ? 0 : 2,
    maximumFractionDigits: 2,
  }).format(cents / 100);
}

/** Cents of an optional amount field: null when empty, undefined when it is not a number. */
export function optionalCents(text: string): number | null | undefined {
  return text.trim() === '' ? null : parseEuros(text);
}

/**
 * Adds a nullable number to a PATCH/POST body: its value, or its name in
 * "clear" when it had a value before and the field is now empty.
 */
export function setNumber(body: Record<string, unknown>, key: string, value: number | null, before: number | null | undefined) {
  if (value !== null) body[key] = value;
  else if (before !== null && before !== undefined) body.clear = [...((body.clear as string[] | undefined) ?? []), key];
}

/** "example.com/x" becomes "https://example.com/x". */
export function withScheme(link: string): string {
  const text = link.trim();
  return text && !text.includes('://') ? `https://${text}` : text;
}

export function hostOf(link: string): string {
  try {
    return new URL(link).hostname.replace(/^www\./, '');
  } catch {
    return link;
  }
}

/** Only web links become an href (no "javascript:" and the like). */
export function webLink(link: string): string | undefined {
  return /^https?:\/\//i.test(link) ? link : undefined;
}
