import { useState } from 'react';
import { useI18n } from '../../i18n';
import { mealsApi } from '../../lib/api';
import type { Meal, MealSlot, Recipe } from '../../lib/types';
import { useFeedback } from '../../components/Feedback';
import { Field, Modal } from '../../components/ui';
import { fold, parseDay } from './week';

/** Edits one slot: pick a recipe OR type a free meal, add a note. */
export function SlotEditor({
  date,
  slot,
  meal,
  recipes,
  onClose,
  onSaved,
}: {
  date: string;
  slot: MealSlot;
  meal?: Meal;
  recipes: Recipe[];
  onClose: () => void;
  onSaved: () => Promise<void>;
}) {
  const { t, locale } = useI18n();
  const { run } = useFeedback();
  const [recipeId, setRecipeId] = useState(meal?.recipeId);
  // A free meal keeps its text; a recipe meal starts with an empty free field.
  const [title, setTitle] = useState(meal && !meal.recipeId ? meal.title : '');
  const [note, setNote] = useState(meal?.note ?? '');
  const [search, setSearch] = useState('');
  const [busy, setBusy] = useState(false);

  const query = fold(search);
  const matches = recipes.filter((recipe) => query === '' || fold(recipe.name).includes(query));
  const heading = `${new Intl.DateTimeFormat(locale, { weekday: 'long', day: 'numeric', month: 'short' }).format(parseDay(date))} · ${t(slot === 'lunch' ? 'meals.lunch' : 'meals.dinner')}`;
  const canSave = recipeId !== undefined || title.trim() !== '';

  const finish = async (action: () => Promise<unknown>) => {
    setBusy(true);
    const done = await run(action);
    setBusy(false);
    if (done) {
      await onSaved();
      onClose();
    }
  };

  const save = () => finish(() => mealsApi.setMeal(date, slot, recipeId ? { recipeId, note: note.trim() } : { title: title.trim(), note: note.trim() }));

  return (
    <Modal
      title={heading}
      onClose={onClose}
      onSubmit={() => void save()}
      canSubmit={canSave}
      busy={busy}
      footer={
        meal && (
          <button type="button" className="button button-danger" disabled={busy} onClick={() => void finish(() => mealsApi.clearMeal(date, slot))} data-testid="meals-slot-remove">
            {t('meals.remove')}
          </button>
        )
      }
    >
      <Field label={t('meals.searchRecipes')}>
        <input value={search} onChange={(e) => setSearch(e.target.value)} type="search" data-testid="meals-slot-search" />
      </Field>
      {recipes.length === 0 ? (
        <p className="muted small">{t('meals.noRecipeTitle')}</p>
      ) : (
        <ul className="recipe-picker" data-testid="meals-slot-recipes">
          {matches.map((recipe) => (
            <li key={recipe.id}>
              <button
                type="button"
                className={`recipe-pick${recipe.id === recipeId ? ' selected' : ''}`}
                aria-pressed={recipe.id === recipeId}
                onClick={() => {
                  setRecipeId(recipe.id);
                  setTitle('');
                }}
              >
                {recipe.name}
              </button>
            </li>
          ))}
        </ul>
      )}
      <Field label={t('meals.freeMeal')}>
        <input
          value={title}
          onChange={(e) => {
            setTitle(e.target.value);
            // Typing a free meal replaces the picked recipe.
            if (e.target.value !== '') setRecipeId(undefined);
          }}
          placeholder={t('meals.freeMealExample')}
          maxLength={200}
          data-testid="meals-slot-title"
        />
      </Field>
      <Field label={t('meals.note')}>
        <input value={note} onChange={(e) => setNote(e.target.value)} maxLength={500} data-testid="meals-slot-note" />
      </Field>
    </Modal>
  );
}
