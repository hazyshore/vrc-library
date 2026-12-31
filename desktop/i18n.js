// Windows 和 macOS 在载入本地页面前传入当前语言的词典。只翻译界面源码，用户输入原样插入。
function desktopLocale(language, choice, messages) {
  function text(source, ...values) {
    if (Array.isArray(source)) {
      const key = source.reduce((s, part, i) => s + '{' + (i - 1) + '}' + part);
      return text(key).replace(/\{(\d+)\}/g, (match, i) => i < values.length ? String(values[i]) : match);
    }
    if (typeof source !== 'string') return source;
    const key = source.trim();
    return Object.hasOwn(messages, key) ? source.replace(key, () => messages[key]) : source;
  }
  function literal(html) {
    if (language === 'zh-CN') return html;
    return html.replace(/[^<>"\n]+/g, part => {
      const localized = text(part);
      return part === localized ? part : localized.replaceAll('&', '&amp;').replaceAll('"', '&quot;')
        .replaceAll("'", '&#39;').replaceAll('<', '&lt;').replaceAll('>', '&gt;');
    });
  }
  function markup(source, ...values) {
    if (typeof source === 'string') return literal(source);
    return source.map(literal).reduce((s, part, i) => s + String(values[i - 1]) + part);
  }
  function render() {
    document.documentElement.lang = language;
    if (language === 'zh-CN') return;
    const walker = document.createTreeWalker(document, NodeFilter.SHOW_TEXT);
    for (let node; (node = walker.nextNode());) {
      if (!node.parentElement || node.parentElement.closest('style,script,option[lang],textarea')) continue;
      const result = text(node.data);
      if (result !== node.data) node.data = result;
    }
    for (const attr of ['title', 'aria-label', 'aria-description', 'placeholder', 'data-tip', 'alt']) {
      for (const el of document.querySelectorAll('[' + attr + ']')) {
        el.setAttribute(attr, text(el.getAttribute(attr)));
      }
    }
  }
  return { text, markup, render, language, choice };
}
