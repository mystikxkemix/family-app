// Issue #24 mockups: icons (same paths as api/web/src/components/Icon.tsx)
// and the navigation (sidebar on desktop, tab bar with "More" on phone).
const paths = {
  lists: 'M9 6h11M9 12h11M9 18h11M4.5 6.5l1 1 2-2M4.5 12.5l1 1 2-2M4.5 18.5l1 1 2-2',
  watchlist: 'M4 7h16v12H4zM8 3l4 4 4-4M4 11h16',
  places: 'M12 21s-7-6.2-7-11.5A7 7 0 0 1 19 9.5C19 14.8 12 21 12 21zM12 12a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5z',
  events: 'M4 6h16v14H4zM4 10h16M8 3v5M16 3v5',
  settings: 'M12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6zM19.4 13a7.6 7.6 0 0 0 0-2l2-1.6-2-3.4-2.4 1a7.4 7.4 0 0 0-1.7-1l-.4-2.5h-4l-.4 2.5a7.4 7.4 0 0 0-1.7 1l-2.4-1-2 3.4 2 1.6a7.6 7.6 0 0 0 0 2l-2 1.6 2 3.4 2.4-1a7.4 7.4 0 0 0 1.7 1l.4 2.5h4l.4-2.5a7.4 7.4 0 0 0 1.7-1l2.4 1 2-3.4z',
  budget: 'M4 7h15a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1zM4 7l11-3v3M16 13h.01',
  admin: 'M12 3l8 3v6c0 4.5-3.4 8.3-8 9-4.6-.7-8-4.5-8-9V6z M9 12l2 2 4-4',
  more: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM7.5 12h.01M12 12h.01M16.5 12h.01',
  plus: 'M12 5v14M5 12h14',
  back: 'M15 5l-7 7 7 7',
  chevron: 'M9 5l7 7-7 7',
  trash: 'M5 7h14M10 11v6M14 11v6M6 7l1 13h10l1-13M9 7V4h6v3',
  edit: 'M4 20h4L19 9l-4-4L4 16zM14 6l4 4',
  check: 'M5 12.5l4.5 4.5L19 7.5',
  checkFilled: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18z|M8 12.5l3 3 5-6',
  circle: 'M12 20a8 8 0 1 0 0-16 8 8 0 0 0 0 16z',
  plusCircle: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18z|M12 8v8M8 12h8',
  calendarAdd: 'M4 6h16v14H4zM4 10h16M8 3v5M16 3v5M12 13v5M9.5 15.5h5',
  ellipsis: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM8 12h.01M12 12h.01M16 12h.01',
  pin: 'M12 21s-7-6.2-7-11.5A7 7 0 0 1 19 9.5C19 14.8 12 21 12 21z',
  person: 'M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM4 21a8 8 0 0 1 16 0',
  invite: 'M10 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM3 21a7 7 0 0 1 12.5-4.3M19 14v6M16 17h6',
  key: 'M8 15a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM11 11h10M18 11v3M21 11v2',
  logout: 'M15 4h4v16h-4M10 8l-4 4 4 4M6 12h10',
  globe: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM3 12h18M12 3c2.5 2.5 3.5 5.5 3.5 9s-1 6.5-3.5 9c-2.5-2.5-3.5-5.5-3.5-9s1-6.5 3.5-9z',
};

function icon(name, size = 20, extra = '') {
  const filled = name === 'checkFilled' || name === 'plusCircle';
  if (filled) {
    // Filled circle with a white mark, like SF Symbols ".fill".
    const [circle, mark] = paths[name].split('|');
    return `<svg class="icon ${extra}" width="${size}" height="${size}" viewBox="0 0 24 24"><path d="${circle}" fill="currentColor"/><path d="${mark}" fill="none" stroke="#fff" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>`;
  }
  return `<svg class="icon ${extra}" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="${paths[name]}"/></svg>`;
}

// <i data-icon="name" data-size="18"> placeholders become SVGs.
document.querySelectorAll('i[data-icon]').forEach((el) => {
  el.outerHTML = icon(el.dataset.icon, Number(el.dataset.size || 20), el.className);
});

// Navigation: 7 tabs for an admin who can see the budget. The phone keeps
// the first 4 and a "More" tab (UITabBarController does the same).
const tabs = [
  ['lists', 'Lists'], ['watchlist', 'Watchlist'], ['places', 'Places'], ['events', 'Events'],
  ['budget', 'Budget'], ['settings', 'Settings'], ['admin', 'Admin'],
];
const active = document.body.dataset.tab;
const nav = document.querySelector('nav.nav');
if (nav) {
  const moreActive = ['budget', 'settings', 'admin'].includes(active);
  nav.innerHTML =
    `<div class="brand"><span class="logo">${icon('lists', 18)}</span><span>Family</span></div>` +
    tabs.map(([key, label], i) =>
      `<a class="${key === active ? 'active' : ''} ${i >= 4 ? 'over-limit' : ''}">${icon(key, 22)}<span>${label}</span></a>`).join('') +
    `<a class="more-tab ${moreActive ? 'active' : ''}">${icon('more', 22)}<span>More</span></a>`;
}
