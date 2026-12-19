import { useEffect, useRef, useState, type FormEvent } from 'react';
import { useI18n } from '../../i18n';
import { api, listsApi } from '../../lib/api';
import { navigate, useLoader } from '../../lib/hooks';
import { applyOrder, useLongPress, useReorder } from '../../lib/reorder';
import type { ListItem, SharedList } from '../../lib/types';
import { useFeedback } from '../../components/Feedback';
import { Field, IconButton, Loading, Modal, PageHeader, SwipeRow } from '../../components/ui';
import { CheckCircle, Icon, PlusCircle } from '../../components/Icon';
import { listEmoji } from './ListsPage';

interface ItemActions {
  onToggle: (item: ListItem) => void;
  onEdit: (item: ListItem) => void;
  onRemove: (item: ListItem) => void;
  onMove: (item: ListItem) => void;
}

/** The items of one list: add quickly, tap to check, edit, delete. */
export function ListDetailPage({ listId }: { listId: string }) {
  const { t } = useI18n();
  const { run } = useFeedback();
  const lists = useLoader(() => api.get<SharedList[]>('lists'));
  const list = lists.data?.find((item) => item.id === listId);
  const items = useLoader(() => api.get<ListItem[]>(`lists/${listId}/items`), [listId]);
  const [newText, setNewText] = useState('');
  const [editing, setEditing] = useState<ListItem>();
  const [moving, setMoving] = useState<ListItem>();
  const addField = useRef<HTMLInputElement>(null);

  const all = items.data ?? [];
  const open = all.filter((item) => !item.checked);
  const checked = all
    .filter((item) => item.checked)
    .sort((a, b) => (b.checkedAt ?? '').localeCompare(a.checkedAt ?? ''));

  /** Adds the item and keeps the focus in the field for the next one. */
  const add = (event: FormEvent) => {
    event.preventDefault();
    const text = newText.trim();
    if (!text) return;
    setNewText('');
    addField.current?.focus();
    void run(async () => {
      const item = await api.post<ListItem>(`lists/${listId}/items`, { text });
      items.setData((current) => [...(current ?? []), item]);
    });
  };

  /** Checks or unchecks at once, then saves. A failure reloads the truth. */
  const toggle = (item: ListItem) => {
    const nextChecked = !item.checked;
    items.setData((current) =>
      current?.map((other) =>
        other.id === item.id ? { ...other, checked: nextChecked, checkedAt: nextChecked ? new Date().toISOString() : undefined } : other,
      ),
    );
    void run(async () => {
      const updated = await api.patch<ListItem>(`lists/${listId}/items/${item.id}`, { checked: nextChecked });
      items.setData((current) => current?.map((other) => (other.id === updated.id ? updated : other)));
    }).then((ok) => {
      if (!ok) void items.reload();
    });
  };

  const remove = (item: ListItem) => {
    items.setData((current) => current?.filter((other) => other.id !== item.id));
    void run(() => api.delete(`lists/${listId}/items/${item.id}`));
  };

  /** Shows the new order of the open items at once, then saves it. */
  const reorder = (ids: string[]) => {
    items.setData((current) => current && applyOrder(current, ids));
    void run(() => listsApi.reorderItems(listId, ids)).then((ok) => {
      if (!ok) void items.reload();
    });
  };
  const dnd = useReorder(
    open.map((item) => item.id),
    reorder,
  );

  /** Moves the item to the end of another list: it leaves this page at once. */
  const move = (item: ListItem, target: SharedList) => {
    setMoving(undefined);
    items.setData((current) => current?.filter((other) => other.id !== item.id));
    void run(() => listsApi.moveItem(listId, item.id, target.id)).then((ok) => {
      void items.reload();
      if (ok) void lists.reload();
    });
  };

  const removeChecked = () => {
    items.setData((current) => current?.filter((item) => !item.checked));
    void run(() => api.post(`lists/${listId}/clear-checked`));
  };

  // The list was deleted (here or by someone else): back to all lists.
  useEffect(() => {
    if (lists.data && !list) navigate('/lists');
  }, [lists.data, list]);

  const actions: ItemActions = { onToggle: toggle, onEdit: setEditing, onRemove: remove, onMove: setMoving };
  const title = list ? `${listEmoji(list)} ${list.name}` : '';
  return (
    <section className="page">
      <PageHeader
        title={title}
        onBack={() => navigate('/lists')}
        backLabel={t('lists.title')}
        actions={
          checked.length > 0 && <IconButton icon="trash" label={t('items.removeChecked')} onClick={removeChecked} compact />
        }
      />
      <form className="add-row card" onSubmit={add}>
        <PlusCircle />
        <input
          ref={addField}
          value={newText}
          onChange={(e) => setNewText(e.target.value)}
          placeholder={t('items.add')}
          aria-label={t('items.add')}
          maxLength={200}
        />
      </form>
      {items.loading && <Loading />}
      <ItemGroup items={open} {...actions} dnd={dnd} />
      {checked.length > 0 && (
        <>
          <h2 className="section-title">{list?.kind === 'grocery' ? t('items.inCart') : t('items.done')}</h2>
          <ItemGroup items={checked} {...actions} />
        </>
      )}
      {moving && (
        <MoveItemModal item={moving} lists={(lists.data ?? []).filter((other) => other.id !== listId)} onPick={move} onClose={() => setMoving(undefined)} />
      )}
      {editing && <ItemEditor item={editing} onClose={() => setEditing(undefined)} onSaved={items.reload} />}
    </section>
  );
}

