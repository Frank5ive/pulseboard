'use strict';
const state = { projects: [], timer: null, timerAt: 0, range: 30, tf: { project: '', q: '', view: 'board' }, weekStart: null, planDay: null };
const STATUSES = [['todo', 'To do'], ['in_progress', 'In progress'], ['review', 'In review'], ['done', 'Done']];
const PRIORITY = { 4: ['Critical', 'var(--bad)'], 3: ['High', 'var(--s3)'], 2: ['Medium', 'var(--s1)'], 1: ['Low', 'var(--faint)'] };
const projColor = id => (state.projects.find(p => p.id === id) || {}).color || 'var(--accent)';
const projOpts = all => (all ? [{ value: '', label: 'All projects' }] : []).concat(state.projects.filter(p => all || p.status !== 'archived').map(p => ({ value: p.id, label: p.name })));
async function refreshProjects() { state.projects = await GET('/api/projects'); }
const prioBars = p => el('span', { class: 'prio', 'data-p': p, style: { '--pc': PRIORITY[p][1] }, title: PRIORITY[p][0] + ' priority' }, el('i'), el('i'), el('i'), el('i'));
const seg = (items, cur, onPick) => el('div', { class: 'seg', role: 'group' }, items.map(([v, l, ic]) => el('button', { class: String(v) === String(cur) ? 'on' : '', 'aria-pressed': String(v) === String(cur), onclick: () => onPick(v) }, ic && icon(ic), l)));

