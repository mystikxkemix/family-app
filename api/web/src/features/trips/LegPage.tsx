import { useState } from 'react';
import { useI18n } from '../../i18n';
import { navigate } from '../../lib/hooks';
import { formatEuros } from '../../lib/format';
import type { TripDetail, TripOption } from '../../lib/types';
import { EmptyState, IconButton, PageHeader } from '../../components/ui';
import { dayLabel, timeLabel } from './dates';
import { durationLabel, modeEmoji, placeName, transportsOf, tripPath } from './model';
import { OptionButtons, OptionHead } from './OptionActions';
import { OptionEditor } from './OptionEditor';
import type { TripSend } from './useTrip';
import { OptionTickets } from './files';

/** The ways to go from one place to the next, with their duration and price. */
export function LegPage({ detail, legKey, send }: { detail: TripDetail; legKey: string; send: TripSend }) {
  const { t, tp, locale } = useI18n();
  const [editing, setEditing] = useState<{ option?: TripOption; booking?: boolean }>();
  const { trip } = detail;
  const leg = detail.legs.find((item) => item.key === legKey);
  if (!leg) return null;
  const options = transportsOf(detail, leg.fromStopId, leg.toStopId);
  const longest = Math.max(1, ...options.map((option) => option.durationMinutes ?? 0));
  const prices = options.map((option) => option.priceCents).filter((price): price is number => price !== null);
  const cheapest = prices.length > 1 ? Math.min(...prices) : undefined;
  const booked = options.find((option) => option.status === 'booked');

  const home = t('trips.home');
  const from = placeName(detail, leg.fromStopId, home);
  const to = placeName(detail, leg.toStopId, home);
  // "Home" is not a place a map can find: the route links need the home city.
  const realFrom = leg.fromStopId || trip.homeCity ? from : '';
  const realTo = leg.toStopId || trip.homeCity ? to : '';
  const maps = new URLSearchParams({ api: '1', travelmode: 'transit' });
  if (realFrom) maps.set('origin', realFrom);
  if (realTo) maps.set('destination', realTo);

  return (
    <section className="page trips-page">
      <PageHeader
        title={`${from} → ${to}`}
        onBack={() => navigate(tripPath(trip.id))}
        backLabel={trip.name}
        actions={<IconButton icon="plus" label={t('trips.newTransport')} kind="primary" onClick={() => setEditing({})} />}
      />
      <p className="muted small">{[leg.date && dayLabel(leg.date, locale), t('trips.priceFor', { people: tp('trips.people', trip.travellers) })].filter(Boolean).join(' · ')}</p>
      <div className="route-links">
        <a className="button" href={`https://www.google.com/maps/dir/?${maps.toString()}`} target="_blank" rel="noreferrer">
          {t('trips.searchRoutes')}
        </a>
        {realFrom && realTo && (
          <a className="button" href={`https://www.rome2rio.com/map/${encodeURIComponent(realFrom)}/${encodeURIComponent(realTo)}`} target="_blank" rel="noreferrer">
            Rome2Rio
          </a>
        )}
      </div>
      {booked && options.length > 1 && <p className="muted small booked-hint">{t('trips.bookedHint')}</p>}
      {options.length === 0 && <EmptyState icon="trips" title={t('trips.noTransportYet')} body={t('trips.noTransportBody')} />}
      <ul className="cards option-list">
        {options.map((option) => (
          <li key={option.id} className={`card option-card${option.status !== 'option' ? ' selected' : ''}`}>
            <div className="trip-line">
              <h2>
                <span aria-hidden="true">{option.mode ? modeEmoji[option.mode] : ''} </span>
                {option.name}
              </h2>
              <strong className="option-sum">
                {[option.durationMinutes !== null && durationLabel(option.durationMinutes), option.priceCents !== null && formatEuros(option.priceCents, locale)]
                  .filter(Boolean)
                  .join(' · ')}
              </strong>
            </div>
            {option.durationMinutes !== null && (
              <div className="duration-bar" aria-hidden="true">
                <span style={{ width: `${Math.max(3, (option.durationMinutes / longest) * 100)}%` }} />
              </div>
            )}
            <p className="muted small">
              {[
                option.departTime && option.arriveTime
                  ? `${timeLabel(option.departTime, locale)} – ${timeLabel(option.arriveTime, locale)}`
                  : option.departTime && timeLabel(option.departTime, locale),
                option.area,
                option.cancelBy && t('trips.freeUntil', { date: dayLabel(option.cancelBy, locale) }),
                option.reference && `${t('trips.reference')} ${option.reference}`,
              ]
                .filter(Boolean)
                .join(' · ')}
              {cheapest !== undefined && option.priceCents === cheapest && <span className="badge success">{t('trips.cheapest')}</span>}
            </p>
            {option.note && <p className="muted small">{option.note}</p>}
            <div className="option-end">
              <OptionHead option={option} send={send} onEdit={() => setEditing({ option })} />
              <OptionTickets detail={detail} option={option} send={send} />
              <OptionButtons option={option} bookedElsewhere={booked !== undefined && booked.id !== option.id} send={send} onBook={() => setEditing({ option, booking: true })} />
            </div>
          </li>
        ))}
      </ul>
      {editing && (
        <OptionEditor
          slot={{ kind: 'transport', fromStopId: leg.fromStopId, toStopId: leg.toStopId }}
          option={editing.option}
          booking={editing.booking}
          onClose={() => setEditing(undefined)}
          onSave={(body) => (editing.option ? send('PATCH', `options/${editing.option.id}`, body) : send('POST', 'options', body))}
          onDelete={
            editing.option &&
            (() => {
              if (!editing.option || !window.confirm(t('trips.deleteOptionConfirm', { name: editing.option.name }))) return;
              void send('DELETE', `options/${editing.option.id}`);
              setEditing(undefined);
            })
          }
        />
      )}
    </section>
  );
}
