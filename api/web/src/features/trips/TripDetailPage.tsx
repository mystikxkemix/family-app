import { useState } from 'react';
import { useI18n } from '../../i18n';
import { formatEuros } from '../../lib/format';
import { tripsApi } from '../../lib/api';
import { navigate } from '../../lib/hooks';
import { useFeedback } from '../../components/Feedback';
import { IconButton, Loading, PageHeader, Segmented } from '../../components/ui';
import { daysBetween, rangeLabel, today } from './dates';
import { tripPath, tripTabs, type TripTab } from './model';
import { Cover, ExternalLink, Heart, MonthStrip } from './parts';
import { useTrip } from './useTrip';
import { useWeather } from './weather';
import { BudgetTab } from './BudgetTab';
import { LegPage } from './LegPage';
import { PlanSheet } from './PlanSheet';
import { PrepareTab } from './PrepareTab';
import { ProgrammeTab } from './ProgrammeTab';
import { QuickAdd } from './QuickAdd';
import { SightsTab } from './SightsTab';
import { StayPage } from './StayPage';
import { StepsTab } from './StepsTab';
import { TodayView } from './TodayView';
import { TripEditor } from './TripEditor';

/**
 * One trip or idea. The path after the id is the tab ("see", "budget"...) or a
 * comparison ("stay/<stopId>", "leg/<legKey>").
 */
export function TripDetailPage({ tripId, rest }: { tripId: string; rest: string }) {
  const { t, tp, locale } = useI18n();
  const { run } = useFeedback();
  const { data: detail, loading, send, reload } = useTrip(tripId);
  const [editing, setEditing] = useState(false);
  const [planning, setPlanning] = useState(false);
  const [adding, setAdding] = useState(false);
  const weather = useWeather(detail);

  if (!detail) {
    return (
      <section className="page">
        <PageHeader title="" onBack={() => navigate('/trips')} backLabel={t('trips.title')} />
        {loading ? <Loading /> : <p className="muted center">{t('err.network')}</p>}
      </section>
    );
  }

  const { trip } = detail;
  const now = today();
  // The "today" view exists only while a planned trip is running.
  const during = trip.status === 'planned' && trip.startDate !== '' && trip.startDate <= now && now <= trip.endDate;
  const [section, id] = rest.split('/');
  if (section === 'stay' && detail.stops.some((stop) => stop.id === id)) return <StayPage detail={detail} stopId={id} send={send} />;
  if (section === 'leg' && detail.legs.some((leg) => leg.key === id)) return <LegPage detail={detail} legKey={id} send={send} />;

  const tabs: TripTab[] = during ? ['today', ...tripTabs] : [...tripTabs];
  const fallback: TripTab = during ? 'today' : 'steps';
  const tab: TripTab = (tabs as string[]).includes(section) ? (section as TripTab) : fallback;

  const remove = () => {
    if (!window.confirm(t('trips.deleteConfirm', { name: trip.name }))) return;
    void run(() => tripsApi.remove(trip.id)).then((ok) => {
      if (ok) navigate('/trips');
    });
  };

  const facts: string[] = [];
  // An idea shows no dates, also when it was a planned trip before.
  if (trip.startDate && trip.status !== 'idea') {
    facts.push(rangeLabel(trip.startDate, trip.endDate, locale));
    if (trip.nights > 0) facts.push(tp('trips.nights', trip.nights));
    const days = daysBetween(now, trip.startDate);
    if (trip.status === 'planned' && days > 0) facts.push(tp('trips.inDays', days));
    if (during) facts.push(t('trips.dayOf', { day: daysBetween(trip.startDate, now) + 1, total: trip.nights + 1 }));
  } else {
    if (trip.duration) facts.push(trip.duration);
    if (trip.budgetCents !== null) facts.push(t('trips.about', { amount: formatEuros(trip.budgetCents, locale) }));
  }

  return (
    <section className="page trips-page trip-detail">
      <PageHeader
        title={`${trip.emoji} ${trip.name}`.trim()}
        onBack={() => navigate('/trips')}
        backLabel={t('trips.title')}
        actions={
          <>
            <IconButton icon="plus" label={t('trips.quickAdd')} onClick={() => setAdding(true)} compact />
            <IconButton icon="edit" label={t('trips.edit')} onClick={() => setEditing(true)} compact />
          </>
        }
      />
      <Cover trip={trip}>
        <p>{facts.join(' · ') || t(`trips.status.${trip.status}`)}</p>
      </Cover>

      {(trip.status === 'idea' || trip.note || trip.links.length > 0) && (
        <div className="card trip-about">
          {trip.status === 'idea' && (
            <div className="trip-line">
              <Heart userIds={trip.interestedUserIds} onToggle={(interested) => void send('PATCH', '', { interested })} />
              <button type="button" className="button button-primary" onClick={() => setPlanning(true)}>
                {t('trips.plan')}
              </button>
            </div>
          )}
          {!trip.startDate && <MonthStrip months={trip.months} />}
          {trip.note && <p className="trip-note">{trip.note}</p>}
          {trip.links.length > 0 && (
            <ul className="trip-links">
              {trip.links.map((link, index) => (
                <li key={index}>
                  <ExternalLink url={link.url} label={link.label || link.url} className="trip-link-button" />
                </li>
              ))}
            </ul>
          )}
        </div>
      )}

      <Segmented
        label={trip.name}
        value={tab}
        onChange={(value) => navigate(value === fallback ? tripPath(trip.id) : tripPath(trip.id, value), { replace: true })}
        options={tabs.map((value) => ({ value, label: t(`trips.tab.${value}`) }))}
      />

      {tab === 'today' && <TodayView detail={detail} send={send} weather={weather} />}
      {tab === 'steps' && <StepsTab detail={detail} send={send} />}
      {tab === 'see' && <SightsTab detail={detail} send={send} />}
      {tab === 'programme' && <ProgrammeTab detail={detail} send={send} weather={weather} onPlan={() => setPlanning(true)} />}
      {tab === 'prepare' && <PrepareTab detail={detail} send={send} />}
      {tab === 'budget' && <BudgetTab detail={detail} send={send} />}

      {editing && (
        <TripEditor
          trip={trip}
          onClose={() => setEditing(false)}
          onSave={(body) => send('PATCH', '', body)}
          onDelete={remove}
        />
      )}
      {planning && <PlanSheet trip={trip} onClose={() => setPlanning(false)} onPlan={(body) => send('PATCH', '', body)} />}
      {adding && <QuickAdd trip={detail} onClose={() => setAdding(false)} onDone={() => void reload()} />}
    </section>
  );
}
