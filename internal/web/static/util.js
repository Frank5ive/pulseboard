'use strict';
// DOM + fetch helpers. All dynamic text goes through text nodes (never innerHTML);
// the only innerHTML below is the static icon table.

function el(tag, props, ...kids) {
  const n = document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (v == null || v === false) continue;
    if (k === 'class') n.className = v;
    else if (k === 'style' && typeof v === 'object') {
      for (const [sk, sv] of Object.entries(v)) { if (sk.startsWith('--')) n.style.setProperty(sk, sv); else n.style[sk] = sv; }
    } else if (k.startsWith('on') && typeof v === 'function') n.addEventListener(k.slice(2), v);
    else if (k === 'value') n.value = v;
    else if (k === 'checked' || k === 'selected' || k === 'disabled' || k === 'hidden') n[k] = !!v;
    else n.setAttribute(k, v === true ? '' : v);
  }
  add(n, kids);
  return n;
}
function add(n, kids) {
  for (const k of kids.flat(Infinity)) {
    if (k == null || k === false) continue;
    n.append(k instanceof Node ? k : document.createTextNode(String(k)));
  }
  return n;
}
const clear = n => { while (n.firstChild) n.removeChild(n.firstChild); return n; };
const $ = (s, root = document) => root.querySelector(s);
const $$ = (s, root = document) => [...root.querySelectorAll(s)];
const debounce = (fn, ms) => { let t; return (...a) => { clearTimeout(t); t = setTimeout(() => fn(...a), ms); }; };

