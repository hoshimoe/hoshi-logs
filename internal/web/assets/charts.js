(() => {
  const { escapeHtml, fmtNum, fmtBytes, fmtShortTime, fmtTime } = window.API;

  const CLIENT_COLORS = {
    human: 'var(--accent)',
    ai_bot: 'var(--gold)',
    search_bot: 'var(--ok)',
    seo_bot: 'var(--bot)',
    cli: '#3b9eb3',
    monitor: '#7e8fa6',
    bot: 'var(--seal)',
    empty: '#868d9e',
    Asia: 'var(--accent)',
    Americas: 'var(--gold)',
    Europe: 'var(--bot)',
    Oceania: 'var(--ok)',
    Africa: 'var(--seal)',
    Other: '#868d9e',
  };

  function emptyState(el) {
    const svg = window.Icons ? window.Icons.emptyIllust() : '';
    el.innerHTML = `<div class="empty-state-box">${svg}<span class="muted small">${escapeHtml(window.I18N.t('empty.noData'))}</span></div>`;
  }

  // Build a smooth monotone-like SVG cubic path through points
  function smoothPath(pts) {
    if (pts.length === 0) return '';
    if (pts.length === 1) return `M${pts[0].x.toFixed(1)},${pts[0].y.toFixed(1)}`;
    let d = `M${pts[0].x.toFixed(1)},${pts[0].y.toFixed(1)}`;
    for (let i = 0; i < pts.length - 1; i++) {
      const p0 = pts[i];
      const p1 = pts[i + 1];
      const midX = ((p0.x + p1.x) / 2).toFixed(1);
      d += ` C${midX},${p0.y.toFixed(1)} ${midX},${p1.y.toFixed(1)} ${p1.x.toFixed(1)},${p1.y.toFixed(1)}`;
    }
    return d;
  }

  function renderTimeline(host, series, bucketSec) {
    host.innerHTML = '';
    if (!series || series.length === 0) {
      emptyState(host);
      return;
    }

    const W = 960;
    const H = 225;
    const padL = 44;
    const padR = 18;
    const padT = 18;
    const padB = 30;
    const plotW = W - padL - padR;
    const plotH = H - padT - padB;
    const baseY = padT + plotH;

    const maxVal = Math.max(1, ...series.map((d) => d.count));
    const n = series.length;

    const xOf = (idx) => (n === 1 ? padL + plotW / 2 : padL + (idx / (n - 1)) * plotW);
    const yOf = (v) => padT + plotH - (v / maxVal) * plotH;

    // Deduplicated clean integer Y-axis ticks
    let grid = '';
    const tickCount = Math.min(4, maxVal);
    for (let i = 0; i <= tickCount; i++) {
      const val = Math.round((maxVal * (tickCount - i)) / tickCount);
      const y = yOf(val);
      grid += `<line x1="${padL}" y1="${y.toFixed(1)}" x2="${W - padR}" y2="${y.toFixed(1)}" stroke="var(--line)" stroke-dasharray="2,4" stroke-width="1"/>`;
      grid += `<text x="${padL - 10}" y="${(y + 3.5).toFixed(1)}" text-anchor="end" font-size="10.5" font-family="var(--mono)" fill="var(--ink-3)">${fmtNum(val)}</text>`;
    }

    const totalPts = series.map((pt, i) => ({ x: xOf(i), y: yOf(pt.count) }));
    const botPts = series.map((pt, i) => ({ x: xOf(i), y: yOf(pt.bot_count) }));
    const errPts = series.map((pt, i) => ({ x: xOf(i), y: yOf(pt.error_count) }));

    const totalLine = smoothPath(totalPts);
    const botLine = smoothPath(botPts);
    const totalArea = n > 1
      ? `${totalLine} L${totalPts[n - 1].x.toFixed(1)},${baseY} L${totalPts[0].x.toFixed(1)},${baseY} Z`
      : '';

    let xLabels = '';
    const labelEvery = Math.max(1, Math.ceil(n / 7));
    series.forEach((pt, idx) => {
      if (idx % labelEvery === 0 || idx === n - 1) {
        xLabels += `<text x="${xOf(idx).toFixed(1)}" y="${H - 8}" text-anchor="middle" font-size="10.5" font-family="var(--mono)" fill="var(--ink-3)">${escapeHtml(fmtShortTime(pt.ts_unix, bucketSec))}</text>`;
      }
    });

    // Subtle vertical error spikes & dots
    let errMarks = '';
    series.forEach((pt, i) => {
      if (pt.error_count > 0) {
        const ep = errPts[i];
        errMarks += `<line x1="${ep.x.toFixed(1)}" y1="${baseY}" x2="${ep.x.toFixed(1)}" y2="${ep.y.toFixed(1)}" stroke="var(--seal)" stroke-width="1.5" opacity="0.55"/>`;
        errMarks += `<circle cx="${ep.x.toFixed(1)}" cy="${ep.y.toFixed(1)}" r="3.2" fill="var(--seal)"/>`;
      }
    });

    // Interactive invisible hit bands
    const bandW = n > 1 ? plotW / (n - 1) : plotW;
    let hits = '';
    series.forEach((pt, idx) => {
      const cx = xOf(idx);
      const bx = Math.max(padL, cx - bandW / 2);
      const bw = Math.min(W - padR - bx, bandW);
      hits += `<rect class="tl-hit" data-idx="${idx}" x="${bx.toFixed(1)}" y="${padT}" width="${Math.max(8, bw).toFixed(1)}" height="${plotH}" fill="transparent"/>`;
    });

    const gradId = `tl-grad-${Math.random().toString(36).slice(2, 7)}`;
    host.innerHTML = `
      <svg class="chart-svg" viewBox="0 0 ${W} ${H}" preserveAspectRatio="none">
        <defs>
          <linearGradient id="${gradId}" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stop-color="var(--accent)" stop-opacity="0.28"/>
            <stop offset="100%" stop-color="var(--accent)" stop-opacity="0.01"/>
          </linearGradient>
        </defs>
        ${grid}
        ${totalArea ? `<path d="${totalArea}" fill="url(#${gradId})"/>` : ''}
        <path d="${totalLine}" fill="none" stroke="var(--accent)" stroke-width="2" stroke-linecap="round"/>
        ${n > 1 ? `<path d="${botLine}" fill="none" stroke="var(--bot)" stroke-width="1.5" stroke-dasharray="4,4" opacity="0.85"/>` : ''}
        ${errMarks}
        ${n <= 24 ? totalPts.map((p) => `<circle cx="${p.x.toFixed(1)}" cy="${p.y.toFixed(1)}" r="2.6" fill="var(--accent)"/>`).join('') : ''}
        <line class="tl-crosshair hidden" x1="0" y1="${padT}" x2="0" y2="${baseY}" stroke="var(--gold)" stroke-width="1" stroke-dasharray="2,3"/>
        <circle class="tl-focus hidden" cx="0" cy="0" r="4.5" fill="var(--gold)" stroke="var(--surface-solid)" stroke-width="1.5"/>
        ${xLabels}
        ${hits}
      </svg>
      <div class="chart-tooltip hidden"></div>`;

    const tip = host.querySelector('.chart-tooltip');
    const cross = host.querySelector('.tl-crosshair');
    const focus = host.querySelector('.tl-focus');

    host.querySelectorAll('.tl-hit').forEach((el) => {
      el.addEventListener('mouseenter', (ev) => {
        const idx = Number(el.getAttribute('data-idx'));
        const pt = series[idx];
        if (!pt) return;
        const p = totalPts[idx];
        cross.setAttribute('x1', p.x.toFixed(1));
        cross.setAttribute('x2', p.x.toFixed(1));
        cross.classList.remove('hidden');
        focus.setAttribute('cx', p.x.toFixed(1));
        focus.setAttribute('cy', p.y.toFixed(1));
        focus.classList.remove('hidden');

        tip.innerHTML = `<div class="mono small muted">${escapeHtml(fmtTime(pt.ts_unix))}</div><div>Total <b>${fmtNum(pt.count)}</b> · Bots <b>${fmtNum(pt.bot_count)}</b> · Errors <b>${fmtNum(pt.error_count)}</b></div>`;
        tip.classList.remove('hidden');
        positionTooltip(host, tip, ev);
      });
      el.addEventListener('mousemove', (ev) => positionTooltip(host, tip, ev));
      el.addEventListener('mouseleave', () => {
        cross.classList.add('hidden');
        focus.classList.add('hidden');
        tip.classList.add('hidden');
      });
    });
  }

  function positionTooltip(container, tip, ev) {
    const rect = container.getBoundingClientRect();
    let x = ev.clientX - rect.left + 14;
    let y = ev.clientY - rect.top - 16;
    if (x + tip.offsetWidth > rect.width - 8) x = rect.width - tip.offsetWidth - 8;
    if (x < 4) x = 4;
    if (y < 4) y = 4;
    tip.style.left = `${x}px`;
    tip.style.top = `${y}px`;
  }

  function renderBarList(host, items, opts = {}) {
    host.innerHTML = '';
    if (!items || items.length === 0) {
      emptyState(host);
      return;
    }
    const max = Math.max(1, ...items.map((x) => x.count));
    const list = document.createElement('div');
    list.className = 'bar-list';
    items.forEach((it) => {
      const row = document.createElement('div');
      row.className = 'bar-row';
      const pct = Math.max(2, Math.round((it.count / max) * 100));
      const label = opts.labelFn ? opts.labelFn(it) : escapeHtml(it.name || '—');
      const valText = opts.valFn ? opts.valFn(it) : fmtNum(it.count);
      const fillClass = opts.fillClassFn ? opts.fillClassFn(it) : (opts.fillClass || '');
      row.innerHTML = `
        <div class="bar-meta">
          <span class="bar-label" title="${escapeHtml(it.name || '')}">${label}</span>
          <span class="bar-right">
            <span class="bar-val">${valText}</span>
            ${opts.onExclude ? `<button type="button" class="bar-exclude" title="${escapeHtml(window.I18N.t('action.exclude'))}">⊘</button>` : ''}
          </span>
        </div>
        <div class="bar-track"><div class="bar-fill ${fillClass}"></div></div>`;
      row.querySelector('.bar-fill').style.width = `${pct}%`;
      if (opts.onExclude) {
        const exBtn = row.querySelector('.bar-exclude');
        exBtn.addEventListener('click', (ev) => {
          ev.stopPropagation();
          opts.onExclude(it);
        });
      }
      if (opts.onHover) {
        row.addEventListener('mouseenter', () => opts.onHover(it));
        row.addEventListener('mouseleave', () => opts.onHover(null));
      }
      if (opts.onClick) {
        row.addEventListener('click', (ev) => {
          if (ev.altKey && opts.onExclude) {
            opts.onExclude(it);
            return;
          }
          opts.onClick(it);
        });
      }
      list.appendChild(row);
    });
    host.appendChild(list);
  }

  function renderClientMix(host, items, onClick) {
    host.innerHTML = '';
    if (!items || items.length === 0) {
      emptyState(host);
      return;
    }
    const total = items.reduce((acc, x) => acc + x.count, 0) || 1;
    const bar = document.createElement('div');
    bar.className = 'stack-bar';
    const legend = document.createElement('div');
    legend.className = 'stack-legend';

    items.forEach((it) => {
      const pct = (it.count / total) * 100;
      const color = CLIENT_COLORS[it.name] || '#6b7280';
      const seg = document.createElement('div');
      seg.className = 'stack-seg';
      seg.style.width = `${Math.max(1.2, pct)}%`;
      seg.style.background = color;
      seg.title = `${it.name}: ${fmtNum(it.count)} (${pct.toFixed(1)}%)`;
      if (onClick) seg.addEventListener('click', () => onClick(it.name));
      bar.appendChild(seg);

      const lg = document.createElement('span');
      lg.className = 'legend-item';
      const sw = document.createElement('i');
      sw.className = 'swatch';
      sw.style.background = color;
      const lbl = document.createElement('strong');
      lbl.textContent = it.name;
      const num = document.createElement('span');
      num.className = 'mono muted';
      num.textContent = `${fmtNum(it.count)} (${pct.toFixed(1)}%)`;
      lg.append(sw, lbl, document.createTextNode(' '), num);
      if (onClick) {
        lg.style.cursor = 'pointer';
        lg.addEventListener('click', () => onClick(it.name));
      }
      legend.appendChild(lg);
    });

    host.appendChild(bar);
    host.appendChild(legend);
  }

  window.Charts = {
    renderTimeline,
    renderBarList,
    renderClientMix,
    fmtBytes,
  };
})();
