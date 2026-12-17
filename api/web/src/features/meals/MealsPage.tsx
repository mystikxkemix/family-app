import { useState } from 'react';
import { useI18n } from '../../i18n';
import { mealsApi } from '../../lib/api';
import { useLoader } from '../../lib/hooks';
import { PageHeader, Segmented } from '../../components/ui';
import { RecipesView } from './RecipesView';
import { WeekView } from './WeekView';

type Part = 'week' | 'recipes';

/** The weekly meal planner (Week) and its recipe book (Recipes). */
export function MealsPage() {
  const { t } = useI18n();
  const [part, setPart] = useState<Part>('week');
  // Shared by both parts: the week picks recipes, the book edits them.
  const recipes = useLoader(() => mealsApi.recipes());

  return (
    <section className="page" data-testid="meals-page">
      <PageHeader title={t('meals.title')} />
      <Segmented
        label={t('meals.title')}
        value={part}
        onChange={setPart}
        options={[
          { value: 'week', label: t('meals.week') },
          { value: 'recipes', label: t('meals.recipes') },
        ]}
      />
      {part === 'week' ? <WeekView recipes={recipes.data ?? []} /> : <RecipesView recipes={recipes.data} onChanged={recipes.reload} />}
    </section>
  );
}
