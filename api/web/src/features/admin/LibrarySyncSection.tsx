import { useCallback, useEffect, useState } from 'react';
import { useI18n } from '../../i18n';
import { ApiError, api, jellyfinApi } from '../../lib/api';
import { formatRelative } from '../../lib/format';
import type { JellyfinMember, JellyfinState, JellyfinUser, LibraryAdminState, LibraryTool, LibraryToolState, ToolSyncResult } from '../../lib/types';
import { Field, Loading } from '../../components/ui';
import type { AdminSettingsState, JellyfinDraft } from './SettingsSections';

/** The message of a failed call (Jellyfin and *arr errors are clearer than a generic text). */
function messageOf(failure: unknown): string {
  return failure instanceof Error ? failure.message : String(failure);
}

const toolNames: Record<LibraryTool, string> = { radarr: 'Radarr', sonarr: 'Sonarr' };

/** How often the page reads the state again while a sync runs. */
const runningPollMs = 3000;

/**
 * Library sync: the Jellyfin address and key (saved with the other settings),
 * the Jellyfin account of the household, and the last sync of each tool
 * (Jellyfin, Radarr, Sonarr). The server syncs by itself; "Sync now" runs one.
 */
export function LibrarySyncSection({ settings }: { settings: AdminSettingsState }) {
  const { t, locale } = useI18n();
  const { draft, setDraft, save, test, busy } = settings;
  const [state, setState] = useState<LibraryAdminState>();
  const [users, setUsers] = useState<JellyfinUser[]>();
  const [members, setMembers] = useState<JellyfinMember[]>();
  const [error, setError] = useState<string>();
  const [info, setInfo] = useState<string>();
  const [syncing, setSyncing] = useState(false);

  const load = useCallback(async () => {
    setError(undefined);
    try {
      const next = await api.get<LibraryAdminState>('admin/library');
      setState(next);
      setUsers(next.jellyfin.configured ? await api.get<JellyfinUser[]>('admin/jellyfin/users') : undefined);
      setMembers(next.jellyfin.configured ? await jellyfinApi.members() : undefined);
    } catch (failure) {
      setError(messageOf(failure));
    }
  }, []);

  // Load at start, and again when the saved Jellyfin address or key changes.
  const savedKey = draft ? `${draft.jellyfin.url}|${draft.jellyfin.apiKeySet}` : '';
  useEffect(() => {
    void load();
  }, [load, savedKey]);

  // A sync started elsewhere (timer, settings change): read again until it ends.
  const running = state?.running ?? false;
  useEffect(() => {
    if (!running || syncing) return;
    const timer = window.setTimeout(() => {
      void api
        .get<LibraryAdminState>('admin/library')
        .then(setState)
        .catch(() => undefined);
    }, runningPollMs);
    return () => window.clearTimeout(timer);
  }, [running, syncing, state]);

  const update = (patch: Partial<JellyfinDraft>) =>
    setDraft((current) => (current ? { ...current, jellyfin: { ...current.jellyfin, ...patch } } : current));

  const chooseUser = async (jellyfinUserId: string) => {
    setError(undefined);
    try {
      const jellyfin = await api.put<JellyfinState>('admin/jellyfin/household', { jellyfinUserId });
      setState((current) => (current ? { ...current, jellyfin } : current));
    } catch (failure) {
      setError(messageOf(failure));
    }
  };

  const saveMembers = async (links: Record<string, string>) => {
    setError(undefined);
    try {
      setMembers(await jellyfinApi.setMembers(links));
    } catch (failure) {
      setError(messageOf(failure));
    }
  };

  const syncNow = async () => {
    setSyncing(true);
    setError(undefined);
    setInfo(undefined);
    try {
      setState(await api.post<LibraryAdminState>('admin/library/sync'));
    } catch (failure) {
      if (failure instanceof ApiError && failure.code === 'sync_running') {
        // Not an error: the running sync gives the same result.
        setInfo(t('admin.librarySyncRunning'));
        setState((current) => (current ? { ...current, running: true } : current));
      } else {
        setError(messageOf(failure));
      }
    } finally {
      setSyncing(false);
    }
  };

  const last = state?.lastSync;
  const jellyfin = state?.jellyfin;
  const jellyfinLast = last?.jellyfin ?? jellyfin?.lastSync;
  const when = (at: string) => formatRelative(new Date(at), locale);
  const anyMemberLinked = (members ?? []).some((member) => member.jellyfinUserId !== '');
  const history = jellyfinLast?.history;

  return (
    <>
      <h2 className="section-title">{t('admin.librarySync')}</h2>
      <div className="card form-card" data-testid="library-sync">
        <p className="muted small">{t('admin.librarySyncHelp')}</p>
        {!draft && <Loading />}
        {draft && (
          <fieldset className="tool">
            <legend>Jellyfin</legend>
            <p className="muted small">{t('admin.jellyfinHelp')}</p>
            <Field label={t('admin.url')}>
              <input
                value={draft.jellyfin.url}
                onChange={(e) => update({ url: e.target.value })}
                placeholder="http://host.docker.internal:8096"
                inputMode="url"
                autoCapitalize="none"
              />
            </Field>
            <Field label={t('admin.jellyfinPublicUrl')} hint={t('admin.jellyfinPublicUrlHint')}>
              <input
                value={draft.jellyfin.publicUrl}
                onChange={(e) => update({ publicUrl: e.target.value })}
                placeholder="https://jellyfin.example.com"
                inputMode="url"
                autoCapitalize="none"
              />
            </Field>
            <Field label={t('admin.apiKey')} hint={draft.jellyfin.apiKeySet ? t('admin.apiKeySaved') : undefined}>
              <input
                type="password"
                value={draft.jellyfin.apiKey}
                onChange={(e) => update({ apiKey: e.target.value })}
                placeholder={draft.jellyfin.apiKeySet ? '••••••••' : ''}
                autoComplete="off"
              />
            </Field>
            <div className="actions-row">
              <button type="button" className="button" onClick={() => void test('jellyfin')} disabled={!draft.jellyfin.apiKeySet || !draft.jellyfin.url}>
                {t('admin.test')} Jellyfin
              </button>
              <button type="button" className="button button-primary" onClick={() => void save()} disabled={busy}>
                {t('common.save')}
              </button>
            </div>
            {jellyfin && !jellyfin.configured && <p className="muted small">{t('admin.jellyfinSaveFirst')}</p>}
            {jellyfin?.configured && (
              <Field label={t('admin.jellyfinUser')}>
                <select value={jellyfin.jellyfinUserId} onChange={(e) => void chooseUser(e.target.value)} disabled={!users} data-testid="jellyfin-user">
                  <option value="">{t('admin.jellyfinNoUser')}</option>
                  {users?.map((user) => (
                    <option key={user.id} value={user.id}>
                      {user.name}
                    </option>
                  ))}
                </select>
              </Field>
            )}
            {jellyfin?.configured && members && users && (
              <MemberLinks members={members} users={users} onSave={(links) => void saveMembers(links)} />
            )}
          </fieldset>
        )}

        {!state && !error && <Loading />}
        {state && (
          <>
            {history && (
              <p className="muted small" data-testid="library-sync-history">
                {t('admin.jellyfinHistoryCounts', {
                  members: history.members,
                  viewings: history.viewings,
                  library: history.library,
                  watched: history.markedWatched,
                })}
              </p>
            )}
            <ul className="sync-list" data-testid="library-sync-tools">
              <li data-testid="library-sync-jellyfin">
                <strong>Jellyfin</strong>
                {!jellyfin?.configured ? (
                  <span className="muted small">{t('admin.libraryNotSetUp')}</span>
                ) : !jellyfin.jellyfinUserId && !anyMemberLinked ? (
                  <span className="muted small">{t('admin.libraryNoJellyfinUser')}</span>
                ) : !jellyfinLast ? (
                  <span className="muted small">{t('admin.libraryNoSyncYet')}</span>
                ) : jellyfinLast.ok ? (
                  <span className="small">
                    <span className="library-ok">{t('admin.libraryOk')}</span> ·{' '}
                    {t('admin.libraryJellyfinCounts', {
                      when: when(jellyfinLast.at),
                      matched: jellyfinLast.matched,
                      watched: jellyfinLast.markedWatched,
                      imported: jellyfinLast.imported,
                    })}
                  </span>
                ) : (
                  <span className="small library-warn">{t('admin.libraryError', { when: when(jellyfinLast.at), message: jellyfinLast.message ?? '' })}</span>
                )}
              </li>
              {state.tools.map((tool) => (
                <ToolRow key={tool.tool} tool={tool} result={last?.[tool.tool]} when={when} />
              ))}
            </ul>
            <p className="muted small" data-testid="library-last-sync">
              {!last
                ? t('admin.libraryNever')
                : last.ok
                  ? t('admin.libraryLastSync', {
                      when: when(last.at),
                      titles: last.titles,
                      downloading: last.downloading,
                      imported: last.imported,
                    })
                  : t('admin.libraryError', { when: when(last.at), message: last.message ?? '' })}
            </p>
            <button type="button" className="button" onClick={() => void syncNow()} disabled={syncing || state.running} data-testid="library-sync-now">
              {syncing || state.running ? t('admin.jellyfinSyncing') : t('admin.jellyfinSync')}
            </button>
          </>
        )}
        {info && <p className="muted small">{info}</p>}
        {error && <p className="warning">{error}</p>}
      </div>
    </>
  );
}

