import { useState } from 'react';
import { useI18n } from '../../i18n';
import { centsToInput } from '../../lib/format';
import { tripStatuses, type Trip, type TripLink, type TripStatus } from '../../lib/types';
import { Field, Modal } from '../../components/ui';
import { Icon } from '../../components/Icon';
import { CountrySelect } from './CountrySelect';
import { countryNamed, useWorld } from './countries';
import { optionalCents, setNumber, withScheme } from './model';

/** Values a new trip starts with (from the quick add). */
export interface TripPrefill {
  name?: string;
  note?: string;
  imageUrl?: string;
  links?: TripLink[];
}

/** All the fields of a trip or an idea. Without `trip`, it creates an idea. */
export function TripEditor({
  trip,
  prefill,
  onClose,
  onSave,
  onDelete,
}: {
  trip?: Trip;
  prefill?: TripPrefill;
  onClose: () => void;
  onSave: (body: Record<string, unknown>) => Promise<boolean>;
  onDelete?: () => void;
}) {
  const { t, locale } = useI18n();
  const amount = (cents: number | null | undefined) => (cents === null || cents === undefined ? '' : centsToInput(cents, locale));
  const [name, setName] = useState(trip?.name ?? prefill?.name ?? '');
  const [emoji, setEmoji] = useState(trip?.emoji ?? '');
  const [status, setStatus] = useState<TripStatus>(trip?.status ?? 'idea');
  const [startDate, setStartDate] = useState(trip?.startDate ?? '');
  const [duration, setDuration] = useState(trip?.duration ?? '');
  const [budget, setBudget] = useState(amount(trip?.budgetCents));
  const [travellers, setTravellers] = useState(String(trip?.travellers ?? 2));
  const [months, setMonths] = useState<number[]>(trip?.months ?? []);
  const [homeCity, setHomeCity] = useState(trip?.homeCity ?? '');
  const [meals, setMeals] = useState(amount(trip?.mealsPerDayCents));
  const [currency, setCurrency] = useState(trip?.currency ?? 'EUR');
  const [rate, setRate] = useState(String(trip?.exchangeRate ?? 1));
  const [note, setNote] = useState(trip?.note ?? prefill?.note ?? '');
  const [links, setLinks] = useState<TripLink[]>(trip?.links ?? prefill?.links ?? []);
  const [imageUrl, setImageUrl] = useState(trip?.imageUrl ?? prefill?.imageUrl ?? '');
  const [busy, setBusy] = useState(false);
  const [pickedCountry, setPickedCountry] = useState(trip?.countryCode || undefined);
  const world = useWorld();
  // An idea named after a country gets it by itself, until someone chooses.
  const country = pickedCountry ?? (status === 'idea' && world ? countryNamed(name, world) : '');

  const budgetCents = optionalCents(budget);
  const mealCents = optionalCents(meals);
  const people = Number(travellers);
  const exchange = Number(rate.replace(',', '.'));
  const code = currency.trim().toUpperCase();
  const valid =
    name.trim() !== '' &&
    budgetCents !== undefined &&
    mealCents !== undefined &&
    Number.isInteger(people) &&
    people >= 1 &&
    people <= 20 &&
    /^[A-Z]{3}$/.test(code) &&
    exchange > 0 &&
    (status !== 'planned' || startDate !== '');

  const monthName = new Intl.DateTimeFormat(locale, { month: 'short' });

  const setLink = (index: number, change: Partial<TripLink>) => setLinks(links.map((link, i) => (i === index ? { ...link, ...change } : link)));

  const save = async () => {
    if (budgetCents === undefined || mealCents === undefined) return;
    setBusy(true);
    const body: Record<string, unknown> = {
      name: name.trim(),
      emoji: emoji.trim(),
      status,
      startDate,
      duration: duration.trim(),
      travellers: people,
      months: [...months].sort((a, b) => a - b),
      homeCity: homeCity.trim(),
      currency: code,
      exchangeRate: code === 'EUR' ? 1 : exchange,
      note: note.trim(),
      links: links.filter((link) => link.url.trim() !== '').map((link) => ({ label: link.label.trim(), url: withScheme(link.url) })),
      imageUrl: withScheme(imageUrl),
      countryCode: country,
    };
    setNumber(body, 'budgetCents', budgetCents, trip?.budgetCents);
    setNumber(body, 'mealsPerDayCents', mealCents, trip?.mealsPerDayCents);
    const ok = await onSave(body);
    setBusy(false);
    if (ok) onClose();
  };

  return (
    <Modal
      className="trip-sheet"
      title={trip ? t('trips.edit') : t('trips.newIdea')}
      onClose={onClose}
      onSubmit={() => void save()}
      canSubmit={valid}
      busy={busy}
      footer={
        onDelete && (
          <button type="button" className="button button-danger" onClick={onDelete}>
            <Icon name="trash" size={18} /> {t('trips.delete')}
          </button>
        )
      }
    >
      <Field label={t('trips.name')}>
        <input value={name} onChange={(e) => setName(e.target.value)} maxLength={80} />
      </Field>
      <Field label={t('trips.emoji')}>
        <input value={emoji} onChange={(e) => setEmoji(e.target.value)} maxLength={8} placeholder="🧳" />
      </Field>
      <Field label={t('trips.country')}>
        <CountrySelect value={country} onChange={setPickedCountry} />
      </Field>
      <Field label={t('trips.status')}>
        <select value={status} onChange={(e) => setStatus(e.target.value as TripStatus)}>
          {tripStatuses.map((value) => (
            <option key={value} value={value}>
              {t(`trips.status.${value}`)}
            </option>
          ))}
        </select>
      </Field>
      <Field label={t('trips.startDate')}>
        <input type="date" value={startDate} onChange={(e) => setStartDate(e.target.value)} required={status === 'planned'} />
      </Field>
      <Field label={t('trips.homeCity')}>
        <input value={homeCity} onChange={(e) => setHomeCity(e.target.value)} maxLength={80} />
      </Field>
      <Field label={t('trips.travellers')}>
        <input type="number" min={1} max={20} inputMode="numeric" value={travellers} onChange={(e) => setTravellers(e.target.value)} />
      </Field>
      <Field label={t('trips.duration')}>
        <input value={duration} onChange={(e) => setDuration(e.target.value)} maxLength={60} placeholder={t('trips.durationHint')} />
      </Field>
      <Field label={t('trips.budgetLimit')}>
        <input value={budget} onChange={(e) => setBudget(e.target.value)} inputMode="decimal" placeholder="€" />
      </Field>
      <Field label={t('trips.mealsPerDay')}>
        <input value={meals} onChange={(e) => setMeals(e.target.value)} inputMode="decimal" placeholder="€" />
      </Field>
      <Field label={t('trips.currency')}>
        <input value={currency} onChange={(e) => setCurrency(e.target.value)} maxLength={3} autoCapitalize="characters" />
      </Field>
      {code !== 'EUR' && (
        <Field label={t('trips.rate', { currency: code })}>
          <input value={rate} onChange={(e) => setRate(e.target.value)} inputMode="decimal" />
        </Field>
      )}
      <div className="month-choice" role="group" aria-label={t('trips.months')}>
        <span className="field-label" aria-hidden="true">
          {t('trips.months')}
        </span>
        <div>
          {Array.from({ length: 12 }, (_, index) => {
            const month = index + 1;
            const on = months.includes(month);
            return (
              <button
                key={month}
                type="button"
                className={on ? 'on' : ''}
                aria-pressed={on}
                onClick={() => setMonths(on ? months.filter((other) => other !== month) : [...months, month])}
              >
                {monthName.format(new Date(2000, index, 1))}
              </button>
            );
          })}
        </div>
      </div>
      <Field label={t('trips.note')}>
        <textarea value={note} onChange={(e) => setNote(e.target.value)} rows={3} maxLength={2000} />
      </Field>
      <div className="link-list">
        <span className="field-label">{t('trips.linksTitle')}</span>
        {links.map((link, index) => (
          <div key={index} className="link-item">
            <input value={link.label} onChange={(e) => setLink(index, { label: e.target.value })} maxLength={80} placeholder={t('trips.linkLabel')} aria-label={t('trips.linkLabel')} />
            <input value={link.url} onChange={(e) => setLink(index, { url: e.target.value })} inputMode="url" autoCapitalize="none" placeholder="https://" aria-label={t('trips.url')} />
            <button type="button" className="icon-button danger" aria-label={t('common.delete')} onClick={() => setLinks(links.filter((_, i) => i !== index))}>
              <Icon name="trash" size={18} />
            </button>
          </div>
        ))}
        {links.length < 30 && (
          <button type="button" className="trip-link-button" onClick={() => setLinks([...links, { label: '', url: '' }])}>
            <Icon name="plus" size={16} /> {t('trips.addLink')}
          </button>
        )}
      </div>
      <Field label={t('trips.picture')}>
        <input value={imageUrl} onChange={(e) => setImageUrl(e.target.value)} inputMode="url" autoCapitalize="none" placeholder="https://" />
      </Field>
    </Modal>
  );
}
