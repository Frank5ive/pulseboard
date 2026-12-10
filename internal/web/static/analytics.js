'use strict';
// Insights: saved dashboards with global filters, and Explore: a visual builder.
const AN = { datasets: null, dashboards: [], current: null, draft: null, editing: null, edit: false, df: { preset: 'all', from: '', to: '', project: '' } };
const GRAINS = [['year', 'Year'], ['quarter', 'Quarter'], ['month', 'Month'], ['week', 'Week'], ['day', 'Day'], ['hour', 'Hour of day'], ['weekday', 'Weekday']];
const AGGS = [['sum', 'Sum'], ['avg', 'Average'], ['min', 'Min'], ['max', 'Max'], ['count', 'Count'], ['countd', 'Distinct']];
const OPS = [['eq', 'is'], ['neq', 'is not'], ['in', 'is one of'], ['nin', 'is none of'], ['gt', '>'], ['gte', '≥'], ['lt', '<'], ['lte', '≤'], ['contains', 'contains'], ['between', 'between']];
const SIZES = { S: [4, 4], M: [6, 5], L: [8, 5], XL: [12, 6] };

async function loadDatasets() { if (!AN.datasets) AN.datasets = await GET('/api/analytics/datasets'); return AN.datasets; }
const dsOf = id => AN.datasets.find(d => d.id === id);
const clone = o => JSON.parse(JSON.stringify(o));
let vid = 0; const newId = () => 'v' + Date.now().toString(36) + (vid++);
const modeSwitch = cur => seg([['insights', 'Dashboards'], ['insights/explore', 'Explore']], cur, v => { location.hash = '#/' + v; });

function defaultVisuals() {
  const V = (title, type, q, w, h, opts = {}) => ({ id: newId(), title, type, query: { filters: [], dims: [], measures: [], ...q }, opts, w, h });
  return [
    V('Tickets completed', 'kpi', { dataset: 'tickets', measures: [{ field: 'done', agg: 'sum' }] }, 3, 3),
    V('Hours tracked per week', 'kpi', { dataset: 'time', dims: ['started_at:week'], measures: [{ field: 'hours', agg: 'sum' }] }, 3, 3),
    V('On-time delivery', 'gauge', { dataset: 'tickets', measures: [{ field: 'on_time_rate' }] }, 3, 3),
    V('Schedule adherence', 'gauge', { dataset: 'schedule', measures: [{ field: 'adherence' }] }, 3, 3),
    V('Focus hours per week', 'line', { dataset: 'time', dims: ['started_at:week'], measures: [{ field: 'hours', agg: 'sum' }] }, 8, 5, { forecast: true, anomalies: true }),
    V('Tickets by status', 'donut', { dataset: 'tickets', dims: ['status'], measures: [{ field: 'tickets', agg: 'sum' }] }, 4, 5),
    V('Hours by project', 'hbar', { dataset: 'time', dims: ['project'], measures: [{ field: 'hours', agg: 'sum' }] }, 4, 5),
    V('Tickets created per month, by type', 'stacked', { dataset: 'tickets', dims: ['created_at:month', 'type'], measures: [{ field: 'tickets', agg: 'sum' }] }, 8, 5),
    V('When you focus: weekday × hour', 'heatmap', { dataset: 'time', dims: ['started_at:weekday', 'started_at:hour'], measures: [{ field: 'hours', agg: 'sum' }] }, 12, 6),
    V('Project scorecard', 'table', { dataset: 'tickets', dims: ['project'], measures: [{ field: 'tickets', agg: 'sum' }, { field: 'done', agg: 'sum' }, { field: 'completion_rate' }, { field: 'on_time_rate' }, { field: 'estimate_accuracy' }, { field: 'actual_hours', agg: 'sum' }] }, 12, 5),
    V('Estimated vs actual hours (bubble = tickets)', 'scatter', { dataset: 'tickets', dims: ['project'], measures: [{ field: 'estimate_hours', agg: 'sum' }, { field: 'actual_hours', agg: 'sum' }, { field: 'tickets', agg: 'sum' }] }, 6, 5),
    V('Tickets by project and status', 'pivot', { dataset: 'tickets', dims: ['project', 'status'], measures: [{ field: 'tickets', agg: 'sum' }] }, 6, 5),
  ];
}
async function loadDashboards() {
  const list = await GET('/api/dashboards');
  if (!list.length) list.push(await POST('/api/dashboards', { name: 'Performance', spec: JSON.stringify({ visuals: defaultVisuals() }) }));
  AN.dashboards = list;
  if (!AN.current || !list.find(d => d.id === AN.current)) AN.current = list[0].id;
}
const specOf = d => { try { const s = JSON.parse(d.spec); s.visuals ||= []; return s; } catch { return { visuals: [] }; } };
const saveSpec = async (d, spec) => { d.spec = JSON.stringify(spec); await PUT(`/api/dashboards/${d.id}`, { name: d.name, spec: d.spec }); };