function ItemGroup({
  items,
  dnd,
  ...actions
}: ItemActions & {
  items: ListItem[];
  /** Drag and drop of the rows (open items only). */
  dnd?: ReturnType<typeof useReorder>;
}) {
  if (items.length === 0) return null;
  return (
    <ul className="cards">
      {items.map((item) => (
        <ItemRow key={item.id} item={item} dnd={dnd} {...actions} />
      ))}
    </ul>
  );
}

function ItemRow({ item, dnd, onToggle, onEdit, onRemove, onMove }: ItemActions & { item: ListItem; dnd?: ReturnType<typeof useReorder> }) {
  const { t } = useI18n();
  // A long press with a finger opens "Move to...", like the context menu on the iPhone.
  const press = useLongPress(() => onMove(item));
  return (
    <SwipeRow
      className={`item${item.checked ? ' checked' : ''}${dnd ? dnd.rowClass(item.id) : ''}`}
      rowProps={dnd?.rowProps(item.id)}
      leading={[
        { label: t('common.edit'), icon: 'edit', tone: 'warning', onClick: () => onEdit(item) },
        { label: t('items.move'), icon: 'move', tone: 'neutral', onClick: () => onMove(item) },
      ]}
      trailing={[{ label: t('common.delete'), icon: 'trash', tone: 'danger', onClick: () => onRemove(item) }]}
    >
      {dnd && (
        <button type="button" className="drag-handle" aria-label={t('items.reorder')} title={t('items.reorder')} {...dnd.handleProps(item.id)}>
          <Icon name="grip" size={18} />
        </button>
      )}
      <button
        type="button"
        className="row-main"
        onClick={() => {
          if (!press.consumeClick()) onToggle(item);
        }}
        aria-pressed={item.checked}
        {...press.pressProps}
      >
        <span className="check" aria-hidden="true">
          <CheckCircle checked={item.checked} />
        </span>
        <span className="row-text">
          <span className="item-text">{item.text}</span>
          {item.note && <span className="muted small">{item.note}</span>}
        </span>
      </button>
      <div className="row-actions">
        <button type="button" className="icon-button" aria-label={t('items.move')} title={t('items.move')} onClick={() => onMove(item)}>
          <Icon name="move" size={18} />
        </button>
        <button type="button" className="icon-button" aria-label={t('items.edit')} onClick={() => onEdit(item)}>
          <Icon name="edit" size={18} />
        </button>
        <button type="button" className="icon-button danger" aria-label={t('common.delete')} onClick={() => onRemove(item)}>
          <Icon name="trash" size={18} />
        </button>
      </div>
    </SwipeRow>
  );
}

/** Picks the list to move an item to: emoji and name of every other list. */
function MoveItemModal({
  item,
  lists,
  onPick,
  onClose,
}: {
  item: ListItem;
  lists: SharedList[];
  onPick: (item: ListItem, target: SharedList) => void;
  onClose: () => void;
}) {
  const { t } = useI18n();
  return (
    <Modal title={t('items.moveTitle', { name: item.text })} onClose={onClose}>
      {lists.length === 0 && <p className="muted">{t('items.moveNoLists')}</p>}
      <ul className="cards">
        {lists.map((target) => (
          <li key={target.id} className="card">
            <button type="button" className="row-main" onClick={() => onPick(item, target)}>
              <span className="emoji" aria-hidden="true">
                {listEmoji(target)}
              </span>
              <strong>{target.name}</strong>
            </button>
          </li>
        ))}
      </ul>
    </Modal>
  );
}

function ItemEditor({ item, onClose, onSaved }: { item: ListItem; onClose: () => void; onSaved: () => Promise<void> }) {
  const { t } = useI18n();
  const { run } = useFeedback();
  const [text, setText] = useState(item.text);
  const [note, setNote] = useState(item.note);
  const [busy, setBusy] = useState(false);

  const save = async () => {
    setBusy(true);
    const saved = await run(() => api.patch(`lists/${item.listId}/items/${item.id}`, { text: text.trim(), note: note.trim() }));
    setBusy(false);
    if (saved) {
      await onSaved();
      onClose();
    }
  };

  return (
    <Modal title={t('items.edit')} onClose={onClose} onSubmit={() => void save()} canSubmit={text.trim() !== ''} busy={busy}>
      <Field label={t('items.item')}>
        <input value={text} onChange={(e) => setText(e.target.value)} maxLength={200} />
      </Field>
      <Field label={t('items.note')}>
        <textarea value={note} onChange={(e) => setNote(e.target.value)} rows={3} maxLength={500} />
      </Field>
    </Modal>
  );
}
