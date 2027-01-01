import { useState } from 'react';
import { useI18n } from '../../i18n';
import type { Trip } from '../../lib/types';
import { Field, Modal } from '../../components/ui';

/** An idea becomes a trip: a start date, and where it starts from. */
export function PlanSheet({
  trip,
  onClose,
  onPlan,
}: {
  trip: Trip;
  onClose: () => void;
  onPlan: (body: Record<string, unknown>) => Promise<boolean>;
}) {
  const { t } = useI18n();
  const [startDate, setStartDate] = useState(trip.startDate);
  const [homeCity, setHomeCity] = useState(trip.homeCity);
  const [busy, setBusy] = useState(false);

  const save = async () => {
    setBusy(true);
    const ok = await onPlan({ startDate, homeCity: homeCity.trim(), status: 'planned' });
    setBusy(false);
    if (ok) onClose();
  };

  return (
    <Modal title={t('trips.planTitle', { name: trip.name })} onClose={onClose} onSubmit={() => void save()} submitLabel={t('trips.plan')} canSubmit={startDate !== ''} busy={busy}>
      <Field label={t('trips.startDate')}>
        <input type="date" value={startDate} onChange={(e) => setStartDate(e.target.value)} required />
      </Field>
      <Field label={t('trips.homeCity')}>
        <input value={homeCity} onChange={(e) => setHomeCity(e.target.value)} maxLength={80} placeholder={t('trips.homeCityHint')} />
      </Field>
    </Modal>
  );
}
