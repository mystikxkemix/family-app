import { useState } from 'react';
import { useI18n } from '../../i18n';
import { navigate } from '../../lib/hooks';
import { formatEuros, mapsLink } from '../../lib/format';
import type { TripDetail, TripOption } from '../../lib/types';
import { EmptyState, IconButton, PageHeader } from '../../components/ui';
import { dayLabel, shortRangeLabel } from './dates';
import { staysOf, tripPath, webLink } from './model';
import { OptionButtons, OptionHead } from './OptionActions';
import { OptionEditor } from './OptionEditor';
import type { TripSend } from './useTrip';
import { OptionTickets } from './files';

/** The places to sleep at one stop, side by side. */
export function StayPage({ detail, stopId, send }: { detail: TripDetail; stopId: string; send: TripSend }) {
  const { t, tp, locale } = useI18n();
  const [editing, setEditing] = useState<{ option?: TripOption; booking?: boolean }>();
  const { trip } = detail;
  const stop = detail.stops.find((item) => item.id === stopId);
  if (!stop) return null;
  const options = staysOf(detail, stopId);
  const prices = options.map((option) => option.priceCents).filter((price): price is number => price !== null);
  const cheapest = prices.length > 1 ? Math.min(...prices) : undefined;
  const booked = options.find((option) => option.status === 'booked');

  return (
    <section className="page trips-page">
      <PageHeader
        title={t('trips.staysIn', { name: stop.name })}
        onBack={() => navigate(tripPath(trip.id))}
        backLabel={trip.name}
        actions={<IconButton icon="plus" label={t('trips.newStay')} kind="primary" onClick={() => setEditing({})} />}
      />
      <p className="muted small">
        {[stop.arriveDate && shortRangeLabel(stop.arriveDate, stop.leaveDate, locale), tp('trips.nights', stop.nights), tp('trips.people', trip.travellers)]
          .filter(Boolean)
          .join(' · ')}
      </p>
      {booked && options.length > 1 && <p className="muted small booked-hint">{t('trips.bookedHint')}</p>}
      {options.length === 0 && <EmptyState icon="trips" title={t('trips.noStayYet')} body={t('trips.noStayBody')} />}
      <ul className="option-grid">
        {options.map((option) => (
          <li key={option.id} className={`card option-card${option.status !== 'option' ? ' selected' : ''}`}>
            <h2>{option.name}</h2>
            {option.area && <p className="muted small">{option.area}</p>}
            <p className="option-price">{option.priceCents === null ? t('trips.noPrice') : formatEuros(option.priceCents, locale)}</p>
            <p className="muted small">
              {option.priceCents !== null && stop.nights > 0 && t('trips.perNight', { amount: formatEuros(Math.round(option.priceCents / stop.nights), locale) })}
              {cheapest !== undefined && option.priceCents === cheapest && <span className="badge success">{t('trips.cheapest')}</span>}
            </p>
            <dl className="option-facts">
              {option.breakfast && (
                <>
                  <dt>{t('trips.breakfast')}</dt>
                  <dd>{option.breakfast}</dd>
                </>
              )}
              {option.cancelBy && (
                <>
                  <dt>{t('trips.cancellation')}</dt>
                  <dd>{t('trips.freeUntil', { date: dayLabel(option.cancelBy, locale) })}</dd>
                </>
              )}
              {option.reference && (
                <>
                  <dt>{t('trips.reference')}</dt>
                  <dd>{option.reference}</dd>
                </>
              )}
              {option.address && (
                <>
                  <dt>{t('trips.address')}</dt>
                  <dd>
                    <a href={webLink(mapsLink(option.name, option.address))} target="_blank" rel="noreferrer">
                      {option.address}
                    </a>
                  </dd>
                </>
              )}
              {option.phone && (
                <>
                  <dt>{t('trips.phone')}</dt>
                  <dd>
                    <a href={`tel:${option.phone.replace(/[^+\d]/g, '')}`}>{option.phone}</a>
                  </dd>
                </>
              )}
            </dl>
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
          slot={{ kind: 'stay', stopId }}
          option={editing.option}
          booking={editing.booking}
          near={stop.name}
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
