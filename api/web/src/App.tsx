import { useEffect } from 'react';
import { useI18n, type MessageKey } from './i18n';
import { navigate, usePath } from './lib/hooks';
import { useSession } from './lib/session';
import { Icon, type IconName } from './components/Icon';
import { Loading, MorePathsContext, PageHeader } from './components/ui';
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
import { TripsPage } from './features/trips/TripsPage';
import { TripDetailPage } from './features/trips/TripDetailPage';
import { WorldPage } from './features/trips/WorldPage';
import { EventsPage } from './features/events/EventsPage';
import { GiftsPage } from './features/gifts/GiftsPage';
import { MealsPage } from './features/meals/MealsPage';
import { ChoresPage } from './features/chores/ChoresPage';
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
  { path: '/trips', label: 'nav.trips', icon: 'trips' },
  { path: '/events', label: 'nav.events', icon: 'events' },
  { path: '/gifts', label: 'nav.gifts', icon: 'gifts' },
  { path: '/meals', label: 'nav.meals', icon: 'meals' },
  { path: '/chores', label: 'nav.chores', icon: 'chores' },
  { path: '/budget', label: 'nav.budget', icon: 'budget', budgetOnly: true },
  { path: '/settings', label: 'nav.settings', icon: 'settings' },
  { path: '/admin', label: 'nav.admin', icon: 'admin', adminOnly: true },
];

/**
 * Phone tab order, the same as the iPhone app: the first four stay in the tab
 * bar, the others go under "More". Desktop keeps the order of `tabs`.
 */
const phoneOrder = ['/lists', '/watchlist', '/places', '/events', '/gifts', '/trips', '/projects', '/history', '/meals', '/chores', '/budget', '/settings', '/admin'];
/** A tab bar has at most 5 items (UITabBarController): 4 tabs + "More" above that. */
const maxPhoneTabs = 5;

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

  // Phone tab bar: all tabs when they fit, else the first 4 + "More".
  const phoneTabs = [...visibleTabs].sort((a, b) => phoneOrder.indexOf(a.path) - phoneOrder.indexOf(b.path));
  const hasMore = phoneTabs.length > maxPhoneTabs;
  const barTabs = hasMore ? phoneTabs.slice(0, maxPhoneTabs - 1) : phoneTabs;
  const moreTabs = hasMore ? phoneTabs.slice(maxPhoneTabs - 1) : [];
  const morePaths = new Set(moreTabs.map((tab) => tab.path));

  // Unknown paths (and "/") go to the lists; non-admins leave /admin, and
  // users without the budget right leave /budget.
  const known = (hasMore && path === '/more') || visibleTabs.some((tab) => isActive(path, tab.path));
  useEffect(() => {
    if (!known) navigate('/lists');
  }, [known]);
  const inMore = path === '/more' || moreTabs.some((tab) => isActive(path, tab.path));

  const link = (tab: Tab, className = '') => {
    const active = isActive(path, tab.path);
    return (
      <a
        key={tab.path}
        href={tab.path}
        className={`${className}${active ? ' active' : ''}`.trim()}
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
  };

  return (
    <MorePathsContext.Provider value={morePaths}>
      <div className="shell">
        <nav className="nav" aria-label={t('app.name')}>
          <div className="brand">
            <img src="/icon-512.png" alt="" width={32} height={32} />
            <span>{t('app.name')}</span>
          </div>
          {visibleTabs.map((tab) => link(tab))}
        </nav>
        <nav className="tabbar" aria-label={t('app.name')}>
          {barTabs.map((tab) => link(tab))}
          {hasMore && (
            <a
              href="/more"
              className={inMore ? 'active' : ''}
              aria-current={path === '/more' ? 'page' : undefined}
              onClick={(event) => {
                if (event.metaKey || event.ctrlKey || event.shiftKey) return;
                event.preventDefault();
                navigate('/more');
              }}
            >
              <Icon name="more" size={22} />
              <span>{t('nav.more')}</span>
            </a>
          )}
        </nav>
        <main className="content">{known ? <Route path={path} moreTabs={moreTabs} /> : null}</main>
      </div>
    </MorePathsContext.Provider>
  );
}

function isActive(path: string, tabPath: string): boolean {
  return path === tabPath || path.startsWith(`${tabPath}/`);
}

/** The pages without a tab on phones, as a grouped list (the "More" tab). */
function MorePage({ tabs: moreTabs }: { tabs: Tab[] }) {
  const { t } = useI18n();
  return (
    <section className="page narrow">
      <PageHeader title={t('nav.more')} />
      <ul className="cards more-list">
        {moreTabs.map((tab) => (
          <li key={tab.path} className="card">
            <a
              href={tab.path}
              className="more-row"
              onClick={(event) => {
                if (event.metaKey || event.ctrlKey || event.shiftKey) return;
                event.preventDefault();
                navigate(tab.path);
              }}
            >
              <Icon name={tab.icon} size={22} />
              <span>{t(tab.label)}</span>
              <span className="chevron" aria-hidden="true">
                <Icon name="chevron" size={18} />
              </span>
            </a>
          </li>
        ))}
      </ul>
    </section>
  );
}

function Route({ path, moreTabs }: { path: string; moreTabs: Tab[] }) {
  const listMatch = /^\/lists\/([0-9a-f]{24})$/.exec(path);
  if (listMatch) return <ListDetailPage listId={listMatch[1]} />;
  const projectMatch = /^\/projects\/([0-9a-f]{24})$/.exec(path);
  if (projectMatch) return <ProjectDetailPage projectId={projectMatch[1]} />;
  const mediaMatch = /^\/watchlist\/([0-9a-f]{24})$/.exec(path);
  if (mediaMatch) return <MediaDetailPage mediaId={mediaMatch[1]} />;
  const tripMatch = /^\/trips\/([0-9a-f]{24})(?:\/(.*))?$/.exec(path);
  if (tripMatch) return <TripDetailPage tripId={tripMatch[1]} rest={tripMatch[2] ?? ''} />;
  switch (path) {
    case '/more':
      return <MorePage tabs={moreTabs} />;
    case '/projects':
      return <ProjectsPage />;
    case '/watchlist':
    case '/watchlist/downloads':
      return <WatchlistPage />;
    case '/history':
      return <HistoryPage />;
    case '/places':
      return <PlacesPage />;
    case '/trips':
      return <TripsPage />;
    case '/trips/world':
      return <WorldPage />;
    case '/events':
      return <EventsPage />;
    case '/gifts':
      return <GiftsPage />;
    case '/meals':
      return <MealsPage />;
    case '/chores':
      return <ChoresPage />;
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
