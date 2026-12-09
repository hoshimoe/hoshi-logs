// Synchronous pre-paint appearance bootstrap (zero FOUC, strict CSP compliant).
// Restores color mode (light | dark | auto) and 6 Hoshi palette blooms
// (astral | lilac | rose | sky | peach | mint) before stylesheets paint frame 1.
(() => {
  if (!document.head.querySelector('meta[name="darkreader-lock"]')) {
    const lock = document.createElement('meta');
    lock.name = 'darkreader-lock';
    document.head.appendChild(lock);
  }
  let csMeta = document.head.querySelector('meta[name="color-scheme"]');
  if (!csMeta) {
    csMeta = document.createElement('meta');
    csMeta.name = 'color-scheme';
    document.head.appendChild(csMeta);
  }

  const MODE_KEY = 'hoshi_logs_color_mode';
  const BLOOM_KEY = 'hoshi_logs_bloom';
  const MODES = ['light', 'dark', 'auto'];
  const BLOOMS = ['astral', 'lilac', 'rose', 'sky', 'peach', 'mint'];
  const media = window.matchMedia ? window.matchMedia('(prefers-color-scheme: dark)') : { matches: true, addEventListener: () => {} };
  const root = document.documentElement;

  let mode = 'auto';
  let bloom = 'astral';
  let seq = 0;

  function loadStored() {
    let nextMode = 'auto';
    let nextBloom = 'astral';
    try {
      const savedMode = localStorage.getItem(MODE_KEY);
      if (MODES.includes(savedMode)) nextMode = savedMode;
      else {
        const legacy = localStorage.getItem('hoshi_logs_theme');
        if (legacy === 'light' || legacy === 'dark') nextMode = legacy;
      }
      const savedBloom = localStorage.getItem(BLOOM_KEY);
      if (BLOOMS.includes(savedBloom)) nextBloom = savedBloom;
    } catch (_) {}
    mode = nextMode;
    bloom = nextBloom;
  }

  function resolvedScheme() {
    return mode === 'auto' ? (media.matches ? 'dark' : 'light') : mode;
  }

  function suppressTransitions() {
    root.classList.add('appearance-updating');
    const cur = ++seq;
    const raf = window.requestAnimationFrame || ((fn) => setTimeout(fn, 16));
    raf(() => raf(() => {
      if (cur === seq) root.classList.remove('appearance-updating');
    }));
  }

  function apply(suppress) {
    const scheme = resolvedScheme();
    if (suppress) suppressTransitions();
    root.dataset.colorMode = mode;
    root.dataset.colorScheme = scheme;
    root.dataset.bloom = bloom;
    // Set UA color-scheme immediately so the browser canvas never flashes white before CSS arrives.
    csMeta.content = scheme;
    window.dispatchEvent(new CustomEvent('hoshi:appearance', {
      detail: { mode, scheme, bloom },
    }));
  }

  loadStored();
  // Apply synchronously BEFORE styles.css paints frame 1!
  apply(false);

  if (media && media.addEventListener) {
    media.addEventListener('change', () => {
      if (mode === 'auto') apply(true);
    });
  }

  window.addEventListener('storage', (ev) => {
    if (ev.key !== MODE_KEY && ev.key !== BLOOM_KEY && ev.key !== null) return;
    loadStored();
    apply(true);
  });

  window.ThemeCtrl = {
    MODES,
    BLOOMS,
    getMode: () => mode,
    getBloom: () => bloom,
    getScheme: () => resolvedScheme(),
    setMode(next) {
      if (!MODES.includes(next)) next = 'auto';
      mode = next;
      try { localStorage.setItem(MODE_KEY, mode); } catch (_) {}
      apply(true);
    },
    setBloom(next) {
      if (!BLOOMS.includes(next)) next = 'astral';
      bloom = next;
      try { localStorage.setItem(BLOOM_KEY, bloom); } catch (_) {}
      apply(true);
    },
  };
})();
