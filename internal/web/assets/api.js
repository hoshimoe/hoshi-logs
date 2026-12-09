(() => {
  async function request(url, opts = {}) {
    const headers = Object.assign({}, opts.headers || {});
    if (opts.body !== undefined && typeof opts.body !== 'string') {
      headers['Content-Type'] = 'application/json';
      opts.body = JSON.stringify(opts.body);
    }
    const resp = await fetch(url, Object.assign({}, opts, { headers }));
    const text = await resp.text();
    let data = null;
    try { data = text ? JSON.parse(text) : null; } catch (_) {}
    if (!resp.ok) {
      const msg = (data && data.error) ? data.error : `HTTP ${resp.status}`;
      throw new Error(msg);
    }
    return data;
  }

  function escapeHtml(s) {
    return String(s == null ? '' : s)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;')
      .replace(/'/g, '&#39;');
  }

  function fmtNum(n) {
    return Number(n || 0).toLocaleString();
  }

  function fmtBytes(b) {
    const n = Number(b || 0);
    if (n < 1024) return `${n} B`;
    const units = ['KB', 'MB', 'GB', 'TB'];
    let v = n / 1024;
    let i = 0;
    while (v >= 1024 && i < units.length - 1) { v /= 1024; i++; }
    return `${v.toFixed(v >= 100 ? 0 : 1)} ${units[i]}`;
  }

  function fmtTime(tsUnix) {
    if (!tsUnix) return '—';
    const d = new Date(tsUnix * 1000);
    return d.toLocaleString(undefined, {
      year: 'numeric', month: '2-digit', day: '2-digit',
      hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false,
    });
  }

  function fmtShortTime(tsUnix, bucketSec) {
    if (!tsUnix) return '';
    const d = new Date(tsUnix * 1000);
    if (bucketSec >= 86400) {
      return d.toLocaleDateString(undefined, { month: '2-digit', day: '2-digit' });
    }
    return d.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit', hour12: false });
  }

  function fmtRelative(tsUnix) {
    if (!tsUnix) return '—';
    const diff = Math.max(0, Math.floor(Date.now() / 1000) - tsUnix);
    if (diff < 60) return `${diff}s ago`;
    if (diff < 3600) return `${Math.floor(diff / 60)}m ago`;
    if (diff < 86400) return `${Math.floor(diff / 3600)}h ago`;
    return `${Math.floor(diff / 86400)}d ago`;
  }

  function countryFlag(code) {
    if (!code || code.length !== 2 || code === 'LA') return '';
    const upper = code.toUpperCase();
    const base = 0x1F1E6;
    const c1 = upper.charCodeAt(0) - 65;
    const c2 = upper.charCodeAt(1) - 65;
    if (c1 < 0 || c1 > 25 || c2 < 0 || c2 > 25) return '';
    return String.fromCodePoint(base + c1, base + c2);
  }

  function statusBadgeClass(status) {
    if (status >= 500) return 'badge-5xx';
    if (status >= 400) return 'badge-4xx';
    if (status >= 300) return 'badge-3xx';
    if (status >= 200) return 'badge-2xx';
    return 'badge-subtle';
  }

  function toast(msg, kind = 'info') {
    const stack = document.getElementById('toast-stack');
    if (!stack) return;
    const el = document.createElement('div');
    el.className = `toast ${kind}`;
    el.textContent = msg;
    stack.appendChild(el);
    setTimeout(() => { el.remove(); }, 4200);
  }

  let onModalCancel = null;

  function openModal({ title, bodyEl, footerEl, onCancel = null }) {
    if (onModalCancel) {
      const prev = onModalCancel;
      onModalCancel = null;
      prev();
    }
    onModalCancel = onCancel;
    const bd = document.getElementById('modal-backdrop');
    document.getElementById('modal-title').textContent = title || '';
    const body = document.getElementById('modal-body');
    const footer = document.getElementById('modal-footer');
    body.innerHTML = '';
    footer.innerHTML = '';
    if (typeof bodyEl === 'string') body.innerHTML = bodyEl;
    else if (bodyEl) body.appendChild(bodyEl);
    if (typeof footerEl === 'string') footer.innerHTML = footerEl;
    else if (footerEl) footer.appendChild(footerEl);
    bd.classList.remove('hidden');
  }

  function closeModal(silent = false) {
    document.getElementById('modal-backdrop').classList.add('hidden');
    if (onModalCancel) {
      const cb = onModalCancel;
      onModalCancel = null;
      if (!silent) cb();
    }
  }

  function copyText(text, label = 'Copied') {
    if (!navigator.clipboard) {
      toast('Clipboard unavailable', 'error');
      return;
    }
    navigator.clipboard.writeText(String(text || '')).then(
      () => toast(label, 'ok'),
      () => toast('Copy failed', 'error')
    );
  }

  function confirmDialog({ title, message, checkboxLabel, checkboxDefault = true, confirmText = 'Confirm', danger = false }) {
    return new Promise((resolve) => {
      let settled = false;
      const done = (val) => {
        if (settled) return;
        settled = true;
        resolve(val);
      };
      const body = document.createElement('div');
      body.className = 'form-stack';
      const p = document.createElement('p');
      p.className = 'confirm-msg';
      p.textContent = message;
      body.appendChild(p);

      let cb = null;
      if (checkboxLabel) {
        const lbl = document.createElement('label');
        lbl.className = 'checkbox-field';
        cb = document.createElement('input');
        cb.type = 'checkbox';
        cb.checked = Boolean(checkboxDefault);
        const sp = document.createElement('span');
        sp.textContent = checkboxLabel;
        lbl.append(cb, sp);
        body.appendChild(lbl);
      }

      const foot = document.createElement('div');
      foot.className = 'form-actions';
      const bCancel = document.createElement('button');
      bCancel.className = 'btn btn-ghost btn-sm';
      bCancel.textContent = window.I18N ? window.I18N.t('action.cancel') : 'Cancel';
      bCancel.addEventListener('click', () => { closeModal(true); done({ ok: false, checked: false }); });

      const bOk = document.createElement('button');
      bOk.className = `btn ${danger ? 'btn-danger' : 'btn-primary'} btn-sm`;
      bOk.textContent = confirmText;
      bOk.addEventListener('click', () => { closeModal(true); done({ ok: true, checked: cb ? cb.checked : false }); });

      foot.append(bCancel, bOk);
      openModal({ title, bodyEl: body, footerEl: foot, onCancel: () => done({ ok: false, checked: false }) });
    });
  }

  window.API = {
    request,
    escapeHtml,
    fmtNum,
    fmtBytes,
    fmtTime,
    fmtShortTime,
    fmtRelative,
    countryFlag,
    statusBadgeClass,
    toast,
    openModal,
    closeModal,
    copyText,
    confirmDialog,
  };
})();
