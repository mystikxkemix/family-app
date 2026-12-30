import { useState } from 'react';
import { useI18n } from '../../i18n';
import { choresApi } from '../../lib/api';
import { useLoader } from '../../lib/hooks';
import { useLongPress } from '../../lib/reorder';
import { useMe } from '../../lib/session';
import type { Chore } from '../../lib/types';
import { useFeedback } from '../../components/Feedback';
import { EmptyState, IconButton, Loading, Modal, PageHeader } from '../../components/ui';
import { Icon } from '../../components/Icon';
import { addDays, parseDay, toDayString } from '../meals/week';
import { ChoreEditor } from './ChoreEditor';

/** The household chores: what is due, then what comes next. */
export function ChoresPage() {
  const { t } = useI18n();
  const { run } = useFeedback();
  const chores = useLoader(choresApi.list);
  const [editing, setEditing] = useState<Chore | 'new'>();
  const [menu, setMenu] = useState<Chore>();
  /** Chores with a call in flight: their Done button is off (double tap). */
  const [busy, setBusy] = useState<ReadonlySet<string>>(new Set());

  const today = chores.data?.today ?? toDayString(new Date());
  const all = chores.data?.chores ?? [];
  // The API sorts by date: late ones come first, then today.
  const due = all.filter((chore) => chore.dueDate <= today);
  const upcoming = all.filter((chore) => chore.dueDate > today);

  /** Runs a turn action, then reloads, also after a refusal (stale screen). */
  const act = async (chore: Chore, action: () => Promise<unknown>) => {
    if (busy.has(chore.id)) return;
    setMenu(undefined);
    setBusy((current) => new Set(current).add(chore.id));
    await run(action);
    await chores.reload();
    setBusy((current) => new Set([...current].filter((id) => id !== chore.id)));
  };
  const done = (chore: Chore) => void act(chore, () => choresApi.done(chore.id, chore.version));
  const remove = (chore: Chore) => {
    if (!window.confirm(t('chores.deleteConfirm', { name: chore.name }))) return;
    void act(chore, () => choresApi.remove(chore.id));
  };

  const section = (title: string, list: Chore[], withButton: boolean) =>
    list.length > 0 && (
      <>
        <h2 className="section-title">{title}</h2>
        <ul className="cards">
          {list.map((chore) => (
            <ChoreRow
              key={chore.id}
              chore={chore}
              today={today}
              busy={busy.has(chore.id)}
              onDone={withButton ? () => done(chore) : undefined}
              onEdit={() => setEditing(chore)}
              onMenu={() => setMenu(chore)}
            />
          ))}
        </ul>
      </>
    );

  return (
    <section className="page narrow">
      <PageHeader title={t('chores.title')} actions={<IconButton icon="plus" label={t('chores.new')} kind="primary" onClick={() => setEditing('new')} />} />
      {chores.loading && <Loading />}
      {chores.data && all.length === 0 && <EmptyState icon="chores" title={t('chores.emptyTitle')} body={t('chores.emptyBody')} />}
      {section(t('chores.due'), due, true)}
      {section(t('chores.upcoming'), upcoming, false)}
      {menu && (
        <ChoreMenu
          chore={menu}
          onClose={() => setMenu(undefined)}
          onDone={() => done(menu)}
          onSkip={() => void act(menu, () => choresApi.skip(menu.id, menu.version))}
          onAssign={(userId) => void act(menu, () => choresApi.assign(menu.id, userId))}
          onEdit={() => {
            setEditing(menu);
            setMenu(undefined);
          }}
          onDelete={() => remove(menu)}
        />
      )}
      {editing && (
        <ChoreEditor chore={editing === 'new' ? undefined : editing} today={today} onClose={() => setEditing(undefined)} onSaved={chores.reload} />
      )}
    </section>
  );
}

/** "Today", "Tomorrow", "Yesterday", else a short date. */
function useDayLabel(today: string) {
  const { t, locale } = useI18n();
  const format = new Intl.DateTimeFormat(locale, { weekday: 'short', day: 'numeric', month: 'short' });
  return (day: string) => {
    if (day === today) return t('chores.today');
    if (day === toDayString(addDays(parseDay(today), 1))) return t('chores.tomorrow');
    if (day === toDayString(addDays(parseDay(today), -1))) return t('chores.yesterday');
    return format.format(parseDay(day));
  };
}

function ChoreRow({
  chore,
  today,
  busy,
  onDone,
  onEdit,
  onMenu,
}: {
  chore: Chore;
  today: string;
  busy: boolean;
  /** Set for a due chore: it gets its own Done button. */
  onDone?: () => void;
  onEdit: () => void;
  onMenu: () => void;
}) {
  const { t } = useI18n();
  const me = useMe();
  const dayLabel = useDayLabel(today);
  const press = useLongPress(onMenu);
  const assignee = me.members.find((member) => member.id === chore.assigneeId);
  const turn = assignee ? t('chores.turn', { name: assignee.displayName }) : t('chores.nobody');

  return (
    <li
      className="card row-card chore-row"
      {...press.pressProps}
      onContextMenu={(event) => {
        event.preventDefault();
        // A touch long press already opened the menu.
        onMenu();
      }}
    >
      <button type="button" className="row-main" onClick={() => !press.consumeClick() && onEdit()}>
        <span className="emoji" aria-hidden="true">
          {chore.emoji || '🧹'}
        </span>
        <span className="row-text">
          <strong>{chore.name}</strong>
          <span className={`small ${chore.dueDate < today ? 'chore-late' : 'muted'}`}>
            {turn} · {dayLabel(chore.dueDate)}
          </span>
        </span>
      </button>
      {onDone && (
        <button type="button" className="button chore-done" disabled={busy} onClick={onDone} aria-label={t('chores.doneNamed', { name: chore.name })}>
          <Icon name="check" size={18} />
          {t('chores.done')}
        </button>
      )}
      <button type="button" className="icon-button" onClick={onMenu} aria-label={t('chores.actions', { name: chore.name })}>
        <Icon name="more" size={20} />
      </button>
    </li>
  );
}

/** The actions of one chore. */
function ChoreMenu({
  chore,
  onClose,
  onDone,
  onSkip,
  onAssign,
  onEdit,
  onDelete,
}: {
  chore: Chore;
  onClose: () => void;
  onDone: () => void;
  onSkip: () => void;
  onAssign: (userId: string) => void;
  onEdit: () => void;
  onDelete: () => void;
}) {
  const { t } = useI18n();
  const me = useMe();
  const others = chore.rotation
    .filter((id) => id !== chore.assigneeId)
    .flatMap((id) => me.members.filter((member) => member.id === id));

  return (
    <Modal title={chore.name} onClose={onClose}>
      <div className="chore-menu">
        <button type="button" className="button button-block" onClick={onDone}>
          {t('chores.done')}
        </button>
        {chore.rotation.length > 1 && (
          <button type="button" className="button button-block" onClick={onSkip}>
            {t('chores.skip')}
          </button>
        )}
        {others.map((member) => (
          <button key={member.id} type="button" className="button button-block" onClick={() => onAssign(member.id)}>
            {t('chores.giveTo', { name: member.displayName })}
          </button>
        ))}
        <button type="button" className="button button-block" onClick={onEdit}>
          {t('common.edit')}
        </button>
        <button type="button" className="button button-block button-danger" onClick={onDelete}>
          {t('common.delete')}
        </button>
      </div>
    </Modal>
  );
}
