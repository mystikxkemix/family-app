import { useState } from 'react';
import { useI18n } from '../../i18n';
import { Icon } from '../../components/Icon';
import { locate } from './geocode';

export type Position = { lat: number; lon: number } | null;

/** "Find on the map": looks the address (or the name) up when the button is pressed. */
export function LocateField({ query, position, onChange }: { query: string; position: Position; onChange: (next: Position) => void }) {
  const { t, lang } = useI18n();
  const [state, setState] = useState<'idle' | 'busy' | 'none'>('idle');

  const search = async () => {
    setState('busy');
    const found = await locate(query, lang);
    setState(found ? 'idle' : 'none');
    if (found) onChange(found);
  };

  return (
    <div className="locate">
      <button type="button" className="trip-link-button" disabled={query.trim() === '' || state === 'busy'} onClick={() => void search()}>
        <Icon name="places" size={16} /> {t('trips.locate')}
      </button>
      <span className="muted small" role="status">
        {state === 'none' ? t('trips.locateNone') : position ? t('trips.located') : ''}
      </span>
      {position && (
        <button type="button" className="trip-link-button" onClick={() => onChange(null)}>
          {t('trips.unlocate')}
        </button>
      )}
    </div>
  );
}
