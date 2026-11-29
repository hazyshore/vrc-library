// 报错检查的列表选择和发送入口。模拟两个同源编译错误；不用真实服务商 Key。
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { createServer } from 'node:http';
import { launchBrowser, openPage } from './cdp.mjs';

const issues = ['A', 'B'].map(id => ({id, kind:'compile', message:`error CS0234 in ${id}`, file:`Assets/${id}.cs`, line:9}));
const requests = [];
const server = createServer(async (req, res) => {
  const url = new URL(req.url, 'http://localhost');
  if (url.pathname === '/ai-drafts.js') {
    res.setHeader('Content-Type','text/javascript');
    res.end(readFileSync('desktop/ai-drafts.js')); return;
  }
  if (url.pathname === '/ai') {
    res.setHeader('Content-Type','text/html; charset=utf-8');
    res.end(readFileSync('desktop/ai.html')); return;
  }
  let text = ''; for await (const chunk of req) text += chunk;
  if (req.method === 'POST') requests.push({path:url.pathname, body:JSON.parse(text)});
  const responses = {
    '/api/mod/projects':{projects:[{Path:'C:/Fixture',Name:'Fixture'}]},
    '/api/ai/job':{status:'idle',events:[],changes:[]},
    '/api/ai/config':{providers:{deepseek:{hasKey:true,model:'fixture'}}},
    '/api/ai/state':{done:true,source:'unity',issues},
    '/api/ai/analyze':{cause:'fixture diagnosis', confidence:'medium', edits:[], steps:[]},
    '/api/ai/issue-draft':{text:issues.map(e=>e.message).join('\n')},
  };
  res.setHeader('Content-Type','application/json');res.end(JSON.stringify(responses[url.pathname] || {}));
});
await new Promise(resolve => server.listen(0,'127.0.0.1',resolve));
let browser, page;
try {
  browser = await launchBrowser(9800+Math.floor(Math.random()*80));page = await openPage(browser.port);
  await page.goto(`http://127.0.0.1:${server.address().port}/ai`);
  const result = await page.eval(`
    await loadProjects();await loadProviders();$('tabCheck').click();await scan();
    const defaultBatch=st.cur==='batch'&&$('analyze').textContent.includes('全部');
    await $('analyze').onclick();const batchResult=$('detail').textContent.includes('fixture diagnosis');
    await $('fixInChat').onclick();const draft=$('prompt').value;
    $('tabCheck').click();$('list').querySelector('[data-id="A"]').click();await $('analyze').onclick();
    return {defaultBatch,batchResult,draft};`);
  assert.ok(result.defaultBatch && result.batchResult);
  assert.ok(issues.every(i=>result.draft.includes(i.message)));
  assert.deepEqual(requests.filter(r=>r.path==='/api/ai/analyze').map(r=>r.body.issues),[['A','B'],['A']]);
  assert.equal(requests.filter(r=>r.path==='/api/ai/chat').length,0);
  assert.deepEqual(page.errors,[]);
  console.log('PASS: whole scan uses one analysis request; chat draft and single issue actions work');
} finally {page?.close();if(browser)await browser.close();server.closeAllConnections();server.close();}