// ====================== TODAY ======================
async function viewToday(root) {
  const now = new Date(), from = new Date(); from.setDate(now.getDate() - (state.range - 1));
  const day0 = new Date(now.getFullYear(), now.getMonth(), now.getDate()), day1 = new Date(day0.getTime() + 864e5);
  const [p, tickets, events, entries, settings] = await Promise.all([
    GET(`/api/analytics/performance?from=${ymd(from)}&to=${ymd(now)}`), GET('/api/tickets'),
    GET(`/api/events?from=${ymd(day0)}&to=${ymd(day1)}`), GET(`/api/time-entries?from=${ymd(day0)}&limit=100`), GET('/api/settings'),
  ]);
  const page = root;
  page.append(el('div', { class: 'hero' },
    el('div', {}, el('h2', {}, el('b', {}, now.toLocaleDateString(undefined, { weekday: 'long' })), ', ', now.toLocaleDateString(undefined, { day: 'numeric', month: 'long' })),
      el('p', {}, p.summary.slice(0, 2).join(' ') + (p.overdue ? ` ${p.overdue} ${p.overdue === 1 ? 'ticket is' : 'tickets are'} overdue.` : ''))),
    seg([[7, '7 days'], [30, '30 days'], [90, '90 days']], state.range, v => { state.range = v; route(); })));

  page.append(dayStrip(events, entries, day0));

  // left: dial + drivers
  const dialBox = el('div', { class: 'dial-wrap' });
  const left = el('div', { class: 'panel' },
    el('div', { class: 'sec-h' }, el('h3', {}, 'Performance'), el('span', { class: 'grow' }),
      el('span', { class: p.delta >= 0 ? 'up' : 'down', style: { fontWeight: 600 } }, p.delta === 0 ? 'No change' : `${p.delta > 0 ? '▲' : '▼'} ${Math.abs(p.delta)} pts`)),
    dialBox);
  dialBox.append(el('div', { class: 'dial-c' }, el('div', {}, el('b', {}, Math.round(p.score)), el('span', { style: { color: p.score >= 70 ? 'var(--good)' : p.score >= 50 ? 'var(--warn)' : 'var(--bad)' } }, p.grade))));
  const drivers = el('div', { class: 'list', style: { marginTop: '14px' } });
  for (const c of p.components) {
    const col = !c.available ? 'var(--line)' : c.score >= 75 ? 'var(--good)' : c.score >= 50 ? 'var(--s3)' : 'var(--bad)';
    drivers.append(el('div', { class: 'drv', title: c.detail }, el('i', { class: 'dot', style: { '--c': col } }), el('span', { class: 'n' }, c.label),
      el('span', { class: 'v' }, c.available ? c.value : '–'), el('span', { class: 'd' }, c.available ? c.detail : 'Not enough data yet')));
  }
  left.append(drivers);

  // right: stats, up next, activity
  const dc = p.completed - p.completed_prev;
  const goalBtn = el('button', { class: 'btn ghost sm', style: { padding: 0, minHeight: 0, color: 'var(--accent)' }, onclick: () => goalForm(settings.daily_focus_target_min) }, `goal ${+(settings.daily_focus_target_min / 60).toFixed(1)} h/day`);
  const stats = el('div', { class: 'stats' },
    el('div', { class: 'stat' }, el('b', {}, p.completed), el('span', {}, 'Tickets done'), el('small', { class: dc >= 0 ? 'up' : 'down' }, `${dc >= 0 ? '+' : ''}${dc} vs previous`)),
    el('div', { class: 'stat' }, el('b', {}, p.focus_hours, el('span', { style: { fontSize: '16px' } }, ' h')), el('span', {}, 'Focused'), el('small', {}, goalBtn)),
    el('div', { class: 'stat' }, el('b', { class: p.overdue ? 'down' : '' }, p.overdue), el('span', {}, 'Overdue'), el('small', { class: 'muted' }, `of ${p.open_tickets} open`)),
    el('div', { class: 'stat' }, el('b', {}, p.streak_days, el('span', { style: { fontSize: '16px' } }, ' d')), el('span', {}, 'Streak'), el('small', { class: 'muted' }, 'working days')));

  const open = tickets.filter(t => t.status !== 'done').sort((a, b) => {
    const od = x => (x.due_at && parseTS(x.due_at) < now ? 0 : 1);
    return od(a) - od(b) || b.priority - a.priority || (a.due_at || '9').localeCompare(b.due_at || '9');
  }).slice(0, 6);
  const next = el('div', { class: 'panel' }, el('div', { class: 'sec-h' }, el('h3', {}, 'Up next'), el('span', { class: 'grow' }), el('a', { class: 'btn ghost sm', href: '#/tickets' }, 'All tickets')));
  if (!open.length) next.append(emptyState('Nothing open. Add a ticket to plan your day.', el('button', { class: 'btn primary', onclick: () => ticketForm() }, icon('plus'), 'New ticket')));
  else next.append(el('div', { class: 'list' }, open.map(t => {
    const late = t.due_at && parseTS(t.due_at) < now;
    return el('div', { class: 'next', tabindex: 0, onclick: () => ticketForm(t), onkeydown: e => { if (e.key === 'Enter') ticketForm(t); } },
      prioBars(t.priority), el('div', {}, el('div', { class: 't' }, t.title), el('div', { class: 'm' }, el('i', { class: 'dot', style: { '--c': t.color, marginRight: '6px' } }), t.project, t.due_at && el('span', { class: late ? 'down' : '' }, ` · due ${relDay(t.due_at)}`))),
      timerBtn(t));
  })));

  const abox = el('div', { style: { height: '230px' } });
  const act = el('div', { class: 'panel' }, el('h3', {}, 'Daily activity'), el('div', { class: 'hint', style: { marginTop: '-8px', marginBottom: '8px' } }, 'Focus hours as bars, tickets completed as the line'), abox);
  page.append(el('div', { class: 'today-grid', style: { marginTop: '18px' } }, left, el('div', { class: 'grid', style: { minWidth: 0 } }, stats, next, act)));
  Charts.dial(dialBox, p.components, p.score);
  Charts.render(abox, 'combo', {
    columns: [{ name: 'd:day', label: 'Day', kind: 'date' }, { label: 'Focus hours', kind: 'measure', format: 'hours' }, { label: 'Tickets completed', kind: 'measure', format: 'number' }],
    rows: p.daily.map(d => [d.date, d.focus_hours, d.completed]),
  });
}
function goalForm(cur) {
  modal('Daily focus goal', [{ name: 'h', label: 'Hours of focused work per working day', type: 'number', step: 0.25, min: 0.25, max: 24, value: +(cur / 60).toFixed(2), required: true }],
    async v => { await PUT('/api/settings', { daily_focus_target_min: Math.round(+v.h * 60) }); toast('Goal updated'); route(); });
}
function dayStrip(events, entries, day0) {
  const H0 = 7, H1 = 20, span = H1 - H0, now = new Date();
  const pos = d => Math.max(0, Math.min(100, ((d - day0) / 36e5 - H0) / span * 100));
  const planned = el('div', { class: 'lane', 'aria-label': 'Planned blocks' }), tracked = el('div', { class: 'lane', 'aria-label': 'Tracked time' });
  for (const ev of events) {
    const s = parseTS(ev.start_at), e = parseTS(ev.end_at), l = pos(s), w = pos(e) - l;
    if (w <= 0) continue;
    const b = el('div', { class: 'blk plan' + (ev.done ? ' done' : ''), style: { left: l + '%', width: w + '%', '--c': ev.color }, tabindex: 0, onclick: () => eventForm(ev) }, ev.title);
    tip(b, `${ev.title}\n${fmtShort(ev.start_at)} – ${fmtShort(ev.end_at)}${ev.done ? '\nDone' : ''}`); planned.append(b);
  }
  for (const en of entries) {
    const s = parseTS(en.started_at), e = en.ended_at ? parseTS(en.ended_at) : now, l = pos(s), w = Math.max(.5, pos(e) - l);
    const b = el('div', { class: 'blk did' + (en.running ? ' live' : ''), style: { left: l + '%', width: w + '%', '--c': projColor(en.project_id) } }, w > 6 ? (en.ticket_title || en.project) : '');
    tip(b, `${en.ticket_title || en.project}\n${en.started_at.slice(11, 16)}–${en.running ? 'now' : en.ended_at.slice(11, 16)} · ${fmtDur(en.running ? (now - s) / 1000 : en.duration_sec)}`); tracked.append(b);
  }
  const nowPct = pos(now);
  if (now.getHours() >= H0 && now.getHours() < H1) { for (const lane of [planned, tracked]) lane.append(el('div', { class: 'now', style: { left: nowPct + '%' } })); }
  const axis = el('div', { class: 'axis' }); for (let h = H0; h <= H1; h += 1) axis.append(el('span', {}, h % 2 === 1 ? '' : String(h)));
  return el('div', { class: 'panel daystrip' }, el('span', { class: 'lbl' }, 'Planned'), planned, el('span', { class: 'lbl' }, 'Tracked'), tracked, axis);
}

