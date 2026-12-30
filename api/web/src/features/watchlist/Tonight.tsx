// The Tonight tab: what to go on with, the next episodes and what is ready.
import { useI18n } from '../../i18n';
import { navigate } from '../../lib/hooks';
import { useMe } from '../../lib/session';
import type { Media, Tonight, WatchNext } from '../../lib/types';
import { EmptyState, Loading } from '../../components/ui';
import { Icon } from '../../components/Icon';
import { InterestLine } from '../../components/InterestLine';
import { episodeCode, useEpisodeDay } from './episodeText';
import { DownloadProgress } from './Library';
import { LoadError } from './LoadError';
import { Poster } from './Poster';
import { PosterCard } from './PosterCard';
import { jellyfinItemLink } from './Seen';

export function TonightTab({
  tonight,
  error,
  onRetry,
  items,
  onPick,
  onDownloads,
  onLibrary,
}: {
  tonight?: Tonight;
  error: unknown;
  onRetry: () => Promise<void>;
  /** The whole watchlist, for the downloads line. */
  items: Media[];
  /** Absent when there is nothing to choose from. */
  onPick?: () => void;
  onDownloads: () => void;
  onLibrary: () => void;
}) {
  const { t, tp } = useI18n();

  if (!tonight) {
    return error === undefined ? <Loading /> : <LoadError error={error} onRetry={onRetry} />;
  }

  let stuck = 0;
  let running = 0;
  for (const media of items) {
    if (media.library?.state === 'downloadIssue') stuck++;
    else if (media.library?.state === 'downloading') running++;
  }
  const empty = tonight.continue.length === 0 && tonight.nextEpisodes.length === 0 && tonight.ready.length === 0;
  const pickButton = onPick && (
    <button type="button" className="button" onClick={onPick}>
      <Icon name="dice" size={18} /> {t('tonight.pick')}
    </button>
  );

  return (
    <>
      {error !== undefined && <LoadError error={error} onRetry={onRetry} />}
      {(stuck > 0 || running > 0) && (
        <button type="button" className="card link-entry" onClick={onDownloads} data-testid="tonight-downloads">
          <Icon name="download" size={18} />
          <span>{stuck > 0 ? tp('tonight.stuck', stuck) : tp('tonight.running', running)}</span>
          {stuck > 0 && <span className="badge warning">{stuck}</span>}
          <Icon name="chevron" size={18} />
        </button>
      )}
      {empty && (
        <EmptyState
          icon="watchlist"
          title={t('tonight.emptyTitle')}
          body={t('tonight.emptyBody')}
          action={
            <div className="tool-buttons">
              <button type="button" className="button button-primary" onClick={onLibrary}>
                {t('tonight.openLibrary')}
              </button>
              {pickButton}
            </div>
          }
        />
      )}
      {tonight.continue.length > 0 && (
        <>
          <h2 className="section-title">{t('tonight.continue')}</h2>
          <ul className="watch-grid">
            {tonight.continue.map((entry) => (
              <ContinueCard key={entry.jellyfinItemId} entry={entry} />
            ))}
          </ul>
        </>
      )}
      {tonight.nextEpisodes.length > 0 && (
        <>
          <h2 className="section-title">{t('tonight.next')}</h2>
          <ul className="card next-list">
            {tonight.nextEpisodes.map((media) => (
              <NextRow key={media.id} media={media} />
            ))}
          </ul>
        </>
      )}
      {tonight.ready.length > 0 && (
        <>
          <div className="section-head">
            <h2 className="section-title">{t('tonight.ready')}</h2>
            {!empty && pickButton}
          </div>
          <ul className="poster-grid">
            {tonight.ready.map((media) => (
              <PosterCard key={media.id} media={media}>
                <InterestLine userIds={media.interestedUserIds} />
              </PosterCard>
            ))}
          </ul>
        </>
      )}
      {!empty && tonight.ready.length === 0 && pickButton && <div className="tool-buttons">{pickButton}</div>}
    </>
  );
}

function ContinueCard({ entry }: { entry: WatchNext }) {
  const { t } = useI18n();
  const me = useMe();
  const { media } = entry;
  const open = () => navigate(`/watchlist/${media.id}`);
  const link = jellyfinItemLink(entry.jellyfinItemId, me.integrations.jellyfinUrl);
  const code = episodeCode(entry.season, entry.episode, entry.episodeName);
  const watch = (
    <>
      <Icon name="play" size={18} /> {t('tonight.watch')}
    </>
  );
  return (
    <li className="card watch-card" data-testid="continue-card">
      <button type="button" className="watch-poster" onClick={open} aria-label={media.title}>
        <Poster url={media.posterUrl} kind={media.kind} />
      </button>
      <div className="watch-body">
        <button type="button" className="watch-title" onClick={open}>
          <strong className="clamp">{media.title}</strong>
          {code && <span className="muted small clamp">{code}</span>}
        </button>
        {entry.progress !== undefined && <DownloadProgress progress={entry.progress} label={media.title} />}
        {link ? (
          <a className="button button-primary" href={link} target="_blank" rel="noopener noreferrer">
            {watch}
          </a>
        ) : (
          <button type="button" className="button button-primary" onClick={open}>
            {watch}
          </button>
        )}
      </div>
    </li>
  );
}

function NextRow({ media }: { media: Media }) {
  const episodeDay = useEpisodeDay();
  const next = media.nextEpisode;
  if (!next) return null;
  return (
    <li>
      <button type="button" className="row-main" onClick={() => navigate(`/watchlist/${media.id}`)}>
        <Poster url={media.posterUrl} kind={media.kind} />
        <span className="row-text grow-text">
          <strong className="clamp">{media.title}</strong>
          <span className="muted small clamp">{episodeCode(next.season, next.episode, next.name)}</span>
        </span>
        <span className="badge accent">{episodeDay(next.date)}</span>
      </button>
    </li>
  );
}
