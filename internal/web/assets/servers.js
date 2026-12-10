(() => {
  const { request, escapeHtml, fmtNum, fmtBytes, fmtTime, fmtRelative, toast, openModal, closeModal, confirmDialog } = window.API;
  const ico = (name, cls = '') => (window.Icons ? window.Icons.icon(name, cls) : '');

  function statusBadge(status, tailing) {
    if (tailing) return '<span class="badge badge-warn">Tailing</span>';
    switch (status) {
      case 'ok': return '<span class="badge badge-ok">OK</span>';
      case 'syncing': return '<span class="badge badge-warn">Syncing</span>';
      case 'error': return '<span class="badge badge-error">Error</span>';
      default: return '<span class="badge badge-subtle">Idle</span>';
    }
  }

  function parseMultiPaths(raw) {
    return String(raw || '')
      .split(/[\r\n,]+/)
      .map((s) => s.trim())
      .filter(Boolean);
  }

  function buildSourcesFromPaths(paths, globPattern, recursive, readCompressed) {
    return paths.map((p) => {
      const clean = p.replace(/[\\/]+$/, '');
      const base = clean.split(/[\\/]/).pop() || 'logs';
      const looksLikeFile = /\.(log|txt|gz|bz2|xz|json)$/i.test(base);
      return {
        name: base,
        path: p,
        glob_pattern: looksLikeFile ? '' : (globPattern || ''),
        recursive: looksLikeFile ? false : Boolean(recursive),
        format: { engine: 'auto' },
        read_compressed: Boolean(readCompressed),
        enabled: true,
      };
    });
  }

  function collectGroupNames(servers) {
    const seen = new Set();
    (servers || []).forEach((s) => {
      const g = (s.group_name || '').trim();
      if (g) seen.add(g);
    });
    return Array.from(seen).sort((a, b) => a.localeCompare(b));
  }

  function appendGroupChips(container, groups, inputEl) {
    if (!groups || groups.length === 0) return;
    const row = document.createElement('div');
    row.className = 'group-chip-row';
    groups.forEach((g) => {
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'pill-action';
      btn.textContent = g;
      btn.addEventListener('click', () => {
        inputEl.value = g;
        inputEl.focus();
      });
      row.appendChild(btn);
    });
    container.appendChild(row);
  }

  function openQuickGroupModal(srv, allGroups, onChanged) {
    const body = document.createElement('div');
    body.className = 'form-stack';
    body.innerHTML = `
      <label class="field">
        <span>主機分組名稱（留空代表取消分組）</span>
        <input type="text" id="qg-input" list="server-groups-list" value="${escapeHtml(srv.group_name || '')}" placeholder="production / edge / personal">
      </label>`;
    const input = body.querySelector('#qg-input');
    appendGroupChips(body, allGroups, input);

    const foot = document.createElement('div');
    foot.className = 'form-actions';
    const bCancel = document.createElement('button');
    bCancel.type = 'button';
    bCancel.className = 'btn btn-ghost btn-sm';
    bCancel.textContent = window.I18N.t('action.cancel');
    bCancel.addEventListener('click', closeModal);

    const bClear = document.createElement('button');
    bClear.type = 'button';
    bClear.className = 'btn btn-secondary btn-sm';
    bClear.textContent = '清除分組';
    bClear.addEventListener('click', async () => {
      try {
        await request(`/api/servers/${encodeURIComponent(srv.id)}`, {
          method: 'PUT',
          body: Object.assign({}, srv, { group_name: '' }),
        });
        toast(`${srv.name}: 已移出分組`, 'ok');
        closeModal();
        onChanged();
      } catch (err) { toast(err.message, 'error'); }
    });

    const bSave = document.createElement('button');
    bSave.type = 'button';
    bSave.className = 'btn btn-primary btn-sm';
    bSave.textContent = window.I18N.t('action.save');
    const doSave = async () => {
      const nextGroup = input.value.trim();
      try {
        await request(`/api/servers/${encodeURIComponent(srv.id)}`, {
          method: 'PUT',
          body: Object.assign({}, srv, { group_name: nextGroup }),
        });
        toast(`${srv.name}: 分組已更新為 ${nextGroup || '未分組'}`, 'ok');
        closeModal();
        onChanged();
      } catch (err) { toast(err.message, 'error'); }
    };
    bSave.addEventListener('click', doSave);
    input.addEventListener('keydown', (ev) => {
      if (ev.key === 'Enter') { ev.preventDefault(); doSave(); }
    });

    foot.append(bCancel, bClear, bSave);
    openModal({ title: `設定分組 — ${srv.name}`, bodyEl: body, footerEl: foot });
    setTimeout(() => { input.focus(); input.select(); }, 20);
  }

  function openRenameGroupModal(fromGroup, allGroups, onChanged) {
    const isUngrouped = fromGroup === '__ungrouped__';
    const body = document.createElement('div');
    body.className = 'form-stack';
    body.innerHTML = `
      <label class="field">
        <span>${isUngrouped ? '將所有未分組主機移入分組' : `將分組「${escapeHtml(fromGroup)}」重新命名或合併為（留空代表取消分組）`}</span>
        <input type="text" id="rg-input" list="server-groups-list" value="${isUngrouped ? '' : escapeHtml(fromGroup)}" placeholder="production / edge / personal">
      </label>`;
    const input = body.querySelector('#rg-input');
    appendGroupChips(body, (allGroups || []).filter((g) => g !== fromGroup), input);

    const foot = document.createElement('div');
    foot.className = 'form-actions';
    const bCancel = document.createElement('button');
    bCancel.type = 'button';
    bCancel.className = 'btn btn-ghost btn-sm';
    bCancel.textContent = window.I18N.t('action.cancel');
    bCancel.addEventListener('click', closeModal);

    const bSave = document.createElement('button');
    bSave.type = 'button';
    bSave.className = 'btn btn-primary btn-sm';
    bSave.textContent = window.I18N.t('action.apply');
    const doSave = async () => {
      const to = input.value.trim();
      try {
        const res = await request('/api/groups/rename', { method: 'POST', body: { from: fromGroup, to } });
        toast(`已更新 ${res.updated || 0} 台主機分組`, 'ok');
        closeModal();
        onChanged(to);
      } catch (err) { toast(err.message, 'error'); }
    };
    bSave.addEventListener('click', doSave);
    input.addEventListener('keydown', (ev) => {
      if (ev.key === 'Enter') { ev.preventDefault(); doSave(); }
    });

    foot.append(bCancel, bSave);
    openModal({ title: window.I18N.t('groups.rename'), bodyEl: body, footerEl: foot });
    setTimeout(() => { input.focus(); input.select(); }, 20);
  }

  function renderServerCards(host, servers, onChanged, allGroups = []) {
    host.innerHTML = '';
    if (!servers || servers.length === 0) {
      host.innerHTML = `<div class="glass-panel muted small">${escapeHtml(window.I18N.t('empty.noData'))}</div>`;
      return;
    }
    const groups = allGroups.length > 0 ? allGroups : collectGroupNames(servers);

    servers.forEach((srv) => {
      const card = document.createElement('div');
      card.className = 'server-card';

      const targetDesc = srv.transport === 'local'
        ? 'local filesystem'
        : `${srv.username ? srv.username + '@' : ''}${srv.host || srv.ssh_alias}:${srv.port || 22}${srv.proxy_jump ? ' via ' + srv.proxy_jump : ''}`;
      const modeBadges = srv.transport === 'ssh'
        ? `<span class="badge badge-accent">${ico('terminal')}SSH · ${escapeHtml(srv.read_mode || 'auto')}</span>${srv.use_sudo ? `<span class="badge badge-warn">${ico('shield')}sudo</span>` : ''}`
        : `<span class="badge badge-subtle">${ico('folder')}Local</span>`;

      const sourcesHtml = (srv.sources && srv.sources.length > 0)
        ? srv.sources.map((src) => `
            <div class="source-item" data-source-id="${escapeHtml(src.id)}">
              <div class="source-path" title="${escapeHtml(src.path)}${src.exclude_paths ? ' | exclude: ' + escapeHtml(src.exclude_paths) : ''}">
                ${ico('file', 'source-icon')}<strong>${escapeHtml(src.name)}</strong> · ${escapeHtml(src.path)}${src.glob_pattern ? ` (${escapeHtml(src.glob_pattern)})` : ''}
                ${src.recursive ? '<span class="badge badge-accent">recursive</span>' : ''}
                ${src.exclude_paths ? `<span class="badge badge-warn">-${escapeHtml(src.exclude_paths)}</span>` : ''}
                <span class="badge badge-subtle">${escapeHtml(src.format.engine || 'auto')}</span>
              </div>
              <div>
                <button class="btn btn-ghost btn-sm btn-edit-src" data-src-id="${escapeHtml(src.id)}">${ico('edit')}${escapeHtml(window.I18N.t('servers.edit'))}</button>
                <button class="btn btn-danger btn-sm btn-del-src" data-src-id="${escapeHtml(src.id)}" aria-label="Remove source">${ico('trash')}</button>
              </div>
            </div>`).join('')
        : `<div class="muted small">${escapeHtml(window.I18N.t('servers.noSources'))}</div>`;

      // Actionable error recovery hints
      let errorHtml = '';
      if (srv.last_error) {
        const lowerErr = srv.last_error.toLowerCase();
        const actions = [];
        if (lowerErr.includes('untrusted ssh host key') || lowerErr.includes('fingerprint')) {
          actions.push('<button type="button" class="btn btn-secondary btn-sm btn-err-trust">檢視並信任指紋</button>');
        }
        if (lowerErr.includes('permission denied') && srv.transport === 'ssh' && !srv.use_sudo) {
          actions.push('<button type="button" class="btn btn-secondary btn-sm btn-err-sudo">啟用 sudo -n 讀取</button>');
        }
        if (lowerErr.includes('unable to authenticate') || lowerErr.includes('passphrase')) {
          actions.push('<button type="button" class="btn btn-secondary btn-sm btn-err-creds">輸入暫存金鑰密碼／密碼</button>');
        }
        errorHtml = `
          <div class="server-error">
            <div>${escapeHtml(srv.last_error)}</div>
            ${actions.length ? `<div class="server-error-actions">${actions.join('')}</div>` : ''}
          </div>`;
      }

      card.innerHTML = `
        <div class="server-card-head">
          <div>
            <div class="server-title">
              ${ico('server', 'server-head-icon')}
              <span>${escapeHtml(srv.name)}</span>
              ${statusBadge(srv.last_status, srv.tailing)}
              ${modeBadges}
              <button type="button" class="group-badge-btn ${srv.group_name ? '' : 'empty-group'} btn-quick-group" title="設定或變更分組">${ico('tag')}${srv.group_name ? escapeHtml(srv.group_name) : escapeHtml(window.I18N.t('groups.setGroup'))}</button>
            </div>
            <div class="server-meta">${escapeHtml(targetDesc)} · ${fmtNum(srv.request_count)} reqs · last sync ${escapeHtml(fmtRelative(srv.last_sync_at))}</div>
          </div>
        </div>
        ${errorHtml}
        <div class="source-list">${sourcesHtml}</div>
        <div class="server-actions">
          <button class="btn btn-primary btn-sm btn-sync">${ico('sync')}${escapeHtml(window.I18N.t('servers.syncNow'))}</button>
          <button class="btn btn-secondary btn-sm btn-tail">${ico(srv.tailing ? 'stop' : 'play')}${escapeHtml(srv.tailing ? window.I18N.t('servers.stopTail') : window.I18N.t('servers.startTail'))}</button>
          <button class="btn btn-secondary btn-sm btn-add-source">${ico('plus')}${escapeHtml(window.I18N.t('servers.addSource'))}</button>
          ${srv.transport === 'ssh' ? `<button class="btn btn-ghost btn-sm btn-test">${ico('zap')}${escapeHtml(window.I18N.t('servers.test'))}</button><button class="btn btn-ghost btn-sm btn-creds">${ico('key')}Key/Pass</button>` : ''}
          <button class="btn btn-ghost btn-sm btn-edit">${ico('edit')}${escapeHtml(window.I18N.t('servers.edit'))}</button>
          <button class="btn btn-danger btn-sm btn-delete">${ico('trash')}${escapeHtml(window.I18N.t('servers.delete'))}</button>
        </div>`;

      const quickGroupBtn = card.querySelector('.btn-quick-group');
      if (quickGroupBtn) quickGroupBtn.addEventListener('click', () => openQuickGroupModal(srv, groups, onChanged));

      const errTrust = card.querySelector('.btn-err-trust');
      if (errTrust) errTrust.addEventListener('click', () => runConnectionTest(srv, onChanged));
      const errSudo = card.querySelector('.btn-err-sudo');
      if (errSudo) {
        errSudo.addEventListener('click', async () => {
          try {
            await request(`/api/servers/${encodeURIComponent(srv.id)}`, {
              method: 'PUT',
              body: Object.assign({}, srv, { use_sudo: true }),
            });
            toast(`${srv.name}: sudo -n enabled`, 'ok');
            onChanged();
          } catch (err) { toast(err.message, 'error'); }
        });
      }
      const errCreds = card.querySelector('.btn-err-creds');
      if (errCreds) errCreds.addEventListener('click', () => openCredentialsModal(srv));

      card.querySelector('.btn-sync').addEventListener('click', async (ev) => {
        const btn = ev.currentTarget;
        btn.disabled = true;
        try {
          const run = await request(`/api/servers/${encodeURIComponent(srv.id)}/sync`, { method: 'POST' });
          if (run.status === 'ok') {
            toast(`${srv.name}: +${fmtNum(run.rows_inserted)} rows (${fmtBytes(run.bytes_read)})`, 'ok');
          } else {
            toast(`${srv.name}: ${run.error}`, 'error');
          }
          onChanged();
        } catch (err) {
          toast(err.message, 'error');
        } finally {
          btn.disabled = false;
        }
      });

      card.querySelector('.btn-tail').addEventListener('click', async () => {
        try {
          const action = srv.tailing ? 'stop' : 'start';
          await request(`/api/servers/${encodeURIComponent(srv.id)}/tail/${action}`, { method: 'POST' });
          toast(`${srv.name}: live tail ${action}ed`, 'ok');
          onChanged();
        } catch (err) {
          toast(err.message, 'error');
        }
      });

      card.querySelector('.btn-add-source').addEventListener('click', () => openSourceModal(srv, null, onChanged));
      const testBtn = card.querySelector('.btn-test');
      if (testBtn) testBtn.addEventListener('click', () => runConnectionTest(srv, onChanged));
      const credsBtn = card.querySelector('.btn-creds');
      if (credsBtn) credsBtn.addEventListener('click', () => openCredentialsModal(srv));
      card.querySelector('.btn-edit').addEventListener('click', () => openServerModal(srv, onChanged));

      card.querySelector('.btn-delete').addEventListener('click', async () => {
        const res = await confirmDialog({
          title: `刪除伺服器 — ${srv.name}`,
          message: `確定要移除「${srv.name}」及其所有日誌來源設定嗎？`,
          checkboxLabel: `同時刪除已匯入的 ${fmtNum(srv.request_count)} 筆歷史請求紀錄`,
          checkboxDefault: true,
          confirmText: window.I18N.t('servers.delete'),
          danger: true,
        });
        if (!res.ok) return;
        try {
          await request(`/api/servers/${encodeURIComponent(srv.id)}?purge=${res.checked ? '1' : '0'}`, { method: 'DELETE' });
          toast(`Deleted ${srv.name}`, 'ok');
          onChanged();
        } catch (err) {
          toast(err.message, 'error');
        }
      });

      card.querySelectorAll('.btn-edit-src').forEach((btn) => {
        btn.addEventListener('click', () => {
          const src = (srv.sources || []).find((x) => x.id === btn.getAttribute('data-src-id'));
          if (src) openSourceModal(srv, src, onChanged);
        });
      });

      card.querySelectorAll('.btn-del-src').forEach((btn) => {
        btn.addEventListener('click', async () => {
          const srcId = btn.getAttribute('data-src-id');
          const res = await confirmDialog({
            title: '移除日誌來源',
            message: '確定要移除此日誌來源嗎？',
            checkboxLabel: '同時清除此來源已匯入的請求紀錄',
            checkboxDefault: false,
            confirmText: window.I18N.t('servers.delete'),
            danger: true,
          });
          if (!res.ok) return;
          try {
            await request(`/api/sources/${encodeURIComponent(srcId)}?purge=${res.checked ? '1' : '0'}`, { method: 'DELETE' });
            toast('Source removed', 'ok');
            onChanged();
          } catch (err) {
            toast(err.message, 'error');
          }
        });
      });

      host.appendChild(card);
    });
  }

  async function runConnectionTest(srv, onChanged) {
    toast(`Testing ${srv.name}...`);
    try {
      const res = await request('/api/ssh/test', { method: 'POST', body: { server_id: srv.id } });
      if (res.ok) {
        const body = document.createElement('div');
        body.className = 'form-stack';
        body.innerHTML = `
          <div class="status-box">
            <strong>Connected (${escapeHtml(res.mode)}) in ${res.latency_ms}ms</strong>
            <span class="mono">${escapeHtml(res.resolved_user || '')}@${escapeHtml(res.resolved_host || 'local')}:${res.resolved_port || ''}</span>
          </div>`;
        if (res.discovered_log_paths && res.discovered_log_paths.length > 0) {
          const cleanPath = (p) => String(p || '').replace(/\\/g, '/').replace(/\/+$/, '');
          const findCoveringSource = (candidate) => {
            const c = cleanPath(candidate);
            return (srv.sources || []).find((src) => {
              const sp = cleanPath(src.path);
              return sp && (sp === c || c.startsWith(sp + '/'));
            });
          };

          const listTitle = document.createElement('div');
          listTitle.className = 'small muted';
          listTitle.textContent = '偵測到常見 Web 日誌路徑：';
          body.appendChild(listTitle);
          res.discovered_log_paths.forEach((p) => {
            const covered = findCoveringSource(p);
            const btn = document.createElement('button');
            btn.type = 'button';
            btn.className = 'btn btn-secondary btn-sm';
            const isDirHint = !p.endsWith('.log') && !p.endsWith('_log');
            if (covered) {
              btn.disabled = true;
              btn.textContent = `✓ ${p}（已由來源「${covered.name}」涵蓋）`;
              body.appendChild(btn);
              return;
            }
            btn.textContent = `+ 加入 ${p}${isDirHint ? ' (recursive *access*.log*)' : ''}`;
            btn.addEventListener('click', async () => {
              try {
                await request(`/api/servers/${encodeURIComponent(srv.id)}/sources`, {
                  method: 'POST',
                  body: {
                    name: p.split('/').pop() || 'access.log',
                    path: p,
                    glob_pattern: isDirHint ? '*access*.log*' : '',
                    recursive: isDirHint,
                    format: { engine: 'auto' },
                    read_compressed: true,
                    enabled: true,
                  },
                });
                toast(`Added source ${p}`, 'ok');
                btn.disabled = true;
                btn.textContent = `✓ ${p}（已加入）`;
                onChanged();
              } catch (err) {
                toast(err.message, 'error');
              }
            });
            body.appendChild(btn);
          });
        }
        const foot = document.createElement('button');
        foot.className = 'btn btn-primary btn-sm';
        foot.textContent = 'Close';
        foot.addEventListener('click', closeModal);
        openModal({ title: `SSH Test — ${srv.name}`, bodyEl: body, footerEl: foot });
        return;
      }

      if (res.unknown_host_key) {
        const uk = res.unknown_host_key;
        const body = document.createElement('div');
        body.className = 'form-stack';
        body.innerHTML = `
          <p>首次連線至 <strong>${escapeHtml(uk.host)}</strong>，請核對伺服器主機指紋後再信任：</p>
          <div class="status-box mono">
            <div>Key Type: ${escapeHtml(uk.key_type)}</div>
            <div>Fingerprint: <strong>${escapeHtml(uk.fingerprint)}</strong></div>
          </div>`;
        const foot = document.createElement('div');
        foot.className = 'form-actions';
        const btnCancel = document.createElement('button');
        btnCancel.className = 'btn btn-ghost btn-sm';
        btnCancel.textContent = 'Cancel';
        btnCancel.addEventListener('click', closeModal);
        const btnTrust = document.createElement('button');
        btnTrust.className = 'btn btn-primary btn-sm';
        btnTrust.textContent = 'Trust & Pin Fingerprint';
        btnTrust.addEventListener('click', async () => {
          try {
            await request(`/api/servers/${encodeURIComponent(srv.id)}/trust-hostkey`, {
              method: 'POST',
              body: { fingerprint: uk.fingerprint },
            });
            toast('Host key pinned', 'ok');
            closeModal();
            onChanged();
            runConnectionTest(srv, onChanged);
          } catch (err) {
            toast(err.message, 'error');
          }
        });
        foot.append(btnCancel, btnTrust);
        openModal({ title: 'Trust SSH Host Key (TOFU)', bodyEl: body, footerEl: foot });
        return;
      }

      toast(`Connection failed: ${res.error}`, 'error');
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  function openCredentialsModal(srv) {
    const body = document.createElement('div');
    body.className = 'form-stack';
    body.innerHTML = `
      <p class="small muted">憑證僅暫存於本機記憶體（RAM）供此次工作階段使用，絕不寫入 SQLite。建議優先使用系統 SSH Agent 或金鑰檔。</p>
      <label class="field"><span>Key Passphrase (optional)</span><input type="password" id="m-passphrase" autocomplete="off"></label>
      <label class="field"><span>SSH Password (optional)</span><input type="password" id="m-password" autocomplete="off"></label>`;
    const foot = document.createElement('div');
    foot.className = 'form-actions';
    const bCancel = document.createElement('button');
    bCancel.className = 'btn btn-ghost btn-sm';
    bCancel.textContent = 'Cancel';
    bCancel.addEventListener('click', closeModal);
    const bSave = document.createElement('button');
    bSave.className = 'btn btn-primary btn-sm';
    bSave.textContent = 'Apply for Session';
    bSave.addEventListener('click', async () => {
      try {
        await request(`/api/servers/${encodeURIComponent(srv.id)}/credentials`, {
          method: 'POST',
          body: {
            passphrase: body.querySelector('#m-passphrase').value,
            password: body.querySelector('#m-password').value,
          },
        });
        toast('Session credentials updated (in memory)', 'ok');
        closeModal();
      } catch (err) {
        toast(err.message, 'error');
      }
    });
    foot.append(bCancel, bSave);
    openModal({ title: `Session Credentials — ${srv.name}`, bodyEl: body, footerEl: foot });
  }

  function openServerModal(existing, onSaved) {
    const srv = existing || {
      name: '', group_name: '', transport: 'ssh', ssh_alias: '', host: '', port: 22,
      username: '', identity_file: '', proxy_jump: '', host_key_policy: 'tofu',
      pinned_fingerprint: '', read_mode: 'auto', use_sudo: false, enabled: true, poll_interval_sec: 0, live_tail: false,
    };
    let pinnedFP = srv.pinned_fingerprint || '';

    const body = document.createElement('div');
    body.className = 'form-stack';
    body.innerHTML = `
      <div class="grid-2-tight">
        <label class="field"><span>Server Name *</span><input type="text" id="ms-name" value="${escapeHtml(srv.name)}" placeholder="tokyo-edge-01"></label>
        <label class="field"><span>Group / 分組（選填）</span><input type="text" id="ms-group" list="server-groups-list" value="${escapeHtml(srv.group_name)}" placeholder="production / edge / personal"></label>
      </div>
      <div class="grid-2-tight">
        <label class="field">
          <span>Transport</span>
          <select id="ms-transport">
            <option value="ssh">SSH (Remote Zero-Install)</option>
            <option value="local">Local Filesystem</option>
          </select>
        </label>
        <label class="field">
          <span>SSH Config Alias (optional)</span>
          <input type="text" id="ms-alias" value="${escapeHtml(srv.ssh_alias)}" placeholder="Host name in ~/.ssh/config">
        </label>
      </div>
      <div class="ssh-only form-stack" id="ms-ssh-fields">
        <div class="grid-2-tight">
          <label class="field"><span>Host / IP</span><input type="text" id="ms-host" value="${escapeHtml(srv.host)}" placeholder="203.0.113.10"></label>
          <label class="field"><span>Port</span><input type="number" id="ms-port" value="${srv.port || 22}" min="1" max="65535"></label>
        </div>
        <div class="grid-2-tight">
          <label class="field"><span>Username</span><input type="text" id="ms-user" value="${escapeHtml(srv.username)}" placeholder="ubuntu"></label>
          <label class="field"><span>Identity File (optional, else SSH Agent)</span><input type="text" id="ms-key" value="${escapeHtml(srv.identity_file)}" placeholder="~/.ssh/id_ed25519"></label>
        </div>
        <div id="ms-inline-test-out" class="hidden"></div>
      </div>
      ${!existing ? `
        <hr class="divider">
        <label class="field">
          <span>初始日誌路徑（支援多路徑，每行一個檔案或目錄）</span>
          <textarea id="ms-init-paths" rows="2" placeholder="/var/log/nginx&#10;/var/log/caddy"></textarea>
        </label>
        <div class="grid-2-tight">
          <label class="field"><span>目錄檔名過濾 Glob（目錄來源適用）</span><input type="text" id="ms-init-glob" value="*access*.log*" placeholder="*access*.log*,*.access.log*"></label>
          <div class="form-stack checkbox-align">
            <label class="checkbox-field"><input type="checkbox" id="ms-init-recursive" checked><span>遞迴掃描子目錄（多站點分目錄日誌）</span></label>
          </div>
        </div>` : ''}
      <details class="adv-details" ${existing ? 'open' : ''}>
        <summary class="adv-summary">進階 SSH 與同步選項（跳板機、sudo -n、主機金鑰、排程）</summary>
        <div class="form-stack adv-body">
          <div class="grid-2-tight">
            <label class="field"><span>ProxyJump Bastion (optional)</span><input type="text" id="ms-jump" value="${escapeHtml(srv.proxy_jump)}" placeholder="user@bastion:22"></label>
            <label class="field">
              <span>Read Mode</span>
              <select id="ms-read-mode">
                <option value="auto">Auto (SFTP, fallback Exec)</option>
                <option value="sftp">SFTP Only</option>
                <option value="exec">SSH Exec (tail / stat / cat)</option>
              </select>
            </label>
          </div>
          <div class="grid-2-tight">
            <label class="field">
              <span>Host Key Verification</span>
              <select id="ms-hk-policy">
                <option value="tofu">TOFU (Inspect &amp; Pin Fingerprint)</option>
                <option value="strict">Strict (~/.ssh/known_hosts only)</option>
                <option value="insecure">Insecure (Lab / Dev only)</option>
              </select>
            </label>
            <label class="field">
              <span>Poll Interval (sec, 0 = manual)</span>
              <input type="number" id="ms-poll" value="${srv.poll_interval_sec || 0}" min="0" max="86400">
            </label>
          </div>
          <label class="checkbox-field"><input type="checkbox" id="ms-sudo" ${srv.use_sudo ? 'checked' : ''}><span>Use <code>sudo -n</code> when reading root-owned logs (e.g. /var/log/nginx)</span></label>
          <div class="grid-2-tight">
            <label class="checkbox-field"><input type="checkbox" id="ms-enabled" ${srv.enabled !== false ? 'checked' : ''}><span>Enabled</span></label>
            <label class="checkbox-field"><input type="checkbox" id="ms-tail" ${srv.live_tail ? 'checked' : ''}><span>Auto-start Live Tail</span></label>
          </div>
        </div>
      </details>`;

    body.querySelector('#ms-transport').value = srv.transport || 'ssh';
    body.querySelector('#ms-read-mode').value = srv.read_mode || 'auto';
    body.querySelector('#ms-hk-policy').value = srv.host_key_policy || 'tofu';

    const toggleTransport = () => {
      const isLocal = body.querySelector('#ms-transport').value === 'local';
      body.querySelector('#ms-ssh-fields').classList.toggle('hidden', isLocal);
    };
    body.querySelector('#ms-transport').addEventListener('change', toggleTransport);
    toggleTransport();

    function buildPayload() {
      const payload = {
        name: body.querySelector('#ms-name').value.trim(),
        group_name: body.querySelector('#ms-group').value.trim(),
        transport: body.querySelector('#ms-transport').value,
        ssh_alias: body.querySelector('#ms-alias').value.trim(),
        host: body.querySelector('#ms-host').value.trim(),
        port: Number(body.querySelector('#ms-port').value) || 22,
        username: body.querySelector('#ms-user').value.trim(),
        identity_file: body.querySelector('#ms-key').value.trim(),
        proxy_jump: body.querySelector('#ms-jump').value.trim(),
        read_mode: body.querySelector('#ms-read-mode').value,
        host_key_policy: body.querySelector('#ms-hk-policy').value,
        pinned_fingerprint: pinnedFP,
        poll_interval_sec: Number(body.querySelector('#ms-poll').value) || 0,
        use_sudo: body.querySelector('#ms-sudo').checked,
        enabled: body.querySelector('#ms-enabled').checked,
        live_tail: body.querySelector('#ms-tail').checked,
      };
      if (!existing) {
        const paths = parseMultiPaths(body.querySelector('#ms-init-paths').value);
        const glob = body.querySelector('#ms-init-glob').value.trim();
        const recursive = body.querySelector('#ms-init-recursive').checked;
        if (paths.length > 0) {
          payload.sources = buildSourcesFromPaths(paths, glob, recursive, true);
        }
      }
      return payload;
    }

    const foot = document.createElement('div');
    foot.className = 'form-actions';

    const bTest = document.createElement('button');
    bTest.type = 'button';
    bTest.className = 'btn btn-secondary btn-sm';
    bTest.textContent = window.I18N.t('servers.test');
    bTest.addEventListener('click', async () => {
      const out = body.querySelector('#ms-inline-test-out');
      out.classList.remove('hidden');
      out.innerHTML = '<div class="status-box muted">Testing SSH connection...</div>';
      bTest.disabled = true;
      try {
        const res = await request('/api/ssh/test', { method: 'POST', body: { server: buildPayload() } });
        if (res.ok) {
          out.innerHTML = `<div class="status-box"><strong>✓ Connected (${escapeHtml(res.mode)}) in ${res.latency_ms}ms</strong><span class="mono">${escapeHtml(res.resolved_user)}@${escapeHtml(res.resolved_host)}:${res.resolved_port}</span></div>`;
          if (!existing && res.discovered_log_paths && res.discovered_log_paths.length > 0) {
            const box = out.querySelector('.status-box');
            const hint = document.createElement('div');
            hint.className = 'small muted';
            hint.textContent = '偵測到日誌路徑（點擊加入下方清單）：';
            const pills = document.createElement('div');
            pills.className = 'form-actions';
            res.discovered_log_paths.forEach((p) => {
              const btn = document.createElement('button');
              btn.type = 'button';
              btn.className = 'pill-action';
              btn.textContent = `+ ${p}`;
              btn.addEventListener('click', () => {
                const ta = body.querySelector('#ms-init-paths');
                const cur = parseMultiPaths(ta.value);
                if (!cur.includes(p)) {
                  cur.push(p);
                  ta.value = cur.join('\n');
                }
                btn.disabled = true;
              });
              pills.appendChild(btn);
            });
            box.append(hint, pills);
          }
        } else if (res.unknown_host_key) {
          const uk = res.unknown_host_key;
          out.innerHTML = `
            <div class="status-box">
              <strong>首次連線主機指紋（TOFU）：</strong>
              <span class="mono">${escapeHtml(uk.key_type)} · ${escapeHtml(uk.fingerprint)}</span>
              <div><button type="button" class="btn btn-primary btn-sm" id="btn-inline-pin">信任此指紋並重測</button></div>
            </div>`;
          out.querySelector('#btn-inline-pin').addEventListener('click', () => {
            pinnedFP = uk.fingerprint;
            bTest.click();
          });
        } else {
          out.innerHTML = `<div class="server-error">${escapeHtml(res.error)}</div>`;
        }
      } catch (err) {
        out.innerHTML = `<div class="server-error">${escapeHtml(err.message)}</div>`;
      } finally {
        bTest.disabled = false;
      }
    });

    const bCancel = document.createElement('button');
    bCancel.className = 'btn btn-ghost btn-sm';
    bCancel.textContent = window.I18N.t('action.cancel');
    bCancel.addEventListener('click', closeModal);

    const bSave = document.createElement('button');
    bSave.className = 'btn btn-primary btn-sm';
    bSave.textContent = existing ? 'Save Changes' : 'Create Server';
    bSave.addEventListener('click', async () => {
      const payload = buildPayload();
      try {
        if (existing) {
          await request(`/api/servers/${encodeURIComponent(existing.id)}`, { method: 'PUT', body: payload });
          toast(`Updated ${payload.name}`, 'ok');
        } else {
          await request('/api/servers', { method: 'POST', body: payload });
          toast(`Added ${payload.name}`, 'ok');
        }
        closeModal();
        onSaved();
      } catch (err) {
        toast(err.message, 'error');
      }
    });

    foot.append(bTest, bCancel, bSave);
    openModal({ title: existing ? `Edit Server — ${existing.name}` : 'Add Server', bodyEl: body, footerEl: foot });
  }

  function openSourceModal(srv, existing, onSaved) {
    const src = existing || {
      name: '', path: '/var/log/nginx', glob_pattern: '*access*.log*', recursive: true,
      format: { engine: 'auto', preset: '', pattern: '' },
      read_compressed: true, enabled: true,
    };

    const body = document.createElement('div');
    body.className = 'form-stack';
    body.innerHTML = `
      <label class="field"><span>Source Name</span><input type="text" id="src-name" value="${escapeHtml(src.name)}" placeholder="nginx-sites"></label>
      <div class="field">
        <span>Log File or Directory Path *</span>
        <div class="input-row">
          <input type="text" id="src-path" value="${escapeHtml(src.path)}">
          <button type="button" class="btn btn-secondary btn-sm" id="btn-browse-remote">Browse...</button>
        </div>
      </div>
      <div class="grid-2-tight">
        <label class="field"><span>Glob Pattern (supports !exclude, e.g. *access*.log*, !*-control*)</span><input type="text" id="src-glob" value="${escapeHtml(src.glob_pattern)}" placeholder="*access*.log*"></label>
        <div class="form-stack checkbox-align">
          <label class="checkbox-field"><input type="checkbox" id="src-recursive" ${src.recursive ? 'checked' : ''}><span>遞迴掃描子目錄 (Recursive)</span></label>
        </div>
      </div>
      <label class="field"><span>Exclude Request Paths at Ingest (optional, comma-separated, e.g. /healthz, /control/)</span><input type="text" id="src-exclude-paths" value="${escapeHtml(src.exclude_paths || '')}" placeholder="/healthz, /metrics"></label>
      <div class="grid-2-tight">
        <label class="field">
          <span>Parser Engine</span>
          <select id="src-engine">
            <option value="auto">Auto Detect</option>
            <option value="nginx">Nginx</option>
            <option value="apache">Apache</option>
            <option value="caddy">Caddy JSON</option>
            <option value="json">Generic JSON</option>
            <option value="custom">Custom Pattern</option>
          </select>
        </label>
        <label class="field">
          <span>Preset</span>
          <select id="src-preset">
            <option value="">Default</option>
            <option value="combined">combined</option>
            <option value="vhost_combined">vhost_combined</option>
            <option value="common">common</option>
            <option value="timed">timed</option>
            <option value="json">json</option>
          </select>
        </label>
      </div>
      <label class="field"><span>Custom Pattern (Nginx $var or Apache %format)</span><input type="text" id="src-pattern" value="${escapeHtml(src.format.pattern || '')}"></label>
      <div class="grid-2-tight">
        <label class="checkbox-field"><input type="checkbox" id="src-comp" ${src.read_compressed ? 'checked' : ''}><span>匯入壓縮輪轉檔 (.gz / .bz2 / .xz)</span></label>
        <label class="checkbox-field"><input type="checkbox" id="src-enabled" ${src.enabled !== false ? 'checked' : ''}><span>Enabled</span></label>
      </div>
      <div id="remote-browser-host" class="hidden"></div>`;

    body.querySelector('#src-engine').value = (src.format && src.format.engine) || 'auto';
    body.querySelector('#src-preset').value = (src.format && src.format.preset) || '';

    const browserHost = body.querySelector('#remote-browser-host');
    async function browseDir(targetPath) {
      browserHost.classList.remove('hidden');
      browserHost.innerHTML = '<div class="small muted">Loading remote directory...</div>';
      try {
        const res = await request('/api/ssh/browse', { method: 'POST', body: { server_id: srv.id, path: targetPath } });
        browserHost.innerHTML = '';
        const head = document.createElement('div');
        head.className = 'browser-head';
        head.innerHTML = `<span class="mono small browser-path">${escapeHtml(res.path)} (${escapeHtml(res.mode)})</span>`;
        if (res.parent) {
          const up = document.createElement('button');
          up.type = 'button';
          up.className = 'btn btn-ghost btn-sm';
          up.textContent = '.. Up';
          up.addEventListener('click', () => browseDir(res.parent));
          head.appendChild(up);
        }
        const pickDir = document.createElement('button');
        pickDir.type = 'button';
        pickDir.className = 'btn btn-secondary btn-sm';
        pickDir.textContent = 'Select This Dir';
        pickDir.addEventListener('click', () => {
          body.querySelector('#src-path').value = res.path;
          if (!body.querySelector('#src-glob').value) body.querySelector('#src-glob').value = '*access*.log*';
          body.querySelector('#src-recursive').checked = true;
          browserHost.classList.add('hidden');
        });
        head.appendChild(pickDir);
        browserHost.appendChild(head);

        const list = document.createElement('div');
        list.className = 'browser-list';
        (res.entries || []).forEach((ent) => {
          const row = document.createElement('div');
          row.className = 'browser-row';
          row.innerHTML = `<span class="mono browser-entry-label">${ico(ent.is_dir ? 'folder' : 'file')}${escapeHtml(ent.name)}</span><span class="muted small mono">${ent.is_dir ? '' : fmtBytes(ent.size)}</span>`;
          row.addEventListener('click', () => {
            if (ent.is_dir) {
              browseDir(ent.path);
            } else {
              body.querySelector('#src-path').value = ent.path;
              body.querySelector('#src-recursive').checked = false;
              if (!body.querySelector('#src-name').value) body.querySelector('#src-name').value = ent.name;
              browserHost.classList.add('hidden');
            }
          });
          list.appendChild(row);
        });
        browserHost.appendChild(list);
      } catch (err) {
        browserHost.innerHTML = `<div class="server-error">${escapeHtml(err.message)}</div>`;
      }
    }

    body.querySelector('#btn-browse-remote').addEventListener('click', () => {
      const cur = body.querySelector('#src-path').value.trim();
      browseDir(cur || (srv.transport === 'local' ? '.' : '/var/log'));
    });

    const foot = document.createElement('div');
    foot.className = 'form-actions';
    const bCancel = document.createElement('button');
    bCancel.className = 'btn btn-ghost btn-sm';
    bCancel.textContent = window.I18N.t('action.cancel');
    bCancel.addEventListener('click', closeModal);

    const bSave = document.createElement('button');
    bSave.className = 'btn btn-primary btn-sm';
    bSave.textContent = existing ? 'Save Source' : 'Add Source';
    bSave.addEventListener('click', async () => {
      const payload = {
        name: body.querySelector('#src-name').value.trim(),
        path: body.querySelector('#src-path').value.trim(),
        glob_pattern: body.querySelector('#src-glob').value.trim(),
        exclude_paths: body.querySelector('#src-exclude-paths').value.trim(),
        recursive: body.querySelector('#src-recursive').checked,
        format: {
          engine: body.querySelector('#src-engine').value,
          preset: body.querySelector('#src-preset').value,
          pattern: body.querySelector('#src-pattern').value.trim(),
        },
        read_compressed: body.querySelector('#src-comp').checked,
        enabled: body.querySelector('#src-enabled').checked,
      };
      try {
        if (existing) {
          await request(`/api/sources/${encodeURIComponent(existing.id)}`, { method: 'PUT', body: payload });
          toast('Source updated', 'ok');
        } else {
          await request(`/api/servers/${encodeURIComponent(srv.id)}/sources`, { method: 'POST', body: payload });
          toast('Source added', 'ok');
        }
        closeModal();
        onSaved();
      } catch (err) {
        toast(err.message, 'error');
      }
    });

    foot.append(bCancel, bSave);
    openModal({ title: `${existing ? 'Edit' : 'Add'} Log Source — ${srv.name}`, bodyEl: body, footerEl: foot });
  }

  async function openSSHImportModal(onImported, allGroups = []) {
    try {
      const res = await request('/api/ssh/hosts');
      const hosts = res.hosts || [];
      const body = document.createElement('div');
      body.className = 'form-stack';
      body.innerHTML = `<div class="small muted mono">Source: ${escapeHtml(res.config_path || '~/.ssh/config')}</div>`;

      if (hosts.length === 0) {
        body.innerHTML += '<p class="muted">No concrete Host aliases found in your SSH config file.</p>';
      } else {
        const cfgBlock = document.createElement('div');
        cfgBlock.className = 'form-stack';
        cfgBlock.innerHTML = `
          <label class="field">
            <span>匯入至主機分組（選填，將套用至所選主機）</span>
            <input type="text" id="imp-group" list="server-groups-list" placeholder="production / personal / edge">
          </label>
          <label class="field">
            <span>預設日誌路徑（支援多路徑，每行一個檔案或目錄，例如按站點分檔的目錄）</span>
            <textarea id="imp-log-paths" rows="2">/var/log/nginx</textarea>
          </label>
          <div class="grid-2-tight">
            <label class="field">
              <span>目錄檔名過濾 Glob（多模式以逗號分隔）</span>
              <input type="text" id="imp-glob" value="*access*.log*" placeholder="*access*.log*,*.access.log*">
            </label>
            <div class="form-stack checkbox-align">
              <label class="checkbox-field"><input type="checkbox" id="imp-recursive" checked><span>遞迴掃描子目錄 (Recursive)</span></label>
            </div>
          </div>
          <div class="grid-2-tight">
            <label class="checkbox-field"><input type="checkbox" id="imp-compressed" checked><span>同時匯入壓縮輪轉檔 (.gz / .bz2 / .xz)</span></label>
            <label class="checkbox-field"><input type="checkbox" id="imp-sudo"><span>啟用 <code>sudo -n</code>（適用 root:adm 權限目錄）</span></label>
          </div>`;
        body.appendChild(cfgBlock);
        appendGroupChips(cfgBlock, allGroups, cfgBlock.querySelector('#imp-group'));

        const list = document.createElement('div');
        list.className = 'browser-list';
        hosts.forEach((h, i) => {
          const row = document.createElement('label');
          row.className = 'browser-row';
          row.innerHTML = `
            <span class="checkbox-field">
              <input type="checkbox" class="imp-host-cb" data-idx="${i}">
              <strong>${escapeHtml(h.alias)}</strong>
              <span class="mono muted small">${escapeHtml(h.user ? h.user + '@' : '')}${escapeHtml(h.hostname)}:${h.port}${h.proxy_jump ? ' via ' + escapeHtml(h.proxy_jump) : ''}</span>
            </span>`;
          list.appendChild(row);
        });
        body.appendChild(list);
      }

      const foot = document.createElement('div');
      foot.className = 'form-actions';
      const bCancel = document.createElement('button');
      bCancel.className = 'btn btn-ghost btn-sm';
      bCancel.textContent = window.I18N.t('action.cancel');
      bCancel.addEventListener('click', closeModal);
      foot.appendChild(bCancel);

      if (hosts.length > 0) {
        const bImport = document.createElement('button');
        bImport.className = 'btn btn-primary btn-sm';
        bImport.textContent = 'Import Selected';
        bImport.addEventListener('click', async () => {
          const selected = Array.from(body.querySelectorAll('.imp-host-cb:checked')).map((cb) => hosts[Number(cb.getAttribute('data-idx'))]);
          if (selected.length === 0) {
            toast('Select at least one host', 'error');
            return;
          }
          const groupName = body.querySelector('#imp-group').value.trim();
          const logPaths = parseMultiPaths(body.querySelector('#imp-log-paths').value);
          const glob = body.querySelector('#imp-glob').value.trim();
          const recursive = body.querySelector('#imp-recursive').checked;
          const readCompressed = body.querySelector('#imp-compressed').checked;
          const useSudo = body.querySelector('#imp-sudo').checked;
          let okCount = 0;
          for (const h of selected) {
            try {
              const payload = {
                name: h.alias,
                group_name: groupName,
                transport: 'ssh',
                ssh_alias: h.alias,
                host: h.hostname,
                port: h.port || 22,
                username: h.user || '',
                identity_file: (h.identity_files && h.identity_files[0]) || '',
                proxy_jump: h.proxy_jump || '',
                host_key_policy: 'tofu',
                read_mode: 'auto',
                use_sudo: useSudo,
                enabled: true,
              };
              if (logPaths.length > 0) {
                payload.sources = buildSourcesFromPaths(logPaths, glob, recursive, readCompressed);
              }
              await request('/api/servers', { method: 'POST', body: payload });
              okCount++;
            } catch (err) {
              toast(`${h.alias}: ${err.message}`, 'error');
            }
          }
          if (okCount > 0) {
            toast(`Imported ${okCount} server(s)`, 'ok');
            closeModal();
            onImported();
          }
        });
        foot.appendChild(bImport);
      }

      openModal({ title: window.I18N.t('servers.importSSH'), bodyEl: body, footerEl: foot });
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  function renderSyncRuns(tbody, runs) {
    tbody.innerHTML = '';
    if (!runs || runs.length === 0) {
      tbody.innerHTML = `<tr><td colspan="8" class="muted small">${escapeHtml(window.I18N.t('empty.noData'))}</td></tr>`;
      return;
    }
    runs.forEach((r) => {
      const tr = document.createElement('tr');
      tr.innerHTML = `
        <td class="mono small">${escapeHtml(fmtTime(r.started_at))}</td>
        <td><strong>${escapeHtml(r.server_name || r.server_id)}</strong></td>
        <td><span class="badge badge-subtle">${escapeHtml(r.trigger)}</span></td>
        <td>${r.status === 'ok' ? '<span class="badge badge-ok">OK</span>' : '<span class="badge badge-error">Error</span>'}</td>
        <td class="mono">${fmtNum(r.files_scanned)}</td>
        <td class="mono">${fmtBytes(r.bytes_read)}</td>
        <td class="mono">+${fmtNum(r.rows_inserted)}</td>
        <td class="small ${r.error ? 'badge-error' : 'muted'}">${escapeHtml(r.error || `${r.lines_parsed} parsed, ${r.lines_skipped} skipped`)}</td>`;
      tbody.appendChild(tr);
    });
  }

  window.ServersUI = {
    renderServerCards,
    renderSyncRuns,
    openServerModal,
    openSSHImportModal,
    openRenameGroupModal,
  };
})();
