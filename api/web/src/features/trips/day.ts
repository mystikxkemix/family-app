// What happens on one day of a trip: journeys, arrivals and placed sights.
import type { TripDetail, TripLeg, TripOption, TripSight, TripStop } from '../../lib/types';
import { selectedStay } from './model';

export type DayEntry =
  | { kind: 'leg'; key: string; sort: string; time: string; leg: TripLeg; option?: TripOption }
  | { kind: 'arrival'; key: string; sort: string; time: ''; stop: TripStop; stay?: TripOption }
  | { kind: 'sight'; key: string; sort: string; time: string; sight: TripSight };

export function entriesOf(detail: TripDetail, day: string): DayEntry[] {
  const entries: DayEntry[] = [];
  for (const leg of detail.legs) {
    if (leg.date !== day) continue;
    const option = detail.options.find((item) => item.id === leg.selectedOptionId);
    const time = option?.departTime ?? '';
    entries.push({ kind: 'leg', key: leg.key, sort: `${time || '00:00'}0`, time, leg, option });
  }
  for (const stop of detail.stops) {
    if (stop.arriveDate !== day || stop.nights === 0) continue;
    // Right after the journey that brings us there, else at the end of the day.
    const leg = detail.legs.find((item) => item.toStopId === stop.id);
    const option = detail.options.find((item) => item.id === leg?.selectedOptionId);
    const after = option?.arriveTime || option?.departTime || (leg?.date === day ? '00:00' : '23:58');
    entries.push({ kind: 'arrival', key: `arrival-${stop.id}`, sort: `${after}1`, time: '', stop, stay: selectedStay(detail, stop.id) });
  }
  for (const sight of detail.sights) {
    if (sight.date === day) entries.push({ kind: 'sight', key: sight.id, sort: `${sight.time || '23:59'}2`, time: sight.time, sight });
  }
  return entries.sort((a, b) => a.sort.localeCompare(b.sort));
}

/** The stop where the night of this day is spent (on the last day, the one we leave). */
export function stopOfDay(detail: TripDetail, day: string): TripStop | undefined {
  return (
    detail.stops.find((stop) => stop.arriveDate <= day && day < stop.leaveDate) ??
    [...detail.stops].reverse().find((stop) => stop.leaveDate === day)
  );
}
