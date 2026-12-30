// The tabs of the movies and TV area. The last one is kept in memory only: the
// site always opens on Tonight.
import { navigate } from '../../lib/hooks';

export type AreaTab = 'tonight' | 'library' | 'downloads';

const downloadsPath = '/watchlist/downloads';

/** The last tab seen, and the last one without its own address. */
let last: AreaTab = 'tonight';
let lastMain: Exclude<AreaTab, 'downloads'> = 'tonight';

export function tabOfPath(path: string): AreaTab {
  return path === downloadsPath ? 'downloads' : lastMain;
}

export function rememberTab(tab: AreaTab) {
  last = tab;
  if (tab !== 'downloads') lastMain = tab;
}

export function showTab(tab: AreaTab) {
  rememberTab(tab);
  navigate(tab === 'downloads' ? downloadsPath : '/watchlist');
}

/** Back from a title page to the tab it was opened from. */
export function backToArea() {
  navigate(last === 'downloads' ? downloadsPath : '/watchlist');
}
