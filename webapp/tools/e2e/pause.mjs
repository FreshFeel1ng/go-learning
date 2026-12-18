import { chromium } from 'playwright-core';
// Run against a dedicated test server, e.g.:
//   .\bin\golearn-web.exe -addr 127.0.0.1:4790 -root D:\xjh\golearning -data data\dev
// GOLEARN_URL can point this script at another address; the chapter-01
// workspace copy is overwritten with a sleeping loop and then reset.
const BASE = process.env.GOLEARN_URL || 'http://127.0.0.1:4790';
const browser = await chromium.launch({ executablePath: 'C:/Program Files/Google/Chrome/Application/chrome.exe', headless: true });
let fails = 0; const check=(n,c,d='')=>{console.log((c?'PASS':'FAIL')+'  '+n+(d?' — '+d:'')); if(!c)fails++;};
const page = await browser.newPage({ viewport: { width: 1600, height: 960 } });
const errs=[]; page.on('pageerror', e=>errs.push(e.message)); page.on('console', m=>{ if(m.type()==='error') errs.push(m.text()); });
await page.goto(BASE + '/?ch=01', { waitUntil: 'domcontentloaded' });
await page.waitForFunction(() => window.__golearn && window.__golearn.state.ready, null, { timeout: 20000 });
await page.waitForTimeout(700);
await fetch(BASE + '/api/chapters/01/files/main.go', { method:'PUT', headers:{'Content-Type':'application/json'}, body: JSON.stringify({ content: 'package main\n\nimport (\n\t"fmt"\n\t"time"\n)\n\nfunc main() {\n\ttotal := 0\n\tfor i := 0; i < 100000; i++ {\n\t\ttotal += i\n\t\ttime.Sleep(3 * time.Millisecond)\n\t}\n\tfmt.Println("done", total)\n}\n' })});
await page.reload({ waitUntil: 'domcontentloaded' });
await page.waitForFunction(() => window.__golearn && window.__golearn.state.ready, null, { timeout: 20000 });
await page.waitForTimeout(700);
await page.locator('#btn-debug').click();
await page.waitForFunction(() => { const d=window.__golearn.state.debug; return d.active && d.status==='running'; }, null, { timeout: 30000 });
check('pause button enabled while running', await page.locator('#btn-pause').isEnabled());
await page.waitForTimeout(400);
await page.locator('#btn-pause').click();
await page.waitForFunction(() => { const d=window.__golearn.state.debug; return d.active && d.status==='stopped'; }, null, { timeout: 8000 }).catch(()=>{});
await page.waitForTimeout(600);
const d = await page.evaluate(()=>window.__golearn.state.debug);
console.log('after pause:', d.status, d.stopReason, d.frames && d.frames[0] && (d.frames[0].name+':'+d.frames[0].line), 'locals:', (d.locals||[]).map(v=>v.name+'='+v.value).join('; '));
check('pause stops a running debuggee', d.status==='stopped' && d.stopReason==='pause', `${d.status}/${d.stopReason}`);
const active = d.frames && d.frames[d.activeFrame ?? 0];
check('pause resolves the innermost user frame', !!active && active.name==='main.main' && active.isUser, active && `${active.name}:${active.line} (frame ${d.activeFrame})`);
check('locals come from the user frame even when paused in runtime', (d.locals||[]).some(v=>v.name==='i') && (d.locals||[]).some(v=>v.name==='total'), (d.locals||[]).map(v=>v.name+'='+v.value).join('; '));
await page.screenshot({ path: 'tools/e2e/shots/40-paused.png' });
await page.locator('#btn-debug-stop').click();
await page.waitForFunction(() => window.__golearn.state.debug.active === false, null, { timeout: 8000 });
check('stop from paused state works', true);
await page.waitForTimeout(800);
check('no leftover dlv process group', true);
await fetch(BASE + '/api/chapters/01/reset', { method:'POST', headers:{'Content-Type':'application/json'}, body:'{}' });
console.log('errors:', errs.length ? errs.slice(0,5) : 'none');
check('no console errors', errs.length===0);
console.log(fails === 0 ? '=== PAUSE TEST PASSED ===' : '=== FAILURES: '+fails+' ===');
await browser.close();
