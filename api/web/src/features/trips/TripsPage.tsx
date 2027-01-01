import { useState } from 'react';
import { useI18n } from '../../i18n';
import { tripsApi } from '../../lib/api';
import { navigate, useLoader } from '../../lib/hooks';
import { formatEuros } from '../../lib/format';
import type { TripSummary } from '../../lib/types';
import { useFeedback } from '../../components/Feedback';
import { EmptyState, IconButton, Loading, PageHeader } from '../../components/ui';
import { daysBetween, rangeLabel, today } from './dates';
import { tripPath } from './model';
import { Cover, Heart, MonthStrip } from './parts';
import { PlanSheet } from './PlanSheet';
import { QuickAdd } from './QuickAdd';

/** The next trip, the ideas for later, the other planned trips and the past ones. */
export function TripsPage() {
  const { t, tp, locale } = useI18n();
  const { run } = useFeedback();
  const trips = useLoader(() => tripsApi.list());
  const [adding, setAdding] = useState(false);
  const [planning, setPlanning] = useState<TripSummary>();

  const all = trips.data ?? [];
  const now = today();
  const planned = all.filter((trip) => trip.status === 'planned').sort((a, b) => a.startDate.localeCompare(b.startDate));
  // The next one is the first that is not over yet.
  const next = planned.find((trip) => trip.endDate >= now);
  const others = planned.filter((trip) => trip !== next);
  const ideas = all.filter((trip) => trip.status === 'idea');
  const done = all.filter((trip) => trip.status === 'done');

  const heart = (trip: TripSummary, interested: boolean) =>
    void run(async () => {
      const answer = await tripsApi.send('PATCH', trip.id, '', { interested });
      trips.setData((current) => current?.map((other) => (other.id === trip.id ? { ...other, ...answer.trip } : other)));
    });

  const countdown = (trip: TripSummary): string => {
    const days = daysBetween(now, trip.startDate);
    if (days > 0) return tp('trips.inDays', days);
    return days === 0 ? t('trips.startsToday') : t('trips.ongoing');
  };

  const row = (trip: TripSummary) => (
    <li key={trip.id} className="card">
      <button type="button" className="row-card trip-row" onClick={() => navigate(tripPath(trip.id))}>
        <span className="emoji" aria-hidden="true">
          {trip.emoji || '🧳'}
        </span>
        <span className="row-text grow-text">
          <strong>{trip.name}</strong>
          <span className="muted small">
            {[trip.startDate && rangeLabel(trip.startDate, trip.endDate, locale), trip.nights > 0 && tp('trips.nights', trip.nights)]
              .filter(Boolean)
              .join(' · ')}
          </span>
        </span>
      </button>
    </li>
  );

  return (
    <section className="page trips-page">
      <PageHeader title={t('trips.title')} actions={
          <>
            <IconButton icon="map" label={t('trips.worldMap')} onClick={() => navigate('/trips/world')} />
            <IconButton icon="plus" label={t('trips.newIdea')} kind="primary" onClick={() => setAdding(true)} />
          </>
        }
      />
      {trips.loading && <Loading />}
      {trips.data && all.length === 0 && <EmptyState icon="trips" title={t('trips.emptyTitle')} body={t('trips.emptyBody')} />}

      {next && (
        <button type="button" className="trip-hero" onClick={() => navigate(tripPath(next.id))}>
          <Cover trip={next}>
            <h2>{next.name}</h2>
            <p>
              {[
                rangeLabel(next.startDate, next.endDate, locale),
                countdown(next),
                next.missingCount > 0 ? tp('trips.toFind', next.missingCount) : t('trips.allSet'),
              ].join(' · ')}
            </p>
            {next.stopNames.length > 0 && <p className="trip-hero-stops">{next.stopNames.join(' → ')}</p>}
          </Cover>
        </button>
      )}

      {others.length > 0 && (
        <div>
          <h2 className="section-title">{t('trips.otherPlanned')}</h2>
          <ul className="cards">{others.map(row)}</ul>
        </div>
      )}

      {ideas.length > 0 && (
        <div>
          <h2 className="section-title">{t('trips.ideas')}</h2>
          <ul className="trip-ideas">
            {ideas.map((trip) => (
              <li key={trip.id} className="card trip-idea">
                <button type="button" className="trip-idea-open" onClick={() => navigate(tripPath(trip.id))} aria-label={trip.name}>
                  <Cover trip={trip} small />
                </button>
                <div className="trip-idea-body">
                  <div className="trip-line">
                    <button type="button" className="trip-link-button trip-name" onClick={() => navigate(tripPath(trip.id))}>
                      {trip.name}
                    </button>
                    <Heart userIds={trip.interestedUserIds} onToggle={(value) => heart(trip, value)} />
                  </div>
                  <p className="muted small">
                    {[trip.duration, trip.budgetCents !== null && t('trips.about', { amount: formatEuros(trip.budgetCents, locale) })]
                      .filter(Boolean)
                      .join(' · ')}
                  </p>
                  <MonthStrip months={trip.months} />
                  {trip.note && <p className="muted small clamp">{trip.note}</p>}
                  <div className="trip-line trip-idea-end">
                    <span className="muted small">{trip.links.length > 0 ? tp('trips.links', trip.links.length) : ''}</span>
                    <button type="button" className="button" onClick={() => setPlanning(trip)}>
                      {t('trips.plan')}
                    </button>
                  </div>
                </div>
              </li>
            ))}
          </ul>
        </div>
      )}

      {done.length > 0 && (
        <div>
          <h2 className="section-title">{t('trips.done')}</h2>
          <ul className="cards">{done.map(row)}</ul>
        </div>
      )}

      {adding && <QuickAdd onClose={() => setAdding(false)} onDone={() => void trips.reload()} />}
      {planning && (
        <PlanSheet
          trip={planning}
          onClose={() => setPlanning(undefined)}
          onPlan={async (body) => {
            const ok = await run(() => tripsApi.send('PATCH', planning.id, '', body));
            if (ok) navigate(tripPath(planning.id));
            return ok;
          }}
        />
      )}
    </section>
  );
}
