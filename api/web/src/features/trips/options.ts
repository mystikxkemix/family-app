// Changes of the stay and transport options.
import type { OptionStatus, TripDetail, TripOption } from '../../lib/types';
import type { TripSend } from './useTrip';

const sameSlot = (a: TripOption, b: TripOption) =>
  a.kind === b.kind && (a.kind === 'stay' ? a.stopId === b.stopId : a.fromStopId === b.fromStopId && a.toStopId === b.toStopId);

/** Shown at once: one chosen or booked option per stop or journey. */
const withStatus =
  (option: TripOption, status: OptionStatus) =>
  (detail: TripDetail): TripDetail => ({
    ...detail,
    options: detail.options.map((other) => {
      if (other.id === option.id) return { ...other, status };
      return status !== 'option' && sameSlot(other, option) ? { ...other, status: 'option' } : other;
    }),
  });

export function setStatus(send: TripSend, option: TripOption, status: OptionStatus) {
  void send('PATCH', `options/${option.id}`, { status }, withStatus(option, status));
}

export function setInterest(send: TripSend, option: TripOption, interested: boolean) {
  void send('PATCH', `options/${option.id}`, { interested });
}
