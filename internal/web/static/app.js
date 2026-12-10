'use strict';
const ROUTES = [
  { path: 'today', label: 'Today', icon: 'today', fn: viewToday },
  { path: 'projects', label: 'Projects', icon: 'projects', fn: viewProjects },
  { path: 'tickets', label: 'Tickets', icon: 'tickets', fn: viewTickets },
  { path: 'plan', label: 'Plan', icon: 'plan', fn: viewPlan },
  { path: 'time', label: 'Time', icon: 'time', fn: viewTime },
  { path: 'insights', label: 'Insights', icon: 'insights', fn: viewInsights },
  { path: 'insights/explore', label: 'Explore', icon: 'insights', fn: viewExplore, nav: 'insights', parent: 'Insights' },
];
const ALIAS = { overview: 'today', schedule: 'plan', analytics: 'insights', 'analytics/explore': 'insights/explore', '': 'today' };
let routeSeq = 0, lastKey = '';

function buildNav() {
  const nav = clear($('#nav'));
  const logo = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  logo.setAttribute('viewBox', '0 0 32 32'); logo.setAttribute('class', 'logo');
  logo.innerHTML = '<rect width="32" height="32" rx="9" fill="var(--accent)"/><path d="M5 17h5l3-8 5 15 3-7h6" fill="none" stroke="var(--accent-ink)" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"/>';
  nav.append(logo);
  for (const r of ROUTES.filter(x => !x.nav)) nav.append(el('a', { href: '#/' + r.path, 'data-path': r.path }, icon(r.icon), r.label));
  nav.append(el('span', { class: 'sp' }));
}

