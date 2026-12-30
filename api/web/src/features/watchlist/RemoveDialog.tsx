import { useCallback, useEffect, useId, useRef, useState } from 'react';
import { useI18n } from '../../i18n';
import { ApiError, removalApi } from '../../lib/api';
import { formatBytes } from '../../lib/format';
import { useMe } from '../../lib/session';
import type { Media, RemovalPreview, RemovalSeason } from '../../lib/types';
import { useErrorText } from '../../components/Feedback';
import { Loading, Modal } from '../../components/ui';

/** A season that can be deleted alone. */
type ChoosableSeason = RemovalSeason & { season: number; token: string };

const choosable = (entry: RemovalSeason): entry is ChoosableSeason => entry.season !== null && Boolean(entry.token);

type PreviewState = { kind: 'loading' } | { kind: 'ready'; preview: RemovalPreview } | { kind: 'error'; error: unknown };

/**
 * Removes a title. An admin, for a title in Radarr/Sonarr, chooses between
 * deleting the video files and removing it from our list (or both). Everyone
 * else only confirms the removal from the list.
 */
export function RemoveDialog({
  media,
  onClose,
  onRemoved,
  onKept,
}: {
  media: Media;
  onClose: () => void;
  /** The title left our list. */
  onRemoved: () => void;
  /** The files (all, or those of `season`) are deleted, the title stays. */
  onKept: (updated: Media, season?: number) => void;
}) {
  const { t, tp, locale } = useI18n();
  const me = useMe();
  const errorText = useErrorText();
  // Read once: a background reload must not change the dialog while it is open.
  const [tool] = useState(() => (me.user.isAdmin ? media.library?.tool : undefined));
  const [opener] = useState(() => document.activeElement);
  const [state, setState] = useState<PreviewState>({ kind: 'loading' });
  const [deleteFiles, setDeleteFiles] = useState(false);
  const [fromList, setFromList] = useState(true);
  // The season to delete alone; undefined is the whole show.
  const [picked, setPicked] = useState<number>();
  const [sending, setSending] = useState(false);
  const [failure, setFailure] = useState<unknown>();
  // Set at once, unlike the state: a double tap must not send twice.
  const busy = useRef(false);
  const request = useRef(0);
  const question = useRef<HTMLParagraphElement>(null);

  const load = useCallback(async () => {
    const current = ++request.current;
    setState({ kind: 'loading' });
    setPicked(undefined);
    try {
      const preview = await removalApi.preview(media.id);
      if (current === request.current) setState({ kind: 'ready', preview });
    } catch (error) {
      if (current === request.current) setState({ kind: 'error', error });
    }
  }, [media.id]);

  useEffect(() => {
    if (tool) void load();
    // Without switches, start on the question and not on the red button.
    else question.current?.focus();
    return () => (opener as HTMLElement | null)?.focus();
  }, [tool, load, opener]);

  const preview = state.kind === 'ready' ? state.preview : undefined;
  const toolName = (preview?.tool ?? tool) === 'sonarr' ? 'Sonarr' : 'Radarr';
  /** What will be deleted; undefined while the switch is off. */
  const files = deleteFiles ? preview : undefined;
  /** The one season to delete; then the title stays in the list. */
  const season = files?.seasons.filter(choosable).find((entry) => entry.season === picked);

  // "upstream" is worded for TMDB: here it is Radarr/Sonarr.
  const message = (error: unknown) =>
    error instanceof ApiError && error.code === 'upstream' ? t('library.toolUnreachable', { tool: toolName }) : errorText(error);

  const label = () => {
    if (sending) return t('remove.sending');
    if (season) {
      const count = tp('remove.files', season.files);
      return season.season === 0
        ? t('remove.deleteSpecials', { files: count })
        : t('remove.deleteSeason', { season: season.season, files: count });
    }
    if (!files) return fromList ? t('remove.fromList') : t('remove.nothing');
    if (files.files === 0) return t(fromList ? 'remove.toolAndList' : 'remove.fromTool', { tool: toolName });
    return tp(fromList ? 'remove.deleteAndRemove' : 'remove.delete', files.files);
  };

  const send = async () => {
    if (busy.current || (!files && !fromList)) return;
    busy.current = true;
    setSending(true);
    setFailure(undefined);
    try {
      if (files) {
        const result = season
          ? await removalApi.deleteSeason(media.id, season.token, season.season)
          : await removalApi.deleteFiles(media.id, files.token, fromList);
        if (!result.removedFromList && result.media) onKept(result.media, season?.season);
        else onRemoved();
      } else {
        await removalApi.removeFromList(media.id);
        onRemoved();
      }
    } catch (error) {
      busy.current = false;
      setSending(false);
      const code = error instanceof ApiError ? error.code : '';
      // What the dialog shows is out of date: read it again, files off.
      if (code === 'files_changed' || code === 'not_in_library') {
        setDeleteFiles(false);
        void load();
      }
      // The new preview already says that it is not in the tool.
      if (code !== 'not_in_library') setFailure(error);
    }
  };

  return (
    <Modal
      title={t('remove.title', { title: media.title })}
      onClose={onClose}
      closeLabel={t('common.cancel')}
      locked={sending}
      className="modal-remove"
    >
      <div className="remove-dialog" data-testid="remove-dialog">
        {!tool && (
          <p ref={question} tabIndex={-1}>
            {t('lib.deleteConfirm', { title: media.title })}
          </p>
        )}
        {tool && (
          <>
            <div>
              {state.kind === 'loading' && (
                <div role="status">
                  <Loading />
                </div>
              )}
              {state.kind === 'error' && (
                <div className="remove-failed" role="alert">
                  <span className="warning">{message(state.error)}</span>
                  <button type="button" className="button" onClick={() => void load()} disabled={sending}>
                    {t('details.retry')}
                  </button>
                </div>
              )}
              {preview && (
                <>
                  <Switch
                    label={preview.files === 0 ? t('remove.fromTool', { tool: toolName }) : t('remove.deleteFiles')}
                    hint={
                      season
                        ? t('remove.seasonHint', { tool: toolName })
                        : preview.files === 0
                          ? t('remove.noFile')
                          : t('remove.filesDetail', {
                              files: tp('remove.files', preview.files),
                              size: formatBytes(preview.size, locale),
                              tool: toolName,
                            })
                    }
                    checked={deleteFiles}
                    onChange={(checked) => {
                      setDeleteFiles(checked);
                      setPicked(undefined);
                    }}
                    disabled={sending}
                    testId="remove-files"
                  />
                  {deleteFiles && (
                    <Deleted
                      preview={preview}
                      season={season}
                      onPick={(next) => {
                        setPicked(next);
                        // The error was about the previous choice.
                        setFailure(undefined);
                      }}
                      disabled={sending}
                    />
                  )}
                </>
              )}
            </div>
            {!season && (
              <div>
                <Switch
                  label={t('remove.fromList')}
                  hint={t('remove.listHint')}
                  checked={fromList}
                  onChange={setFromList}
                  disabled={sending}
                  testId="remove-list"
                />
              </div>
            )}
          </>
        )}
        <div className="remove-end">
          {files && files.files > 0 && (
            <p className="warning">{files.recycleBin ? t('remove.recycleBin', { tool: toolName }) : t('remove.noUndo')}</p>
          )}
          {failure !== undefined && (
            <p className="warning" role="alert">
              {message(failure)}
            </p>
          )}
          <button
            type="button"
            className="button button-block remove-confirm"
            onClick={() => void send()}
            disabled={sending || (!files && !fromList)}
            data-testid="remove-confirm"
          >
            {label()}
          </button>
        </div>
      </div>
    </Modal>
  );
}

