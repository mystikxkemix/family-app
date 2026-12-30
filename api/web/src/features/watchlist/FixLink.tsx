// A wrong title in Jellyfin. Radarr (movies) and Sonarr (shows) are the
// reference: the notice of the title page, the fix dialog and the list of the
// links to fix. Only the information in Jellyfin changes, never a file.
import { useEffect, useRef, useState } from 'react';
import { useI18n } from '../../i18n';
import { ApiError, linksApi } from '../../lib/api';
import { useLoader } from '../../lib/hooks';
import type { ExternalIds, LinkTitle, MediaKind, MediaSearchResult, TitleLink } from '../../lib/types';
import { useErrorText } from '../../components/Feedback';
import { Modal } from '../../components/ui';
import { Icon } from '../../components/Icon';
import { MediaSearch } from './MediaSearch';
import { Poster } from './Poster';

/** True when the answer is a Jellyfin item that can be fixed (not an empty or odd answer). */
export function canFix(link: TitleLink | undefined): link is TitleLink {
  return Boolean(link?.jellyfinItemId && link.status !== 'notInJellyfin');
}

function toolName(link: TitleLink): string {
  if (link.tool) return link.tool === 'sonarr' ? 'Sonarr' : 'Radarr';
  return link.kind === 'show' ? 'Sonarr' : 'Radarr';
}

/** "Copper Moon (2019)". */
function titleAndYear(title: LinkTitle): string {
  return title.year ? `${title.title} (${title.year})` : title.title;
}

/** Compares the first id both titles have. Undefined when they share none. */
function sameTitle(a: LinkTitle, b: LinkTitle): boolean | undefined {
  for (const key of ['tmdb', 'tvdb', 'imdb'] as const) {
    const first = a.externalIds?.[key];
    const second = b.externalIds?.[key];
    if (first && second) return first === second;
  }
  return undefined;
}

/** Notice at the top of a title page, only when Jellyfin is wrong. */
export function LinkNotice({ link, onFix }: { link: TitleLink; onFix: () => void }) {
  const { t } = useI18n();
  let text: string;
  if (link.status === 'unrecognized') text = t(`link.unrecognized.${link.kind}`);
  else if (link.status === 'different' && link.jellyfin) {
    text = t(`link.different.${link.kind}`, { title: titleAndYear(link.jellyfin) });
  } else return null;
  return (
    <div className="warning link-notice" role="status" data-testid="link-notice">
      <span>{text}</span>
      <button type="button" className="button button-primary" onClick={onFix}>
        {t('link.fix')}
      </button>
    </div>
  );
}

type Verdict = 'reference' | 'same' | 'differs' | 'notRecognised';

const badgeClass: Record<Verdict, string> = {
  reference: 'badge accent',
  same: 'badge success',
  differs: 'badge warning',
  notRecognised: 'badge warning',
};

function Row({
  label,
  title,
  kind,
  empty,
  verdict,
}: {
  label: string;
  title?: LinkTitle;
  kind: MediaKind;
  /** Shown when the source does not have the title. */
  empty: string;
  verdict?: Verdict;
}) {
  const { t } = useI18n();
  return (
    <li>
      {title && <Poster url={title.posterUrl} kind={kind} />}
      <span className="row-text">
        <span className="muted small">{label}</span>
        {title ? <strong>{title.title}</strong> : <span>{empty}</span>}
        {title?.year ? <span className="muted small">{title.year}</span> : null}
      </span>
      {verdict && <span className={badgeClass[verdict]}>{t(`link.${verdict}`)}</span>}
    </li>
  );
}

/** The file, then what each source says. */
function LinkRows({ link }: { link: TitleLink }) {
  const { t } = useI18n();
  const tool = toolName(link);
  const { reference, jellyfin, app, kind } = link;
  let jellyfinVerdict: Verdict | undefined;
  if (link.status === 'unrecognized') jellyfinVerdict = 'notRecognised';
  else if (link.status === 'same') jellyfinVerdict = 'same';
  else if (link.status === 'different') jellyfinVerdict = 'differs';
  const appSame = app && reference ? sameTitle(app, reference) : undefined;
  return (
    <ul className="link-rows" data-testid="link-rows">
      <li>
        <span className="row-text">
          <span className="muted small">{t('link.file')}</span>
          <span className="torrent-name">{link.fileName || t('link.unknownFile')}</span>
        </span>
      </li>
      <Row
        label={t('link.says', { source: tool })}
        title={reference}
        kind={kind}
        empty={t(`link.noReference.${kind}`, { tool })}
        verdict={reference ? 'reference' : undefined}
      />
      <Row
        label={t('link.says', { source: 'Jellyfin' })}
        title={jellyfin}
        kind={kind}
        empty={t('link.notRecognised')}
        verdict={jellyfinVerdict}
      />
      <Row
        label={t('link.app')}
        title={app}
        kind={kind}
        empty={t('link.notOnList')}
        verdict={appSame === undefined ? undefined : appSame ? 'same' : 'differs'}
      />
    </ul>
  );
}

