'use strict';
// Dependency-free SVG/HTML charts. Charts.render(container, type, result, opts)
// result = {columns:[{name,label,kind,format}], rows:[[...]]} from /api/analytics/query.
const Charts = (() => {
  const PAL = ['var(--s1)', 'var(--s2)', 'var(--s3)', 'var(--s4)', 'var(--s5)', 'var(--s6)', 'var(--s7)', 'var(--s8)'];
  const NS = 'http://www.w3.org/2000/svg';
  const S = (tag, attrs = {}, ...kids) => {
    const n = document.createElementNS(NS, tag);
    for (const [k, v] of Object.entries(attrs)) if (v != null) n.setAttribute(k, v);
    for (const k of kids.flat()) if (k != null) n.append(k instanceof Node ? k : document.createTextNode(String(k)));
    return n;
  };
  const color = i => PAL[i % PAL.length];
  const trunc = (s, n) => { s = String(s ?? ''); return s.length > n ? s.slice(0, n - 1) + '…' : s; };

  // Build {cats, series:[{name,values,fmt}]} from a result.
  function shape(res) {
    const cols = res.columns, nd = cols.filter(c => c.kind !== 'measure').length, ms = cols.slice(nd);
    const rows = res.rows;
    if (nd === 2 && ms.length >= 1) {
      const cats = [], sers = [];
      for (const r of rows) { if (!cats.includes(String(r[0]))) cats.push(String(r[0])); if (!sers.includes(String(r[1]))) sers.push(String(r[1])); }
      if (cols[1].kind === 'date') { // hours/dates sort chronologically; weekdays keep SQL's Mon..Sun order
        const WD = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'];
        sers.sort((a, b) => WD.includes(a) && WD.includes(b) ? WD.indexOf(a) - WD.indexOf(b) : a.localeCompare(b));
      }
      const series = sers.map(s => ({ name: s, fmt: ms[0].format, values: cats.map(c => { const r = rows.find(x => String(x[0]) === c && String(x[1]) === s); return r ? (r[2] ?? 0) : 0; }) }));
      return { cats, series, nd, ms, dateX: cols[0].kind === 'date' };
    }
    const cats = nd === 0 ? ['Total'] : rows.map(r => String(r[0]));
    const series = ms.map((m, i) => ({ name: m.label, fmt: m.format, values: rows.map(r => r[nd + i] ?? 0) }));
    return { cats, series, nd, ms, dateX: nd > 0 && cols[0].kind === 'date' };
  }

  function niceMax(v) {
    if (v <= 0) return 1;
    const p = Math.pow(10, Math.floor(Math.log10(v))), f = v / p;
    return (f <= 1 ? 1 : f <= 2 ? 2 : f <= 2.5 ? 2.5 : f <= 5 ? 5 : 10) * p;
  }
  const ticks = (max, n = 5) => Array.from({ length: n + 1 }, (_, i) => max * i / n);
  const tfmt = (v, f) => fmtNum(Math.abs(v) >= 100 ? Math.round(v) : v, f);

  function frame(box) {
    const w = Math.max(280, box.clientWidth || 600), h = Math.max(160, box.clientHeight || 300);
    const svg = S('svg', { viewBox: `0 0 ${w} ${h}`, width: '100%', height: '100%', role: 'img' });
    return { svg, w, h };
  }
  function legend(svg, names, w) {
    if (names.length < 2) return 0;
    let x = 6; const g = S('g');
    names.slice(0, 8).forEach((n, i) => {
      g.append(S('rect', { x, y: 4, width: 9, height: 9, rx: 2, fill: color(i) }), S('text', { x: x + 13, y: 12 }, trunc(n, 16)));
      x += 26 + Math.min(16, n.length) * 6;
    });
    svg.append(g);
    return 20;
  }

  // ---------- cartesian: bar / hbar / stacked / line / area / combo ----------
  function cartesian(box, res, type, o) {
    const d = shape(res);
    if (!d.cats.length || !d.series.length) return empty(box);
    let cats = d.cats.slice();
    const series = d.series;
    const fc = (type === 'line' || type === 'area') && o.forecast && o.forecast.length && series.length === 1 ? o.forecast : [];
    // When the newest bucket is still in progress the forecast begins at it.
    const overlap = fc.length > 0 && fc[0].label === cats[cats.length - 1];
    if (fc.length) cats = cats.concat(fc.slice(overlap ? 1 : 0).map(p => p.label));
    const { svg, w, h } = frame(box);
    const horiz = type === 'hbar';
    const top = 6 + legend(svg, series.length > 1 ? series.map(s => s.name) : [], w);
    const stacked = type === 'stacked';
    const secondary = type === 'combo' && series.length > 1;
    const sumAt = i => series.reduce((a, s) => a + Math.max(0, s.values[i] || 0), 0);
    const allVals = stacked ? cats.map((_, i) => sumAt(i)) : series.flatMap((s, si) => secondary && si > 0 ? [] : s.values);
    let max = Math.max(...allVals, ...fc.map(p => p.upper), 0);
    let min = Math.min(0, ...allVals);
    max = niceMax(max); if (min < 0) min = -niceMax(-min);
    const fmt = series[0].fmt;
    const nAct = series[0].values.length, partial = !!res.partial && nAct > 1 && d.nd === 1;
    const longest = horiz ? Math.min(150, Math.max(...cats.map(c => String(c).length)) * 6.2 + 8) : 0;
    const L = horiz ? longest : 46, R = secondary ? 46 : (horiz ? 26 : 10), B = horiz ? 22 : (cats.length > 8 ? 52 : 26);
    const pw = w - L - R, ph = h - top - B;
    const yScale = v => top + ph - (v - min) / (max - min) * ph;
    const xScale = v => L + (v - min) / (max - min) * pw;
    const band = (horiz ? ph : pw) / cats.length;

    const grid = ticks(max - min, 5).map(t => t + min);
    for (const t of grid) {
      if (horiz) { const x = xScale(t); svg.append(S('line', { x1: x, x2: x, y1: top, y2: top + ph, class: 'axis' }), S('text', { x, y: h - 6, 'text-anchor': 'middle' }, tfmt(t, fmt))); }
      else { const y = yScale(t); svg.append(S('line', { x1: L, x2: L + pw, y1: y, y2: y, class: 'axis' }), S('text', { x: L - 6, y: y + 4, 'text-anchor': 'end' }, tfmt(t, fmt))); }
    }
    let sMax = 0;
    if (secondary) {
      sMax = niceMax(Math.max(...series[1].values, 0));
      ticks(sMax, 5).forEach(t => svg.append(S('text', { x: w - R + 6, y: top + ph - t / sMax * ph + 4 }, tfmt(t, series[1].fmt))));
    }
    // labels
    const every = Math.ceil(cats.length / (horiz ? Math.floor(ph / 14) : Math.floor(pw / (cats.length > 8 ? 34 : 60))));
    cats.forEach((c, i) => {
      if (i % Math.max(1, every) !== 0) return;
      if (horiz) svg.append(S('text', { x: L - 6, y: top + band * (i + .5) + 4, 'text-anchor': 'end' }, trunc(c, 22)));
      else {
        const x = L + band * (i + .5), y = top + ph + 14;
        const rot = cats.length > 8;
        svg.append(S('text', { x, y, 'text-anchor': rot ? 'end' : 'middle', transform: rot ? `rotate(-40 ${x} ${y})` : null }, trunc(c, 14)));
      }
    });

    const nBars = stacked ? 1 : (type === 'bar' || type === 'hbar' ? series.length : (type === 'combo' ? 1 : 0));
    const bw = nBars ? Math.max(2, band * .78 / nBars) : 0;
    const tipTxt = (ci, si) => `${cats[ci]}\n${series[si].name}: ${fmtNum(series[si].values[ci], series[si].fmt)}`;
    const drawBar = (ci, si, v, base, tooltipSi) => {
      const off = stacked ? band * .11 : band * .11 + bw * (type === 'combo' ? 0 : si);
      let r;
      if (horiz) {
        const y = top + band * ci + off, x0 = xScale(base), x1 = xScale(base + v);
        r = S('rect', { x: Math.min(x0, x1), y, width: Math.abs(x1 - x0), height: bw, fill: color(si), rx: 3, class: 'gh' });
      } else {
        const x = L + band * ci + off, y0 = yScale(base), y1 = yScale(base + v);
        r = S('rect', { x, y: Math.min(y0, y1), width: bw, height: Math.abs(y1 - y0), fill: color(si), rx: 3, class: 'g' });
      }
      if (partial && ci === nAct - 1) r.setAttribute('opacity', '.45');
      tip(r, () => tipTxt(ci, tooltipSi) + (partial && ci === nAct - 1 ? '\n(period still in progress)' : '')); svg.append(r);
    };
    if (type === 'bar' || type === 'hbar') series.forEach((s, si) => s.values.forEach((v, ci) => drawBar(ci, si, v, 0, si)));
    else if (stacked) cats.forEach((_, ci) => { let base = 0; series.forEach((s, si) => { const v = Math.max(0, s.values[ci] || 0); if (v) drawBar(ci, si, v, base, si); base += v; }); });
    else if (type === 'combo') series[0].values.forEach((v, ci) => drawBar(ci, 0, v, 0, 0));

    const lineSeries = type === 'line' || type === 'area' ? series.map((s, i) => [s, i]) : (secondary ? series.slice(1).map((s, i) => [s, i + 1]) : []);
    for (const [s, si] of lineSeries) {
      const sc = v => secondary ? top + ph - v / sMax * ph : yScale(v);
      const pts = s.values.map((v, i) => [L + band * (i + .5), sc(v)]);
      if (type === 'area') svg.append(S('path', { d: `M${pts[0][0]},${yScale(0)} ` + pts.map(p => `L${p[0]},${p[1]}`).join(' ') + ` L${pts[pts.length - 1][0]},${yScale(0)}Z`, fill: color(si), opacity: .18 }));
      const solid = partial ? pts.slice(0, -1) : pts;
      svg.append(S('path', { d: solid.map((p, i) => (i ? 'L' : 'M') + p[0] + ',' + p[1]).join(' '), fill: 'none', stroke: color(si), 'stroke-width': 2.4, 'stroke-linejoin': 'round', 'stroke-linecap': 'round', class: 'draw' }));
      if (partial) svg.append(S('path', { d: `M${pts[nAct - 2][0]},${pts[nAct - 2][1]} L${pts[nAct - 1][0]},${pts[nAct - 1][1]}`, fill: 'none', stroke: color(si), 'stroke-width': 2, 'stroke-dasharray': '2 3', opacity: .7 }));
      const anomalies = new Set((o.anomalies || []).map(a => a.index));
      pts.forEach((p, i) => {
        const isA = anomalies.has(i) && lineSeries.length === 1;
        if (pts.length > 60 && !isA) return;
        const open = partial && i === nAct - 1;
        const c = S('circle', { cx: p[0], cy: p[1], r: isA ? 5 : 3, fill: open ? 'var(--panel)' : isA ? 'var(--bad)' : color(si), stroke: open ? color(si) : 'var(--panel)', 'stroke-width': open ? 1.5 : 1 });
        tip(c, () => tipTxt(i, si) + (isA ? '\nUnusual value' : '') + (open ? '\n(period still in progress)' : '')); svg.append(c);
      });
      if (fc.length && lineSeries.length === 1) {
        const n0 = s.values.length - 1 - (overlap ? 1 : 0), start = pts[n0];
        const fp = fc.map((p, i) => [L + band * (n0 + 1 + i + .5), yScale(p.value), yScale(p.upper), yScale(p.lower)]);
        svg.append(S('path', { d: `M${start[0]},${start[1]} ` + fp.map(p => `L${p[0]},${p[2]}`).join(' ') + ' ' + fp.slice().reverse().map(p => `L${p[0]},${p[3]}`).join(' ') + 'Z', fill: color(si), opacity: .14 }));
        svg.append(S('path', { d: `M${start[0]},${start[1]} ` + fp.map(p => `L${p[0]},${p[1]}`).join(' '), fill: 'none', stroke: color(si), 'stroke-width': 2, 'stroke-dasharray': '5 4' }));
        fp.forEach((p, i) => { const c = S('circle', { cx: p[0], cy: p[1], r: 3, fill: 'var(--panel)', stroke: color(si), 'stroke-width': 1.5 }); tip(c, () => `${fc[i].label}\nForecast: ${fmtNum(fc[i].value, fmt)}\nRange: ${fmtNum(fc[i].lower, fmt)} – ${fmtNum(fc[i].upper, fmt)}`); svg.append(c); });
      }
    }
    box.append(svg);
    svg.querySelectorAll('path.draw').forEach(pt => pt.style.setProperty('--len', Math.ceil(pt.getTotalLength()) + 2));
  }

  // ---------- pie / donut ----------
  function pie(box, res, donut) {
    const d = shape(res); if (!d.cats.length) return empty(box);
    const vals = d.series[0].values.map(v => Math.max(0, +v || 0)), total = vals.reduce((a, b) => a + b, 0);
    if (!total) return empty(box);
    const { svg, w, h } = frame(box);
    const r = Math.min(h / 2 - 8, w * .32), cx = Math.max(r + 8, w * .35), cy = h / 2;
    let a0 = -Math.PI / 2;
    vals.forEach((v, i) => {
      const a1 = a0 + v / total * Math.PI * 2, large = a1 - a0 > Math.PI ? 1 : 0;
      const p = (rad, a) => [cx + rad * Math.cos(a), cy + rad * Math.sin(a)];
      const ri = donut ? r * .58 : 0;
      let path;
      if (vals.length === 1 || v === total) path = `M${cx - r},${cy} a${r},${r} 0 1,0 ${2 * r},0 a${r},${r} 0 1,0 ${-2 * r},0`;
      else {
        const [x0, y0] = p(r, a0), [x1, y1] = p(r, a1), [x2, y2] = p(ri, a1), [x3, y3] = p(ri, a0);
        path = `M${x0},${y0} A${r},${r} 0 ${large} 1 ${x1},${y1} ` + (donut ? `L${x2},${y2} A${ri},${ri} 0 ${large} 0 ${x3},${y3}Z` : `L${cx},${cy}Z`);
      }
      const s = S('path', { d: path, fill: color(i), stroke: 'var(--panel)', 'stroke-width': 1.5, 'fill-rule': 'evenodd' });
      tip(s, () => `${d.cats[i]}\n${fmtNum(v, d.series[0].fmt)} (${(v / total * 100).toFixed(1)}%)`);
      svg.append(s); a0 = a1;
    });
    if (donut) svg.append(S('text', { x: cx, y: cy - 2, 'text-anchor': 'middle', class: 'lbl', style: 'font-size:20px;font-weight:700' }, fmtNum(total, d.series[0].fmt)), S('text', { x: cx, y: cy + 16, 'text-anchor': 'middle' }, 'total'));
    const lx = cx + r + 24; let y = Math.max(16, cy - Math.min(d.cats.length, 10) * 10);
    d.cats.slice(0, 10).forEach((c, i) => {
      svg.append(S('rect', { x: lx, y: y - 9, width: 10, height: 10, rx: 2, fill: color(i) }), S('text', { x: lx + 15, y, class: 'lbl' }, `${trunc(c, 18)}  ${(vals[i] / total * 100).toFixed(0)}%`)); y += 20;
    });
    box.append(svg);
  }

  // ---------- gauge ----------
  function gauge(box, res, o) {
    const nd = res.columns.filter(c => c.kind !== 'measure').length, m = res.columns[nd];
    const v = res.rows.length && m ? +res.rows[0][nd] || 0 : 0;
    const max = o.max || (m && m.format === 'percent' ? 100 : niceMax(v * 1.25));
    const { svg, w, h } = frame(box);
    const r = Math.min(w / 2 - 22, h - 62), cx = w / 2, cy = h - 30, frac = Math.max(0, Math.min(1, v / max));
    const pt = (f, rad) => [cx + rad * Math.cos(Math.PI * (1 + f)), cy + rad * Math.sin(Math.PI * (1 + f))];
    const arc = (f0, f1, c) => { const [x0, y0] = pt(f0, r), [x1, y1] = pt(f1, r); return S('path', { d: `M${x0},${y0} A${r},${r} 0 0 1 ${x1},${y1}`, fill: 'none', stroke: c, 'stroke-width': 16, 'stroke-linecap': 'round' }); };
    svg.append(arc(0, .9999, 'var(--line)'));
    if (frac > .002) svg.append(arc(0, frac, frac > .7 ? 'var(--good)' : frac > .4 ? 'var(--s3)' : 'var(--bad)'));
    svg.append(S('text', { x: cx, y: cy - r * .25, 'text-anchor': 'middle', class: 'lbl', style: `font-size:${Math.max(22, r * .38)}px;font-weight:700` }, fmtNum(v, m && m.format)), S('text', { x: cx, y: cy + 16, 'text-anchor': 'middle' }, m ? m.label : ''));
    svg.append(S('text', { x: cx - r, y: cy + 16, 'text-anchor': 'middle' }, '0'), S('text', { x: cx + r, y: cy + 16, 'text-anchor': 'middle' }, fmtNum(max, m && m.format)));
    box.append(svg);
  }

  // ---------- KPI ----------
  function kpi(box, res) {
    const cols = res.columns, nd = cols.filter(c => c.kind !== 'measure').length, m = cols[nd];
    if (!m || !res.rows.length) return empty(box);
    let v, prev = null, spark = null;
    if (nd === 0) v = res.rows[0][nd];
    else {
      spark = res.rows.map(r => +r[nd] || 0);
      if (res.partial && spark.length > 1) spark.pop(); // compare complete periods only
      v = spark[spark.length - 1]; if (spark.length > 1) prev = spark[spark.length - 2];
    }
    const wrap = el('div', { class: 'kpi' }, el('div', { class: 'l' }, m.label + (res.partial && nd ? ' · last full period' : '')), el('div', { class: 'v' }, fmtNum(v, m.format)));
    if (prev != null) {
      const ch = prev ? (v - prev) / Math.abs(prev) * 100 : null;
      wrap.append(el('div', { class: ch == null ? 'muted' : ch >= 0 ? 'up' : 'down' }, ch == null ? '' : `${ch >= 0 ? '▲' : '▼'} ${Math.abs(ch).toFixed(1)}% vs previous`));
    }
    if (spark && spark.length > 2) {
      const W = 220, H = 40, mx = Math.max(...spark), mn = Math.min(...spark), rg = mx - mn || 1;
      wrap.append(S('svg', { viewBox: `0 0 ${W} ${H}`, width: W, height: H }, S('path', { d: spark.map((y, i) => (i ? 'L' : 'M') + (i / (spark.length - 1) * W) + ',' + (H - 4 - (y - mn) / rg * (H - 8))).join(' '), fill: 'none', stroke: color(0), 'stroke-width': 2 })));
    }
    box.append(wrap);
  }

  // ---------- heatmap ----------
  function heatmap(box, res) {
    const d = shape(res); if (d.nd !== 2) return hint(box, 'Heat map needs two dimensions and one measure.');
    const { svg, w, h } = frame(box);
    const L = 90, T = 22, cw = (w - L - 6) / d.series.length, rh = (h - T - 6) / d.cats.length;
    const all = d.series.flatMap(s => s.values), mx = Math.max(...all, 1e-9);
    d.series.forEach((s, j) => {
      if (cw > 28 || j % 2 === 0) svg.append(S('text', { x: L + cw * (j + .5), y: 14, 'text-anchor': 'middle' }, trunc(s.name, 10)));
      s.values.forEach((v, i) => {
        const rc = S('rect', { x: L + cw * j + 1, y: T + rh * i + 1, width: cw - 2, height: Math.max(2, rh - 2), rx: 3, fill: color(0), opacity: .08 + .92 * (v / mx) });
        tip(rc, () => `${d.cats[i]} × ${s.name}\n${fmtNum(v, s.fmt)}`); svg.append(rc);
        if (cw > 44 && rh > 15) svg.append(S('text', { x: L + cw * (j + .5), y: T + rh * (i + .5) + 4, 'text-anchor': 'middle', style: 'fill:var(--ink);font-size:10px' }, tfmt(v, s.fmt)));
      });
    });
    d.cats.forEach((c, i) => svg.append(S('text', { x: L - 6, y: T + rh * (i + .5) + 4, 'text-anchor': 'end' }, trunc(c, 14))));
    box.append(svg);
  }

  // ---------- treemap ----------
  function treemap(box, res) {
    const d = shape(res); if (!d.cats.length) return empty(box);
    const items = d.cats.map((c, i) => ({ name: c, v: Math.max(0, +d.series[0].values[i] || 0), i })).filter(x => x.v > 0).sort((a, b) => b.v - a.v);
    if (!items.length) return empty(box);
    const { svg, w, h } = frame(box); const out = [];
    (function lay(list, x, y, W, H) {
      if (!list.length) return;
      if (list.length === 1) { out.push({ ...list[0], x, y, W, H }); return; }
      const tot = list.reduce((a, b) => a + b.v, 0); let acc = 0, k = 0;
      while (k < list.length - 1 && acc + list[k].v <= tot / 2) acc += list[k++].v;
      if (k === 0) { acc = list[0].v; k = 1; }
      const a = list.slice(0, k), b = list.slice(k), f = acc / tot;
      if (W >= H) { lay(a, x, y, W * f, H); lay(b, x + W * f, y, W * (1 - f), H); } else { lay(a, x, y, W, H * f); lay(b, x, y + H * f, W, H * (1 - f)); }
    })(items, 0, 0, w, h);
    const total = items.reduce((a, b) => a + b.v, 0);
    out.forEach(t => {
      const g = S('g'); const r = S('rect', { x: t.x + 1, y: t.y + 1, width: Math.max(0, t.W - 2), height: Math.max(0, t.H - 2), rx: 4, fill: color(t.i), opacity: .85 });
      tip(r, () => `${t.name}\n${fmtNum(t.v, d.series[0].fmt)} (${(t.v / total * 100).toFixed(1)}%)`); g.append(r);
      if (t.W > 60 && t.H > 30) g.append(S('text', { x: t.x + 8, y: t.y + 18, style: 'fill:#fff;font-weight:600;font-size:12px' }, trunc(t.name, Math.floor(t.W / 7))), S('text', { x: t.x + 8, y: t.y + 33, style: 'fill:#fff;font-size:11px' }, fmtNum(t.v, d.series[0].fmt)));
      svg.append(g);
    });
    box.append(svg);
  }

  // ---------- funnel ----------
  function funnel(box, res) {
    const d = shape(res); if (!d.cats.length) return empty(box);
    const items = d.cats.map((c, i) => ({ c, v: Math.max(0, +d.series[0].values[i] || 0) })).sort((a, b) => b.v - a.v).slice(0, 10);
    const { svg, w, h } = frame(box); const top = items[0].v || 1, rh = h / items.length;
    items.forEach((it, i) => {
      const bw = Math.max(4, (w - 20) * it.v / top), r = S('rect', { x: (w - bw) / 2, y: i * rh + 2, width: bw, height: rh - 4, rx: 4, fill: color(i) });
      tip(r, () => `${it.c}\n${fmtNum(it.v, d.series[0].fmt)} (${(it.v / top * 100).toFixed(0)}% of top)`); svg.append(r);
      svg.append(S('text', { x: w / 2, y: i * rh + rh / 2 + 4, 'text-anchor': 'middle', style: 'fill:#fff;font-weight:600;font-size:12px' }, `${trunc(it.c, 22)} · ${fmtNum(it.v, d.series[0].fmt)}`));
    });
    box.append(svg);
  }

  // ---------- scatter ----------
  function scatter(box, res) {
    const nd = res.columns.filter(c => c.kind !== 'measure').length, ms = res.columns.slice(nd);
    if (ms.length < 2) return hint(box, 'Scatter plot needs two measures (X and Y), optionally a third for size.');
    const { svg, w, h } = frame(box), L = 50, B = 44, T = 8, R = 16, pw = w - L - R, ph = h - T - B;
    const xs = res.rows.map(r => +r[nd] || 0), ys = res.rows.map(r => +r[nd + 1] || 0), ss = ms[2] ? res.rows.map(r => +r[nd + 2] || 0) : null;
    const xm = niceMax(Math.max(...xs, 0)), ym = niceMax(Math.max(...ys, 0)), sm = ss ? Math.max(...ss, 1e-9) : 1;
    ticks(xm, 5).forEach(t => svg.append(S('line', { x1: L + t / xm * pw, x2: L + t / xm * pw, y1: T, y2: T + ph, class: 'axis' }), S('text', { x: L + t / xm * pw, y: h - 26, 'text-anchor': 'middle' }, tfmt(t, ms[0].format))));
    ticks(ym, 5).forEach(t => svg.append(S('line', { x1: L, x2: L + pw, y1: T + ph - t / ym * ph, y2: T + ph - t / ym * ph, class: 'axis' }), S('text', { x: L - 6, y: T + ph - t / ym * ph + 4, 'text-anchor': 'end' }, tfmt(t, ms[1].format))));
    svg.append(S('text', { x: L + pw / 2, y: h - 6, 'text-anchor': 'middle' }, ms[0].label));
    res.rows.forEach((r, i) => {
      const c = S('circle', { cx: L + xs[i] / xm * pw, cy: T + ph - ys[i] / ym * ph, r: ss ? 4 + 14 * Math.sqrt(ss[i] / sm) : 5, fill: color(i), opacity: .65, stroke: 'var(--panel)' });
      tip(c, () => `${nd ? r.slice(0, nd).join(' · ') + '\n' : ''}${ms[0].label}: ${fmtNum(xs[i], ms[0].format)}\n${ms[1].label}: ${fmtNum(ys[i], ms[1].format)}${ss ? '\n' + ms[2].label + ': ' + fmtNum(ss[i], ms[2].format) : ''}`);
      svg.append(c);
    });
    box.append(svg);
  }

  // ---------- table / pivot ----------
  function table(box, res, o) {
    if (!res.rows.length) return empty(box);
    const cols = res.columns; let rows = res.rows.slice(), sortI = -1, asc = true;
    const wrap = el('div', { class: 'tablewrap' }), render = () => {
      clear(wrap);
      if (sortI >= 0) rows.sort((a, b) => (a[sortI] > b[sortI] ? 1 : a[sortI] < b[sortI] ? -1 : 0) * (asc ? 1 : -1));
      const t = el('table', { class: 't' }, el('thead', {}, el('tr', {}, cols.map((c, i) => el('th', { class: c.kind === 'measure' ? 'num' : '', onclick: () => { asc = sortI === i ? !asc : true; sortI = i; render(); } }, c.label + (sortI === i ? (asc ? ' ▲' : ' ▼') : ''))))),
        el('tbody', {}, rows.map(r => el('tr', {}, cols.map((c, i) => el('td', { class: c.kind === 'measure' ? 'num' : '' }, c.kind === 'measure' ? fmtNum(r[i], c.format) : (r[i] ?? '–')))))));
      if (o.totals) {
        const tr = el('tr', { class: 'total' }, cols.map((c, i) => el('td', { class: c.kind === 'measure' ? 'num' : '' }, c.kind === 'measure' ? fmtNum(rows.reduce((a, r) => a + (+r[i] || 0), 0), c.format) : (i === 0 ? 'Total' : ''))));
        t.append(el('tfoot', {}, tr));
      }
      wrap.append(t);
    };
    render(); box.append(wrap);
  }
  function pivot(box, res) {
    const d = shape(res); if (d.nd !== 2) return hint(box, 'Pivot table needs two dimensions (rows and columns) and one measure.');
    const wrap = el('div', { class: 'tablewrap' });
    wrap.append(el('table', { class: 't' }, el('thead', {}, el('tr', {}, el('th', {}, res.columns[0].label + ' \\ ' + res.columns[1].label), d.series.map(s => el('th', { class: 'num' }, s.name)))),
      el('tbody', {}, d.cats.map((c, i) => el('tr', {}, el('td', {}, c), d.series.map(s => el('td', { class: 'num' }, s.values[i] ? fmtNum(s.values[i], s.fmt) : '–')))))));
    box.append(wrap);
  }


  // ---------- score dial: six driver segments around an overall ring ----------
  function dial(box, comps, score) {
    const W = 300, c = W / 2, R = 120, gap = 7, seg = 60 - gap;
    const pt = (r, a) => { const t = (a - 90) * Math.PI / 180; return [c + r * Math.cos(t), c + r * Math.sin(t)]; };
    const arc = (r, a0, a1) => { const [x0, y0] = pt(r, a0), [x1, y1] = pt(r, a1); return `M${x0},${y0} A${r},${r} 0 ${a1 - a0 > 180 ? 1 : 0} 1 ${x1},${y1}`; };
    const svg = S('svg', { viewBox: `0 0 ${W} ${W}`, role: 'img', 'aria-label': `Performance score ${Math.round(score)} out of 100` });
    const level = v => v >= 75 ? 'var(--good)' : v >= 50 ? 'var(--s3)' : 'var(--bad)';
    comps.forEach((k, i) => {
      const a0 = i * 60 + gap / 2, a1 = a0 + seg;
      const track = S('path', { d: arc(R, a0, a1), fill: 'none', stroke: 'var(--line-2)', 'stroke-width': 17, 'stroke-linecap': 'round' });
      svg.append(track);
      if (k.available) {
        const v = S('path', { d: arc(R, a0, a0 + Math.max(1.5, seg * k.score / 100)), fill: 'none', stroke: level(k.score), 'stroke-width': 17, 'stroke-linecap': 'round', class: 'draw' });
        v.style.animationDelay = (i * 70) + 'ms'; svg.append(v);
      }
      const hit = S('path', { d: arc(R, a0, a1), fill: 'none', stroke: 'transparent', 'stroke-width': 30, style: 'pointer-events:stroke;cursor:default' });
      tip(hit, () => `${k.label}\n${k.available ? Math.round(k.score) + ' / 100 · ' + k.value : 'no data yet'}`); svg.append(hit);
    });
    svg.append(S('circle', { cx: c, cy: c, r: 93, fill: 'none', stroke: 'var(--line-2)', 'stroke-width': 4 }));
    if (score > 0) { const o = S('path', { d: arc(93, 0, Math.min(359.9, 360 * score / 100)), fill: 'none', stroke: 'var(--accent)', 'stroke-width': 4, 'stroke-linecap': 'round', class: 'draw' }); svg.append(o); }
    box.append(svg);
    svg.querySelectorAll('path.draw').forEach(pt2 => pt2.style.setProperty('--len', Math.ceil(pt2.getTotalLength()) + 2));
  }

  const empty = box => box.append(el('div', { class: 'empty-viz' }, 'No data for this selection'));
  const hint = (box, msg) => box.append(el('div', { class: 'empty-viz' }, msg));

  const TYPES = [
    ['kpi', 'KPI'], ['gauge', 'Gauge'], ['bar', 'Bar'], ['hbar', 'H-bar'], ['stacked', 'Stacked'], ['line', 'Line'], ['area', 'Area'], ['combo', 'Combo'],
    ['pie', 'Pie'], ['donut', 'Donut'], ['scatter', 'Scatter'], ['heatmap', 'Heat map'], ['treemap', 'Tree map'], ['funnel', 'Funnel'], ['table', 'Table'], ['pivot', 'Pivot'],
  ];

  function render(box, type, res, o = {}) {
    clear(box);
    if (!res || !res.columns) return empty(box);
    try {
      switch (type) {
        case 'kpi': return kpi(box, res);
        case 'gauge': return gauge(box, res, o);
        case 'pie': return pie(box, res, false);
        case 'donut': return pie(box, res, true);
        case 'heatmap': return heatmap(box, res);
        case 'treemap': return treemap(box, res);
        case 'funnel': return funnel(box, res);
        case 'scatter': return scatter(box, res);
        case 'table': return table(box, res, o);
        case 'pivot': return pivot(box, res);
        default: return cartesian(box, res, type, o);
      }
    } catch (e) { clear(box); box.append(el('div', { class: 'empty-viz' }, 'Could not draw this visual: ' + e.message)); }
  }
  return { render, TYPES, color, dial };
})();