/** One Jellyfin account per person; Save sends only the changed rows. */
function MemberLinks({
  members,
  users,
  onSave,
}: {
  members: JellyfinMember[];
  users: JellyfinUser[];
  onSave: (links: Record<string, string>) => void;
}) {
  const { t } = useI18n();
  const [choices, setChoices] = useState<Record<string, string>>({});
  // A new list from the server (after a save) drops the local choices.
  useEffect(() => setChoices({}), [members]);

  const changed: Record<string, string> = {};
  for (const member of members) {
    const choice = choices[member.userId];
    if (choice !== undefined && choice !== member.jellyfinUserId) changed[member.userId] = choice;
  }

  return (
    <div className="member-links" data-testid="jellyfin-members">
      <strong className="small">{t('admin.jellyfinMembers')}</strong>
      <p className="muted small">{t('admin.jellyfinMembersHint')}</p>
      {members.map((member) => (
        <Field key={member.userId} label={member.displayName}>
          <select
            value={choices[member.userId] ?? member.jellyfinUserId}
            onChange={(e) => setChoices((current) => ({ ...current, [member.userId]: e.target.value }))}
          >
            <option value="">{t('admin.jellyfinNotLinked')}</option>
            {users.map((user) => (
              <option key={user.id} value={user.id}>
                {user.name}
              </option>
            ))}
          </select>
        </Field>
      ))}
      <div className="actions-row">
        <button type="button" className="button" onClick={() => onSave(changed)} disabled={Object.keys(changed).length === 0}>
          {t('common.save')}
        </button>
      </div>
    </div>
  );
}

