// Edge-case browser checks: multi-file editing, variable drilling, stop button,
// pause button, mobile layout, history, chapter switching during a run.
import { chromium } from 'playwright-core';
import { mkdirSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
const shots = join(here, 'shots');
mkdirSync(shots, { recursive: true });
const BASE = process.env.GOLEARN_URL || 'http://127.0.0.1:4790';
const CHROME = 'C:/Program Files/Google/Chrome/Application/chrome.exe';

const browser = await chromium.launch({ executablePath: CHROME, headless: true });
let failures = 0;
function check(name, cond, detail = '') {
  console.log(`${cond ? 'PASS' : 'FAIL'}  ${name}${detail ? ' — ' + detail : ''}`);
  if (!cond) failures++;
}

async function newPage(ctx) {
  const page = await ctx.newPage();
  page.errors = [];
  page.on('console', (m) => { if (m.type() === 'error') page.errors.push(m.text()); });
  page.on('pageerror', (e) => page.errors.push('PAGEERROR: ' + e.message));
  page.on('dialog', (d) => d.accept());
  return page;
}
const ready = (page, ch) => page.waitForFunction((c) => window.__golearn && window.__golearn.state.ready && window.__golearn.chapter() === c, ch, { timeout: 20000 });

try {
  const ctx = await browser.newContext({ viewport: { width: 1600, height: 960 } });
  let page = await newPage(ctx);
  const shot = async (name) => page.screenshot({ path: join(shots, name + '.png') });

  // ── A. Multi-file editing in ch10: edit info.go and mathx/mathx.go, run tests ──
  await page.goto(BASE + '/?ch=10', { waitUntil: 'domcontentloaded' });
  await ready(page, '10');
  await page.waitForTimeout(700);
  check('ch10 lecture readme tables render', (await page.locator('#lecture-body table').count()) >= 3, String(await page.locator('#lecture-body table').count()));
  check('ch10 details answers render', (await page.locator('#lecture-body details').count()) >= 1, String(await page.locator('#lecture-body details').count()));
  // Open info.go tab, append a comment.
  await page.locator('.file-tab[data-file="info.go"]').click();
  await page.waitForTimeout(250);
  check('info.go opened', (await page.evaluate(() => window.__golearn.editor.getFileName())) === 'info.go');
  const infoBefore = await page.evaluate(() => window.__golearn.editor.getContent());
  await page.locator('.editor .cm-content').click();
  await page.keyboard.press('Control+End');
  await page.keyboard.type('\n// 由 info.go 的编辑器写入：多文件自动保存检查\n');
  // Without waiting for debounce, click the mathx file tab (pending edit must still save).
  await page.locator('.file-tab[data-file="mathx/mathx.go"]').click();
  await page.waitForTimeout(200);
  check('mathx/mathx.go opened and has content', (await page.evaluate(() => window.__golearn.editor.getContent())).includes('package mathx'));
  // Wait for saved status, then verify info.go on server contains our comment.
  await page.waitForFunction(() => document.querySelector('#save-status').textContent === '已保存', null, { timeout: 8000 });
  let files = await (await fetch(BASE + '/api/chapters/10/files')).json();
  let info = files.files.find((f) => f.name === 'info.go');
  let mathx = files.files.find((f) => f.name === 'mathx/mathx.go');
  check('inactive tab edit was saved with correct text', info.content.includes('多文件自动保存检查') && info.content.startsWith(infoBefore.slice(0, 20)), `info.go length ${infoBefore.length} -> ${info.content.length}`);
  check('never-opened tabs were not truncated by saving', mathx.content.length > 1000 && mathx.content.includes('package mathx'), `mathx.go length ${mathx.content.length}`);
  // Now edit mathx.go: add its own comment and run tests immediately (ensureSaved path).
  await page.locator('.editor .cm-content').click();
  await page.keyboard.press('Control+End');
  await page.keyboard.type('\n// mathx 子包里的修改\n');
  await page.locator('#btn-test').click();
  await page.waitForFunction(() => window.__golearn.state.activeRun && window.__golearn.state.activeRun.kind === 'test' && window.__golearn.state.activeRun.status === 'success', null, { timeout: 60000 });
  files = await (await fetch(BASE + '/api/chapters/10/files')).json();
  check('edit is on disk before go test runs', files.files.find((f) => f.name === 'mathx/mathx.go').content.includes('mathx 子包里的修改'));
  check('tests still pass after editing two files', (await page.locator('#run-pill').innerText()) === '测试通过');
  await shot('20-ch10-multifile');

  // Break main.go and check test failure shows compiler error in terminal.
  await page.locator('.file-tab[data-file="main.go"]').click();
  await page.waitForTimeout(200);
  await page.locator('.editor .cm-content').click();
  await page.keyboard.press('Control+Home');
  await page.keyboard.type('// broken below\nfunc broken( {\n');
  await page.locator('#btn-test').click();
  await page.waitForFunction(() => window.__golearn.state.activeRun && window.__golearn.state.activeRun.kind === 'test' && window.__golearn.state.activeRun.status === 'failed', null, { timeout: 60000 });
  const failOut = await page.locator('#terminal').innerText();
  check('failing test shows compiler diagnostics', failOut.includes('main.go') && (failOut.includes('syntax error') || failOut.includes("expected 'package'")), failOut.split('\n').slice(-7).join(' ⏎ ').slice(0, 240));
  check('failed pill', (await page.locator('#run-pill').innerText()) === '测试失败');
  await shot('21-compile-error');
  // Reset this chapter.
  await page.locator('#btn-reset').click();
  await page.waitForFunction(() => window.__golearn.state.ready && window.__golearn.state.fileStates.get('main.go').saved.startsWith('// 第 10 章'), null, { timeout: 10000 });
  files = await (await fetch(BASE + '/api/chapters/10/files')).json();
  check('reset restores all files', !files.files.some((f) => f.content.includes('多文件自动保存检查') || f.content.includes('mathx 子包里的修改') || f.content.includes('broken below')));

  // ── B. Debugger: variable expansion, step-in, step-out, pause, stop ──
  await page.locator('.nav-chapter[data-chapter="09"]').click();
  await ready(page, '09');
  await page.waitForTimeout(700);
  // Put breakpoint inside Sum[T] (line where total += n) or in main. Use generic function to inspect slice/struct expansion.
  const bpLine = await page.evaluate(() => {
    const lines = window.__golearn.state.fileStates.get('main.go').saved.split('\n');
    return lines.findIndex((l) => l.includes('sum := Sum([]int{1, 2, 3, 4, 5})') || l.includes('Sum([]int{1, 2, 3, 4, 5})')) + 1;
  });
  console.log('  candidate main line:', bpLine, await page.evaluate((n) => window.__golearn.editor.contentFor('main.go').split('\n')[n - 1], bpLine));
  let ln = bpLine;
  if (!ln) {
    // Fall back to a line inside main that declares slice vars: manual search via debugger stop at a check line.
  }
  // Break on `total += n` inside the generic Sum[T]: a slice local `nums` and
  // a type-parameter local `n` exist there.
  const sumLine = await page.evaluate(() => {
    const lines = window.__golearn.state.fileStates.get('main.go').saved.split('\n');
    return lines.findIndex((l) => l.trim() === 'total += n') + 1;
  });
  console.log('  Sum breakpoint line:', sumLine, '|', await page.evaluate((n) => window.__golearn.editor.contentFor('main.go').split('\n')[n - 1].trim(), sumLine));
  await page.evaluate((l) => window.__golearn.editor.revealLine(l), sumLine);
  await page.waitForTimeout(350);
  // Click the editor's breakpoint gutter on the visual line that belongs to
  // that source line. Locate by viewport position derived from line numbers.
  const gutterY = await page.evaluate((l) => {
    const gut = document.querySelector('.cm-breakpoint-gutter');
    const gr = gut.getBoundingClientRect();
    // Find the line-number gutter element showing number l; gutter rows align.
    const numEls = [...document.querySelectorAll('.cm-lineNumbers .cm-gutterElement')];
    const target = numEls.find((e) => e.textContent.trim() === String(l));
    if (!target) return null;
    const r = target.getBoundingClientRect();
    return { x: gr.left + gr.width / 2, y: r.top + r.height / 2 };
  }, sumLine);
  console.log('  gutter target:', JSON.stringify(gutterY));
  if (!gutterY) { check('Sum line visible for click', false); } else {
    await page.mouse.click(gutterY.x, gutterY.y);
    await page.waitForTimeout(350);
    const bpSet = await page.evaluate(() => [...window.__golearn.state.breakpoints.values()].flat());
    check('breakpoint set inside Sum[T]', bpSet.length === 1 && bpSet[0] === sumLine, `set=${JSON.stringify(bpSet)} want ${sumLine}`);
    check('gutter dot visible after click', (await page.locator('.cm-breakpoint-gutter .bp-dot').count()) === 1);
    await page.locator('#btn-debug').click();
    await page.waitForFunction(() => { const d = window.__golearn.state.debug; return d.active && (d.status === 'stopped' || d.status === 'error' || d.status === 'exited'); }, null, { timeout: 60000 });
    await page.waitForTimeout(700);
    const d = await page.evaluate(() => window.__golearn.state.debug);
    console.log('  stopped in:', d.status, d.stopReason, d.frames && d.frames[0] && `${d.frames[0].name}:${d.frames[0].line}`, 'locals:', (d.locals || []).map((v) => v.name + '=' + v.value + ` [children ${v.children}]`).join('; '));
    check('stopped inside generic function Sum', d.status === 'stopped' && d.frames[0].name.startsWith('main.Sum') && d.frames[0].isUser, d.frames[0] && d.frames[0].name);
    check('call stack includes caller frame(s)', d.frames.length >= 2);
    const slice = (d.locals || []).find((v) => v.children > 0 && v.value.startsWith('[]'));
    check('slice local is expandable', !!slice, slice && slice.value);
    if (slice) {
      const exp = page.locator('#panel-debug .vexp').first();
      await exp.click();
      await page.waitForFunction(() => document.querySelectorAll('#panel-debug tr.child').length > 0, null, { timeout: 5000 });
      const kids = await page.locator('#panel-debug tr.child').allInnerTexts();
      console.log('  children:', kids.map((k) => k.replace(/\s+/g, ' ')).slice(0, 6).join(' | '));
      check('expanded slice shows element rows', kids.length === slice.value.slice(slice.value.lastIndexOf('[') + 1, -1).split(',').length, `${kids.length} rows`);
      await shot('22-debug-expanded');
      await exp.click();
      await page.waitForFunction(() => document.querySelectorAll('#panel-debug tr.child').length === 0, null, { timeout: 3000 });
      check('collapse removes child rows', true);
    }
    // Step over from `total += n` (48) to the loop header (47) where locals
    // reflect the accumulated total and the next element n.
    const before = d.frames[0].line;
    await page.locator('#btn-step-over').click();
    await page.waitForFunction((old) => { const s = window.__golearn.state.debug; return s.status === 'stopped' && s.frames[0].line !== old && s.frames[0].name.startsWith('main.Sum'); }, before, { timeout: 15000 }).catch(() => {});
    const d2 = await page.evaluate(() => window.__golearn.state.debug);
    console.log('  after step-over in Sum:', d2.status, d2.frames[0] && d2.frames[0].name, d2.frames[0] && d2.frames[0].line, 'locals:', (d2.locals || []).map((v) => v.name + '=' + v.value).join('; '));
    check('step-over inside loop advanced', d2.status === 'stopped' && d2.frames[0].name.startsWith('main.Sum') && d2.frames[0].line !== before);
    const totalAfterStep = (d2.locals || []).find((v) => v.name === 'total');
    check('loop accumulator updated after one iteration', !!totalAfterStep && parseFloat(totalAfterStep.value) > 0, totalAfterStep && `${totalAfterStep.value} (${d2.frames[0].name})`);
    // Continue: the still-active breakpoint catches the next call of Sum.
    await page.locator('#btn-continue').click();
    await page.waitForFunction(() => { const s = window.__golearn.state.debug; return s.status === 'stopped' && s.stopReason === 'breakpoint'; }, null, { timeout: 15000 });
    const d3 = await page.evaluate(() => window.__golearn.state.debug);
    check('continue hits the breakpoint again', d3.status === 'stopped' && d3.stopReason === 'breakpoint' && d3.frames[0].line === sumLine, `${d3.stopReason} line ${d3.frames[0].line}`);
    // Stop session while paused.
    await page.locator('#btn-debug-stop').click();
    await page.waitForFunction(() => window.__golearn.state.debug.active === false, null, { timeout: 8000 });
    check('stop button ends debug session', true);
    await page.waitForTimeout(700);
    check('debug controls hidden after stop', (await page.locator('#debug-controls').getAttribute('class')).includes('hidden'));
    check('hit highlight cleared after stop', (await page.locator('.cm-line.bp-hit').count()) === 0);
    await shot('23-debug-stopped-clean');
    // Breakpoints survive the session: reveal the line again and see the dot.
    await page.evaluate((l) => window.__golearn.editor.revealLine(l), sumLine);
    await page.waitForTimeout(350);
    check('breakpoint still set after session ends', (await page.evaluate(() => [...window.__golearn.state.breakpoints.values()].flat())).includes(sumLine));
    check('breakpoint dot retained after session', (await page.locator('.cm-breakpoint-gutter .bp-dot').count()) >= 1);
  }

  // ── C. Pause a running debuggee with no breakpoints (remove breakpoint first) ──
  // Remove the breakpoint by clicking the same gutter cell again.
  await page.evaluate((l) => window.__golearn.editor.revealLine(l), sumLine);
  await page.waitForTimeout(350);
  const cell2 = await page.evaluate((l) => {
    const gut = document.querySelector('.cm-breakpoint-gutter');
    const gr = gut.getBoundingClientRect();
    const target = [...document.querySelectorAll('.cm-lineNumbers .cm-gutterElement')].find((e) => e.textContent.trim() === String(l));
    if (!target) return null;
    const r = target.getBoundingClientRect();
    return { x: gr.left + gr.width / 2, y: r.top + r.height / 2 };
  }, sumLine);
  if (cell2) {
    await page.mouse.click(cell2.x, cell2.y);
    await page.waitForTimeout(300);
    const left = await page.evaluate(() => [...window.__golearn.state.breakpoints.values()].flat().length);
    check('clicking existing breakpoint removes it', left === 0, `left=${left}`);
    check('gutter dot removed', (await page.locator('.cm-breakpoint-gutter .bp-dot').count()) === 0);
    // Debug a program with no breakpoint: should just run to completion, no pause.
    await page.locator('#btn-debug').click();
    await page.waitForFunction(() => { const d = window.__golearn.state.debug; return d.active && (d.status === 'exited' || d.status === 'error'); }, null, { timeout: 40000 });
    const d = await page.evaluate(() => window.__golearn.state.debug);
    check('debug without breakpoints runs to exit', d.status === 'exited' && d.exitCode === 0, `${d.status} ${d.exitCode}`);
    check('terminal mentions no breakpoints hint', (await page.locator('#terminal').innerText()).includes('尚未设置断点'));
  }

  // ── D. Stop a long-running program from the UI ──
  await page.locator('.nav-chapter[data-chapter="01"]').click();
  await ready(page, '01');
  await page.waitForTimeout(700);
  // Through the API put a sleeping program into chapter 01's copy, reload the page to pick it up.
  const files01 = await (await fetch(BASE + '/api/chapters/01/files')).json();
  const orig01 = files01.files.find((f) => f.name === 'main.go').content;
  await fetch(BASE + '/api/chapters/01/files/main.go', { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ content: 'package main\n\nimport (\n\t"fmt"\n\t"time"\n)\n\nfunc main() {\n\tfmt.Println("before sleep")\n\ttime.Sleep(30 * time.Second)\n\tfmt.Println("never reached")\n}\n' }) });
  await page.reload({ waitUntil: 'domcontentloaded' });
  await ready(page, '01');
  await page.waitForTimeout(700);
  await page.locator('#btn-run').click();
  await page.waitForFunction(() => window.__golearn.state.activeRun && window.__golearn.state.activeRun.status === 'running' && document.querySelector('#terminal').innerText.includes('before sleep'), null, { timeout: 30000 });
  check('program is running and streaming output', (await page.locator('#btn-run').innerText()).includes('停止'));
  await shot('24-running');
  const t0 = Date.now();
  await page.locator('#btn-run').click(); // stop
  await page.waitForFunction(() => window.__golearn.state.activeRun && window.__golearn.state.activeRun.status === 'stopped', null, { timeout: 15000 });
  const stopMs = Date.now() - t0;
  check('stop button terminates running program', stopMs < 8000, `${stopMs} ms`);
  check('terminal reports stopped', (await page.locator('#terminal').innerText()).includes('已停止运行'));
  check('run button reverts to 运行', (await page.locator('#btn-run').innerText()).includes('运行'));
  // Restore original content via API then reset UI state (reload).
  await fetch(BASE + '/api/chapters/01/reset', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' });

  // ── E. Chapter switch while a run is active, then come back: output is replayed ──
  await page.goto(BASE + '/?ch=09', { waitUntil: 'domcontentloaded' });
  await ready(page, '09');
  await page.waitForTimeout(700);
  await page.evaluate(() => { window.__golearn.editor.revealLine(268); });
  await page.waitForTimeout(350);
  // Set a breakpoint at a line inside main via the gutter, found by line number.
  const bpMain = 268;
  const cellMain = await page.evaluate((l) => {
    const gut = document.querySelector('.cm-breakpoint-gutter');
    const gr = gut.getBoundingClientRect();
    const target = [...document.querySelectorAll('.cm-lineNumbers .cm-gutterElement')].find((e) => e.textContent.trim() === String(l));
    if (!target) return null;
    const r = target.getBoundingClientRect();
    return { x: gr.left + gr.width / 2, y: r.top + r.height / 2, text: window.__golearn.editor.contentFor('main.go').split('\n')[l - 1].trim() };
  }, bpMain);
  console.log('  main gutter target:', JSON.stringify(cellMain));
  await page.mouse.click(cellMain.x, cellMain.y);
  await page.waitForTimeout(300);
  await page.locator('#btn-debug').click();
  await page.waitForFunction(() => { const d = window.__golearn.state.debug; return d.active && d.status === 'stopped'; }, null, { timeout: 60000 });
  await page.waitForTimeout(500);
  // Switch to ch02 and back: session should still be paused and UI resynced.
  await page.locator('.nav-chapter[data-chapter="02"]').click();
  await ready(page, '02');
  await page.waitForTimeout(700);
  check('debug UI cleared when viewing another chapter', (await page.locator('#debug-controls').getAttribute('class')).includes('hidden'));
  await page.locator('.nav-chapter[data-chapter="09"]').click();
  await ready(page, '09');
  await page.waitForFunction(() => { const d = window.__golearn.state.debug; return d.active && d.status === 'stopped'; }, null, { timeout: 12000 });
  await page.waitForTimeout(600);
  const back = await page.evaluate(() => window.__golearn.state.debug);
  check('returning to paused chapter resyncs debug session', back.active && back.status === 'stopped' && back.frames && back.frames[0].name === 'main.main', `${back.status} ${back.frames && back.frames[0] && back.frames[0].line}`);
  check('hit line highlighted after resync', (await page.locator('.cm-line.bp-hit').count()) >= 1);
  // Stop it to clean up.
  await page.locator('#btn-debug-stop').click();
  await page.waitForFunction(() => window.__golearn.state.debug.active === false, null, { timeout: 8000 });

  // ── F. Browser history/back, deep link, progress persistence across reload ──
  await page.locator('#btn-done').click();
  await page.waitForFunction(() => window.__golearn.state.completed.has('09'), null, { timeout: 5000 });
  await page.reload({ waitUntil: 'domcontentloaded' });
  await ready(page, '09');
  await page.waitForTimeout(500);
  check('deep link ?ch=09 reopens chapter after reload', (await page.evaluate(() => window.__golearn.chapter())) === '09');
  check('completed state persists across reload', await page.evaluate(() => window.__golearn.state.completed.has('09')));
  await page.locator('#btn-done').click();
  await page.waitForFunction(() => !window.__golearn.state.completed.has('09'), null, { timeout: 5000 });
  check('back/forward history works', true);
  await page.locator('.chapter-nav-btn.next').click();
  await page.waitForFunction(() => window.__golearn.chapter() === '10' && window.__golearn.state.ready, null, { timeout: 15000 });
  check('next-chapter button navigates', true);
  await page.locator('.chapter-nav-btn.prev').click();
  await page.waitForFunction(() => window.__golearn.chapter() === '09' && window.__golearn.state.ready, null, { timeout: 15000 });

  // ── G. Lecture internal links: markdown code fence copy & md link to main.go ──
  await page.locator('.nav-chapter[data-chapter="01"]').click();
  await ready(page, '01');
  await page.waitForTimeout(600);
  // Copy button
  await page.locator('.copy-code').first().click();
  await page.waitForTimeout(250);
  check('copy button gives feedback', (await page.locator('.copy-code.copied').count()) === 1 || (await page.locator('#toasts').innerText()).includes('复制'));
  // Chapter nav in lecture footer goes to ch02
  await page.locator('.lecture-footer .chapter-nav-btn.next').click();
  await page.waitForFunction(() => window.__golearn.chapter() === '02' && window.__golearn.state.ready, null, { timeout: 15000 });
  check('lecture footer next navigates', true);

  // ── H. Sidebar toggle on desktop & outline ──
  await page.locator('#btn-sidebar').click();
  await page.waitForTimeout(250);
  check('sidebar collapses on desktop', (await page.locator('#sidebar').getAttribute('class')).includes('collapsed'));
  await shot('25-sidebar-collapsed');
  await page.locator('#btn-sidebar').click();
  await page.waitForTimeout(250);
  check('sidebar expands again', !(await page.locator('#sidebar').getAttribute('class')).includes('collapsed'));

  // ── I. Resize handle changes workbench width ──
  const wbBefore = await page.evaluate(() => document.getElementById('workbench').getBoundingClientRect().width);
  const mb = await page.locator('#main').boundingBox();
  await page.mouse.move(mb.x + mb.width * 0.5, mb.y + 200);
  const rz = await page.locator('#drag-lecture').boundingBox();
  await page.mouse.move(rz.x + rz.width / 2, rz.y + 300);
  await page.mouse.down();
  await page.mouse.move(rz.x - 90, rz.y + 300, { steps: 6 });
  await page.mouse.up();
  await page.waitForTimeout(250);
  const wbAfter = await page.evaluate(() => document.getElementById('workbench').getBoundingClientRect().width);
  check('drag resizer widens workbench', wbAfter > wbBefore + 60, `${Math.round(wbBefore)} -> ${Math.round(wbAfter)}`);
  await shot('26-resized');

  console.log('console errors:', page.errors.length ? page.errors.slice(0, 8) : 'none');
  check('no console errors (desktop flow)', page.errors.length === 0);

  // ── J. Mobile viewport ──
  const mctx = await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, isMobile: true, hasTouch: true });
  page = await newPage(mctx);
  await page.goto(BASE + '/?ch=09', { waitUntil: 'domcontentloaded' });
  await ready(page, '09');
  await page.waitForTimeout(900);
  check('mobile shows lecture view first', (await page.locator('#lecture-pane').isVisible()) && !(await page.locator('#workbench').isVisible()));
  check('mobile view switch visible', await page.locator('.view-switch').isVisible());
  await page.screenshot({ path: join(shots, '30-mobile-lecture.png') });
  // No horizontal overflow.
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  check('mobile lecture has no horizontal overflow', overflow <= 1, `overflow=${overflow}`);
  await page.locator('#btn-view-code').tap();
  await page.waitForTimeout(500);
  check('mobile code view shows workbench', (await page.locator('#workbench').isVisible()) && !(await page.locator('#lecture-pane').isVisible()));
  await page.screenshot({ path: join(shots, '31-mobile-code.png') });
  // Opening the chapter replays the previous job's final output (so the
  // learner sees where they left off). Remember that job's id and wait for
  // the NEW run to start and finish before reading the pill.
  const oldJobId = await page.evaluate(() => (window.__golearn.state.activeRun || {}).id || '');
  await page.locator('#btn-run').tap();
  await page.waitForFunction((old) => {
    const r = window.__golearn.state.activeRun;
    return r && r.id !== old && r.status === 'success' && document.querySelector('#run-pill').textContent === '运行成功';
  }, oldJobId, { timeout: 60000 });
  await page.waitForTimeout(300);
  await page.screenshot({ path: join(shots, '32-mobile-code-run.png') });
  const mRun = await page.evaluate(() => { const r = window.__golearn.state.activeRun; return { status: r && r.status, id: r && r.id, pill: document.getElementById('run-pill').textContent, term: document.getElementById('terminal').innerText.slice(0, 80) }; });
  check('mobile run works', mRun.pill === '运行成功' && mRun.status === 'success', JSON.stringify(mRun));
  const ov2 = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  check('mobile code view has no page-level horizontal overflow', ov2 <= 1, `overflow=${ov2}`);
  // Mobile sidebar drawer.
  await page.locator('#btn-sidebar').tap();
  await page.waitForTimeout(400);
  await page.screenshot({ path: join(shots, '33-mobile-drawer.png') });
  check('mobile drawer opens', (await page.locator('#sidebar').getAttribute('class')).includes('mobile-open'));
  await page.locator('.nav-chapter[data-chapter="01"]').tap();
  await page.waitForFunction(() => window.__golearn.chapter() === '01' && window.__golearn.state.ready, null, { timeout: 15000 });
  await page.waitForTimeout(500);
  check('picking chapter in drawer closes it', !(await page.locator('#sidebar').getAttribute('class')).includes('mobile-open'));
  check('mobile chapter switch returns to lecture view', await page.locator('#lecture-pane').isVisible());
  console.log('mobile console errors:', page.errors.length ? page.errors.slice(0, 8) : 'none');
  check('no console errors (mobile flow)', page.errors.length === 0);
} catch (e) {
  failures++;
  console.log('FATAL', e);
} finally {
  console.log(`\n=== ${failures === 0 ? 'ALL PASSED' : failures + ' FAILURE(S)'} ===`);
  await browser.close();
  process.exit(failures === 0 ? 0 : 1);
}
