import { useState } from 'react';
import { useI18n } from '../../i18n';
import { api, mealsApi } from '../../lib/api';
import { useLoader } from '../../lib/hooks';
import type { ListItem, SharedList } from '../../lib/types';
import { useFeedback } from '../../components/Feedback';
import { Field, Loading, Modal } from '../../components/ui';
import { fold } from './week';

/** Adds the ingredients of the week to a list. The user unchecks what is already at home. */
export function GroceriesDialog({ lines, onClose }: { lines: string[]; onClose: () => void }) {
  const { t, tp } = useI18n();
  const { run, showInfo } = useFeedback();
  const lists = useLoader(() => api.get<SharedList[]>('lists'));
  const [pickedId, setPickedId] = useState<string>();
  // What the user changed by hand, by folded line. Reset when the list changes.
  const [overrides, setOverrides] = useState<Record<string, boolean>>({});
  const [busy, setBusy] = useState(false);

  // Default list: the first grocery list, else the first one.
  const all = lists.data ?? [];
  const listId = pickedId ?? (all.find((list) => list.kind === 'grocery') ?? all[0])?.id;
  const items = useLoader(() => (listId ? api.get<ListItem[]>(`lists/${listId}/items`) : Promise.resolve([])), [listId]);

  const openTexts = new Set((items.data ?? []).filter((item) => !item.checked).map((item) => fold(item.text)));
  const rows = lines.map((text) => {
    const key = fold(text);
    const already = openTexts.has(key);
    return { text, key, already, checked: overrides[key] ?? !already };
  });
  const chosen = rows.filter((row) => row.checked);
  const ready = listId !== undefined && items.data !== undefined;

  const add = async () => {
    if (!listId) return;
    setBusy(true);
    let count = 0;
    const done = await run(async () => {
      const result = await mealsApi.addItems(listId, chosen.map((row) => row.text));
      count = result.added.length;
    });
    setBusy(false);
    if (done) {
      showInfo(tp('meals.itemsAdded', count));
      onClose();
    }
  };

  return (
    <Modal
      title={t('meals.addToGroceries')}
      onClose={onClose}
      onSubmit={() => void add()}
      submitLabel={tp('meals.addItems', chosen.length)}
      canSubmit={ready && chosen.length > 0}
      busy={busy}
    >
      {lists.loading && <Loading />}
      {lists.data && all.length === 0 && <p className="muted">{t('meals.createListFirst')}</p>}
      {all.length > 0 && (
        <>
          <Field label={t('meals.list')}>
            <select
              value={listId ?? ''}
              onChange={(e) => {
                setPickedId(e.target.value);
                setOverrides({});
              }}
              data-testid="meals-groceries-list"
            >
              {all.map((list) => (
                <option key={list.id} value={list.id}>
                  {list.emoji} {list.name}
                </option>
              ))}
            </select>
          </Field>
          {!ready && <Loading />}
          {ready && (
            <ul className="grocery-lines" data-testid="meals-groceries-lines">
              {rows.map((row) => (
                <li key={row.key}>
                  <label className="grocery-line">
                    <input type="checkbox" checked={row.checked} onChange={(e) => setOverrides((current) => ({ ...current, [row.key]: e.target.checked }))} />
                    <span>{row.text}</span>
                    {row.already && <span className="muted small">{t('meals.alreadyInList')}</span>}
                  </label>
                </li>
              ))}
            </ul>
          )}
        </>
      )}
    </Modal>
  );
}
