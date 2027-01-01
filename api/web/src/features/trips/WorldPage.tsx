import { useState } from 'react';
import { useI18n } from '../../i18n';
import { tripsApi } from '../../lib/api';
import { navigate, useLoader } from '../../lib/hooks';
import type { CountryStatus, TripSummary, TripWorld, WorldCountry } from '../../lib/types';
import { useFeedback } from '../../components/Feedback';
import { Loading, Modal, PageHeader } from '../../components/ui';
import { Icon } from '../../components/Icon';
import { countryNames, fold, useWorld } from './countries';
import { tripPath } from './model';
import { TripEditor } from './TripEditor';
import { WorldMap } from './WorldMap';

const statuses: CountryStatus[] = ['visited', 'planned', 'dream'];

/** The countries visited, planned and dreamed of, on a map and in lists. */
export function WorldPage() {
  const { t, locale } = useI18n();
  const { run } = useFeedback();
  const world = useLoader(() => tripsApi.world());
  const trips = useLoader(() => tripsApi.list());
  const [selected, setSelected] = useState<string>();
  const [adding, setAdding] = useState(false);
  const [editing, setEditing] = useState<TripSummary>();
  const nameOf = countryNames(locale);

  const countries = world.data?.countries ?? [];
  const byName = (a: WorldCountry, b: WorldCountry) => nameOf(a.code).localeCompare(nameOf(b.code), locale);
  const tripsOf = (ids: string[]) => ids.flatMap((id) => trips.data?.find((trip) => trip.id === id) ?? []);
  const withoutCountry = tripsOf(world.data?.withoutCountry ?? []);

  const setVisited = (code: string, visited: boolean) =>
    run(async () => {
      const answer: TripWorld = await tripsApi.setVisited(code, visited);
      world.setData(answer);
    });

  return (
    <section className="page trips-page world-page">
      <PageHeader title={t('trips.worldMap')} onBack={() => navigate('/trips')} backLabel={t('trips.title')} />
      {world.loading && <Loading />}
      {!world.data && !world.loading && <p className="muted center">{t('err.network')}</p>}
      {world.data && (
        <>
          <WorldMap countries={countries} nameOf={nameOf} onSelect={setSelected} />
          <ul className="world-counts">
            {statuses.map((status) => (
              <li key={status}>
                <span className={`world-dot ${status}`} aria-hidden="true" />
                <strong>{countries.filter((country) => country.status === status).length}</strong>
                {t(`trips.world.count.${status}`)}
              </li>
            ))}
          </ul>
          <div className="world-lists">
            {statuses.map((status) => {
              const list = countries.filter((country) => country.status === status).sort(byName);
              return (
                <div key={status} className="card world-list">
                  <div className="trip-line">
                    <h2>{t(`trips.world.${status}`)}</h2>
                    {status === 'visited' && (
                      <button type="button" className="button" onClick={() => setAdding(true)}>
                        {t('trips.world.add')}
                      </button>
                    )}
                  </div>
                  {list.length === 0 && <p className="muted small">{t('trips.world.none')}</p>}
                  <ul>
                    {list.map((country) => (
                      <li key={country.code}>
                        <button type="button" onClick={() => setSelected(country.code)}>
                          <span className={`world-dot ${status}`} aria-hidden="true" />
                          <span className="grow-text">{nameOf(country.code)}</span>
                          <span className="muted small world-why">
                            {tripsOf(country.tripIds)
                              .map((trip) => trip.name)
                              .join(', ') || (country.manual ? t('trips.world.byHand') : '')}
                          </span>
                        </button>
                      </li>
                    ))}
                  </ul>
                </div>
              );
            })}
          </div>
          {withoutCountry.length > 0 && (
            <div className="card world-list">
              <h2>{t('trips.world.withoutCountry')}</h2>
              <ul>
                {withoutCountry.map((trip) => (
                  <li key={trip.id}>
                    <button type="button" onClick={() => setEditing(trip)}>
                      <span aria-hidden="true">{trip.emoji || '🧳'}</span>
                      <span className="grow-text">{trip.name}</span>
                      <span className="small world-set">{t('trips.world.setCountry')}</span>
                    </button>
                  </li>
                ))}
              </ul>
            </div>
          )}
        </>
      )}
      {selected && (
        <CountrySheet
          name={nameOf(selected)}
          country={countries.find((country) => country.code === selected)}
          trips={tripsOf(countries.find((country) => country.code === selected)?.tripIds ?? [])}
          onVisited={(visited) => setVisited(selected, visited)}
          onClose={() => setSelected(undefined)}
        />
      )}
      {adding && (
        <AddCountry
          countries={countries}
          nameOf={nameOf}
          onPick={(code) => {
            setAdding(false);
            void setVisited(code, true);
          }}
          onClose={() => setAdding(false)}
        />
      )}
      {editing && (
        <TripEditor
          trip={editing}
          onClose={() => setEditing(undefined)}
          onSave={(body) =>
            run(async () => {
              await tripsApi.send('PATCH', editing.id, '', body);
              await Promise.all([world.reload(), trips.reload()]);
            })
          }
        />
      )}
    </section>
  );
}

