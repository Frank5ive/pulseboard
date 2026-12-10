'use strict';
// Progressive enhancement for server-rendered pages. Every page works without this
// file; it only makes navigation instant (page swaps), opens forms in dialogs, and
// adds drag-and-drop, the live timer clock, the command palette and shortcuts.
(() => {
  const $ = (s, r = document) => r.querySelector(s);
  const $$ = (s, r = document) => [...r.querySelectorAll(s)];
  const HDR = { 'X-Requested-With': 'pulseboard' };
  const parse = html => new DOMParser().parseFromString(html, 'text/html');
  let navSeq = 0, titleBase = document.title;

  function toast(msg, bad) {
    const t = Object.assign(document.createElement('div'), { className: 'toast' + (bad ? ' bad' : ''), textContent: msg });
    $('#toasts').append(t); setTimeout(() => t.remove(), bad ? 6000 : 3600);
  }
  const busy = on => document.documentElement.classList.toggle('busy', on);

  // ---------- page swap ----------
  function swap(doc, url, push) {
    const apply = () => {
      for (const sel of ['#nav', '#page-title', '#view', '#dock-host', '#toasts']) { const cur = $(sel), next = $(sel, doc); if (cur && next) cur.replaceWith(next); }
      titleBase = doc.title; document.title = titleBase;
      const moved = new URL(url, location.href).pathname !== location.pathname;
      if (push && url !== location.href) history.pushState({}, '', url);
      if (moved) window.scrollTo(0, 0);
      closeModal(); tick();
    };
    document.startViewTransition ? document.startViewTransition(apply) : apply();
  }

  async function show(res, push = true) {
    if (res.status === 204) return;
    if (!(res.headers.get('content-type') || '').includes('text/html')) { toast(res.ok ? 'Done' : 'Something went wrong', !res.ok); return; }
    const doc = parse(await res.text()), form = $('.modal[data-form]', doc);
    if (form) openModalEl(form); else swap(doc, res.url, push);
  }

  async function go(url, opts = {}) {
    const seq = ++navSeq; busy(true);
    try { const res = await fetch(url, { headers: HDR, ...opts }); if (seq === navSeq) await show(res, opts.push !== false); }
    catch { toast('Cannot reach the Pulseboard server.', true); }
    finally { if (seq === navSeq) busy(false); }
  }

  // ---------- dialogs ----------
  function closeModal() { $$('.backdrop[data-dialog]').forEach(b => b.remove()); }
  function openModalEl(m) {
    closeModal();
    const back = Object.assign(document.createElement('div'), { className: 'backdrop' });
    back.dataset.dialog = '1'; back.append(document.importNode(m, true));
    const box = $('.modal', back); box.setAttribute('role', 'dialog'); box.setAttribute('aria-modal', 'true'); box.querySelector('.formpage')?.remove();
    document.body.append(back);
    $$('[data-md]', back).forEach(syncMd);
    ($('[autofocus]', back) || $('input:not([type=hidden]),select,textarea', back))?.focus();
  }
  async function openModal(url) { busy(true); try { await show(await fetch(url, { headers: HDR })); } catch { toast('Cannot reach the Pulseboard server.', true); } finally { busy(false); } }

  // ---------- links ----------
  document.addEventListener('click', e => {
    if (e.target.closest('[data-theme-toggle]')) return toggleTheme();
    const pal = e.target.closest('[data-palette]');
    if (pal) { e.preventDefault(); return openPalette(pal.dataset.palette); }
    if (e.target.closest('[data-cancel]') && $('.backdrop[data-dialog]')) { e.preventDefault(); return closeModal(); }
    $$('details.menu[open]').forEach(d => { if (!d.contains(e.target)) d.open = false; });
    const a = e.target.closest('a[href]');
    if (!a || e.defaultPrevented || e.button || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || a.target || a.hasAttribute('download')) return;
    const u = new URL(a.href, location.href);
    if (u.origin !== location.origin || u.pathname.startsWith('/static/') || u.pathname.startsWith('/api/') || (u.hash && u.pathname === location.pathname && u.search === location.search)) return;
    e.preventDefault(); a.closest('details')?.removeAttribute('open');
    a.hasAttribute('data-modal') ? openModal(a.href) : go(a.href);
  });
  window.addEventListener('popstate', () => go(location.href, { push: false }));

  // ---------- forms ----------
  document.addEventListener('submit', async e => {
    const f = e.target, sub = e.submitter;
    e.preventDefault();
    const msg = sub?.dataset.confirm || f.dataset.confirm;
    if (msg && !confirm(msg)) return;
    const data = new URLSearchParams(new FormData(f));
    if (sub?.name) data.append(sub.name, sub.value);
    if ((f.method || 'get').toLowerCase() === 'get') {
      const q = new URL(f.action, location.href); q.search = data.toString(); return go(q.pathname + q.search);
    }
    busy(true);
    try { await show(await fetch(sub?.hasAttribute('formaction') ? sub.formAction : f.action, { method: 'POST', headers: HDR, body: data })); }
    catch { toast('Cannot reach the Pulseboard server.', true); }
    finally { busy(false); }
  });
  document.addEventListener('change', e => { const f = e.target.closest('form[data-auto]'); if (f) f.requestSubmit(); });

  // ---------- markdown write/preview ----------
  function syncMd(box) { $$('[data-md-tab]', box).forEach(t => t.classList.toggle('on', t.dataset.mdTab === box.dataset.mode)); }
  async function setMd(box, mode) {
    box.dataset.mode = mode; syncMd(box);
    const ta = $('textarea', box);
    if (mode === 'write') return ta.focus();
    const pv = $('.md-preview', box);
    try { const r = await fetch('/md/preview', { method: 'POST', headers: HDR, body: new URLSearchParams({ text: ta.value }) }); pv.replaceChildren(...parse(await r.text()).body.childNodes); }
    catch { pv.textContent = 'Preview unavailable.'; }
  }
  document.addEventListener('click', e => { const t = e.target.closest('[data-md-tab]'); if (t) setMd(t.closest('[data-md]'), t.dataset.mdTab); });
  document.addEventListener('keydown', e => {
    const box = e.target.closest?.('[data-md]');
    if (box && (e.ctrlKey || e.metaKey) && e.key === 'Enter') { e.preventDefault(); setMd(box, 'preview'); }
  });

  // ---------- kanban drag and drop ----------
  let dragged = null;
  const recount = () => $$('.col').forEach(c => { const n = $('h4 span', c); if (n) n.textContent = $$('.tk', c).length; });
  document.addEventListener('dragstart', e => {
    const c = e.target.closest?.('.tk'); if (!c) return;
    dragged = c; c.classList.add('drag'); e.dataTransfer.effectAllowed = 'move'; e.dataTransfer.setData('text/plain', c.dataset.id);
  });
  document.addEventListener('dragend', () => { dragged?.classList.remove('drag'); dragged = null; $$('.col.over').forEach(c => c.classList.remove('over')); });
  document.addEventListener('dragover', e => { const c = e.target.closest?.('.col'); if (c && dragged) { e.preventDefault(); $$('.col.over').forEach(x => x !== c && x.classList.remove('over')); c.classList.add('over'); } });
  document.addEventListener('drop', async e => {
    const col = e.target.closest?.('.col'); if (!col || !dragged) return;
    e.preventDefault(); col.classList.remove('over');
    const card = dragged, from = card.parentNode; if (from === col) return;
    const before = $('.add-row', col); col.insertBefore(card, before); recount(); // optimistic: move now, save in the background
    try {
      const r = await fetch(`/tickets/${card.dataset.id}/status`, { method: 'POST', headers: HDR, body: new URLSearchParams({ status: col.dataset.status }) });
      if (!r.ok) throw new Error(await r.text());
      if (col.dataset.status === 'done') toast('Ticket done');
    } catch (err) { from.insertBefore(card, $('.add-row', from)); recount(); toast(err.message || 'Could not move the ticket.', true); }
  });

  // ---------- live timer clock ----------
  const pad = n => String(n).padStart(2, '0');
  function tick() {
    const d = $('.dock[data-start]');
    if (!d) { document.title = titleBase; return; }
    const s = Math.max(0, Math.round((Date.now() - +d.dataset.start) / 1000));
    const t = `${pad(Math.floor(s / 3600))}:${pad(Math.floor(s % 3600 / 60))}:${pad(s % 60)}`;
    $('.clock', d).textContent = t; document.title = `${t} · ${titleBase}`;
  }
  setInterval(tick, 1000); tick();

  // ---------- theme ----------
  function toggleTheme() {
    const next = document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark';
    document.documentElement.dataset.theme = next;
    try { localStorage.setItem('pb-theme', next); } catch { /* storage blocked */ }
  }

  // ---------- command palette ----------
  async function openPalette(initial = '') {
    if ($('.palette')) return;
    let items;
    try { items = $$('li', parse('<ul>' + await (await fetch('/palette', { headers: HDR })).text() + '</ul>')); } catch { return toast('Cannot reach the Pulseboard server.', true); }
    const input = Object.assign(document.createElement('input'), { type: 'text', value: initial, placeholder: 'Type a command or ticket name…', autocomplete: 'off', spellcheck: false });
    input.setAttribute('aria-label', 'Command');
    const ul = Object.assign(document.createElement('ul'), { role: 'listbox' }); ul.append(...items.map(li => document.importNode(li, true)));
    const empty = Object.assign(document.createElement('li'), { className: 'muted', textContent: 'No matches', hidden: true }); ul.append(empty);
    const back = Object.assign(document.createElement('div'), { className: 'backdrop' }); back.style.placeItems = 'start center';
    const box = Object.assign(document.createElement('div'), { className: 'palette' }); box.setAttribute('role', 'dialog'); box.append(input, ul); back.append(box);
    let shown = [], sel = 0;
    const close = () => { back.remove(); document.removeEventListener('keydown', key, true); };
    const draw = () => {
      const words = input.value.toLowerCase().split(/\s+/).filter(Boolean);
      shown = [...ul.children].filter(li => li !== empty && words.every(w => li.dataset.text.toLowerCase().includes(w)));
      [...ul.children].forEach(li => { li.hidden = li === empty ? shown.length > 0 : !shown.slice(0, 40).includes(li); li.classList.remove('sel'); });
      sel = Math.min(sel, Math.max(0, shown.length - 1)); shown[sel]?.classList.add('sel'); shown[sel]?.scrollIntoView({ block: 'nearest' });
    };
    const run = li => {
      close();
      if (li.dataset.post) return go(li.dataset.post, { method: 'POST', headers: { ...HDR, 'Content-Type': 'application/x-www-form-urlencoded' }, body: (li.dataset.fields || '') + `${li.dataset.fields ? '&' : ''}next=${encodeURIComponent(location.pathname + location.search)}` });
      if (li.dataset.href === '#theme') return toggleTheme();
      const href = li.dataset.href + (li.hasAttribute('data-modal') && !li.dataset.href.includes('?') ? '?next=' + encodeURIComponent(location.pathname + location.search) : '');
      li.hasAttribute('data-modal') ? openModal(href) : go(href);
    };
    function key(e) {
      if (e.key === 'Escape') { e.preventDefault(); close(); }
      else if (e.key === 'ArrowDown') { e.preventDefault(); sel = Math.min(shown.length - 1, sel + 1); draw(); }
      else if (e.key === 'ArrowUp') { e.preventDefault(); sel = Math.max(0, sel - 1); draw(); }
      else if (e.key === 'Enter' && shown[sel]) { e.preventDefault(); run(shown[sel]); }
    }
    input.addEventListener('input', () => { sel = 0; draw(); });
    ul.addEventListener('click', e => { const li = e.target.closest('li[data-text]'); if (li) run(li); });
    ul.addEventListener('mousemove', e => { const li = e.target.closest('li[data-text]'); if (li && shown[sel] !== li) { sel = shown.indexOf(li); draw(); } });
    back.addEventListener('mousedown', e => { if (e.target === back) close(); });
    document.addEventListener('keydown', key, true);
    document.body.append(back); draw(); input.focus(); input.setSelectionRange(input.value.length, input.value.length);
  }

  // ---------- keyboard shortcuts ----------
  document.addEventListener('keydown', e => {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') { e.preventDefault(); const p = $('.palette'); return p ? p.parentNode.remove() : openPalette(''); }
    if (e.key === 'Escape') { if ($('.backdrop[data-dialog]')) closeModal(); return; }
    if (e.ctrlKey || e.metaKey || e.altKey || $('.backdrop')) return;
    const tag = (e.target.tagName || '').toLowerCase();
    if (['input', 'textarea', 'select'].includes(tag) || e.target.isContentEditable) return;
    const pages = { 1: '/today', 2: '/projects', 3: '/tickets', 4: '/plan', 5: '/time', 6: '/insights' };
    if (pages[e.key]) go(pages[e.key]);
    else if (e.key === 'n') { e.preventDefault(); openModal('/tickets/new?next=' + encodeURIComponent(location.pathname + location.search)); }
    else if (e.key === 't') { e.preventDefault(); $('.dock[data-start]') ? $('.dock form button').click() : openPalette('start timer '); }
    else if (e.key === '/') { e.preventDefault(); const s = $('#ticket-search'); s ? s.focus() : openPalette(''); }
  });
})();
