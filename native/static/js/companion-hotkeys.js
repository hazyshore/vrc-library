'use strict';

const VTS_MODIFIER_KEYS = {
  alt: 'Alt', ctrl: 'Control', control: 'Control', shift: 'Shift', meta: 'Meta', command: 'Meta',
  leftalt: 'AltLeft', rightalt: 'AltRight', leftctrl: 'ControlLeft', rightctrl: 'ControlRight',
  leftcontrol: 'ControlLeft', rightcontrol: 'ControlRight',
  leftshift: 'ShiftLeft', rightshift: 'ShiftRight', leftwin: 'MetaLeft', rightwin: 'MetaRight',
};
const VTS_NAV_KEYS = {
  tab: 'Tab', delete: 'Delete', backspace: 'Backspace', space: 'Space', enter: 'Enter',
  home: 'Home', end: 'End', insert: 'Insert', pageup: 'PageUp', pagedown: 'PageDown',
  left: 'ArrowLeft', right: 'ArrowRight', up: 'ArrowUp', down: 'ArrowDown',
};

function companionVtsKey(key) {
  const name = key.toLowerCase();
  if (Object.hasOwn(VTS_MODIFIER_KEYS, name)) return VTS_MODIFIER_KEYS[name];
  if (/^[a-z]$/.test(name)) return 'Key' + name.toUpperCase();
  if (/^n?[0-9]$/.test(name)) return 'Digit' + name.at(-1);
  if (/^numpad[0-9]$/.test(name)) return 'Numpad' + name.at(-1);
  if (/^f(?:[1-9]|1[0-9]|2[0-4])$/.test(name)) return name.toUpperCase();
  return Object.hasOwn(VTS_NAV_KEYS, name) ? VTS_NAV_KEYS[name] : '';
}

function companionVtsKeyLabel(key) {
  const code = companionVtsKey(key);
  if (code.startsWith('Digit')) return code.slice(5);
  if (code.startsWith('Numpad')) return uiText('小键盘 ') + code.slice(6);
  return key;
}

function bindCompanionHotkeys(box, { getRuntime, ready, reduced, clearManual, redraw }) {
  const list = box.querySelector('.companion-hotkey-list');
  const hint = box.querySelector('.companion-hotkey-hint');
  let bindings = [];
  const pressed = new Set();
  const active = new Map();
  const matchesKey = (code, actual) => actual === code ||
    (/^(Alt|Control|Shift|Meta)$/.test(code) && (actual === code + 'Left' || actual === code + 'Right'));
  const comboIsPressed = (codes, exact = false) => (!exact || pressed.size === codes.length) &&
    codes.every(code => [...pressed].some(actual => matchesKey(code, actual)));

  function refresh(draw = true) {
    getRuntime()?.setHotkeyExpressions([...active.keys()]);
    for (const { binding, button } of bindings) {
      if (binding.action === 'ToggleExpression') button.setAttribute('aria-pressed', String(active.has(binding.file)));
    }
    if (draw) redraw();
  }

  function remove(file) {
    const expression = active.get(file);
    if (!expression) return false;
    clearTimeout(expression.timer);
    active.delete(file);
    return true;
  }

  function clear() {
    for (const file of active.keys()) remove(file);
    refresh(false);
  }

  function release() {
    pressed.clear();
    let changed = false;
    for (const [file, state] of active) if (state.held) changed = remove(file) || changed;
    if (changed) refresh();
  }

  function perform(binding, codes) {
    if (!ready()) return;
    const runtime = getRuntime();
    switch (binding.action) {
      case 'ToggleExpression': {
        if (!remove(binding.file)) {
          const state = { held: binding.hold && Boolean(codes), codes, timer: 0 };
          if (binding.seconds) {
            state.timer = setTimeout(() => { if (remove(binding.file)) refresh(); }, Math.min(binding.seconds * 1000, 2147483647));
          }
          active.set(binding.file, state);
        }
        refresh();
        break;
      }
      case 'RemoveAllExpressions':
        clear();
        clearManual();
        runtime.clearExpressions();
        redraw();
        break;
      case 'TriggerAnimation':
      case 'ChangeIdleAnimation':
        if (reduced.matches) { toast(uiText('系统已开启减少动态效果')); return; }
        if (binding.action === 'TriggerAnimation') runtime.triggerMotion(binding.file, binding.freeze);
        else runtime.changeIdle(binding.file);
        redraw();
        break;
    }
  }

  function configure(model) {
    pressed.clear();
    clear();
    list.replaceChildren();
    bindings = [];
    box.open = false;
    box.hidden = !model || model.hotkeys?.length === 0;
    if (!model) return;
    hint.textContent = model.hotkeys === undefined ? uiText('重新导入原始模型 ZIP，即可读取 VTS 热键。')
      : uiText('在素材库窗口内按组合键，或直接点按钮。');
    for (const binding of model.hotkeys || []) {
      const codes = [...new Set(binding.keys.map(companionVtsKey))];
      const button = document.createElement('button');
      button.type = 'button';
      button.className = 'companion-hotkey';
      button.title = binding.name;
      const name = document.createElement('span');
      name.textContent = binding.name;
      button.append(name);
      if (binding.keys.length) {
        const key = document.createElement('kbd');
        key.textContent = binding.keys.map(companionVtsKeyLabel).join(' + ');
        button.append(key);
      }
      button.addEventListener('click', () => perform(binding, null));
      list.append(button);
      bindings.push({ binding, button, codes: codes.includes('') ? [] : codes });
    }
    refresh(false);
  }

  function editable(target) {
    return target instanceof Element && (target.isContentEditable ||
      target.matches('textarea, select, input:not([type="button"], [type="checkbox"], [type="radio"], [type="range"])'));
  }

  window.addEventListener('keydown', event => {
    if (!ready() || !bindings.length || event.defaultPrevented || event.isComposing || editable(event.target)) return;
    const code = event.code || companionVtsKey(event.key);
    if (!code || event.repeat || pressed.has(code)) return;
    pressed.add(code);
    const match = bindings.find(item => item.codes.length && !(item.codes.length === 1 && item.codes[0] === 'Tab') &&
      comboIsPressed(item.codes, true));
    if (!match) return;
    event.preventDefault();
    event.stopImmediatePropagation();
    perform(match.binding, match.codes);
  }, true);
  window.addEventListener('keyup', event => {
    pressed.delete(event.code || companionVtsKey(event.key));
    let changed = false;
    for (const [file, state] of active) {
      if (state.held && !comboIsPressed(state.codes)) changed = remove(file) || changed;
    }
    if (changed) refresh();
  }, true);
  window.addEventListener('blur', release);
  document.addEventListener('visibilitychange', () => { if (document.hidden) release(); });
  document.addEventListener('focusin', event => { if (editable(event.target)) release(); });

  return { configure, refresh, clear, release };
}
