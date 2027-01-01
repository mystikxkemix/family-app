import { useState } from 'react';
import { useI18n } from '../../i18n';
import { navigate } from '../../lib/hooks';
import type { TripDetail, TripSight, TripWeather } from '../../lib/types';
import { EmptyState } from '../../components/ui';
import { daysOf, dayLabel } from './dates';
import { entriesOf, stopOfDay, type DayEntry } from './day';
import { useDayText } from './dayText';
import { legKey, sightEmoji, tripPath } from './model';
import { SightEditor } from './SightEditor';
import type { TripSend } from './useTrip';
import { EntryTicket } from './files';
import { DayWeather, WeatherCards, weatherOfDay } from './weather';

/** One card per day, and the sights still to place. */
export function ProgrammeTab({ detail, send, weather, onPlan }: { detail: TripDetail; send: TripSend; weather?: TripWeather; onPlan: () => void }) {
  const { t, locale } = useI18n();
  const { trip, stops, sights } = detail;
  const [editing, setEditing] = useState<TripSight>();
  const text = useDayText(detail);
  const days = daysOf(trip.startDate, trip.endDate);

  if (days.length === 0) {
    return (
      <EmptyState
        icon="events"
        title={t('trips.noDatesTitle')}
        body={t('trips.noDatesBody')}
        action={
          <button type="button" className="button button-primary" onClick={onPlan}>
            {t('trips.plan')}
          </button>
        }
      />
    );
  }

  // Without a day, or with a day that is no longer in the trip.
  const toPlace = sights.filter((sight) => !sight.date || !days.includes(sight.date));

  const daysFor = (sight: TripSight): string[] => {
    const stop = stops.find((item) => item.id === sight.stopId);
    return stop?.arriveDate ? daysOf(stop.arriveDate, stop.leaveDate) : days;
  };

  const place = (sight: TripSight, date: string) =>
    void send('PATCH', `sights/${sight.id}`, { date }, (current) => ({
      ...current,
      sights: current.sights.map((other) => (other.id === sight.id ? { ...other, date } : other)),
    }));

  const open = (entry: DayEntry) => {
    if (entry.kind === 'sight') setEditing(entry.sight);
    else if (entry.kind === 'arrival') navigate(tripPath(trip.id, 'stay', entry.stop.id));
    else navigate(tripPath(trip.id, 'leg', legKey(entry.leg.fromStopId, entry.leg.toStopId)));
  };

  return (
    <div className="trip-columns">
      <div className="trip-main">
        <WeatherCards detail={detail} weather={weather} />
        <ol className="day-list">
        {days.map((day) => {
          const entries = entriesOf(detail, day);
          const sky = weatherOfDay(detail, weather, day);
          return (
            <li key={day} className="card day-card">
              <div className="trip-line">
                <h2 className="capitalize">{dayLabel(day, locale)}</h2>
                <span className="day-head-end">
                  <span className="muted small">{stopOfDay(detail, day)?.name}</span>
                  {sky && <DayWeather day={sky} />}
                </span>
              </div>
              {entries.length === 0 && <p className="muted small">{t('trips.freeDay')}</p>}
              <ul>
                {entries.map((entry) => {
                  const line = text(entry);
                  return (
                    <li key={entry.key} className="day-line">
                      <button type="button" className={`day-entry${entry.kind === 'sight' && entry.sight.done ? ' done' : ''}`} onClick={() => open(entry)}>
                        <span className="day-time muted">{line.time}</span>
                        <span aria-hidden="true">{line.emoji}</span>
                        <span className="row-text">
                          <span>{line.title}</span>
                          {line.detail && <span className="muted small">{line.detail}</span>}
                        </span>
                      </button>
                      <EntryTicket detail={detail} entry={entry} />
                    </li>
                  );
                })}
              </ul>
            </li>
          );
        })}
        </ol>
      </div>
      <div className="trip-side first-on-phone">
        <div className="card to-place">
          <h2>{t('trips.toPlaceCount', { count: toPlace.length })}</h2>
          {toPlace.length === 0 && <p className="muted small">{t('trips.allPlaced')}</p>}
          <ul>
            {toPlace.map((sight) => (
              <li key={sight.id}>
                <button type="button" className="trip-link-button" onClick={() => setEditing(sight)}>
                  <span aria-hidden="true">{sightEmoji[sight.category]}</span> {sight.name}
                </button>
                <select aria-label={t('trips.placeOn', { name: sight.name })} value="" onChange={(e) => place(sight, e.target.value)}>
                  <option value="">{t('trips.chooseDay')}</option>
                  {daysFor(sight).map((day) => (
                    <option key={day} value={day}>
                      {dayLabel(day, locale)}
                    </option>
                  ))}
                </select>
              </li>
            ))}
          </ul>
        </div>
      </div>
      {editing && (
        <SightEditor
          trip={trip}
          stops={stops}
          sight={editing}
          onClose={() => setEditing(undefined)}
          onSave={(body) => send('PATCH', `sights/${editing.id}`, body)}
          onDelete={() => {
            if (!window.confirm(t('trips.deleteOptionConfirm', { name: editing.name }))) return;
            void send('DELETE', `sights/${editing.id}`);
            setEditing(undefined);
          }}
        />
      )}
    </div>
  );
}
