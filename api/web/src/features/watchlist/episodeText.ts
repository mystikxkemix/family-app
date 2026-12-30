import { useI18n } from '../../i18n';
import { formatEpisodeDay } from '../../lib/format';

/** "S2 E4", with the name when it is known; nothing for a movie. */
export function episodeCode(season?: number, episode?: number, name?: string): string | undefined {
  if (season === undefined || episode === undefined) return undefined;
  return [`S${season} E${episode}`, name].filter(Boolean).join(' · ');
}

/** A day inside a sentence: French writes "samedi" and "demain" in lower case. */
export function dayInSentence(day: string, locale: string): string {
  return locale.startsWith('fr') ? day.toLocaleLowerCase(locale) : day;
}

/** The day of an episode in words (see formatEpisodeDay). */
export function useEpisodeDay() {
  const { t, locale } = useI18n();
  return (day: string, long?: Intl.DateTimeFormatOptions) =>
    formatEpisodeDay(day, locale, { today: t('tonight.today'), tomorrow: t('tonight.tomorrow') }, long);
}
