import { useState } from 'react';
import { useI18n } from '../../i18n';
import { mealsApi } from '../../lib/api';
import type { Recipe } from '../../lib/types';
import { useFeedback } from '../../components/Feedback';
import { EmptyState, Field, IconButton, Loading, Modal, SwipeRow } from '../../components/ui';
import { Icon } from '../../components/Icon';
import { parseIngredients } from './week';

/** The recipe book: list, add, edit, delete. */
export function RecipesView({ recipes, onChanged }: { recipes?: Recipe[]; onChanged: () => Promise<void> }) {
  const { t, tp } = useI18n();
  const { run } = useFeedback();
  const [editing, setEditing] = useState<Recipe | 'new'>();

  const remove = async (recipe: Recipe) => {
    if (!window.confirm(t('meals.deleteConfirm', { name: recipe.name }))) return;
    if (await run(() => mealsApi.deleteRecipe(recipe.id))) await onChanged();
  };

  return (
    <>
      <div className="meal-toolbar">
        <span className="spacer" />
        <IconButton icon="plus" label={t('meals.newRecipe')} kind="primary" onClick={() => setEditing('new')} />
      </div>
      {recipes === undefined && <Loading />}
      {recipes && recipes.length === 0 && <EmptyState icon="meals" title={t('meals.noRecipeTitle')} body={t('meals.noRecipeBody')} />}
      <ul className="cards" data-testid="meals-recipes">
        {recipes?.map((recipe) => (
          <SwipeRow
            key={recipe.id}
            testId={`meals-recipe-${recipe.id}`}
            chevron
            trailing={[{ label: t('common.delete'), icon: 'trash', tone: 'danger', onClick: () => void remove(recipe) }]}
          >
            <button type="button" className="row-main" onClick={() => setEditing(recipe)}>
              <span className="row-text">
                <strong>{recipe.name}</strong>
                <span className="muted small">{tp('meals.ingredientCount', recipe.ingredients.length)}</span>
              </span>
            </button>
            <div className="row-actions">
              <button type="button" className="icon-button danger" aria-label={t('common.delete')} title={t('common.delete')} onClick={() => void remove(recipe)}>
                <Icon name="trash" size={18} />
              </button>
            </div>
          </SwipeRow>
        ))}
      </ul>
      {editing && <RecipeEditor recipe={editing === 'new' ? undefined : editing} onClose={() => setEditing(undefined)} onSaved={onChanged} />}
    </>
  );
}

function RecipeEditor({ recipe, onClose, onSaved }: { recipe?: Recipe; onClose: () => void; onSaved: () => Promise<void> }) {
  const { t } = useI18n();
  const { run } = useFeedback();
  const [name, setName] = useState(recipe?.name ?? '');
  const [ingredients, setIngredients] = useState(recipe?.ingredients.join('\n') ?? '');
  const [busy, setBusy] = useState(false);

  const save = async () => {
    setBusy(true);
    const body = { name: name.trim(), ingredients: parseIngredients(ingredients) };
    const saved = await run(() => (recipe ? mealsApi.updateRecipe(recipe.id, body) : mealsApi.createRecipe(body)));
    setBusy(false);
    if (saved) {
      await onSaved();
      onClose();
    }
  };

  return (
    <Modal title={recipe ? t('meals.editRecipe') : t('meals.newRecipe')} onClose={onClose} onSubmit={() => void save()} canSubmit={name.trim() !== ''} busy={busy}>
      <Field label={t('meals.recipeName')}>
        <input value={name} onChange={(e) => setName(e.target.value)} maxLength={120} data-testid="meals-recipe-name" />
      </Field>
      <Field label={t('meals.ingredients')} hint={t('meals.ingredientsHint')}>
        <textarea value={ingredients} onChange={(e) => setIngredients(e.target.value)} rows={8} data-testid="meals-recipe-ingredients" />
      </Field>
    </Modal>
  );
}
