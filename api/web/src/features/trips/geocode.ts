import { tripsApi } from '../../lib/api';

/** The first position found for a name, or null (the search is never required). */
export async function locate(query: string, lang: string): Promise<{ lat: number; lon: number; countryCode: string } | null> {
  try {
    const [first] = await tripsApi.geocode(query, lang);
    return first ? { lat: first.lat, lon: first.lon, countryCode: first.countryCode ?? '' } : null;
  } catch {
    return null;
  }
}