// ---- icons (24px grid, stroke) ----
const ICONS = {
  today: '<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3.5 2"/>',
  projects: '<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>',
  tickets: '<rect x="4" y="4" width="16" height="16" rx="4"/><path d="M8.5 12.5l2.5 2.5 4.5-5.5"/>',
  plan: '<rect x="3" y="5" width="18" height="16" rx="4"/><path d="M3 10h18M8 3v4M16 3v4"/>',
  time: '<circle cx="12" cy="13.5" r="7.5"/><path d="M12 9.5v4l2.5 1.5M9.5 2.5h5"/>',
  insights: '<path d="M4 20V11M10 20V4M16 20v-8M21 20H3"/>',
  search: '<circle cx="11" cy="11" r="7"/><path d="M20 20l-3.5-3.5"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  play: '<path d="M8 5.5v13l11-6.5z" fill="currentColor"/>',
  stop: '<rect x="6.5" y="6.5" width="11" height="11" rx="2.5" fill="currentColor"/>',
  moon: '<path d="M20 14.5A8 8 0 0 1 9.5 4 8 8 0 1 0 20 14.5z"/>',
  sun: '<circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M2 12h2M20 12h2M5 5l1.5 1.5M17.5 17.5L19 19M5 19l1.5-1.5M17.5 6.5L19 5"/>',
  x: '<path d="M6 6l12 12M18 6L6 18"/>',
  edit: '<path d="M4 20h4L19.5 8.5a2 2 0 0 0 0-3l-1-1a2 2 0 0 0-3 0L4 16z"/>',
  more: '<circle cx="5" cy="12" r="1.2" fill="currentColor"/><circle cx="12" cy="12" r="1.2" fill="currentColor"/><circle cx="19" cy="12" r="1.2" fill="currentColor"/>',
  left: '<path d="M15 5l-7 7 7 7"/>', right: '<path d="M9 5l7 7-7 7"/>', up: '<path d="M5 15l7-7 7 7"/>', down: '<path d="M5 9l7 7 7-7"/>',
  board: '<rect x="3" y="4" width="5" height="16" rx="1.5"/><rect x="10" y="4" width="5" height="10" rx="1.5"/><rect x="17" y="4" width="4" height="13" rx="1.5"/>',
  list: '<path d="M8 6h12M8 12h12M8 18h12M4 6h.01M4 12h.01M4 18h.01"/>',
  trash: '<path d="M4 7h16M10 11v6M14 11v6M6 7l1 12a2 2 0 0 0 2 2h6a2 2 0 0 0 2-2l1-12M9 7V4h6v3"/>',
  open: '<path d="M14 4h6v6M20 4l-9 9M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5"/>',
  filter: '<path d="M4 5h16l-6 8v6l-4-2v-4z"/>',
  // chart types
  kpi: '<path d="M5 9l2-2v10M12 8.5h4a2 2 0 0 1 0 4h-3a2 2 0 0 0 0 4h4"/>',
  gauge: '<path d="M4 17a8 8 0 0 1 16 0"/><path d="M12 17l4-5"/>',
  bar: '<path d="M6 20v-8M12 20V5M18 20v-11"/>',
  hbar: '<path d="M4 6h10M4 12h16M4 18h7"/>',
  stacked: '<rect x="5" y="4" width="5" height="16" rx="1"/><rect x="14" y="9" width="5" height="11" rx="1"/><path d="M5 12h5M14 15h5"/>',
  line: '<path d="M3 17l5-6 4 3 8-9"/>',
  area: '<path d="M3 18l5-7 4 3 8-8v12z" fill="currentColor" fill-opacity=".18"/><path d="M3 18l5-7 4 3 8-8"/>',
  combo: '<path d="M6 20v-7M12 20v-5M18 20v-9"/><path d="M4 8l5-3 5 3 6-4"/>',
  pie: '<circle cx="12" cy="12" r="8.5"/><path d="M12 12V3.5M12 12l7 4.5"/>',
  donut: '<circle cx="12" cy="12" r="8.5"/><circle cx="12" cy="12" r="3.5"/>',
  scatter: '<circle cx="7" cy="16" r="1.6"/><circle cx="12" cy="9" r="1.6"/><circle cx="17" cy="14" r="1.6"/><circle cx="18" cy="6" r="1.6"/><path d="M3 3v18h18" opacity=".5"/>',
  heatmap: '<rect x="4" y="4" width="7" height="7" rx="1.5"/><rect x="13" y="4" width="7" height="7" rx="1.5" fill="currentColor" fill-opacity=".3"/><rect x="4" y="13" width="7" height="7" rx="1.5" fill="currentColor" fill-opacity=".3"/><rect x="13" y="13" width="7" height="7" rx="1.5" fill="currentColor" fill-opacity=".6"/>',
  treemap: '<rect x="3" y="4" width="11" height="16" rx="1.5"/><rect x="16" y="4" width="5" height="7" rx="1.5"/><rect x="16" y="13" width="5" height="7" rx="1.5"/>',
  funnel: '<path d="M3 5h18l-5 6v8l-4-2v-6z"/>',
  table: '<rect x="3" y="4" width="18" height="16" rx="3"/><path d="M3 10h18M9 10v10"/>',
  pivot: '<rect x="3" y="4" width="18" height="16" rx="3"/><path d="M3 10h18M9 4v16"/><path d="M12 14h6" opacity=".6"/>',
};
function icon(name, cls = '') {
  const s = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  s.setAttribute('viewBox', '0 0 24 24'); s.setAttribute('class', 'i ' + cls); s.setAttribute('aria-hidden', 'true');
  s.innerHTML = ICONS[name] || ''; // static table above — never user data
  return s;
}

// ---- fetch ----
async function api(method, url, body) {
  const res = await fetch(url, {
    method,
    headers: body !== undefined ? { 'Content-Type': 'application/json' } : {},
    body: body !== undefined ? JSON.stringify(body) : undefined,
  });
  if (res.status === 204) return null;
  let data = null;
  try { data = await res.json(); } catch { /* empty */ }
  if (!res.ok) throw new Error((data && data.error) || res.statusText);
  return data;
}
const GET = u => api('GET', u), POST = (u, b) => api('POST', u, b ?? {}), PUT = (u, b) => api('PUT', u, b), DEL = u => api('DELETE', u);

function toast(msg, bad) {
  const t = el('div', { class: 'toast' + (bad ? ' bad' : '') }, msg);
  $('#toasts').append(t);
  setTimeout(() => { t.style.transition = 'opacity .25s'; t.style.opacity = 0; setTimeout(() => t.remove(), 260); }, bad ? 5000 : 2200);
}

