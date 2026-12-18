// Automated browser smoke test for GoLearn web (Playwright + installed Chrome).
import { chromium } from 'playwright-core';
import { mkdirSync, writeFileSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
const shots = join(here, 'shots');
mkdirSync(shots, { recursive: true });
const BASE = process.env.GOLEARN_URL || 'http://127.0.0.1:4790';
const CHROME = 'C:/Program Files/Google/Chrome/Application/chrome.exe';

const browser = await chromium.launch({ executablePath: CHROME, headless: true, args: ['--disable-gpu', '--hide-scrollbars=false'] });
const ctx = await browser.newContext({ viewport: { width: 1600, height: 960 }, deviceScaleFactor: 1 });
const page = await ctx.newPage();
const consoleErrors = [];
page.on('console', (m) => { if (m.type() === 'error') consoleErrors.push(m.text()); });
page.on('pageerror', (e) => consoleErrors.push('PAGEERROR: ' + e.message));
page.on('dialog', (d) => d.accept());

let failures = 0;
function check(name, cond, detail = '') {
  console.log(`${cond ? 'PASS' : 'FAIL'}  ${name}${detail ? ' — ' + detail : ''}`);
  if (!cond) failures++;
}
const shot = async (name, full = false) => { await page.screenshot({ path: join(shots, name + '.png'), fullPage: full }); };
const text = async (sel) => (await page.locator(sel).innerText()).trim();

try {
  // 1. Boot
  await page.goto(BASE + '/', { waitUntil: 'domcontentloaded' });
  await page.waitForFunction(() => window.__golearn && window.__golearn.state.ready, null, { timeout: 20000 });
  await page.waitForTimeout(400);
  console.log('booted chapter:', await page.evaluate(() => window.__golearn.chapter()));
  check('default chapter is 01', (await page.evaluate(() => window.__golearn.chapter())) === '01');
  check('nav has 19 chapters', (await page.locator('.nav-chapter').count()) === 19);
  check('5 parts', (await page.locator('.nav-part').count()) === 5);
  check('lecture rendered h1', (await page.locator('#lecture-body h1').count()) === 1, await text('#lecture-body h1'));
  await shot('01-desktop-initial');

  // 2. Run a chapter with assertions (09-泛型) from the sidebar.
  await page.locator('.nav-chapter[data-chapter="09"]').click();
  await page.waitForFunction(() => window.__golearn.chapter() === '09' && window.__golearn.state.ready, null, { timeout: 15000 });
  await page.waitForFunction(() => window.__golearn.state.sseEverOpen, null, { timeout: 10000 });
  check('ch09 lecture title', (await text('#lecture-title')).includes('泛型'), await text('#lecture-title'));
  check('file tabs show main.go', (await text('#file-tabs')).includes('main.go'));
  await page.waitForTimeout(500);
  await page.getByRole('button', { name: '运行', exact: true }).click();
  // While running the label becomes 停止
  await page.waitForFunction(() => window.__golearn.state.activeRun && window.__golearn.state.activeRun.status === 'running', null, { timeout: 5000 });
  check('run button switches to 停止 while running', (await text('#btn-run')).includes('停止'));
  await page.waitForFunction(() => window.__golearn.state.activeRun && window.__golearn.state.activeRun.status === 'success', null, { timeout: 60000 });
  const runOut = await text('#terminal');
  check('ch09 run output has pass line', runOut.includes('第 9 章配套示例全部通过'), 'output chars=' + runOut.length);
  check('ch09 output has check marks', runOut.includes('✅'));
  check('exit pill shows success', (await text('#run-pill')) === '运行成功', await text('#run-pill'));
  await shot('02-ch09-run-success');
  const runCount = (runOut.match(/✅/g) || []).length;
  console.log('  ✅ lines in terminal:', runCount);

  // 3. Edit code → autosave → run reflects the change.
  await page.locator('.editor .cm-content').click();
  await page.keyboard.press('Control+End');
  await page.keyboard.type('\n// 学习笔记：这段注释由自动化测试输入，用来验证编辑与保存。\n');
  await page.waitForFunction(() => document.querySelector('#save-status').textContent === '已保存', null, { timeout: 5000 });
  const wsFile = await page.evaluate(() => window.__golearn.chapter());
  check('save status indicates saved', true);
  await shot('03-edited-saved');
  // Modify program output: append a line inside main that prints a marker. Use direct API to verify what's on disk is our edit.
  const saved = await (await fetch(BASE + '/api/chapters/09/files')).json();
  check('edit persisted to workspace', saved.files.some((f) => f.name === 'main.go' && f.content.includes('学习笔记：这段注释由自动化测试输入')));

  // 4. Test button on ch10 (has tests).
  await page.locator('.nav-chapter[data-chapter="10"]').click();
  await page.waitForFunction(() => window.__golearn.chapter() === '10' && window.__golearn.state.ready, null, { timeout: 15000 });
  await page.waitForTimeout(400);
  const tabs10 = await page.locator('.file-tab').allInnerTexts();
  console.log('  ch10 tabs:', tabs10.map((t) => t.replace(/\s+/g, ' ').trim()).join(' | '));
  check('ch10 shows multiple files', tabs10.length >= 4);
  await page.locator('#btn-test').click();
  await page.waitForFunction(() => window.__golearn.state.activeRun && window.__golearn.state.activeRun.status === 'success' && window.__golearn.state.activeRun.kind === 'test', null, { timeout: 60000 });
  const testOut = await text('#terminal');
  check('go test passes in UI', testOut.includes('ok') && testOut.includes('PASS') || testOut.includes('ok  \tgolearning/ch10'), testOut.slice(-160).replace(/\n/g, '⏎'));
  await shot('04-ch10-test');
  // vet
  await page.locator('#btn-vet').click();
  await page.waitForFunction(() => window.__golearn.state.activeRun && window.__golearn.state.activeRun.kind === 'vet' && window.__golearn.state.activeRun.status === 'success', null, { timeout: 60000 });
  check('go vet passes', (await text('#run-pill')) === '检查通过', await text('#run-pill'));

  // 5. Lecture code block "运行看看" on a runnable snippet in ch01.
  await page.locator('.nav-chapter[data-chapter="01"]').click();
  await page.waitForFunction(() => window.__golearn.chapter() === '01' && window.__golearn.state.ready, null, { timeout: 15000 });
  await page.waitForTimeout(500);
  const snippetButtons = await page.locator('.run-snippet').count();
  console.log('  runnable snippets in ch01:', snippetButtons);
  check('ch01 has runnable snippets', snippetButtons >= 1);
  if (snippetButtons > 0) {
    await page.locator('.run-snippet').first().click();
    await page.waitForSelector('.code-snippet-out.ok, .code-snippet-out.err', { timeout: 40000 });
    const snippetOut = await page.locator('.code-snippet-out.ok').first().innerText();
    console.log('  snippet result:', snippetOut.replace(/\n/g, ' ⏎ ').slice(0, 200));
    check('snippet ran with ok status', (await page.locator('.code-snippet-out.ok').count()) === 1);
    check('snippet output not empty', snippetOut.trim().length > 10);
    await page.locator('.code-snippet-out.ok .sn-close').first().click();
  }

  // 6. Debugger flow on ch09: set breakpoints at executable lines, start debug, inspect, step.
  await page.locator('.nav-chapter[data-chapter="09"]').click();
  await page.waitForFunction(() => window.__golearn.chapter() === '09' && window.__golearn.state.ready, null, { timeout: 15000 });
  await page.waitForTimeout(600);
  // find a good breakpoint line: the `check("comparable：可使用 ==", ...)` line from source.
  const bpLine = await page.evaluate(() => {
    const fs = window.__golearn.state.fileStates.get('main.go');
    const lines = fs.saved.split('\n');
    const idx = lines.findIndex((l) => l.includes('comparable：可使用 ==') && l.trim().startsWith('check('));
    return idx + 1;
  });
  console.log('  breakpoint candidate line:', bpLine);
  // Click gutter: gutter elements align per line; use CodeMirror API to find the clicked y for a line.
  await page.evaluate((ln) => {
    const view = document.querySelector('.cm-editor').cmView?.view || window.__golearn.editor.view;
    void view;
  }, bpLine).catch(() => {});
  // compute y of line via DOM: .cm-line elements only rendered visible; scroll to line first through exposed editor
  await page.evaluate((ln) => { window.__golearn.editor.revealLine(ln); }, bpLine);
  await page.waitForTimeout(300);
  const lineBox = await page.evaluate((ln) => {
    const lines = [...document.querySelectorAll('.cm-line')];
    for (const el of lines) {
      if (el.textContent.includes('comparable：可使用 ==')) {
        const r = el.getBoundingClientRect();
        return { y: r.top + r.height / 2, x: r.left };
      }
    }
    return null;
  }, bpLine);
  console.log('  line box:', JSON.stringify(lineBox));
  check('breakpoint line is visible', !!lineBox);
  if (lineBox) {
    await page.mouse.click(lineBox.x - 12, lineBox.y);
    await page.waitForTimeout(300);
    const bps = await page.evaluate(() => [...window.__golearn.state.breakpoints.entries()].map(([f, l]) => [f, l.join(',')]));
    console.log('  breakpoints after click:', JSON.stringify(bps));
    check('breakpoint registered for main.go', bps.some(([f]) => f === 'main.go' && bps[0][1].length > 0) || bps.some(([f]) => f === 'main.go'));
    check('gutter shows red dot', (await page.locator('.cm-breakpoint-gutter .bp-dot').count()) >= 1);
    await shot('05-breakpoint-set');
  }
  await page.locator('#btn-debug').click();
  await page.waitForFunction(() => { const d = window.__golearn.state.debug; return d.active && (d.status === 'stopped' || d.status === 'error' || d.status === 'exited'); }, null, { timeout: 60000 });
  const dbg = await page.evaluate(() => window.__golearn.state.debug);
  console.log('  debug status after launch:', dbg.status, '| reason:', dbg.stopReason, '| top frame:', dbg.frames && dbg.frames[0] && `${dbg.frames[0].name}:${dbg.frames[0].file}:${dbg.frames[0].line}`, '| locals:', (dbg.locals || []).map((v) => v.name + '=' + v.value).join('; '));
  check('debugger stopped at breakpoint', dbg.status === 'stopped' && dbg.stopReason === 'breakpoint', `status=${dbg.status} reason=${dbg.stopReason} err=${dbg.error || ''}`);
  check('stack top frame is user code main.main', dbg.frames && dbg.frames[0].name === 'main.main' && dbg.frames[0].isUser);
  check('locals populated at stop', Array.isArray(dbg.locals) && dbg.locals.length > 0, (dbg.locals || []).map((v) => v.name).join(', '));
  await page.waitForTimeout(500);
  check('variables panel visible', !(await page.locator('#panel-debug').getAttribute('class')).includes('hidden'));
  check('debug controls visible', !(await page.locator('#debug-controls').getAttribute('class')).includes('hidden'));
  check('hit line highlighted in editor', (await page.locator('.cm-line.bp-hit').count()) >= 1);
  const varsText = await page.locator('#panel-debug').innerText();
  console.log('  debug panel text:', varsText.replace(/\s+/g, ' ').slice(0, 320));
  await shot('06-debug-stopped');

  // Step over a few times; check line changes or still stopped.
  const beforeLine = dbg.frames[0].line;
  await page.locator('#btn-step-over').click();
  await page.waitForFunction((oldLine) => { const d = window.__golearn.state.debug; return d.status === 'stopped' && d.frames && d.frames[0] && d.frames[0].line !== oldLine; }, beforeLine, { timeout: 15000 }).catch(() => {});
  const afterStep = await page.evaluate(() => window.__golearn.state.debug);
  console.log('  after step-over:', afterStep.status, afterStep.frames && afterStep.frames[0] && afterStep.frames[0].line, 'locals:', (afterStep.locals || []).length);
  check('step-over moved or re-stopped cleanly', afterStep.status === 'stopped' && afterStep.frames && afterStep.frames[0].name === 'main.main');
  check('step-over changed line', afterStep.frames && afterStep.frames[0].line !== beforeLine, `${beforeLine} -> ${afterStep.frames && afterStep.frames[0].line}`);
  await shot('07-debug-stepped');

  // Continue to end.
  await page.locator('#btn-continue').click();
  await page.waitForFunction(() => { const d = window.__golearn.state.debug; return d.status === 'running' || d.status === 'exited' || d.status === 'stopped'; }, null, { timeout: 30000 });
  await page.waitForFunction(() => { const d = window.__golearn.state.debug; return d.status === 'exited'; }, null, { timeout: 40000 });
  const dbg2 = await page.evaluate(() => window.__golearn.state.debug);
  check('continue runs program to exit', dbg2.status === 'exited' && dbg2.exitCode === 0, `status=${dbg2.status} exit=${dbg2.exitCode}`);
  check('debug terminal shows program passed', (await text('#terminal')).includes('第 9 章配套示例全部通过'));
  await page.waitForTimeout(500);
  await shot('08-debug-exited');

  // 6b. Debug build failure path: break the code, click debug, expect compiler diagnostics + error banner.
  await page.locator('.editor .cm-content').click();
  await page.keyboard.press('Control+Home');
  await page.keyboard.type('package broken\n');
  await page.waitForTimeout(250);
  await page.locator('#btn-debug').click();
  await page.waitForFunction(() => { const d = window.__golearn.state.debug; return d.active && d.status === 'error'; }, null, { timeout: 40000 });
  await page.waitForTimeout(400);
  const errBanner = await text('#debug-banner');
  const errTerm = await text('#terminal');
  check('debug build failure shows banner', errBanner.length > 5, errBanner.replace(/\n/g, ' ').slice(0, 120));
  check('debug build failure shows compiler error in terminal', errTerm.includes('main.go') && (errTerm.includes('expected') || errTerm.includes('found') || errTerm.includes('syntax')), errTerm.slice(0, 160).replace(/\n/g, '⏎'));
  await shot('08b-debug-build-error');
  // Undo the two edits to restore valid code (Ctrl+Z twice) — or reset.
  await page.locator('#btn-reset').click();
  await page.waitForFunction(() => window.__golearn.state.ready && window.__golearn.state.fileStates.get('main.go').saved.startsWith('// 第 9 章'), null, { timeout: 10000 });
  check('reset after broken code works', true);

  // 7. Progress toggle
  const beforeDone = await page.evaluate(() => [...window.__golearn.state.completed]);
  await page.locator('#btn-done').click();
  await page.waitForFunction((n) => window.__golearn.state.completed.size !== n, beforeDone.length, { timeout: 5000 });
  const afterDone = await page.evaluate(() => [...window.__golearn.state.completed]);
  check('progress toggled', afterDone.length !== beforeDone.length, `${beforeDone.length} -> ${afterDone.length}`);
  check('progress text updated', (await text('#progress-text')).includes(String(afterDone.length)), await text('#progress-text'));
  await page.locator('#btn-done').click();
  await page.waitForFunction((n) => window.__golearn.state.completed.size === n, beforeDone.length, { timeout: 5000 });

  // 8. Format + reset on ch02 or ch09 (we added a comment; reset restores)
  await page.locator('#btn-reset').click();
  await page.waitForFunction(() => window.__golearn.state.ready && !window.__golearn.state.fileStates.get('main.go').saved.includes('学习笔记'), null, { timeout: 10000 });
  check('reset restored pristine code', true);
  const afterReset = await (await fetch(BASE + '/api/chapters/09/files')).json();
  check('server workspace restored', !afterReset.files.some((f) => f.name === 'main.go' && f.content.includes('学习笔记')));

  // 8. Pause / stop path + format on ch03: introduce messy formatting, use gofmt button.
  await page.locator('.nav-chapter[data-chapter="03"]').click();
  await page.waitForFunction(() => window.__golearn.chapter() === '03' && window.__golearn.state.ready, null, { timeout: 15000 });
  await page.waitForTimeout(500);
  await page.locator('.editor .cm-content').click();
  await page.keyboard.press('Control+End');
  await page.keyboard.type('\nfunc   messy( )   {   x:=1+2;_=x   }\n');
  await page.waitForFunction(() => document.querySelector('#save-status').textContent === '已保存', null, { timeout: 5000 });
  await page.locator('#btn-format').click();
  await page.waitForFunction(() => {
    const c = window.__golearn.editor.getContent();
    const st = document.querySelector('#save-status').textContent || '';
    const tst = document.querySelector('#toasts').textContent || '';
    return c.includes('func messy() {') && c.includes('x := 1 + 2') && (st.includes('gofmt') || tst.includes('gofmt'));
  }, null, { timeout: 8000 });
  const formatted = await page.evaluate(() => window.__golearn.editor.getContent());
  check('gofmt button reformats code in editor', formatted.includes('func messy() {') && formatted.includes('x := 1 + 2'), formatted.split('\n').filter((l) => l.includes('messy')).join(' / '));
  await shot('10-formatted');

  // 9. Outline popover
  await page.locator('#btn-outline').click();
  await page.waitForTimeout(200);
  check('outline lists sections', (await page.locator('#outline-list .outline-item').count()) >= 5, String(await page.locator('#outline-list .outline-item').count()));
  await shot('09-outline');
  await page.locator('#outline-list .outline-item').nth(2).click();
  await page.waitForTimeout(300);
  check('outline closes after pick', (await page.locator('#outline-popover').getAttribute('class')).includes('hidden'));

  // 10. All 19 chapters: open, lecture renders, run the copy and expect success.
  // (Reset each chapter's workspace first so this pass is deterministic.)
  console.log('\n── all chapters run ──');
  const chapterIds = await page.evaluate(() => window.__golearn.state.chapters.map((c) => c.id));
  const fetched = await (await fetch(`${BASE}/api/chapters/10/files`)).json();
  const ch10Orig = fetched.files.find((f) => f.name === 'main.go').content;
  let ch10Touched = false;
  for (const ch of chapterIds) {
    await fetch(`${BASE}/api/chapters/${ch}/reset`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' });
    await page.locator(`.nav-chapter[data-chapter="${ch}"]`).click();
    await page.waitForFunction((id) => window.__golearn.chapter() === id && window.__golearn.state.ready, ch, { timeout: 20000 });
    await page.waitForFunction(() => window.__golearn.state.sseEverOpen, null, { timeout: 10000 }).catch(() => {});
    await page.waitForTimeout(350);
    // Chapter 18 is a real CLI: with no arguments it prints usage and exits 2.
    // Give it a demo command with a throwaway data file (in the OS temp dir).
    let args = '';
    if (ch === '18') args = `-file "${process.env.TEMP || '/tmp'}/golearn-e2e-todo.json" list`;
    const prevId = await page.evaluate(() => (window.__golearn.state.activeRun || {}).id || '');
    await page.locator('#run-args').fill(args);
    await page.locator('#btn-run').click();
    // Wait until a NEW job for this chapter has started, then until it settles
    // (the SSE "run:started"/"run:done" pair drives activeRun).
    await page.waitForFunction(({ id, prev }) => {
      const r = window.__golearn.state.activeRun;
      return r && r.chapter === id && r.kind === 'run' && r.id !== prev && r.status !== 'running';
    }, { id: ch, prev: prevId }, { timeout: 90000 });
    if (ch === '10') {
      await page.locator('#run-args').fill('');
      await page.waitForTimeout(300);
    }
    const run = await page.evaluate(() => window.__golearn.state.activeRun);
    const out = await page.locator('#terminal').innerText();
    const h2 = await page.locator('#lecture-body h2').count();
    const blocks = await page.locator('#lecture-body .code-card').count();
    const ok = run.status === 'success' && run.chapter === ch;
    check(`chapter ${ch} runs`, ok && h2 >= 2 && blocks >= 1, `status=${run.status} exit=${run.exitCode} h2=${h2} codeBlocks=${blocks} ${run.durationMs}ms${ch === '18' ? ' args=' + args : ''}`);
    if (ch === '10') { ch10Touched = true; }
  }
  await page.locator('#run-args').fill('');
  // Leave every workspace copy pristine after the sweep (the demo must not
  // leave user edits behind in the tutorial copies).
  for (const ch of chapterIds) await fetch(`${BASE}/api/chapters/${ch}/reset`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' });
  try { const fs = await import('node:fs'); const p = `${process.env.TEMP || '/tmp'}/golearn-e2e-todo.json`; if (fs.existsSync(p)) { /* data file was created only if add ran; list alone does not */ } } catch {}
  void ch10Orig; void ch10Touched;

  console.log('\nconsole errors:', consoleErrors.length ? consoleErrors.slice(0, 12) : 'none');
  check('no console errors', consoleErrors.length === 0);
} catch (e) {
  failures++;
  console.log('FATAL', e);
  try { await shot('zz-failure'); } catch {}
} finally {
  console.log(`\n=== ${failures === 0 ? 'ALL PASSED' : failures + ' FAILURE(S)'} ===`);
  await browser.close();
  process.exit(failures === 0 ? 0 : 1);
}
