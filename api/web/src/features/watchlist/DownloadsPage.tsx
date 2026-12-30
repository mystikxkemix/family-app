// Every torrent of the household. The ones without a title come first: someone
// picks the title by hand.
import { useState } from 'react';
import { useI18n } from '../../i18n';
import { api, downloadsApi } from '../../lib/api';
import { navigate, useLoader } from '../../lib/hooks';
import type { Media, MediaDownload } from '../../lib/types';
import { useErrorText, useFeedback } from '../../components/Feedback';
import { EmptyState, Loading, Modal, PageHeader } from '../../components/ui';
import { Icon } from '../../components/Icon';
import { Poster } from './Poster';
import { DownloadDetails, TorrentName } from './Torrent';

export function DownloadsPage() {
  const { t } = useI18n();
  const { run } = useFeedback();
  const errorText = useErrorText();
  const downloads = useLoader(downloadsApi.all);
  const [linking, setLinking] = useState<MediaDownload>();

  const link = (download: MediaDownload, mediaId: string | null) =>
    void run(async () => {
      const updated = await downloadsApi.link(download.id, mediaId);
      downloads.setData((current) => current?.map((other) => (other.id === updated.id ? updated : other)));
    });

  const unlinked = downloads.data?.filter((download) => !download.mediaId) ?? [];
  const linked = downloads.data?.filter((download) => download.mediaId) ?? [];

  const card = (download: MediaDownload) => (
    <li key={download.id} className="card download-card" data-testid="download-card">
      {download.mediaId && (
        <button type="button" className="download-title" onClick={() => navigate(`/watchlist/${download.mediaId}`)}>
          <Poster url={download.mediaPosterUrl} kind={download.kind ?? 'movie'} />
          <strong>{download.mediaTitle}</strong>
          <Icon name="chevron" size={18} />
        </button>
      )}
      <DownloadDetails download={download} />
      {download.mediaId ? (
        <button type="button" className="button" onClick={() => link(download, null)}>
          {t('downloads.unlink')}
        </button>
      ) : (
        <button type="button" className="button button-primary" onClick={() => setLinking(download)}>
          <Icon name="link" size={18} /> {t('downloads.choose')}
        </button>
      )}
    </li>
  );

  return (
    <section className="page narrow">
      <PageHeader title={t('downloads.title')} onBack={() => navigate('/watchlist')} backLabel={t('wl.title')} />
      {downloads.loading && <Loading />}
      {!downloads.data && downloads.error !== undefined && (
        <div className="card form-card">
          <p className="warning">{errorText(downloads.error)}</p>
          <button type="button" className="button" onClick={() => void downloads.reload()}>
            {t('downloads.retry')}
          </button>
        </div>
      )}
      {downloads.data?.length === 0 && <EmptyState icon="download" title={t('downloads.emptyTitle')} body={t('downloads.emptyBody')} />}
      {unlinked.length > 0 && (
        <>
          <h2 className="section-title">{t('downloads.unlinked')}</h2>
          <ul className="download-cards">{unlinked.map(card)}</ul>
        </>
      )}
      {linked.length > 0 && (
        <>
          <h2 className="section-title">{t('downloads.all')}</h2>
          <ul className="download-cards">{linked.map(card)}</ul>
        </>
      )}
      {linking && (
        <TitlePicker
          download={linking}
          onClose={() => setLinking(undefined)}
          onPick={(mediaId) => {
            link(linking, mediaId);
            setLinking(undefined);
          }}
        />
      )}
    </section>
  );
}

/** Choose one of the household's titles for a torrent. */
function TitlePicker({
  download,
  onPick,
  onClose,
}: {
  download: MediaDownload;
  onPick: (mediaId: string) => void;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const errorText = useErrorText();
  const titles = useLoader(() => api.get<Media[]>('watchlist'));
  const [filter, setFilter] = useState('');
  const wanted = filter.trim().toLocaleLowerCase();
  const visible = titles.data?.filter((media) => media.title.toLocaleLowerCase().includes(wanted));

  return (
    <Modal title={t('downloads.choose')} onClose={onClose}>
      <TorrentName name={download.releaseTitle} />
      <input value={filter} onChange={(e) => setFilter(e.target.value)} aria-label={t('downloads.filter')} placeholder={t('downloads.filter')} />
      {titles.loading && <Loading />}
      {!titles.data && titles.error !== undefined && <p className="warning">{errorText(titles.error)}</p>}
      {visible?.length === 0 && <p className="muted center">{t('downloads.noTitle')}</p>}
      {visible && visible.length > 0 && (
        <ul className="results">
          {visible.map((media) => (
            <li key={media.id}>
              <button type="button" onClick={() => onPick(media.id)}>
                <Poster url={media.posterUrl} kind={media.kind} />
                <span className="row-text">
                  <strong>{media.title}</strong>
                  <span className="muted small">{[media.year, t(`kind.${media.kind}`)].filter(Boolean).join(' · ')}</span>
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </Modal>
  );
}