// ---- formatting ----
const pad = n => String(n).padStart(2, '0');
const ymd = d => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
const ymdhm = d => `${ymd(d)}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
const parseTS = s => s ? new Date(s.replace(' ', 'T')) : null;
function fmtDur(sec) {
  sec = Math.max(0, Math.round(sec));
  const h = Math.floor(sec / 3600), m = Math.floor(sec % 3600 / 60), s = sec % 60;
  return h ? (m ? `${h}h ${pad(m)}m` : `${h}h`) : m ? `${m}m` : `${s}s`;
}
const fmtClock = sec => { sec = Math.max(0, Math.round(sec)); return `${pad(Math.floor(sec / 3600))}:${pad(Math.floor(sec % 3600 / 60))}:${pad(sec % 60)}`; };
function fmtNum(v, format) {
  if (v == null || v === '') return '–';
  if (typeof v !== 'number') return String(v);
  if (format === 'percent') return +v.toFixed(1) + '%';
  if (format === 'hours') return +v.toFixed(1) + ' h';
  return Math.abs(v) >= 1000 ? v.toLocaleString(undefined, { maximumFractionDigits: 1 }) : String(+v.toFixed(2));
}
function fmtShort(ts) {
  const d = parseTS(ts);
  return d ? d.toLocaleString(undefined, { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' }) : '';
}
function relDay(ts) { // "today", "tomorrow", "3d late", "in 4d"
  const d = parseTS(ts); if (!d) return '';
  const t0 = new Date(); t0.setHours(0, 0, 0, 0);
  const d0 = new Date(d); d0.setHours(0, 0, 0, 0);
  const n = Math.round((d0 - t0) / 864e5);
  return n === 0 ? 'today' : n === 1 ? 'tomorrow' : n === -1 ? 'yesterday' : n > 0 ? `in ${n}d` : `${-n}d ago`;
}

// ---- modal / bottom sheet ----
let modalClose = null;
function modal(title, fields, onSubmit, opts = {}) {
  const prevFocus = document.activeElement;
  const form = el('form', { class: 'form', novalidate: false });
  const inputs = {};
  for (const f of fields) {
    if (f.type === 'markdown') { const m = markdownField(f); inputs[f.name] = m.input; form.append(m.node); continue; }
    let input;
    if (f.type === 'select') input = el('select', {}, f.options.map(o => el('option', { value: o.value, selected: String(o.value) === String(f.value) }, o.label)));
    else if (f.type === 'textarea') input = el('textarea', { rows: 3, value: f.value ?? '' });
    else input = el('input', { type: f.type || 'text', value: f.value ?? '', step: f.step, min: f.min, max: f.max, placeholder: f.placeholder });
    if (f.required) input.required = true;
    inputs[f.name] = input;
    form.append(el('label', { class: 'field' + (f.half ? ' half' : '') }, f.label, input));
  }
  const err = el('div', { class: 'form-err', role: 'alert' });
  const close = () => { back.remove(); modalClose = null; document.removeEventListener('keydown', onKey); if (prevFocus && prevFocus.focus) prevFocus.focus(); };
  const onKey = e => { if (e.key === 'Escape') close(); };
  document.addEventListener('keydown', onKey);
  const submitBtn = el('button', { type: 'submit', class: 'btn primary' }, opts.submit || 'Save');
  form.append(err, el('div', { class: 'form-actions' },
    opts.onDelete && el('button', { type: 'button', class: 'btn danger', onclick: async () => { if (confirm(opts.confirmText || 'Delete this? This cannot be undone.')) { try { await opts.onDelete(); close(); } catch (e) { err.textContent = e.message; } } } }, icon('trash'), 'Delete'),
    el('span', { class: 'grow' }), el('button', { type: 'button', class: 'btn ghost', onclick: close }, 'Cancel'), submitBtn));
  form.addEventListener('submit', async e => {
    e.preventDefault();
    const vals = {}; for (const f of fields) vals[f.name] = inputs[f.name].value;
    submitBtn.disabled = true;
    try { await onSubmit(vals); close(); } catch (ex) { err.textContent = ex.message; submitBtn.disabled = false; }
  });
  const back = el('div', { class: 'backdrop', onmousedown: e => { if (e.target === back) close(); } },
    el('div', { class: 'modal' + (opts.wide ? ' wide' : ''), role: 'dialog', 'aria-modal': 'true', 'aria-label': title }, el('h2', {}, title), form));
  document.body.append(back);
  modalClose = close;
  const first = form.querySelector('input:not([type=color]),select,textarea'); if (first) first.focus();
  return close;
}

// ---- popover anchored to an element ----
function popover(anchor, items) {
  document.querySelectorAll('.pop').forEach(p => p.remove());
  const r = anchor.getBoundingClientRect();
  const p = el('div', { class: 'pop', role: 'menu' }, items.map(it => it.sep ? el('hr', { style: { border: 0, borderTop: '1px solid var(--line-2)', margin: '4px 0' } }) :
    el('button', { role: 'menuitem', onclick: () => { p.remove(); it.run(); } }, it.icon && icon(it.icon), it.label)));
  document.body.append(p);
  const w = p.offsetWidth;
  p.style.left = Math.max(8, Math.min(r.left + scrollX, innerWidth - w - 8)) + 'px';
  p.style.top = (r.bottom + scrollY + 6) + 'px';
  const off = e => { if (!p.contains(e.target)) { p.remove(); document.removeEventListener('mousedown', off, true); } };
  setTimeout(() => document.addEventListener('mousedown', off, true));
  return p;
}

// ---- tooltip ----
function tip(node, textFn) {
  const t = () => $('#tip');
  node.addEventListener('mouseenter', () => { const x = t(); x.textContent = typeof textFn === 'function' ? textFn() : textFn; x.hidden = false; });
  node.addEventListener('mousemove', e => { const x = t(); x.style.left = Math.min(e.clientX + 14, innerWidth - x.offsetWidth - 8) + 'px'; x.style.top = Math.min(e.clientY + 16, innerHeight - x.offsetHeight - 8) + 'px'; });
  node.addEventListener('mouseleave', () => { t().hidden = true; });
}
const skeleton = (h = 120) => el('div', { class: 'skel', style: { height: h + 'px' } });
const emptyState = (msg, action) => el('div', { class: 'empty' }, el('div', {}, msg), action);

// Write/Preview markdown editor used by modal() for fields of type 'markdown'.
function markdownField(f) {
  const ta = el('textarea', { rows: 9, value: f.value ?? '', placeholder: f.placeholder || 'Describe the work. Markdown works: **bold**, - lists, - [ ] checklists, `code`', 'aria-label': f.label, spellcheck: 'true' });
  const preview = el('div', { class: 'md-preview', hidden: true });
  const wrap = el('div', { class: 'field mdf' });
  const draw = mode => {
    const prev = mode === 'preview';
    ta.hidden = prev; preview.hidden = !prev;
    if (prev) { clear(preview); const r = MD.render(ta.value); preview.append(ta.value.trim() ? r : el('p', { class: 'muted' }, 'Nothing to preview yet.')); }
    tabs.querySelectorAll('button').forEach(b => { b.classList.toggle('on', b.dataset.m === mode); b.setAttribute('aria-pressed', b.dataset.m === mode); });
    if (!prev) ta.focus();
  };
  const tabs = el('div', { class: 'seg' },
    el('button', { type: 'button', 'data-m': 'write', onclick: () => draw('write') }, 'Write'),
    el('button', { type: 'button', 'data-m': 'preview', onclick: () => draw('preview') }, 'Preview'));
  ta.addEventListener('keydown', e => { // Ctrl/Cmd+Enter flips to preview; Tab keeps its normal focus behavior
    if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') { e.preventDefault(); draw('preview'); }
  });
  wrap.append(el('div', { class: 'row', style: { justifyContent: 'space-between' } }, f.label, tabs), ta, preview, el('span', { class: 'hint' }, 'Markdown supported. Ctrl+Enter previews.'));
  const hasText = !!(f.value || '').trim();
  setTimeout(() => draw(hasText ? 'preview' : 'write'));
  return { node: wrap, input: ta };
}
