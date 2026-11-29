// The desktop owns this shortcut so it can also open boards on older library servers.
(requested => {
  const button = document.getElementById('boardBtn');
  if (requested && !button) {
    location.href = 'http://wails.localhost/?open=board';
    return;
  }

  const key = 'vrc-tray-board';
  const marker = '#vrc-desktop&open=board';
  const fromHome = location.hash === marker;
  try {
    if (requested || fromHome) sessionStorage.setItem(key, String(Date.now() + 10 * 60 * 1000));
    if (fromHome) {
      const needsDesktopMarker = sessionStorage.getItem('vrc-desktop') !== '1';
      history.replaceState(null, '', location.pathname + location.search + (needsDesktopMarker ? '#vrc-desktop' : ''));
      // Give older pages their usual marker before their desktop code runs.
      if (needsDesktopMarker) {
        location.reload();
        return;
      }
    }
    // The login page and the library use the same origin, so the shortcut survives login.
    if (!button || Number(sessionStorage.getItem(key)) <= Date.now()) return;
    const finish = () => {
      const dialog = document.getElementById('boardDialog');
      if (!dialog || typeof state === 'undefined' || !state.started) return false;
      if (Number(sessionStorage.getItem(key)) > Date.now()) {
        sessionStorage.removeItem(key);
        if (dialog.hidden) button.click();
      }
      return true;
    };
    if (finish()) return;
    const timer = setInterval(() => { if (finish()) clearInterval(timer); }, 100);
    setTimeout(() => clearInterval(timer), 15000);
  } catch {
    if (requested && button) button.click();
  }
})