function effQuery(q, df) {
  const out = clone(q); out.filters ||= [];
  if (df) {
    if (df.from) out.from = df.from; if (df.to) out.to = df.to;
    if (df.project && dsOf(q.dataset).fields.some(f => f.name === 'project')) out.filters.push({ field: 'project', op: 'eq', values: [df.project] });
  }
  return out;
}
async function drawVisual(box, v, df) {
  clear(box).append(skeleton(Math.max(60, box.clientHeight - 4)));
  const q = effQuery(v.query, df);
  try {
    const opts = { ...(v.opts || {}) };
    const needIns = (v.type === 'line' || v.type === 'area') && (opts.forecast || opts.anomalies);
    const [res, ins] = await Promise.all([POST('/api/analytics/query', q), needIns ? POST('/api/analytics/insights', { ...q, horizon: opts.forecast ? (opts.horizon || 6) : 0 }) : null]);
    if (ins) { opts.forecast = opts.forecast ? ins.forecast : null; opts.anomalies = opts.anomalies ? ins.anomalies : null; }
    Charts.render(box, v.type, res, opts);
  } catch (e) { clear(box).append(el('div', { class: 'empty-viz down' }, e.message)); }
}

// ====================== INSIGHTS (dashboards) ======================
async function viewInsights(root) {
  await Promise.all([loadDatasets(), loadDashboards(), state.projects.length ? null : refreshProjects()]);
  const d = AN.dashboards.find(x => x.id === AN.current), spec = specOf(d), df = AN.df;
  const rerender = () => route();
  const setPreset = n => { df.preset = n; if (n === 'all') { df.from = df.to = ''; } else if (n !== 'custom') { const t = new Date(), f = new Date(); f.setDate(t.getDate() - n + 1); df.from = ymd(f); df.to = ymd(t); } rerender(); };
  const menu = e => popover(e.currentTarget, [
    { label: 'New dashboard', icon: 'plus', run: () => modal('New dashboard', [{ name: 'name', label: 'Name', required: true }], async v => { const n = await POST('/api/dashboards', { name: v.name, spec: '{"visuals":[]}' }); AN.current = n.id; rerender(); }, { submit: 'Create' }) },
    { label: 'Rename', icon: 'edit', run: () => modal('Rename dashboard', [{ name: 'name', label: 'Name', value: d.name, required: true }], async v => { d.name = v.name; await PUT(`/api/dashboards/${d.id}`, { name: d.name, spec: d.spec }); rerender(); }) },
    { label: 'Reset to default visuals', icon: 'insights', run: async () => { if (confirm('Replace all visuals on this dashboard with the defaults?')) { await saveSpec(d, { visuals: defaultVisuals() }); rerender(); } } },
    AN.dashboards.length > 1 && { label: 'Delete dashboard', icon: 'trash', run: async () => { if (confirm(`Delete "${d.name}"?`)) { await DEL(`/api/dashboards/${d.id}`); AN.current = null; rerender(); } } },
  ].filter(Boolean));

  root.append(el('div', { class: 'toolbar' }, modeSwitch('insights'),
    el('select', { 'aria-label': 'Dashboard', style: { fontWeight: 650 }, onchange: e => { AN.current = +e.target.value; rerender(); } }, AN.dashboards.map(x => el('option', { value: x.id, selected: x.id === d.id }, x.name))),
    el('button', { class: 'btn icon', 'aria-label': 'Dashboard options', onclick: menu }, icon('more')), el('span', { class: 'grow' }),
    el('button', { class: 'btn' + (AN.edit ? ' primary' : ''), onclick: () => { AN.edit = !AN.edit; rerender(); } }, icon('edit'), AN.edit ? 'Done' : 'Edit layout'),
    el('button', { class: 'btn primary', onclick: () => { AN.draft = null; AN.editing = null; location.hash = '#/insights/explore'; } }, icon('plus'), 'Add visual')));
  root.append(el('div', { class: 'toolbar', style: { marginTop: '-6px' } }, icon('filter'),
    seg([['all', 'All time'], [7, '7 days'], [30, '30 days'], [90, '90 days'], ['custom', 'Custom']], df.preset, setPreset),
    df.preset === 'custom' && el('span', { class: 'row tight' }, el('input', { type: 'date', 'aria-label': 'From', value: df.from, onchange: e => { df.from = e.target.value; rerender(); } }), '–', el('input', { type: 'date', 'aria-label': 'To', value: df.to, onchange: e => { df.to = e.target.value; rerender(); } })),
    el('select', { 'aria-label': 'Project filter', onchange: e => { df.project = e.target.value; rerender(); } }, [el('option', { value: '' }, 'All projects'), ...state.projects.map(p => el('option', { value: p.name, selected: p.name === df.project }, p.name))]),
    (df.preset !== 'all' || df.project) && el('button', { class: 'btn ghost sm', onclick: () => { AN.df = { preset: 'all', from: '', to: '', project: '' }; rerender(); } }, icon('x'), 'Clear filters')));
  if (!spec.visuals.length) { root.append(emptyState('This dashboard has no visuals yet.', el('button', { class: 'btn primary', onclick: () => { location.hash = '#/insights/explore'; } }, 'Build your first visual'))); return; }
  const grid = el('div', { class: 'dash' + (AN.edit ? ' editing' : '') });
  root.append(grid);
  const move = async (i, dir) => { const a = spec.visuals, j = i + dir; if (j < 0 || j >= a.length) return; [a[i], a[j]] = [a[j], a[i]]; await saveSpec(d, spec); rerender(); };
  spec.visuals.forEach((v, i) => {
    const box = el('div', { class: 'vb' });
    const acts = el('span', { class: 'row tight acts' },
      AN.edit && el('select', { 'aria-label': 'Size', onchange: async e => { [v.w, v.h] = SIZES[e.target.value]; await saveSpec(d, spec); rerender(); } }, Object.keys(SIZES).map(k => el('option', { value: k, selected: SIZES[k][0] === v.w }, k))),
      AN.edit && el('button', { class: 'btn ghost icon sm', 'aria-label': 'Move earlier', onclick: () => move(i, -1) }, icon('up')),
      AN.edit && el('button', { class: 'btn ghost icon sm', 'aria-label': 'Move later', onclick: () => move(i, 1) }, icon('down')),
      AN.edit && el('button', { class: 'btn ghost icon sm', 'aria-label': 'Remove visual', onclick: async () => { spec.visuals.splice(i, 1); await saveSpec(d, spec); toast('Visual removed'); rerender(); } }, icon('trash')),
      el('button', { class: 'btn ghost icon sm', title: 'Open in Explore', 'aria-label': 'Open in Explore', onclick: () => { AN.draft = clone(v); AN.editing = { dash: d.id, id: v.id }; location.hash = '#/insights/explore'; } }, icon('open')));
    grid.append(el('div', { class: 'panel visual' + ((v.w || 6) <= 6 ? ' half' : ''), style: { gridColumn: `span ${Math.min(12, v.w || 6)}`, gridRow: `span ${v.h || 5}` } },
      el('div', { class: 'vh' }, el('b', {}, v.title), acts), box));
    drawVisual(box, v, df);
  });
}

