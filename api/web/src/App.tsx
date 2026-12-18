import { useEffect } from 'react';
import { useI18n, type MessageKey } from './i18n';
import { navigate, usePath } from './lib/hooks';
import { useSession } from './lib/session';
import { Icon, type IconName } from './components/Icon';
import { Loading } from './components/ui';
import { LoginPage } from './features/auth/LoginPage';
import { ChoosePasswordPage } from './features/auth/ChoosePasswordPage';
import { ListsPage } from './features/lists/ListsPage';
import { ListDetailPage } from './features/lists/ListDetailPage';
import { ProjectsPage } from './features/projects/ProjectsPage';
import { ProjectDetailPage } from './features/projects/ProjectDetailPage';
import { WatchlistPage } from './features/watchlist/WatchlistPage';
import { MediaDetailPage } from './features/watchlist/MediaDetailPage';
import { HistoryPage } from './features/history/HistoryPage';
import { PlacesPage } from './features/places/PlacesPage';
import { EventsPage } from './features/events/EventsPage';
import { GiftsPage } from './features/gifts/GiftsPage';
import { MealsPage } from './features/meals/MealsPage';
import { BudgetPage } from './features/budget/BudgetPage';
import { SettingsPage } from './features/settings/SettingsPage';
import { AdminPage } from './features/admin/AdminPage';

interface Tab {
  path: string;
  label: MessageKey;
  icon: IconName;
  adminOnly?: boolean;
  /** Only for users who can see the household budget. */
  budgetOnly?: boolean;
}

const tabs: Tab[] = [
  { path: '/lists', label: 'nav.lists', icon: 'lists' },
  { path: '/projects', label: 'nav.projects', icon: 'projects' },
  { path: '/watchlist', label: 'nav.watchlist', icon: 'watchlist' },
  { path: '/history', label: 'nav.history', icon: 'history' },
  { path: '/places', label: 'nav.places', icon: 'places' },
  { path: '/events', label: 'nav.events', icon: 'events' },
  { path: '/gifts', label: 'nav.gifts', icon: 'gifts' },
  { path: '/meals', label: 'nav.meals', icon: 'meals' },
  { path: '/budget', label: 'nav.budget', icon: 'budget', budgetOnly: true },
  { path: '/settings', label: 'nav.settings', icon: 'settings' },
  { path: '/admin', label: 'nav.admin', icon: 'admin', adminOnly: true },
];

/** Login, forced password change, or the app with its navigation. */
export function App() {
  const { me, passwordChangeRequired } = useSession();
  if (me === undefined) return <Loading />;
  if (me === null) return <LoginPage />;
  if (passwordChangeRequired) return <ChoosePasswordPage />;
  return <Shell isAdmin={me.user.isAdmin} canSeeBudget={me.user.canSeeBudget} />;
}

function Shell({ isAdmin, canSeeBudget }: { isAdmin: boolean; canSeeBudget: boolean }) {
  const { t } = useI18n();
  const path = usePath();
  const visibleTabs = tabs.filter((tab) => (!tab.adminOnly || isAdmin) && (!tab.budgetOnly || canSeeBudget));

  // Unknown paths (and "/") go to the lists; non-admins leave /admin, and
  // users without the budget right leave /budget.
  const known = visibleTabs.some((tab) => path === tab.path || path.startsWith(`${tab.path}/`));
  useEffect(() => {
    if (!known) navigate('/lists');
  }, [known]);

  return (
    <div className="shell">
      <nav className="nav" aria-label={t('app.name')}>
        <div className="brand">
          <img src="/icon-512.png" alt="" width={32} height={32} />
          <span>{t('app.name')}</span>
        </div>
        {visibleTabs.map((tab) => {
          const active = path === tab.path || path.startsWith(`${tab.path}/`);
          return (
            <a
              key={tab.path}
              href={tab.path}
              className={active ? 'active' : ''}
              aria-current={active ? 'page' : undefined}
              onClick={(event) => {
                if (event.metaKey || event.ctrlKey || event.shiftKey) return;
                event.preventDefault();
                navigate(tab.path);
              }}
            >
              <Icon name={tab.icon} size={22} />
              <span>{t(tab.label)}</span>
            </a>
          );
        })}
      </nav>
      <main className="content">{known ? <Route path={path} /> : null}</main>
    </div>
  );
}

function Route({ path }: { path: string }) {
  const listMatch = /^\/lists\/([0-9a-f]{24})$/.exec(path);
  if (listMatch) return <ListDetailPage listId={listMatch[1]} />;
  const projectMatch = /^\/projects\/([0-9a-f]{24})$/.exec(path);
  if (projectMatch) return <ProjectDetailPage projectId={projectMatch[1]} />;
  const mediaMatch = /^\/watchlist\/([0-9a-f]{24})$/.exec(path);
  if (mediaMatch) return <MediaDetailPage mediaId={mediaMatch[1]} />;
  switch (path) {
    case '/projects':
      return <ProjectsPage />;
    case '/watchlist':
      return <WatchlistPage />;
    case '/history':
      return <HistoryPage />;
    case '/places':
      return <PlacesPage />;
    case '/events':
      return <EventsPage />;
    case '/gifts':
      return <GiftsPage />;
    case '/meals':
      return <MealsPage />;
    case '/budget':
      return <BudgetPage />;
    case '/settings':
      return <SettingsPage />;
    case '/admin':
      return <AdminPage />;
    default:
      return <ListsPage />;
  }
}
