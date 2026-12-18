// Robustness checks for the debugger: rapid back-to-back sessions, restarts
// from error/exited states, and cross-file breakpoints. Run against a live server.
import { chromium } from 'playwright-core';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
const here = dirname(fileURLToPath(import.meta.url));
const BASE = process.env.GOLEARN_URL || 'http://127.0.0.1:4790';
const browser = await chromium.launch({ executablePath: 'C:/Program Files/Google/Chrome/Application/chrome.exe', headless: true });
let fails = 0;
const check = (n, c, d = '') => { console.log(`${c ? 'PASS' : 'FAIL'}  ${n}${d ? ' — ' + d : ''}`); if (!c) fails++; };
const page = await browser.newPage({ viewport: { width: 1600, height: 960 } });
const errs = []; page.on('pageerror', (e) => errs.push(e.message)); page.on('console', (m) => { if (m.type() === 'error') errs.push(m.text()); });
const ready = (ch) => page.waitForFunction((c) => window.__golearn && window.__golearn.state.ready && window.__golearn.chapter() === c, ch, { timeout: 20000 });
const waitStatus = (pred, timeout = 40000) => page.waitForFunction(pred, null, { timeout });
const snap = () => page.evaluate(() => JSON.parse(JSON.stringify(window.__golearn.state.debug)));
try {
  await fetch(BASE + '/api/chapters/09/reset', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' });
  await page.goto(BASE + '/?ch=09', { waitUntil: 'domcontentloaded' });
  await ready('09');
  await page.waitForTimeout(700);
  // Breakpoint on `mx, err := Max(...)` at line 268 inside main.
  await page.evaluate(() => localStorage.setItem('golearn.bp.09', JSON.stringify({ 'main.go': [268, 48] })));
  await page.reload({ waitUntil: 'domcontentloaded' });
  await ready('09');
  await page.waitForTimeout(800);
  check('two breakpoints restored', (await page.evaluate(() => [...window.__golearn.state.breakpoints.values()].flat())).length === 2);

  // 1. Repeated back-to-back starts (including rapid restarts while building).
  for (let round = 1; round <= 4; round++) {
    // start, and immediately trigger another start via API to simulate an impatient user
    await page.locator('#btn-debug').click();
    if (round === 2) {
      // while building, click again via API (button is disabled in UI)
      await page.waitForTimeout(60);
      await fetch(BASE + '/api/chapters/09/debug/start', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ file: 'main.go', lines: [268, 48], breakpoints: { 'main.go': [268, 48] }, args: '' }) });
    }
    await waitStatus(() => { const d = window.__golearn.state.debug; return d.active && (d.status === 'stopped' || d.status === 'error' || d.status === 'exited'); }, 45000);
    const d = await snap();
    const ok = d.status === 'stopped' && d.stopReason === 'breakpoint' && d.frames && d.frames[0].isUser;
    check(`round ${round}: stops at a user breakpoint`, ok, `status=${d.status} reason=${d.stopReason} at ${d.frames && d.frames[0] && (d.frames[0].name + ':' + d.frames[0].line)} err=${d.error || ''}`);
    await page.waitForTimeout(500);
    check(`round ${round}: paused line highlighted in editor`, (await page.locator('.cm-line.bp-hit').count()) === 1);
    // stop via API for rounds 1,3; via UI button for others
    if (round % 2 === 1) await fetch(BASE + '/api/chapters/09/debug/stop', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' });
    else await page.locator('#btn-debug-stop').click();
    await waitStatus(() => window.__golearn.state.debug.active === false, 8000).catch(() => {});
    await page.waitForTimeout(350);
    check(`round ${round}: session cleaned up`, (await page.evaluate(() => window.__golearn.state.debug.active)) === false);
  }

  // 2. Cross-file breakpoints in chapter 19 (main.go + internal/runner/runner.go).
  await fetch(BASE + '/api/chapters/19/reset', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' });
  await page.locator('.nav-chapter[data-chapter="19"]').click();
  await ready('19');
  await page.waitForTimeout(800);
  // Find the line `n := r.run(sub)` or a line inside worker loop in runner.go.
  const runnerLine = await page.evaluate(() => {
    const fs = window.__golearn.state.fileStates.get('internal/runner/runner.go');
    const lines = fs.saved.split('\n');
    const i = lines.findIndex((l) => l.trim().startsWith('func (r *Runner) run(sub submission) Result {'));
    for (let k = i + 1; k < i + 20; k++) { const t = lines[k].trim(); if (t && !t.startsWith('//') && !t.startsWith('{') && !t.startsWith('}')) return k + 1; }
    return 0;
  });
  console.log('  runner.go target line:', runnerLine, '|', await page.evaluate((l) => { const fs = window.__golearn.state.fileStates.get('internal/runner/runner.go'); return fs.saved.split('\n')[l - 1].trim(); }, runnerLine));
  // Breakpoint in main.go inside first submitted task closure (Execute func). Pick line in main.go where `attemptsA++` is.
  const mainLine = await page.evaluate(() => {
    const fs = window.__golearn.state.fileStates.get('main.go');
    const lines = fs.saved.split('\n');
    return lines.findIndex((l) => l.trim() === 'attemptsA++') + 1;
  });
  console.log('  main.go target line:', mainLine, '|', await page.evaluate((l) => window.__golearn.state.fileStates.get('main.go').saved.split('\n')[l - 1].trim(), mainLine));
  await page.evaluate(({ mainLine, runnerLine }) => localStorage.setItem('golearn.bp.19', JSON.stringify({ 'main.go': [mainLine], 'internal/runner/runner.go': [runnerLine] })), { mainLine, runnerLine });
  await page.reload({ waitUntil: 'domcontentloaded' });
  await ready('19');
  await page.waitForTimeout(900);
  check('cross-file breakpoints restored (2 files)', (await page.evaluate(() => window.__golearn.state.breakpoints.size)) === 2);
  await page.locator('#btn-debug').click();
  await waitStatus(() => { const d = window.__golearn.state.debug; return d.active && (d.status === 'stopped' || d.status === 'error' || d.status === 'exited'); }, 60000);
  let d = await snap();
  console.log('  first stop:', d.status, d.stopReason, d.frames && d.frames[0] && `${d.frames[0].name} @ ${d.frames[0].file}:${d.frames[0].line}`, '| error:', d.error || '');
  check('ch19 stops at a breakpoint', d.status === 'stopped' && d.stopReason === 'breakpoint');
  const firstFile = d.frames[0].file;
  check('editor auto-opened the stopped file', (await page.evaluate(() => window.__golearn.editor.getFileName())) === firstFile, `editor shows ${await page.evaluate(() => window.__golearn.editor.getFileName())}`);
  await page.screenshot({ path: join(here, 'shots', '50-ch19-debug.png') });
  // Continue repeatedly, expecting stops in both files (main.go closure and
  // internal/runner/runner.go). The ch19 demo submits several tasks, so the
  // runner.go breakpoint fires repeatedly; keep going until the program exits.
  const seen = new Set([firstFile]);
  let steps = 0;
  for (; steps < 40; steps++) {
    d = await snap();
    if (d.status !== 'stopped') break;
    await page.locator('#btn-continue').click();
    const prevKey = `${d.frames[d.activeFrame ?? 0].file}:${d.frames[d.activeFrame ?? 0].line}:${d.runMs}`;
    await page.waitForFunction((pk) => { const s = window.__golearn.state.debug; if (s.status === 'exited' || s.status === 'error') return true; return s.status === 'stopped' && s.frames && `${s.frames[s.activeFrame ?? 0].file}:${s.frames[s.activeFrame ?? 0].line}:${s.runMs}` !== pk; }, prevKey, { timeout: 20000 }).catch(() => {});
    await page.waitForTimeout(200);
    d = await snap();
    if (d.status === 'stopped') { seen.add(d.frames[d.activeFrame ?? 0].file); if (steps < 10) console.log('   stopped:', d.frames[d.activeFrame ?? 0].name, `${d.frames[d.activeFrame ?? 0].file}:${d.frames[d.activeFrame ?? 0].line}`); }
  }
  console.log('  continue steps:', steps);
  await waitStatus(() => { const s = window.__golearn.state.debug; return s.status === 'exited' || s.status === 'error'; }, 20000).catch(() => {});
  d = await snap();
  const termTail = (await page.locator('#terminal').innerText()).split('\n').slice(-8).join(' ⏎ ');
  console.log('  final status:', d.status, 'exit', d.exitCode, 'files seen:', [...seen].join(', '));
  console.log('  terminal tail:', termTail.slice(-420));
  check('debugger hits breakpoints in >1 file', seen.size >= 2, [...seen].join(', '));
  // Chapter 19's demo has real 15ms timeouts and concurrency assertions; while
  // the debuggee is paused at breakpoints, wall-clock timers keep running, so
  // an assertion may legitimately fail (exit 1) or panic. What matters is
  // that the session ends cleanly and reports it.
  check('ch19 debug run reaches a clean exited state', d.status === 'exited', `${d.status}/exit=${d.exitCode}`);
  if (d.exitCode !== 0) console.log('  note: non-zero exit under debugging (timing-sensitive demo):', termTail.slice(-210));
  await page.locator('#btn-debug-stop').click().catch(() => {});
  await page.waitForTimeout(600);
  await page.screenshot({ path: join(here, 'shots', '51-ch19-debug-exited.png') });
  // prevent any dialog; reset.
  await fetch(BASE + '/api/chapters/19/reset', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' });
  console.log('console errors:', errs.length ? errs.slice(0, 8) : 'none');
  check('no console errors', errs.length === 0);
} catch (e) {
  fails++;
  console.log('FATAL', e.message || e);
  try { await page.screenshot({ path: join(here, 'shots', 'zz-robust-fail.png') }); } catch {}
} finally {
  console.log(`\n=== ${fails === 0 ? 'ALL PASSED' : fails + ' FAILURE(S)'} ===`);
  await browser.close();
  process.exit(fails === 0 ? 0 : 1);
}
