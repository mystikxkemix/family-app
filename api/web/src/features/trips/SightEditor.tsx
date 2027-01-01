import { useState } from 'react';
import { useI18n } from '../../i18n';
import { centsToInput } from '../../lib/format';
import { sightCategories, type SightCategory, type Trip, type TripSight, type TripStop } from '../../lib/types';
import { Field, Modal } from '../../components/ui';
import { Icon } from '../../components/Icon';
import { LocateField, type Position } from './LocateField';
import { daysOf, dayLabel } from './dates';
import { optionalCents, setNumber, sightEmoji, withScheme } from './model';
import type { OptionPrefill } from './OptionEditor';

/** A thing to see or do, and the day it is placed on. */
export function SightEditor({
  trip,
  stops,
  sight,
  stopId: initialStop = '',
  prefill,
  onClose,
  onSave,
  onDelete,
}: {
  trip: Trip;
  stops: TripStop[];
  sight?: TripSight;
  stopId?: string;
  prefill?: OptionPrefill;
  onClose: () => void;
  onSave: (body: Record<string, unknown>) => Promise<boolean>;
  onDelete?: () => void;
}) {
  const { t, locale } = useI18n();
  const price = sight?.priceCents ?? prefill?.priceCents ?? null;
  const [name, setName] = useState(sight?.name ?? prefill?.name ?? '');
  const [category, setCategory] = useState<SightCategory>(sight?.category ?? 'sight');
  const [stopId, setStopId] = useState(sight?.stopId ?? initialStop);
  const [priceText, setPriceText] = useState(price === null ? '' : centsToInput(price, locale));
  const [minutes, setMinutes] = useState(sight?.durationMinutes === null || sight?.durationMinutes === undefined ? '' : String(sight.durationMinutes));
  const [needsBooking, setNeedsBooking] = useState(sight?.needsBooking ?? false);
  const [booked, setBooked] = useState(sight?.booked ?? false);
  const [reference, setReference] = useState(sight?.reference ?? '');
  const [date, setDate] = useState(sight?.date ?? '');
  const [time, setTime] = useState(sight?.time ?? '');
  const [url, setUrl] = useState(sight?.url ?? prefill?.url ?? '');
  const [address, setAddress] = useState(sight?.address ?? '');
  const [note, setNote] = useState(sight?.note ?? prefill?.note ?? '');
  const [position, setPosition] = useState<Position>(sight && sight.lat !== null && sight.lon !== null ? { lat: sight.lat, lon: sight.lon } : null);
  const [busy, setBusy] = useState(false);

  const cents = optionalCents(priceText);
  const days = daysOf(trip.startDate, trip.endDate);
  const near = stops.find((stop) => stop.id === stopId)?.name;

  const save = async () => {
    if (cents === undefined) return;
    setBusy(true);
    const body: Record<string, unknown> = {
      name: name.trim(),
      category,
      stopId,
      needsBooking,
      booked: needsBooking && booked,
      reference: reference.trim(),
      time,
      url: withScheme(url),
      address: address.trim(),
      note: note.trim(),
    };
    // Only when it changed: a day left outside the trip would be refused.
    if (date !== (sight?.date ?? '')) body.date = date;
    if (!sight && prefill?.imageUrl) body.imageUrl = prefill.imageUrl;
    setNumber(body, 'priceCents', cents, sight?.priceCents);
    setNumber(body, 'durationMinutes', minutes === '' ? null : Number(minutes), sight?.durationMinutes);
    setNumber(body, 'lat', position?.lat ?? null, sight?.lat);
    setNumber(body, 'lon', position?.lon ?? null, sight?.lon);
    const ok = await onSave(body);
    setBusy(false);
    if (ok) onClose();
  };

  return (
    <Modal
      className="trip-sheet"
      title={sight ? t('trips.editSight') : t('trips.newSight')}
      onClose={onClose}
      onSubmit={() => void save()}
      canSubmit={name.trim() !== '' && cents !== undefined}
      busy={busy}
      footer={
        onDelete && (
          <button type="button" className="button button-danger" onClick={onDelete}>
            <Icon name="trash" size={18} /> {t('common.delete')}
          </button>
        )
      }
    >
      <Field label={t('trips.name')}>
        <input value={name} onChange={(e) => setName(e.target.value)} maxLength={120} />
      </Field>
      <Field label={t('places.category')}>
        <select value={category} onChange={(e) => setCategory(e.target.value as SightCategory)}>
          {sightCategories.map((value) => (
            <option key={value} value={value}>
              {sightEmoji[value]} {t(`trips.category.${value}`)}
            </option>
          ))}
        </select>
      </Field>
      {stops.length > 0 && (
        <Field label={t('trips.stop')}>
          <select value={stopId} onChange={(e) => setStopId(e.target.value)}>
            <option value="">{t('trips.noStop')}</option>
            {stops.map((stop) => (
              <option key={stop.id} value={stop.id}>
                {stop.name}
              </option>
            ))}
          </select>
        </Field>
      )}
      {days.length > 0 && (
        <>
          <Field label={t('trips.day')}>
            <select value={date} onChange={(e) => setDate(e.target.value)}>
              <option value="">{t('trips.toPlace')}</option>
              {date && !days.includes(date) && <option value={date}>{dayLabel(date, locale)}</option>}
              {days.map((day) => (
                <option key={day} value={day}>
                  {dayLabel(day, locale)}
                </option>
              ))}
            </select>
          </Field>
          <Field label={t('trips.time')}>
            <input type="time" value={time} onChange={(e) => setTime(e.target.value)} />
          </Field>
        </>
      )}
      <Field label={t('trips.totalPrice')}>
        <input value={priceText} onChange={(e) => setPriceText(e.target.value)} inputMode="decimal" placeholder="€" />
      </Field>
      <Field label={t('trips.minutesField')}>
        <input type="number" min={0} inputMode="numeric" value={minutes} onChange={(e) => setMinutes(e.target.value)} />
      </Field>
      <label className="toggle">
        <input type="checkbox" checked={needsBooking} onChange={(e) => setNeedsBooking(e.target.checked)} />
        {t('trips.needsBooking')}
      </label>
      {needsBooking && (
        <>
          <label className="toggle">
            <input type="checkbox" checked={booked} onChange={(e) => setBooked(e.target.checked)} />
            {t('trips.booked')}
          </label>
          <Field label={t('trips.reference')}>
            <input value={reference} onChange={(e) => setReference(e.target.value)} maxLength={80} autoCapitalize="characters" />
          </Field>
        </>
      )}
      <Field label={t('trips.url')}>
        <input value={url} onChange={(e) => setUrl(e.target.value)} inputMode="url" autoCapitalize="none" />
      </Field>
      <Field label={t('trips.address')}>
        <input value={address} onChange={(e) => setAddress(e.target.value)} maxLength={300} />
      </Field>
      <LocateField query={[address || name, near].filter(Boolean).join(', ')} position={position} onChange={setPosition} />
      <Field label={t('trips.note')}>
        <textarea value={note} onChange={(e) => setNote(e.target.value)} rows={3} maxLength={1000} />
      </Field>
    </Modal>
  );
}