// ====================== PROJECTS ======================
function projectForm(p) {
  const edit = !!p;
  p = p || { name: '', key: '', description: '', color: '#3a4bff', status: 'active' };
  modal(edit ? 'Edit project' : 'New project', [
    { name: 'name', label: 'Name', value: p.name, required: true }, { name: 'key', label: 'Short key', value: p.key, half: true, placeholder: 'auto' },
    { name: 'color', label: 'Color', type: 'color', value: p.color, half: true },
    { name: 'status', label: 'Status', type: 'select', value: p.status, options: ['active', 'paused', 'archived'].map(v => ({ value: v, label: v[0].toUpperCase() + v.slice(1) })) },
    { name: 'description', label: 'Description', type: 'textarea', value: p.description },
  ], async v => { await (edit ? PUT(`/api/projects/${p.id}`, v) : POST('/api/projects', v)); await refreshProjects(); toast(edit ? 'Project saved' : 'Project created'); route(); },
    edit ? { onDelete: async () => { await DEL(`/api/projects/${p.id}`); await refreshProjects(); toast('Project deleted'); route(); }, confirmText: 'Delete this project and all of its tickets and time entries? This cannot be undone.' } : {});
}
async function viewProjects(root) {
  await refreshProjects();
  root.append(el('div', { class: 'toolbar' }, el('span', { class: 'grow' }), el('button', { class: 'btn primary', onclick: () => projectForm() }, icon('plus'), 'New project')));
  if (!state.projects.length) { root.append(emptyState('No projects yet. A project groups tickets and time.', el('button', { class: 'btn primary', onclick: () => projectForm() }, 'Create your first project'))); return; }
  const g = el('div', { class: 'grid', style: { gridTemplateColumns: 'repeat(auto-fill, minmax(min(100%, 280px), 1fr))' } });
  for (const p of state.projects) {
    const total = p.open_tickets + p.done_tickets, pct = total ? p.done_tickets / total * 100 : 0;
    g.append(el('div', { class: 'panel', tabindex: 0, style: { cursor: 'pointer', borderTop: `4px solid ${p.color}`, opacity: p.status === 'archived' ? .6 : 1 }, onclick: () => projectForm(p), onkeydown: e => { if (e.key === 'Enter') projectForm(p); } },
      el('div', { class: 'row nowrap' }, el('b', { style: { fontSize: '16px' } }, p.name), el('span', { class: 'grow' }), p.status !== 'active' && el('span', { class: 'pill' }, p.status)),
      el('div', { class: 'hint', style: { margin: '2px 0 14px', minHeight: '20px' } }, p.description || p.key),
      el('div', { style: { height: '6px', background: 'var(--line-2)', borderRadius: '9px', overflow: 'hidden' } }, el('i', { style: { display: 'block', height: '100%', width: pct + '%', background: p.color, transition: 'width .6s var(--ease)' } })),
      el('div', { class: 'row', style: { marginTop: '10px', justifyContent: 'space-between' } }, el('span', { class: 'muted' }, `${p.done_tickets} of ${total} done`), el('span', { class: 'muted' }, `${(p.spent_sec / 3600).toFixed(1)} h tracked`))));
  }
  root.append(g);
}

