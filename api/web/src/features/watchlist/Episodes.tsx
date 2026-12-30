// A show's page: the next episode, what to watch now, and the episodes of a
// season. Nothing on an older server (404).
import { useRef, useState } from 'react';
import { useI18n } from '../../i18n';
import { watchApi, type EpisodeChoice } from '../../lib/api';
import { useLoader } from '../../lib/hooks';
import { useMe } from '../../lib/session';
import type { Episode, Media, ShowEpisodes } from '../../lib/types';
import { Loading } from '../../components/ui';
import { Icon } from '../../components/Icon';
import { episodeCode, useEpisodeDay } from './episodeText';
import { percentOf } from './Library';
import { LoadError } from './LoadError';
import { jellyfinItemLink } from './Seen';

export function ShowSection({
  media,
  onFind,
}: {
  media: Media;
  /** Opens the torrent search; absent without a tool to search with. */
  onFind?: (choice: EpisodeChoice) => void;
}) {
  const { t } = useI18n();
  const me = useMe();
  const [chosen, setChosen] = useState<number>();
  const show = useLoader(() => watchApi.episodes(media.id, chosen), [media.id, chosen]);
  // The picker stays in place while another season loads.
  const last = useRef<ShowEpisodes>(undefined);
  if (show.data) last.current = show.data;
  if (show.data === null) return null;

  const known = last.current;
  // An answer for another season can arrive late.
  const current = show.data && (chosen === undefined || show.data.season === chosen) ? show.data : undefined;
  const next = known?.next;
  const nextLink = next && jellyfinItemLink(next.jellyfinItemId, me.integrations.jellyfinUrl);
  const season = chosen ?? known?.season;
  const summary = known?.seasons.find((entry) => entry.season === season);
  const seasonName = (number: number) => (number === 0 ? t('show.specials') : t('downloads.seasonNumber', { season: number }));

  return (
    <>
      <NextEpisodeCard media={media} />
      {next && nextLink && (
        <a className="button button-primary button-block" href={nextLink} target="_blank" rel="noopener noreferrer">
          <Icon name="play" size={18} />{' '}
          {next.season === undefined ? t('tonight.watch') : t('show.watch', { code: `S${next.season} E${next.episode}` })}
        </a>
      )}
      {!current && show.error !== undefined && <LoadError error={show.error} onRetry={show.reload} />}
      {!known && show.error === undefined && <Loading />}
      {known && (
        <>
          <h2 className="section-title">{t('show.episodes')}</h2>
          <div className="card episodes" data-testid="episodes">
            {known.seasons.length > 0 && (
              <div className="episodes-head">
                <select aria-label={t('show.season')} value={season} onChange={(e) => setChosen(Number(e.target.value))}>
                  {known.seasons.map((entry) => (
                    <option key={entry.season} value={entry.season}>
                      {seasonName(entry.season)}
                    </option>
                  ))}
                </select>
                {summary && (
                  <span className="muted small">
                    {t('show.counts', { out: summary.out, total: summary.total, ready: summary.ready })}
                  </span>
                )}
              </div>
            )}
            {!current && show.error === undefined && <Loading />}
            {current && current.episodes.length === 0 && <p className="muted center">{t('show.noEpisodes')}</p>}
            {current && current.episodes.length > 0 && (
              <ul>
                {current.episodes.map((episode) => (
                  <EpisodeRow key={episode.episode} episode={episode} onFind={onFind} />
                ))}
              </ul>
            )}
          </div>
        </>
      )}
    </>
  );
}

function NextEpisodeCard({ media }: { media: Media }) {
  const { t } = useI18n();
  const episodeDay = useEpisodeDay();
  const next = media.nextEpisode;
  let value: string;
  if (next) value = episodeDay(next.date, { weekday: 'long', day: 'numeric', month: 'long' });
  else if (media.showStatus === 'ended') value = t('show.finished');
  else if (media.showStatus) value = t('show.noDate');
  else return null;
  return (
    <div className="card next-episode" data-testid="next-episode">
      <span className="muted small">{t('show.nextEpisode')}</span>
      <strong>{value}</strong>
      {next && <span className="muted small">{episodeCode(next.season, next.episode, next.name)}</span>}
    </div>
  );
}

/** A ready episode opens in Jellyfin, a missing one opens the torrent search. */
function EpisodeRow({ episode, onFind }: { episode: Episode; onFind?: (choice: EpisodeChoice) => void }) {
  const { t } = useI18n();
  const me = useMe();
  const episodeDay = useEpisodeDay();
  const link = episode.state === 'ready' ? jellyfinItemLink(episode.jellyfinItemId, me.integrations.jellyfinUrl) : undefined;
  // Specials have no season search.
  const find = episode.state === 'missing' && episode.season > 0 ? onFind : undefined;

  const badges = {
    ready: ['success', t('downloads.state.imported')],
    downloading: ['accent', `⬇︎ ${episode.progress === undefined ? t('library.state.downloading') : `${percentOf(episode.progress)}%`}`],
    missing: ['', t('library.state.none')],
    notOut: ['', t('show.notOut')],
  } as const;
  const [tone, text] = badges[episode.state] ?? badges.missing;

  const content = (
    <>
      <span className="row-text grow-text">
        <strong className="small">
          {episode.episode}. {episode.name ?? t('show.episodeName', { episode: episode.episode })}
        </strong>
        {episode.airDate && <span className="muted small">{episodeDay(episode.airDate)}</span>}
      </span>
      {episode.watched && (
        <span className="watched-mark" role="img" aria-label={t('show.watched')} title={t('show.watched')}>
          <Icon name="check" size={18} />
        </span>
      )}
      <span className={`badge ${tone}`}>{text}</span>
      {link && <Icon name="play" size={18} />}
      {find && <Icon name="search" size={18} />}
    </>
  );

  return (
    <li data-testid="episode" data-state={episode.state}>
      {link ? (
        <a className="episode-row" href={link} target="_blank" rel="noopener noreferrer">
          {content}
        </a>
      ) : find ? (
        <button
          type="button"
          className="episode-row"
          title={t('show.find')}
          onClick={() => find({ season: episode.season, episode: episode.episode })}
        >
          {content}
        </button>
      ) : (
        <div className="episode-row">{content}</div>
      )}
    </li>
  );
}
