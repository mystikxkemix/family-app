import { useState } from 'react';
import { useI18n } from '../../i18n';
import { formatEuros, mapsLink } from '../../lib/format';
import type { TripDetail, TripSight } from '../../lib/types';
import { IconButton, SwipeRow } from '../../components/ui';
import { Icon } from '../../components/Icon';
import { daysOf, dayLabel, timeLabel } from './dates';
import { durationLabel, sightEmoji } from './model';
import { Heart, StateTag } from './parts';
import { SightEditor } from './SightEditor';
import type { TripSend } from './useTrip';

/** Things to see and do, grouped by stop. */
export function SightsTab({ detail, send }: { detail: TripDetail; send: TripSend }) {
  const { t, locale } = useI18n();
  const { trip, stops, sights } = detail;
  const [editing, setEditing] = useState<{ sight?: TripSight; stopId?: string }>();
  const days = daysOf(trip.startDate, trip.endDate);

  const groups = [
    ...stops.map((stop) => ({ id: stop.id, name: stop.name, items: sights.filter((sight) => sight.stopId === stop.id) })),
    { id: '', name: stops.length > 0 ? t('trips.noStop') : '', items: sights.filter((sight) => !stops.some((stop) => stop.id === sight.stopId)) },
  ].filter((group) => group.items.length > 0);

  const remove = (sight: TripSight) => {
    if (!window.confirm(t('trips.deleteOptionConfirm', { name: sight.name }))) return;
    setEditing(undefined);
    void send('DELETE', `sights/${sight.id}`, undefined, (current) => ({ ...current, sights: current.sights.filter((other) => other.id !== sight.id) }));
  };

  const heart = (sight: TripSight, interested: boolean) => void send('PATCH', `sights/${sight.id}`, { interested });

  return (
    <>
      <div className="tab-tools">
        <IconButton icon="plus" label={t('trips.newSight')} onClick={() => setEditing({})} />
      </div>
      {sights.length === 0 && <p className="muted center">{t('trips.noSights')}</p>}
      {groups.map((group) => (
        <div key={group.id}>
          {group.name && <h2 className="section-title">{group.name}</h2>}
          <ul className="cards">
            {group.items.map((sight) => (
              <SwipeRow
                key={sight.id}
                chevron={false}
                trailing={[
                  { label: t('places.mapsShort'), icon: 'map', tone: 'neutral', onClick: () => window.open(mapsLink(sight.name, sight.address || group.name), '_blank', 'noreferrer') },
                  { label: t('common.delete'), icon: 'trash', tone: 'danger', onClick: () => remove(sight) },
                ]}
              >
                <button type="button" className="row-main" onClick={() => setEditing({ sight })}>
                  <span className="emoji" aria-hidden="true">
                    {sightEmoji[sight.category]}
                  </span>
                  <span className="row-text">
                    <strong>{sight.name}</strong>
                    <span className="muted small">
                      {[
                        sight.durationMinutes !== null && durationLabel(sight.durationMinutes),
                        sight.priceCents !== null && (sight.priceCents === 0 ? t('trips.free') : formatEuros(sight.priceCents, locale)),
                      ]
                        .filter(Boolean)
                        .join(' · ')}
                    </span>
                    <span className="sight-tags">
                      {sight.needsBooking && (sight.booked ? <StateTag state="booked" /> : <StateTag missing={t('trips.toBook')} />)}
                      {sight.date ? (
                        <span className="badge accent">
                          {dayLabel(sight.date, locale)}
                          {sight.time && ` · ${timeLabel(sight.time, locale)}`}
                        </span>
                      ) : (
                        <span className="badge">{t('trips.toPlace')}</span>
                      )}
                    </span>
                  </span>
                </button>
                <div className="row-actions">
                  <Heart compact userIds={sight.interestedUserIds} onToggle={(value) => heart(sight, value)} />
                  {days.length > 0 && !sight.date && (
                    <select
                      className="compact-select keep-on-phone"
                      aria-label={t('trips.placeOn', { name: sight.name })}
                      value=""
                      onChange={(e) => void send('PATCH', `sights/${sight.id}`, { date: e.target.value })}
                    >
                      <option value="">{t('trips.dayShort')}</option>
                      {days.map((day) => (
                        <option key={day} value={day}>
                          {dayLabel(day, locale)}
                        </option>
                      ))}
                    </select>
                  )}
                  <button type="button" className="icon-button danger" aria-label={`${t('common.delete')}: ${sight.name}`} onClick={() => remove(sight)}>
                    <Icon name="trash" size={18} />
                  </button>
                </div>
              </SwipeRow>
            ))}
          </ul>
        </div>
      ))}
      {editing && (
        <SightEditor
          trip={trip}
          stops={stops}
          sight={editing.sight}
          stopId={editing.stopId}
          onClose={() => setEditing(undefined)}
          onSave={(body) => (editing.sight ? send('PATCH', `sights/${editing.sight.id}`, body) : send('POST', 'sights', body))}
          onDelete={editing.sight && (() => editing.sight && remove(editing.sight))}
        />
      )}
    </>
  );
}