// ====================== TICKETS ======================
function ticketForm(t, defaults = {}) {
  if (!state.projects.length) { toast('Create a project first', true); location.hash = '#/projects'; return; }
  const edit = !!(t && t.id);
  t = t || { title: '', project_id: defaults.project_id || state.projects.find(p => p.status === 'active').id, type: 'task', priority: 2, status: defaults.status || 'todo', estimate_min: 60, due_at: '', tags: '', description: '' };
  modal(edit ? 'Edit ticket' : 'New ticket', [
    { name: 'title', label: 'Title', value: t.title, required: true },
    { name: 'project_id', label: 'Project', type: 'select', value: t.project_id, options: projOpts(false), half: true },
    { name: 'status', label: 'Status', type: 'select', value: t.status, options: STATUSES.map(([v, l]) => ({ value: v, label: l })), half: true },
    { name: 'priority', label: 'Priority', type: 'select', value: t.priority, options: [4, 3, 2, 1].map(v => ({ value: v, label: PRIORITY[v][0] })), half: true },
    { name: 'type', label: 'Type', type: 'select', value: t.type, options: ['task', 'bug', 'feature', 'chore'].map(v => ({ value: v, label: v[0].toUpperCase() + v.slice(1) })), half: true },
    { name: 'estimate_min', label: 'Estimate (minutes)', type: 'number', min: 0, step: 5, value: t.estimate_min, half: true },
    { name: 'due_at', label: 'Due', type: 'datetime-local', value: t.due_at ? t.due_at.replace(' ', 'T').slice(0, 16) : '', half: true },
    { name: 'tags', label: 'Tags', value: t.tags, placeholder: 'comma separated' },
    { name: 'description', label: 'Description', type: 'markdown', value: t.description },
  ], async v => {
    v.project_id = +v.project_id; v.priority = +v.priority; v.estimate_min = +v.estimate_min || 0;
    await (edit ? PUT(`/api/tickets/${t.id}`, v) : POST('/api/tickets', v)); await refreshProjects(); toast(edit ? 'Ticket saved' : 'Ticket created'); route();
  }, edit ? { wide: true, onDelete: async () => { await DEL(`/api/tickets/${t.id}`); await refreshProjects(); toast('Ticket deleted'); route(); } } : { wide: true });
}
function timerBtn(t) {
  const b = el('button', { class: 'btn sm go', 'data-tid': t.id, onclick: async e => { e.stopPropagation(); (state.timer && state.timer.ticket_id === t.id) ? await stopTimer() : await startTimer(t.id); } });
  paintTimerBtn(b); return b;
}
function paintTimerBtn(b) {
  const on = !!state.timer && state.timer.ticket_id === +b.dataset.tid;
  clear(b).append(icon(on ? 'stop' : 'play'), on ? 'Stop' : 'Start');
  b.classList.toggle('primary', on); b.setAttribute('aria-label', on ? 'Stop timer' : 'Start timer');
  const card = b.closest('.tk'); if (card) card.classList.toggle('running', on);
}
const syncTimerUI = () => $$('[data-tid]').forEach(paintTimerBtn);

