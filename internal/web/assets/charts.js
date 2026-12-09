(() => {
  const { escapeHtml, fmtNum, fmtBytes, fmtShortTime, fmtTime, countryFlag } = window.API;

  const CLIENT_COLORS = {
    human: '#4456b5',
    ai_bot: '#b88427',
    search_bot: '#2a855a',
    seo_bot: '#8a56c2',
    cli: '#0e8599',
    monitor: '#5b718c',
    bot: '#c64336',
    empty: '#9aa5c2',
  };

  function emptyState(el) {
    el.innerHTML = `<div class="muted small">${escapeHtml(window.I18N.t('empty.noData'))}</div>`;
  }

  function renderTimeline(host, series, bucketSec) {
    host.innerHTML = '';
    if (!series || series.length === 0) {
      emptyState(host);
      return;
    }

    const W = 920;
    const H = 220;
    const padL = 46;
    const padR = 14;
    const padT = 16;
    const padB = 30;
    const plotW = W - padL - padR;
    const plotH = H - padT - padB;

    const maxVal = Math.max(1, ...series.map((d) => d.count));
    const step = plotW / Math.max(1, series.length);
    const barW = Math.max(2, Math.min(24, step * 0.72));

    let grid = '';
    const tickCount = Math.min(4, maxVal);
    for (let i = 0; i <= tickCount; i++) {
      const val = Math.round((maxVal * (tickCount - i)) / tickCount);
      const y = padT + plotH - (val / maxVal) * plotH;
      grid += `<line x1="${padL}" y1="${y}" x2="${W - padR}" y2="${y}" stroke="var(--border)" stroke-dasharray="3,3" stroke-width="1"/>`;
      grid += `<text x="${padL - 8}" y="${y + 4}" text-anchor="end" font-size="10.5" fill="var(--text-muted)">${fmtNum(val)}</text>`;
    }

    let bars = '';
    let labels = '';
    const labelEvery = Math.max(1, Math.ceil(series.length / 8));

    series.forEach((pt, idx) => {
      const x = padL + idx * step + (step - barW) / 2;
      const totalH = (pt.count / maxVal) * plotH;
      const botH = (pt.bot_count / maxVal) * plotH;
      const errH = (pt.error_count / maxVal) * plotH;
      const yTotal = padT + plotH - totalH;
      const yBot = padT + plotH - botH;
      const yErr = padT + plotH - errH;

      bars += `<g class="tl-bar" data-idx="${idx}">`;
      bars += `<rect x="${padL + idx * step}" y="${padT}" width="${step}" height="${plotH}" fill="transparent"/>`;
      bars += `<rect x="${x}" y="${yTotal}" width="${barW}" height="${Math.max(1, totalH)}" rx="2" fill="var(--accent)" opacity="0.82"/>`;
      if (pt.bot_count > 0) {
        bars += `<rect x="${x}" y="${yBot}" width="${barW}" height="${Math.max(1, botH)}" rx="2" fill="var(--bot)" opacity="0.85"/>`;
      }
      if (pt.error_count > 0) {
        bars += `<rect x="${x}" y="${yErr}" width="${barW}" height="${Math.max(1, errH)}" rx="2" fill="var(--danger)" opacity="0.92"/>`;
      }
      bars += `</g>`;

      if (idx % labelEvery === 0 || idx === series.length - 1) {
        const lx = padL + idx * step + step / 2;
        labels += `<text x="${lx}" y="${H - 8}" text-anchor="middle" font-size="10.5" fill="var(--text-muted)">${escapeHtml(fmtShortTime(pt.ts_unix, bucketSec))}</text>`;
      }
    });

    host.innerHTML = `<svg class="chart-svg" viewBox="0 0 ${W} ${H}" preserveAspectRatio="none">${grid}${bars}${labels}</svg><div class="chart-tooltip hidden"></div>`;
    const tip = host.querySelector('.chart-tooltip');

    host.querySelectorAll('.tl-bar').forEach((g) => {
      g.addEventListener('mouseenter', (ev) => {
        const pt = series[Number(g.getAttribute('data-idx'))];
        if (!pt) return;
        tip.innerHTML = `<strong>${escapeHtml(fmtTime(pt.ts_unix))}</strong><br>Total: <b>${fmtNum(pt.count)}</b> · Bots: <b>${fmtNum(pt.bot_count)}</b> · Errors: <b>${fmtNum(pt.error_count)}</b>`;
        tip.classList.remove('hidden');
        positionTooltip(host, tip, ev);
      });
      g.addEventListener('mousemove', (ev) => positionTooltip(host, tip, ev));
      g.addEventListener('mouseleave', () => tip.classList.add('hidden'));
    });
  }

  function positionTooltip(container, tip, ev) {
    const rect = container.getBoundingClientRect();
    let x = ev.clientX - rect.left + 12;
    let y = ev.clientY - rect.top - 12;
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
          <span class="bar-val">${valText}</span>
        </div>
        <div class="bar-track"><div class="bar-fill ${fillClass}"></div></div>`;
      row.querySelector('.bar-fill').style.width = `${pct}%`;
      if (opts.onClick) {
        row.addEventListener('click', () => opts.onClick(it));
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
      seg.style.width = `${Math.max(0.8, pct)}%`;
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

  // Simplified equirectangular world land silhouettes (viewBox 0 0 1000 500)
  const WORLD_LAND_PATHS = [
    // North America
    'M70,70 L170,65 L245,95 L290,125 L265,175 L230,210 L195,235 L175,220 L150,185 L120,165 L85,120 Z',
    // Greenland
    'M315,35 L395,30 L410,75 L360,105 L325,85 Z',
    // South America
    'M245,255 L295,260 L345,310 L330,375 L290,445 L265,440 L250,365 L235,300 Z',
    // Europe
    'M455,70 L535,62 L585,88 L560,138 L515,152 L475,148 L450,122 Z',
    // Africa
    'M455,175 L540,170 L605,215 L615,280 L565,375 L520,390 L485,320 L450,245 Z',
    // Asia
    'M575,65 L750,62 L875,92 L880,155 L825,215 L775,245 L715,220 L660,235 L605,195 L575,145 Z',
    // Japan / Islands
    'M855,140 L875,145 L868,175 L850,170 Z',
    // SE Asia / Indonesia
    'M760,255 L825,268 L845,288 L795,292 L755,272 Z',
    // Australia
    'M790,325 L885,320 L908,378 L865,412 L795,392 Z',
  ];

  function renderWorldMap(host, countries, onCountryClick) {
    host.innerHTML = '';
    const W = 1000;
    const H = 500;
    const maxCount = Math.max(1, ...(countries || []).map((c) => c.count));

    const land = WORLD_LAND_PATHS.map((d) => `<path class="map-land" d="${d}"/>`).join('');
    let graticule = '';
    for (let x = 100; x < W; x += 100) {
      graticule += `<line x1="${x}" y1="0" x2="${x}" y2="${H}" stroke="var(--border)" stroke-width="0.6" opacity="0.45"/>`;
    }
    for (let y = 100; y < H; y += 100) {
      graticule += `<line x1="0" y1="${y}" x2="${W}" y2="${y}" stroke="var(--border)" stroke-width="0.6" opacity="0.45"/>`;
    }

    const bubbles = (countries || []).map((c, idx) => {
      const cx = ((c.lon + 180) / 360) * W;
      const cy = ((90 - c.lat) / 180) * H;
      const r = 5 + Math.sqrt(c.count / maxCount) * 20;
      return `<circle class="map-bubble" data-idx="${idx}" cx="${cx.toFixed(1)}" cy="${cy.toFixed(1)}" r="${r.toFixed(1)}"/>`;
    }).join('');

    host.innerHTML = `<svg class="map-svg" viewBox="0 0 ${W} ${H}">${graticule}${land}${bubbles}</svg><div class="chart-tooltip hidden"></div>`;
    const tip = host.querySelector('.chart-tooltip');

    host.querySelectorAll('.map-bubble').forEach((el) => {
      el.addEventListener('mouseenter', (ev) => {
        const c = countries[Number(el.getAttribute('data-idx'))];
        if (!c) return;
        tip.innerHTML = `<strong>${countryFlag(c.country_code)} ${escapeHtml(c.country || c.country_code)}</strong><br>Requests: <b>${fmtNum(c.count)}</b> · Unique IPs: <b>${fmtNum(c.unique_ips)}</b>`;
        tip.classList.remove('hidden');
        positionTooltip(host, tip, ev);
      });
      el.addEventListener('mousemove', (ev) => positionTooltip(host, tip, ev));
      el.addEventListener('mouseleave', () => tip.classList.add('hidden'));
      el.addEventListener('click', () => {
        const c = countries[Number(el.getAttribute('data-idx'))];
        if (c && onCountryClick) onCountryClick(c.country_code);
      });
    });
  }

  window.Charts = {
    renderTimeline,
    renderBarList,
    renderClientMix,
    renderWorldMap,
    fmtBytes,
  };
})();