async function route() {
  let key = (location.hash || '#/today').replace(/^#\/?/, '');
  key = ALIAS[key] ?? key;
  const r = ROUTES.find(x => x.path === key) || ROUTES[0];
  const seq = ++routeSeq, view = $('#view');
  // Build the next page off-screen (but laid out, so charts can measure) and swap
  // only once its data is in: the old page stays put, so there is no flash.
  const page = el('div', { class: 'page pending' });
  view.append(page);
  try { await r.fn(page); }
  catch (e) {
    clear(page).append(el('div', { class: 'panel' }, el('b', {}, 'This page could not load.'), el('p', { class: 'muted', style: { margin: '6px 0 12px' } }, e.message), el('button', { class: 'btn', onclick: route }, 'Try again')));
  }
  if (seq !== routeSeq) { page.remove(); return; }
  $$('.page', view).forEach(p => { if (p !== page) p.remove(); });
  page.classList.remove('pending');
  const active = r.nav || r.path;
  $$('#nav a').forEach(a => { const on = a.dataset.path === active; a.classList.toggle('on', on); if (on) a.setAttribute('aria-current', 'page'); else a.removeAttribute('aria-current'); });
  const t = $('#page-title'); add(clear(t), [r.parent ? el('span', { class: 'crumb' }, r.parent + ' / ') : null, r.label]);
  document.title = (state.timer ? fmtClock((Date.now() - state.timerAt) / 1000) + ' · ' : '') + r.label + ' · Pulseboard';
  if (key !== lastKey) window.scrollTo(0, 0);
  lastKey = key;
}

// ---------- top actions + theme ----------
function buildTop() {
  const a = clear($('#top-actions'));
  a.append(el('button', { class: 'btn', onclick: () => openPalette(''), 'aria-label': 'Search and commands' }, icon('search'), el('span', { class: 'hide-sm' }, 'Search'), el('span', { class: 'kbd' }, navigator.platform.includes('Mac') ? '⌘K' : 'Ctrl K')),
    el('button', { class: 'btn icon', id: 'theme-btn', onclick: toggleTheme, 'aria-label': 'Toggle dark mode' }));
  paintTheme();
}
function paintTheme() { const b = $('#theme-btn'); if (b) clear(b).append(icon(document.documentElement.dataset.theme === 'dark' ? 'sun' : 'moon')); }
function toggleTheme() {
  const next = document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark';
  document.documentElement.dataset.theme = next;
  try { localStorage.setItem('pb-theme', next); } catch { /* storage blocked */ }
  paintTheme();
}

// ---------- command palette ----------
let ticketCache = { at: 0, list: [] };
async function openTickets() {
  if (Date.now() - ticketCache.at > 15000) { try { ticketCache = { at: Date.now(), list: (await GET('/api/tickets')).filter(t => t.status !== 'done') }; } catch { /* offline */ } }
  return ticketCache.list;
}
async function openPalette(initial) {
  if ($('.palette')) return;
  const tickets = await openTickets();
  const go = p => () => { location.hash = '#/' + p; };
  const cmds = [
    { label: 'Go to Today', icon: 'today', hint: '1', run: go('today') }, { label: 'Go to Projects', icon: 'projects', hint: '2', run: go('projects') },
    { label: 'Go to Tickets', icon: 'tickets', hint: '3', run: go('tickets') }, { label: 'Go to Plan', icon: 'plan', hint: '4', run: go('plan') },
    { label: 'Go to Time', icon: 'time', hint: '5', run: go('time') }, { label: 'Go to Insights', icon: 'insights', hint: '6', run: go('insights') },
    { label: 'Open Explore (build a visual)', icon: 'insights', run: go('insights/explore') },
    { label: 'New ticket', icon: 'plus', hint: 'n', run: () => ticketForm() }, { label: 'New project', icon: 'plus', run: () => projectForm() },
    { label: 'New planned block', icon: 'plus', run: () => { const s = new Date(); s.setMinutes(0, 0, 0); s.setHours(s.getHours() + 1); eventForm(null, s); } },
    { label: 'Switch light / dark', icon: 'moon', run: toggleTheme },
  ];
  if (state.timer) cmds.unshift({ label: `Stop timer (${state.timer.ticket_title || state.timer.project})`, icon: 'stop', hint: 't', run: stopTimer });
  for (const t of tickets) {
    cmds.push({ label: `Start timer: ${t.title}`, sub: t.project, icon: 'play', kw: 'start track timer', run: () => startTimer(t.id) });
    cmds.push({ label: `Open ticket: ${t.title}`, sub: t.project, icon: 'edit', kw: 'edit', run: () => ticketForm(t) });
  }
  const input = el('input', { type: 'text', placeholder: 'Type a command or ticket name…', 'aria-label': 'Command', value: initial || '', autocomplete: 'off', spellcheck: 'false' });
  const ul = el('ul', { role: 'listbox' });
  let shown = [], sel = 0;
  const close = () => { back.remove(); document.removeEventListener('keydown', key, true); };
  const draw = () => {
    const words = input.value.toLowerCase().split(/\s+/).filter(Boolean);
    shown = cmds.filter(c => { const hay = (c.label + ' ' + (c.sub || '') + ' ' + (c.kw || '')).toLowerCase(); return words.every(w => hay.includes(w)); }).slice(0, 40);
    sel = Math.min(sel, Math.max(0, shown.length - 1));
    clear(ul);
    if (!shown.length) ul.append(el('li', { class: 'muted' }, 'No matches'));
    shown.forEach((c, i) => ul.append(el('li', { role: 'option', class: i === sel ? 'sel' : '', onmousemove: () => { if (sel !== i) { sel = i; draw(); } }, onclick: () => pick(c) }, icon(c.icon), el('span', {}, c.label), c.sub && el('small', { style: { marginLeft: 0 } }, '· ' + c.sub), c.hint && el('small', {}, c.hint))));
    const s = $('.sel', ul); if (s) s.scrollIntoView({ block: 'nearest' });
  };
  const pick = c => { close(); c.run(); };
  const key = e => {
    if (e.key === 'Escape') { e.preventDefault(); close(); }
    else if (e.key === 'ArrowDown') { e.preventDefault(); sel = Math.min(shown.length - 1, sel + 1); draw(); }
    else if (e.key === 'ArrowUp') { e.preventDefault(); sel = Math.max(0, sel - 1); draw(); }
    else if (e.key === 'Enter' && shown[sel]) { e.preventDefault(); pick(shown[sel]); }
  };
  input.addEventListener('input', () => { sel = 0; draw(); });
  document.addEventListener('keydown', key, true);
  const back = el('div', { class: 'backdrop', style: { placeItems: 'start center' }, onmousedown: e => { if (e.target === back) close(); } }, el('div', { class: 'palette', role: 'dialog', 'aria-label': 'Command palette' }, input, ul));
  document.body.append(back); draw(); input.focus(); input.setSelectionRange(input.value.length, input.value.length);
}

// ---------- keyboard ----------
document.addEventListener('keydown', e => {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') { e.preventDefault(); $('.palette') ? $('.backdrop').remove() : openPalette(''); return; }
  if (e.ctrlKey || e.metaKey || e.altKey || $('.backdrop')) return;
  const tag = (e.target.tagName || '').toLowerCase();
  if (['input', 'textarea', 'select'].includes(tag) || e.target.isContentEditable) return;
  const map = { 1: 'today', 2: 'projects', 3: 'tickets', 4: 'plan', 5: 'time', 6: 'insights' };
  if (map[e.key]) { location.hash = '#/' + map[e.key]; }
  else if (e.key === 'n') { e.preventDefault(); ticketForm(); }
  else if (e.key === 't') { e.preventDefault(); state.timer ? stopTimer() : openPalette('start timer '); }
  else if (e.key === '/') { e.preventDefault(); const s = $('#ticket-search'); s ? s.focus() : openPalette(''); }
});

window.addEventListener('hashchange', route);
(async function boot() {
  buildNav(); buildTop(); renderDock();
  try { await Promise.all([refreshProjects(), loadTimer()]); } catch (e) { toast('Cannot reach the Pulseboard server: ' + e.message, true); }
  route();
})();