let dragging = null;
function checkChip(desc) {
  const { done, total } = MD.tasks(desc);
  return total ? el('span', { class: 'chk' + (done === total ? ' full' : ''), title: 'Checklist progress' }, icon('tickets'), `${done}/${total}`) : null;
}
function ticketCard(t) {
  const due = parseTS(t.due_at), late = due && t.status !== 'done' && due < new Date();
  const card = el('div', { class: 'tk', draggable: 'true', tabindex: 0, 'data-id': t.id, onclick: () => ticketForm(t), onkeydown: e => { if (e.key === 'Enter') ticketForm(t); } },
    el('div', { class: 'proj' }, el('i', { class: 'dot', style: { '--c': t.color } }), t.project, t.type !== 'task' && el('span', { class: 'pill', style: { marginLeft: 'auto' } }, t.type)),
    el('div', { class: 'ttl' }, t.title),
    MD.plain(t.description) && el('div', { class: 'note' }, MD.plain(t.description)),
    el('div', { class: 'foot' }, prioBars(t.priority), checkChip(t.description),
      due && el('span', { class: late ? 'late' : '', style: { whiteSpace: 'nowrap' } }, late ? relDay(t.due_at).replace(' ago', ' late') : 'due ' + relDay(t.due_at)),
      (t.estimate_min || t.spent_sec) ? el('span', { style: { whiteSpace: 'nowrap' }, title: 'Tracked / estimated' }, t.spent_sec ? `${fmtDur(t.spent_sec)}${t.estimate_min ? ' / ' + fmtDur(t.estimate_min * 60) : ''}` : `${fmtDur(t.estimate_min * 60)} est`) : null,
      t.status !== 'done' && timerBtn(t)));
  card.addEventListener('dragstart', e => { dragging = card; card.classList.add('drag'); e.dataTransfer.effectAllowed = 'move'; e.dataTransfer.setData('text/plain', String(t.id)); });
  card.addEventListener('dragend', () => { card.classList.remove('drag'); dragging = null; });
  return card;
}
async function viewTickets(root) {
  const f = state.tf;
  const [tickets] = await Promise.all([GET(`/api/tickets?project=${f.project}&q=${encodeURIComponent(f.q)}`), state.projects.length ? null : refreshProjects()]);
  const search = el('input', { type: 'search', placeholder: 'Search tickets', 'aria-label': 'Search tickets', value: f.q, id: 'ticket-search', onkeydown: e => { if (e.key === 'Enter') { f.q = e.target.value; route(); } }, onsearch: e => { if (!e.target.value && f.q) { f.q = ''; route(); } } });
  root.append(el('div', { class: 'toolbar' }, el('div', { class: 'search' }, icon('search'), search),
    el('select', { 'aria-label': 'Project', onchange: e => { f.project = e.target.value; route(); } }, projOpts(true).map(o => el('option', { value: o.value, selected: String(o.value) === String(f.project) }, o.label))),
    el('span', { class: 'grow' }), seg([['board', 'Board', 'board'], ['list', 'List', 'list']], f.view, v => { f.view = v; route(); }),
    el('button', { class: 'btn primary', onclick: () => ticketForm(null, { project_id: +f.project || undefined }) }, icon('plus'), 'New ticket')));
  if (!tickets.length && !f.q && !f.project) { root.append(emptyState('No tickets yet.', el('button', { class: 'btn primary', onclick: () => ticketForm() }, 'Create a ticket'))); return; }
  if (f.view === 'list') {
    root.append(el('div', { class: 'panel', style: { padding: 0 } }, el('div', { class: 'tablewrap' }, el('table', { class: 't' },
      el('thead', {}, el('tr', {}, ['Ticket', 'Project', 'Priority', 'Status', 'Due', 'Estimate', 'Tracked', ''].map(h => el('th', {}, h)))),
      el('tbody', {}, tickets.map(t => el('tr', { style: { cursor: 'pointer' }, onclick: () => ticketForm(t) },
        el('td', { style: { fontWeight: 550, maxWidth: '360px', overflow: 'hidden', textOverflow: 'ellipsis' } }, t.title), el('td', {}, el('i', { class: 'dot', style: { '--c': t.color, marginRight: '7px' } }), t.project),
        el('td', {}, prioBars(t.priority), ' ', PRIORITY[t.priority][0]), el('td', {}, STATUSES.find(s => s[0] === t.status)[1]),
        el('td', { class: t.status !== 'done' && t.due_at && parseTS(t.due_at) < new Date() ? 'down' : '' }, t.due_at ? fmtShort(t.due_at) : ''),
        el('td', {}, t.estimate_min ? fmtDur(t.estimate_min * 60) : ''), el('td', {}, fmtDur(t.spent_sec)), el('td', {}, t.status !== 'done' && timerBtn(t)))))))));
    return;
  }
  const board = el('div', { class: 'board' });
  const recount = () => $$('.col', board).forEach(c => { $('h4 span', c).textContent = $$('.tk', c).length; });
  for (const [st, label] of STATUSES) {
    let items = tickets.filter(t => t.status === st);
    const total = items.length;
    if (st === 'done') items = items.slice().sort((a, b) => (b.completed_at || '').localeCompare(a.completed_at || '')).slice(0, 25);
    const add = el('button', { class: 'btn sm add-row', onclick: () => ticketForm(null, { status: st, project_id: +f.project || undefined }) }, icon('plus'), 'Add');
    const col = el('div', { class: 'col', 'data-st': st }, el('h4', {}, label, el('span', {}, total)), items.map(ticketCard), add);
    if (st === 'done' && total > items.length) col.insertBefore(el('div', { class: 'hint', style: { padding: '0 6px 8px' } }, `Showing latest ${items.length} of ${total}. Use the list view for all.`), add);
    col.addEventListener('dragover', e => { e.preventDefault(); col.classList.add('over'); });
    col.addEventListener('dragleave', e => { if (!col.contains(e.relatedTarget)) col.classList.remove('over'); });
    col.addEventListener('drop', async e => {
      e.preventDefault(); col.classList.remove('over');
      const card = dragging; if (!card || card.parentNode === col) return;
      const from = card.parentNode; col.insertBefore(card, add); recount(); // optimistic: move now, save in the background
      try { await api('PATCH', `/api/tickets/${card.dataset.id}/status`, { status: st }); if (st === 'done') toast('Ticket done'); refreshProjects(); }
      catch (ex) { toast(ex.message, true); from.insertBefore(card, $('.add-row', from)); recount(); }
    });
    board.append(col);
  }
  root.append(board);
  syncTimerUI();
}