/** One Radarr/Sonarr line: not set up, its last error, or its counts. */
function ToolRow({ tool, result, when }: { tool: LibraryToolState; result?: ToolSyncResult; when: (at: string) => string }) {
  const { t } = useI18n();
  const name = toolNames[tool.tool] ?? tool.tool;
  let content;
  if (!tool.configured) {
    content = <span className="muted small">{t('admin.libraryNotSetUp')}</span>;
  } else if (tool.error) {
    // The cached state keeps the last error of the tool (sync or queue read).
    const at = tool.errorAt ?? tool.queueAt ?? tool.titlesAt;
    content = (
      <span className="small library-warn">{at ? t('admin.libraryError', { when: when(at), message: tool.error }) : tool.error}</span>
    );
  } else if (result && !result.ok) {
    content = <span className="small library-warn">{result.message ?? t('err.generic')}</span>;
  } else if (!tool.titlesAt) {
    content = <span className="muted small">{t('admin.libraryNoSyncYet')}</span>;
  } else {
    content = (
      <span className="small">
        <span className="library-ok">{t('admin.libraryOk')}</span> ·{' '}
        {t('admin.libraryToolCounts', { titles: tool.titles, downloads: tool.downloads, when: when(tool.queueAt ?? tool.titlesAt) })}
      </span>
    );
  }
  return (
    <li data-testid={`library-sync-${tool.tool}`}>
      <strong>{name}</strong>
      {content}
    </li>
  );
}
