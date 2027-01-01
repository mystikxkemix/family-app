import { useState } from 'react';
import { useI18n } from '../../i18n';
import { centsToInput } from '../../lib/format';
import { transportModes, type OptionStatus, type TransportMode, type TripOption } from '../../lib/types';
import { Field, Modal } from '../../components/ui';
import { Icon } from '../../components/Icon';
import { LocateField, type Position } from './LocateField';
import { modeEmoji, optionalCents, setNumber, withScheme } from './model';

/** Where an option goes: the nights of a stop, or a journey between two places. */
export type Slot = { kind: 'stay'; stopId: string } | { kind: 'transport'; fromStopId: string; toStopId: string };

export interface OptionPrefill {
  name?: string;
  url?: string;
  imageUrl?: string;
  priceCents?: number | null;
  note?: string;
}

/**
 * A stay or a transport option. With `booking`, it opens to record a
 * reservation: saving marks the option as booked.
 */
export function OptionEditor({
  slot,
  option,
  prefill,
  booking,
  near,
  onClose,
  onSave,
  onDelete,
}: {
  slot: Slot;
  option?: TripOption;
  prefill?: OptionPrefill;
  booking?: boolean;
  /** The city of a stay, to search its position. */
  near?: string;
  onClose: () => void;
  onSave: (body: Record<string, unknown>) => Promise<boolean>;
  onDelete?: () => void;
}) {
  const { t, locale } = useI18n();
  const stay = slot.kind === 'stay';
  const price = option?.priceCents ?? prefill?.priceCents ?? null;
  const [name, setName] = useState(option?.name ?? prefill?.name ?? '');
  const [mode, setMode] = useState<TransportMode>(option?.mode || 'train');
  const [status, setStatus] = useState<OptionStatus>(booking ? 'booked' : (option?.status ?? 'option'));
  const [priceText, setPriceText] = useState(price === null ? '' : centsToInput(price, locale));
  const minutes = option?.durationMinutes ?? null;
  const [hours, setHours] = useState(minutes === null ? '' : String(Math.floor(minutes / 60)));
  const [rest, setRest] = useState(minutes === null ? '' : String(minutes % 60));
  const [departTime, setDepartTime] = useState(option?.departTime ?? '');
  const [arriveTime, setArriveTime] = useState(option?.arriveTime ?? '');
  const [area, setArea] = useState(option?.area ?? '');
  const [breakfast, setBreakfast] = useState(option?.breakfast ?? '');
  const [address, setAddress] = useState(option?.address ?? '');
  const [phone, setPhone] = useState(option?.phone ?? '');
  const [url, setUrl] = useState(option?.url ?? prefill?.url ?? '');
  const [note, setNote] = useState(option?.note ?? prefill?.note ?? '');
  const [cancelBy, setCancelBy] = useState(option?.cancelBy ?? '');
  const [reference, setReference] = useState(option?.reference ?? '');
  const [position, setPosition] = useState<Position>(option && option.lat !== null && option.lon !== null ? { lat: option.lat, lon: option.lon } : null);
  const [busy, setBusy] = useState(false);

  const cents = optionalCents(priceText);
  const duration = hours === '' && rest === '' ? null : Number(hours || 0) * 60 + Number(rest || 0);

  const save = async () => {
    if (cents === undefined) return;
    setBusy(true);
    const body: Record<string, unknown> = {
      name: name.trim(),
      status,
      area: area.trim(),
      address: address.trim(),
      phone: phone.trim(),
      url: withScheme(url),
      note: note.trim(),
      cancelBy,
      reference: reference.trim(),
    };
    if (stay) body.breakfast = breakfast.trim();
    else Object.assign(body, { mode, departTime, arriveTime });
    // Kind and place are set at creation and never change.
    if (!option) Object.assign(body, slot);
    if (!option && prefill?.imageUrl) body.imageUrl = prefill.imageUrl;
    setNumber(body, 'priceCents', cents, option?.priceCents);
    if (!stay) setNumber(body, 'durationMinutes', duration, option?.durationMinutes);
    if (stay) {
      setNumber(body, 'lat', position?.lat ?? null, option?.lat);
      setNumber(body, 'lon', position?.lon ?? null, option?.lon);
    }
    const ok = await onSave(body);
    setBusy(false);
    if (ok) onClose();
  };

  const title = booking ? t('trips.bookingTitle') : option ? t('trips.editOption') : stay ? t('trips.newStay') : t('trips.newTransport');

  const bookingFields = (
    <>
      <Field label={t('trips.reference')}>
        <input value={reference} onChange={(e) => setReference(e.target.value)} maxLength={80} autoCapitalize="characters" />
      </Field>
      <Field label={t('trips.cancelBy')}>
        <input type="date" value={cancelBy} onChange={(e) => setCancelBy(e.target.value)} />
      </Field>
      <Field label={t('trips.address')}>
        <input value={address} onChange={(e) => setAddress(e.target.value)} maxLength={300} />
      </Field>
      <Field label={t('trips.phone')}>
        <input type="tel" value={phone} onChange={(e) => setPhone(e.target.value)} maxLength={40} />
      </Field>
    </>
  );

  return (
    <Modal
      className="trip-sheet"
      title={title}
      onClose={onClose}
      onSubmit={() => void save()}
      submitLabel={booking ? t('trips.markBooked') : undefined}
      canSubmit={name.trim() !== '' && cents !== undefined}
      busy={busy}
      footer={
        onDelete &&
        !booking && (
          <button type="button" className="button button-danger" onClick={onDelete}>
            <Icon name="trash" size={18} /> {t('common.delete')}
          </button>
        )
      }
    >
      {booking && bookingFields}
      <Field label={t('trips.name')}>
        <input value={name} onChange={(e) => setName(e.target.value)} maxLength={120} placeholder={stay ? t('trips.stayHint') : t('trips.transportHint')} />
      </Field>
      {!stay && (
        <Field label={t('trips.mode')}>
          <select value={mode} onChange={(e) => setMode(e.target.value as TransportMode)}>
            {transportModes.map((value) => (
              <option key={value} value={value}>
                {modeEmoji[value]} {t(`trips.mode.${value}`)}
              </option>
            ))}
          </select>
        </Field>
      )}
      <Field label={t('trips.totalPrice')}>
        <input value={priceText} onChange={(e) => setPriceText(e.target.value)} inputMode="decimal" placeholder="€" />
      </Field>
      {!stay && (
        <>
          <Field label={t('trips.departTime')}>
            <input type="time" value={departTime} onChange={(e) => setDepartTime(e.target.value)} />
          </Field>
          <Field label={t('trips.arriveTime')}>
            <input type="time" value={arriveTime} onChange={(e) => setArriveTime(e.target.value)} />
          </Field>
          <div className="field duration-field" role="group" aria-label={t('trips.length')}>
            <span className="field-label">{t('trips.length')}</span>
            <span className="duration-inputs">
              <input type="number" min={0} max={999} inputMode="numeric" value={hours} onChange={(e) => setHours(e.target.value)} aria-label={t('trips.hours')} />
              h
              <input type="number" min={0} max={59} inputMode="numeric" value={rest} onChange={(e) => setRest(e.target.value)} aria-label={t('trips.minutes')} />
              min
            </span>
          </div>
        </>
      )}
      <Field label={stay ? t('trips.area') : t('trips.stations')}>
        <input value={area} onChange={(e) => setArea(e.target.value)} maxLength={120} />
      </Field>
      {stay && (
        <Field label={t('trips.breakfast')}>
          <input value={breakfast} onChange={(e) => setBreakfast(e.target.value)} maxLength={80} />
        </Field>
      )}
      <Field label={t('trips.url')}>
        <input value={url} onChange={(e) => setUrl(e.target.value)} inputMode="url" autoCapitalize="none" />
      </Field>
      {!booking && option && (
        <Field label={t('trips.status')}>
          <select value={status} onChange={(e) => setStatus(e.target.value as OptionStatus)}>
            <option value="option">{t('trips.anOption')}</option>
            <option value="chosen">{t('trips.chosen')}</option>
            <option value="booked">{t('trips.booked')}</option>
          </select>
        </Field>
      )}
      {!booking && bookingFields}
      {stay && <LocateField query={[address || name, near].filter(Boolean).join(', ')} position={position} onChange={setPosition} />}
      <Field label={t('trips.note')}>
        <textarea value={note} onChange={(e) => setNote(e.target.value)} rows={3} maxLength={1000} />
      </Field>
    </Modal>
  );
}
