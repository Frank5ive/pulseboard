'use strict';
// A small, safe Markdown renderer. It builds DOM nodes directly (never innerHTML),
// so pasted text can never inject markup or script. Raw HTML is shown as plain text.
// Supports: headings, paragraphs, bold, italic, strikethrough, `code`, fenced code,
// blockquotes, bullet/numbered/nested lists, task lists, rules, and http(s)/mailto links.
const MD = (() => {
  const SAFE_URL = /^(https?:\/\/|mailto:)/i;
  const INLINE = [
    { re: /`([^`\n]+)`/, make: m => el('code', {}, m[1]) },
    { re: /\[([^\]\n]+)\]\(([^)\s]+)\)/, make: m => SAFE_URL.test(m[2]) ? link(m[2], inline(m[1])) : document.createTextNode(m[0]) },
    { re: /\*\*([^*\n]+?)\*\*|__([^_\n]+?)__/, make: m => el('strong', {}, inline(m[1] || m[2])) },
    { re: /~~([^~\n]+?)~~/, make: m => el('del', {}, inline(m[1])) },
    { re: /\*([^*\s][^*\n]*?)\*|(?<![\w])_([^_\s][^_\n]*?)_(?![\w])/, make: m => el('em', {}, inline(m[1] || m[2])) },
    { re: /https?:\/\/[^\s<>()]+[^\s<>().,;:!?'"]/, make: m => link(m[0], [m[0]]) },
  ];
  function link(href, kids) { return el('a', { href, target: '_blank', rel: 'noopener noreferrer' }, kids); }

  // Turn inline markdown into an array of nodes.
  function inline(text) {
    const out = [];
    let rest = text;
    while (rest) {
      let best = null;
      for (const rule of INLINE) {
        const m = rule.re.exec(rest);
        if (m && (!best || m.index < best.m.index)) best = { m, rule };
      }
      if (!best) { out.push(rest); break; }
      if (best.m.index) out.push(rest.slice(0, best.m.index));
      out.push(best.rule.make(best.m));
      rest = rest.slice(best.m.index + best.m[0].length);
    }
    return out;
  }

  const ITEM = /^(\s*)([-*+]|\d+[.)])\s+(?:\[([ xX])\]\s+)?(.*)$/;

  // Render markdown text to a <div class="md">.
  function render(src) {
    const root = el('div', { class: 'md' });
    const lines = String(src || '').replace(/\r\n?/g, '\n').split('\n');
    let i = 0;
    while (i < lines.length) {
      const line = lines[i];
      if (!line.trim()) { i++; continue; }
      let m;
      if ((m = /^(```|~~~)\s*([\w+-]*)\s*$/.exec(line))) { // fenced code
        const buf = []; i++;
        while (i < lines.length && !lines[i].startsWith(m[1])) buf.push(lines[i++]);
        i++;
        root.append(el('pre', {}, el('code', {}, buf.join('\n'))));
      } else if ((m = /^(#{1,6})\s+(.*?)\s*#*\s*$/.exec(line))) {
        root.append(el('h' + Math.min(6, m[1].length + 2), {}, inline(m[2]))); i++;
      } else if (/^\s*([-*_])(\s*\1){2,}\s*$/.test(line)) {
        root.append(el('hr')); i++;
      } else if (/^\s*>/.test(line)) {
        const buf = [];
        while (i < lines.length && /^\s*>/.test(lines[i])) buf.push(lines[i++].replace(/^\s*>\s?/, ''));
        root.append(el('blockquote', {}, [...render(buf.join('\n')).childNodes]));
      } else if (ITEM.test(line)) {
        const items = [];
        while (i < lines.length && ITEM.test(lines[i])) {
          const g = ITEM.exec(lines[i++]);
          items.push({ indent: g[1].replace(/\t/g, '  ').length, ordered: /\d/.test(g[2]), task: g[3] !== undefined, done: /x/i.test(g[3] || ''), text: g[4] });
        }
        root.append(buildList(items));
      } else { // paragraph: gather until blank line or a block start
        const buf = [line]; i++;
        while (i < lines.length && lines[i].trim() && !/^(#{1,6}\s|```|~~~|\s*>|\s*([-*+]|\d+[.)])\s)/.test(lines[i])) buf.push(lines[i++]);
        const kids = [];
        buf.forEach((l, k) => { if (k) kids.push(el('br')); kids.push(...inline(l.trim())); });
        root.append(el('p', {}, kids));
      }
    }
    return root;
  }

  function buildList(items) {
    const top = el(items[0].ordered ? 'ol' : 'ul');
    const stack = [{ indent: items[0].indent, node: top, lastLi: null }];
    for (const it of items) {
      let cur = stack[stack.length - 1];
      if (it.indent > cur.indent + 1 && cur.lastLi) { // deeper: open a nested list under the previous item
        const node = el(it.ordered ? 'ol' : 'ul');
        cur.lastLi.append(node);
        stack.push(cur = { indent: it.indent, node, lastLi: null });
      } else {
        while (stack.length > 1 && it.indent < cur.indent - 1) { stack.pop(); cur = stack[stack.length - 1]; }
      }
      const li = el('li', { class: it.task ? 'task' + (it.done ? ' done' : '') : null },
        it.task && el('input', { type: 'checkbox', checked: it.done, disabled: true, 'aria-label': it.done ? 'done' : 'not done' }), inline(it.text));
      cur.node.append(li); cur.lastLi = li;
    }
    return top;
  }

  // One-line plain-text preview (for cards): strips markup; prefers the first
  // non-heading line and falls back to a heading when there is nothing else.
  function plain(src) {
    let heading = '';
    for (const raw of String(src || '').split('\n')) {
      const isHead = /^\s*#{1,6}\s/.test(raw);
      const t = raw.replace(/^\s*(#{1,6}|>|[-*+]|\d+[.)])\s+(\[[ xX]\]\s+)?/, '').replace(/```.*/, '')
        .replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1').replace(/[*_~`]/g, '').trim();
      if (!t) continue;
      if (!isHead) return t;
      if (!heading) heading = t;
    }
    return heading;
  }
  // { done, total } for task-list items.
  function tasks(src) {
    let done = 0, total = 0;
    for (const l of String(src || '').split('\n')) { const m = /^\s*(?:[-*+]|\d+[.)])\s+\[([ xX])\]/.exec(l); if (m) { total++; if (m[1] !== ' ') done++; } }
    return { done, total };
  }
  return { render, plain, tasks };
})();
