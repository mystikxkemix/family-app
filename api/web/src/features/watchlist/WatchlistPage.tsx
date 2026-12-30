import { useEffect, useState } from 'react';
import { useI18n } from '../../i18n';
import { api, watchApi } from '../../lib/api';
import { navigate, useLoader, usePath } from '../../lib/hooks';
import { useMe } from '../../lib/session';
import type { Media } from '../../lib/types';
import { useFeedback } from '../../components/Feedback';
import { IconButton, Modal, PageHeader, Segmented } from '../../components/ui';
import { rememberTab, showTab, tabOfPath, type AreaTab } from './area';
import { DownloadsTab } from './DownloadsPage';
import { ForYou } from './ForYou';
import { LibraryTab } from './LibraryTab';
import { MediaEditor } from './MediaEditor';
import { Poster } from './Poster';
import { TonightTab } from './Tonight';

/** Movies and shows to watch together: Tonight, Library and Downloads. */
export function WatchlistPage() {
  const { t } = useI18n();
  const me = useMe();
  const { run } = useFeedback();
  const path = usePath();
  const items = useLoader(() => api.get<Media[]>('watchlist'));
  // Null: an older server, without the Tonight page.
  const tonight = useLoader(watchApi.tonight);
  const [picked, setPicked] = useState<AreaTab>(() => tabOfPath(path));
  /** The title to add: "" for an empty form. */
  const [adding, setAdding] = useState<string>();
  const [pick, setPick] = useState<Media>();

  // The address decides for Downloads (browser back and forward).
  useEffect(() => setPicked(tabOfPath(path)), [path]);

  const noTonight = tonight.data === null;
  const tab = noTonight && picked === 'tonight' ? 'library' : picked;
  useEffect(() => rememberTab(picked), [picked]);

  const select = (next: AreaTab) => {
    showTab(next);
    setPicked(next);
  };

  const reload = async () => {
    await Promise.all([items.reload(), tonight.reload()]);
  };

  const toWatch = (items.data ?? []).filter((media) => media.status === 'toWatch');

  /** A random title to watch, a film when there is one; titles that everyone wants come first. */
  const pickRandom = () => {
    const films = toWatch.filter((media) => media.kind === 'movie');
    const candidates = films.length > 0 ? films : toWatch;
    const everyone = candidates.filter((media) => media.interestedUserIds.length >= Math.max(me.members.length, 1));
    const pool = everyone.length > 0 ? everyone : candidates;
    setPick(pool[Math.floor(Math.random() * pool.length)]);
  };

  const startWatching = (media: Media) => {
    setPick(undefined);
    void run(async () => {
      await api.patch<Media>(`watchlist/${media.id}`, { status: 'watching' });
      await reload();
    });
  };

  const tabs: { value: AreaTab; label: string }[] = [
    { value: 'library', label: t('tonight.library') },
    { value: 'downloads', label: t('downloads.title') },
  ];
  if (!noTonight) tabs.unshift({ value: 'tonight', label: t('tonight.tab') });

  const onPick = toWatch.length > 0 ? pickRandom : undefined;
  const forYou = <ForYou onAdded={reload} />;

  return (
    <section className="page">
      <PageHeader
        title={t('wl.title')}
        actions={<IconButton icon="plus" label={t('wl.add')} kind="primary" onClick={() => setAdding('')} compact />}
      />
      <div className="area-tabs">
        <Segmented label={t('wl.title')} value={tab} onChange={select} options={tabs} />
      </div>
      {tab === 'tonight' && (
        <>
          <TonightTab
            tonight={tonight.data ?? undefined}
            error={tonight.error}
            onRetry={tonight.reload}
            items={items.data ?? []}
            onPick={onPick}
            onDownloads={() => select('downloads')}
            onLibrary={() => select('library')}
          />
          {forYou}
        </>
      )}
      {tab === 'library' && (
        <>
          <LibraryTab
            items={items.data}
            error={items.error}
            onRetry={items.reload}
            onChanged={() => void reload()}
            onAdd={setAdding}
            onPick={noTonight ? onPick : undefined}
          />
          {noTonight && forYou}
        </>
      )}
      {tab === 'downloads' && <DownloadsTab />}
      {adding !== undefined && <MediaEditor initialTitle={adding} onClose={() => setAdding(undefined)} onSaved={reload} />}
      {pick && (
        <Modal
          title={t('wl.pickTitle')}
          onClose={() => setPick(undefined)}
          footer={
            <>
              <button type="button" className="button" onClick={pickRandom}>
                {t('wl.pickAgain')}
              </button>
              <button type="button" className="button button-primary" onClick={() => startWatching(pick)}>
                {t('wl.letsWatch')}
              </button>
            </>
          }
        >
          <button type="button" className="pick poster-card" onClick={() => navigate(`/watchlist/${pick.id}`)}>
            <Poster url={pick.posterUrl} kind={pick.kind} large />
            <strong>{pick.title}</strong>
          </button>
        </Modal>
      )}
    </section>
  );
}