// ====================== PLAN ======================
const DAY_START = 7, SLOT = 46;
async function viewPlan(root) {
  if (!state.projects.length) await refreshProjects();
  const base = state.weekStart ? new Date(state.weekStart) : new Date();
  const mon = new Date(base.getFullYear(), base.getMonth(), base.getDate() - ((base.getDay() + 6) % 7));
  state.weekStart = mon;
  const end = new Date(mon); end.setDate(end.getDate() + 7);
  const events = await GET(`/api/events?from=${ymd(mon)}&to=${ymd(end)}`);
  const today = ymd(new Date());
  const days = Array.from({ length: 7 }, (_, i) => { const d = new Date(mon); d.setDate(d.getDate() + i); return d; });
  if (state.planDay == null || state.planDay < 0 || state.planDay > 6) { const ti = days.findIndex(d => ymd(d) === today); state.planDay = ti >= 0 ? ti : 0; }
  const shift = n => () => { const d = new Date(mon); d.setDate(d.getDate() + n); state.weekStart = d; state.planDay = null; route(); };
  const range = `${mon.toLocaleDateString(undefined, { month: 'short', day: 'numeric' })} – ${new Date(end - 864e5).toLocaleDateString(undefined, { month: 'short', day: 'numeric' })}`;
  root.append(el('div', { class: 'toolbar' },
    el('div', { class: 'row tight' }, el('button', { class: 'btn icon', 'aria-label': 'Previous week', onclick: shift(-7) }, icon('left')), el('button', { class: 'btn', onclick: () => { state.weekStart = null; state.planDay = null; route(); } }, 'This week'), el('button', { class: 'btn icon', 'aria-label': 'Next week', onclick: shift(7) }, icon('right'))),
    el('b', { style: { fontSize: '16px' } }, range), el('span', { class: 'grow' }),
    el('span', { class: 'hint hide-sm' }, 'Click an empty slot to add a block'),
    el('button', { class: 'btn primary', onclick: () => { const s = new Date(); s.setMinutes(0, 0, 0); s.setHours(s.getHours() + 1); eventForm(null, s); } }, icon('plus'), 'New block')));
  const chips = el('div', { class: 'daychips' }, days.map((d, i) => el('button', { class: i === state.planDay ? 'on' : '', onclick: () => { state.planDay = i; $$('.daychips button', root).forEach((b, j) => b.classList.toggle('on', j === i)); $$('.week .dh:not(.corner), .week .day', root).forEach(x => x.classList.toggle('sel', +x.dataset.i === i)); } }, el('small', {}, d.toLocaleDateString(undefined, { weekday: 'short' })), d.getDate())));
  root.append(chips);
  const grid = el('div', { class: 'week' }, el('div', { class: 'dh corner' }));
  days.forEach((d, i) => grid.append(el('div', { class: 'dh' + (ymd(d) === today ? ' today' : '') + (i === state.planDay ? ' sel' : ''), 'data-i': i }, el('small', {}, d.toLocaleDateString(undefined, { weekday: 'short' })), el('b', {}, d.getDate()))));
  grid.append(el('div', { class: 'hours' }, Array.from({ length: 15 }, (_, i) => el('div', {}, `${pad(DAY_START + i)}:00`))));
  days.forEach((d, i) => {
    const col = el('div', { class: 'day' + (i === state.planDay ? ' sel' : ''), 'data-i': i, onclick: e => { if (e.target !== col) return; const y = e.offsetY / SLOT + DAY_START; const s = new Date(d); s.setHours(Math.floor(y), y % 1 >= .5 ? 30 : 0, 0, 0); eventForm(null, s); } });
    for (const ev of events.filter(x => x.start_at.slice(0, 10) === ymd(d))) {
      const s = parseTS(ev.start_at), e = parseTS(ev.end_at);
      const top = ((s.getHours() + s.getMinutes() / 60) - DAY_START) * SLOT, ht = Math.max(24, ((e - s) / 36e5) * SLOT - 2);
      col.append(el('div', { class: 'ev ' + ev.kind + (ev.done ? ' done' : ''), tabindex: 0, style: { top: top + 'px', height: ht + 'px', '--c': ev.color }, onclick: x => { x.stopPropagation(); eventForm(ev); }, onkeydown: x => { if (x.key === 'Enter') eventForm(ev); } },
        el('b', {}, ev.title), ht > 40 && el('small', {}, `${pad(s.getHours())}:${pad(s.getMinutes())} – ${pad(e.getHours())}:${pad(e.getMinutes())}`)));
    }
    if (ymd(d) === today) { const n = new Date(); col.append(el('div', { class: 'now-line', style: { top: ((n.getHours() + n.getMinutes() / 60) - DAY_START) * SLOT + 'px' } })); }
    grid.append(col);
  });
  root.append(grid);
  if (!events.length) root.append(el('p', { class: 'hint', style: { marginTop: '12px' } }, 'No blocks this week. Plan your focus time and mark blocks done to improve schedule adherence.'));
}
function eventForm(ev, start) {
  const edit = !!ev;
  if (!edit) { const e = new Date(start); e.setHours(e.getHours() + 1); ev = { title: '', kind: 'focus', project_id: '', start_at: ymdhm(start), end_at: ymdhm(e), done: false }; }
  const t = s => s ? s.replace(' ', 'T').slice(0, 16) : '';
  modal(edit ? 'Edit block' : 'New block', [
    { name: 'title', label: 'Title', value: ev.title, required: true },
    { name: 'kind', label: 'Kind', type: 'select', value: ev.kind, options: [['focus', 'Focus'], ['meeting', 'Meeting'], ['deadline', 'Deadline'], ['other', 'Other']].map(([v, l]) => ({ value: v, label: l })), half: true },
    { name: 'project_id', label: 'Project', type: 'select', value: ev.project_id || '', options: [{ value: '', label: 'None' }].concat(projOpts(false)), half: true },
    { name: 'start_at', label: 'Starts', type: 'datetime-local', value: t(ev.start_at), half: true, required: true },
    { name: 'end_at', label: 'Ends', type: 'datetime-local', value: t(ev.end_at), half: true, required: true },
    { name: 'done', label: 'Status', type: 'select', value: ev.done ? '1' : '0', options: [{ value: '0', label: 'Planned' }, { value: '1', label: 'Done' }] },
  ], async v => { v.project_id = +v.project_id || 0; v.done = v.done === '1'; await (edit ? PUT(`/api/events/${ev.id}`, v) : POST('/api/events', v)); toast(edit ? 'Block saved' : 'Block added'); route(); },
    edit ? { onDelete: async () => { await DEL(`/api/events/${ev.id}`); toast('Block deleted'); route(); } } : {});
}

