import { useEffect, useId, useState } from 'react';
import { useI18n } from '../../i18n';
import { api } from '../../lib/api';
import { formatRuntime } from '../../lib/format';
import type { MediaKind, MediaSearchResult } from '../../lib/types';
import { useFeedback } from '../../components/Feedback';
import { Icon } from '../../components/Icon';
import { Loading } from '../../components/ui';
import { Poster } from './Poster';

/**
 * Title search (TMDB when the server has a key, else Radarr/Sonarr), in the
 * website's language. Used by the editor and by "Find the details".
 */
export function MediaSearch({
  kind,
  initialQuery = '',
  autoSearch = false,
  onPick,
}: {
  kind: MediaKind;
  initialQuery?: string;
  autoSearch?: boolean;
  onPick: (result: MediaSearchResult) => void;
}) {
  const { t, lang } = useI18n();
  const { run } = useFeedback();
  const [query, setQuery] = useState(initialQuery);
  const [results, setResults] = useState<MediaSearchResult[]>();
  const [searching, setSearching] = useState(false);
  // The one result whose full summary is shown.
  const [openKey, setOpenKey] = useState<string>();

  const search = async (term: string) => {
    const text = term.trim();
    if (!text) return;
    setSearching(true);
    setOpenKey(undefined);
    await run(async () => setResults(await api.get<MediaSearchResult[]>('search/media', { kind, q: text, lang })));
    setSearching(false);
  };

  useEffect(() => {
    if (autoSearch) void search(initialQuery);
    // Only the first search is automatic.
  }, []);

  // A new kind (movie/show) makes the old results wrong.
  useEffect(() => {
    setResults(undefined);
    setOpenKey(undefined);
  }, [kind]);

  return (
    <div className="search-box">
      <div className="search-row">
        <input
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          onKeyDown={(e) => {
            // Enter searches; it must not submit (save) the surrounding form.
            if (e.key === 'Enter') {
              e.preventDefault();
              void search(query);
            }
          }}
          placeholder={t('wl.search')}
          aria-label={t('wl.search')}
        />
        <button type="button" className="button" onClick={() => void search(query)} disabled={searching || !query.trim()} aria-label={t('wl.search')}>
          <Icon name="search" size={18} />
        </button>
      </div>
      {searching && <Loading />}
      {results && results.length === 0 && !searching && <p className="muted small center">{t('details.noResult')}</p>}
      {results && results.length > 0 && (
        <ul className="results media-results">
          {results.map((result) => {
            const key = `${result.externalIds.tmdb ?? ''}-${result.externalIds.tvdb ?? ''}-${result.title}-${result.year ?? ''}`;
            return (
              <ResultRow
                key={key}
                result={result}
                open={openKey === key}
                onToggle={() => setOpenKey(openKey === key ? undefined : key)}
                onPick={onPick}
              />
            );
          })}
        </ul>
      )}
    </div>
  );
}

/** One result: the row picks it, the info button shows the full summary under it. */
function ResultRow({
  result,
  open,
  onToggle,
  onPick,
}: {
  result: MediaSearchResult;
  open: boolean;
  onToggle: () => void;
  onPick: (result: MediaSearchResult) => void;
}) {
  const { t, locale } = useI18n();
  const moreId = useId();

  const length =
    result.kind === 'movie'
      ? result.runtimeMinutes
        ? formatRuntime(result.runtimeMinutes, t)
        : undefined
      : result.seasons
        ? t(result.seasons === 1 ? 'details.seasons.one' : 'details.seasons.other', { count: result.seasons })
        : undefined;
  // A rating of 0 means nobody voted.
  const rating = result.rating
    ? `★\u00a0${new Intl.NumberFormat(locale, { maximumFractionDigits: 1, minimumFractionDigits: 1 }).format(result.rating)}`
    : undefined;
  const facts = [result.year, length, rating].filter(Boolean).join(' · ');
  const genres = result.genres?.join(', ');
  const directors = result.directors?.join(', ');
  const actors = result.cast?.slice(0, 3).join(', ');
  const trailer = result.trailerUrl?.startsWith('https://') ? result.trailerUrl : undefined;
  const hasMore = Boolean(result.overview || trailer);
  const name = [result.title, result.year].filter(Boolean).join(', ');

  return (
    <li>
      <div className="result-row">
        <button type="button" className="result-pick" onClick={() => onPick(result)}>
          <Poster url={result.posterUrl} kind={result.kind} />
          <span className="row-text">
            <strong>{result.title}</strong>
            {result.originalTitle && result.originalTitle !== result.title && <span className="muted small">{result.originalTitle}</span>}
            {facts && <span className="muted small">{facts}</span>}
            {genres && <span className="muted small">{genres}</span>}
            {directors && (
              <span className="small">
                {result.kind === 'movie' ? t('details.directedBy') : t('details.createdBy')} {directors}
              </span>
            )}
            {actors && <span className="small">{actors}</span>}
            {!directors && !actors && result.overview && <span className="muted small clamp">{result.overview}</span>}
            {result.inLibrary && <span className="badge success">{t('wl.inLibrary')}</span>}
          </span>
        </button>
        {hasMore && (
          <button
            type="button"
            className="result-info"
            aria-expanded={open}
            aria-controls={moreId}
            aria-label={t('wl.moreAbout', { title: name })}
            onClick={onToggle}
          >
            <Icon name="info" size={24} />
          </button>
        )}
      </div>
      {hasMore && (
        <div className="result-more" id={moreId} hidden={!open}>
          {result.overview && <p>{result.overview}</p>}
          {trailer && (
            <a className="button" href={trailer} target="_blank" rel="noopener noreferrer">
              <Icon name="play" size={18} /> {t('details.trailer')}
            </a>
          )}
          <button type="button" className="button button-primary button-block" onClick={() => onPick(result)}>
            {t('wl.choose')}
          </button>
        </div>
      )}
    </li>
  );
}