/** A real checkbox (an iOS switch on phones), named by its label and described by its hint. */
function Switch({
  label,
  hint,
  checked,
  onChange,
  disabled,
  testId,
}: {
  label: string;
  hint: string;
  checked: boolean;
  onChange: (checked: boolean) => void;
  disabled: boolean;
  testId: string;
}) {
  const id = useId();
  return (
    <label className="toggle">
      <input
        type="checkbox"
        checked={checked}
        onChange={(event) => onChange(event.target.checked)}
        disabled={disabled}
        aria-labelledby={`${id}-label`}
        aria-describedby={`${id}-hint`}
        data-testid={testId}
      />
      <span className="remove-text">
        <span id={`${id}-label`}>{label}</span>
        <span id={`${id}-hint`} className="muted small">
          {hint}
        </span>
      </span>
    </label>
  );
}

/**
 * What goes away with the files: their names (movie) or their count by season
 * (show). With several seasons, the lines become the choice of what to delete.
 */
function Deleted({
  preview,
  season,
  onPick,
  disabled,
}: {
  preview: RemovalPreview;
  /** The chosen season; undefined is the whole show. */
  season: ChoosableSeason | undefined;
  onPick: (season: number | undefined) => void;
  disabled: boolean;
}) {
  const { t, tp, locale } = useI18n();
  const group = useId();
  const seasonName = (number: number | null) => {
    if (number === null) return t('remove.unknownSeason');
    return number === 0 ? t('show.specials') : t('downloads.seasonNumber', { season: number });
  };
  const seasonLine = (entry: RemovalSeason) =>
    t('remove.seasonLine', { season: seasonName(entry.season), files: tp('remove.files', entry.files) });
  const detail = (entry: { files: number; size: number }) =>
    t('remove.seasonDetail', { files: tp('remove.files', entry.files), size: formatBytes(entry.size, locale) });
  const choice = preview.seasons.length >= 2 && preview.seasons.some(choosable);
  const lines = preview.seasons.length ? preview.seasons.map(seasonLine) : preview.names;
  const downloads = season ? (season.downloads ?? 0) : preview.downloads;
  const radio = (label: string, entry: { files: number; size: number }, value: number | undefined) => (
    <label key={value ?? 'all'} className="remove-choice">
      <span className="remove-text">
        <span>{label}</span>
        <span className="muted small">{detail(entry)}</span>
      </span>
      <input
        type="radio"
        name={group}
        checked={season?.season === value}
        onChange={() => onPick(value)}
        data-testid={`remove-season-${value ?? 'all'}`}
      />
    </label>
  );
  return (
    <>
      {choice ? (
        <fieldset className="remove-choices" disabled={disabled}>
          <legend className="visually-hidden">{t('remove.seasonChoice')}</legend>
          {radio(t('remove.wholeShow'), preview, undefined)}
          {preview.seasons.map((entry) =>
            choosable(entry) ? (
              radio(seasonName(entry.season), entry, entry.season)
            ) : (
              <p key={entry.season ?? 'unknown'} className="remove-choice small">
                {seasonLine(entry)}
              </p>
            ),
          )}
        </fieldset>
      ) : (
        lines.length > 0 && (
          <ul className="remove-names small">
            {lines.map((line, index) => (
              <li key={index}>{line}</li>
            ))}
          </ul>
        )
      )}
      {downloads > 0 && <p className="small remove-download">{t('remove.download')}</p>}
    </>
  );
}