// ====================== TIME ======================
async function viewTime(root) {
  if (!state.projects.length) await refreshProjects();
  const from = new Date(); from.setDate(from.getDate() - 13);
  const [entries, tickets, settings] = await Promise.all([GET(`/api/time-entries?from=${ymd(from)}&limit=500`), GET('/api/tickets'), GET('/api/settings')]);
  const open = tickets.filter(t => t.status !== 'done');
  const tsel = el('select', { 'aria-label': 'Ticket to track' }, open.map(t => el('option', { value: t.id }, `${t.project} · ${t.title}`)));
  root.append(el('div', { class: 'toolbar' }, tsel,
    el('button', { class: 'btn primary', onclick: async () => { if (tsel.value) await startTimer(+tsel.value); } }, icon('play'), 'Start timer'),
    el('span', { class: 'grow' }), el('button', { class: 'btn', onclick: () => manualForm(open) }, icon('plus'), 'Log time')));
  const byDay = {};
  for (const e of entries) (byDay[e.started_at.slice(0, 10)] ||= []).push(e);
  const goal = settings.daily_focus_target_min * 60;
  if (!entries.length) { root.append(emptyState('No time tracked in the last two weeks. Start a timer on any ticket.')); return; }
  for (const day of Object.keys(byDay).sort().reverse()) {
    const list = byDay[day], tot = list.reduce((a, e) => a + (e.running ? 0 : e.duration_sec), 0);
    root.append(el('div', { class: 'panel daycard' },
      el('div', { class: 'dh' }, el('b', {}, new Date(day + 'T00:00').toLocaleDateString(undefined, { weekday: 'long', month: 'short', day: 'numeric' })), el('span', { class: 'grow' }), el('span', { class: 'muted' }, `${Math.round(tot / goal * 100)}% of goal`), el('b', {}, fmtDur(tot))),
      el('div', { class: 'gbar' }, el('i', { style: { width: Math.min(100, tot / goal * 100) + '%' } })),
      list.map(e => el('div', { class: 'entry' }, el('span', { class: 'muted num' }, e.started_at.slice(11, 16) + (e.ended_at ? ' – ' + e.ended_at.slice(11, 16) : ' – now')),
        el('span', { class: 't' }, el('i', { class: 'dot', style: { '--c': projColor(e.project_id), marginRight: '8px' } }), e.ticket_title || e.project, e.note && el('span', { class: 'muted' }, ' · ' + e.note)),
        el('b', { class: 'num' }, e.running ? 'running' : fmtDur(e.duration_sec)),
        !e.running ? el('button', { class: 'btn ghost icon sm', 'aria-label': 'Delete entry', onclick: async () => { if (confirm('Delete this time entry?')) { await DEL(`/api/time-entries/${e.id}`); toast('Entry deleted'); route(); } } }, icon('trash')) : el('span')))));
  }
}
function manualForm(open) {
  const now = new Date(), s = new Date(now - 36e5);
  if (!open.length) { toast('No open tickets to log time against', true); return; }
  modal('Log time', [
    { name: 'ticket_id', label: 'Ticket', type: 'select', value: '', options: open.map(t => ({ value: t.id, label: `${t.project} · ${t.title}` })) },
    { name: 'started_at', label: 'From', type: 'datetime-local', value: ymdhm(s), half: true, required: true },
    { name: 'ended_at', label: 'To', type: 'datetime-local', value: ymdhm(now), half: true, required: true },
    { name: 'note', label: 'Note' },
  ], async v => { v.ticket_id = +v.ticket_id; await POST('/api/time-entries', v); toast('Time logged'); route(); });
}

