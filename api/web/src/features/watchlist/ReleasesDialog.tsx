import { useEffect, useRef, useState } from 'react';
import { useI18n } from '../../i18n';
import { ApiError, downloadsApi, type EpisodeChoice } from '../../lib/api';
import { formatBytes, formatNames, formatRelative } from '../../lib/format';
import type { Media, MediaRelease } from '../../lib/types';
import { useErrorText, useFeedback } from '../../components/Feedback';
import { Field, Modal } from '../../components/ui';
import { Icon } from '../../components/Icon';
import { TorrentName } from './Torrent';

/** Approved releases first, then the most seeded (usenet ones have no seeders). */
function sortReleases(releases: MediaRelease[]): MediaRelease[] {
  return [...releases].sort((a, b) => Number(b.approved) - Number(a.approved) || (b.seeders ?? -1) - (a.seeders ?? -1));
}

/** Search the releases of a title (of one season or episode for a show) and send one to download. */
export function ReleasesDialog({
  media,
  seasons,
  toolName,
  initial,
  onGrabbed,
  onClose,
}: {
  media: Media;
  /** Number of seasons of a show, when TMDB knows it. */
  seasons?: number;
  /** The tool that searches, for its error message. */
  toolName: string;
  /** The season and episode to search at once. */
  initial?: EpisodeChoice;
  onGrabbed: () => void;
  onClose: () => void;
}) {
  const { t, locale } = useI18n();
  const { showError, showInfo } = useFeedback();
  const errorText = useErrorText();
  const isShow = media.kind === 'show';
  const [season, setSeason] = useState(String(initial?.season ?? 1));
  const [episode, setEpisode] = useState(initial?.episode ? String(initial.episode) : '');
  const [releases, setReleases] = useState<MediaRelease[]>();
  const [searching, setSearching] = useState(false);
  const [error, setError] = useState<unknown>();
  const [expired, setExpired] = useState(false);
  const [sending, setSending] = useState(false);
  /** Stops the running search. */
  const running = useRef<AbortController>(undefined);

  const choice = (): EpisodeChoice => (isShow ? { season: Number(season), episode: Number(episode) || undefined } : {});

  /** The generic "upstream" text is about TMDB: say which tool it is here. */
  const readable = (failure: unknown) =>
    failure instanceof ApiError && failure.code === 'upstream' ? t('library.toolUnreachable', { tool: toolName }) : failure;

  const reset = () => {
    setReleases(undefined);
    setError(undefined);
    setExpired(false);
  };

  const search = async () => {
    running.current?.abort();
    const controller = new AbortController();
    running.current = controller;
    reset();
    setSearching(true);
    try {
      const found = await downloadsApi.search(media.id, choice(), controller.signal);
      setReleases(sortReleases(found));
    } catch (failure) {
      // Stopped: a newer search (or nobody) takes over.
      if (controller.signal.aborted) return;
      setError(readable(failure));
    }
    setSearching(false);
  };

  // A movie has nothing to choose: search at once. A show waits for the season,
  // unless the dialog opens on an episode.
  useEffect(() => {
    if (!isShow || initial) void search();
    // Closing the dialog stops the search.
    return () => running.current?.abort();
  }, []);

  const grab = async (release: MediaRelease) => {
    if (!window.confirm(t('wl.grabConfirm', { media: media.title, title: release.title }))) return;
    setSending(true);
    try {
      await downloadsApi.grab(media.id, release, choice());
      showInfo(t('wl.downloadSent'));
      onGrabbed();
      onClose();
    } catch (failure) {
      if (failure instanceof ApiError && failure.status === 409) setExpired(true);
      else showError(readable(failure));
      setSending(false);
    }
  };

  const onEnter = (event: React.KeyboardEvent) => {
    if (event.key !== 'Enter') return;
    event.preventDefault();
    void search();
  };

  return (
    <Modal title={t('wl.releasesTitle')} onClose={onClose}>
      <strong>{media.title}</strong>
      {isShow && (
        <div className="episode-choice">
          <Field label={t('downloads.season')}>
            {seasons ? (
              <select
                value={season}
                disabled={searching}
                onChange={(e) => {
                  setSeason(e.target.value);
                  reset();
                }}
              >
                {Array.from({ length: Math.max(seasons, Number(season)) }, (_, index) => (
                  <option key={index} value={index + 1}>
                    {index + 1}
                  </option>
                ))}
              </select>
            ) : (
              <input
                type="number"
                min={1}
                value={season}
                disabled={searching}
                onKeyDown={onEnter}
                onChange={(e) => {
                  setSeason(e.target.value);
                  reset();
                }}
              />
            )}
          </Field>
          <Field label={t('downloads.episode')}>
            <input
              type="number"
              min={1}
              value={episode}
              placeholder={t('downloads.wholeSeason')}
              disabled={searching}
              onKeyDown={onEnter}
              onChange={(e) => {
                setEpisode(e.target.value);
                reset();
              }}
            />
          </Field>
          <button type="button" className="button button-primary" onClick={() => void search()} disabled={searching || !(Number(season) > 0)}>
            <Icon name="search" size={18} /> {t('downloads.search')}
          </button>
        </div>
      )}
      {searching && (
        <p className="muted center" role="status">
          {t('downloads.searching')}
        </p>
      )}
      {(error !== undefined || expired) && (
        <>
          <p className="warning">{expired ? t('downloads.expired') : errorText(error)}</p>
          <button type="button" className="button" onClick={() => void search()}>
            <Icon name="search" size={18} /> {t('downloads.searchAgain')}
          </button>
        </>
      )}
      {releases && releases.length === 0 && <p className="muted center">{t('wl.noReleases')}</p>}
      {!expired && releases && releases.length > 0 && (
        <ul className="releases">
          {releases.map((release) => (
            <li key={`${release.indexerId}-${release.guid}`}>
              <button type="button" onClick={() => void grab(release)} disabled={sending}>
                <strong className="small">
                  {[release.quality, release.languages && formatNames(release.languages, locale)].filter(Boolean).join(' · ')}
                </strong>
                <TorrentName name={release.title} />
                <span className="muted small release-meta">
                  <span>{formatBytes(release.size, locale)}</span>
                  {release.seeders !== undefined && <span>{t('wl.seeders', { count: release.seeders })}</span>}
                  <span>{formatRelative(new Date(release.publishDate), locale)}</span>
                  {release.indexer && <span>{release.indexer}</span>}
                </span>
                {!release.approved && (
                  <span className="release-rejections">
                    {t('downloads.rejected')}
                    {release.rejections.length > 0 && `: ${release.rejections.join(' · ')}`}
                  </span>
                )}
              </button>
            </li>
          ))}
        </ul>
      )}
    </Modal>
  );
}
