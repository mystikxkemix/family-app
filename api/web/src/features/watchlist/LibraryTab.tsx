// The Library tab: every title, with a search and filters.
import { useState } from 'react';
import { useI18n } from '../../i18n';
import { searchKey } from '../../lib/format';
import { useMe } from '../../lib/session';
import { mediaStatuses, type Media, type MediaKind, type MediaStatus } from '../../lib/types';
import { EmptyState, Loading, Segmented } from '../../components/ui';
import { Icon } from '../../components/Icon';
import { InterestLine } from '../../components/InterestLine';
import { dayInSentence, useEpisodeDay } from './episodeText';
import { LinkProblems } from './FixLink';
import { isDownloading, WhereBadge } from './Library';
import { LoadError } from './LoadError';
import { PosterCard } from './PosterCard';

type KindFilter = MediaKind | 'all';
/** A status, or "Downloading" (any status, download running or stuck). */
type StatusFilter = MediaStatus | 'downloading' | 'all';

/** The filters, kept in memory: opening a title and coming back keeps them. */
let lastFilters: { query: string; kind: KindFilter; status: StatusFilter } = { query: '', kind: 'all', status: 'all' };

export function LibraryTab({
  items,
  error,
  onRetry,
  onChanged,
  onAdd,
  onPick,
}: {
  items?: Media[];
  error: unknown;
  onRetry: () => Promise<void>;
  onChanged: () => void;
  /** Opens the add form with this title. */
  onAdd: (title: string) => void;
  /** The random pick, here only when there is no Tonight tab. */
  onPick?: () => void;
}) {
  const { t, locale } = useI18n();
  const me = useMe();
  const episodeDay = useEpisodeDay();
  const [filters, setFilters] = useState(lastFilters);
  const change = (next: Partial<typeof filters>) => {
    lastFilters = { ...filters, ...next };
    setFilters(lastFilters);
  };
  const { query, kind, status } = filters;

  const wanted = searchKey(query);
  const visible = (items ?? []).filter(
    (media) =>
      (kind === 'all' || media.kind === kind) &&
      (status === 'all' || (status === 'downloading' ? isDownloading(media) : media.status === status)) &&
      searchKey(media.title).includes(wanted),
  );
  // "Downloading" only makes sense with Radarr or Sonarr (or when a title downloads).
  const showDownloading =
    me.integrations.radarr || me.integrations.sonarr || status === 'downloading' || (items ?? []).some(isDownloading);
  const statuses: { value: StatusFilter; label: string }[] = [
    { value: 'all', label: t('lib.allStatuses') },
    ...mediaStatuses.map((value) => ({ value, label: t(`status.${value}`) })),
  ];
  if (showDownloading) statuses.push({ value: 'downloading', label: t('library.filter') });

  return (
    <>
      {me.integrations.jellyfin && <LinkProblems onChanged={onChanged} />}
      <input
        type="search"
        value={query}
        onChange={(e) => change({ query: e.target.value })}
        placeholder={t('lib.search')}
        aria-label={t('lib.search')}
      />
      <div className="library-filters">
        <Segmented
          label={t('lib.kindFilter')}
          value={kind}
          onChange={(value) => change({ kind: value })}
          options={[
            { value: 'all', label: t('lib.allKinds') },
            { value: 'movie', label: t('lib.movies') },
            { value: 'show', label: t('lib.shows') },
          ]}
        />
        <div className="chips" role="group" aria-label={t('lib.statusFilter')}>
          {statuses.map((option) => (
            <button
              key={option.value}
              type="button"
              className="chip"
              aria-pressed={option.value === status}
              onClick={() => change({ status: option.value })}
            >
              {option.label}
            </button>
          ))}
        </div>
      </div>
      {onPick && (
        <div className="tool-buttons">
          <button type="button" className="button" onClick={onPick}>
            <Icon name="dice" size={18} /> {t('wl.pick')}
          </button>
        </div>
      )}
      {error !== undefined && <LoadError error={error} onRetry={onRetry} />}
      {!items && error === undefined && <Loading />}
      {items && visible.length === 0 && (
        <>
          {wanted ? (
            <EmptyState
              icon="search"
              title={t('lib.noMatch')}
              body=""
              action={
                <button type="button" className="button button-primary wrap" onClick={() => onAdd(query.trim())}>
                  <Icon name="plus" size={18} /> {t('lib.searchAdd', { title: query.trim() })}
                </button>
              }
            />
          ) : (
            <EmptyState
              icon="watchlist"
              title={t('wl.emptyTitle')}
              body={status === 'downloading' ? t('library.filterEmpty') : t('wl.emptyBody')}
            />
          )}
        </>
      )}
      <ul className="poster-grid">
        {visible.map((media) => (
          <PosterCard key={media.id} media={media} badge={<WhereBadge media={media} />}>
            {media.nextEpisode ? (
              <span className="muted small">
                {t('lib.next', {
                  date: dayInSentence(
                    episodeDay(media.nextEpisode.date, { weekday: 'short', day: 'numeric', month: 'short' }),
                    locale,
                  ),
                })}
              </span>
            ) : (
              <span className="muted small">{[media.year, t(`kind.${media.kind}`)].filter(Boolean).join(' · ')}</span>
            )}
            <InterestLine userIds={media.interestedUserIds} />
          </PosterCard>
        ))}
      </ul>
    </>
  );
}
