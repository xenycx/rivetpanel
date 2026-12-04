(() => {
'use strict';
const D = document, $ = (s) => D.querySelector(s);
const sec = $('#widgets'), grid = $('#grid'), nav = $('#groups'), heroStats = $('#hero-stats'), livePill = $('#live');
const NS = 'http://www.w3.org/2000/svg';
const reduce = matchMedia('(prefers-reduced-motion: reduce)').matches;
const cfg = Object.assign({ groups: [], mode: 'tabs', initial: '', numbers: 'full', hero: [], live: true, feed: '/_rivet/widgets.json' }, window.L || {});
let widgets = Array.isArray(window.W) ? window.W : [];
if (!Array.isArray(cfg.groups)) cfg.groups = [];
if (!Array.isArray(cfg.hero)) cfg.hero = [];
let groups = cfg.groups.length ? cfg.groups : groupNames(widgets);
let active = '';
let firstPaint = true;

const el = (tag, cls, text) => { const n = D.createElement(tag); if (cls) n.className = cls; if (text !== undefined && text !== null) n.textContent = String(text); return n; };
const sv = (tag, attrs) => { const n = D.createElementNS(NS, tag); for (const k in attrs) n.setAttribute(k, attrs[k]); return n; };
const num = (v) => typeof v === 'number' && isFinite(v) ? v : (typeof v === 'string' && v.trim() !== '' && isFinite(+v) ? +v : null);
const txt = (v) => v === null || v === undefined ? '' : typeof v === 'object' ? String(v.label ?? '') : String(v);
const full = new Intl.NumberFormat(undefined, { maximumFractionDigits: 2 });
const short = new Intl.NumberFormat(undefined, { notation: 'compact', maximumFractionDigits: 1 });
function fmt(v, compact) {
  const n = num(v);
  if (n === null) return typeof v === 'boolean' ? (v ? 'Yes' : 'No') : txt(v);
  const c = compact === undefined ? cfg.numbers === 'compact' : compact;
  return (c && Math.abs(n) >= 10000 ? short : full).format(n);
}
function safeURL(v) { try { const u = new URL(String(v)); return u.protocol === 'https:' || u.protocol === 'http:' ? u.href : ''; } catch { return ''; } }
function groupNames(list) { const out = []; for (const w of list) { const g = w.Group || 'Overview'; if (!out.includes(g)) out.push(g); } return out; }
const series = (arr) => (Array.isArray(arr) ? arr : []).map((p) => ({ l: txt(p && p.label), v: num(p && p.value) ?? 0 }));

/* ---- accent-derived series colours (hue steps around the accent) ---- */
function hexHSL(hex) {
  const m = /^#?([0-9a-f]{6})$/i.exec(hex || ''); if (!m) return [235, 86, 65];
  const n = parseInt(m[1], 16), r = (n >> 16) / 255, g = ((n >> 8) & 255) / 255, b = (n & 255) / 255;
  const mx = Math.max(r, g, b), mn = Math.min(r, g, b), l = (mx + mn) / 2; let h = 0, s = 0;
  if (mx !== mn) { const d = mx - mn; s = l > .5 ? d / (2 - mx - mn) : d / (mx + mn); h = mx === r ? (g - b) / d + (g < b ? 6 : 0) : mx === g ? (b - r) / d + 2 : (r - g) / d + 4; h *= 60; }
  return [h, s * 100, l * 100];
}
const accentHex = getComputedStyle(D.documentElement).getPropertyValue('--accent').trim();
const [AH, AS, AL] = hexHSL(accentHex);
const swatch = (i) => i === 0 ? 'var(--accent)' : 'hsl(' + ((AH + [0, 48, -48, 96, -96, 150, -150, 200][i % 8] + 360) % 360).toFixed(0) + ' ' + Math.max(45, AS).toFixed(0) + '% ' + Math.min(70, Math.max(52, AL)).toFixed(0) + '%)';

/* ---- relative time ---- */
function ago(ms) {
  if (!ms) return '';
  const s = Math.max(0, Math.round((Date.now() - ms) / 1000));
  if (s < 10) return 'Updated just now';
  if (s < 60) return 'Updated ' + s + ' s ago';
  if (s < 3600) return 'Updated ' + Math.round(s / 60) + ' min ago';
  if (s < 86400) return 'Updated ' + Math.round(s / 3600) + ' h ago';
  return 'Updated ' + new Date(ms).toLocaleDateString(undefined, { day: 'numeric', month: 'short' });
}
function tickStamps() {
  D.querySelectorAll('.stamp[data-at]').forEach((n) => { const at = +n.dataset.at; n.textContent = ago(at); n.classList.toggle('stale', Date.now() - at > 5 * 60 * 1000); });
}

/* ---- number tween: values roll to their new reading ---- */
function tween(node, from, to, format) {
  node.dataset.v = String(to);
  if (reduce || from === null || from === to) { node.textContent = format(to); return; }
  const t0 = performance.now(), dur = firstPaint ? 1100 : 900, ints = Number.isInteger(from) && Number.isInteger(to);
  const step = (t) => {
    const p = Math.min(1, (t - t0) / dur), e = p === 1 ? 1 : 1 - Math.pow(2, -10 * p);
    const v = from + (to - from) * e;
    node.textContent = format(p === 1 ? to : ints ? Math.round(v) : Math.round(v * 100) / 100);
    if (p < 1) requestAnimationFrame(step);
  };
  requestAnimationFrame(step);
}

/* ---- resize-aware drawing for SVG plots ---- */
const drawers = new WeakMap();
const ro = 'ResizeObserver' in window ? new ResizeObserver((entries) => { for (const e of entries) { const f = drawers.get(e.target); if (f) f(); } }) : null;
function onSize(node, draw) { drawers.set(node, draw); if (ro) ro.observe(node); else requestAnimationFrame(draw); }

function empty(body, message) { body.append(el('div', 'empty', message)); }
function unitOf(d) { return txt(d.unit); }

/* ---- monotone cubic path (no overshoot between readings) ---- */
function smooth(P) {
  const n = P.length;
  if (n === 1) return 'M' + P[0][0] + ',' + P[0][1];
  const dx = [], m = [], t = [];
  for (let i = 0; i < n - 1; i++) { dx[i] = P[i + 1][0] - P[i][0]; m[i] = dx[i] ? (P[i + 1][1] - P[i][1]) / dx[i] : 0; }
  t[0] = m[0]; t[n - 1] = m[n - 2];
  for (let i = 1; i < n - 1; i++) t[i] = m[i - 1] * m[i] <= 0 ? 0 : (m[i - 1] + m[i]) / 2;
  for (let i = 0; i < n - 1; i++) {
    if (m[i] === 0) { t[i] = 0; t[i + 1] = 0; continue; }
    const a = t[i] / m[i], b = t[i + 1] / m[i], s = a * a + b * b;
    if (s > 9) { const k = 3 / Math.sqrt(s); t[i] = k * a * m[i]; t[i + 1] = k * b * m[i]; }
  }
  let d = 'M' + P[0][0].toFixed(1) + ',' + P[0][1].toFixed(1);
  for (let i = 0; i < n - 1; i++) {
    const h = dx[i] / 3;
    d += 'C' + (P[i][0] + h).toFixed(1) + ',' + (P[i][1] + h * t[i]).toFixed(1) + ' ' + (P[i + 1][0] - h).toFixed(1) + ',' + (P[i + 1][1] - h * t[i + 1]).toFixed(1) + ' ' + P[i + 1][0].toFixed(1) + ',' + P[i + 1][1].toFixed(1);
  }
  return d;
}

let gid = 0;
function lineChart(body, w, d, style) {
  const pts = series(d.points).slice(-100), unit = unitOf(d), compactPlot = w.Kind === 'sparkline';
  if (!pts.length) return empty(body, 'Nothing recorded yet');
  const last = pts[pts.length - 1].v, first = pts[0].v;
  const head = el('div', 'readout'), big = el('strong');
  head.append(big); if (unit) head.append(el('small', '', unit));
  if (pts.length > 1 && first !== last) {
    const diff = last - first, pct = first ? (diff / Math.abs(first)) * 100 : null;
    head.append(el('span', 'delta ' + (diff > 0 ? 'up' : 'down'), (diff > 0 ? '+' : '−') + fmt(Math.abs(diff)) + (pct !== null && Math.abs(pct) < 10000 ? ' (' + (diff > 0 ? '+' : '−') + Math.abs(pct).toFixed(Math.abs(pct) < 10 ? 1 : 0) + '%)' : '')));
  }
  body.append(head);
  tween(big, prevValue(w.Key, 'last'), last, (v) => fmt(v));
  remember(w.Key, 'last', last);
  if (pts.length === 1) { body.append(el('div', 'empty', 'One reading so far: the line appears as history builds up')); return; }
  const plot = el('div', 'plot'); if (compactPlot) plot.style.height = '4.5rem';
  const tip = el('div', 'tip'); plot.append(tip);
  const yHi = el('span', 'yl'), yLo = el('span', 'yl');
  if (!compactPlot) plot.append(yHi, yLo);
  body.append(plot);
  const axis = el('div', 'axis'); axis.append(el('span', '', pts[0].l), el('span', '', pts[pts.length - 1].l)); body.append(axis);
  plot.setAttribute('role', 'img');
  const dMin = Math.min(...pts.map((p) => p.v)), dMax = Math.max(...pts.map((p) => p.v));
  let lo = dMin, hi = dMax;
  const allZero = lo === 0 && hi === 0;
  plot.setAttribute('aria-label', w.Title + ': latest ' + fmt(last) + (unit ? ' ' + unit : '') + ', lowest ' + fmt(lo) + ', highest ' + fmt(hi));
  if (allZero) { hi = 1; } else if (hi === lo) { const pad = Math.abs(hi) * .1 || 1; lo -= pad; hi += pad; } else { const pad = (hi - lo) * .12; lo = lo >= 0 && lo - pad < 0 ? 0 : lo - pad; hi += pad; }
  yHi.textContent = fmt(dMax); yLo.textContent = fmt(dMin);
  const id = 'g' + (++gid), area = style !== 'line';
  let coords = [], W0 = 0;
  const draw = () => {
    const Wd = plot.clientWidth || 600, H = plot.clientHeight || 144;
    if (Wd === W0) return; W0 = Wd;
    const top = 6, bottom = H - 2, x = (i) => (i / (pts.length - 1)) * (Wd - 6) + 3, y = (v) => bottom - ((v - lo) / (hi - lo)) * (bottom - top);
    coords = pts.map((p, i) => [x(i), y(p.v)]);
    const svg = sv('svg', { viewBox: '0 0 ' + Wd + ' ' + H, 'aria-hidden': 'true' });
    const defs = sv('defs', {}), g = sv('linearGradient', { id, x1: 0, y1: 0, x2: 0, y2: 1 });
    g.append(sv('stop', { offset: '0%', 'stop-color': 'var(--accent)', 'stop-opacity': area ? .38 : .14 }), sv('stop', { offset: '100%', 'stop-color': 'var(--accent)', 'stop-opacity': 0 }));
    defs.append(g); svg.append(defs);
    if (!compactPlot) { svg.append(sv('line', { class: 'grid-l', x1: 0, x2: Wd, y1: top, y2: top }), sv('line', { class: 'grid-l', x1: 0, x2: Wd, y1: (top + bottom) / 2, y2: (top + bottom) / 2 })); }
    svg.append(sv('line', { class: 'base', x1: 0, x2: Wd, y1: bottom + .5, y2: bottom + .5 }));
    const path = smooth(coords);
    svg.append(sv('path', { d: path + 'L' + coords[coords.length - 1][0].toFixed(1) + ',' + bottom + 'L' + coords[0][0].toFixed(1) + ',' + bottom + 'Z', fill: 'url(#' + id + ')' }));
    const stroke = sv('path', { d: path, class: 'line' });
    svg.append(stroke);
    const cross = sv('line', { class: 'cross', x1: 0, x2: 0, y1: top, y2: bottom, opacity: 0 });
    const dot = sv('circle', { class: 'end', r: 4, cx: coords[coords.length - 1][0], cy: coords[coords.length - 1][1] });
    svg.append(cross, dot);
    yHi.style.top = (y(dMax) - 8) + 'px'; yLo.style.top = Math.min(bottom - 16, y(dMin) - 8) + 'px'; yLo.hidden = dMin === dMax;
    const old = plot.querySelector('svg'); if (old) old.replaceWith(svg); else plot.prepend(svg);
    if (!reduce && !plot.dataset.drawn) {
      const len = stroke.getTotalLength ? stroke.getTotalLength() : 0;
      if (len) { stroke.style.strokeDasharray = len; stroke.style.strokeDashoffset = len; stroke.getBoundingClientRect(); stroke.style.transition = 'stroke-dashoffset 1.2s cubic-bezier(.16,1,.3,1)'; stroke.style.strokeDashoffset = 0; setTimeout(() => { stroke.style.strokeDasharray = ''; }, 1300); }
    }
    plot.dataset.drawn = '1';
    plot._hover = (i) => {
      if (i < 0) { cross.setAttribute('opacity', 0); tip.classList.remove('on'); dot.setAttribute('cx', coords[coords.length - 1][0]); dot.setAttribute('cy', coords[coords.length - 1][1]); return; }
      const [cx, cy] = coords[i];
      cross.setAttribute('x1', cx); cross.setAttribute('x2', cx); cross.setAttribute('opacity', 1);
      dot.setAttribute('cx', cx); dot.setAttribute('cy', cy);
      tip.replaceChildren(el('span', '', pts[i].l), D.createTextNode(fmt(pts[i].v) + (unit ? ' ' + unit : '')));
      tip.style.left = Math.max(40, Math.min(Wd - 40, cx)) + 'px'; tip.style.top = Math.max(-28, cy - 34) + 'px'; tip.classList.add('on');
    };
  };
  onSize(plot, draw);
  const pick = (e) => { if (!plot._hover || !coords.length) return; const r = plot.getBoundingClientRect(); const i = Math.round(((e.clientX - r.left - 3) / Math.max(1, r.width - 6)) * (pts.length - 1)); plot._hover(Math.max(0, Math.min(pts.length - 1, i))); };
  plot.addEventListener('pointermove', pick); plot.addEventListener('pointerdown', pick);
  plot.addEventListener('pointerleave', () => plot._hover && plot._hover(-1));
}

function barChart(body, w, d) {
  const pts = series(d.points).slice(-60), unit = unitOf(d);
  if (!pts.length) return empty(body, 'Nothing recorded yet');
  const total = pts.reduce((n, p) => n + p.v, 0), peak = Math.max(...pts.map((p) => p.v));
  const sums = w.Kind === 'chart', ranking = sums && pts.length <= 12 && pts.some((p) => p.l.length > 6);
  const head = el('div', 'readout'), big = el('strong'); head.append(big);
  const shown = sums ? total : pts[pts.length - 1].v;
  head.append(el('small', '', (unit ? unit + ' ' : '') + (!sums ? 'latest' : ranking || !pts[0].l ? 'in total' : 'total, ' + pts[0].l + ' – ' + pts[pts.length - 1].l)));
  body.append(head); tween(big, prevValue(w.Key, 'total'), shown, (v) => fmt(v)); remember(w.Key, 'total', shown);
  if (peak <= 0) { empty(body, 'No activity in this period yet'); return; }
  if (ranking) {
    const list = el('ol', 'rank');
    [...pts].sort((a, b) => b.v - a.v).forEach((p) => { const li = el('li'), bar = el('i'), fill = el('u'); fill.style.width = Math.max(2, (p.v / peak) * 100) + '%'; bar.append(fill); li.append(el('span', '', p.l), bar, el('b', '', fmt(p.v))); li.title = p.l + ': ' + fmt(p.v) + (unit ? ' ' + unit : ''); list.append(li); });
    body.append(list); return;
  }
  const best = pts.reduce((a, b) => (b.v > a.v ? b : a));
  head.lastChild.textContent += ' · peak ' + fmt(best.v) + (best.l ? ' on ' + best.l : '');
  const chart = el('div', 'chart'), tip = el('div', 'tip'); chart.append(tip);
  chart.setAttribute('role', 'img'); chart.setAttribute('aria-label', w.Title + ': total ' + fmt(total) + (unit ? ' ' + unit : '') + ', peak ' + fmt(best.v));
  pts.forEach((p) => {
    const b = el('i', p.v ? '' : 'zero'); b.style.height = (p.v ? Math.max(3, (p.v / peak) * 100) : 2) + '%'; b.title = (p.l ? p.l + ': ' : '') + fmt(p.v) + (unit ? ' ' + unit : '');
    b.addEventListener('pointerenter', () => { tip.replaceChildren(el('span', '', p.l), D.createTextNode(fmt(p.v) + (unit ? ' ' + unit : ''))); tip.style.left = (b.offsetLeft + b.offsetWidth / 2) + 'px'; tip.style.top = Math.max(-30, b.offsetTop - 34) + 'px'; tip.classList.add('on'); });
    b.addEventListener('pointerleave', () => tip.classList.remove('on'));
    chart.append(b);
  });
  body.append(chart);
  const axis = el('div', 'axis'); axis.append(el('span', '', pts[0].l), el('span', '', pts[pts.length - 1].l)); body.append(axis);
}

function donut(body, w, d) {
  const parts = series(d.values).filter((p) => p.v > 0).slice(0, 8), unit = unitOf(d);
  const total = parts.reduce((n, p) => n + p.v, 0);
  if (!parts.length || total <= 0) return empty(body, 'No data yet');
  const box = el('div', 'donut'), R = 48, C = 2 * Math.PI * R, gap = parts.length > 1 ? 2.5 : 0;
  const svg = sv('svg', { viewBox: '0 0 120 120', role: 'img', 'aria-label': w.Title + ': ' + parts.map((p) => p.l + ' ' + fmt(p.v)).join(', ') });
  svg.append(sv('circle', { cx: 60, cy: 60, r: R, fill: 'none', stroke: 'var(--line-soft)', 'stroke-width': 14 }));
  const legend = el('ul', 'legend'); let acc = 0;
  parts.forEach((p, i) => {
    const len = (p.v / total) * C, col = swatch(i);
    const c = sv('circle', { cx: 60, cy: 60, r: R, fill: 'none', stroke: col, 'stroke-width': 14, 'stroke-dasharray': Math.max(0.5, len - gap) + ' ' + C, 'stroke-dashoffset': -acc, transform: 'rotate(-90 60 60)' });
    if (!reduce && firstPaint) { c.setAttribute('stroke-dasharray', '0 ' + C); requestAnimationFrame(() => requestAnimationFrame(() => c.setAttribute('stroke-dasharray', Math.max(0.5, len - gap) + ' ' + C))); }
    acc += len; svg.append(c);
    const li = el('li'), sw = el('i'); sw.style.background = col;
    const val = el('b', '', fmt(p.v)); val.append(el('small', '', Math.round((p.v / total) * 100) + '%'));
    li.append(sw, el('span', '', p.l || 'Other'), val); legend.append(li);
    const on = () => { box.dataset.hover = '1'; c.classList.add('on'); li.classList.add('on'); center.textContent = Math.round((p.v / total) * 100) + '%'; sub.textContent = p.l; };
    const off = () => { delete box.dataset.hover; c.classList.remove('on'); li.classList.remove('on'); center.textContent = fmt(total, true); sub.textContent = unit || 'total'; };
    c.addEventListener('pointerenter', on); c.addEventListener('pointerleave', off); li.addEventListener('pointerenter', on); li.addEventListener('pointerleave', off);
  });
  const center = sv('text', { x: 60, y: 62, 'text-anchor': 'middle', 'font-size': 17 }); center.textContent = fmt(total, true);
  const sub = sv('text', { x: 60, y: 77, 'text-anchor': 'middle', 'font-size': 8.5, class: 'sub' }); sub.textContent = unit || 'total';
  svg.append(center, sub); box.append(svg, legend); body.append(box);
}

function heatmap(body, w, d) {
  const cells = series(d.cells).slice(0, 120), unit = unitOf(d);
  if (!cells.length) return empty(body, 'Nothing recorded yet');
  const peak = Math.max(...cells.map((c) => c.v)), span = w.Span || 1;
  const cols = cells.length === 24 ? (span >= 2 ? 24 : 12) : Math.min(cells.length, span >= 2 ? 24 : 12);
  const best = cells.reduce((a, b) => (b.v > a.v ? b : a));
  const head = el('div', 'readout');
  if (peak > 0) { const big = el('strong', '', best.l || fmt(best.v)); head.append(big, el('small', '', 'busiest · ' + fmt(best.v) + (unit ? ' ' + unit : ''))); }
  else head.append(el('small', '', 'Quiet so far: no activity recorded'));
  body.append(head);
  const g = el('div', 'heat'); g.style.gridTemplateColumns = 'repeat(' + cols + ',minmax(0,1fr))';
  g.setAttribute('role', 'img'); g.setAttribute('aria-label', w.Title + (peak > 0 ? ': busiest ' + best.l + ' with ' + fmt(best.v) : ': no activity'));
  cells.forEach((c) => { const i = el('i'), u = el('u'); u.style.opacity = peak > 0 && c.v > 0 ? String(.18 + .82 * (c.v / peak)) : '0'; i.append(u); i.title = (c.l ? c.l + ': ' : '') + fmt(c.v) + (unit ? ' ' + unit : ''); g.append(i); });
  body.append(g);
  const key = el('div', 'heat-key'), scale = el('span');
  [.18, .45, .72, 1].forEach((o) => { const s = el('i'); s.style.opacity = o; scale.append(s); });
  scale.prepend(D.createTextNode('Less ')); scale.append(D.createTextNode(' More'));
  key.append(el('span', '', (cells[0].l || '') + ' – ' + (cells[cells.length - 1].l || '')), scale);
  body.append(key);
}

function table(body, w, d) {
  const cols = (Array.isArray(d.columns) ? d.columns : []).slice(0, 12).map(txt);
  const rows = (Array.isArray(d.rows) ? d.rows : []).slice(0, 50).filter(Array.isArray);
  if (!rows.length) return empty(body, 'No rows yet');
  const width = Math.max(cols.length, ...rows.map((r) => r.length));
  const numeric = Array.from({ length: width }, (_, i) => rows.every((r) => r[i] === undefined || r[i] === null || num(r[i]) !== null || /^[+−-]?[\d.,]+%?$/.test(txt(r[i]))));
  const rankCol = (cols[0] === '#' || /^rank$/i.test(cols[0] || '')) && numeric[0];
  const wrap = el('div', 'table-wrap'), t = el('table');
  if (cols.length) { const tr = el('tr'); for (let i = 0; i < width; i++) { const th = el('th', numeric[i] && !(rankCol && i === 0) ? 'num' : '', cols[i] || ''); th.scope = 'col'; tr.append(th); } const th = el('thead'); th.append(tr); t.append(th); }
  const tb = el('tbody');
  rows.forEach((r) => {
    const tr = el('tr');
    for (let i = 0; i < width; i++) {
      const v = r[i], td = el('td');
      if (rankCol && i === 0) { td.className = 'rk'; td.append(el('b', '', txt(v))); }
      else if (v && typeof v === 'object' && safeURL(v.url)) { const a = el('a', '', txt(v)); a.href = safeURL(v.url); a.rel = 'noopener nofollow'; a.target = '_blank'; td.append(a); }
      else {
        const s = typeof v === 'number' ? fmt(v) : txt(v);
        td.textContent = s;
        const cls = [];
        if (numeric[i]) cls.push('num');
        if (/^\+\d/.test(s)) cls.push('pos'); else if (/^[−-]\d/.test(s) && /%$/.test(s)) cls.push('neg');
        if (i === (rankCol ? 1 : 0) && !numeric[i]) cls.push('lead');
        td.className = cls.join(' ');
      }
      tr.append(td);
    }
    tb.append(tr);
  });
  t.append(tb); wrap.append(t); body.append(wrap);
}

function markdown(body, s) {
  const box = el('div', 'md'); let list = null;
  const inline = (parent, line) => { line.split(/(`[^`]+`|\*\*[^*]+\*\*)/).forEach((part) => { if (/^`[^`]+`$/.test(part)) parent.append(el('code', '', part.slice(1, -1))); else if (/^\*\*[^*]+\*\*$/.test(part)) parent.append(el('strong', '', part.slice(2, -2))); else if (part) parent.append(D.createTextNode(part)); }); };
  String(s || '').split('\n').forEach((line) => {
    const m = /^(#{1,3})\s+(.*)$/.exec(line);
    if (/^[-*]\s+/.test(line)) { if (!list) { list = el('ul'); box.append(list); } const li = el('li'); inline(li, line.replace(/^[-*]\s+/, '')); list.append(li); return; }
    list = null;
    if (m) { box.append(el('h' + (m[1].length + 3), '', m[2])); return; }
    if (line.startsWith('> ')) { const q = el('blockquote'); inline(q, line.slice(2)); box.append(q); return; }
    if (line.trim()) { const p = el('p'); inline(p, line); box.append(p); }
  });
  body.append(box);
}

function gauge(body, w, d) {
  const v = num(d.value) ?? 0, max = num(d.max) || 100, pct = Math.max(0, Math.min(1, v / max)), unit = unitOf(d);
  if (w.Kind === 'gauge') {
    const R = 50, C = Math.PI * R;
    const svg = sv('svg', { viewBox: '0 0 120 66', class: 'gauge', role: 'img', 'aria-label': w.Title + ': ' + fmt(v) + ' of ' + fmt(max) });
    svg.append(sv('path', { d: 'M10 60 A50 50 0 0 1 110 60', fill: 'none', stroke: 'var(--line)', 'stroke-width': 10, 'stroke-linecap': 'round' }));
    const arc = sv('path', { d: 'M10 60 A50 50 0 0 1 110 60', fill: 'none', stroke: 'var(--accent)', 'stroke-width': 10, 'stroke-linecap': 'round', 'stroke-dasharray': (pct * C) + ' ' + C });
    svg.append(arc); body.append(svg);
    const val = el('div', 'metric gauge-val'), n = el('span'); val.append(n); if (unit) val.append(el('small', '', unit)); body.append(val);
    tween(n, prevValue(w.Key, 'v'), v, (x) => fmt(x)); remember(w.Key, 'v', v);
  } else {
    const val = el('div', 'metric'), n = el('span'); val.append(n); if (unit) val.append(el('small', '', unit));
    body.append(val); tween(n, prevValue(w.Key, 'v'), v, (x) => fmt(x)); remember(w.Key, 'v', v);
    const bar = el('div', 'progress'), i = el('i'); i.style.width = (firstPaint && !reduce ? 0 : pct * 100) + '%'; bar.append(i); body.append(bar);
    if (firstPaint && !reduce) requestAnimationFrame(() => requestAnimationFrame(() => { i.style.width = pct * 100 + '%'; }));
    bar.setAttribute('role', 'progressbar'); bar.setAttribute('aria-valuenow', v); bar.setAttribute('aria-valuemax', max); bar.setAttribute('aria-label', w.Title);
  }
  const sc = el('div', 'scale'); sc.append(el('span', '', txt(d.label) || '0'), el('span', '', fmt(max) + (unit && unit !== '%' ? ' ' + unit : ''))); body.append(sc);
}

/* ---- remembered readings, so a live refresh rolls from the old value ---- */
const memory = new Map();
const prevValue = (key, field) => { const m = memory.get(key); return m && field in m ? m[field] : (firstPaint ? 0 : null); };
const remember = (key, field, v) => { const m = memory.get(key) || {}; m[field] = v; memory.set(key, m); };

function card(w) {
  const span = Math.max(1, Math.min(3, w.Featured ? 3 : (w.Span || 1)));
  const c = el('article', 'widget kind-' + w.Kind + (w.Featured ? ' featured' : ''));
  c.dataset.widget = w.Key; c.dataset.span = String(span);
  c.style.setProperty('--span', span);
  c.style.setProperty('--min', Math.max(0, Math.min(800, w.MinHeight || 0)) + 'px');
  const head = el('header'); head.append(el('h3', '', w.Title)); c.append(head);
  const body = el('div', 'body'); c.append(body);
  const d = w.Data && typeof w.Data === 'object' ? w.Data : {};
  const style = w.Style || '';
  switch (w.Kind) {
    case 'metric': {
      const m = el('div', 'metric'), n = el('span'); m.append(n); if (d.unit) m.append(el('small', '', d.unit)); body.append(m);
      const v = num(d.value) ?? 0; tween(n, prevValue(w.Key, 'v'), v, (x) => fmt(x)); remember(w.Key, 'v', v);
      const delta = num(d.delta);
      if (delta) body.append(el('span', 'delta ' + (delta > 0 ? 'up' : 'down'), (delta > 0 ? '↑ ' : '↓ ') + fmt(Math.abs(delta))));
      if (d.detail) body.append(el('div', 'detail', d.detail));
      break;
    }
    case 'status': body.append(el('div', 'status ' + (['good', 'warn', 'bad'].includes(d.state) ? d.state : 'neutral'), d.text || 'Unknown')); break;
    case 'progress': case 'gauge': gauge(body, w, d); break;
    case 'kv': {
      const dl = el('dl', 'kv');
      (Array.isArray(d.items) ? d.items : []).slice(0, 30).forEach((x) => { const r = el('div'); r.append(el('dt', '', txt(x && x.key)), el('dd', '', fmt(x && x.value))); dl.append(r); });
      dl.children.length ? body.append(dl) : empty(body, 'Nothing to show yet'); break;
    }
    case 'code': body.append(el('pre', 'code', d.code)); break;
    case 'log': body.append(el('pre', 'log', d.text)); break;
    case 'text': body.append(el('div', 'text', d.text)); break;
    case 'markdown': markdown(body, d.text); break;
    case 'image': { const u = safeURL(d.url); if (!u) { empty(body, 'Image unavailable'); break; } const i = el('img'); i.src = u; i.alt = txt(d.alt); i.loading = 'lazy'; i.referrerPolicy = 'no-referrer'; body.append(i); break; }
    case 'link': { const u = safeURL(d.url); if (!u) { empty(body, 'Link unavailable'); break; } const a = el('a', 'btn primary', d.label || 'Open link'); a.href = u; a.rel = 'noopener'; a.target = '_blank'; body.append(a); if (d.detail) body.append(el('div', 'detail', d.detail)); break; }
    case 'chart': (style === 'line' || style === 'area') ? lineChart(body, w, d, style) : barChart(body, w, d); break;
    case 'line': case 'area': case 'sparkline': style === 'bars' ? barChart(body, w, d) : lineChart(body, w, d, style || (w.Kind === 'line' ? 'line' : 'area')); break;
    case 'donut': donut(body, w, d); break;
    case 'heatmap': heatmap(body, w, d); break;
    case 'table': table(body, w, d); break;
    default: body.append(el('div', 'text', typeof d.text === 'string' ? d.text : JSON.stringify(d)));
  }
  if (w.UpdatedAtMS) { const s = el('p', 'stamp'); s.dataset.at = String(w.UpdatedAtMS); c.append(s); }
  return c;
}

/* ---- hero stats: chosen metric and status widgets ---- */
function renderHero() {
  if (!heroStats) return;
  const items = cfg.hero.map((k) => widgets.find((w) => w.Key === k)).filter(Boolean);
  heroStats.hidden = !items.length;
  heroStats.replaceChildren(...items.map((w) => {
    const box = el('div', 'hero-stat'), d = w.Data || {};
    if (w.Kind === 'status') box.append(el('div', 'status ' + (['good', 'warn', 'bad'].includes(d.state) ? d.state : 'neutral'), d.text || 'Unknown'));
    else { const b = el('b'), n = el('span'); b.append(n); if (d.unit) b.append(el('small', '', d.unit)); const v = num(d.value) ?? 0; tween(n, prevValue('hero:' + w.Key, 'v'), v, (x) => fmt(x)); remember('hero:' + w.Key, 'v', v); box.append(b); }
    box.append(el('span', '', w.Title)); return box;
  }));
}

/* ---- groups ---- */
const inGroup = (g) => widgets.filter((w) => (w.Group || 'Overview') === g);
function sortGroup(list) { return [...list].sort((a, b) => (b.Featured ? 1 : 0) - (a.Featured ? 1 : 0)); }
function renderGrid() {
  if (cfg.mode === 'stacked') {
    grid.className = 'stack';
    grid.replaceChildren(...groups.map((g) => {
      const block = el('section', 'group-block'), h = el('h3', '', g), inner = el('div', 'grid');
      block.dataset.group = g; h.append(el('span', '', String(inGroup(g).length)));
      inner.append(...sortGroup(inGroup(g)).map(card)); block.append(h, inner); return block;
    }));
  } else {
    grid.className = 'grid';
    grid.replaceChildren(...sortGroup(inGroup(active)).map(card));
  }
  tickStamps();
}
function buildNav() {
  if (cfg.mode === 'stacked' || groups.length < 2) { nav.replaceChildren(); nav.hidden = true; return; }
  nav.hidden = false; nav.setAttribute('role', 'tablist');
  nav.replaceChildren(...groups.map((g) => {
    const b = el('button', '', g); b.type = 'button'; b.setAttribute('role', 'tab'); b.dataset.group = g;
    b.append(el('span', 'n', String(inGroup(g).length)));
    b.onclick = () => select(g, true);
    b.onkeydown = (e) => {
      const i = groups.indexOf(g), n = e.key === 'ArrowRight' ? i + 1 : e.key === 'ArrowLeft' ? i - 1 : e.key === 'Home' ? 0 : e.key === 'End' ? groups.length - 1 : -2;
      if (n === -2) return; e.preventDefault(); const t = groups[(n + groups.length) % groups.length]; select(t, true); nav.querySelector('[data-group="' + CSS.escape(t) + '"]').focus();
    };
    return b;
  }));
  markNav();
}
function markNav() { [...nav.children].forEach((b) => { const on = b.dataset.group === active; b.setAttribute('aria-selected', String(on)); b.tabIndex = on ? 0 : -1; }); }
function select(g, user) {
  active = g; markNav();
  if (user && history.replaceState) history.replaceState(null, '', '#' + encodeURIComponent(g));
  if (user && D.startViewTransition && !reduce) D.startViewTransition(renderGrid); else renderGrid();
}

function start() {
  if (!widgets.length) return;
  sec.hidden = false;
  const fromHash = decodeURIComponent(location.hash.slice(1));
  active = groups.includes(fromHash) ? fromHash : groups.includes(cfg.initial) ? cfg.initial : groups[0];
  buildNav(); renderGrid(); renderHero();
  firstPaint = false;
}

/* ---- live feed ---- */
let lastSync = Date.now(), failures = 0;
function liveLabel() {
  if (!livePill) return;
  const t = livePill.querySelector('em'); if (t) t.textContent = failures > 2 ? 'Reconnecting' : ago(lastSync).replace('Updated ', 'Synced ');
  livePill.classList.toggle('off', failures > 2);
}
async function poll() {
  if (D.hidden) return;
  try {
    const r = await fetch(cfg.feed, { cache: 'no-store', headers: { Accept: 'application/json' } });
    if (!r.ok) throw new Error(String(r.status));
    const j = await r.json();
    if (!j || !Array.isArray(j.widgets)) throw new Error('bad feed');
    failures = 0; lastSync = Date.now();
    const before = new Map(widgets.map((w) => [w.Key, JSON.stringify(w)]));
    const prevGroups = groups.join('\u0000');
    widgets = j.widgets; window.W = widgets;
    groups = Array.isArray(j.groups) && j.groups.length ? j.groups : groupNames(widgets);
    if (!widgets.length) { sec.hidden = true; renderHero(); return; }
    sec.hidden = false;
    if (!groups.includes(active)) active = groups[0];
    const changed = widgets.filter((w) => before.get(w.Key) !== JSON.stringify(w)).map((w) => w.Key);
    if (groups.join('\u0000') !== prevGroups || changed.length || before.size !== widgets.length) {
      if (groups.join('\u0000') !== prevGroups) buildNav(); else [...nav.children].forEach((b) => { const n = b.querySelector('.n'); if (n) n.textContent = String(inGroup(b.dataset.group).length); });
      renderGrid(); renderHero();
      if (!reduce) changed.forEach((k) => { const n = grid.querySelector('[data-widget="' + CSS.escape(k) + '"]'); if (n) { n.classList.add('flash'); requestAnimationFrame(() => requestAnimationFrame(() => n.classList.remove('flash'))); } });
    }
    if (livePill) { livePill.removeAttribute('data-tick'); void livePill.offsetWidth; livePill.setAttribute('data-tick', ''); }
  } catch { failures++; }
  liveLabel();
}

start();
setInterval(() => { tickStamps(); liveLabel(); }, 10000);
if (cfg.live && livePill) {
  livePill.hidden = false; liveLabel();
  setInterval(poll, 30000);
  D.addEventListener('visibilitychange', () => { if (!D.hidden && Date.now() - lastSync > 25000) poll(); });
}
})();
