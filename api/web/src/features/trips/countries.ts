// The countries of world.json: shapes and localized names. The file is large,
// so it is its own chunk, loaded only when a screen needs it.
import { useEffect, useState } from 'react';

export interface WorldShape {
  code: string;
  lat: number;
  lon: number;
  /** [polygon][ring][point [lon, lat]]; empty for the smallest countries. */
  polygons: number[][][][];
}

let cache: Promise<WorldShape[]> | undefined;

function loadWorld(): Promise<WorldShape[]> {
  cache ??= import('./world.json')
    .then((module) => module.default as unknown as WorldShape[])
    .catch((failure: unknown) => {
      // Not loaded (network): try again next time.
      cache = undefined;
      throw failure;
    });
  return cache;
}

/** Undefined until the file is loaded. */
export function useWorld(): WorldShape[] | undefined {
  const [world, setWorld] = useState<WorldShape[]>();
  useEffect(() => {
    let cancelled = false;
    loadWorld().then(
      (shapes) => !cancelled && setWorld(shapes),
      () => undefined,
    );
    return () => {
      cancelled = true;
    };
  }, []);
  return world;
}

/** "Japan" / "Japon" from "JP"; the code itself when the browser does not know it. */
export function countryNames(locale: string): (code: string) => string {
  const names = new Intl.DisplayNames([locale], { type: 'region' });
  return (code) => names.of(code) ?? code;
}

/** Lower case, without accents: "Pérou " and "perou" are the same. */
export function fold(text: string): string {
  return text
    .normalize('NFD')
    .replace(/\p{Diacritic}/gu, '')
    .replace(/’/g, "'")
    .toLowerCase()
    .trim();
}

/** The code of the country called exactly `name` in English or French, else "". */
export function countryNamed(name: string, world: WorldShape[]): string {
  const wanted = fold(name);
  if (!wanted) return '';
  const languages = [countryNames('en'), countryNames('fr')];
  return world.find((country) => languages.some((nameOf) => fold(nameOf(country.code)) === wanted))?.code ?? '';
}
