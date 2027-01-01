import { useState, type FormEvent } from 'react';
import { useI18n } from '../../i18n';
import { navigate } from '../../lib/hooks';
import { formatEuros } from '../../lib/format';
import { moveId, useReorder } from '../../lib/reorder';
import type { TripDetail, TripLeg, TripMissing, TripOption, TripStop } from '../../lib/types';
import { Icon } from '../../components/Icon';
import { dayLabel, shortRangeLabel, timeLabel } from './dates';
import { locate } from './geocode';
import { durationLabel, legKey, modeEmoji, placeName, selectedStay, stayEmoji, staysOf, stopById, tripPath } from './model';
import { StateTag } from './parts';
import { StopEditor } from './StopEditor';
import { TripMap } from './TripMap';
import type { TripSend } from './useTrip';

/** The route: journeys and stops in order, what is missing, and the map. */
export function StepsTab({ detail, send }: { detail: TripDetail; send: TripSend }) {
  const { t, tp, locale, lang } = useI18n();
  const { trip, stops, legs, options, missing } = detail;
  const [name, setName] = useState('');
  const [nights, setNights] = useState('2');
  const [editing, setEditing] = useState<TripStop>();

  const home = t('trips.home');
  const end = (stopId: string) => placeName(detail, stopId, home);

  /** Saves the position of a stop found from its name; nothing happens when it is not found. */
  const place = async (stopId: string, stopName: string, moved: boolean) => {
    const found = await locate(stopName, lang);
    if (found) await send('PATCH', `stops/${stopId}`, found);
    else if (moved) await send('PATCH', `stops/${stopId}`, { clear: ['lat', 'lon'], countryCode: '' });
  };

  const add = async (event: FormEvent) => {
    event.preventDefault();
    const stopName = name.trim();
    if (!stopName) return;
    setName('');
    const known = new Set(stops.map((stop) => stop.id));
    let created: TripStop | undefined;
    await send('POST', 'stops', { name: stopName, nights: Math.min(60, Math.max(0, Number(nights) || 0)) }, undefined, (answer) => {
      created = answer.stops.find((stop) => !known.has(stop.id));
    });
    if (created) await place(created.id, stopName, false);
  };

  const order = stops.map((stop) => stop.id);
  const saveOrder = (ids: string[]) =>
    void send('PUT', 'stops/order', { ids }, (current) => ({
      ...current,
      stops: ids.map((id) => stopById(current.stops, id)).filter((stop): stop is TripStop => stop !== undefined),
    }));
  const reorder = useReorder(order, saveOrder);

  const changeNights = (stop: TripStop, next: number) =>
    void send('PATCH', `stops/${stop.id}`, { nights: next }, (current) => ({
      ...current,
      stops: current.stops.map((other) => (other.id === stop.id ? { ...other, nights: next } : other)),
    }));

  const removeStop = (stop: TripStop) => {
    // Its stays and journeys go with it: say so when some are already booked.
    const booked = options.some((option) => option.status === 'booked' && [option.stopId, option.fromStopId, option.toStopId].includes(stop.id));
    const question = [t('trips.deleteStopConfirm', { name: stop.name }), booked && t('trips.deleteStopBooked')].filter(Boolean).join('\n');
    if (!window.confirm(question)) return;
    setEditing(undefined);
    void send('DELETE', `stops/${stop.id}`);
  };

  const optionSummary = (option: TripOption): string =>
    [
      option.name,
      option.departTime && timeLabel(option.departTime, locale),
      option.durationMinutes !== null && durationLabel(option.durationMinutes),
      option.priceCents !== null && formatEuros(option.priceCents, locale),
    ]
      .filter(Boolean)
      .join(' · ');

  const legRow = (leg: TripLeg) => {
    const selected = options.find((option) => option.id === leg.selectedOptionId);
    return (
      <button type="button" key={leg.key} className="trip-leg" onClick={() => navigate(tripPath(trip.id, 'leg', leg.key))}>
        <span className="emoji" aria-hidden="true">
          {selected?.mode ? modeEmoji[selected.mode] : '🧭'}
        </span>
        <span className="row-text grow-text">
          <strong>
            {end(leg.fromStopId)} → {end(leg.toStopId)}
          </strong>
          <span className="muted small">
            {[leg.date && dayLabel(leg.date, locale), selected ? optionSummary(selected) : leg.optionCount > 0 && tp('trips.options', leg.optionCount)]
              .filter(Boolean)
              .join(' · ')}
          </span>
        </span>
        <StateTag state={selected?.status} missing={leg.optionCount > 0 ? t('trips.toChoose') : t('trips.toFindTag')} />
        <Icon name="chevron" size={16} />
      </button>
    );
  };

  const stopCard = (stop: TripStop, index: number) => {
    const stay = selectedStay(detail, stop.id);
    const count = staysOf(detail, stop.id).length;
    return (
      <div key={stop.id} className={`card trip-stop${reorder.rowClass(stop.id)}`} {...(reorder.rowProps(stop.id) as object)}>
        <span className="stop-dot" aria-hidden="true">
          {index + 1}
        </span>
        <div className="stop-body">
          <div className="trip-line">
            <button type="button" className="trip-link-button trip-name" onClick={() => setEditing(stop)} aria-label={`${t('trips.editStop')}: ${stop.name}`}>
              {stop.name}
              <Icon name="edit" size={14} />
            </button>
            <span className="muted small">
              {[stop.arriveDate && shortRangeLabel(stop.arriveDate, stop.leaveDate, locale), tp('trips.nights', stop.nights)].filter(Boolean).join(' · ')}
            </span>
          </div>
          {stop.note && <p className="muted small">{stop.note}</p>}
          {stop.nights > 0 && (
            <div className="trip-line">
              <span className="stop-stay">
                <span aria-hidden="true">{stayEmoji}</span>
                <span>{stay ? stay.name : count > 0 ? tp('trips.stayOptions', count) : t('trips.noStay')}</span>
              </span>
              <StateTag state={stay?.status} missing={count > 0 ? t('trips.toChoose') : t('trips.toFindTag')} />
            </div>
          )}
          <div className="trip-line stop-tools">
            <button type="button" className="button" onClick={() => navigate(tripPath(trip.id, 'stay', stop.id))}>
              {t('trips.compareStays')}
            </button>
            <span className="stepper" role="group" aria-label={t('trips.nightsIn', { name: stop.name })}>
              <button type="button" aria-label={t('trips.lessNights')} disabled={stop.nights <= 0} onClick={() => changeNights(stop, stop.nights - 1)}>
                −
              </button>
              <span aria-live="polite">{stop.nights} 🌙</span>
              <button type="button" aria-label={t('trips.moreNights')} disabled={stop.nights >= 60} onClick={() => changeNights(stop, stop.nights + 1)}>
                +
              </button>
            </span>
            {stops.length > 1 && (
              <span className="stepper">
                <button type="button" aria-label={t('trips.moveUp')} disabled={index === 0} onClick={() => saveOrder(moveId(order, stop.id, order[index - 1]))}>
                  ↑
                </button>
                <button type="button" aria-label={t('trips.moveDown')} disabled={index === stops.length - 1} onClick={() => saveOrder(moveId(order, stop.id, order[index + 1]))}>
                  ↓
                </button>
              </span>
            )}
            {stops.length > 1 && (
              <span className="drag-handle" {...reorder.handleProps(stop.id)} role="button" tabIndex={0} aria-label={t('lists.reorder')} title={t('lists.reorder')}>
                <Icon name="grip" size={18} />
              </span>
            )}
          </div>
        </div>
      </div>
    );
  };

  // Journeys whose two places are no longer one after the other.
  const legKeys = new Set(legs.map((leg) => leg.key));
  const otherKeys = [...new Set(options.filter((option) => option.kind === 'transport').map((option) => legKey(option.fromStopId, option.toStopId)))].filter(
    (key) => !legKeys.has(key),
  );
  const others = options.filter((option) => option.kind === 'transport' && otherKeys.includes(legKey(option.fromStopId, option.toStopId)));

  const missingText = (item: TripMissing): { title: string; body: string; path: string } => {
    if (item.kind === 'stay') {
      return {
        title: t(item.optionCount > 0 ? 'trips.chooseStay' : 'trips.findStay', { name: item.name }),
        body: item.optionCount > 0 ? tp('trips.options', item.optionCount) : t('trips.noOption'),
        path: tripPath(trip.id, 'stay', item.stopId),
      };
    }
    if (item.kind === 'transport') {
      const leg = legs.find((other) => other.key === item.legKey);
      const journey = leg ? `${end(leg.fromStopId)} → ${end(leg.toStopId)}` : item.name;
      return {
        title: t(item.optionCount > 0 ? 'trips.chooseJourney' : 'trips.findJourney', { name: journey }),
        body: item.optionCount > 0 ? tp('trips.options', item.optionCount) : t('trips.noOption'),
        path: tripPath(trip.id, 'leg', item.legKey),
      };
    }
    return {
      title: t(item.kind === 'booking' ? 'trips.bookSight' : 'trips.moveSight', { name: item.name }),
      body: item.kind === 'booking' ? t('trips.needsBooking') : t('trips.outsideDates'),
      path: tripPath(trip.id, 'see'),
    };
  };

  return (
    <div className="trip-columns">
      <div className="trip-main">
        {legs.length > 0 && legRow(legs[0])}
        {stops.map((stop, index) => {
          const after = legs.find((leg) => leg.fromStopId === stop.id);
          return (
            <div key={stop.id}>
              {stopCard(stop, index)}
              {after && legRow(after)}
            </div>
          );
        })}
        {stops.length === 0 && <p className="muted center">{t('trips.noStops')}</p>}
        {stops.length < 30 && (
          <form className="add-row card stop-add" onSubmit={(event) => void add(event)}>
            <Icon name="plus" />
            <input value={name} onChange={(e) => setName(e.target.value)} placeholder={t('trips.addStop')} aria-label={t('trips.addStop')} maxLength={80} />
            <input className="stop-add-nights" type="number" min={0} max={60} inputMode="numeric" value={nights} onChange={(e) => setNights(e.target.value)} aria-label={t('trips.nightsField')} />
            <span aria-hidden="true">🌙</span>
            <button type="submit" className="button button-primary" disabled={name.trim() === ''}>
              {t('common.add')}
            </button>
          </form>
        )}
        {others.length > 0 && (
          <div>
            <h2 className="section-title">{t('trips.otherJourneys')}</h2>
            <ul className="cards">
              {others.map((option) => (
                <li key={option.id} className="card">
                  <div className="row-card trip-row">
                    <span className="emoji" aria-hidden="true">
                      {option.mode ? modeEmoji[option.mode] : '🧭'}
                    </span>
                    <span className="row-text grow-text">
                      <strong>
                        {end(option.fromStopId)} → {end(option.toStopId)}
                      </strong>
                      <span className="muted small">{optionSummary(option)}</span>
                    </span>
                    <button type="button" className="icon-button danger keep-on-phone" aria-label={`${t('common.delete')}: ${option.name}`} onClick={() => void send('DELETE', `options/${option.id}`)}>
                      <Icon name="trash" size={18} />
                    </button>
                  </div>
                </li>
              ))}
            </ul>
          </div>
        )}
      </div>
      <div className="trip-side">
        <TripMap detail={detail} />
        {missing.length > 0 && (
          <div className="card trip-missing">
            <h2>{t('trips.whatIsMissing')}</h2>
            <ul>
              {missing.map((item) => {
                const text = missingText(item);
                return (
                  <li key={`${item.kind}-${item.stopId}-${item.legKey}-${item.sightId}`}>
                    <button type="button" onClick={() => navigate(text.path)}>
                      <span className="row-text">
                        <strong>{text.title}</strong>
                        <span className="muted small">{text.body}</span>
                      </span>
                    </button>
                  </li>
                );
              })}
            </ul>
          </div>
        )}
      </div>
      {editing && (
        <StopEditor
          stop={editing}
          onClose={() => setEditing(undefined)}
          onSave={async (body) => {
            const renamed = body.name !== editing.name;
            const ok = await send('PATCH', `stops/${editing.id}`, body);
            if (ok && renamed) void place(editing.id, body.name, editing.lat !== null);
            return ok;
          }}
          onDelete={() => removeStop(editing)}
        />
      )}
    </div>
  );
}