// ====================== TIMER + DOCK ======================
async function loadTimer() {
  const r = await GET('/api/timer');
  state.timer = r.running ? r.entry : null;
  if (state.timer) state.timerAt = Date.now() - state.timer.duration_sec * 1000;
  renderDock();
}
async function startTimer(ticketId) {
  try { const r = await POST('/api/timer/start', { ticket_id: ticketId }); state.timer = r.entry; state.timerAt = Date.now(); renderDock(); syncTimerUI(); toast('Timer started'); }
  catch (e) { toast(e.message, true); }
}
async function stopTimer() {
  try { const r = await POST('/api/timer/stop'); toast(`Logged ${fmtDur(r.entry.duration_sec)}`); } catch (e) { toast(e.message, true); }
  state.timer = null; renderDock(); syncTimerUI();
  if (/^#\/(time|today)?$/.test(location.hash) || location.hash === '') route();
}
function renderDock() {
  const h = clear($('#dock-host'));
  if (!state.timer) {
    h.append(el('div', { class: 'dock idle', role: 'button', tabindex: 0, onclick: () => openPalette('start timer '), onkeydown: e => { if (e.key === 'Enter') openPalette('start timer '); } },
      el('span', {}, 'Nothing tracking'), el('button', { class: 'btn', tabindex: -1 }, icon('play'), 'Start')));
    state.clock = null; return;
  }
  const clock = el('span', { class: 'clock' }, fmtClock((Date.now() - state.timerAt) / 1000)); state.clock = clock;
  h.append(el('div', { class: 'dock' }, el('i', { class: 'rec' }), el('span', { class: 'name' }, state.timer.ticket_title || state.timer.project), clock,
    el('button', { class: 'btn stop', onclick: stopTimer }, icon('stop'), 'Stop')));
}
setInterval(() => { if (state.timer && state.clock) { const t = fmtClock((Date.now() - state.timerAt) / 1000); state.clock.textContent = t; document.title = `${t} · Pulseboard`; } }, 1000);
