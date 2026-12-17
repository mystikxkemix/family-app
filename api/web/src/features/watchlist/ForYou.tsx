// "For you": titles to watch next, from the household's Jellyfin history
// (GET suggestions). Hidden when there is nothing to suggest or the call fails.
import { useI18n } from '../../i18n';
import { api, jellyfinApi } from '../../lib/api';
import { useLoader } from '../../lib/hooks';
import type { Suggestion } from '../../lib/types';
import { useFeedback } from '../../components/Feedback';
import { Poster } from './Poster';

export function ForYou({ onAdded }: { onAdded: () => Promise<void> }) {
  const { t } = useI18n();
  const { run } = useFeedback();
  const suggestions = useLoader(() => jellyfinApi.suggestions());

  const add = (suggestion: Suggestion) =>
    void run(async () => {
      await api.post('watchlist', {
        kind: suggestion.kind,
        title: suggestion.title,
        year: suggestion.year,
        posterUrl: suggestion.posterUrl,
        externalIds: { tmdb: suggestion.tmdbId },
      });
      await Promise.all([onAdded(), suggestions.reload()]);
    });

  const dismiss = (suggestion: Suggestion) => {
    const same = (other: Suggestion) => other.kind === suggestion.kind && other.tmdbId === suggestion.tmdbId;
    suggestions.setData((current) => current?.filter((other) => !same(other)));
    void run(() => jellyfinApi.dismissSuggestion(suggestion));
  };

  const list = suggestions.data ?? [];
  if (suggestions.error !== undefined || list.length === 0) return null;

  return (
    <>
      <h2 className="section-title">{t('forYou.title')}</h2>
      <ul className="suggestion-row">
        {list.map((suggestion) => (
          <li key={`${suggestion.kind}-${suggestion.tmdbId}`} className="card suggestion" data-testid="suggestion">
            <Poster url={suggestion.posterUrl} kind={suggestion.kind} large />
            <strong className="clamp">
              {suggestion.title} {suggestion.year ? <span className="muted">{suggestion.year}</span> : null}
            </strong>
            {suggestion.reason === 'notSeen' && <span className="muted small">{t('forYou.notSeen')}</span>}
            {suggestion.reason === 'because' && suggestion.basedOn && (
              <span className="muted small">{t('forYou.because', { title: suggestion.basedOn })}</span>
            )}
            {suggestion.onJellyfin && <span className="badge accent">✓ {t('wl.onJellyfin')}</span>}
            <span className="suggestion-actions">
              <button type="button" className="button button-primary" onClick={() => add(suggestion)}>
                {t('wl.add')}
              </button>
              <button type="button" className="button" onClick={() => dismiss(suggestion)}>
                {t('forYou.dismiss')}
              </button>
            </span>
          </li>
        ))}
      </ul>
    </>
  );
}
