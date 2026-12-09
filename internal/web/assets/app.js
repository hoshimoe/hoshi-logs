(() => {
  const { request, escapeHtml, fmtNum, fmtBytes, fmtTime, countryFlag, statusBadgeClass, toast, openModal, closeModal } = window.API;
  const { renderTimeline, renderBarList, renderClientMix } = window.Charts;

  const state = {
    tab: 'overview',
    servers: [],
    selectedServer: '',
    range: '24h',
    page: 0,
    pageSize: 50,
    totalRequests: 0,
    filters: {
      q: '', ip: '', path: '', vhost: '', status: '', client_type: '', network: '', country: '',
    },
    stats: null,
    geo: { countries: [], cities: [], total: 0 },
    heroGlobe: null,
    expandedGlobe: null,
    globeOverlayOpen: false,
    globeSelectedCountry: '',
    globeArcsOn: true,
    globeSpinOn: true,
  };

  function buildQueryParams(extra = {}) {
    const p = new URLSearchParams();
    if (state.selectedServer) p.set('server', state.selectedServer);
    if (state.range) p.set('range', state.range);
    Object.entries(state.filters).forEach(([k, v]) => {
      if (v && String(v).trim() !== '') p.set(k, String(v).trim());
    });
    Object.entries(extra).forEach(([k, v]) => {
      if (v !== undefined && v !== null && v !== '') p.set(k, String(v));
    });
    return p.toString();
  }

  function applyQuickFilter(key, val) {
    state.filters[key] = val;
    syncFilterInputs();
    renderFilterChips();
    state.page = 0;
    refreshActiveTab();
  }

  function syncFilterInputs() {
    document.getElementById('f-search').value = state.filters.q;
    document.getElementById('f-ip').value = state.filters.ip;
    document.getElementById('f-path').value = state.filters.path;
    document.getElementById('f-vhost').value = state.filters.vhost;
    document.getElementById('f-status').value = state.filters.status;
    document.getElementById('f-client-type').value = state.filters.client_type;
    document.getElementById('f-network').value = state.filters.network;
    document.getElementById('f-country').value = state.filters.country;
  }

  function readFilterInputs() {
    state.filters.q = document.getElementById('f-search').value.trim();
    state.filters.ip = document.getElementById('f-ip').value.trim();
    state.filters.path = document.getElementById('f-path').value.trim();
    state.filters.vhost = document.getElementById('f-vhost').value.trim();
    state.filters.status = document.getElementById('f-status').value.trim();
    state.filters.client_type = document.getElementById('f-client-type').value;
    state.filters.network = document.getElementById('f-network').value;
    state.filters.country = document.getElementById('f-country').value.trim();
  }

  function renderFilterChips() {
    const host = document.getElementById('active-filter-chips');
    host.innerHTML = '';
    const active = Object.entries(state.filters).filter(([, v]) => v);
    if (active.length === 0) {
      host.classList.add('hidden');
      return;
    }
    host.classList.remove('hidden');
    active.forEach(([k, v]) => {
      const chip = document.createElement('span');
      chip.className = 'chip';
      chip.innerHTML = `<span>${escapeHtml(k)}: ${escapeHtml(v)}</span>`;
      const btn = document.createElement('button');
      btn.textContent = '×';
      btn.addEventListener('click', () => applyQuickFilter(k, ''));
      chip.appendChild(btn);
      host.appendChild(chip);
    });
  }

  function renderServerPills() {
    const host = document.getElementById('server-pills');
    host.innerHTML = '';

    const allPill = document.createElement('button');
    allPill.className = `server-pill ${state.selectedServer === '' ? 'active' : ''}`;
    allPill.innerHTML = `<span>${escapeHtml(window.I18N.t('servers.all'))}</span><span class="mono small muted">${state.servers.length}</span>`;
    allPill.addEventListener('click', () => {
      state.selectedServer = '';
      state.page = 0;
      renderServerPills();
      refreshActiveTab();
    });
    host.appendChild(allPill);

    state.servers.forEach((srv) => {
      const pill = document.createElement('button');
      pill.className = `server-pill ${state.selectedServer === srv.id ? 'active' : ''}`;
      const dotCls = srv.tailing ? 'tailing' : (srv.last_status || 'idle');
      pill.innerHTML = `<span class="pill-dot ${escapeHtml(dotCls)}"></span><span>${escapeHtml(srv.name)}</span>`;
      pill.addEventListener('click', () => {
        state.selectedServer = srv.id;
        state.page = 0;
        renderServerPills();
        refreshActiveTab();
      });
      host.appendChild(pill);
    });
  }

  // --- 3D Observatory Globe Lifecycle & Drill-down Drawer ---

  function initHeroGlobe() {
    const canvas = document.getElementById('hero-globe-canvas');
    if (!canvas || state.heroGlobe) return;
    state.heroGlobe = new window.ObservatoryGlobe(canvas, {
      tooltipEl: document.getElementById('hero-globe-tooltip'),
      compact: true,
      allowZoom: false,
      autoSpin: true,
      onSelectCountry: (country) => openExpandedGlobe(country.country_code),
      onExpand: (code) => openExpandedGlobe(code || ''),
    });
  }

  function openExpandedGlobe(initialCountryCode = '') {
    const overlay = document.getElementById('globe-overlay');
    overlay.classList.remove('hidden');
    state.globeOverlayOpen = true;
    state.globeSelectedCountry = (initialCountryCode || '').toUpperCase();

    if (!state.expandedGlobe) {
      state.expandedGlobe = new window.ObservatoryGlobe(document.getElementById('expanded-globe-canvas'), {
        tooltipEl: document.getElementById('expanded-globe-tooltip'),
        compact: false,
        allowZoom: true,
        autoSpin: state.globeSpinOn,
        onSelectCountry: (country) => selectCountryInExpandedGlobe(country.country_code),
      });
    }
    state.expandedGlobe.setData(state.geo.countries, state.geo.cities);
    state.expandedGlobe.setShowArcs(state.globeArcsOn);
    state.expandedGlobe.setAutoSpin(state.globeSpinOn);

    updateExpandedGlobeSummary();
    if (state.globeSelectedCountry) {
      selectCountryInExpandedGlobe(state.globeSelectedCountry);
    } else {
      state.expandedGlobe.setSelectedCountry('');
      renderGlobalDistributionDrawer();
    }
  }

  function closeExpandedGlobe() {
    document.getElementById('globe-overlay').classList.add('hidden');
    state.globeOverlayOpen = false;
  }

  function updateExpandedGlobeSummary() {
    const countries = state.geo.countries || [];
    const el = document.getElementById('expanded-globe-summary');
    if (el) {
      el.textContent = `${countries.length} ${window.I18N.t('kpi.subCountries')} · ${fmtNum(state.geo.total)} reqs`;
    }
  }

  function renderGlobalDistributionDrawer() {
    const drawer = document.getElementById('globe-dist-drawer');
    const countries = state.geo.countries || [];
    const total = state.geo.total || 0;
    drawer.innerHTML = '';

    const head = document.createElement('div');
    head.className = 'dist-section';
    head.innerHTML = `<span class="editorial-kicker">${escapeHtml(window.I18N.t('globe.kicker'))}</span><h4>${escapeHtml(window.I18N.t('globe.topOrigins'))} (${countries.length})</h4>`;
    drawer.appendChild(head);

    if (countries.length === 0) {
      const empty = document.createElement('div');
      empty.className = 'status-box muted';
      empty.textContent = window.I18N.t('globe.noGeo');
      drawer.appendChild(empty);
      return;
    }

    const listHost = document.createElement('div');
    drawer.appendChild(listHost);
    renderBarList(
      listHost,
      countries.map((c) => ({ name: c.country || c.country_code, count: c.count, raw: c })),
      {
        fillClass: 'gold',
        labelFn: (it) => {
          const r = it.raw;
          return `${countryFlag(r.country_code)} ${escapeHtml(r.country || r.country_code)} <span class="mono muted small">${escapeHtml(r.country_code)}</span>`;
        },
        valFn: (it) => {
          const pct = total > 0 ? ((it.count / total) * 100).toFixed(1) : '0.0';
          return `${fmtNum(it.count)} · ${pct}%`;
        },
        onClick: (it) => selectCountryInExpandedGlobe(it.raw.country_code),
      }
    );
  }

  async function selectCountryInExpandedGlobe(code) {
    const cc = (code || '').toUpperCase();
    state.globeSelectedCountry = cc;
    if (state.expandedGlobe) {
      state.expandedGlobe.setSelectedCountry(cc);
    }

    const drawer = document.getElementById('globe-dist-drawer');
    drawer.innerHTML = `<div class="muted small">Loading ${escapeHtml(cc)} distribution...</div>`;

    try {
      const detail = await request('/api/geo/detail?' + buildQueryParams({ country: cc }));
      renderCountryDetailDrawer(detail);
    } catch (err) {
      drawer.innerHTML = `<div class="server-error">${escapeHtml(err.message)}</div>`;
    }
  }

  function renderCountryDetailDrawer(d) {
    const drawer = document.getElementById('globe-dist-drawer');
    drawer.innerHTML = '';

    const backRow = document.createElement('div');
    backRow.className = 'dist-back-row';
    const backBtn = document.createElement('button');
    backBtn.className = 'link-btn';
    backBtn.textContent = window.I18N.t('globe.allCountries');
    backBtn.addEventListener('click', () => {
      state.globeSelectedCountry = '';
      if (state.expandedGlobe) {
        state.expandedGlobe.setSelectedCountry('');
        state.expandedGlobe.resetView();
      }
      renderGlobalDistributionDrawer();
    });

    const filterBtn = document.createElement('button');
    filterBtn.className = 'pill-action';
    filterBtn.textContent = window.I18N.t('globe.filterCountry');
    filterBtn.addEventListener('click', () => {
      closeExpandedGlobe();
      applyQuickFilter('country', d.country_code);
    });
    backRow.append(backBtn, filterBtn);
    drawer.appendChild(backRow);

    const head = document.createElement('div');
    head.className = 'dist-country-head';
    head.innerHTML = `
      <span class="dist-flag">${countryFlag(d.country_code)}</span>
      <div>
        <div class="dist-country-name">${escapeHtml(d.country || d.country_code)}</div>
        <div class="mono small muted">${escapeHtml(d.country_code)} · ${fmtBytes(d.total_bytes)}</div>
      </div>`;
    drawer.appendChild(head);

    const botPct = d.total_requests > 0 ? ((d.bot_count / d.total_requests) * 100).toFixed(1) : '0.0';
    const errPct = d.total_requests > 0 ? ((d.error_count / d.total_requests) * 100).toFixed(1) : '0.0';
    const kpi = document.createElement('div');
    kpi.className = 'dist-kpi-mini';
    kpi.innerHTML = `
      <div class="metric-cell"><span class="metric-label">${escapeHtml(window.I18N.t('kpi.requests'))}</span><span class="metric-val">${fmtNum(d.total_requests)}</span></div>
      <div class="metric-cell"><span class="metric-label">${escapeHtml(window.I18N.t('kpi.uniqueIPs'))}</span><span class="metric-val">${fmtNum(d.unique_ips)}</span></div>
      <div class="metric-cell"><span class="metric-label">Bot / Err</span><span class="metric-val">${botPct}%</span><span class="metric-sub">${errPct}% err</span></div>`;
    drawer.appendChild(kpi);

    // Cities / Regions
    if (d.cities && d.cities.length > 0) {
      const sec = document.createElement('div');
      sec.className = 'dist-section';
      sec.innerHTML = `<h4>${escapeHtml(window.I18N.t('globe.cities'))}</h4>`;
      const host = document.createElement('div');
      renderBarList(
        host,
        d.cities.map((c) => {
          const label = (c.city && c.region && c.city !== c.region)
            ? `${c.city}, ${c.region}`
            : (c.city || c.region || d.country);
          return { name: label, count: c.count, raw: c };
        }),
        {
          fillClass: 'gold',
          valFn: (it) => `${fmtNum(it.count)} · ${fmtNum(it.raw.unique_ips)} IP`,
          onClick: (it) => {
            if (state.expandedGlobe && (it.raw.lat || it.raw.lon)) {
              state.expandedGlobe.flyTo(it.raw.lat, it.raw.lon);
            }
          },
        }
      );
      sec.appendChild(host);
      drawer.appendChild(sec);
    }

    // Client composition
    if (d.top_client_types && d.top_client_types.length > 0) {
      const sec = document.createElement('div');
      sec.className = 'dist-section';
      sec.innerHTML = `<h4>${escapeHtml(window.I18N.t('globe.clients'))}</h4>`;
      const host = document.createElement('div');
      renderClientMix(host, d.top_client_types, (ct) => {
        closeExpandedGlobe();
        state.filters.country = d.country_code;
        applyQuickFilter('client_type', ct);
      });
      sec.appendChild(host);
      drawer.appendChild(sec);
    }

    // Receiving servers
    if (d.by_server && d.by_server.length > 0) {
      const sec = document.createElement('div');
      sec.className = 'dist-section';
      sec.innerHTML = `<h4>${escapeHtml(window.I18N.t('globe.servers'))}</h4>`;
      const host = document.createElement('div');
      renderBarList(
        host,
        d.by_server.map((s) => ({ name: s.server_name, count: s.count, bytes: s.bytes })),
        { valFn: (it) => `${fmtNum(it.count)} · ${fmtBytes(it.bytes)}` }
      );
      sec.appendChild(host);
      drawer.appendChild(sec);
    }

    // Top ASN / Orgs
    if (d.top_orgs && d.top_orgs.length > 0) {
      const sec = document.createElement('div');
      sec.className = 'dist-section';
      sec.innerHTML = `<h4>${escapeHtml(window.I18N.t('globe.orgs'))}</h4>`;
      const host = document.createElement('div');
      renderBarList(host, d.top_orgs, {
        fillClass: 'bot',
        labelFn: (it) => `${escapeHtml(it.name)} ${it.extra ? `<span class="badge badge-subtle mono">${escapeHtml(it.extra)}</span>` : ''}`,
      });
      sec.appendChild(host);
      drawer.appendChild(sec);
    }

    // Top Paths
    if (d.top_paths && d.top_paths.length > 0) {
      const sec = document.createElement('div');
      sec.className = 'dist-section';
      sec.innerHTML = `<h4>${escapeHtml(window.I18N.t('globe.paths'))}</h4>`;
      const host = document.createElement('div');
      renderBarList(host, d.top_paths, {
        onClick: (it) => {
          closeExpandedGlobe();
          state.filters.country = d.country_code;
          applyQuickFilter('path', it.name);
        },
      });
      sec.appendChild(host);
      drawer.appendChild(sec);
    }
  }

  // --- Data Loaders ---

  async function loadServers() {
    try {
      const res = await request('/api/servers');
      state.servers = res.servers || [];
      renderServerPills();
      const emptyHero = document.getElementById('onboarding-banner');
      const showOnboard = state.servers.length === 0 && ['overview', 'attribution', 'requests'].includes(state.tab);
      emptyHero.classList.toggle('hidden', !showOnboard);
      if (state.tab === 'servers') {
        window.ServersUI.renderServerCards(document.getElementById('server-cards'), state.servers, reloadAll);
      }
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  async function loadStatsAndGeo() {
    try {
      const qs = buildQueryParams();
      const [stats, geo] = await Promise.all([
        request('/api/stats?' + qs),
        request('/api/geo?' + qs),
      ]);
      state.stats = stats;
      state.geo = {
        countries: (geo && geo.countries) || [],
        cities: (geo && geo.cities) || [],
        total: (geo && geo.total) || 0,
      };
      renderOverview(stats);
      renderAttribution(stats);
      syncGlobes();
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  function syncGlobes() {
    const countries = state.geo.countries || [];
    const cities = state.geo.cities || [];
    const meta = document.getElementById('hero-globe-meta');
    if (meta) {
      meta.textContent = countries.length > 0
        ? `${countries.length} ${window.I18N.t('kpi.subCountries')} · ${fmtNum(state.geo.total)} reqs`
        : window.I18N.t('empty.noData');
    }
    if (state.heroGlobe) {
      state.heroGlobe.setData(countries, cities);
    }
    if (state.expandedGlobe) {
      state.expandedGlobe.setData(countries, cities);
      if (state.globeOverlayOpen) {
        updateExpandedGlobeSummary();
        if (state.globeSelectedCountry) {
          selectCountryInExpandedGlobe(state.globeSelectedCountry);
        } else {
          renderGlobalDistributionDrawer();
        }
      }
    }

    // Hero Top Origins preview list
    const previewHost = document.getElementById('hero-origins-list');
    if (previewHost) {
      if (countries.length === 0) {
        previewHost.innerHTML = `<div class="muted small">${escapeHtml(window.I18N.t('globe.noGeo'))}</div>`;
      } else {
        const total = state.geo.total || 1;
        renderBarList(
          previewHost,
          countries.slice(0, 5).map((c) => ({ name: c.country || c.country_code, count: c.count, raw: c })),
          {
            fillClass: 'gold',
            labelFn: (it) => `${countryFlag(it.raw.country_code)} ${escapeHtml(it.name)}`,
            valFn: (it) => `${fmtNum(it.count)} · ${((it.count / total) * 100).toFixed(1)}%`,
            onClick: (it) => {
              if (state.heroGlobe) state.heroGlobe.flyTo(it.raw.lat, it.raw.lon);
              openExpandedGlobe(it.raw.country_code);
            },
          }
        );
      }
    }
  }

  function renderOverview(s) {
    const errRate = s.total_requests > 0 ? ((s.error_count / s.total_requests) * 100).toFixed(1) : '0.0';
    const botRate = s.total_requests > 0 ? ((s.bot_count / s.total_requests) * 100).toFixed(1) : '0.0';
    const activeSrvs = (s.by_server || []).length;
    const resolvedCountries = (state.geo.countries || []).length;

    document.getElementById('hero-total-requests').textContent = fmtNum(s.total_requests);
    document.getElementById('hero-total-sub').textContent = `${activeSrvs} ${window.I18N.t('kpi.subServers')} · ${resolvedCountries} ${window.I18N.t('kpi.subCountries')}`;

    document.getElementById('kpi-grid').innerHTML = `
      <div class="metric-cell">
        <span class="metric-label">${escapeHtml(window.I18N.t('kpi.uniqueIPs'))}</span>
        <span class="metric-val">${fmtNum(s.unique_ips)}</span>
        <span class="metric-sub">${resolvedCountries} ${escapeHtml(window.I18N.t('kpi.subCountries'))}</span>
      </div>
      <div class="metric-cell">
        <span class="metric-label">${escapeHtml(window.I18N.t('kpi.bandwidth'))}</span>
        <span class="metric-val">${fmtBytes(s.total_bytes)}</span>
        <span class="metric-sub">${escapeHtml(window.I18N.t('kpi.subBytes'))}</span>
      </div>
      <div class="metric-cell">
        <span class="metric-label">${escapeHtml(window.I18N.t('kpi.errorRate'))}</span>
        <span class="metric-val">${errRate}%</span>
        <span class="metric-sub">${fmtNum(s.error_count)} ${escapeHtml(window.I18N.t('kpi.subErrors'))}</span>
      </div>
      <div class="metric-cell">
        <span class="metric-label">${escapeHtml(window.I18N.t('kpi.botShare'))}</span>
        <span class="metric-val">${botRate}%</span>
        <span class="metric-sub">${fmtNum(s.bot_count)} ${escapeHtml(window.I18N.t('kpi.subBots'))}</span>
      </div>
      <div class="metric-cell">
        <span class="metric-label">${escapeHtml(window.I18N.t('kpi.latency'))}</span>
        <span class="metric-val">${s.avg_req_time_ms > 0 ? Math.round(s.avg_req_time_ms) + ' ms' : '—'}</span>
        <span class="metric-sub">${escapeHtml(window.I18N.t('kpi.subLatency'))}</span>
      </div>`;

    renderTimeline(document.getElementById('chart-timeline'), s.time_series, s.bucket_seconds);

    renderBarList(
      document.getElementById('chart-by-server'),
      (s.by_server || []).map((x) => ({ name: x.server_name, count: x.count, id: x.server_id, bytes: x.bytes })),
      {
        valFn: (it) => `${fmtNum(it.count)} · ${fmtBytes(it.bytes)}`,
        onClick: (it) => { state.selectedServer = it.id; renderServerPills(); refreshActiveTab(); },
      }
    );

    renderBarList(document.getElementById('chart-statuses'), s.top_statuses, {
      fillClassFn: (it) => {
        const n = Number(it.name);
        if (n >= 500) return 'error';
        if (n >= 400) return 'gold';
        if (n >= 200 && n < 300) return 'success';
        return '';
      },
      onClick: (it) => applyQuickFilter('status', it.name),
    });

    renderBarList(document.getElementById('chart-paths'), s.top_paths, {
      onClick: (it) => applyQuickFilter('path', it.name),
    });

    renderBarList(document.getElementById('chart-vhosts'), s.top_vhosts, {
      fillClass: 'gold',
      onClick: (it) => applyQuickFilter('vhost', it.name),
    });

    renderBarList(document.getElementById('chart-referers'), s.top_referers, {
      onClick: (it) => applyQuickFilter('q', it.name),
    });

    renderBarList(
      document.getElementById('chart-ips'),
      (s.top_ips || []).map((x) => ({ name: x.ip, count: x.count, raw: x })),
      {
        labelFn: (it) => {
          const r = it.raw;
          const flag = countryFlag(r.country_code);
          const org = r.org ? ` <span class="muted small">${escapeHtml(r.org)}</span>` : '';
          const net = r.network_type && r.network_type !== 'unknown' ? ` <span class="badge badge-subtle">${escapeHtml(r.network_type)}</span>` : '';
          return `<span class="mono">${flag ? flag + ' ' : ''}${escapeHtml(r.ip)}</span>${net}${org}`;
        },
        onClick: (it) => applyQuickFilter('ip', it.name),
      }
    );
  }

  function renderAttribution(s) {
    renderClientMix(document.getElementById('chart-client-mix'), s.top_client_types, (ct) => applyQuickFilter('client_type', ct));
    renderBarList(document.getElementById('chart-bots'), s.top_bots, {
      fillClass: 'bot',
      onClick: (it) => applyQuickFilter('q', it.name),
    });
    renderBarList(document.getElementById('chart-networks'), s.top_network_types, {
      fillClassFn: (it) => (it.name === 'cloud' ? 'gold' : it.name === 'cdn' ? 'bot' : 'success'),
      onClick: (it) => applyQuickFilter('network', it.name),
    });
    renderBarList(document.getElementById('chart-orgs'), s.top_orgs, {
      labelFn: (it) => `${escapeHtml(it.name)} ${it.extra ? `<span class="badge badge-subtle mono">${escapeHtml(it.extra)}</span>` : ''}`,
    });
    renderBarList(document.getElementById('chart-os'), s.top_os, {});
    renderBarList(document.getElementById('chart-browsers'), s.top_browsers, { fillClass: 'gold' });
  }

  async function loadRequests() {
    try {
      const offset = state.page * state.pageSize;
      const res = await request('/api/requests?' + buildQueryParams({ limit: state.pageSize, offset }));
      state.totalRequests = res.total || 0;
      const totalPages = Math.max(1, Math.ceil(state.totalRequests / state.pageSize));
      document.getElementById('req-count-label').textContent = `${fmtNum(state.totalRequests)} total`;
      document.getElementById('req-page-label').textContent = `${state.page + 1} / ${totalPages}`;
      document.getElementById('btn-prev-page').disabled = state.page <= 0;
      document.getElementById('btn-next-page').disabled = state.page + 1 >= totalPages;

      const tbody = document.getElementById('requests-tbody');
      tbody.innerHTML = '';
      if (!res.rows || res.rows.length === 0) {
        tbody.innerHTML = `<tr><td colspan="7" class="muted small">${escapeHtml(window.I18N.t('empty.noData'))}</td></tr>`;
        return;
      }
      res.rows.forEach((row) => {
        const tr = document.createElement('tr');
        tr.className = 'clickable';
        const fullPath = row.query ? `${row.path}?${row.query}` : row.path;
        const flag = countryFlag(row.country_code);
        const attrBadge = row.bot_name
          ? `<span class="badge badge-bot">${escapeHtml(row.bot_name)}</span>`
          : `<span class="badge badge-subtle">${escapeHtml(row.browser || row.client_type)} · ${escapeHtml(row.os)}</span>`;
        const netBadge = row.org
          ? `<div class="small muted">${row.asn ? 'AS' + row.asn + ' · ' : ''}${escapeHtml(row.org)}</div>`
          : '';
        tr.innerHTML = `
          <td class="mono small">${escapeHtml(fmtTime(row.ts_unix))}</td>
          <td><span class="badge badge-accent">${escapeHtml(row.server_name)}</span></td>
          <td><span class="badge ${statusBadgeClass(row.status)} mono">${row.status}</span>${row.req_time_ms > 0 ? `<div class="small muted mono">${row.req_time_ms}ms</div>` : ''}</td>
          <td>
            <span class="mono req-path" title="${escapeHtml(fullPath)}"><strong>${escapeHtml(row.method)}</strong> ${escapeHtml(fullPath)}</span>
            ${row.vhost ? `<span class="small muted">${escapeHtml(row.vhost)}</span>` : ''}
          </td>
          <td class="mono small">${flag ? flag + ' ' : ''}${escapeHtml(row.ip)}${row.country ? `<div class="muted">${escapeHtml(row.country)}</div>` : ''}</td>
          <td>${attrBadge}${netBadge}</td>
          <td class="mono small">${fmtBytes(row.body_bytes)}</td>`;
        tr.addEventListener('click', () => openRequestDetail(row));
        tbody.appendChild(tr);
      });
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  function openRequestDetail(row) {
    const body = document.createElement('pre');
    body.className = 'code-out';
    body.textContent = JSON.stringify(row, null, 2);
    const foot = document.createElement('div');
    foot.className = 'form-actions';
    const bFilterIP = document.createElement('button');
    bFilterIP.className = 'btn btn-secondary btn-sm';
    bFilterIP.textContent = `Filter IP: ${row.ip}`;
    bFilterIP.addEventListener('click', () => { closeModal(); applyQuickFilter('ip', row.ip); });
    const bClose = document.createElement('button');
    bClose.className = 'btn btn-primary btn-sm';
    bClose.textContent = 'Close';
    bClose.addEventListener('click', closeModal);
    foot.append(bFilterIP, bClose);
    openModal({ title: `${row.method} ${row.path} (${row.status})`, bodyEl: body, footerEl: foot });
  }

  async function loadSyncRuns() {
    try {
      const res = await request('/api/sync/runs?limit=30');
      window.ServersUI.renderSyncRuns(document.getElementById('sync-runs-tbody'), res.runs || []);
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  async function loadSettings() {
    try {
      const res = await request('/api/settings');
      const s = res.settings || {};
      document.getElementById('s-geo-mode').value = s.geo_mode || 'hybrid';
      document.getElementById('s-city-mmdb').value = s.mmdb_city_path || '';
      document.getElementById('s-asn-mmdb').value = s.mmdb_asn_path || '';
      document.getElementById('s-geo-endpoint').value = s.geo_endpoint || '';
      document.getElementById('s-ssh-config').value = s.ssh_config_path || '';
      document.getElementById('s-known-hosts').value = s.known_hosts_path || '';
      document.getElementById('s-retention').value = s.retention_days ?? 90;
      document.getElementById('s-auto-sync').checked = Boolean(s.auto_sync_on_start);
      renderGeoStatus(res.geo_status);
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  function renderGeoStatus(gs) {
    const box = document.getElementById('geo-status-box');
    if (!gs) return;
    box.innerHTML = `
      <div><strong>Geo Mode:</strong> <span class="mono">${escapeHtml(gs.mode)}</span></div>
      <div>City/Country MMDB: ${gs.city_loaded ? '<span class="badge badge-ok">Loaded</span>' : (gs.city_error ? `<span class="badge badge-error">${escapeHtml(gs.city_error)}</span>` : '<span class="muted">Not configured</span>')}</div>
      <div>ASN MMDB: ${gs.asn_loaded ? '<span class="badge badge-ok">Loaded</span>' : (gs.asn_error ? `<span class="badge badge-error">${escapeHtml(gs.asn_error)}</span>` : '<span class="muted">Not configured</span>')}</div>`;
  }

  function switchTab(tab) {
    state.tab = tab;
    document.querySelectorAll('.nav-link').forEach((b) => b.classList.toggle('active', b.getAttribute('data-tab') === tab));
    document.querySelectorAll('.tab-panel').forEach((p) => p.classList.toggle('hidden', p.id !== `tab-${tab}`));
    const showContext = ['overview', 'attribution', 'requests'].includes(tab);
    document.getElementById('context-bar').classList.toggle('hidden', !showContext);
    if (!showContext) document.getElementById('filter-drawer').classList.add('hidden');
    document.getElementById('onboarding-banner').classList.toggle('hidden', state.servers.length > 0 || !showContext);
    refreshActiveTab();
  }

  async function refreshActiveTab() {
    switch (state.tab) {
      case 'overview':
      case 'attribution':
        await loadStatsAndGeo();
        break;
      case 'requests':
        await loadRequests();
        break;
      case 'servers':
        await loadServers();
        await loadSyncRuns();
        break;
      case 'settings':
        await loadSettings();
        break;
    }
  }

  async function reloadAll() {
    await loadServers();
    await refreshActiveTab();
  }

  function connectSSE() {
    const ind = document.getElementById('sse-indicator');
    const lbl = document.getElementById('sse-label');
    const es = new EventSource('/api/events/stream');
    let refreshTimer = null;

    es.onopen = () => {
      ind.classList.remove('offline');
      lbl.textContent = window.I18N.t('status.connected');
    };
    es.onerror = () => {
      ind.classList.add('offline');
      lbl.textContent = window.I18N.t('status.offline');
    };
    es.onmessage = (ev) => {
      try {
        const msg = JSON.parse(ev.data);
        if (['sync_finished', 'tail_batch', 'tail_started', 'tail_stopped'].includes(msg.type)) {
          clearTimeout(refreshTimer);
          refreshTimer = setTimeout(() => { reloadAll(); }, 500);
        }
      } catch (_) {}
    };
  }

  function applyTheme(scheme) {
    document.documentElement.setAttribute('data-color-scheme', scheme);
    const btn = document.getElementById('btn-theme');
    if (btn) btn.textContent = scheme === 'dark' ? '☀' : '☾';
  }

  function initTheme() {
    const saved = localStorage.getItem('hoshi_logs_theme');
    const prefersDark = window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches;
    applyTheme(saved || (prefersDark ? 'dark' : 'light'));
  }

  function bindEvents() {
    document.getElementById('brand-home').addEventListener('click', (ev) => {
      ev.preventDefault();
      switchTab('overview');
    });

    document.querySelectorAll('.nav-link').forEach((btn) => {
      btn.addEventListener('click', () => switchTab(btn.getAttribute('data-tab')));
    });

    document.querySelectorAll('#range-buttons .range-btn').forEach((btn) => {
      btn.addEventListener('click', () => {
        state.range = btn.getAttribute('data-range');
        state.page = 0;
        document.querySelectorAll('#range-buttons .range-btn').forEach((b) => b.classList.toggle('active', b === btn));
        refreshActiveTab();
      });
    });

    document.getElementById('btn-toggle-filters').addEventListener('click', () => {
      document.getElementById('filter-drawer').classList.toggle('hidden');
    });

    document.getElementById('btn-apply-filters').addEventListener('click', () => {
      readFilterInputs();
      renderFilterChips();
      state.page = 0;
      refreshActiveTab();
    });

    document.getElementById('btn-clear-filters').addEventListener('click', () => {
      Object.keys(state.filters).forEach((k) => { state.filters[k] = ''; });
      syncFilterInputs();
      renderFilterChips();
      state.page = 0;
      refreshActiveTab();
    });

    document.getElementById('btn-refresh').addEventListener('click', () => reloadAll());
    document.getElementById('btn-refresh-runs').addEventListener('click', () => loadSyncRuns());

    // 3D Globe Controls
    document.getElementById('btn-expand-globe').addEventListener('click', () => openExpandedGlobe(''));
    document.getElementById('btn-open-globe-dist').addEventListener('click', () => openExpandedGlobe(''));
    document.getElementById('btn-hero-reset').addEventListener('click', () => {
      if (state.heroGlobe) state.heroGlobe.resetView();
    });
    document.getElementById('btn-hero-spin').addEventListener('click', (ev) => {
      state.globeSpinOn = !state.globeSpinOn;
      if (state.heroGlobe) state.heroGlobe.setAutoSpin(state.globeSpinOn);
      if (state.expandedGlobe) state.expandedGlobe.setAutoSpin(state.globeSpinOn);
      const key = state.globeSpinOn ? 'globe.pause' : 'globe.spin';
      ev.currentTarget.textContent = window.I18N.t(key);
      document.getElementById('btn-exp-spin').textContent = window.I18N.t(key);
    });
    document.getElementById('btn-exp-spin').addEventListener('click', () => {
      document.getElementById('btn-hero-spin').click();
    });
    document.getElementById('btn-exp-arcs').addEventListener('click', (ev) => {
      state.globeArcsOn = !state.globeArcsOn;
      if (state.heroGlobe) state.heroGlobe.setShowArcs(state.globeArcsOn);
      if (state.expandedGlobe) state.expandedGlobe.setShowArcs(state.globeArcsOn);
      ev.currentTarget.style.opacity = state.globeArcsOn ? '1' : '0.5';
    });
    document.getElementById('btn-exp-close').addEventListener('click', closeExpandedGlobe);
    document.getElementById('globe-overlay').addEventListener('click', (ev) => {
      if (ev.target.id === 'globe-overlay') closeExpandedGlobe();
    });

    document.querySelectorAll('#globe-region-btns .range-btn').forEach((btn) => {
      btn.addEventListener('click', () => {
        const reg = btn.getAttribute('data-region');
        document.querySelectorAll('#globe-region-btns .range-btn').forEach((b) => b.classList.toggle('active', b === btn));
        const preset = window.GLOBE_REGIONS && window.GLOBE_REGIONS[reg];
        if (preset && state.expandedGlobe) {
          state.globeSelectedCountry = '';
          state.expandedGlobe.setSelectedCountry('');
          state.expandedGlobe.flyTo(preset.lat, preset.lon);
          renderGlobalDistributionDrawer();
        }
      });
    });

    document.getElementById('btn-sync-all').addEventListener('click', async (ev) => {
      const btn = ev.currentTarget;
      btn.disabled = true;
      const lbl = btn.querySelector('.btn-label');
      lbl.textContent = window.I18N.t('action.syncing');
      try {
        const res = await request('/api/sync/all', { method: 'POST' });
        const runs = res.runs || [];
        const inserted = runs.reduce((a, r) => a + (r.rows_inserted || 0), 0);
        const errs = runs.filter((r) => r.status !== 'ok').length;
        toast(`Synced ${runs.length} server(s): +${fmtNum(inserted)} rows${errs ? ` (${errs} error)` : ''}`, errs ? 'error' : 'ok');
        await reloadAll();
      } catch (err) {
        toast(err.message, 'error');
      } finally {
        btn.disabled = false;
        lbl.textContent = window.I18N.t('action.syncAll');
      }
    });

    document.getElementById('btn-theme').addEventListener('click', () => {
      const cur = document.documentElement.getAttribute('data-color-scheme');
      const next = cur === 'dark' ? 'light' : 'dark';
      applyTheme(next);
      localStorage.setItem('hoshi_logs_theme', next);
    });

    const langSelect = document.getElementById('lang-select');
    langSelect.value = window.I18N.lang;
    langSelect.addEventListener('change', () => {
      window.I18N.setLang(langSelect.value);
      renderServerPills();
      if (state.stats) {
        renderOverview(state.stats);
        renderAttribution(state.stats);
        syncGlobes();
      }
    });

    document.getElementById('btn-prev-page').addEventListener('click', () => {
      if (state.page > 0) { state.page--; loadRequests(); }
    });
    document.getElementById('btn-next-page').addEventListener('click', () => {
      state.page++;
      loadRequests();
    });

    document.getElementById('btn-add-server').addEventListener('click', () => window.ServersUI.openServerModal(null, reloadAll));
    document.getElementById('btn-onboard-add').addEventListener('click', () => window.ServersUI.openServerModal(null, reloadAll));
    document.getElementById('btn-import-ssh').addEventListener('click', () => window.ServersUI.openSSHImportModal(reloadAll));
    document.getElementById('btn-onboard-ssh-import').addEventListener('click', () => window.ServersUI.openSSHImportModal(reloadAll));

    document.getElementById('settings-form').addEventListener('submit', async (ev) => {
      ev.preventDefault();
      try {
        const res = await request('/api/settings', {
          method: 'PUT',
          body: {
            geo_mode: document.getElementById('s-geo-mode').value,
            mmdb_city_path: document.getElementById('s-city-mmdb').value.trim(),
            mmdb_asn_path: document.getElementById('s-asn-mmdb').value.trim(),
            geo_endpoint: document.getElementById('s-geo-endpoint').value.trim(),
            ssh_config_path: document.getElementById('s-ssh-config').value.trim(),
            known_hosts_path: document.getElementById('s-known-hosts').value.trim(),
            retention_days: Number(document.getElementById('s-retention').value) || 0,
            auto_sync_on_start: document.getElementById('s-auto-sync').checked,
          },
        });
        renderGeoStatus(res.geo_status);
        toast('Settings saved', 'ok');
      } catch (err) {
        toast(err.message, 'error');
      }
    });

    document.getElementById('btn-prune-now').addEventListener('click', async () => {
      try {
        const res = await request('/api/maintenance/prune', { method: 'POST' });
        toast(`Pruned ${fmtNum(res.deleted)} expired rows`, 'ok');
        await reloadAll();
      } catch (err) {
        toast(err.message, 'error');
      }
    });

    document.getElementById('btn-test-parser').addEventListener('click', async () => {
      const out = document.getElementById('pt-output');
      out.classList.remove('hidden');
      try {
        const res = await request('/api/parser/test', {
          method: 'POST',
          body: {
            format: {
              engine: document.getElementById('pt-engine').value,
              preset: document.getElementById('pt-preset').value,
              pattern: document.getElementById('pt-pattern').value.trim(),
            },
            line: document.getElementById('pt-line').value,
          },
        });
        out.textContent = JSON.stringify(res, null, 2);
      } catch (err) {
        out.textContent = err.message;
      }
    });

    document.getElementById('modal-close').addEventListener('click', closeModal);
    document.getElementById('modal-backdrop').addEventListener('click', (ev) => {
      if (ev.target.id === 'modal-backdrop') closeModal();
    });
    document.addEventListener('keydown', (ev) => {
      if (ev.key === 'Escape') {
        closeModal();
        closeExpandedGlobe();
      }
    });
  }

  async function boot() {
    initTheme();
    window.I18N.apply();
    bindEvents();
    initHeroGlobe();
    try {
      const h = await request('/api/health');
      document.getElementById('app-version').textContent = h.version || 'dev';
    } catch (_) {}
    await reloadAll();
    connectSSE();
  }

  document.addEventListener('DOMContentLoaded', boot);
})();
