import { useI18n } from '../../i18n';
import type { TripDetail } from '../../lib/types';
import { timeLabel } from './dates';
import type { DayEntry } from './day';
import { modeEmoji, placeName, sightEmoji, stayEmoji } from './model';

/** The texts of one entry of a day, for the programme and the today view. */
export function useDayText(detail: TripDetail) {
  const { t, locale } = useI18n();
  return (entry: DayEntry): { emoji: string; title: string; detail: string; time: string } => {
    const time = entry.time ? timeLabel(entry.time, locale) : '';
    if (entry.kind === 'sight') {
      const { sight } = entry;
      const reference = sight.reference && `${t('trips.reference')} ${sight.reference}`;
      return { emoji: sightEmoji[sight.category], title: sight.name, detail: [sight.address, reference].filter(Boolean).join(' · '), time };
    }
    if (entry.kind === 'arrival') {
      return {
        emoji: stayEmoji,
        title: entry.stay ? t('trips.arriveAt', { name: entry.stay.name }) : t('trips.stayToChoose', { name: entry.stop.name }),
        detail: entry.stay?.address ?? '',
        time,
      };
    }
    const home = t('trips.home');
    const journey = `${placeName(detail, entry.leg.fromStopId, home)} → ${placeName(detail, entry.leg.toStopId, home)}`;
    const option = entry.option;
    return {
      emoji: option?.mode ? modeEmoji[option.mode] : '🧭',
      title: journey,
      detail: option
        ? [option.name, option.arriveTime && t('trips.arrival', { time: timeLabel(option.arriveTime, locale) }), option.reference && `${t('trips.reference')} ${option.reference}`]
            .filter(Boolean)
            .join(' · ')
        : t('trips.journeyToChoose'),
      time,
    };
  };
}
