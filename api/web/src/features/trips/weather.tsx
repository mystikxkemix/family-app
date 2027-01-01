// The weather of the stops: a forecast, or the usual weather of past years.
import { useEffect, useState } from 'react';
import { useI18n } from '../../i18n';
import { tripsApi } from '../../lib/api';
import type { TripDetail, TripWeather, WeatherDay } from '../../lib/types';
import { Icon } from '../../components/Icon';
import { parseDay } from './dates';
import { stopOfDay } from './day';

/**
 * Loaded after the trip and again when its places or dates change. Silent: a
 * failure only means that no weather shows.
 */
export function useWeather(detail: TripDetail | undefined): TripWeather | undefined {
  const wanted = detail !== undefined && detail.trip.status === 'planned' && detail.trip.startDate !== '';
  const signature = wanted
    ? JSON.stringify([detail.trip.id, ...detail.stops.map((stop) => [stop.id, stop.lat, stop.lon, stop.arriveDate, stop.leaveDate])])
    : '';
  const [answer, setAnswer] = useState<{ signature: string; weather: TripWeather }>();
  const tripId = detail?.trip.id;

  useEffect(() => {
    if (!signature || !tripId) return;
    let cancelled = false;
    tripsApi.weather(tripId).then(
      (weather) => !cancelled && setAnswer({ signature, weather }),
      () => undefined,
    );
    return () => {
      cancelled = true;
    };
  }, [signature, tripId]);

  return answer && answer.signature === signature ? answer.weather : undefined;
}

/** The weather where the night of this day is spent. */
export function weatherOfDay(detail: TripDetail, weather: TripWeather | undefined, day: string): WeatherDay | undefined {
  const stop = stopOfDay(detail, day);
  return weather?.stops.find((item) => item.stopId === stop?.id)?.days.find((item) => item.date === day);
}

type Sky = 'sun' | 'cloud' | 'fog' | 'rainy' | 'snow' | 'storm' | 'usualSun' | 'usualCloud' | 'usualRain';

const skyIcon: Record<Sky, string> = {
  sun: 'sun',
  cloud: 'cloud',
  fog: 'fog',
  rainy: 'rain',
  snow: 'snow',
  storm: 'storm',
  usualSun: 'sun',
  usualCloud: 'cloud',
  usualRain: 'rain',
};

/** WMO groups for a forecast; the share of rainy days for the usual weather. */
function skyOf(day: WeatherDay): Sky | undefined {
  if (day.kind === 'usual') {
    if (day.rainPercent === null) return undefined;
    return day.rainPercent >= 50 ? 'usualRain' : day.rainPercent >= 25 ? 'usualCloud' : 'usualSun';
  }
  const { code } = day;
  if (code === null) return undefined;
  if (code <= 1) return 'sun';
  if (code <= 3) return 'cloud';
  if (code === 45 || code === 48) return 'fog';
  if ((code >= 51 && code <= 67) || (code >= 80 && code <= 82)) return 'rainy';
  if ((code >= 71 && code <= 77) || code === 85 || code === 86) return 'snow';
  if (code >= 95 && code <= 99) return 'storm';
  return undefined;
}

const degrees = (value: number | null): string => (value === null ? '–' : `${value}°`);

function SkyIcon({ day }: { day: WeatherDay }) {
  const { t } = useI18n();
  const sky = skyOf(day);
  if (!sky) return null;
  const label = t(`trips.weather.${sky}`);
  return (
    <span className="weather-icon" role="img" aria-label={label} title={label}>
      <Icon name={skyIcon[sky]} size={22} />
    </span>
  );
}

function useRainText() {
  const { t, locale } = useI18n();
  return (day: WeatherDay) => {
    const percent = new Intl.NumberFormat(locale, { style: 'percent' }).format((day.rainPercent ?? 0) / 100);
    return { percent, label: t(day.kind === 'usual' ? 'trips.weather.rainUsual' : 'trips.weather.rain', { percent }) };
  };
}

/** Icon, max / min and rain (from 30 %) in the head of a day. */
export function DayWeather({ day }: { day: WeatherDay }) {
  const { t } = useI18n();
  const rain = useRainText();
  return (
    <span className="day-weather">
      <SkyIcon day={day} />
      <span title={t('trips.weather.temps', { max: degrees(day.maxC), min: degrees(day.minC) })}>
        {degrees(day.maxC)} / {degrees(day.minC)}
      </span>
      {day.rainPercent !== null && day.rainPercent >= 30 && (
        <span className="muted" role="img" aria-label={rain(day).label} title={rain(day).label}>
          💧{rain(day).percent}
        </span>
      )}
      {day.kind === 'usual' && <span className="badge">{t('trips.weather.usualShort')}</span>}
    </span>
  );
}

export function WeatherCredit() {
  const { t } = useI18n();
  return (
    <p className="muted small weather-credit">
      {t('trips.weather.credit')}{' '}
      <a href="https://open-meteo.com/" target="_blank" rel="noreferrer">
        Open-Meteo.com
      </a>
    </p>
  );
}

/** One card per stop, one column per day. */
export function WeatherCards({ detail, weather }: { detail: TripDetail; weather?: TripWeather }) {
  const { t, locale } = useI18n();
  const rain = useRainText();
  const cards = (weather?.stops ?? []).flatMap((entry) => {
    const stop = detail.stops.find((item) => item.id === entry.stopId);
    return stop && entry.days.length > 0 ? [{ stop, days: entry.days }] : [];
  });
  if (cards.length === 0) return null;
  const column = new Intl.DateTimeFormat(locale, { weekday: 'short', day: 'numeric' });

  return (
    <>
      {cards.map(({ stop, days }) => {
        const forecast = days.some((day) => day.kind === 'forecast');
        const usual = days.some((day) => day.kind === 'usual');
        return (
          <div key={stop.id} className="card weather-card">
            <div className="trip-line">
              <h2>{stop.name}</h2>
              <span className="weather-tags">
                {forecast && <span className="badge accent">{t('trips.weather.forecast')}</span>}
                {usual && <span className="badge">{t('trips.weather.usual')}</span>}
              </span>
            </div>
            <ul tabIndex={0} aria-label={`${t('trips.weather.region')}: ${stop.name}`}>
              {days.map((day) => (
                <li key={day.date} className={day.kind}>
                  <span className="capitalize">{column.format(parseDay(day.date))}</span>
                  <SkyIcon day={day} />
                  <strong>{degrees(day.maxC)}</strong>
                  <span className="muted">{degrees(day.minC)}</span>
                  <span className="muted" title={day.rainPercent === null ? undefined : rain(day).label}>
                    {day.rainPercent === null ? '–' : rain(day).percent}
                  </span>
                  {/* Both kinds in one card: each usual day says so. */}
                  {forecast && day.kind === 'usual' && <span className="muted weather-usual">{t('trips.weather.usualShort')}</span>}
                </li>
              ))}
            </ul>
            {usual && <p className="muted small">{t('trips.weather.usualHint')}</p>}
          </div>
        );
      })}
      <WeatherCredit />
    </>
  );
}
