import { useState } from 'react';
import { useI18n } from '../../i18n';
import { tripsApi } from '../../lib/api';
import { navigate, useLoader } from '../../lib/hooks';
import type { LinkPreview, TripDetail, TripSummary } from '../../lib/types';
import { useFeedback } from '../../components/Feedback';
import { Field, Modal } from '../../components/ui';
import { OptionEditor, type OptionPrefill, type Slot } from './OptionEditor';
import { SightEditor } from './SightEditor';
import { TripEditor } from './TripEditor';
import { hostOf, legKey, placeName, tripPath, withScheme } from './model';

type AddType = 'destination' | 'stay' | 'sight' | 'transport';
const addTypes: AddType[] = ['destination', 'stay', 'sight', 'transport'];

/** What the link or the typed name gave, to prefill the next form. */
interface Draft extends OptionPrefill {
  name: string;
  url: string;
}

const isLink = (text: string) => /^(https?:\/\/|www\.)\S+$/i.test(text) || /^\S+\.[a-z]{2,}\/\S*$/i.test(text);

function draftFrom(text: string, preview: LinkPreview | undefined): Draft {
  if (!preview) return isLink(text) ? { name: hostOf(withScheme(text)), url: withScheme(text) } : { name: text, url: '' };
  return {
    name: (preview.title || preview.siteName || hostOf(preview.url)).slice(0, 80),
    url: preview.url,
    imageUrl: preview.imageUrl,
    // Prices of the app are euros.
    priceCents: preview.currency === '' || preview.currency === 'EUR' ? preview.priceCents : null,
    note: preview.description.slice(0, 500),
  };
}

/**
 * "Paste a link or a name", choose what it is and where it goes, then check it
 * in the normal form. `trip` preselects the trip (opened from a trip page).
 */
export function QuickAdd({ trip, onClose, onDone }: { trip?: TripDetail; onClose: () => void; onDone: () => void }) {
  const { t, locale } = useI18n();
  const { run } = useFeedback();
  const [text, setText] = useState('');
  const [type, setType] = useState<AddType>(trip ? 'sight' : 'destination');
  const [tripId, setTripId] = useState(trip?.trip.id ?? '');
  const [place, setPlace] = useState('');
  const [busy, setBusy] = useState(false);
  const [next, setNext] = useState<Draft>();
  const trips = useLoader<TripSummary[]>(() => (trip ? Promise.resolve([]) : tripsApi.list()));
  const detail = useLoader<TripDetail | null>(() => (tripId ? (trip ? Promise.resolve(trip) : tripsApi.get(tripId)) : Promise.resolve(null)), [tripId]);
  const current = detail.data && detail.data.trip.id === tripId ? detail.data : undefined;

  const places: { value: string; label: string; slot?: Slot }[] = !current
    ? []
    : type === 'transport'
      ? current.legs.map((leg) => ({
          value: leg.key,
          label: `${placeName(current, leg.fromStopId, t('trips.home'))} → ${placeName(current, leg.toStopId, t('trips.home'))}`,
          slot: { kind: 'transport', fromStopId: leg.fromStopId, toStopId: leg.toStopId },
        }))
      : [
          ...(type === 'sight' ? [{ value: '', label: t('trips.noStop') }] : []),
          ...current.stops.map((stop) => ({ value: stop.id, label: stop.name, slot: { kind: 'stay' as const, stopId: stop.id } })),
        ];
  const chosen = places.find((item) => item.value === place) ?? places[0];
  const needsTrip = type !== 'destination';
  const ready = text.trim() !== '' && (!needsTrip || (current !== undefined && chosen !== undefined));

  const prepare = async () => {
    setBusy(true);
    const value = text.trim();
    let preview: LinkPreview | undefined;
    // A page that cannot be read still gives its address: the form is filled by hand.
    const ok = isLink(value) ? await run(async () => (preview = await tripsApi.linkPreview(withScheme(value)))) : true;
    setBusy(false);
    if (ok) setNext(draftFrom(value, preview));
  };

  const saved = (path: string) => {
    onDone();
    navigate(path);
  };

  if (next && type === 'destination') {
    return (
      <TripEditor
        prefill={{ name: next.name, note: next.note, imageUrl: next.imageUrl ?? '', links: next.url ? [{ label: hostOf(next.url), url: next.url }] : [] }}
        onClose={onClose}
        onSave={(body) => run(async () => saved(tripPath((await tripsApi.create(body)).trip.id)))}
      />
    );
  }
  if (next && current && type === 'sight') {
    return (
      <SightEditor
        trip={current.trip}
        stops={current.stops}
        stopId={chosen?.value ?? ''}
        prefill={next}
        onClose={onClose}
        onSave={(body) =>
          run(async () => {
            await tripsApi.send('POST', current.trip.id, 'sights', body);
            saved(tripPath(current.trip.id, 'see'));
          })
        }
      />
    );
  }
  if (next && current && chosen?.slot) {
    const slot = chosen.slot;
    const path = slot.kind === 'stay' ? tripPath(current.trip.id, 'stay', slot.stopId) : tripPath(current.trip.id, 'leg', legKey(slot.fromStopId, slot.toStopId));
    return (
      <OptionEditor
        slot={slot}
        prefill={next}
        near={slot.kind === 'stay' ? chosen.label : undefined}
        onClose={onClose}
        onSave={(body) =>
          run(async () => {
            await tripsApi.send('POST', current.trip.id, 'options', body);
            saved(path);
          })
        }
      />
    );
  }

  return (
    <Modal title={t('trips.quickAdd')} onClose={onClose} onSubmit={() => void prepare()} submitLabel={t('trips.continue')} canSubmit={ready} busy={busy}>
      <Field label={t('trips.linkOrName')}>
        <input value={text} onChange={(e) => setText(e.target.value)} maxLength={1000} autoCapitalize="sentences" />
      </Field>
      <p className="field-hint">{t('trips.linkHint')}</p>
      <Field label={t('trips.itIs')}>
        <select
          value={type}
          onChange={(e) => {
            setType(e.target.value as AddType);
            setPlace('');
          }}
        >
          {addTypes.map((value) => (
            <option key={value} value={value}>
              {t(`trips.type.${value}`)}
            </option>
          ))}
        </select>
      </Field>
      {needsTrip && !trip && (
        <Field label={t('trips.oneTrip')}>
          <select
            value={tripId}
            onChange={(e) => {
              setTripId(e.target.value);
              setPlace('');
            }}
          >
            <option value="">{t('trips.chooseTrip')}</option>
            {(trips.data ?? [])
              .filter((item) => item.status !== 'done')
              .map((item) => (
                <option key={item.id} value={item.id}>
                  {item.emoji} {item.name}
                  {item.startDate ? ` (${new Intl.DateTimeFormat(locale, { month: 'short', year: 'numeric' }).format(new Date(`${item.startDate}T00:00`))})` : ''}
                </option>
              ))}
          </select>
        </Field>
      )}
      {needsTrip && current && places.length > 0 && (
        <Field label={type === 'transport' ? t('trips.journey') : t('trips.stop')}>
          <select value={chosen?.value ?? ''} onChange={(e) => setPlace(e.target.value)}>
            {places.map((item) => (
              <option key={item.value} value={item.value}>
                {item.label}
              </option>
            ))}
          </select>
        </Field>
      )}
      {needsTrip && current && places.length === 0 && <p className="field-hint">{t('trips.needStop')}</p>}
    </Modal>
  );
}
