import { useI18n } from '../../i18n';
import { mapsLink } from '../../lib/format';
import type { TripDetail, TripSight, TripWeather } from '../../lib/types';
import { CheckCircle, Icon } from '../../components/Icon';
import { longDayLabel, today } from './dates';
import { entriesOf, stopOfDay, type DayEntry } from './day';
import { useDayText } from './dayText';
import { placeName, selectedStay, sightEmoji } from './model';
import type { TripSend } from './useTrip';
import { EntryTicket, TicketButton } from './files';
import { DayWeather, WeatherCredit, weatherOfDay } from './weather';

const nowTime = () => new Date().toTimeString().slice(0, 5);

/** What to do now, the day, tonight's stay, and ideas for a free moment. */
export function TodayView({ detail, send, weather }: { detail: TripDetail; send: TripSend; weather?: TripWeather }) {
  const { t, locale } = useI18n();
  const text = useDayText(detail);
  const day = today();
  const entries = entriesOf(detail, day);
  const stop = stopOfDay(detail, day);
  const sky = weatherOfDay(detail, weather, day);
  // Tonight: not on the day we leave the last stop.
  const tonight = stop && day < stop.leaveDate ? stop : undefined;
  const stay = tonight && selectedStay(detail, tonight.id);
  const ideas = detail.sights.filter((sight) => !sight.date && !sight.done && (!sight.stopId || sight.stopId === stop?.id));

  // The first thing not done: sights stay until they are checked, journeys until their time.
  const now = nowTime();
  const next = entries.find((entry) => (entry.kind === 'sight' ? !entry.sight.done : !entry.time || entry.time >= now));

  const check = (sight: TripSight) =>
    void send('PATCH', `sights/${sight.id}`, { done: !sight.done }, (current) => ({
      ...current,
      sights: current.sights.map((other) => (other.id === sight.id ? { ...other, done: !sight.done } : other)),
    }));

  const route = (entry: DayEntry): string | undefined => {
    if (entry.kind === 'sight') return mapsLink(entry.sight.name, entry.sight.address || stop?.name || '');
    if (entry.kind === 'arrival') return entry.stay && mapsLink(entry.stay.name, entry.stay.address);
    return mapsLink(placeName(detail, entry.leg.fromStopId, ''), entry.option?.area ?? '');
  };

  const nextText = next && text(next);
  const nextRoute = next && route(next);

  return (
    <div className="trip-columns today">
      <div className="trip-main">
        <div className="trip-line today-head">
          <h2 className="capitalize today-title">{[longDayLabel(day, locale), stop?.name].filter(Boolean).join(', ')}</h2>
          {sky && <DayWeather day={sky} />}
        </div>
        {nextText ? (
          <div className="next-card">
            <span>{nextText.time ? t('trips.nextAt', { time: nextText.time }) : t('trips.next')}</span>
            <strong>
              {nextText.emoji} {nextText.title}
            </strong>
            {nextText.detail && <span>{nextText.detail}</span>}
            {nextRoute && (
              <a className="button" href={nextRoute} target="_blank" rel="noreferrer">
                <Icon name="map" size={18} /> {t('trips.goThere')}
              </a>
            )}
          </div>
        ) : (
          <div className="card form-card">
            <strong>{t('trips.dayDone')}</strong>
          </div>
        )}
        {entries.length > 0 && (
          <div className="card day-card">
            <h2>{t('trips.today')}</h2>
            <ul>
              {entries.map((entry) => {
                const line = text(entry);
                return (
                  <li key={entry.key} className="today-entry">
                    {entry.kind === 'sight' ? (
                      <button type="button" className={`today-check${entry.sight.done ? ' on' : ''}`} aria-pressed={entry.sight.done} aria-label={`${t('tasks.status.done')}: ${line.title}`} onClick={() => check(entry.sight)}>
                        <CheckCircle checked={entry.sight.done} />
                      </button>
                    ) : (
                      <span className="today-check" aria-hidden="true">
                        {line.emoji}
                      </span>
                    )}
                    <span className={`row-text grow-text${entry.kind === 'sight' && entry.sight.done ? ' done' : ''}`}>
                      <span>{line.title}</span>
                      {line.detail && <span className="muted small">{line.detail}</span>}
                    </span>
                    <span className="muted small">{line.time}</span>
                    <EntryTicket detail={detail} entry={entry} />
                  </li>
                );
              })}
            </ul>
          </div>
        )}
      </div>
      <div className="trip-side">
        {tonight && (
          <div className="card form-card">
            <h2>{t('trips.tonight')}</h2>
            {stay ? (
              <>
                <strong>{stay.name}</strong>
                <span className="muted small">{[stay.address || stay.area, stay.reference && `${t('trips.reference')} ${stay.reference}`].filter(Boolean).join(' · ')}</span>
                <div className="option-buttons">
                  <TicketButton tripId={detail.trip.id} files={detail.files.filter((file) => file.optionId === stay.id)} name={stay.name} />
                  {stay.phone && (
                    <a className="button" href={`tel:${stay.phone.replace(/[^+\d]/g, '')}`}>
                      {t('trips.call')}
                    </a>
                  )}
                  <a className="button" href={mapsLink(stay.name, stay.address || tonight.name)} target="_blank" rel="noreferrer">
                    <Icon name="map" size={18} /> {t('places.mapsShort')}
                  </a>
                </div>
              </>
            ) : (
              <span className="muted small">{t('trips.noStay')}</span>
            )}
          </div>
        )}
        {ideas.length > 0 && (
          <div className="card form-card">
            <h2>{t('trips.freeMoment')}</h2>
            <ul className="idea-list">
              {ideas.map((sight) => (
                <li key={sight.id}>
                  <a href={mapsLink(sight.name, sight.address || stop?.name || '')} target="_blank" rel="noreferrer">
                    <span aria-hidden="true">{sightEmoji[sight.category]}</span> {sight.name}
                  </a>
                </li>
              ))}
            </ul>
          </div>
        )}
        {sky && <WeatherCredit />}
      </div>
    </div>
  );
}
