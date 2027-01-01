import { useMemo } from 'react';
import { useI18n } from '../../i18n';
import { countryNames, useWorld } from './countries';

/** A native select of all countries, sorted by their name (typing jumps to one). */
export function CountrySelect({ value, onChange }: { value: string; onChange: (code: string) => void }) {
  const { t, locale } = useI18n();
  const world = useWorld();
  const options = useMemo(() => {
    const nameOf = countryNames(locale);
    const codes = new Set(world?.map((country) => country.code));
    // The saved one shows also while the list loads.
    if (value) codes.add(value);
    return [...codes].map((code) => ({ code, name: nameOf(code) })).sort((a, b) => a.name.localeCompare(b.name, locale));
  }, [world, value, locale]);

  return (
    <select value={value} onChange={(e) => onChange(e.target.value)}>
      <option value="">{t('trips.noCountry')}</option>
      {options.map((option) => (
        <option key={option.code} value={option.code}>
          {option.name}
        </option>
      ))}
    </select>
  );
}