/** The trips of one country, and "Already visited". */
function CountrySheet({
  name,
  country,
  trips,
  onVisited,
  onClose,
}: {
  name: string;
  country?: WorldCountry;
  trips: TripSummary[];
  onVisited: (visited: boolean) => Promise<boolean>;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const [busy, setBusy] = useState(false);
  const manual = country?.manual ?? false;
  // A trip makes it visited: there is nothing to untick by hand.
  const byTrip = country?.status === 'visited' && !manual;

  return (
    <Modal title={name} onClose={onClose}>
      <label className="toggle">
        <input
          type="checkbox"
          checked={manual || byTrip}
          disabled={byTrip || busy}
          onChange={(e) => {
            setBusy(true);
            void onVisited(e.target.checked).then(() => setBusy(false));
          }}
        />
        {t('trips.world.alreadyVisited')}
      </label>
      {byTrip && <p className="field-hint">{t('trips.world.byTrip')}</p>}
      {trips.length === 0 && <p className="field-hint">{t('trips.world.noTrip')}</p>}
      <ul className="world-trips">
        {trips.map((trip) => (
          <li key={trip.id}>
            <button type="button" className="trip-link-button" onClick={() => navigate(tripPath(trip.id))}>
              {trip.emoji || '🧳'} {trip.name}
            </button>
            <span className="muted small">{t(`trips.status.${trip.status}`)}</span>
          </li>
        ))}
      </ul>
    </Modal>
  );
}

/** A searchable list; picking a country ticks it as visited. */
function AddCountry({
  countries,
  nameOf,
  onPick,
  onClose,
}: {
  countries: WorldCountry[];
  nameOf: (code: string) => string;
  onPick: (code: string) => void;
  onClose: () => void;
}) {
  const { t, locale } = useI18n();
  const shapes = useWorld();
  const [search, setSearch] = useState('');
  const visited = new Set(countries.filter((country) => country.status === 'visited').map((country) => country.code));
  const matches = (shapes ?? [])
    .map((shape) => ({ code: shape.code, name: nameOf(shape.code) }))
    .filter((item) => fold(item.name).includes(fold(search)))
    .sort((a, b) => a.name.localeCompare(b.name, locale));

  return (
    <Modal title={t('trips.world.add')} onClose={onClose} className="trip-sheet">
      <input type="search" className="country-search" value={search} onChange={(e) => setSearch(e.target.value)} placeholder={t('trips.world.search')} aria-label={t('trips.world.search')} />
      {!shapes && <Loading />}
      {shapes && matches.length === 0 && <p className="field-hint">{t('trips.world.noMatch')}</p>}
      <ul className="country-list">
        {matches.map((item) => (
          <li key={item.code}>
            <button type="button" disabled={visited.has(item.code)} onClick={() => onPick(item.code)}>
              <span className="grow-text">{item.name}</span>
              {visited.has(item.code) && (
                <span role="img" aria-label={t('trips.world.alreadyVisited')}>
                  <Icon name="check" size={18} />
                </span>
              )}
            </button>
          </li>
        ))}
      </ul>
    </Modal>
  );
}