/** The fix screen: the four sources, then one button (reference) or a title search. */
export function FixLinkDialog({
  link: initial,
  onChanged,
  onClose,
}: {
  link: TitleLink;
  /** Called after each attempt that may have changed something, with the new link when it worked. */
  onChanged: (updated?: TitleLink) => void;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const errorText = useErrorText();
  const [link, setLink] = useState(initial);
  const [step, setStep] = useState<'overview' | 'search' | 'working' | 'done'>('overview');
  const [error, setError] = useState<unknown>();
  const abort = useRef<AbortController>(undefined);
  // Closing the dialog stops the asking.
  useEffect(() => () => abort.current?.abort(), []);

  const { kind, reference } = link;
  const tool = toolName(link);
  const appWrong = Boolean(reference && link.app && sameTitle(link.app, reference) === false);
  const canGive = Boolean(reference) && (link.status !== 'same' || appWrong);

  const fix = async (externalIds?: ExternalIds) => {
    if (!link.jellyfinItemId) return;
    const controller = new AbortController();
    abort.current = controller;
    setError(undefined);
    setStep('working');
    let updated: TitleLink | undefined;
    try {
      updated = await linksApi.fix(link.jellyfinItemId, externalIds, controller.signal);
      setLink(updated);
      setStep('done');
    } catch (failure) {
      if (controller.signal.aborted) return;
      // The server's 502 text is in English: show our own explanation.
      setError(failure instanceof ApiError && failure.status === 502 ? t('err.jellyfin_refused') : failure);
      setStep('overview');
    }
    onChanged(updated);
  };

  const pick = (result: MediaSearchResult) => {
    const { tmdb, tvdb } = result.externalIds;
    if (tmdb || tvdb) void fix({ tmdb, tvdb });
  };

  const title =
    step === 'search' ? t(`link.which.${kind}`) : step === 'done' ? t(link.status === 'same' ? 'link.fixed' : 'link.changed') : t('link.fix');

  return (
    <Modal title={title} onClose={onClose}>
      {step === 'search' && (
        <>
          <p className="muted small">{t('link.pickHint')}</p>
          <MediaSearch
            kind={kind}
            initialQuery={reference?.title ?? link.app?.title ?? link.jellyfin?.title ?? ''}
            autoSearch
            onPick={pick}
          />
          <div className="link-actions">
            <button type="button" className="button" onClick={() => setStep('overview')}>
              <Icon name="back" size={18} /> {t('common.back')}
            </button>
          </div>
        </>
      )}
      {step !== 'search' && <LinkRows link={link} />}
      {step === 'working' && (
        <p className="muted center" role="status">
          {t('link.working')}
        </p>
      )}
      {step === 'done' && link.status === 'different' && reference && (
        <p className="warning" role="status">
          {t('link.toolStillSays', { tool, title: titleAndYear(reference) })}
        </p>
      )}
      {step === 'overview' && (
        <div className="link-actions">
          {error !== undefined && (
            <p className="warning" role="alert">
              {errorText(error)}
            </p>
          )}
          {canGive && (
            <button type="button" className="button button-primary" onClick={() => void fix()}>
              {t(`link.give.${kind}`)}
            </button>
          )}
          <button type="button" className="button" onClick={() => setStep('search')}>
            {reference ? t('link.toolWrong', { tool }) : t(`link.choose.${kind}`)}
          </button>
        </div>
      )}
      <p className="muted small center">{t('link.safe')}</p>
    </Modal>
  );
}

/** Entry of the Movies and TV page: hidden when nothing is wrong (or on an error). */
export function LinkProblems({ onChanged }: { onChanged: () => void }) {
  const { t } = useI18n();
  const problems = useLoader(linksApi.problems);
  const [open, setOpen] = useState(false);
  const [fixing, setFixing] = useState<TitleLink>();
  const list = Array.isArray(problems.data) ? problems.data : [];

  return (
    <>
      {list.length > 0 && (
        <button type="button" className="card link-entry" onClick={() => setOpen(true)} data-testid="link-problems">
          <Icon name="link" size={18} />
          <span>{t('link.problems')}</span>
          <span className="badge warning">{list.length}</span>
          <Icon name="chevron" size={18} />
        </button>
      )}
      {open && !fixing && (
        <Modal title={t('link.problems')} onClose={() => setOpen(false)}>
          {list.length === 0 && <p className="muted center">{t('link.allRight')}</p>}
          {list.length > 0 && (
            <ul className="results">
              {list.map((link) => (
                <li key={link.jellyfinItemId}>
                  <button type="button" onClick={() => setFixing(link)}>
                    <Poster url={link.reference?.posterUrl ?? link.jellyfin?.posterUrl} kind={link.kind} />
                    <span className="row-text">
                      <span className="torrent-name">{link.fileName || t('link.unknownFile')}</span>
                      {link.reference && (
                        <span className="small">{t('link.toolTitle', { tool: toolName(link), title: titleAndYear(link.reference) })}</span>
                      )}
                      <span className="muted small">
                        {link.status === 'unrecognized' || !link.jellyfin
                          ? t(`link.unrecognized.${link.kind}`)
                          : t('link.jellyfinTitle', { title: titleAndYear(link.jellyfin) })}
                      </span>
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          )}
        </Modal>
      )}
      {fixing && (
        <FixLinkDialog
          link={fixing}
          onChanged={() => {
            void problems.reload();
            onChanged();
          }}
          onClose={() => setFixing(undefined)}
        />
      )}
    </>
  );
}