// ====================== EXPLORE ======================
const blankDraft = () => ({ title: '', type: 'bar', query: { dataset: 'tickets', dims: [], measures: [], filters: [], from: '', to: '', sort_by: '', sort_dir: 'desc', limit: 0 }, opts: { forecast: false, anomalies: false, horizon: 6, totals: false }, w: 6, h: 5 });

async function viewExplore(root) {
  await Promise.all([loadDatasets(), state.projects.length ? null : refreshProjects()]);
  const ex = AN.draft || (AN.draft = blankDraft());
  ex.opts ||= {}; ex.query.filters ||= [];
  const q = ex.query;
  let token = 0;
  const left = el('div', { class: 'panel fieldlist' }), build = el('div', { class: 'panel build' }), canvasBox = el('div', { class: 'canvas', id: 'canvas' }), sqlBox = el('pre', { class: 'hint', style: { whiteSpace: 'pre-wrap', margin: '8px 0 0' } }), insBox = el('div', { class: 'panel insights' });
  root.append(el('div', { class: 'toolbar' }, modeSwitch('insights/explore'), el('span', { class: 'grow' }),
    AN.editing && el('span', { class: 'pill', style: { '--c': 'var(--accent)' } }, 'Editing a dashboard visual'),
    el('button', { class: 'btn ghost', onclick: () => { AN.draft = blankDraft(); AN.editing = null; route(); } }, 'Start over'),
    el('button', { class: 'btn primary', onclick: saveToDashboard }, AN.editing ? 'Update visual' : 'Add to dashboard')),
    el('div', { class: 'an' }, left, el('div', { class: 'grid', style: { minWidth: 0 } }, build, el('div', { class: 'panel' }, canvasBox, el('details', {}, el('summary', { class: 'hint', style: { cursor: 'pointer', marginTop: '10px' } }, 'Show the SQL behind this'), sqlBox)), insBox)));

  const refresh = debounce(() => run(), 180);
  const redraw = () => { buildLeft(); buildBuild(); refresh(); };
  const ds = () => dsOf(q.dataset), fld = n => ds().fields.find(f => f.name === n.split(':')[0]);

  function addField(f) {
    if (f.kind === 'measure') { if (!q.measures.find(m => m.field === f.name)) q.measures.push({ field: f.name, agg: f.calculated ? '' : 'sum' }); }
    else { const n = f.kind === 'date' ? f.name + ':' + (q.dims.length ? 'month' : 'week') : f.name; if (!q.dims.includes(n)) q.dims.push(n); }
    redraw();
  }
  function buildLeft() {
    clear(left).append(el('select', { 'aria-label': 'Dataset', style: { width: '100%' }, onchange: e => { q.dataset = e.target.value; q.dims = []; q.measures = []; q.filters = []; q.sort_by = ''; redraw(); } }, AN.datasets.map(d => el('option', { value: d.id, selected: d.id === q.dataset }, d.label))));
    for (const [kind, title] of [['dimension', 'Group by'], ['date', 'Dates'], ['measure', 'Values']]) {
      left.append(el('div', { class: 'grp' }, title));
      for (const f of ds().fields.filter(x => x.kind === kind)) left.append(el('div', { class: 'f', tabindex: 0, role: 'button', title: f.calculated ? 'Calculated value' : 'Add to visual', onclick: () => addField(f), onkeydown: e => { if (e.key === 'Enter') addField(f); } },
        el('span', { class: 'badge ' + f.kind }, f.kind === 'measure' ? (f.calculated ? 'ƒ' : '#') : f.kind === 'date' ? 'D' : 'A'), f.label));
    }
  }
  const chip = (label, extra, onx) => el('span', { class: 'chip' }, label, extra, el('button', { 'aria-label': 'Remove ' + label, onclick: onx }, icon('x')));
  function buildBuild() {
    const types = el('div', { class: 'types', role: 'group', 'aria-label': 'Visual type' }, Charts.TYPES.map(([t, l]) => el('button', { class: ex.type === t ? 'on' : '', title: l, 'aria-label': l, 'aria-pressed': ex.type === t, onclick: () => { ex.type = t; buildBuild(); refresh(); } }, icon(t))));
    const dimChips = el('div', { class: 'chips' }, q.dims.map((n, i) => { const [name, grain] = n.split(':'), f = fld(n);
      return chip(f ? f.label : name, f && f.kind === 'date' ? el('select', { 'aria-label': 'Date grain', onchange: e => { q.dims[i] = name + ':' + e.target.value; refresh(); } }, GRAINS.map(([g, l]) => el('option', { value: g, selected: g === grain }, l))) : null, () => { q.dims.splice(i, 1); redraw(); }); }), !q.dims.length && el('span', { class: 'hint' }, 'Pick a field on the left to group by'));
    const valChips = el('div', { class: 'chips' }, q.measures.map((m, i) => { const f = fld(m.field);
      return chip(f ? f.label : m.field, f && !f.calculated ? el('select', { 'aria-label': 'Aggregation', onchange: e => { m.agg = e.target.value; refresh(); } }, AGGS.map(([v, l]) => el('option', { value: v, selected: v === (m.agg || 'sum') }, l))) : null, () => { q.measures.splice(i, 1); redraw(); }); }), !q.measures.length && el('span', { class: 'hint' }, 'Pick a value to measure'));
    const filt = el('div', { class: 'chips' }, q.filters.map((fl, i) => el('span', { class: 'chip' },
      el('select', { 'aria-label': 'Filter field', onchange: e => { fl.field = e.target.value; refresh(); } }, ds().fields.map(x => el('option', { value: x.name, selected: x.name === fl.field }, x.label))),
      el('select', { 'aria-label': 'Operator', onchange: e => { fl.op = e.target.value; refresh(); } }, OPS.map(([v, l]) => el('option', { value: v, selected: v === fl.op }, l))),
      el('input', { type: 'text', style: { width: '110px' }, 'aria-label': 'Value', placeholder: 'value, value…', value: (fl.values || []).join(','), onchange: e => { fl.values = e.target.value.split(',').map(s => s.trim()).filter(Boolean); refresh(); } }),
      el('button', { 'aria-label': 'Remove filter', onclick: () => { q.filters.splice(i, 1); buildBuild(); refresh(); } }, icon('x')))),
      el('button', { class: 'btn sm', onclick: () => { q.filters.push({ field: ds().fields[0].name, op: 'eq', values: [] }); buildBuild(); } }, icon('plus'), 'Filter'));
    const sortOpts = [['', 'desc', 'Automatic'], ['dim', 'asc', 'Group A→Z'], ['dim', 'desc', 'Group Z→A'], ...q.measures.flatMap((_, i) => [['m' + i, 'desc', `Value ${i + 1}, high first`], ['m' + i, 'asc', `Value ${i + 1}, low first`]])];
    const opts = el('div', { class: 'row' },
      el('label', { class: 'row tight hint' }, 'From', el('input', { type: 'date', value: q.from || '', onchange: e => { q.from = e.target.value; refresh(); } })),
      el('label', { class: 'row tight hint' }, 'To', el('input', { type: 'date', value: q.to || '', onchange: e => { q.to = e.target.value; refresh(); } })),
      el('label', { class: 'row tight hint' }, 'Sort', el('select', { onchange: e => { const [b, d] = e.target.value.split('|'); q.sort_by = b; q.sort_dir = d; refresh(); } }, sortOpts.map(([b, d, l]) => el('option', { value: b + '|' + d, selected: b === (q.sort_by || '') && (b === '' || d === q.sort_dir) }, l)))),
      el('label', { class: 'row tight hint' }, 'Top', el('input', { type: 'number', min: 0, max: 5000, style: { width: '76px' }, value: q.limit || '', placeholder: 'all', onchange: e => { q.limit = +e.target.value || 0; refresh(); } })));
    clear(build).append(types,
      el('div', { class: 'brow' }, el('label', {}, 'Group by'), dimChips), el('div', { class: 'brow' }, el('label', {}, 'Values'), valChips),
      el('div', { class: 'brow' }, el('label', {}, 'Filters'), filt), opts);
  }
  async function run() {
    const my = ++token;
    if (!q.measures.length && !q.dims.length) { clear(canvasBox).append(el('div', { class: 'empty-viz' }, 'Choose a field on the left to start. Click “Group by” fields for categories and “Values” for numbers.')); drawInsights(null); return; }
    const sq = clone(q); sq.filters = sq.filters.filter(f => f.values && f.values.length);
    try {
      if (!canvasBox.firstChild) clear(canvasBox).append(skeleton(200));
      const wantIns = (ex.type === 'line' || ex.type === 'area') && (ex.opts.forecast || ex.opts.anomalies);
      const [res, ins] = await Promise.all([POST('/api/analytics/query', sq), POST('/api/analytics/insights', { ...sq, horizon: ex.opts.forecast ? ex.opts.horizon || 6 : 6 }).catch(() => null)]);
      if (my !== token) return;
      Charts.render(canvasBox, ex.type, res, { ...ex.opts, forecast: wantIns && ex.opts.forecast ? ins && ins.forecast : null, anomalies: wantIns && ex.opts.anomalies ? ins && ins.anomalies : null });
      sqlBox.textContent = res.sql; drawInsights(ins);
    } catch (e) { if (my === token) { clear(canvasBox).append(el('div', { class: 'empty-viz down' }, e.message)); drawInsights(null); } }
  }
  const check = (label, key, onchange) => el('label', { class: 'row tight', style: { marginRight: '14px' } }, el('input', { type: 'checkbox', checked: !!ex.opts[key], onchange: e => { ex.opts[key] = e.target.checked; onchange && onchange(); refresh(); } }), label);
  function drawInsights(ins) {
    clear(insBox).append(el('div', { class: 'sec-h' }, el('h3', {}, 'What the data says'), el('span', { class: 'grow' }),
      (ex.type === 'line' || ex.type === 'area') && el('span', { class: 'row tight' }, check('Forecast', 'forecast', drawInsights.bind(null, ins)), check('Highlight unusual values', 'anomalies')),
      ex.type === 'table' && check('Totals row', 'totals')));
    if (ex.opts.forecast && (ex.type === 'line' || ex.type === 'area')) insBox.append(el('label', { class: 'row tight hint', style: { marginBottom: '8px' } }, 'Periods ahead', el('input', { type: 'number', min: 1, max: 60, style: { width: '70px' }, value: ex.opts.horizon || 6, onchange: e => { ex.opts.horizon = +e.target.value || 6; refresh(); } })));
    if (ins && ins.narrative) insBox.append(el('ul', {}, ins.narrative.map(s => el('li', {}, s))));
    else insBox.append(el('p', { class: 'muted' }, 'Build a visual to get a written summary, unusual values and a forecast.'));
    if (ins && ins.anomalies && ins.anomalies.length && ex.opts.anomalies) insBox.append(el('div', { class: 'row', style: { marginTop: '8px' } }, ins.anomalies.slice(0, 6).map(a => el('span', { class: 'pill', style: { '--c': a.direction === 'spike' ? 'var(--bad)' : 'var(--s3)' } }, `${a.direction} · ${a.label}: ${fmtNum(a.value)}`))));
  }
  async function saveToDashboard() {
    if (!q.measures.length && !q.dims.length) { toast('Add a field first', true); return; }
    await loadDashboards();
    const clean = () => { const c = clone(ex); c.query.filters = c.query.filters.filter(f => f.values && f.values.length); return c; };
    const defTitle = ex.title || (q.measures.map(m => fld(m.field).label).join(', ') + (q.dims.length ? ' by ' + q.dims.map(n => fld(n).label).join(' and ') : ''));
    modal(AN.editing ? 'Update visual' : 'Add to dashboard', [
      { name: 'title', label: 'Title', value: defTitle, required: true },
      { name: 'dash', label: 'Dashboard', type: 'select', value: AN.editing ? AN.editing.dash : AN.current, options: AN.dashboards.map(d => ({ value: d.id, label: d.name })) },
      { name: 'size', label: 'Size', type: 'select', value: Object.keys(SIZES).find(k => SIZES[k][0] === ex.w) || 'M', options: Object.keys(SIZES).map(k => ({ value: k, label: { S: 'Small', M: 'Medium', L: 'Large', XL: 'Full width' }[k] })) },
    ], async v => {
      const d = AN.dashboards.find(x => x.id === +v.dash), spec = specOf(d), c = clean();
      c.title = v.title; [c.w, c.h] = SIZES[v.size];
      const idx = AN.editing ? spec.visuals.findIndex(x => x.id === AN.editing.id) : -1;
      if (idx >= 0 && AN.editing.dash === d.id) { c.id = AN.editing.id; spec.visuals[idx] = c; } else { c.id = newId(); spec.visuals.push(c); }
      await saveSpec(d, spec); AN.current = d.id; AN.draft = null; AN.editing = null; toast(`Saved to ${d.name}`); location.hash = '#/insights';
    }, { submit: AN.editing ? 'Update' : 'Add' });
  }
  buildLeft(); buildBuild(); drawInsights(null); run();
}
