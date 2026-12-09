// Interactive 3D Celestial Observatory Globe (Canvas 2D high-DPI spherical projection).
// Supports drag-to-rotate with inertia, scroll zoom, animated fly-to, geodesic starlight arcs,
// 3D surface elevation beacons, hover tooltips, and click-to-inspect country drill-down.
(() => {
  const DEG = Math.PI / 180;
  const RINGS = window.WORLD_LAND_RINGS || [];

  function latLonToVec(latDeg, lonDeg) {
    const lat = latDeg * DEG;
    const lon = lonDeg * DEG;
    const cosLat = Math.cos(lat);
    return [
      cosLat * Math.sin(lon),
      Math.sin(lat),
      cosLat * Math.cos(lon),
    ];
  }

  // Rotate world vector by camera yaw (lon) and pitch (lat)
  function projectVec(v, cosYaw, sinYaw, cosPitch, sinPitch) {
    // Yaw around Y axis
    const x1 = v[0] * cosYaw - v[2] * sinYaw;
    const z1 = v[0] * sinYaw + v[2] * cosYaw;
    const y1 = v[1];
    // Pitch around X axis
    const y2 = y1 * cosPitch - z1 * sinPitch;
    const z2 = y1 * sinPitch + z1 * cosPitch;
    return [x1, y2, z2];
  }

  function slerpLatLon(lat1, lon1, lat2, lon2, steps) {
    const a = latLonToVec(lat1, lon1);
    const b = latLonToVec(lat2, lon2);
    let dot = a[0] * b[0] + a[1] * b[1] + a[2] * b[2];
    dot = Math.max(-1, Math.min(1, dot));
    const omega = Math.acos(dot);
    const pts = [];
    for (let i = 0; i <= steps; i++) {
      const t = i / steps;
      let x, y, z;
      if (omega < 0.001) {
        x = a[0] + (b[0] - a[0]) * t;
        y = a[1] + (b[1] - a[1]) * t;
        z = a[2] + (b[2] - a[2]) * t;
      } else {
        const s0 = Math.sin((1 - t) * omega) / Math.sin(omega);
        const s1 = Math.sin(t * omega) / Math.sin(omega);
        x = a[0] * s0 + b[0] * s1;
        y = a[1] * s0 + b[1] * s1;
        z = a[2] * s0 + b[2] * s1;
      }
      // Lift arc gracefully above sphere surface proportional to distance
      const arcLift = Math.sin(Math.PI * t) * Math.min(0.28, 0.07 + omega * 0.12);
      const scale = 1 + arcLift;
      pts.push([x * scale, y * scale, z * scale]);
    }
    return pts;
  }

  // Precompute landmass unit vectors once for 60fps rendering
  const PRECOMPUTED_RINGS = RINGS.map((ring) => ring.map(([lon, lat]) => latLonToVec(lat, lon)));

  class ObservatoryGlobe {
    constructor(canvas, opts = {}) {
      this.canvas = canvas;
      this.ctx = canvas.getContext('2d');
      this.tooltipEl = opts.tooltipEl || null;
      this.onSelectCountry = opts.onSelectCountry || null;
      this.onExpand = opts.onExpand || null;
      this.allowZoom = Boolean(opts.allowZoom);
      this.compact = Boolean(opts.compact);

      this.countries = [];
      this.cities = [];
      this.selectedCountry = '';
      this.externalHoverCountry = '';
      this.hoveredCountry = null;
      this.projectedBeacons = [];
      this.arcs = [];

      // Camera spherical orientation (radians): start framing East Asia & Europe nicely
      this.yaw = (opts.initLon ?? 115) * DEG;
      this.pitch = (opts.initLat ?? 24) * DEG;
      this.targetYaw = null;
      this.targetPitch = null;
      this.velYaw = 0;
      this.velPitch = 0;
      this.zoom = 1;
      this.targetZoom = 1;

      this.autoSpin = opts.autoSpin !== false;
      this.showArcs = true;
      this.dragging = false;
      this.dragDist = 0;
      this.lastX = 0;
      this.lastY = 0;
      this.hovering = false;
      this.destroyed = false;
      this.animId = null;
      this.lastFrame = performance.now();
      this.reducedMotion = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;

      this._bindEvents();
      this._resize();
      this._resizeObserver = new ResizeObserver(() => this._resize());
      this._resizeObserver.observe(canvas.parentElement || canvas);
      this._loop(performance.now());
    }

    setData(countries, cities) {
      this.countries = countries || [];
      this.cities = cities || [];
      this._rebuildArcs();
    }

    setSelectedCountry(code) {
      this.selectedCountry = (code || '').toUpperCase();
      if (this.selectedCountry) {
        const hit = this.countries.find((c) => c.country_code.toUpperCase() === this.selectedCountry);
        if (hit) this.flyTo(hit.lat, hit.lon);
      }
    }

    setHoverCountry(code) {
      this.externalHoverCountry = (code || '').toUpperCase();
    }

    zoomBy(factor) {
      this.targetZoom = Math.max(0.82, Math.min(2.2, this.targetZoom * factor));
    }

    setAutoSpin(v) {
      this.autoSpin = Boolean(v);
    }

    setShowArcs(v) {
      this.showArcs = Boolean(v);
    }

    flyTo(latDeg, lonDeg) {
      this.targetPitch = Math.max(-68, Math.min(68, latDeg)) * DEG;
      // Pick shortest angular path for yaw
      const rawTarget = lonDeg * DEG;
      let delta = (rawTarget - this.yaw) % (Math.PI * 2);
      if (delta > Math.PI) delta -= Math.PI * 2;
      if (delta < -Math.PI) delta += Math.PI * 2;
      this.targetYaw = this.yaw + delta;
      this.velYaw = 0;
      this.velPitch = 0;
    }

    resetView() {
      this.targetZoom = 1;
      this.flyTo(24, 115);
    }

    destroy() {
      this.destroyed = true;
      if (this.animId) cancelAnimationFrame(this.animId);
      if (this._resizeObserver) this._resizeObserver.disconnect();
    }

    _rebuildArcs() {
      this.arcs = [];
      if (this.countries.length < 2) return;
      // Connect top origin countries gracefully toward the #1 traffic hub
      const hub = this.countries[0];
      const maxArcs = Math.min(10, this.countries.length - 1);
      for (let i = 1; i <= maxArcs; i++) {
        const src = this.countries[i];
        const pts = slerpLatLon(src.lat, src.lon, hub.lat, hub.lon, 32);
        this.arcs.push({
          pts,
          phase: (i * 0.17) % 1,
          speed: 0.18 + (i % 3) * 0.05,
          weight: src.count / Math.max(1, hub.count),
          code: src.country_code,
        });
      }
    }

    _resize() {
      const parent = this.canvas.parentElement;
      if (!parent) return;
      const rect = parent.getBoundingClientRect();
      const dpr = Math.min(window.devicePixelRatio || 1, 2);
      const w = Math.max(240, Math.floor(rect.width));
      const h = Math.max(240, Math.floor(rect.height));
      if (this.w === w && this.h === h && this.dpr === dpr) return;
      this.w = w;
      this.h = h;
      this.dpr = dpr;
      this.canvas.width = w * dpr;
      this.canvas.height = h * dpr;
      this.ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    }

    _bindEvents() {
      const c = this.canvas;
      c.addEventListener('pointerdown', (ev) => {
        this.dragging = true;
        this.dragDist = 0;
        this.lastX = ev.clientX;
        this.lastY = ev.clientY;
        this.targetYaw = null;
        this.targetPitch = null;
        this.velYaw = 0;
        this.velPitch = 0;
        c.setPointerCapture(ev.pointerId);
        c.classList.add('grabbing');
      });

      c.addEventListener('pointermove', (ev) => {
        const rect = c.getBoundingClientRect();
        const mx = ev.clientX - rect.left;
        const my = ev.clientY - rect.top;

        if (this.dragging) {
          const dx = ev.clientX - this.lastX;
          const dy = ev.clientY - this.lastY;
          this.lastX = ev.clientX;
          this.lastY = ev.clientY;
          this.dragDist += Math.hypot(dx, dy);
          const sens = 0.0055 / Math.sqrt(this.zoom);
          this.yaw -= dx * sens;
          this.pitch = Math.max(-68 * DEG, Math.min(68 * DEG, this.pitch + dy * sens));
          this.velYaw = -dx * sens * 0.45;
          this.velPitch = dy * sens * 0.45;
          this._hideTooltip();
          return;
        }

        const hit = this._hitTest(mx, my);
        this.hoveredCountry = hit;
        c.style.cursor = hit ? 'pointer' : 'grab';
        if (hit) {
          this._showTooltip(hit, mx, my);
        } else {
          this._hideTooltip();
        }
      });

      const endDrag = (ev) => {
        if (!this.dragging) return;
        this.dragging = false;
        c.classList.remove('grabbing');
        if (this.dragDist < 6) {
          const rect = c.getBoundingClientRect();
          const hit = this._hitTest(ev.clientX - rect.left, ev.clientY - rect.top);
          if (hit && this.onSelectCountry) {
            this.onSelectCountry(hit.country);
          }
        }
      };

      c.addEventListener('pointerup', endDrag);
      c.addEventListener('pointercancel', endDrag);
      c.addEventListener('pointerenter', () => { this.hovering = true; });
      c.addEventListener('pointerleave', () => {
        this.hovering = false;
        this.hoveredCountry = null;
        this._hideTooltip();
      });

      c.addEventListener('dblclick', () => {
        if (this.compact && this.onExpand) this.onExpand(this.selectedCountry);
      });

      if (this.allowZoom) {
        c.addEventListener('wheel', (ev) => {
          ev.preventDefault();
          const factor = ev.deltaY < 0 ? 1.1 : 0.91;
          this.targetZoom = Math.max(0.82, Math.min(2.2, this.targetZoom * factor));
        }, { passive: false });
      }
    }

    _hitTest(mx, my) {
      let best = null;
      let bestDist = 20;
      for (const b of this.projectedBeacons) {
        const d = Math.hypot(mx - b.x, my - b.y);
        const r = Math.max(12, b.radius + 7);
        if (d <= r && d < bestDist) {
          bestDist = d;
          best = b;
        }
      }
      return best;
    }

    _showTooltip(beacon, mx, my) {
      if (!this.tooltipEl) return;
      const c = beacon.country;
      const { escapeHtml, fmtNum, countryFlag } = window.API;
      const botPct = c.count > 0 ? Math.round((c.bot_count / c.count) * 100) : 0;
      const errPct = c.count > 0 ? Math.round((c.error_count / c.count) * 100) : 0;
      this.tooltipEl.innerHTML = `
        <div class="globe-tip-head">${countryFlag(c.country_code)} <strong>${escapeHtml(c.country || c.country_code)}</strong> <span class="mono muted">${escapeHtml(c.country_code)}</span></div>
        <div class="globe-tip-meta"><span>${fmtNum(c.count)} reqs</span> · <span>${fmtNum(c.unique_ips)} IPs</span> · <span>${botPct}% bot</span>${errPct > 0 ? ` · <span>${errPct}% err</span>` : ''}</div>
        <div class="globe-tip-hint">${escapeHtml(window.I18N.t('globe.clickHint'))}</div>`;
      this.tooltipEl.classList.remove('hidden');
      let x = mx + 16;
      let y = my - 14;
      const tw = this.tooltipEl.offsetWidth || 180;
      const th = this.tooltipEl.offsetHeight || 60;
      if (x + tw > this.w - 10) x = mx - tw - 14;
      if (y + th > this.h - 10) y = this.h - th - 10;
      if (y < 8) y = 8;
      if (x < 8) x = 8;
      this.tooltipEl.style.left = `${x}px`;
      this.tooltipEl.style.top = `${y}px`;
    }

    _hideTooltip() {
      if (this.tooltipEl) this.tooltipEl.classList.add('hidden');
    }

    _palette() {
      const dark = document.documentElement.getAttribute('data-color-scheme') === 'dark';
      const cs = getComputedStyle(document.documentElement);
      const acc = (cs.getPropertyValue('--accent-rgb') || (dark ? '176 196 255' : '76 92 178')).trim();
      const gold = (cs.getPropertyValue('--gold-rgb') || (dark ? '232 192 124' : '168 122 52')).trim();
      const bot = (cs.getPropertyValue('--bot-rgb') || (dark ? '194 156 247' : '126 84 186')).trim();
      const seal = (cs.getPropertyValue('--seal-rgb') || (dark ? '224 104 92' : '176 63 52')).trim();
      if (dark) {
        return {
          dark: true,
          haloInner: `rgb(${acc} / 0.22)`,
          haloMid: `rgb(${gold} / 0.09)`,
          sphereLight: '#1c243b',
          sphereMid: '#101627',
          sphereDark: '#070a12',
          rimStroke: `rgb(${acc} / 0.30)`,
          orbitStroke: `rgb(${gold} / 0.24)`,
          graticule: `rgb(${acc} / 0.09)`,
          equator: `rgb(${gold} / 0.22)`,
          landFill: `rgb(${acc} / 0.16)`,
          landStroke: `rgb(${acc} / 0.38)`,
          beaconGold: `rgb(${gold})`,
          beaconGoldGlow: `rgb(${gold} / 0.45)`,
          beaconBot: `rgb(${bot})`,
          beaconBotGlow: `rgb(${bot} / 0.42)`,
          beaconErr: `rgb(${seal})`,
          beaconErrGlow: `rgb(${seal} / 0.45)`,
          cityDot: `rgb(${gold} / 0.65)`,
          arcStroke: `rgb(${acc} / 0.26)`,
          arcPulse: `rgb(${gold})`,
          labelBg: 'rgba(11, 15, 26, 0.84)',
          labelText: '#eef2fb',
        };
      }
      return {
        dark: false,
        haloInner: `rgb(${acc} / 0.14)`,
        haloMid: `rgb(${gold} / 0.08)`,
        sphereLight: '#ffffff',
        sphereMid: '#f2efe8',
        sphereDark: '#e2ddd2',
        rimStroke: `rgb(${acc} / 0.26)`,
        orbitStroke: `rgb(${gold} / 0.28)`,
        graticule: 'rgba(26, 29, 38, 0.075)',
        equator: `rgb(${gold} / 0.24)`,
        landFill: `rgb(${acc} / 0.14)`,
        landStroke: `rgb(${acc} / 0.40)`,
        beaconGold: `rgb(${gold})`,
        beaconGoldGlow: `rgb(${gold} / 0.34)`,
        beaconBot: `rgb(${bot})`,
        beaconBotGlow: `rgb(${bot} / 0.32)`,
        beaconErr: `rgb(${seal})`,
        beaconErrGlow: `rgb(${seal} / 0.36)`,
        cityDot: `rgb(${gold} / 0.65)`,
        arcStroke: `rgb(${acc} / 0.28)`,
        arcPulse: `rgb(${seal})`,
        labelBg: 'rgba(252, 251, 248, 0.92)',
        labelText: '#1a1d26',
      };
    }

    _loop(now) {
      if (this.destroyed) return;
      const dt = Math.min(0.05, (now - this.lastFrame) / 1000);
      this.lastFrame = now;

      // Update camera physics
      if (this.targetYaw !== null && this.targetPitch !== null) {
        const k = 1 - Math.exp(-6.5 * dt);
        this.yaw += (this.targetYaw - this.yaw) * k;
        this.pitch += (this.targetPitch - this.pitch) * k;
        if (Math.abs(this.targetYaw - this.yaw) < 0.002 && Math.abs(this.targetPitch - this.pitch) < 0.002) {
          this.yaw = this.targetYaw;
          this.pitch = this.targetPitch;
          this.targetYaw = null;
          this.targetPitch = null;
        }
      } else if (!this.dragging) {
        this.yaw += this.velYaw;
        this.pitch = Math.max(-68 * DEG, Math.min(68 * DEG, this.pitch + this.velPitch));
        this.velYaw *= Math.pow(0.06, dt);
        this.velPitch *= Math.pow(0.06, dt);
        if (Math.abs(this.velYaw) < 0.0001) this.velYaw = 0;
        if (Math.abs(this.velPitch) < 0.0001) this.velPitch = 0;

        if (this.autoSpin && !this.hovering && !this.selectedCountry && !this.reducedMotion) {
          this.yaw += dt * 0.11;
        }
      }

      this.zoom += (this.targetZoom - this.zoom) * (1 - Math.exp(-8 * dt));
      this._render(now / 1000);
      this.animId = requestAnimationFrame((t) => this._loop(t));
    }

    _render(timeSec) {
      const ctx = this.ctx;
      const w = this.w;
      const h = this.h;
      if (!w || !h) return;

      const pal = this._palette();
      ctx.clearRect(0, 0, w, h);

      const cx = w / 2;
      const cy = h / 2;
      const baseR = Math.min(w, h) * (this.compact ? 0.35 : 0.38);
      const R = baseR * this.zoom;

      const cosYaw = Math.cos(this.yaw);
      const sinYaw = Math.sin(this.yaw);
      const cosPitch = Math.cos(this.pitch);
      const sinPitch = Math.sin(this.pitch);

      // 1. Atmospheric outer Fresnel bloom
      const halo = ctx.createRadialGradient(cx, cy, R * 0.85, cx, cy, R * 1.38);
      halo.addColorStop(0, pal.haloInner);
      halo.addColorStop(0.55, pal.haloMid);
      halo.addColorStop(1, 'transparent');
      ctx.fillStyle = halo;
      ctx.beginPath();
      ctx.arc(cx, cy, R * 1.38, 0, Math.PI * 2);
      ctx.fill();

      // 2. Back half of celestial armillary orbital ring
      this._drawOrbitalRing(ctx, cx, cy, R * 1.15, timeSec, pal, false);

      // 3. Sphere volume with directional observatory shading
      const sphGrad = ctx.createRadialGradient(cx - R * 0.34, cy - R * 0.32, R * 0.08, cx, cy, R);
      sphGrad.addColorStop(0, pal.sphereLight);
      sphGrad.addColorStop(0.62, pal.sphereMid);
      sphGrad.addColorStop(1, pal.sphereDark);
      ctx.save();
      ctx.beginPath();
      ctx.arc(cx, cy, R, 0, Math.PI * 2);
      ctx.fillStyle = sphGrad;
      ctx.fill();
      ctx.clip();

      // 4. Delicate latitude / longitude graticule
      this._drawGraticule(ctx, cx, cy, R, cosYaw, sinYaw, cosPitch, sinPitch, pal);

      // 5. Real cartographic landmasses with horizon clipping
      this._drawLandmasses(ctx, cx, cy, R, cosYaw, sinYaw, cosPitch, sinPitch, pal);

      ctx.restore();

      // 6. Crisp sphere horizon rim highlight
      ctx.beginPath();
      ctx.arc(cx, cy, R, 0, Math.PI * 2);
      ctx.strokeStyle = pal.rimStroke;
      ctx.lineWidth = 1.15;
      ctx.stroke();

      // 7. Front half of celestial armillary orbital ring
      this._drawOrbitalRing(ctx, cx, cy, R * 1.15, timeSec, pal, true);

      // 8. Geodesic starlight traffic arcs
      if (this.showArcs && this.arcs.length > 0) {
        this._drawArcs(ctx, cx, cy, R, cosYaw, sinYaw, cosPitch, sinPitch, timeSec, pal);
      }

      // 9. City starlight pins (visible in expanded mode or zoomed in)
      if (!this.compact && this.cities.length > 0) {
        this._drawCities(ctx, cx, cy, R, cosYaw, sinYaw, cosPitch, sinPitch, pal);
      }

      // 10. Interactive 3D country beacons & elevation needles
      this._drawBeacons(ctx, cx, cy, R, cosYaw, sinYaw, cosPitch, sinPitch, timeSec, pal);
    }

    _drawOrbitalRing(ctx, cx, cy, ringR, timeSec, pal, frontHalf) {
      ctx.save();
      ctx.translate(cx, cy);
      ctx.rotate(-0.28);
      ctx.scale(1, 0.30);
      ctx.beginPath();
      ctx.arc(0, 0, ringR, frontHalf ? 0 : Math.PI, frontHalf ? Math.PI : Math.PI * 2);
      ctx.strokeStyle = pal.orbitStroke;
      ctx.lineWidth = 1.2;
      ctx.stroke();

      // Orbiting starlight marker on the armillary ring
      const ang = this.reducedMotion ? 0.8 : (timeSec * 0.22) % (Math.PI * 2);
      const isFront = ang >= 0 && ang <= Math.PI;
      if (isFront === frontHalf) {
        const sx = Math.cos(ang) * ringR;
        const sy = Math.sin(ang) * ringR;
        ctx.scale(1, 1 / 0.30);
        ctx.fillStyle = pal.beaconGold;
        ctx.beginPath();
        ctx.arc(sx, sy * 0.30, 2.3, 0, Math.PI * 2);
        ctx.fill();
      }
      ctx.restore();
    }

    _drawGraticule(ctx, cx, cy, R, cosYaw, sinYaw, cosPitch, sinPitch, pal) {
      ctx.lineWidth = 0.7;
      // Parallels
      for (const lat of [-60, -30, 0, 30, 60]) {
        ctx.beginPath();
        let pen = false;
        for (let lon = -180; lon <= 180; lon += 6) {
          const p = projectVec(latLonToVec(lat, lon), cosYaw, sinYaw, cosPitch, sinPitch);
          if (p[2] >= 0) {
            const sx = cx + p[0] * R;
            const sy = cy - p[1] * R;
            if (!pen) { ctx.moveTo(sx, sy); pen = true; }
            else ctx.lineTo(sx, sy);
          } else {
            pen = false;
          }
        }
        ctx.strokeStyle = lat === 0 ? pal.equator : pal.graticule;
        ctx.stroke();
      }
      // Meridians
      ctx.strokeStyle = pal.graticule;
      for (let lon = -180; lon < 180; lon += 30) {
        ctx.beginPath();
        let pen = false;
        for (let lat = -84; lat <= 84; lat += 6) {
          const p = projectVec(latLonToVec(lat, lon), cosYaw, sinYaw, cosPitch, sinPitch);
          if (p[2] >= 0) {
            const sx = cx + p[0] * R;
            const sy = cy - p[1] * R;
            if (!pen) { ctx.moveTo(sx, sy); pen = true; }
            else ctx.lineTo(sx, sy);
          } else {
            pen = false;
          }
        }
        ctx.stroke();
      }
    }

    _drawLandmasses(ctx, cx, cy, R, cosYaw, sinYaw, cosPitch, sinPitch, pal) {
      ctx.fillStyle = pal.landFill;
      ctx.strokeStyle = pal.landStroke;
      ctx.lineWidth = 0.9;

      for (const ring of PRECOMPUTED_RINGS) {
        const proj = ring.map((v) => projectVec(v, cosYaw, sinYaw, cosPitch, sinPitch));
        let anyVisible = false;
        for (let i = 0; i < proj.length; i++) {
          if (proj[i][2] > -0.05) { anyVisible = true; break; }
        }
        if (!anyVisible) continue;

        // Fill polygon clamped softly onto the visible hemisphere limb
        ctx.beginPath();
        for (let i = 0; i < proj.length; i++) {
          let [x, y, z] = proj[i];
          if (z < 0) {
            const len = Math.hypot(x, y) || 1;
            x /= len;
            y /= len;
          }
          const sx = cx + x * R;
          const sy = cy - y * R;
          if (i === 0) ctx.moveTo(sx, sy);
          else ctx.lineTo(sx, sy);
        }
        ctx.closePath();
        ctx.fill();

        // Stroke only front-facing coastline segments with clean horizon interpolation
        ctx.beginPath();
        let drawing = false;
        for (let i = 0; i < proj.length - 1; i++) {
          const a = proj[i];
          const b = proj[i + 1];
          if (a[2] >= 0 && b[2] >= 0) {
            if (!drawing) { ctx.moveTo(cx + a[0] * R, cy - a[1] * R); drawing = true; }
            ctx.lineTo(cx + b[0] * R, cy - b[1] * R);
          } else if (a[2] >= 0 && b[2] < 0) {
            const t = a[2] / (a[2] - b[2]);
            const hx = a[0] + (b[0] - a[0]) * t;
            const hy = a[1] + (b[1] - a[1]) * t;
            if (!drawing) ctx.moveTo(cx + a[0] * R, cy - a[1] * R);
            ctx.lineTo(cx + hx * R, cy - hy * R);
            drawing = false;
          } else if (a[2] < 0 && b[2] >= 0) {
            const t = a[2] / (a[2] - b[2]);
            const hx = a[0] + (b[0] - a[0]) * t;
            const hy = a[1] + (b[1] - a[1]) * t;
            ctx.moveTo(cx + hx * R, cy - hy * R);
            ctx.lineTo(cx + b[0] * R, cy - b[1] * R);
            drawing = true;
          } else {
            drawing = false;
          }
        }
        ctx.stroke();
      }
    }

    _drawArcs(ctx, cx, cy, R, cosYaw, sinYaw, cosPitch, sinPitch, timeSec, pal) {
      for (const arc of this.arcs) {
        ctx.beginPath();
        let pen = false;
        const screenPts = [];
        for (const v of arc.pts) {
          const p = projectVec(v, cosYaw, sinYaw, cosPitch, sinPitch);
          const vis = p[2] > -0.08;
          const sx = cx + p[0] * R;
          const sy = cy - p[1] * R;
          screenPts.push({ sx, sy, vis, z: p[2] });
          if (vis) {
            if (!pen) { ctx.moveTo(sx, sy); pen = true; }
            else ctx.lineTo(sx, sy);
          } else {
            pen = false;
          }
        }
        ctx.strokeStyle = pal.arcStroke;
        ctx.lineWidth = 1 + arc.weight * 0.8;
        ctx.stroke();

        // Traveling starlight pulse
        if (!this.reducedMotion && screenPts.length > 2) {
          const t = (arc.phase + timeSec * arc.speed) % 1;
          const idx = Math.floor(t * (screenPts.length - 1));
          const pt = screenPts[idx];
          if (pt && pt.vis && pt.z > 0) {
            ctx.beginPath();
            ctx.arc(pt.sx, pt.sy, 2.2, 0, Math.PI * 2);
            ctx.fillStyle = pal.arcPulse;
            ctx.fill();
          }
        }
      }
    }

    _drawCities(ctx, cx, cy, R, cosYaw, sinYaw, cosPitch, sinPitch, pal) {
      for (const city of this.cities) {
        const p = projectVec(latLonToVec(city.lat, city.lon), cosYaw, sinYaw, cosPitch, sinPitch);
        if (p[2] < 0.08) continue;
        const sx = cx + p[0] * R;
        const sy = cy - p[1] * R;
        const isSel = this.selectedCountry && city.country_code.toUpperCase() === this.selectedCountry;
        ctx.beginPath();
        ctx.arc(sx, sy, isSel ? 2.8 : 1.7, 0, Math.PI * 2);
        ctx.fillStyle = isSel ? pal.beaconGold : pal.cityDot;
        ctx.fill();
      }
    }

    _drawBeacons(ctx, cx, cy, R, cosYaw, sinYaw, cosPitch, sinPitch, timeSec, pal) {
      this.projectedBeacons = [];
      if (!this.countries || this.countries.length === 0) return;

      const maxCount = Math.max(1, ...this.countries.map((c) => c.count));
      const visible = [];

      for (const c of this.countries) {
        const v = latLonToVec(c.lat, c.lon);
        const p = projectVec(v, cosYaw, sinYaw, cosPitch, sinPitch);
        if (p[2] < 0.04) continue;

        const norm = Math.log10(c.count + 1) / Math.log10(maxCount + 1);
        const height = 0.035 + norm * 0.14;
        const tip = [p[0] * (1 + height), p[1] * (1 + height), p[2] * (1 + height)];
        const bx = cx + p[0] * R;
        const by = cy - p[1] * R;
        const tx = cx + tip[0] * R;
        const ty = cy - tip[1] * R;
        const radius = 3.6 + norm * 5.2;

        const errShare = c.count > 0 ? c.error_count / c.count : 0;
        const botShare = c.count > 0 ? c.bot_count / c.count : 0;
        let color = pal.beaconGold;
        let glow = pal.beaconGoldGlow;
        if (errShare >= 0.35) {
          color = pal.beaconErr;
          glow = pal.beaconErrGlow;
        } else if (botShare >= 0.65) {
          color = pal.beaconBot;
          glow = pal.beaconBotGlow;
        }

        visible.push({ country: c, bx, by, x: tx, y: ty, z: p[2], radius, color, glow });
      }

      // Painter's sort back-to-front
      visible.sort((a, b) => a.z - b.z);

      for (const b of visible) {
        const cc = b.country.country_code.toUpperCase();
        const isSel = this.selectedCountry && cc === this.selectedCountry;
        const isHov = (this.hoveredCountry && this.hoveredCountry.country.country_code.toUpperCase() === cc) ||
          (this.externalHoverCountry && cc === this.externalHoverCountry);
        const depthAlpha = Math.min(1, 0.35 + b.z * 0.85);

        ctx.save();
        ctx.globalAlpha = depthAlpha;

        // 3D radial elevation spike rising out of sphere
        const spikeGrad = ctx.createLinearGradient(b.bx, b.by, b.x, b.y);
        spikeGrad.addColorStop(0, 'transparent');
        spikeGrad.addColorStop(1, b.color);
        ctx.beginPath();
        ctx.moveTo(b.bx, b.by);
        ctx.lineTo(b.x, b.y);
        ctx.strokeStyle = spikeGrad;
        ctx.lineWidth = isSel || isHov ? 2.4 : 1.5;
        ctx.stroke();

        // Surface anchor ring
        ctx.beginPath();
        ctx.arc(b.bx, b.by, 2.2, 0, Math.PI * 2);
        ctx.fillStyle = b.glow;
        ctx.fill();

        // Luminous halo at beacon tip
        const haloR = (isSel || isHov ? b.radius * 2.7 : b.radius * 2.0);
        const bg = ctx.createRadialGradient(b.x, b.y, 0.5, b.x, b.y, haloR);
        bg.addColorStop(0, b.glow);
        bg.addColorStop(1, 'transparent');
        ctx.fillStyle = bg;
        ctx.beginPath();
        ctx.arc(b.x, b.y, haloR, 0, Math.PI * 2);
        ctx.fill();

        // Core starlight beacon dot
        ctx.beginPath();
        ctx.arc(b.x, b.y, isSel || isHov ? b.radius * 0.85 : b.radius * 0.62, 0, Math.PI * 2);
        ctx.fillStyle = b.color;
        ctx.fill();

        // Pulsing astrolabe selection reticle
        if (isSel || isHov) {
          const pulse = this.reducedMotion ? 1 : 1 + Math.sin(timeSec * 3.2) * 0.16;
          ctx.beginPath();
          ctx.arc(b.x, b.y, (b.radius + 5.5) * pulse, 0, Math.PI * 2);
          ctx.strokeStyle = b.color;
          ctx.lineWidth = 1.25;
          ctx.stroke();
        }

        // Crisp country code tag for selected or top-3 prominent nodes in expanded mode
        if (isSel || (!this.compact && visible.indexOf(b) >= visible.length - 4 && b.z > 0.35)) {
          const tag = `${b.country.country_code}`;
          ctx.font = '600 10.5px ui-monospace, SFMono-Regular, Menlo, monospace';
          const tw = ctx.measureText(tag).width + 10;
          const lx = b.x + b.radius + 5;
          const ly = b.y - 8;
          ctx.fillStyle = pal.labelBg;
          ctx.beginPath();
          ctx.roundRect(lx, ly, tw, 17, 5);
          ctx.fill();
          ctx.fillStyle = pal.labelText;
          ctx.fillText(tag, lx + 5, ly + 12);
        }

        ctx.restore();
        this.projectedBeacons.push(b);
      }
    }
  }

  window.ObservatoryGlobe = ObservatoryGlobe;
})();
