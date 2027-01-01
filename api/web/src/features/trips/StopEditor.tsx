import { useState } from 'react';
import { useI18n } from '../../i18n';
import type { TripStop } from '../../lib/types';
import { Field, Modal } from '../../components/ui';
import { Icon } from '../../components/Icon';

export function StopEditor({
  stop,
  onClose,
  onSave,
  onDelete,
}: {
  stop: TripStop;
  onClose: () => void;
  onSave: (body: { name: string; nights: number; note: string }) => Promise<boolean>;
  onDelete: () => void;
}) {
  const { t } = useI18n();
  const [name, setName] = useState(stop.name);
  const [nights, setNights] = useState(String(stop.nights));
  const [note, setNote] = useState(stop.note);
  const [busy, setBusy] = useState(false);
  const count = Number(nights);

  const save = async () => {
    setBusy(true);
    const ok = await onSave({ name: name.trim(), nights: count, note: note.trim() });
    setBusy(false);
    if (ok) onClose();
  };

  return (
    <Modal
      className="trip-sheet"
      title={t('trips.editStop')}
      onClose={onClose}
      onSubmit={() => void save()}
      canSubmit={name.trim() !== '' && nights !== '' && Number.isInteger(count) && count >= 0 && count <= 60}
      busy={busy}
      footer={
        <button type="button" className="button button-danger" onClick={onDelete}>
          <Icon name="trash" size={18} /> {t('trips.deleteStop')}
        </button>
      }
    >
      <Field label={t('trips.city')}>
        <input value={name} onChange={(e) => setName(e.target.value)} maxLength={80} />
      </Field>
      <Field label={t('trips.nightsField')}>
        <input type="number" min={0} max={60} inputMode="numeric" value={nights} onChange={(e) => setNights(e.target.value)} />
      </Field>
      <Field label={t('trips.note')}>
        <textarea value={note} onChange={(e) => setNote(e.target.value)} rows={3} maxLength={1000} />
      </Field>
    </Modal>
  );
}
