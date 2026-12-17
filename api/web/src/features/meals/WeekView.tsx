import { useState } from 'react';
import { useI18n } from '../../i18n';
import { mealsApi } from '../../lib/api';
import { useLoader } from '../../lib/hooks';
import { mealSlots, type Meal, type MealSlot, type Recipe } from '../../lib/types';
import { IconButton, Loading, Segmented } from '../../components/ui';
import { GroceriesDialog } from './GroceriesDialog';
import { SlotEditor } from './SlotEditor';
import { addDays, mondayOf, toDayString, uniqueLines, weekDays } from './week';

type WeekChoice = 'this' | 'next';

/** The plan of one week: 7 days, a lunch and a dinner slot each. */
export function WeekView({ recipes }: { recipes: Recipe[] }) {
  const [choice, setChoice] = useState<WeekChoice>('this');
  const { t } = useI18n();
  const thisMonday = mondayOf(new Date());
  const monday = choice === 'this' ? thisMonday : addDays(thisMonday, 7);
  const from = toDayString(monday);
  const to = toDayString(addDays(monday, 6));

  return (
    <>
      <Segmented
        label={t('meals.week')}
        value={choice}
        onChange={setChoice}
        options={[
          { value: 'this', label: t('meals.thisWeek') },
          { value: 'next', label: t('meals.nextWeek') },
        ]}
      />
      {/* The key resets the "Show lunch" choice when the week changes. */}
      <WeekPlan key={from} from={from} to={to} monday={monday} recipes={recipes} />
    </>
  );
}

function WeekPlan({ from, to, monday, recipes }: { from: string; to: string; monday: Date; recipes: Recipe[] }) {
  const { t, locale } = useI18n();
  const meals = useLoader(() => mealsApi.meals(from, to), [from, to]);
  const [showLunch, setShowLunch] = useState(false);
  const [editing, setEditing] = useState<{ date: string; slot: MealSlot }>();
  const [groceries, setGroceries] = useState(false);

  const list = meals.data ?? [];
  const mealAt = (date: string, slot: MealSlot): Meal | undefined => list.find((meal) => meal.date === date && meal.slot === slot);
  const lunchVisible = showLunch || list.some((meal) => meal.slot === 'lunch');

  // Ingredient lines of the planned recipes, each shown once.
  const lines = uniqueLines(
    list.flatMap((meal) => recipes.find((recipe) => recipe.id === meal.recipeId)?.ingredients ?? []),
  );

  const today = toDayString(new Date());
  const weekday = new Intl.DateTimeFormat(locale, { weekday: 'short' });
  const slots = lunchVisible ? mealSlots : mealSlots.filter((slot) => slot !== 'lunch');

  return (
    <>
      <div className="meal-toolbar">
        {!lunchVisible && meals.data && (
          <button type="button" className="button button-compact" onClick={() => setShowLunch(true)} data-testid="meals-show-lunch">
            {t('meals.showLunch')}
          </button>
        )}
        <span className="spacer" />
        <IconButton icon="lists" label={t('meals.addToGroceries')} kind="primary" disabled={lines.length === 0} onClick={() => setGroceries(true)} />
      </div>
      {meals.loading && <Loading />}
      {meals.data && (
        <ul className="cards meal-week" data-testid="meals-week">
          {weekDays(monday).map((day) => {
            const date = toDayString(day);
            return (
              <li key={date} className={`card meal-day${date === today ? ' today' : ''}`} data-testid={`meals-day-${date}`}>
                <div className="meal-date">
                  <span className="muted small">{weekday.format(day)}</span>
                  <strong>{day.getDate()}</strong>
                </div>
                <div className="meal-slots">
                  {slots.map((slot) => {
                    const meal = mealAt(date, slot);
                    return (
                      <button
                        key={slot}
                        type="button"
                        className={`meal-slot${meal ? '' : ' empty'}`}
                        onClick={() => setEditing({ date, slot })}
                        data-testid={`meals-slot-${date}-${slot}`}
                      >
                        <span className="muted small">{t(slot === 'lunch' ? 'meals.lunch' : 'meals.dinner')}</span>
                        {meal ? (
                          <>
                            <strong>{meal.recipeName ?? meal.title}</strong>
                            {meal.note && <span className="muted small clamp">{meal.note}</span>}
                          </>
                        ) : (
                          <span className="meal-plus" aria-label={t('common.add')}>
                            +
                          </span>
                        )}
                      </button>
                    );
                  })}
                </div>
              </li>
            );
          })}
        </ul>
      )}
      {editing && (
        <SlotEditor
          date={editing.date}
          slot={editing.slot}
          meal={mealAt(editing.date, editing.slot)}
          recipes={recipes}
          onClose={() => setEditing(undefined)}
          onSaved={meals.reload}
        />
      )}
      {groceries && <GroceriesDialog lines={lines} onClose={() => setGroceries(false)} />}
    </>
  );
}
