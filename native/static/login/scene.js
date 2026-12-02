(() => {
  'use strict';

  const root = document.documentElement;
  const page = document.querySelector('.login-page');
  const art = document.querySelector('.art');
  const canvas = document.querySelector('canvas');
  const ctx = canvas.getContext('2d', { alpha: false });
  const sigil = document.querySelector('.sigil');
  const login = document.querySelector('.login');
  const tools = document.querySelector('.tools');
  const skip = document.querySelector('.skip');
  const whiteout = document.querySelector('.whiteout');
  const reduced = matchMedia('(prefers-reduced-motion: reduce)');
  const narrow = matchMedia('(max-width: 760px)');
  const image = new Image();

  // 图层坐标取自 1920 × 1080 原图，缩放和裁切统一用同一个变换。
  const center = { x: 1067, y: 472 };
  const opening = { hold: 110, land: 480, end: 1100 };
  const duration = 1430;
  let ready = false;
  let started = null;
  let afterTransition;
  let transitionLimit;
  let openingActive = root.classList.contains('opening');
  let openingAt = null;
  let openingLimit;
  let tappedAt = -Infinity;
  let raf = 0;
  let width = 0;
  let height = 0;
  let ratio = 1;
  let audio;
  const soundKey = 'vrclib.loginSound';

  function ease(from, to, value) {
    const p = Math.min(1, Math.max(0, (value - from) / (to - from)));
    return p * p * (3 - 2 * p);
  }

  function framing(zoom) {
    if (narrow.matches) {
      const scale = Math.max(width / 1010, height / 820) * zoom;
      return { scale, x: width * .33 - center.x * scale, y: height * .42 - center.y * scale };
    }
    const scale = Math.max(width / 1920, height / 1080);
    const left = (width - 1920 * scale) / 2;
    const top = (height - 1080 * scale) / 2;
    return {
      scale: scale * zoom,
      x: left - center.x * scale * (zoom - 1),
      y: top - center.y * scale * (zoom - 1),
    };
  }

  function glow(x, y, radius, stops, bounds) {
    const gradient = ctx.createRadialGradient(x, y, 0, x, y, radius);
    for (const [offset, color] of stops) gradient.addColorStop(offset, color);
    ctx.fillStyle = gradient;
    ctx.fillRect(...bounds);
  }

  function drawSigil(now, intensity, tap, shimmer, impact, presence) {
    const { x, y } = center;
    const turn = reduced.matches ? .35 : now / 3500;
    ctx.save();
    ctx.translate(x, y);
    ctx.globalCompositeOperation = 'screen';
    ctx.globalAlpha = presence * Math.min(1, .45 + intensity * .46 + tap * .35 + impact * .35 + shimmer * .20);
    const strength = .34 + intensity * .42 + tap * .40 + shimmer * .20 + impact * .22;
    glow(0, 2, 101 + intensity * 38 + impact * 23, [
      [0, 'rgba(255, 176, 162, .38)'],
      [.20, 'rgba(255, 99, 101, ' + strength + ')'],
      [.49, 'rgba(212, 37, 59, .19)'],
      [1, 'rgba(165, 22, 50, 0)'],
    ], [-150, -150, 300, 300]);
    ctx.rotate(turn);
    ctx.strokeStyle = '#ffb3a3';
    ctx.lineWidth = 1.25;
    ctx.shadowColor = '#ff5b60';
    ctx.shadowBlur = 7;
    for (let i = 0; i < 3; i++) {
      const angle = i * Math.PI * 2 / 3;
      ctx.beginPath();
      ctx.arc(0, 0, 45 + intensity * 5, angle, angle + .37);
      ctx.stroke();
    }
    ctx.restore();
  }

  function drawFallingOrb(elapsed, top) {
    const descent = Math.min(1, (elapsed - opening.hold) / (opening.land - opening.hold));
    const drop = descent * (.28 + .72 * descent);
    const fading = 1 - ease(opening.land + 12, opening.land + 150, elapsed);
    ctx.save();
    ctx.translate(center.x - 18 * (1 - drop), top + (center.y - top) * drop);
    ctx.globalCompositeOperation = 'screen';
    ctx.globalAlpha = ease(opening.hold, opening.hold + 55, elapsed) * fading;
    glow(0, 0, 31, [
      [0, 'rgba(255, 119, 115, .63)'], [.29, 'rgba(247, 68, 87, .34)'], [1, 'rgba(168, 28, 55, 0)'],
    ], [-31, -31, 62, 62]);
    if (descent < 1) {
      const length = 9 + descent * 26;
      const trail = ctx.createLinearGradient(0, -5, 0, -length);
      trail.addColorStop(0, 'rgba(255, 111, 128, .49)');
      trail.addColorStop(1, 'rgba(255, 65, 96, 0)');
      ctx.strokeStyle = trail;
      ctx.lineWidth = 1.4;
      ctx.beginPath();
      ctx.moveTo(0, -5);
      ctx.lineTo(-3 * descent, -length);
      ctx.stroke();
    }
    glow(-.8, -1.2, 9, [
      [0, '#fff6e9'], [.35, '#ffddd0'], [.66, '#ff8a79'], [1, 'rgba(233, 54, 86, 0)'],
    ], [-10, -11, 19, 19]);
    ctx.restore();
  }

  function renderOpening(now, elapsed) {
    const { scale, x, y } = framing(1);
    const { hold, land } = opening;
    if (elapsed < land) {
      ctx.setTransform(ratio, 0, 0, ratio, 0, 0);
      ctx.fillStyle = '#000';
      ctx.fillRect(0, 0, width, height);
      ctx.translate(x, y);
      ctx.scale(scale, scale);
    } else {
      const impact = ease(land, land + 60, elapsed) * (1 - ease(land + 86, land + 380, elapsed));
      const presence = Math.min(1, ease(land, land + 455, elapsed) + impact * .56);
      render(now, 0, presence, impact);
    }
    if (elapsed >= hold && elapsed < land + 150) {
      drawFallingOrb(elapsed, -y / scale - 22);
    }
    const formOpacity = ease(land + 145, opening.end, elapsed);
    root.style.setProperty('--opening-form', formOpacity);
  }

  function render(now, progress, presence = 1, impact = 0) {
    const reveal = ease(.06, .73, progress);
    const tapAge = (now - tappedAt) / 1000;
    const tap = ease(0, .19, tapAge) * (1 - ease(.24, .85, tapAge));
    const { scale, x, y } = framing(1 + reveal * .062);
    ctx.setTransform(ratio, 0, 0, ratio, 0, 0);
    ctx.fillStyle = presence < 1 ? '#000' : '#08070b';
    ctx.fillRect(0, 0, width, height);
    ctx.translate(x, y);
    ctx.scale(scale, scale);
    ctx.globalAlpha = presence;
    ctx.drawImage(image, 0, 0);
    ctx.globalAlpha = 1;

    const shimmer = reduced.matches ? 0 : (1 - reveal) * (.62 * Math.sin(now / 315) + .38 * Math.sin(now / 706 + .9));
    const darkness = (1 - (.09 + reveal * .91) * presence) - impact * .045;
    const radius = 80 + presence * 109 + reveal * 900 + tap * 55 + impact * 57 + shimmer * 17;
    const localShade = .25 - reveal * .40 - tap * .11 - shimmer * .16 - impact * .17;
    glow(center.x, center.y, radius, [
      [0, 'rgba(6, 5, 9, ' + Math.max(0, localShade) + ')'],
      [.36, 'rgba(6, 5, 9, ' + darkness * (.32 - shimmer * .085) + ')'],
      [.71, 'rgba(6, 5, 9, ' + darkness * .69 + ')'],
      [1, 'rgba(6, 5, 9, ' + darkness + ')'],
    ], [0, 0, 1920, 1080]);

    drawSigil(now, reveal, tap, shimmer, impact, presence);

    if (progress >= .96) {
      whiteout.style.background = '#fff';
      whiteout.style.opacity = 1;
    } else if (progress > .52) {
      const rect = art.getBoundingClientRect();
      const sourceX = rect.left + x + center.x * scale;
      const sourceY = rect.top + y + center.y * scale;
      const cover = Math.hypot(Math.max(sourceX, innerWidth - sourceX), Math.max(sourceY, innerHeight - sourceY));
      const radius = 28 + cover * 1.72 * ease(.52, .94, progress);
      const core = 39 + 23 * ease(.72, .94, progress);
      whiteout.style.background = 'radial-gradient(circle ' + radius + 'px at ' + sourceX + 'px ' + sourceY +
        'px, #fff ' + core + '%, #fffaf6 65%, #ffc4ae 81%, #ff7b8100 100%)';
      whiteout.style.opacity = ease(.52, .70, progress);
    }
  }

  function resize() {
    width = Math.max(1, art.clientWidth);
    height = Math.max(1, art.clientHeight);
    ratio = Math.min(devicePixelRatio || 1, 1.3, Math.sqrt(1250000 / (width * height)));
    canvas.width = Math.round(width * ratio);
    canvas.height = Math.round(height * ratio);
    const { scale, x, y } = framing(1);
    sigil.style.left = x + center.x * scale + 'px';
    sigil.style.top = y + center.y * scale + 'px';
    if (ready && started === null) {
      const now = performance.now();
      if (openingActive) renderOpening(now, openingAt === null ? 0 : now - openingAt);
      else render(now, 0);
    }
  }

  function endOpening() {
    clearTimeout(openingLimit);
    openingActive = false;
    openingAt = null;
    root.classList.remove('opening');
    root.style.removeProperty('--opening-form');
    login.inert = false;
    tools.inert = false;
    sigil.hidden = !ready;
  }

  function finish() {
    if (!afterTransition) return;
    const done = afterTransition;
    afterTransition = null;
    clearTimeout(transitionLimit);
    cancelAnimationFrame(raf);
    raf = 0;
    skip.hidden = true;
    done();
  }

  function frame(now) {
    raf = 0;
    if (openingActive) {
      openingAt ??= now;
      const elapsed = now - openingAt;
      if (elapsed < opening.end) {
        renderOpening(now, elapsed);
        requestFrame();
        return;
      }
      endOpening();
    }
    const progress = started === null ? 0 : Math.min(1, (now - started) / duration);
    render(now, progress);
    if (progress >= 1) finish();
    else requestFrame();
  }

  function requestFrame() {
    if (!raf && ready && (started === null || afterTransition) && !reduced.matches && !document.hidden) {
      raf = requestAnimationFrame(frame);
    }
  }

  function launch(done) {
    if (!ready || reduced.matches || document.hidden) {
      done();
      return;
    }
    if (started !== null) return;
    if (openingActive) endOpening();
    started = performance.now();
    afterTransition = done;
    login.inert = true;
    tools.inert = true;
    sigil.hidden = true;
    page.classList.add('playing');
    skip.hidden = false;
    skip.focus({ preventScroll: true, focusVisible: false });
    playSound();
    transitionLimit = setTimeout(finish, duration + 200);
    requestFrame();
  }

  function soundOn() {
    try { return localStorage.getItem(soundKey) === '1'; } catch { return false; }
  }

  function setSound(on) {
    try { localStorage.setItem(soundKey, on ? '1' : '0'); } catch { return; }
    if (on) prepareSound();
  }

  function prepareSound() {
    if (!soundOn() || reduced.matches) return;
    try {
      const Audio = window.AudioContext || window.webkitAudioContext;
      audio ??= new Audio();
      if (audio.state === 'suspended') audio.resume().catch(() => {});
    } catch { /* 浏览器未提供可用的音频设备 */ }
  }

  function playSound() {
    if (!soundOn() || audio?.state !== 'running') return;
    const now = audio.currentTime;
    for (const [from, to, volume] of [[86, 241, .085], [172, 482, .027], [258, 723, .014]]) {
      const tone = audio.createOscillator();
      const gain = audio.createGain();
      tone.frequency.setValueAtTime(from, now);
      tone.frequency.exponentialRampToValueAtTime(to, now + 1.15);
      gain.gain.setValueAtTime(.001, now);
      gain.gain.exponentialRampToValueAtTime(volume, now + .82);
      gain.gain.exponentialRampToValueAtTime(.001, now + 1.32);
      tone.connect(gain).connect(audio.destination);
      tone.start(now);
      tone.stop(now + 1.34);
    }
  }

  sigil.addEventListener('click', () => {
    if (reduced.matches) return;
    tappedAt = performance.now();
    requestFrame();
  });
  skip.addEventListener('click', finish);
  document.addEventListener('pointerdown', (event) => {
    if (afterTransition && performance.now() - started > 250 && event.target !== skip) finish();
  });
  document.addEventListener('keydown', (event) => {
    if (event.key !== 'Escape') return;
    if (started !== null) finish();
    else if (openingActive) {
      endOpening();
      if (ready) render(performance.now(), 0);
    }
  });
  document.addEventListener('visibilitychange', () => {
    if (document.hidden && afterTransition) finish();
    else requestFrame();
  });
  addEventListener('resize', resize);
  reduced.addEventListener('change', () => {
    if (reduced.matches) {
      cancelAnimationFrame(raf);
      raf = 0;
      if (openingActive) endOpening();
      if (started !== null) finish();
      else if (ready) render(performance.now(), 0);
    } else {
      requestFrame();
    }
  });
  login.inert = openingActive;
  tools.inert = openingActive;
  clearTimeout(window.loginOpeningFallback);
  if (openingActive) openingLimit = setTimeout(endOpening, 1250);
  image.addEventListener('load', () => {
    if (!ctx) {
      endOpening();
      return;
    }
    clearTimeout(openingLimit);
    ready = true;
    if (!openingActive || reduced.matches) endOpening();
    resize();
    requestFrame();
  });
  image.addEventListener('error', endOpening);
  image.src = canvas.dataset.image;
  window.loginScene = { launch, soundOn, setSound, prepareSound };
})();
