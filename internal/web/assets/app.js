(() => {
  const { request, escapeHtml, fmtNum, fmtBytes, fmtTime, countryFlag, statusBadgeClass, toast, openModal, closeModal } = window.API;
  const { renderTimeline, renderBarList, renderClientMix, renderWorldMap } = window.Charts;

  const state = {
    tab: 'overview',
    servers: [],
    selectedServer: '', // '' = All Servers
    range: '24h',
    page: 0,
    pageSize: 50,
    totalRequests: 0,
    filters: {
      q: '', ip: '', path: '', vhost: '', status: '', client_type: '', network: '', country: '',
    },
    stats: null,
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
    allPill.innerHTML = `<span>${escapeHtml(window.I18N.t('servers.all'))}</span><span class="mono small">(${state.servers.length})</span>`;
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

  async function loadServers() {
    try {
      const res = await request('/api/servers');
      state.servers = res.servers || [];
      renderServerPills();
      const emptyHero = document.getElementById('onboarding-banner');
      emptyHero.classList.toggle('hidden', state.servers.length > 0 || state.tab === 'servers' || state.tab === 'settings');
      if (state.tab === 'servers') {
        window.ServersUI.renderServerCards(document.getElementById('server-cards'), state.servers, reloadAll);
      }
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  async function loadStats() {
    try {
      const stats = await request('/api/stats?' + buildQueryParams());
      state.stats = stats;
      renderOverview(stats);
      renderAttribution(stats);
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  function renderOverview(s) {
    const errRate = s.total_requests > 0 ? ((s.error_count / s.total_requests) * 100).toFixed(1) : '0.0';
    const botRate = s.total_requests > 0 ? ((s.bot_count / s.total_requests) * 100).toFixed(1) : '0.0';

    document.getElementById('kpi-grid').innerHTML = `
      <div class="kpi-card">
        <div class="kpi-label">${escapeHtml(window.I18N.t('kpi.requests'))}</div>
        <div class="kpi-value">${fmtNum(s.total_requests)}</div>
        <div class="kpi-sub">${(s.by_server || []).length} ${escapeHtml(window.I18N.t('kpi.subServers'))}</div>
      </div>
      <div class="kpi-card">
        <div class="kpi-label">${escapeHtml(window.I18N.t('kpi.uniqueIPs'))}</div>
        <div class="kpi-value">${fmtNum(s.unique_ips)}</div>
        <div class="kpi-sub">${(s.top_countries || []).filter((c) => c.extra).length} ${escapeHtml(window.I18N.t('kpi.subCountries'))}</div>
      </div>
      <div class="kpi-card">
        <div class="kpi-label">${escapeHtml(window.I18N.t('kpi.bandwidth'))}</div>
        <div class="kpi-value">${fmtBytes(s.total_bytes)}</div>
        <div class="kpi-sub">${escapeHtml(window.I18N.t('kpi.subBytes'))}</div>
      </div>
      <div class="kpi-card">
        <div class="kpi-label">${escapeHtml(window.I18N.t('kpi.errorRate'))}</div>
        <div class="kpi-value">${errRate}%</div>
        <div class="kpi-sub">${fmtNum(s.error_count)} ${escapeHtml(window.I18N.t('kpi.subErrors'))}</div>
      </div>
      <div class="kpi-card">
        <div class="kpi-label">${escapeHtml(window.I18N.t('kpi.botShare'))}</div>
        <div class="kpi-value">${botRate}%</div>
        <div class="kpi-sub">${fmtNum(s.bot_count)} ${escapeHtml(window.I18N.t('kpi.subBots'))}</div>
      </div>
      <div class="kpi-card">
        <div class="kpi-label">${escapeHtml(window.I18N.t('kpi.latency'))}</div>
        <div class="kpi-value">${s.avg_req_time_ms > 0 ? Math.round(s.avg_req_time_ms) + ' ms' : '—'}</div>
        <div class="kpi-sub">${escapeHtml(window.I18N.t('kpi.subLatency'))}</div>
      </div>`;

    renderTimeline(document.getElementById('chart-timeline'), s.time_series, s.bucket_seconds);

    renderBarList(
      document.getElementById('chart-by-server'),
      (s.by_server || []).map((x) => ({ name: x.server_name, count: x.count, id: x.server_id, bytes: x.bytes, errors: x.error_count })),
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
    renderBarList(document.getElementById('chart-browsers'), s.top_browsers, {});
  }

  async function loadMap() {
    try {
      const res = await request('/api/geo?' + buildQueryParams());
      const countries = res.countries || [];
      document.getElementById('map-summary').textContent = `${countries.length} countries · ${fmtNum(res.total)} geolocated requests`;
      renderWorldMap(document.getElementById('world-map-host'), countries, (cc) => {
        applyQuickFilter('country', cc);
        switchTab('requests');
      });
      renderBarList(
        document.getElementById('map-country-table'),
        countries.map((c) => ({ name: c.country || c.country_code, count: c.count, code: c.country_code, ips: c.unique_ips })),
        {
          labelFn: (it) => `${countryFlag(it.code)} ${escapeHtml(it.name)} <span class="mono muted small">${escapeHtml(it.code)}</span>`,
          valFn: (it) => `${fmtNum(it.count)} reqs · ${fmtNum(it.ips)} IPs`,
          onClick: (it) => { applyQuickFilter('country', it.code); switchTab('requests'); },
        }
      );
    } catch (err) {
      toast(err.message, 'error');
    }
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
    document.querySelectorAll('.nav-tab').forEach((b) => b.classList.toggle('active', b.getAttribute('data-tab') === tab));
    document.querySelectorAll('.tab-panel').forEach((p) => p.classList.toggle('hidden', p.id !== `tab-${tab}`));
    const showContext = ['overview', 'attribution', 'map', 'requests'].includes(tab);
    document.getElementById('context-bar').classList.toggle('hidden', !showContext);
    if (!showContext) document.getElementById('filter-drawer').classList.add('hidden');
    document.getElementById('onboarding-banner').classList.toggle('hidden', state.servers.length > 0 || !showContext);
    refreshActiveTab();
  }

  async function refreshActiveTab() {
    switch (state.tab) {
      case 'overview':
      case 'attribution':
        await loadStats();
        break;
      case 'map':
        await loadMap();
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
        if (msg.type === 'sync_finished' || msg.type === 'tail_batch' || msg.type === 'tail_started' || msg.type === 'tail_stopped') {
          clearTimeout(refreshTimer);
          refreshTimer = setTimeout(() => { reloadAll(); }, 500);
        }
      } catch (_) {}
    };
  }

  function initTheme() {
    const saved = localStorage.getItem('hoshi_logs_theme');
    const prefersDark = window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches;
    const theme = saved || (prefersDark ? 'dark' : 'light');
    document.documentElement.setAttribute('data-theme', theme);
  }

  function bindEvents() {
    document.querySelectorAll('.nav-tab').forEach((btn) => {
      btn.addEventListener('click', () => switchTab(btn.getAttribute('data-tab')));
    });

    document.querySelectorAll('#range-buttons .seg-btn').forEach((btn) => {
      btn.addEventListener('click', () => {
        state.range = btn.getAttribute('data-range');
        state.page = 0;
        document.querySelectorAll('#range-buttons .seg-btn').forEach((b) => b.classList.toggle('active', b === btn));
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
      const cur = document.documentElement.getAttribute('data-theme');
      const next = cur === 'dark' ? 'light' : 'dark';
      document.documentElement.setAttribute('data-theme', next);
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
      if (ev.key === 'Escape') closeModal();
    });
  }

  async function boot() {
    initTheme();
    window.I18N.apply();
    bindEvents();
    try {
      const h = await request('/api/health');
      document.getElementById('app-version').textContent = h.version || 'dev';
    } catch (_) {}
    await reloadAll();
    connectSSE();
  }

  document.addEventListener('DOMContentLoaded', boot);
})();
