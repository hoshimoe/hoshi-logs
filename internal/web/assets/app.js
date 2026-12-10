(() => {
  const { request, escapeHtml, fmtNum, fmtBytes, fmtTime, fmtRelative, countryFlag, statusBadgeClass, toast, openModal, closeModal, copyText } = window.API;
  const { renderTimeline, renderBarList, renderClientMix } = window.Charts;
  const ico = (name, cls = '') => (window.Icons ? window.Icons.icon(name, cls) : '');

  const VALID_TABS = ['overview', 'attribution', 'requests', 'servers', 'settings'];
  const LANG_SHORT = { 'zh-TW': '繁中', 'zh-CN': '简中', en: 'EN', ja: '日本語' };

  const COUNTRY_REGIONS = {
    JP: 'Asia', TW: 'Asia', CN: 'Asia', HK: 'Asia', SG: 'Asia', KR: 'Asia', IN: 'Asia', TH: 'Asia', VN: 'Asia', MY: 'Asia', ID: 'Asia', PH: 'Asia',
    US: 'Americas', CA: 'Americas', MX: 'Americas', BR: 'Americas', AR: 'Americas', CL: 'Americas', CO: 'Americas',
    GB: 'Europe', DE: 'Europe', FR: 'Europe', NL: 'Europe', SE: 'Europe', CH: 'Europe', IT: 'Europe', ES: 'Europe', PL: 'Europe', FI: 'Europe', IE: 'Europe', NO: 'Europe', RU: 'Europe', UA: 'Europe',
    AU: 'Oceania', NZ: 'Oceania',
    ZA: 'Africa', EG: 'Africa', NG: 'Africa', KE: 'Africa',
  };

  const state = {
    tab: 'overview',
    servers: [],
    selectedServer: '',
    selectedGroup: '',
    fleetGroup: '',
    sseConnected: false,
    range: '24h',
    userPickedRange: false,
    page: 0,
    pageSize: 50,
    totalRequests: 0,
    filters: {
      q: '', ip: '', path: '', vhost: '', status: '', client_type: '', network: '', country: '',
    },
    stats: null,
    geo: { countries: [], cities: [], total: 0, private_requests: 0, resolved_ips: 0, unresolved_ips: 0 },
    settings: { sync_on_focus: true },
    syncingAll: false,
    syncActive: 0,
    syncDone: 0,
    syncTotal: 0,
    lastFocusSyncAt: 0,
    heroGlobe: null,
    expandedGlobe: null,
    globeOverlayOpen: false,
    globeSelectedCountry: '',
    globeArcsOn: true,
    globeSpinOn: true,
    openPopover: null,
  };

  function buildQueryParams(extra = {}) {
    const p = new URLSearchParams();
    if (state.selectedServer) p.set('server', state.selectedServer);
    else if (state.selectedGroup) p.set('group', state.selectedGroup);
    if (state.range) p.set('range', state.range);
    Object.entries(state.filters).forEach(([k, v]) => {
      if (v && String(v).trim() !== '') p.set(k, String(v).trim());
    });
    Object.entries(extra).forEach(([k, v]) => {
      if (v !== undefined && v !== null && v !== '') p.set(k, String(v));
    });
    return p.toString();
  }

  function appendExcludeFilter(key, rawValue) {
    const term = `!${String(rawValue || '').trim()}`;
    if (term === '!') return;
    const cur = (state.filters[key] || '').trim();
    const parts = cur ? cur.split(',').map((s) => s.trim()).filter(Boolean) : [];
    if (!parts.includes(term)) parts.push(term);
    applyQuickFilter(key, parts.join(', '));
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
    const qs = document.getElementById('quick-search');
    if (qs) {
      qs.value = state.filters.q;
      document.getElementById('btn-quick-search-clear').classList.toggle('hidden', !state.filters.q);
    }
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
    const qs = document.getElementById('quick-search');
    if (qs) {
      qs.value = state.filters.q;
      document.getElementById('btn-quick-search-clear').classList.toggle('hidden', !state.filters.q);
    }
  }

  function clearAllFilters() {
    Object.keys(state.filters).forEach((k) => { state.filters[k] = ''; });
    syncFilterInputs();
    renderFilterChips();
    state.page = 0;
    refreshActiveTab();
  }

  function renderFilterChips() {
    const host = document.getElementById('active-filter-chips');
    host.innerHTML = '';
    const active = Object.entries(state.filters).filter(([, v]) => v);
    const badge = document.getElementById('filter-count-badge');
    if (badge) {
      badge.textContent = String(active.length);
      badge.classList.toggle('hidden', active.length === 0);
    }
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

    if (state.tab !== 'requests') {
      const jumpBtn = document.createElement('button');
      jumpBtn.type = 'button';
      jumpBtn.className = 'pill-action';
      jumpBtn.textContent = window.I18N.t('action.viewMatching');
      jumpBtn.addEventListener('click', () => switchTab('requests'));
      host.appendChild(jumpBtn);
    }
    const clearBtn = document.createElement('button');
    clearBtn.type = 'button';
    clearBtn.className = 'pill-action';
    clearBtn.textContent = window.I18N.t('action.clear');
    clearBtn.addEventListener('click', clearAllFilters);
    host.appendChild(clearBtn);
  }

  function setRange(nextRange, manual = true) {
    state.range = nextRange;
    if (manual) state.userPickedRange = true;
    state.page = 0;
    document.querySelectorAll('#range-buttons .range-btn').forEach((b) => {
      b.classList.toggle('active', b.getAttribute('data-range') === nextRange);
    });
    refreshActiveTab();
  }

  function collectGroupSummary() {
    const counts = new Map();
    let ungrouped = 0;
    state.servers.forEach((srv) => {
      const g = (srv.group_name || '').trim();
      if (!g) {
        ungrouped++;
      } else {
        counts.set(g, (counts.get(g) || 0) + 1);
      }
    });
    const names = Array.from(counts.keys()).sort((a, b) => a.localeCompare(b));
    return { names, counts, ungrouped };
  }

  function syncGroupDatalist() {
    const dl = document.getElementById('server-groups-list');
    if (!dl) return;
    const { names } = collectGroupSummary();
    dl.innerHTML = names.map((g) => `<option value="${escapeHtml(g)}"></option>`).join('');
  }

  function fmtDateSpan(earliestUnix, latestUnix) {
    if (!earliestUnix || !latestUnix || earliestUnix <= 0 || latestUnix <= 0) return '';
    const d1 = new Date(earliestUnix * 1000);
    const d2 = new Date(latestUnix * 1000);
    const pad = (n) => String(n).padStart(2, '0');
    const y1 = d1.getFullYear(), m1 = pad(d1.getMonth() + 1), day1 = pad(d1.getDate());
    const y2 = d2.getFullYear(), m2 = pad(d2.getMonth() + 1), day2 = pad(d2.getDate());
    if (y1 === y2 && m1 === m2 && day1 === day2) {
      return `${y1}-${m1}-${day1} ${pad(d1.getHours())}:${pad(d1.getMinutes())} ~ ${pad(d2.getHours())}:${pad(d2.getMinutes())}`;
    }
    if (y1 === y2) {
      return `${y1}-${m1}-${day1} ~ ${m2}-${day2}`;
    }
    return `${y1}-${m1}-${day1} ~ ${y2}-${m2}-${day2}`;
  }

  function formatGlobeMetaSummary() {
    const countries = state.geo.countries || [];
    if (countries.length === 0) return window.I18N.t('empty.noData');
    const base = `${countries.length} ${window.I18N.t('kpi.subCountries')}`;
    const totalReqs = (state.stats && state.stats.total_requests) || 0;
    const geoReqs = state.geo.total || 0;
    const privateReqs = state.geo.private_requests || 0;
    const publicReqs = Math.max(geoReqs, totalReqs - privateReqs);
    const pendingIPs = state.geo.unresolved_ips || 0;
    if (publicReqs > 0 && geoReqs < publicReqs) {
      const pct = Math.min(100, (geoReqs / publicReqs) * 100).toFixed(1);
      if (pendingIPs > 0) {
        return `${base} · ${pct}% ${window.I18N.t('globe.located')} · ${window.I18N.t('globe.resolving')} (${fmtNum(pendingIPs)} IP)`;
      }
      return `${base} · ${fmtNum(geoReqs)} reqs (${pct}%)`;
    }
    return `${base} · ${fmtNum(geoReqs)} reqs`;
  }

  function updateSyncStatusIndicator() {
    const ind = document.getElementById('sse-indicator');
    const lbl = document.getElementById('sse-label');
    if (!ind || !lbl) return;
    ind.classList.remove('offline', 'streaming', 'syncing', 'manual');

    const syncBtn = document.getElementById('btn-sync-all');
    const isSyncing = Boolean(state.syncingAll) || state.syncActive > 0;
    if (syncBtn) {
      syncBtn.classList.toggle('is-syncing', isSyncing);
      syncBtn.disabled = isSyncing;
    }

    if (!state.sseConnected) {
      ind.classList.add('offline');
      lbl.textContent = window.I18N.t('status.offline');
      ind.title = '與本機 hoshi-logs 服務中斷連線';
      return;
    }
    if (isSyncing) {
      ind.classList.add('syncing');
      if (state.syncTotal > 1) {
        const done = Math.min(state.syncDone, state.syncTotal);
        lbl.textContent = `${window.I18N.t('action.syncingProgress')} ${done}/${state.syncTotal}`;
        ind.title = `正在透過 SSH 拉取增量日誌（已完成 ${done}/${state.syncTotal} 台伺服器）`;
      } else {
        lbl.textContent = window.I18N.t('action.syncing');
        ind.title = '正在透過 SSH 拉取增量日誌...';
      }
      return;
    }
    const tailing = state.servers.filter((s) => s.tailing);
    if (tailing.length > 0) {
      ind.classList.add('streaming');
      lbl.textContent = `${window.I18N.t('status.streaming')} (${tailing.length})`;
      ind.title = `SSH 即時串流監看中：${tailing.map((s) => s.name).join(', ')}；點右側仍可手動補拉其他主機或歷史輪轉檔`;
      return;
    }
    if (state.settings.sync_on_focus !== false) {
      lbl.textContent = window.I18N.t('status.autoSync');
      ind.title = '本機服務連線正常；切回視窗焦點時自動同步新增日誌，亦可點右側手動立即拉取';
    } else {
      ind.classList.add('manual');
      lbl.textContent = window.I18N.t('status.manual');
      ind.title = '本機服務連線正常；目前為手動同步模式（可於設定啟用回焦自動同步，或於遠端主機開啟即時串流）';
    }
  }

  function renderServerPills() {
    const host = document.getElementById('server-pills');
    host.innerHTML = '';
    const { names, counts, ungrouped } = collectGroupSummary();

    // Clear stale group selection if group no longer exists
    if (state.selectedGroup && state.selectedGroup !== '__ungrouped__' && !counts.has(state.selectedGroup)) {
      state.selectedGroup = '';
    }
    if (state.selectedGroup === '__ungrouped__' && ungrouped === 0) {
      state.selectedGroup = '';
    }

    const allPill = document.createElement('button');
    allPill.className = `server-pill ${state.selectedServer === '' && state.selectedGroup === '' ? 'active' : ''}`;
    allPill.innerHTML = `${ico('layers')}<span>${escapeHtml(window.I18N.t('servers.all'))}</span><span class="mono small muted">${state.servers.length}</span>`;
    allPill.addEventListener('click', () => {
      state.selectedServer = '';
      state.selectedGroup = '';
      state.page = 0;
      renderServerPills();
      refreshActiveTab();
    });
    host.appendChild(allPill);

    // Group filter pills (when at least 1 group is configured)
    if (names.length > 0) {
      names.forEach((grp) => {
        const gp = document.createElement('button');
        gp.className = `server-pill group-pill ${state.selectedGroup === grp && state.selectedServer === '' ? 'active' : ''}`;
        gp.innerHTML = `${ico('tag')}<span>${escapeHtml(grp)}</span><span class="mono small muted">${counts.get(grp)}</span>`;
        gp.addEventListener('click', () => {
          state.selectedGroup = (state.selectedGroup === grp && state.selectedServer === '') ? '' : grp;
          state.selectedServer = '';
          state.page = 0;
          renderServerPills();
          refreshActiveTab();
        });
        host.appendChild(gp);
      });
      if (ungrouped > 0) {
        const up = document.createElement('button');
        up.className = `server-pill group-pill ${state.selectedGroup === '__ungrouped__' && state.selectedServer === '' ? 'active' : ''}`;
        up.innerHTML = `${ico('tag')}<span>${escapeHtml(window.I18N.t('groups.ungrouped'))}</span><span class="mono small muted">${ungrouped}</span>`;
        up.addEventListener('click', () => {
          state.selectedGroup = (state.selectedGroup === '__ungrouped__' && state.selectedServer === '') ? '' : '__ungrouped__';
          state.selectedServer = '';
          state.page = 0;
          renderServerPills();
          refreshActiveTab();
        });
        host.appendChild(up);
      }
      const sep = document.createElement('span');
      sep.className = 'scope-sep';
      host.appendChild(sep);
    }

    const visibleServers = state.selectedGroup
      ? state.servers.filter((srv) => {
          const g = (srv.group_name || '').trim();
          return state.selectedGroup === '__ungrouped__' ? g === '' : g === state.selectedGroup;
        })
      : state.servers;

    // Smart Fleet Scope: show inline pills for <= 3 hosts, or a sleek frosted-glass Server Picker popover for larger fleets!
    if (visibleServers.length <= 3) {
      visibleServers.forEach((srv) => {
        const pill = document.createElement('button');
        pill.className = `server-pill ${state.selectedServer === srv.id ? 'active' : ''}`;
        const dotCls = srv.tailing ? 'tailing' : (srv.last_status || 'idle');
        pill.innerHTML = `<span class="pill-dot ${escapeHtml(dotCls)}"></span><span>${escapeHtml(srv.name)}</span>`;
        pill.addEventListener('click', () => {
          state.selectedServer = state.selectedServer === srv.id ? '' : srv.id;
          state.page = 0;
          renderServerPills();
          refreshActiveTab();
        });
        host.appendChild(pill);
      });
    } else {
      const activeSrv = state.servers.find((s) => s.id === state.selectedServer);
      const pop = document.createElement('div');
      pop.className = 'popover-host server-picker-host';

      const trig = document.createElement('button');
      trig.type = 'button';
      trig.className = `server-pill popover-trigger ${activeSrv ? 'active' : ''}`;
      trig.setAttribute('aria-haspopup', 'menu');
      trig.setAttribute('aria-expanded', 'false');
      if (activeSrv) {
        const dotCls = activeSrv.tailing ? 'tailing' : (activeSrv.last_status || 'idle');
        trig.innerHTML = `<span class="pill-dot ${escapeHtml(dotCls)}"></span><span>${escapeHtml(activeSrv.name)}</span><svg class="popover-chevron" viewBox="0 0 24 24" aria-hidden="true"><path d="M6 9l6 6 6-6"/></svg>`;
      } else {
        trig.innerHTML = `${ico('server')}<span>${escapeHtml(window.I18N.t('servers.pickServer'))}</span><span class="mono small muted">${visibleServers.length}</span><svg class="popover-chevron" viewBox="0 0 24 24" aria-hidden="true"><path d="M6 9l6 6 6-6"/></svg>`;
      }

      const menu = document.createElement('div');
      menu.className = 'glass-menu server-picker-menu hidden';
      menu.setAttribute('role', 'menu');

      if (activeSrv) {
        const clearItem = document.createElement('button');
        clearItem.type = 'button';
        clearItem.className = 'glass-menu-item';
        clearItem.innerHTML = `<span class="menu-item-lead">${ico('layers')}<span>${escapeHtml(state.selectedGroup || window.I18N.t('servers.all'))}</span></span><span class="mono small muted">${visibleServers.length}</span>`;
        clearItem.addEventListener('click', () => {
          state.selectedServer = '';
          state.page = 0;
          closePopovers();
          renderServerPills();
          refreshActiveTab();
        });
        menu.appendChild(clearItem);
      }

      visibleServers.forEach((srv) => {
        const item = document.createElement('button');
        item.type = 'button';
        item.className = 'glass-menu-item';
        item.setAttribute('role', 'menuitemradio');
        item.setAttribute('aria-checked', String(state.selectedServer === srv.id));
        const dotCls = srv.tailing ? 'tailing' : (srv.last_status || 'idle');
        const gTag = !state.selectedGroup && srv.group_name ? `<span class="menu-group-tag">${escapeHtml(srv.group_name)}</span>` : '';
        item.innerHTML = `<span class="menu-item-lead"><span class="pill-dot ${escapeHtml(dotCls)}"></span><span>${escapeHtml(srv.name)}</span>${gTag}</span><span class="mono small muted">${fmtNum(srv.request_count || 0)}</span>`;
        item.addEventListener('click', () => {
          state.selectedServer = state.selectedServer === srv.id ? '' : srv.id;
          state.page = 0;
          closePopovers();
          renderServerPills();
          refreshActiveTab();
        });
        menu.appendChild(item);
      });

      trig.addEventListener('click', (ev) => {
        ev.stopPropagation();
        togglePopover(trig, menu);
      });
      pop.append(trig, menu);
      host.appendChild(pop);
    }
  }

  function renderFleetSection() {
    const bar = document.getElementById('fleet-group-bar');
    const cardsHost = document.getElementById('server-cards');
    if (!bar || !cardsHost) return;
    const { names, counts, ungrouped } = collectGroupSummary();

    if (state.fleetGroup && state.fleetGroup !== '__ungrouped__' && !counts.has(state.fleetGroup)) {
      state.fleetGroup = '';
    }
    if (state.fleetGroup === '__ungrouped__' && ungrouped === 0) {
      state.fleetGroup = '';
    }

    if (names.length === 0) {
      bar.classList.add('hidden');
      window.ServersUI.renderServerCards(cardsHost, state.servers, reloadAll, names);
      return;
    }

    bar.classList.remove('hidden');
    bar.innerHTML = '';
    const pills = document.createElement('div');
    pills.className = 'fleet-group-pills';

    const mkPill = (label, key, count) => {
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = `server-pill ${key ? 'group-pill' : ''} ${state.fleetGroup === key ? 'active' : ''}`;
      btn.innerHTML = `<span>${escapeHtml(label)}</span><span class="mono small muted">${count}</span>`;
      btn.addEventListener('click', () => {
        state.fleetGroup = key;
        renderFleetSection();
      });
      return btn;
    };

    pills.appendChild(mkPill(window.I18N.t('groups.all'), '', state.servers.length));
    names.forEach((grp) => pills.appendChild(mkPill(grp, grp, counts.get(grp))));
    if (ungrouped > 0) pills.appendChild(mkPill(window.I18N.t('groups.ungrouped'), '__ungrouped__', ungrouped));
    bar.appendChild(pills);

    if (state.fleetGroup) {
      const actions = document.createElement('div');
      actions.className = 'fleet-group-actions';

      const bSyncGrp = document.createElement('button');
      bSyncGrp.type = 'button';
      bSyncGrp.className = 'btn btn-secondary btn-sm';
      bSyncGrp.textContent = window.I18N.t('groups.syncGroup');
      bSyncGrp.addEventListener('click', async () => {
        bSyncGrp.disabled = true;
        try {
          const res = await request(`/api/sync/all?trigger=manual&group=${encodeURIComponent(state.fleetGroup)}`, { method: 'POST' });
          const runs = res.runs || [];
          const ins = runs.reduce((a, r) => a + (r.rows_inserted || 0), 0);
          toast(`分組同步完成（${runs.length} 台）：+${fmtNum(ins)} 筆`, 'ok');
          await reloadAll();
        } catch (err) { toast(err.message, 'error'); }
        finally { bSyncGrp.disabled = false; }
      });

      const bRename = document.createElement('button');
      bRename.type = 'button';
      bRename.className = 'btn btn-ghost btn-sm';
      bRename.textContent = window.I18N.t('groups.rename');
      bRename.addEventListener('click', () => {
        window.ServersUI.openRenameGroupModal(state.fleetGroup, names, (nextName) => {
          state.fleetGroup = nextName || '';
          reloadAll();
        });
      });
      actions.append(bSyncGrp, bRename);
      bar.appendChild(actions);
    }

    const filtered = state.fleetGroup
      ? state.servers.filter((srv) => {
          const g = (srv.group_name || '').trim();
          return state.fleetGroup === '__ungrouped__' ? g === '' : g === state.fleetGroup;
        })
      : state.servers;
    window.ServersUI.renderServerCards(cardsHost, filtered, reloadAll, names);
  }

  // --- Custom Frosted Glass Popovers (Language, Appearance Mode, 6 Bloom Swatches) ---

  function closePopovers() {
    if (!state.openPopover) return;
    const { trigger, menu } = state.openPopover;
    menu.classList.add('hidden');
    trigger.setAttribute('aria-expanded', 'false');
    state.openPopover = null;
  }

  function togglePopover(trigger, menu) {
    if (state.openPopover && state.openPopover.menu === menu) {
      closePopovers();
      return;
    }
    closePopovers();
    menu.classList.remove('hidden');
    trigger.setAttribute('aria-expanded', 'true');
    state.openPopover = { trigger, menu };
  }

  function syncAppearanceControls() {
    if (!window.ThemeCtrl) return;
    const mode = window.ThemeCtrl.getMode();
    const bloom = window.ThemeCtrl.getBloom();
    const trigger = document.getElementById('btn-mode-trigger');
    if (trigger) trigger.dataset.colorMode = mode;
    const modeLbl = document.getElementById('mode-trigger-label');
    if (modeLbl) modeLbl.textContent = window.I18N.t(`mode.${mode}`);
    const bloomName = window.I18N.t(`bloom.${bloom}`);
    const bloomLbl = document.getElementById('bloom-active-label');
    if (bloomLbl) bloomLbl.textContent = bloomName;
    const menuBloomLbl = document.getElementById('menu-bloom-label');
    if (menuBloomLbl) menuBloomLbl.textContent = bloomName;

    document.querySelectorAll('#mode-menu [data-mode-opt]').forEach((btn) => {
      btn.setAttribute('aria-checked', String(btn.getAttribute('data-mode-opt') === mode));
    });
    document.querySelectorAll('[data-bloom-opt]').forEach((dot) => {
      dot.setAttribute('aria-checked', String(dot.getAttribute('data-bloom-opt') === bloom));
    });
  }

  function syncLangControls() {
    const lang = window.I18N.lang;
    const lbl = document.getElementById('lang-trigger-label');
    if (lbl) lbl.textContent = LANG_SHORT[lang] || lang;
    document.querySelectorAll('#lang-menu [data-lang-opt]').forEach((btn) => {
      btn.setAttribute('aria-checked', String(btn.getAttribute('data-lang-opt') === lang));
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
    const el = document.getElementById('expanded-globe-summary');
    if (el) {
      el.textContent = formatGlobeMetaSummary();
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

    // Regional proportion strip
    const regTotals = {};
    countries.forEach((c) => {
      const reg = COUNTRY_REGIONS[(c.country_code || '').toUpperCase()] || 'Other';
      regTotals[reg] = (regTotals[reg] || 0) + c.count;
    });
    const regItems = Object.entries(regTotals).sort((a, b) => b[1] - a[1]).map(([name, count]) => ({ name, count }));
    if (regItems.length > 1) {
      const regHost = document.createElement('div');
      renderClientMix(regHost, regItems, (regName) => {
        const key = regName.toLowerCase();
        const preset = window.GLOBE_REGIONS && window.GLOBE_REGIONS[key];
        if (preset && state.expandedGlobe) state.expandedGlobe.flyTo(preset.lat, preset.lon);
      });
      drawer.appendChild(regHost);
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
        onHover: (it) => {
          if (state.expandedGlobe) state.expandedGlobe.setHoverCountry(it ? it.raw.country_code : '');
        },
        onClick: (it) => selectCountryInExpandedGlobe(it.raw.country_code),
      }
    );
  }

  async function selectCountryInExpandedGlobe(code) {
    const cc = (code || '').toUpperCase();
    state.globeSelectedCountry = cc;
    if (state.expandedGlobe) {
      state.expandedGlobe.setHoverCountry('');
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
        <div class="mono small muted">${fmtBytes(d.total_bytes)}</div>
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

    if (d.by_server && d.by_server.length > 0) {
      const sec = document.createElement('div');
      sec.className = 'dist-section';
      sec.innerHTML = `<h4>${escapeHtml(window.I18N.t('globe.servers'))}</h4>`;
      const host = document.createElement('div');
      renderBarList(
        host,
        d.by_server.map((s) => ({ name: s.server_name, id: s.server_id, count: s.count, bytes: s.bytes })),
        {
          valFn: (it) => `${fmtNum(it.count)} · ${fmtBytes(it.bytes)}`,
          onClick: (it) => {
            closeExpandedGlobe();
            state.selectedServer = it.id;
            renderServerPills();
            applyQuickFilter('country', d.country_code);
            switchTab('requests');
          },
        }
      );
      sec.appendChild(host);
      drawer.appendChild(sec);
    }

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
          switchTab('requests');
        },
      });
      sec.appendChild(host);
      drawer.appendChild(sec);
    }
  }

  // --- Slide-Over Request Inspector Drawer ---

  function openRequestInspector(row) {
    const bd = document.getElementById('inspector-backdrop');
    const title = document.getElementById('inspector-title');
    const body = document.getElementById('inspector-body');
    const foot = document.getElementById('inspector-foot');

    const fullPath = row.query ? `${row.path}?${row.query}` : row.path;
    title.innerHTML = `
      <div class="server-title">
        <span class="badge ${statusBadgeClass(row.status)} mono">${row.status}</span>
        <span class="mono">${escapeHtml(row.method)}</span>
        <span class="badge badge-accent">${escapeHtml(row.server_name)}</span>
      </div>
      <div class="mono small muted insp-ts">${escapeHtml(fmtTime(row.ts_unix))}</div>`;

    const flag = countryFlag(row.country_code);
    const attrLabel = row.bot_name ? `${row.bot_name} (${row.client_type})` : `${row.browser || 'Unknown'} · ${row.os || 'Unknown'} (${row.client_type})`;
    const asnText = row.org ? `${row.asn ? 'AS' + row.asn + ' · ' : ''}${row.org}` : '—';

    body.innerHTML = `
      <div class="dist-section">
        <div class="insp-copy-row">
          <span class="insp-label">Request Target</span>
          <button type="button" class="link-btn" id="insp-copy-path">Copy Path</button>
        </div>
        <div class="insp-block">${escapeHtml(fullPath)}</div>
      </div>

      <div class="insp-grid">
        <div class="insp-item"><span class="insp-label">Virtual Host</span><span class="insp-val mono">${escapeHtml(row.vhost || '—')}</span></div>
        <div class="insp-item"><span class="insp-label">Protocol</span><span class="insp-val mono">${escapeHtml(row.protocol || '—')}</span></div>
        <div class="insp-item"><span class="insp-label">Response Size</span><span class="insp-val mono">${fmtBytes(row.body_bytes)}</span></div>
        <div class="insp-item"><span class="insp-label">Latency</span><span class="insp-val mono">${row.req_time_ms > 0 ? row.req_time_ms + ' ms' : '—'}</span></div>
      </div>

      <hr class="divider">

      <div class="insp-grid">
        <div class="insp-item">
          <span class="insp-label">Client IP</span>
          <span class="insp-val mono">${flag ? flag + ' ' : ''}${escapeHtml(row.ip)}</span>
        </div>
        <div class="insp-item">
          <span class="insp-label">Location</span>
          <span class="insp-val">${escapeHtml(row.country || 'Unresolved')}</span>
        </div>
        <div class="insp-item">
          <span class="insp-label">Attribution</span>
          <span class="insp-val">${escapeHtml(attrLabel)}</span>
        </div>
        <div class="insp-item">
          <span class="insp-label">Network / ASN</span>
          <span class="insp-val">${escapeHtml(asnText)} <span class="badge badge-subtle">${escapeHtml(row.network_type || 'unknown')}</span></span>
        </div>
      </div>

      <div class="dist-section">
        <div class="insp-copy-row">
          <span class="insp-label">Referer</span>
          ${row.referer && row.referer !== '-' ? '<button type="button" class="link-btn" id="insp-copy-ref">Copy</button>' : ''}
        </div>
        <div class="insp-block">${escapeHtml(row.referer || '—')}</div>
      </div>

      <div class="dist-section">
        <div class="insp-copy-row">
          <span class="insp-label">User-Agent</span>
          <button type="button" class="link-btn" id="insp-copy-ua">Copy UA</button>
        </div>
        <div class="insp-block">${escapeHtml(row.user_agent || '—')}</div>
      </div>

      <details>
        <summary class="small muted insp-summary">Raw JSON Record</summary>
        <pre class="code-out insp-json">${escapeHtml(JSON.stringify(row, null, 2))}</pre>
      </details>`;

    body.querySelector('#insp-copy-path').addEventListener('click', () => copyText(fullPath, 'Path copied'));
    body.querySelector('#insp-copy-ua').addEventListener('click', () => copyText(row.user_agent, 'User-Agent copied'));
    const refCopy = body.querySelector('#insp-copy-ref');
    if (refCopy) refCopy.addEventListener('click', () => copyText(row.referer, 'Referer copied'));

    foot.innerHTML = '';
    const mkBtn = (label, cls, fn) => {
      const b = document.createElement('button');
      b.type = 'button';
      b.className = `btn ${cls} btn-sm`;
      b.textContent = label;
      b.addEventListener('click', () => { closeRequestInspector(); fn(); });
      return b;
    };
    foot.append(
      mkBtn(`${window.I18N.t('inspector.onlyIP')}: ${row.ip}`, 'btn-secondary', () => applyQuickFilter('ip', row.ip)),
      mkBtn(window.I18N.t('inspector.excludeIP'), 'btn-ghost', () => appendExcludeFilter('ip', row.ip)),
      mkBtn(window.I18N.t('inspector.onlyPath'), 'btn-secondary', () => applyQuickFilter('path', row.path)),
      mkBtn(window.I18N.t('inspector.excludePath'), 'btn-ghost', () => appendExcludeFilter('path', row.path))
    );

    bd.classList.remove('hidden');
  }

  function closeRequestInspector() {
    document.getElementById('inspector-backdrop').classList.add('hidden');
  }

  // --- Data Loaders & Focus Auto-Sync ---

  async function loadServers() {
    try {
      const res = await request('/api/servers');
      state.servers = res.servers || [];
      syncGroupDatalist();
      renderServerPills();
      updateSyncStatusIndicator();
      const emptyHero = document.getElementById('onboarding-banner');
      const showOnboard = state.servers.length === 0 && ['overview', 'attribution', 'requests'].includes(state.tab);
      emptyHero.classList.toggle('hidden', !showOnboard);
      if (state.tab === 'servers') {
        renderFleetSection();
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

      // Smart empty-range UX: if initial 24h window has 0 hits but historical logs exist, auto-switch to All once.
      const hasActiveFilters = Object.values(state.filters).some((v) => v && String(v).trim() !== '');
      if (!state.userPickedRange && !hasActiveFilters && state.range !== 'all' && stats.total_requests === 0 && stats.corpus_total > 0) {
        toast(`最近 ${state.range} 無紀錄，已自動切換為「全部」（共 ${fmtNum(stats.corpus_total)} 筆）`);
        setRange('all', false);
        return;
      }

      // Contextual banner when manually selecting a narrow window with 0 hits while history exists
      const notice = document.getElementById('range-notice');
      if (stats.total_requests === 0 && stats.corpus_total > 0 && state.range !== 'all' && !hasActiveFilters) {
        document.getElementById('range-notice-text').textContent =
          `目前時間範圍（${state.range}）內無請求紀錄，但資料庫共有 ${fmtNum(stats.corpus_total)} 筆歷史紀錄（最新一筆：${fmtRelative(stats.corpus_latest_unix)}）。`;
        notice.classList.remove('hidden');
      } else {
        notice.classList.add('hidden');
      }

      state.stats = stats;
      state.geo = {
        countries: (geo && geo.countries) || [],
        cities: (geo && geo.cities) || [],
        total: (geo && geo.total) || 0,
        private_requests: (geo && geo.private_requests) || 0,
        resolved_ips: (geo && geo.resolved_ips) || 0,
        unresolved_ips: (geo && geo.unresolved_ips) || 0,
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
      meta.textContent = formatGlobeMetaSummary();
      const priv = state.geo.private_requests || 0;
      meta.title = priv > 0
        ? `Public geolocated: ${fmtNum(state.geo.total)} reqs · Private/LAN: ${fmtNum(priv)} reqs`
        : '';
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
            onHover: (it) => {
              if (state.heroGlobe) state.heroGlobe.setHoverCountry(it ? it.raw.country_code : '');
            },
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
    const humanCount = Math.max(0, (s.total_requests || 0) - (s.bot_count || 0));
    const humanRate = s.total_requests > 0 ? ((humanCount / s.total_requests) * 100).toFixed(1) : '0.0';
    const activeSrvs = (s.by_server || []).length;
    const resolvedCountries = (state.geo.countries || []).length;

    const spanText = fmtDateSpan(s.range_earliest_unix, s.range_latest_unix);
    document.getElementById('hero-total-requests').textContent = fmtNum(s.total_requests);
    document.getElementById('hero-total-sub').textContent =
      `${activeSrvs} ${window.I18N.t('kpi.subServers')} · ${resolvedCountries} ${window.I18N.t('kpi.subCountries')}${spanText ? ` · ${spanText}` : ''}`;

    const kpiHost = document.getElementById('kpi-grid');
    kpiHost.innerHTML = `
      <div class="metric-cell clickable" id="kpi-cell-ips" title="Jump to Top Client IPs">
        <span class="metric-label">${ico('users', 'metric-icon tint-accent')}${escapeHtml(window.I18N.t('kpi.uniqueIPs'))}</span>
        <span class="metric-val">${fmtNum(s.unique_ips)}</span>
        <span class="metric-sub">${resolvedCountries} ${escapeHtml(window.I18N.t('kpi.subCountries'))}</span>
      </div>
      <div class="metric-cell">
        <span class="metric-label">${ico('activity', 'metric-icon tint-gold')}${escapeHtml(window.I18N.t('kpi.bandwidth'))}</span>
        <span class="metric-val">${fmtBytes(s.total_bytes)}</span>
        <span class="metric-sub">${escapeHtml(window.I18N.t('kpi.subBytes'))}</span>
      </div>
      <div class="metric-cell clickable" id="kpi-cell-humans" title="Filter human visitors">
        <span class="metric-label">${ico('user', 'metric-icon tint-ok')}${escapeHtml(window.I18N.t('kpi.humanShare'))}</span>
        <span class="metric-val">${humanRate}%</span>
        <span class="metric-sub">${fmtNum(humanCount)} ${escapeHtml(window.I18N.t('kpi.subHuman'))}</span>
      </div>
      <div class="metric-cell clickable" id="kpi-cell-bots" title="Inspect bot & client attribution">
        <span class="metric-label">${ico('bot', 'metric-icon tint-bot')}${escapeHtml(window.I18N.t('kpi.botShare'))}</span>
        <span class="metric-val">${botRate}%</span>
        <span class="metric-sub">${fmtNum(s.bot_count)} ${escapeHtml(window.I18N.t('kpi.subBots'))}</span>
      </div>
      <div class="metric-cell clickable" id="kpi-cell-errors" title="Filter 4xx/5xx error requests">
        <span class="metric-label">${ico('alert', 'metric-icon tint-seal')}${escapeHtml(window.I18N.t('kpi.errorRate'))}</span>
        <span class="metric-val">${errRate}%</span>
        <span class="metric-sub">${fmtNum(s.error_count)} ${escapeHtml(window.I18N.t('kpi.subErrors'))}</span>
      </div>
      <div class="metric-cell">
        <span class="metric-label">${ico('clock', 'metric-icon tint-accent')}${escapeHtml(window.I18N.t('kpi.latency'))}</span>
        <span class="metric-val">${s.avg_req_time_ms > 0 ? Math.round(s.avg_req_time_ms) + ' ms' : '—'}</span>
        <span class="metric-sub">${escapeHtml(window.I18N.t('kpi.subLatency'))}</span>
      </div>`;

    kpiHost.querySelector('#kpi-cell-ips').addEventListener('click', () => {
      document.getElementById('chart-ips').scrollIntoView({ behavior: 'smooth', block: 'center' });
    });
    kpiHost.querySelector('#kpi-cell-humans').addEventListener('click', () => {
      applyQuickFilter('client_type', 'human');
    });
    kpiHost.querySelector('#kpi-cell-errors').addEventListener('click', () => {
      applyQuickFilter('status', 'err');
      switchTab('requests');
    });
    kpiHost.querySelector('#kpi-cell-bots').addEventListener('click', () => switchTab('attribution'));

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
      onExclude: (it) => appendExcludeFilter('status', it.name),
    });

    renderBarList(document.getElementById('chart-paths'), s.top_paths, {
      onClick: (it) => applyQuickFilter('path', it.name),
      onExclude: (it) => appendExcludeFilter('path', it.name),
    });

    renderBarList(document.getElementById('chart-vhosts'), s.top_vhosts, {
      fillClass: 'gold',
      onClick: (it) => applyQuickFilter('vhost', it.name),
      onExclude: (it) => appendExcludeFilter('vhost', it.name),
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
        onExclude: (it) => appendExcludeFilter('ip', it.name),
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
      onExclude: (it) => appendExcludeFilter('network', it.name),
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
        tr.addEventListener('click', () => openRequestInspector(row));
        tbody.appendChild(tr);
      });
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  async function loadSyncRuns() {
    try {
      const res = await request('/api/sync/runs?limit=30');
      window.ServersUI.renderSyncRuns(document.getElementById('sync-runs-tbody'), res.runs || []);
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  async function loadSettings(populateForm = true) {
    try {
      const res = await request('/api/settings');
      const s = res.settings || {};
      state.settings = s;
      if (populateForm) {
        document.getElementById('s-geo-mode').value = s.geo_mode || 'hybrid';
        document.getElementById('s-auto-mmdb').checked = s.auto_update_mmdb !== false;
        document.getElementById('s-city-mmdb').value = s.mmdb_city_path || '';
        document.getElementById('s-asn-mmdb').value = s.mmdb_asn_path || '';
        document.getElementById('s-geo-endpoint').value = s.geo_endpoint || '';
        document.getElementById('s-ssh-config').value = s.ssh_config_path || '';
        document.getElementById('s-known-hosts').value = s.known_hosts_path || '';
        document.getElementById('s-retention').value = s.retention_days ?? 365;
        document.getElementById('s-sync-focus').checked = s.sync_on_focus !== false;
        document.getElementById('s-auto-sync').checked = Boolean(s.auto_sync_on_start);
        renderGeoStatus(res.geo_status);
      }
      updateSyncStatusIndicator();
    } catch (err) {
      if (populateForm) toast(err.message, 'error');
    }
  }

  function renderGeoStatus(gs) {
    const box = document.getElementById('geo-status-box');
    const updBtn = document.getElementById('btn-update-mmdb');
    if (!gs || !box) return;
    if (updBtn) updBtn.disabled = Boolean(gs.updating);

    const cityBadge = gs.city_loaded
      ? `<span class="badge badge-ok">Loaded${gs.city_edition ? ' · ' + escapeHtml(gs.city_edition) : ''}${gs.city_managed ? ' (Auto)' : ''}</span>`
      : (gs.updating ? '<span class="badge badge-warn">Downloading...</span>' : (gs.city_error ? `<span class="badge badge-error">${escapeHtml(gs.city_error)}</span>` : '<span class="muted">Not loaded</span>'));
    const asnBadge = gs.asn_loaded
      ? `<span class="badge badge-ok">Loaded${gs.asn_edition ? ' · ' + escapeHtml(gs.asn_edition) : ''}${gs.asn_managed ? ' (Auto)' : ''}</span>`
      : (gs.updating ? '<span class="badge badge-warn">Downloading...</span>' : (gs.asn_error ? `<span class="badge badge-error">${escapeHtml(gs.asn_error)}</span>` : '<span class="muted">Not loaded</span>'));
    const extraLine = gs.update_error
      ? `<div class="small" style="color:var(--seal)">Last update error: ${escapeHtml(gs.update_error)}</div>`
      : (gs.updated_at ? `<div class="small muted">${escapeHtml(gs.provider || 'DB-IP Lite (CC BY 4.0)')} · updated ${escapeHtml(fmtRelative(gs.updated_at))} · <a href="https://db-ip.com" target="_blank" rel="noopener">DB-IP.com</a></div>` : '');

    box.innerHTML = `
      <div><strong>Geo Mode:</strong> <span class="mono">${escapeHtml(gs.mode)}</span>${gs.auto_update ? ' <span class="badge badge-accent">Auto-Update</span>' : ''}</div>
      <div>City / Country MMDB: ${cityBadge}</div>
      <div>ASN MMDB: ${asnBadge}</div>
      ${extraLine}`;
  }

  async function triggerSyncAll(trigger = 'manual') {
    if (state.syncingAll || state.syncActive > 0) return;
    if (trigger === 'focus') {
      if (state.settings.sync_on_focus === false) return;
      if (!state.servers.some((s) => s.enabled)) return;
      if (Date.now() - state.lastFocusSyncAt < 60000) return;
    }

    state.syncingAll = true;
    updateSyncStatusIndicator();

    try {
      const res = await request(`/api/sync/all?trigger=${encodeURIComponent(trigger)}`, { method: 'POST' });
      state.lastFocusSyncAt = Date.now();
      if (res && res.skipped) {
        return;
      }
      const runs = res.runs || [];
      const inserted = runs.reduce((a, r) => a + (r.rows_inserted || 0), 0);
      const errs = runs.filter((r) => r.status !== 'ok').length;
      if (trigger === 'manual') {
        toast(`Synced ${runs.length} server(s): +${fmtNum(inserted)} rows${errs ? ` (${errs} error)` : ''}`, errs ? 'error' : 'ok');
        await reloadAll();
      } else if (inserted > 0) {
        toast(`焦點自動同步：新增 +${fmtNum(inserted)} 筆日誌`, 'ok');
        await reloadAll();
      } else if (errs > 0) {
        await loadServers();
      }
    } catch (err) {
      if (trigger === 'manual') toast(err.message, 'error');
    } finally {
      state.syncingAll = false;
      updateSyncStatusIndicator();
    }
  }

  function switchTab(tab, updateHash = true) {
    if (!VALID_TABS.includes(tab)) tab = 'overview';
    state.tab = tab;
    if (updateHash && location.hash !== `#${tab}`) {
      history.replaceState(null, '', `#${tab}`);
    }
    document.querySelectorAll('.nav-link').forEach((b) => b.classList.toggle('active', b.getAttribute('data-tab') === tab));
    document.querySelectorAll('.tab-panel').forEach((p) => p.classList.toggle('hidden', p.id !== `tab-${tab}`));
    const showContext = ['overview', 'attribution', 'requests'].includes(tab);
    document.getElementById('context-bar').classList.toggle('hidden', !showContext);
    if (!showContext) {
      document.getElementById('filter-drawer').classList.add('hidden');
      document.getElementById('range-notice').classList.add('hidden');
    }
    document.getElementById('onboarding-banner').classList.toggle('hidden', state.servers.length > 0 || !showContext);
    renderFilterChips();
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
        await loadSettings(true);
        break;
    }
  }

  async function reloadAll() {
    await loadServers();
    await refreshActiveTab();
  }

  function connectSSE() {
    const es = new EventSource('/api/events/stream');
    let refreshTimer = null;
    let pendingDataRefresh = false;

    const scheduleRefresh = (heavy, delayMs) => {
      if (heavy) pendingDataRefresh = true;
      clearTimeout(refreshTimer);
      refreshTimer = setTimeout(() => {
        const doHeavy = pendingDataRefresh;
        pendingDataRefresh = false;
        if (doHeavy || state.tab === 'servers') {
          reloadAll();
        } else {
          loadServers();
        }
      }, delayMs);
    };

    es.onopen = () => {
      state.sseConnected = true;
      updateSyncStatusIndicator();
    };
    es.onerror = () => {
      state.sseConnected = false;
      updateSyncStatusIndicator();
    };
    es.onmessage = (ev) => {
      try {
        const msg = JSON.parse(ev.data);
        if (msg.type === 'sync_started' || msg.type === 'sync_finished') {
          state.syncActive = msg.sync_active || 0;
          state.syncDone = msg.sync_done || 0;
          state.syncTotal = msg.sync_total || 0;
          if (msg.type === 'sync_finished' && state.syncActive === 0) {
            state.lastFocusSyncAt = Date.now();
          }
          updateSyncStatusIndicator();
        }
        if (msg.type === 'sync_finished') {
          const inserted = msg.rows_inserted || 0;
          if (state.syncActive > 0) {
            // While a multi-server batch is still running, avoid hammering full-table analytics on 0-row hosts.
            if (inserted > 0) scheduleRefresh(true, 2200);
          } else {
            scheduleRefresh(inserted > 0, 450);
          }
        } else if (msg.type === 'tail_batch') {
          scheduleRefresh(true, 800);
        } else if (msg.type === 'tail_started' || msg.type === 'tail_stopped') {
          scheduleRefresh(false, 300);
        } else if (msg.type === 'mmdb_updated') {
          toast('離線 MMDB 資料庫已自動下載並啟用，正在高速補全全部 IP 歸因', 'ok');
          scheduleRefresh(true, 1800);
        }
      } catch (_) {}
    };
  }

  function openShortcutsModal() {
    const body = document.createElement('div');
    body.className = 'shortcuts-grid';
    const items = [
      ['/', '聚焦快速搜尋列'],
      ['1 – 5', '切換分頁（觀測台 / 歸因 / 明細 / 主機 / 設定）'],
      ['G', '展開／關閉全螢幕 3D 地球儀'],
      ['R', '重新整理目前檢視'],
      ['Alt + 點擊排行', '快速排除該項目（加入 ! 過濾）'],
      ['Esc', '關閉抽屜、彈窗或 3D 地球儀'],
    ];
    body.innerHTML = items.map(([k, desc]) => `<kbd class="kbd-key">${escapeHtml(k)}</kbd><span>${escapeHtml(desc)}</span>`).join('');
    const foot = document.createElement('button');
    foot.className = 'btn btn-primary btn-sm';
    foot.textContent = 'Close';
    foot.addEventListener('click', closeModal);
    openModal({ title: 'Keyboard Shortcuts', bodyEl: body, footerEl: foot });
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
      btn.addEventListener('click', () => setRange(btn.getAttribute('data-range'), true));
    });

    document.getElementById('btn-range-switch-all').addEventListener('click', () => setRange('all', true));

    // Inline Quick Search (debounced live filter + Enter)
    const quickSearch = document.getElementById('quick-search');
    const quickClear = document.getElementById('btn-quick-search-clear');
    let searchTimer = null;
    quickSearch.addEventListener('input', () => {
      const val = quickSearch.value.trim();
      quickClear.classList.toggle('hidden', !val);
      clearTimeout(searchTimer);
      searchTimer = setTimeout(() => applyQuickFilter('q', val), 260);
    });
    quickSearch.addEventListener('keydown', (ev) => {
      if (ev.key === 'Enter') {
        clearTimeout(searchTimer);
        applyQuickFilter('q', quickSearch.value.trim());
      } else if (ev.key === 'Escape') {
        quickSearch.blur();
      }
    });
    quickClear.addEventListener('click', () => applyQuickFilter('q', ''));

    // Filter Drawer + Enter-to-Apply + Smart Presets
    document.getElementById('btn-toggle-filters').addEventListener('click', () => {
      document.getElementById('filter-drawer').classList.toggle('hidden');
    });
    document.getElementById('filter-drawer').addEventListener('keydown', (ev) => {
      if (ev.key === 'Enter') {
        ev.preventDefault();
        readFilterInputs();
        renderFilterChips();
        state.page = 0;
        refreshActiveTab();
      }
    });
    document.querySelectorAll('.preset-btn').forEach((btn) => {
      btn.addEventListener('click', () => {
        const preset = btn.getAttribute('data-preset');
        Object.keys(state.filters).forEach((k) => { state.filters[k] = ''; });
        if (preset === 'errors') state.filters.status = 'err';
        else if (preset === 'humans') state.filters.client_type = 'human';
        else if (preset === 'bots') state.filters.client_type = '!human';
        else if (preset === 'ai_bots') state.filters.client_type = 'ai_bot';
        else if (preset === 'cloud') state.filters.network = 'cloud';
        syncFilterInputs();
        renderFilterChips();
        state.page = 0;
        refreshActiveTab();
      });
    });

    document.getElementById('btn-apply-filters').addEventListener('click', () => {
      readFilterInputs();
      renderFilterChips();
      state.page = 0;
      refreshActiveTab();
    });
    document.getElementById('btn-clear-filters').addEventListener('click', clearAllFilters);

    document.getElementById('btn-refresh').addEventListener('click', () => reloadAll());
    document.getElementById('btn-refresh-runs').addEventListener('click', () => loadSyncRuns());
    document.getElementById('btn-sync-all').addEventListener('click', () => triggerSyncAll('manual'));
    document.getElementById('btn-shortcuts').addEventListener('click', openShortcutsModal);

    // 6 Bloom Palette Swatches (header dock + inside Appearance menu)
    document.querySelectorAll('[data-bloom-opt]').forEach((dot) => {
      dot.addEventListener('click', () => {
        if (window.ThemeCtrl) window.ThemeCtrl.setBloom(dot.getAttribute('data-bloom-opt'));
      });
    });

    // Custom Frosted Glass Popover: Language
    const langTrigger = document.getElementById('btn-lang-trigger');
    const langMenu = document.getElementById('lang-menu');
    langTrigger.addEventListener('click', (ev) => {
      ev.stopPropagation();
      togglePopover(langTrigger, langMenu);
    });
    langMenu.querySelectorAll('[data-lang-opt]').forEach((opt) => {
      opt.addEventListener('click', () => {
        window.I18N.setLang(opt.getAttribute('data-lang-opt'));
        syncLangControls();
        syncAppearanceControls();
        closePopovers();
        updateSyncStatusIndicator();
        renderServerPills();
        if (state.tab === 'servers') renderFleetSection();
        if (state.stats) {
          renderOverview(state.stats);
          renderAttribution(state.stats);
          syncGlobes();
        }
      });
    });

    // Custom Frosted Glass Popover: 3-Way Appearance (Light / Dark / System)
    const modeTrigger = document.getElementById('btn-mode-trigger');
    const modeMenu = document.getElementById('mode-menu');
    modeTrigger.addEventListener('click', (ev) => {
      ev.stopPropagation();
      togglePopover(modeTrigger, modeMenu);
    });
    modeMenu.querySelectorAll('[data-mode-opt]').forEach((opt) => {
      opt.addEventListener('click', () => {
        if (window.ThemeCtrl) window.ThemeCtrl.setMode(opt.getAttribute('data-mode-opt'));
        closePopovers();
      });
    });

    window.addEventListener('hoshi:appearance', syncAppearanceControls);

    document.addEventListener('click', (ev) => {
      if (state.openPopover && !state.openPopover.menu.contains(ev.target) && !state.openPopover.trigger.contains(ev.target)) {
        closePopovers();
      }
    });

    // 3D Globe Controls
    document.getElementById('btn-expand-globe').addEventListener('click', () => openExpandedGlobe(''));
    document.getElementById('btn-open-globe-dist').addEventListener('click', () => openExpandedGlobe(''));
    document.getElementById('btn-hero-reset').addEventListener('click', () => {
      if (state.heroGlobe) state.heroGlobe.resetView();
    });
    document.getElementById('btn-exp-reset').addEventListener('click', () => {
      if (state.expandedGlobe) state.expandedGlobe.resetView();
    });
    document.getElementById('btn-exp-zoom-in').addEventListener('click', () => {
      if (state.expandedGlobe) state.expandedGlobe.zoomBy(1.22);
    });
    document.getElementById('btn-exp-zoom-out').addEventListener('click', () => {
      if (state.expandedGlobe) state.expandedGlobe.zoomBy(0.82);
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
      ev.currentTarget.classList.toggle('btn-dimmed', !state.globeArcsOn);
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

    // Ledger Pagination & Page Size
    document.querySelectorAll('#req-page-size [data-size]').forEach((btn) => {
      btn.addEventListener('click', () => {
        state.pageSize = Number(btn.getAttribute('data-size')) || 50;
        state.page = 0;
        document.querySelectorAll('#req-page-size [data-size]').forEach((b) => b.classList.toggle('active', b === btn));
        loadRequests();
      });
    });
    document.getElementById('btn-prev-page').addEventListener('click', () => {
      if (state.page > 0) { state.page--; loadRequests(); }
    });
    document.getElementById('btn-next-page').addEventListener('click', () => {
      state.page++;
      loadRequests();
    });

    // Request Inspector Drawer close
    document.getElementById('inspector-close').addEventListener('click', closeRequestInspector);
    document.getElementById('inspector-backdrop').addEventListener('click', (ev) => {
      if (ev.target.id === 'inspector-backdrop') closeRequestInspector();
    });

    // Servers modals
    document.getElementById('btn-add-server').addEventListener('click', () => window.ServersUI.openServerModal(null, reloadAll));
    document.getElementById('btn-onboard-add').addEventListener('click', () => window.ServersUI.openServerModal(null, reloadAll));
    document.getElementById('btn-import-ssh').addEventListener('click', () => window.ServersUI.openSSHImportModal(reloadAll, collectGroupSummary().names));
    document.getElementById('btn-onboard-ssh-import').addEventListener('click', () => window.ServersUI.openSSHImportModal(reloadAll, collectGroupSummary().names));

    // Settings
    document.getElementById('settings-form').addEventListener('submit', async (ev) => {
      ev.preventDefault();
      try {
        const res = await request('/api/settings', {
          method: 'PUT',
          body: {
            geo_mode: document.getElementById('s-geo-mode').value,
            auto_update_mmdb: document.getElementById('s-auto-mmdb').checked,
            mmdb_city_path: document.getElementById('s-city-mmdb').value.trim(),
            mmdb_asn_path: document.getElementById('s-asn-mmdb').value.trim(),
            geo_endpoint: document.getElementById('s-geo-endpoint').value.trim(),
            ssh_config_path: document.getElementById('s-ssh-config').value.trim(),
            known_hosts_path: document.getElementById('s-known-hosts').value.trim(),
            retention_days: Number(document.getElementById('s-retention').value) || 0,
            sync_on_focus: document.getElementById('s-sync-focus').checked,
            auto_sync_on_start: document.getElementById('s-auto-sync').checked,
          },
        });
        state.settings = res.settings || state.settings;
        updateSyncStatusIndicator();
        renderGeoStatus(res.geo_status);
        toast('Settings saved', 'ok');
      } catch (err) {
        toast(err.message, 'error');
      }
    });

    document.getElementById('btn-update-mmdb').addEventListener('click', async (ev) => {
      const btn = ev.currentTarget;
      btn.disabled = true;
      toast('正在下載最新 DB-IP Lite City + ASN 離線資料庫（約 60 MB）...');
      try {
        const res = await request('/api/geo/mmdb/update', { method: 'POST' });
        if (res.geo_status) renderGeoStatus(res.geo_status);
        toast('離線 MMDB 更新完成，已開始高速解析本機 IP！', 'ok');
        setTimeout(() => refreshActiveTab(), 1500);
      } catch (err) {
        toast(err.message, 'error');
        await loadSettings(true);
      } finally {
        btn.disabled = false;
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

    // Auto-sync immediately when browser tab or window regains focus!
    const handleRegainFocus = () => {
      if (document.visibilityState === 'visible') {
        triggerSyncAll('focus');
      }
    };
    window.addEventListener('focus', handleRegainFocus);
    document.addEventListener('visibilitychange', handleRegainFocus);

    // URL Hash Sync
    window.addEventListener('hashchange', () => {
      const h = location.hash.replace(/^#/, '');
      if (VALID_TABS.includes(h) && h !== state.tab) switchTab(h, false);
    });

    // Global Keyboard Shortcuts
    document.addEventListener('keydown', (ev) => {
      if (ev.key === 'Escape') {
        closePopovers();
        closeModal();
        closeRequestInspector();
        closeExpandedGlobe();
        return;
      }
      const tag = (ev.target && ev.target.tagName) || '';
      if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || ev.ctrlKey || ev.metaKey || ev.altKey) {
        return;
      }
      if (ev.key === '/') {
        ev.preventDefault();
        if (!['overview', 'attribution', 'requests'].includes(state.tab)) switchTab('overview');
        quickSearch.focus();
      } else if (ev.key === '?') {
        ev.preventDefault();
        openShortcutsModal();
      } else if (ev.key === 'g' || ev.key === 'G') {
        ev.preventDefault();
        if (state.globeOverlayOpen) closeExpandedGlobe();
        else openExpandedGlobe('');
      } else if (ev.key === 'r' || ev.key === 'R') {
        ev.preventDefault();
        reloadAll();
      } else if (ev.key >= '1' && ev.key <= '5') {
        ev.preventDefault();
        switchTab(VALID_TABS[Number(ev.key) - 1]);
      }
    });
  }

  async function boot() {
    window.I18N.apply();
    syncAppearanceControls();
    syncLangControls();
    bindEvents();
    initHeroGlobe();
    try {
      const h = await request('/api/health');
      document.getElementById('app-version').textContent = h.version || 'dev';
      if (typeof h.sync_active === 'number') {
        state.syncActive = h.sync_active;
        state.syncDone = h.sync_done || 0;
        state.syncTotal = h.sync_total || 0;
        if (state.syncActive > 0) {
          state.lastFocusSyncAt = Date.now();
        }
      }
    } catch (_) {}
    await loadSettings(false);
    const initialTab = location.hash.replace(/^#/, '');
    if (VALID_TABS.includes(initialTab)) {
      switchTab(initialTab, false);
    } else {
      await reloadAll();
    }
    connectSSE();
  }

  document.addEventListener('DOMContentLoaded', boot);
})();
