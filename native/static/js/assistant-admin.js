'use strict';
// 设置 → AI 助手（native/assistant.go）：素材库共用的 DeepSeek Key、模型和每天次数。Key 只写不读。

function showAssistantAdmin(d) {
  $('assistantState').textContent = d.hasKey ? uiText('已经填了 Key，大家可以聊天。') : uiText('还没有填 Key，看板娘聊天没有开启。');
  $('assistantClear').hidden = !d.hasKey;
  $('assistantKey').value = '';
  $('assistantModel').value = d.model;
  $('assistantDaily').value = d.daily;
  $('assistantGuests').checked = d.guests;
}

const assistantPost = (extra) => api('api/assistant-admin', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({
  model: $('assistantModel').value, daily: Number($('assistantDaily').value), guests: $('assistantGuests').checked, ...extra }) });

async function loadAssistantAdmin() {
  try { showAssistantAdmin(await api('api/assistant-admin')); } catch (error) { $('assistantState').textContent = error.message; }
}

function bindAssistantAdmin() {
  $('assistantForm').addEventListener('submit', async (event) => {
    event.preventDefault();
    try {
      showAssistantAdmin(await assistantPost({ key: $('assistantKey').value }));
      toast(uiText('AI 助手设置已保存'));
      companionHooks?.refreshTalk();
    } catch (error) { toast(error.message); }
  });
  $('assistantClear').addEventListener('click', async () => {
    if (!confirm(uiText('清除素材库的 AI Key？大家就不能用素材库的 Key 聊天了。'))) return;
    try {
      showAssistantAdmin(await assistantPost({ clear: true }));
      toast(uiText('已清除'));
      companionHooks?.refreshTalk();
    } catch (error) { toast(error.message); }
  });
}
