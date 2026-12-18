import { CodeEditor } from './editor';
import { TerminalView } from './terminal-helpers';
import { renderMarkdown, escapeHtmlText, type Heading } from './markdown';
import {
  api, chapterUrl, putFile, ApiError,
  type Chapter, type Part, type SourceFile, type Run, type Variable,
  type DebugSnapshot, type BreakpointReport, type SnippetResult, type Health,
} from './api';

// ───────────────────────────── 应用状态 ─────────────────────────────

interface FileState {
  saved: string; // last content known to be on disk
  original: string; // pristine tutorial content (for the "modified" hint)
  dirty: boolean;
}

interface ChapterRuntime {
  saveTimer: number | null;
  saving: boolean;
  savePromise: Promise<boolean> | null;
}

const params = new URLSearchParams(location.search);
const initialChapter = params.get('ch') || '';

const state = {
  parts: [] as Part[],
  chapters: [] as Chapter[],
  chapterId: '',
  fileStates: new Map<string, FileState>(),
  activeFile: '',
  completed: new Set<string>(),
  health: null as Health | null,
  collapsedParts: new Set<string>(),
  lectureHeadings: [] as Heading[],
  lectureToken: 0,
  ready: false, // true once the current chapter's workspace is loaded
  // Runs: the SSE stream is the single source of truth for output + status.
  activeRun: null as Run | null,
  watchedRunId: '',
  runOutputLen: 0,
  runHadEcho: false,
  // Debug
  debug: { active: false } as DebugSnapshot,
  breakpoints: new Map<string, number[]>(),
  verified: new Map<string, number[]>(),
  unbound: new Map<string, number[]>(),
  hitLine: null as { file: string; line: number } | null,
  activePanel: 'terminal' as 'terminal' | 'debug',
  snippets: new Map<number, { controller: AbortController }>(),
  sse: null as EventSource | null,
  sseChapter: '',
  sseEverOpen: false,
  debugHitKey: '', // avoid re-announcing the same pause twice
};

const $ = <T extends HTMLElement = HTMLElement>(id: string): T => document.getElementById(id) as T;

let editor: CodeEditor;
let terminal: TerminalView;

const els = {
  nav: $('course-nav'),
  lectureTitle: $('lecture-title'),
  lecturePart: $('lecture-part'),
  lectureBody: $('lecture-body'),
  lectureScroll: $('lecture-scroll'),
  lectureFooter: $('lecture-footer'),
  lectureBusy: $('lecture-busy'),
  btnDone: $('btn-done'),
  btnOutline: $('btn-outline'),
  outlinePopover: $('outline-popover'),
  outlineList: $('outline-list'),
  fileTabs: $('file-tabs'),
  saveStatus: $('save-status'),
  args: $('run-args') as HTMLInputElement,
  btnRun: $('btn-run') as HTMLButtonElement,
  btnTest: $('btn-test') as HTMLButtonElement,
  btnVet: $('btn-vet') as HTMLButtonElement,
  btnDebug: $('btn-debug') as HTMLButtonElement,
  btnFormat: $('btn-format') as HTMLButtonElement,
  btnReset: $('btn-reset') as HTMLButtonElement,
  debugControls: $('debug-controls'),
  btnContinue: $('btn-continue') as HTMLButtonElement,
  btnPause: $('btn-pause') as HTMLButtonElement,
  btnStepOver: $('btn-step-over') as HTMLButtonElement,
  btnStepIn: $('btn-step-in') as HTMLButtonElement,
  btnStepOut: $('btn-step-out') as HTMLButtonElement,
  btnDebugStop: $('btn-debug-stop') as HTMLButtonElement,
  debugBanner: $('debug-banner'),
  runPill: $('run-pill'),
  runTime: $('run-time'),
  terminal: $('terminal'),
  terminalEmpty: $('terminal-empty'),
  panelDebug: $('panel-debug'),
  panelTerminal: $('panel-terminal'),
  debugTabBadge: $('debug-tab-badge'),
  toasts: $('toasts'),
  sidebar: $('sidebar'),
  scrim: $('sidebar-scrim'),
  progressBar: $('progress-bar'),
  progressText: $('progress-text'),
  goVersion: $('go-version'),
  chapterCount: $('chapter-count'),
  btnSidebar: $('btn-sidebar'),
  btnClear: $('btn-clear'),
  btnViewLecture: $('btn-view-lecture'),
  btnViewCode: $('btn-view-code'),
  btnOutlineClose: $('btn-outline-close'),
  dragV: $('drag-lecture'),
  dragH: $('drag-horizontal'),
  workbench: $('workbench'),
};

// ───────────────────────────── 小工具 ─────────────────────────────

function toast(message: string, kind: 'ok' | 'err' | 'warn' | '' = ''): void {
  const el = document.createElement('div');
  el.className = 'toast ' + kind;
  el.textContent = message;
  els.toasts.appendChild(el);
  window.setTimeout(() => {
    el.classList.add('leaving');
    window.setTimeout(() => el.remove(), 260);
  }, kind === 'err' ? 5000 : 2800);
}

function formatDuration(ms: number): string {
  if (ms < 1000) return `${ms} ms`;
  if (ms < 60000) return `${(ms / 1000).toFixed(2)} s`;
  const m = Math.floor(ms / 60000);
  const s = ((ms % 60000) / 1000).toFixed(1);
  return `${m} 分 ${s} 秒`;
}

function currentChapter(): Chapter | undefined {
  return state.chapters.find((c) => c.id === state.chapterId);
}

function isNarrow(): boolean {
  return window.matchMedia('(max-width: 920px)').matches;
}

function isOverlaySidebar(): boolean {
  return window.matchMedia('(max-width: 1240px)').matches;
}

function closeSidebarMobile(): void {
  els.sidebar.classList.remove('mobile-open');
  els.scrim.classList.remove('show');
}

function moduleName(chapterId: string): string {
  // Mirrors the go.mod files in the tutorial: chapter 09 → golearning/ch09.
  return `golearning/ch${chapterId}`;
}

// ───────────────────────────── 侧边栏 ─────────────────────────────

function renderNav(): void {
  els.nav.replaceChildren();
  els.chapterCount.textContent = `${state.chapters.length} 章`;
  for (const part of state.parts) {
    const wrap = document.createElement('div');
    wrap.className = 'nav-part' + (state.collapsedParts.has(part.id) ? ' collapsed' : '');
    wrap.dataset.part = part.id;
    const btn = document.createElement('button');
    btn.className = 'nav-part-btn';
    btn.title = '折叠 / 展开本分组';
    const num = String(part.chapters[0]?.number ?? 0).padStart(2, '0');
    btn.innerHTML =
      `<svg class="chev"><use href="#i-chevron-right"/></svg><span class="pnum">${escapeHtmlText(num)}</span><span class="ptitle">${escapeHtmlText(part.title)}</span>` +
      `<span class="pdone"></span>`;
    btn.addEventListener('click', () => {
      if (state.collapsedParts.has(part.id)) state.collapsedParts.delete(part.id);
      else state.collapsedParts.add(part.id);
      wrap.classList.toggle('collapsed');
    });
    wrap.appendChild(btn);
    const list = document.createElement('div');
    list.className = 'nav-chapters';
    for (const ch of part.chapters) {
      const b = document.createElement('button');
      b.className = 'nav-chapter';
      b.dataset.chapter = ch.id;
      b.title = `${ch.id} ${ch.title}`;
      b.innerHTML =
        `<span class="num">${escapeHtmlText(ch.id)}</span><span class="nm">${escapeHtmlText(ch.title)}</span>` +
        `<span class="tick"><svg><use href="#i-check"/></svg></span>`;
      b.addEventListener('click', () => {
        closeSidebarMobile();
        void openChapter(ch.id);
      });
      list.appendChild(b);
    }
    wrap.appendChild(list);
    els.nav.appendChild(wrap);
  }
  syncNavActive();
  renderProgress();
}

function syncNavActive(): void {
  for (const b of Array.from(els.nav.querySelectorAll<HTMLElement>('.nav-chapter'))) {
    const id = b.dataset.chapter!;
    b.classList.toggle('active', id === state.chapterId);
    b.classList.toggle('done', state.completed.has(id));
  }
  for (const part of state.parts) {
    const wrap = els.nav.querySelector<HTMLElement>(`.nav-part[data-part="${CSS.escape(part.id)}"]`);
    if (!wrap) continue;
    const doneCount = part.chapters.filter((c) => state.completed.has(c.id)).length;
    const counter = wrap.querySelector('.pdone');
    if (counter) counter.textContent = `${doneCount}/${part.chapters.length}`;
  }
  const active = els.nav.querySelector<HTMLElement>('.nav-chapter.active');
  active?.scrollIntoView({ block: 'nearest' });
}

function renderProgress(): void {
  const total = state.chapters.length;
  const done = state.chapters.filter((c) => state.completed.has(c.id)).length;
  els.progressBar.style.width = total ? `${(done / total) * 100}%` : '0%';
  els.progressText.textContent = `${done} / ${total}`;
  $('progress-chip').title = `已完成 ${done} / ${total} 章，进度保存在本机`;
}

function updateDoneButtons(): void {
  const done = state.completed.has(state.chapterId);
  els.btnDone.classList.toggle('is-done', done);
  els.btnDone.querySelector('span')!.textContent = done ? '已完成' : '标记为已完成';
  els.btnDone.querySelector('use')!.setAttribute('href', done ? '#i-check-circle' : '#i-check');
  els.btnDone.title = done ? '已完成本章 · 再次点击可取消标记' : '把这章标记为已学完';
  const card = document.getElementById('finish-card');
  if (!card) return;
  card.classList.toggle('done', done);
  const t = card.querySelector('.fc-text strong');
  if (t) t.textContent = done ? '本章已标记为完成' : '这一章读完了吗？';
  const btn = card.querySelector<HTMLElement>('#btn-done-foot');
  if (btn) {
    btn.classList.toggle('is-done', done);
    btn.querySelector('span')!.textContent = done ? '已完成 · 点击取消' : '标记为已完成';
    btn.querySelector('use')!.setAttribute('href', done ? '#i-check-circle' : '#i-check');
  }
}

async function toggleDone(): Promise<void> {
  if (!state.chapterId) return;
  const id = state.chapterId;
  const next = !state.completed.has(id);
  try {
    const res = await api<{ completed: string[] }>(`/api/progress/${encodeURIComponent(id)}`, { method: 'PUT', body: { done: next } });
    state.completed = new Set(res.completed);
    syncNavActive();
    renderProgress();
    updateDoneButtons();
    toast(next ? '已标记为完成，继续加油！' : '已取消完成标记', next ? 'ok' : '');
  } catch (err) {
    toast((err as Error).message, 'err');
  }
}

// ───────────────────────────── 章节切换 ─────────────────────────────

async function openChapter(id: string, options: { push?: boolean } = {}): Promise<void> {
  const ch = state.chapters.find((c) => c.id === id);
  if (!ch || id === state.chapterId) return;
  // Flush the outgoing chapter's edits before leaving it.
  if (state.ready) {
    const leaving = state.chapterId;
    await flushSave(leaving).catch(() => {});
  }
  if (state.sse) {
    state.sse.close();
    state.sse = null;
  }
  state.sseChapter = '';
  state.sseEverOpen = false;
  abortSnippets();
  state.chapterId = id;
  state.ready = false;
  state.activeFile = '';
  state.fileStates = new Map();
  state.breakpoints = new Map();
  state.verified = new Map();
  state.unbound = new Map();
  state.hitLine = null;
  state.debug = { active: false };
  state.activeRun = null;
  state.watchedRunId = '';
  state.runOutputLen = 0;
  state.runHadEcho = false;
  state.debugHitKey = '';
  editor.resetAll();
  resetTerminalUI();
  hideBanner();
  clearDebugPanel();
  setDebugButtons();
  closeOutline();
  if (options.push !== false) {
    history.pushState({ ch: id }, '', `${location.pathname}?ch=${encodeURIComponent(id)}`);
  }
  document.title = `${ch.id} ${ch.title} · GoLearn`;
  els.lecturePart.textContent = `${ch.partId} · ${ch.partTitle}`;
  els.lectureTitle.textContent = `${ch.id} ${ch.title}`;
  els.args.value = '';
  updateDoneButtons();
  syncNavActive();
  if (isNarrow()) setMobileView('lecture');

  const token = ++state.lectureToken;
  els.lectureBusy.classList.remove('hidden');
  els.lectureScroll.scrollTop = 0;
  els.lectureBody.innerHTML = '';
  els.lectureFooter.innerHTML = '';
  try {
    const [lecture, filesRes] = await Promise.all([
      api<{ id: string; markdown: string }>(chapterUrl(id, 'lecture')),
      api<{ files: SourceFile[] }>(chapterUrl(id, 'files')),
    ]);
    if (token !== state.lectureToken) return;
    renderLecture(lecture.markdown, ch);
    els.lectureScroll.scrollTop = 0;
    installWorkspace(id, filesRes.files);
    state.ready = true;
    connectEvents(id);
  } catch (err) {
    if (token !== state.lectureToken) return;
    els.lectureBody.innerHTML = `<div class="lecture-error"><strong>加载失败：</strong>${escapeHtmlText((err as Error).message)}</div>`;
    els.lectureBusy.classList.add('hidden');
  }
}

function renderLecture(markdown: string, ch: Chapter): void {
  const rendered = renderMarkdown(markdown);
  state.lectureHeadings = rendered.headings;
  els.lectureBody.innerHTML = rendered.html;
  const idx = state.chapters.findIndex((c) => c.id === ch.id);
  const prev = state.chapters[idx - 1];
  const next = state.chapters[idx + 1];
  els.lectureFooter.innerHTML =
    `<div class="finish-card" id="finish-card">
      <div class="fc-text"><strong>这一章读完了吗？</strong><span>读讲义 → 改代码 → 运行验证，三件事都做过，就把它标记为已完成。</span></div>
      <button class="done-btn" id="btn-done-foot"><svg><use href="#i-check"/></svg><span>标记为已完成</span></button>
    </div>
    <div class="chapter-nav">
      ${prev ? `<button class="chapter-nav-btn prev" data-go="${escapeHtmlText(prev.id)}"><span class="cn-dir">← 上一章</span><span class="cn-title"><em>${escapeHtmlText(prev.id)}</em>${escapeHtmlText(prev.title)}</span></button>` : `<div class="chapter-nav-btn prev placeholder"></div>`}
      ${next ? `<button class="chapter-nav-btn next" data-go="${escapeHtmlText(next.id)}"><span class="cn-dir">下一章 →</span><span class="cn-title"><em>${escapeHtmlText(next.id)}</em>${escapeHtmlText(next.title)}</span></button>` : `<div class="chapter-nav-btn next placeholder"></div>`}
    </div>`;
  for (const b of Array.from(els.lectureFooter.querySelectorAll<HTMLElement>('[data-go]'))) {
    b.addEventListener('click', () => void openChapter(b.dataset.go!));
  }
  $('btn-done-foot').addEventListener('click', () => void toggleDone());
  updateDoneButtons();
}

// ───────────────────────────── 本节目录 ─────────────────────────────

function openOutline(): void {
  els.outlineList.replaceChildren();
  if (state.lectureHeadings.length === 0) {
    const d = document.createElement('div');
    d.className = 'outline-empty';
    d.textContent = '本章没有小节标题';
    els.outlineList.appendChild(d);
  }
  for (const h of state.lectureHeadings) {
    const b = document.createElement('button');
    b.className = 'outline-item lvl' + h.level;
    b.textContent = h.text;
    b.addEventListener('click', () => {
      const target = document.getElementById(h.id);
      if (target) els.lectureScroll.scrollTo({ top: Math.max(0, target.offsetTop - 12), behavior: 'auto' });
      closeOutline();
    });
    els.outlineList.appendChild(b);
  }
  els.outlinePopover.classList.remove('hidden');
}

function closeOutline(): void {
  els.outlinePopover.classList.add('hidden');
}

// ───────────────────────────── 讲义内的交互：复制 / 运行片段 / 链接 ─────────────────────────────

function abortSnippets(): void {
  for (const s of state.snippets.values()) s.controller.abort();
  state.snippets.clear();
  for (const b of Array.from(els.lectureBody.querySelectorAll<HTMLElement>('.run-snippet'))) {
    b.classList.remove('playing');
    const label = b.querySelector('span');
    if (label) label.textContent = '运行看看';
  }
}

function decodeCode(card: HTMLElement): string {
  return decodeURIComponent(card.dataset.code || '');
}

els.lectureBody.addEventListener('click', (e) => {
  const target = e.target as HTMLElement;
  const copyBtn = target.closest<HTMLElement>('.copy-code');
  if (copyBtn) {
    const card = copyBtn.closest<HTMLElement>('.code-card')!;
    void copyText(decodeCode(card), copyBtn);
    return;
  }
  const runBtn = target.closest<HTMLElement>('.run-snippet');
  if (runBtn) {
    const card = runBtn.closest<HTMLElement>('.code-card')!;
    const id = Number(card.dataset.codeId);
    if (state.snippets.has(id)) return;
    void runSnippet(card, id, runBtn);
    return;
  }
  const link = target.closest<HTMLElement>('.md-link-local');
  if (link) {
    e.preventDefault();
    const href = link.dataset.href || '';
    if (/\.md(#|$)/i.test(href)) {
      const folder = href.replace(/\/?[^/]+\.md(#.*)?$/i, '').replace(/\/+$/, '').split('/').pop() || '';
      const m = /^(\d{2})-/.exec(folder);
      if (m && state.chapters.some((c) => c.id === m[1])) {
        void openChapter(m[1]);
        return;
      }
      if (state.chapters.length > 0) {
        void openChapter(state.chapters[0].id);
        return;
      }
    }
    toast(`这是教程目录里的本地文件：${href}`, '');
  }
});

async function copyText(text: string, btn: HTMLElement): Promise<void> {
  let ok = false;
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text);
      ok = true;
    }
  } catch {
    ok = false;
  }
  if (!ok) {
    // Clipboard API can be blocked by permissions; fall back to a hidden
    // textarea + execCommand, which still works on localhost in Chromium.
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.style.position = 'fixed';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.select();
    try {
      ok = document.execCommand('copy');
    } catch {
      ok = false;
    }
    ta.remove();
  }
  if (ok) {
    const label = btn.querySelector('span')!;
    const old = label.textContent;
    label.textContent = '已复制';
    btn.classList.add('copied');
    window.setTimeout(() => {
      label.textContent = old || '复制';
      btn.classList.remove('copied');
    }, 1400);
  } else {
    toast('复制失败：浏览器拒绝了剪贴板访问', 'warn');
  }
}

async function runSnippet(card: HTMLElement, id: number, btn: HTMLElement): Promise<void> {
  const code = decodeCode(card);
  const out = card.querySelector<HTMLElement>('.code-snippet-out')!;
  const controller = new AbortController();
  state.snippets.set(id, { controller });
  btn.classList.add('playing');
  const label = btn.querySelector('span');
  if (label) label.textContent = '运行中…';
  out.classList.remove('hidden', 'ok', 'err');
  out.innerHTML = `<div class="sn-head"><span class="sn-status"><span class="sn-spin"></span>编译并运行</span><span>正在启动 Go 工具链…</span></div>`;
  out.scrollIntoView({ block: 'nearest' });
  try {
    const res = await api<SnippetResult>('/api/snippets/run', { method: 'POST', body: { code }, signal: controller.signal });
    if (controller.signal.aborted) return;
    out.classList.add(res.ok ? 'ok' : 'err');
    renderSnippetResult(out, res);
  } catch (err) {
    if ((err as Error).name === 'AbortError') {
      out.classList.add('hidden');
      out.innerHTML = '';
    } else {
      out.classList.add('err');
      out.innerHTML = `<div class="sn-head"><span class="sn-status">运行失败</span></div><pre class="sn-text">${escapeHtmlText((err as Error).message)}</pre>`;
    }
  } finally {
    state.snippets.delete(id);
    btn.classList.remove('playing');
    if (label) label.textContent = '运行看看';
  }
}

function renderSnippetResult(out: HTMLElement, res: SnippetResult): void {
  const status = res.ok ? '运行成功' : res.timedOut ? '运行超时' : '运行出错';
  const meta = [`退出码 ${res.exitCode}`, `耗时 ${formatDuration(res.durationMs)}`, '独立临时模块 · go run .'];
  const body = res.output.trim() ? escapeHtmlText(res.output.replace(/\s+$/, '')) : '<span style="color:#6e8aa4">（程序没有输出）</span>';
  out.innerHTML =
    `<div class="sn-head"><span class="sn-status">${status}</span><span>实际输出</span></div>` +
    `<pre class="sn-text">${body}</pre>` +
    (res.error ? `<pre class="sn-text sn-err">${escapeHtmlText(res.error)}</pre>` : '') +
    `<div class="sn-meta">${meta.join(' · ')}</div>` +
    `<button class="sn-close" title="收起运行结果" aria-label="收起运行结果"><svg><use href="#i-x"/></svg></button>`;
  out.querySelector<HTMLElement>('.sn-close')?.addEventListener('click', () => {
    out.classList.add('hidden');
    out.innerHTML = '';
  });
}

// ───────────────────────────── 编辑器与保存 ─────────────────────────────

const runtimes = new Map<string, ChapterRuntime>();

function runtimeFor(id: string): ChapterRuntime {
  let r = runtimes.get(id);
  if (!r) {
    r = { saveTimer: null, saving: false, savePromise: null };
    runtimes.set(id, r);
  }
  return r;
}

function installWorkspace(chapterId: string, files: SourceFile[]): void {
  const newStates = new Map<string, FileState>();
  for (const f of files) newStates.set(f.name, { saved: f.content, original: f.content, dirty: false });
  state.fileStates = newStates;
  restoreBreakpoints(chapterId);
  renderFileTabs();
  const preferred = newStates.has('main.go') ? 'main.go' : files[0]?.name || '';
  state.activeFile = '';
  if (preferred) selectFile(preferred, false);
  refreshOverlays();
  updateResetState();
  updateSaveStatus('', '');
}

function renderFileTabs(): void {
  els.fileTabs.replaceChildren();
  for (const name of state.fileStates.keys()) {
    const fs = state.fileStates.get(name)!;
    const b = document.createElement('button');
    const cls = name.endsWith('_test.go') ? ' test' : name.includes('/') ? ' sub' : '';
    b.className = 'file-tab' + cls + (name === state.activeFile ? ' active' : '') + (fs.dirty ? ' dirty' : '');
    b.dataset.file = name;
    b.title = name + (fs.dirty ? '（修改尚未保存）' : '');
    b.setAttribute('role', 'tab');
    b.setAttribute('aria-selected', String(name === state.activeFile));
    const base = name.split('/').pop()!;
    const prefix = name.includes('/') ? name.slice(0, name.length - base.length) : '';
    b.innerHTML =
      `<span class="ft-ico"></span><span class="dirty-dot"></span>` +
      (prefix ? `<span class="ft-dir">${escapeHtmlText(prefix)}</span>` : '') +
      `<span class="ft-name">${escapeHtmlText(base)}</span>`;
    b.addEventListener('click', () => selectFile(name, true));
    els.fileTabs.appendChild(b);
  }
}

function selectFile(name: string, focus: boolean): void {
  const fs = state.fileStates.get(name);
  if (!fs) return;
  if (state.activeFile === name && editor.getFileName() === name) {
    if (focus) editor.focus();
    return;
  }
  if (state.activeFile) editor.saveCurrentState();
  state.activeFile = name;
  editor.openFile(name, fs.saved);
  for (const b of Array.from(els.fileTabs.querySelectorAll<HTMLElement>('.file-tab'))) {
    const active = b.dataset.file === name;
    b.classList.toggle('active', active);
    b.setAttribute('aria-selected', String(active));
  }
  refreshOverlays();
  if (focus) editor.focus();
}

function onEditorChange(): void {
  const name = state.activeFile;
  const chapterId = state.chapterId;
  const fs = state.fileStates.get(name);
  if (!fs || !state.ready) return;
  const content = editor.getContent();
  const dirty = content !== fs.saved;
  if (dirty !== fs.dirty) {
    fs.dirty = dirty;
    updateTabDirty(name, dirty);
    updateResetState();
  }
  if (!dirty) return;
  const rt = runtimeFor(chapterId);
  if (rt.saveTimer !== null) window.clearTimeout(rt.saveTimer);
  rt.saveTimer = window.setTimeout(() => {
    rt.saveTimer = null;
    void flushSave(chapterId);
  }, 550);
  updateSaveStatus('saving', '编辑中…');
}

function updateTabDirty(name: string, dirty: boolean): void {
  const tab = Array.from(els.fileTabs.querySelectorAll<HTMLElement>('.file-tab')).find((t) => t.dataset.file === name);
  if (!tab) return;
  tab.classList.toggle('dirty', dirty);
  tab.title = name + (dirty ? '（修改尚未保存）' : '');
}

function updateSaveStatus(cls: string, text: string): void {
  els.saveStatus.className = 'save-status' + (cls ? ' ' + cls : '');
  els.saveStatus.textContent = text;
}

function updateResetState(): void {
  let modified = false;
  for (const fs of state.fileStates.values()) {
    if (fs.dirty || fs.saved !== fs.original) modified = true;
  }
  els.btnReset.classList.toggle('has-changes', modified);
  els.btnReset.title = modified ? '丢弃本副本的修改，恢复为原始教程代码' : '恢复为原始教程代码（当前没有修改）';
}

/**
 * Persists every file of the current chapter whose editor text differs from
 * what is on disk. Calls are serialized: a call made while a save is running
 * awaits that save and then runs one more pass so the newest keystrokes win.
 * Always resolves to true when nothing is dirty afterwards, false on failure.
 */
function flushSave(chapterId: string): Promise<boolean> {
  const rt = runtimeFor(chapterId);
  if (rt.saveTimer !== null) {
    window.clearTimeout(rt.saveTimer);
    rt.saveTimer = null;
  }
  if (chapterId !== state.chapterId || !state.ready) return Promise.resolve(true);
  editor.saveCurrentState();
  if (rt.savePromise) {
    // Chain one more pass behind the in-flight save.
    return rt.savePromise.catch(() => false).then(() => {
      if (chapterId !== state.chapterId || !state.ready) return true;
      return flushSave(chapterId);
    });
  }
  rt.saving = true;
  updateSaveStatus('saving', '保存中…');
  const run = async (): Promise<boolean> => {
    let ok = true;
    try {
      // Loop because edits can keep arriving while a request is in flight.
      for (let pass = 0; pass < 50; pass++) {
        if (chapterId !== state.chapterId) break;
        editor.saveCurrentState();
        const jobs: { name: string; content: string; fs: FileState }[] = [];
        for (const [name, fs] of state.fileStates) {
          // Files that were never opened in the editor have no in-memory
          // draft: their disk copy is authoritative and must not be touched.
          const content = editor.contentFor(name);
          if (content === null) continue;
          if (content !== fs.saved) jobs.push({ name, content, fs });
          else if (fs.dirty) {
            fs.dirty = false;
            updateTabDirty(name, false);
          }
        }
        if (jobs.length === 0) break;
        for (const job of jobs) {
          await putFile(chapterId, job.name, job.content);
          if (job.fs !== state.fileStates.get(job.name)) continue;
          job.fs.saved = job.content;
          job.fs.dirty = editor.contentFor(job.name) !== job.content;
          updateTabDirty(job.name, job.fs.dirty);
          updateResetState();
        }
      }
    } catch (err) {
      ok = false;
      if (state.chapterId === chapterId) {
        for (const [name, fs] of state.fileStates) {
          const content = editor.contentFor(name);
          fs.dirty = content !== null && content !== fs.saved;
          updateTabDirty(name, fs.dirty);
        }
        updateSaveStatus('error', '保存失败');
        toast('保存失败：' + (err as Error).message, 'err');
      }
      return false;
    }
    if (state.chapterId === chapterId) {
      const stillDirty = [...state.fileStates.values()].some((f) => f.dirty);
      if (stillDirty) {
        updateSaveStatus('saving', '编辑中…');
      } else {
        updateSaveStatus('saved', '已保存');
        window.setTimeout(() => {
          if (els.saveStatus.textContent === '已保存') updateSaveStatus('', '');
        }, 2200);
      }
      updateResetState();
    }
    return ok;
  };
  rt.savePromise = run().finally(() => {
    rt.saving = false;
    rt.savePromise = null;
  });
  return rt.savePromise;
}

/** Saves pending edits and resolves to true when nothing is left dirty. */
async function ensureSaved(): Promise<boolean> {
  const id = state.chapterId;
  const rt = runtimeFor(id);
  if (rt.saveTimer !== null) {
    window.clearTimeout(rt.saveTimer);
    rt.saveTimer = null;
  }
  let ok = await flushSave(id).catch(() => false);
  // flushSave re-enters behind any in-flight save; one more pass covers edits
  // typed between its response and this continuation.
  if (state.chapterId === id && [editorTextDirty()].some(Boolean)) {
    ok = await flushSave(id).catch(() => false);
  }
  return ok && !editorTextDirty();
}

function editorTextDirty(): boolean {
  for (const [name, fs] of state.fileStates) {
    const content = editor.contentFor(name);
    if (content !== null && content !== fs.saved) return true;
  }
  return false;
}

editor = new CodeEditor($('editor'), {
  onChange: () => onEditorChange(),
  onToggleBreakpoint: (line) => void toggleBreakpoint(line),
});
terminal = new TerminalView(els.terminal, els.terminalEmpty);

// ───────────────────────────── SSE 事件流 ─────────────────────────────

function connectEvents(chapterId: string): void {
  if (state.sse) state.sse.close();
  state.sseChapter = chapterId;
  const es = new EventSource(chapterUrl(chapterId, 'events'));
  state.sse = es;
  const current = () => state.chapterId === chapterId && state.sseChapter === chapterId && state.ready;

  es.addEventListener('hello', () => {
    if (!current()) return;
    // Sync on every (re)connect: a debug session may still be alive from an
    // earlier visit to this chapter, or a job may have finished while away.
    state.sseEverOpen = true;
    void syncDebugOnConnect(chapterId);
  });
  es.addEventListener('run:started', (ev) => {
    if (!current()) return;
    const run = JSON.parse((ev as MessageEvent).data) as Run;
    onRunStarted(run);
  });
  es.addEventListener('run:output', (ev) => {
    if (!current()) return;
    const p = JSON.parse((ev as MessageEvent).data) as { runId: string; text: string };
    if (p.runId !== state.watchedRunId) return;
    state.runOutputLen += new TextEncoder().encode(p.text).length;
    terminal.write(p.text, 'stdout');
    terminal.scrollToBottom();
  });
  es.addEventListener('run:done', (ev) => {
    if (!current()) return;
    const run = JSON.parse((ev as MessageEvent).data) as Run;
    if (run.id !== state.watchedRunId) return;
    onRunFinished(run);
  });
  es.addEventListener('debug:state', (ev) => {
    if (!current()) return;
    onDebugState(JSON.parse((ev as MessageEvent).data) as DebugSnapshot);
  });
  es.addEventListener('debug:output', (ev) => {
    if (!current()) return;
    const p = JSON.parse((ev as MessageEvent).data) as { text: string; category?: string };
    if (state.activeRun?.status === 'running') return; // a normal run owns the terminal
    terminal.write(p.text, p.category === 'stderr' ? 'stderr' : 'stdout');
    terminal.scrollToBottom();
  });
  es.addEventListener('debug:notice', (ev) => {
    if (!current()) return;
    const p = JSON.parse((ev as MessageEvent).data) as { message: string; level?: string };
    if (p.level === 'error') showBanner(p.message, 'error');
    else toast(p.message, 'warn');
  });
  es.addEventListener('debug:build', (ev) => {
    if (!current()) return;
    const p = JSON.parse((ev as MessageEvent).data) as { status: string; output: string; durationMs: number };
    if (p.status === 'success') {
      terminal.sys(`✓ 调试版本编译成功（${formatDuration(p.durationMs)}），正在附加 Delve 调试器…`, 'ok');
    } else {
      terminal.breakOutput();
      terminal.sys(`✗ 调试构建失败（${formatDuration(p.durationMs)}）`, 'err');
      if (p.output) terminal.write(p.output.endsWith('\n') ? p.output : p.output + '\n', 'stderr');
    }
  });
  es.addEventListener('debug:breakpoints', (ev) => {
    if (!current()) return;
    const p = JSON.parse((ev as MessageEvent).data) as { file: string; report: BreakpointReport };
    applyDebugReport(p.file, p.report);
  });
}

async function syncDebugOnConnect(chapterId: string): Promise<void> {
  try {
    const res = await api<{ debug: DebugSnapshot }>(chapterUrl(chapterId, 'debug'));
    if (state.chapterId !== chapterId) return;
    if (state.debug.active !== res.debug.active || (res.debug.active && res.debug.runMs !== state.debug.runMs)) {
      onDebugState(res.debug);
    }
  } catch {
    /* the stream may still be reconnecting */
  }
}

// ───────────────────────────── 运行 / 测试 / vet ─────────────────────────────

function resetTerminalUI(): void {
  state.activeRun = null;
  state.watchedRunId = '';
  state.runOutputLen = 0;
  state.runHadEcho = false;
  terminal.clear();
  setPill('idle', '就绪', '');
  syncRunButtons();
}

function setPill(cls: string, text: string, time: string): void {
  els.runPill.className = 'run-pill ' + cls;
  els.runPill.textContent = text;
  els.runTime.textContent = time;
}

function runDisplayName(kind: Run['kind']): string {
  switch (kind) {
    case 'run': return '示例';
    case 'test': return '测试';
    case 'vet': return 'go vet';
    default: return '调试';
  }
}

function onRunStarted(run: Run): void {
  if (state.watchedRunId === run.id) {
    // Already announced: either by the POST response or by the event stream.
    // Simply keep the snapshot fresh; clearing again could wipe first bytes.
    state.activeRun = run;
    syncRunButtons();
    return;
  }
  state.activeRun = run;
  state.watchedRunId = run.id;
  state.runOutputLen = 0;
  state.runHadEcho = false;
  terminal.clear();
  terminal.echo('go', run.args, true);
  state.runHadEcho = true;
  setPill('running', `${runDisplayName(run.kind)}${run.kind === 'vet' ? '' : '运行'}中…`, '');
  if (state.activePanel !== 'terminal') setPanelTab('terminal');
  syncRunButtons();
}

function onRunFinished(run: Run): void {
  state.activeRun = run;
  syncRunButtons();
  const dur = formatDuration(run.durationMs || 0);
  // A debug session shares the terminal; keep its banner unfocused.
  terminal.breakOutput();
  if (run.status === 'success') {
    const what = run.kind === 'test' ? '全部测试通过' : run.kind === 'vet' ? '静态检查通过，没有发现问题' : '程序正常退出（退出码 0）';
    terminal.sys(`✓ ${what} · 耗时 ${dur}`, 'ok');
    if (run.kind === 'test') setPill('success', '测试通过', dur);
    else if (run.kind === 'vet') setPill('success', '检查通过', dur);
    else setPill('success', '运行成功', dur);
    if (run.kind === 'test') toast('测试全部通过 ✓', 'ok');
    if (run.kind === 'vet') toast('go vet 没有发现问题 ✓', 'ok');
  } else if (run.status === 'stopped') {
    terminal.sys(`■ 已停止运行（进程及其子进程已终止） · 耗时 ${dur}`);
    setPill('stopped', '已停止', dur);
  } else if (run.status === 'timeout') {
    terminal.sys(`⏱ 运行超过 30 秒已自动终止（可能有死循环或阻塞的操作） · 耗时 ${dur}`, 'err');
    setPill('timeout', '运行超时', dur);
  } else {
    const what = run.kind === 'test' ? '测试未通过' : run.kind === 'vet' ? 'go vet 发现了问题' : '程序以非零退出码结束';
    terminal.sys(`✗ ${what}（退出码 ${run.exitCode}） · 耗时 ${dur}`, 'err');
    setPill('failed', run.kind === 'run' ? '运行失败' : run.kind === 'test' ? '测试失败' : '检查未通过', dur);
  }
  if (run.truncated) terminal.sys('… 输出超过 1 MB，超出部分已省略。', '');
  terminal.scrollToBottom();
}

async function startAction(kind: 'run' | 'test' | 'vet'): Promise<void> {
  if (!state.ready) return;
  // Clicking the run button while something is running stops it instead.
  if (kind === 'run' && state.activeRun?.status === 'running') {
    await stopRun();
    return;
  }
  const chapterId = state.chapterId;
  if (kind === 'test' && state.debug.active) {
    // The server ends the debug session when a normal job starts.
  }
  const saved = await ensureSaved();
  if (chapterId !== state.chapterId) return;
  if (!saved) {
    toast('还有修改没能保存成功，无法运行。请检查本地服务后重试。', 'err');
    return;
  }
  if (kind === 'vet' && els.args.value.trim()) {
    toast('go vet 不需要额外参数，已忽略参数栏内容', '');
  }
  const args = kind === 'vet' ? '' : els.args.value.trim();
  try {
    const res = await api<{ run: Run }>(chapterUrl(chapterId, 'run'), { method: 'POST', body: { action: kind, args } });
    if (chapterId !== state.chapterId) return;
    // The SSE stream will normally announce the run first; if this response
    // wins the race, drive the UI from here so there is no visible delay.
    if (state.watchedRunId !== res.run.id) {
      onRunStarted(res.run);
    }
  } catch (err) {
    if (chapterId !== state.chapterId) return;
    if (!state.activeRun || state.activeRun.status !== 'running') {
      terminal.sys('✗ ' + (err as Error).message, 'err');
      setPill('failed', '启动失败', '');
    }
    toast((err as Error).message, 'err');
  }
}

async function stopRun(): Promise<void> {
  try {
    await api(chapterUrl(state.chapterId, 'stop'), { method: 'POST', body: {} });
  } catch (err) {
    toast((err as Error).message, 'err');
  }
}

function syncRunButtons(): void {
  const running = state.activeRun?.status === 'running';
  const label = els.btnRun.querySelector('span')!;
  label.textContent = running ? '停止' : '运行';
  els.btnRun.querySelector('use')!.setAttribute('href', running ? '#i-stop' : '#i-play');
  els.btnRun.title = running ? '停止正在运行的程序' : '运行当前副本 (go run .)';
  els.btnRun.classList.toggle('stop', running);
  els.btnTest.disabled = running;
  els.btnVet.disabled = running;
  els.btnVet.title = '静态检查 (go vet ./...)';
  els.btnDebug.title = state.debug.active && state.debug.status === 'running' ? '程序正在运行：点击让程序跑到下一个断点' : state.health?.debug.available === false ? '调试不可用：' + (state.health?.debug.message || '缺少 Delve') : '启动调试会话：先设置断点，再点这里';
}

async function formatFiles(): Promise<void> {
  if (!state.ready) return;
  const chapterId = state.chapterId;
  if (!(await ensureSaved())) {
    toast('还有修改没能保存，暂时无法格式化', 'err');
    return;
  }
  if (chapterId !== state.chapterId) return;
  try {
    const res = await api<{ changed: string[]; files: SourceFile[] }>(chapterUrl(chapterId, 'format'), { method: 'POST', body: {} });
    if (chapterId !== state.chapterId) return;
    if (res.changed.length === 0) {
      toast('代码已经符合 gofmt 风格，无需调整', 'ok');
      return;
    }
    for (const f of res.files) {
      const fs = state.fileStates.get(f.name);
      if (!fs) continue;
      const live = editor.contentFor(f.name);
      if (live !== null && live !== f.content) editor.setCachedContent(f.name, f.content);
      fs.saved = f.content;
      fs.dirty = false;
      updateTabDirty(f.name, false);
    }
    // The server may have stopped a debug session as part of formatting.
    await syncDebugOnConnect(chapterId);
    updateResetState();
    updateSaveStatus('saved', '已用 gofmt 格式化');
    window.setTimeout(() => {
      if (els.saveStatus.textContent === '已用 gofmt 格式化') updateSaveStatus('', '');
    }, 2400);
    toast(`已用 gofmt 格式化：${res.changed.join('、')}`, 'ok');
  } catch (err) {
    toast((err as Error).message, 'err');
  }
}

async function resetWorkspace(): Promise<void> {
  if (!state.ready) return;
  const chapterId = state.chapterId;
  let modified = false;
  for (const fs of state.fileStates.values()) if (fs.dirty || fs.saved !== fs.original) modified = true;
  if (modified || state.activeRun?.status === 'running' || state.debug.active) {
    const ok = window.confirm('确定要把本章重置为原始教程代码吗？\n\n你在本副本里的所有修改都会丢失（原始教程文件不受影响）。正在运行的程序或调试会话会被停止。');
    if (!ok) return;
  }
  const rt = runtimeFor(chapterId);
  if (rt.saveTimer !== null) {
    window.clearTimeout(rt.saveTimer);
    rt.saveTimer = null;
  }
  // Let an in-flight save finish so it cannot overwrite the reset afterwards.
  if (rt.savePromise) await rt.savePromise.catch(() => false);
  if (chapterId !== state.chapterId) return;
  try {
    const res = await api<{ files: SourceFile[] }>(chapterUrl(chapterId, 'reset'), { method: 'POST', body: {} });
    if (chapterId !== state.chapterId) return;
    editor.resetAll();
    state.breakpoints = new Map();
    state.verified = new Map();
    state.unbound = new Map();
    registeredFiles.clear();
    state.hitLine = null;
    state.debug = { active: false };
    persistBreakpoints(chapterId);
    installWorkspace(chapterId, res.files);
    hideBanner();
    clearDebugPanel();
    setDebugButtons();
    // The reset API stops the chapter's jobs too; reflect that immediately.
    state.activeRun = null;
    state.watchedRunId = '';
    terminal.clear();
    setPill('idle', '已恢复原始代码', '');
    syncRunButtons();
    toast('已恢复为原始教程代码', 'ok');
  } catch (err) {
    toast((err as Error).message, 'err');
  }
}

// ───────────────────────────── 断点与行标记 ─────────────────────────────

function bpStorageKey(chapterId: string): string {
  return `golearn.bp.${chapterId}`;
}

function restoreBreakpoints(chapterId: string): void {
  try {
    const raw = localStorage.getItem(bpStorageKey(chapterId));
    if (!raw) return;
    const data = JSON.parse(raw) as Record<string, unknown>;
    for (const [file, lines] of Object.entries(data)) {
      if (!state.fileStates.has(file) || !Array.isArray(lines)) continue;
      const clean = lines.filter((n): n is number => Number.isInteger(n) && n > 0).sort((a, b) => a - b);
      if (clean.length) state.breakpoints.set(file, clean);
    }
  } catch {
    /* corrupted local storage is ignored */
  }
}

function persistBreakpoints(chapterId: string): void {
  try {
    const obj: Record<string, number[]> = {};
    for (const [file, lines] of state.breakpoints) if (lines.length) obj[file] = lines;
    if (Object.keys(obj).length) localStorage.setItem(bpStorageKey(chapterId), JSON.stringify(obj));
    else localStorage.removeItem(bpStorageKey(chapterId));
  } catch {
    /* storage may be unavailable; breakpoints still work for this page */
  }
}

function debugLive(): boolean {
  const s = state.debug.status;
  return state.debug.active && (s === 'running' || s === 'stopped' || s === 'building' || s === 'launching');
}

async function toggleBreakpoint(line: number, file = state.activeFile): Promise<void> {
  const fs = state.fileStates.get(file);
  if (!fs || !file) return;
  const live = editor.contentFor(file);
  if (live === null) return;
  const text = live.split('\n')[line - 1] ?? '';
  const trimmed = text.trim();
  if (state.debug.status === 'stopped') {
    toast('程序正暂停在断点处：请先继续运行或停止调试，再修改断点', 'warn');
    return;
  }
  if (!trimmed) {
    toast('空行不能设置断点：请在可执行的代码行行号前点击', 'warn');
    return;
  }
  if (trimmed.startsWith('//') || trimmed.startsWith('/*') || trimmed.startsWith('*')) {
    toast('注释不会被执行，断点无法停在这里', 'warn');
    return;
  }
  const set = new Set(state.breakpoints.get(file) || []);
  const adding = !set.has(line);
  if (adding) set.add(line);
  else {
    set.delete(line);
    state.verified.delete(file);
    state.unbound.delete(file);
  }
  const sorted = [...set].sort((a, b) => a - b);
  if (sorted.length) state.breakpoints.set(file, sorted);
  else state.breakpoints.delete(file);
  persistBreakpoints(state.chapterId);
  refreshOverlays();
  if (!debugLive()) return;
  // Push to the live session; Delve reports which lines are actually bound.
  try {
    const report = await api<BreakpointReport>(chapterUrl(state.chapterId, 'debug/breakpoints'), { method: 'PUT', body: { file, lines: sorted } });
    if (state.debug.status === 'running' || state.debug.status === 'building') {
      applyDebugReport(file, report);
    } else if (adding) {
      // Changes requested while stopped are applied by Delve on resume; show
      // the learner's intent immediately and reconcile on the next stop.
      state.verified.set(file, sorted);
      state.unbound.delete(file);
      refreshOverlays();
    }
  } catch (err) {
    toast('更新调试器断点失败：' + (err as Error).message, 'warn');
  }
}

function applyDebugReport(file: string, report: BreakpointReport): void {
  registeredFiles.add(file);
  state.verified.set(file, report.verified);
  if (report.unbound.length) state.unbound.set(file, report.unbound);
  else state.unbound.delete(file);
  refreshOverlays();
  if (report.unbound.length > 0) {
    toast(`${file} 第 ${report.unbound.join('、')} 行无法停靠（可能是声明、注释或纯括号行），已用橙色标出；删掉该行换一个可执行语句即可`, 'warn');
  }
}

const registeredFiles = new Set<string>();

/** Recomputes the editor overlays from breakpoints + live debug state. */
function refreshOverlays(): void {
  if (!state.ready) return;
  const live = debugLive();
  // Any file that Delve reported on this session is authoritative; for files
  // the learner marked but never reported, show their requested lines.
  for (const name of state.fileStates.keys()) {
    const requested = state.breakpoints.get(name) || [];
    let set = requested;
    let unbound: number[] = [];
    if (live) {
      if (registeredFiles.has(name)) set = state.verified.get(name) || [];
      unbound = state.unbound.get(name) || [];
    } else {
      registeredFiles.clear();
    }
    const hit = state.hitLine && state.hitLine.file === name ? state.hitLine.line : null;
    editor.setOverlay(name, { set, unbound, hit });
  }
  updateDebugBadge();
}

function updateDebugBadge(): void {
  const badge = els.debugTabBadge;
  const stopped = state.debug.active && state.debug.status === 'stopped';
  if (stopped) {
    badge.classList.remove('hidden');
    badge.classList.add('paused');
    badge.textContent = '已暂停';
    badge.title = '程序已暂停，可查看变量和调用栈';
    return;
  }
  badge.classList.remove('paused');
  const count = [...state.breakpoints.values()].reduce((n, a) => n + a.length, 0);
  if (count > 0) {
    badge.classList.remove('hidden');
    badge.textContent = String(count);
    badge.title = `${count} 个断点`;
  } else {
    badge.classList.add('hidden');
  }
}

// ───────────────────────────── 调试会话 ─────────────────────────────

function showBanner(text: string, tone: 'error' | 'warn' | 'info' | 'success'): void {
  els.debugBanner.className = 'debug-banner ' + tone;
  const lines = text.split('\n');
  const head = escapeHtmlText(lines[0]);
  const rest = lines.slice(1).join('\n').trim();
  els.debugBanner.innerHTML =
    `<span class="db-text"><span class="db-line">${head}</span>` +
    (rest ? `<span class="db-detail">${escapeHtmlText(rest)}</span>` : '') +
    `</span><button class="db-close" aria-label="关闭提示"><svg><use href="#i-x"/></svg></button>`;
  els.debugBanner.classList.remove('hidden');
  els.debugBanner.querySelector('.db-close')?.addEventListener('click', hideBanner);
}

function hideBanner(): void {
  els.debugBanner.classList.add('hidden');
  els.debugBanner.innerHTML = '';
}

function setDebugButtons(): void {
  const d = state.debug;
  const active = d.active;
  const stopped = active && d.status === 'stopped';
  const running = active && d.status === 'running';
  els.debugControls.classList.toggle('hidden', !active);
  els.btnContinue.disabled = !stopped;
  els.btnPause.disabled = !running;
  els.btnStepOver.disabled = !stopped;
  els.btnStepIn.disabled = !stopped;
  els.btnStepOut.disabled = !stopped;
  els.btnDebugStop.disabled = !active;
  const dbg = els.btnDebug;
  dbg.classList.toggle('running', active && d.status !== 'error' && d.status !== 'exited');
  dbg.classList.toggle('stopped', active && d.status === 'stopped');
  dbg.classList.toggle('error', d.status === 'error');
  const label = dbg.querySelector('span')!;
  if (!active) {
    label.textContent = '调试';
    dbg.disabled = false;
  } else switch (d.status) {
    case 'building': label.textContent = '构建中…'; dbg.disabled = true; break;
    case 'launching': label.textContent = '启动中…'; dbg.disabled = true; break;
    case 'running': label.textContent = '运行中…'; dbg.disabled = true; break;
    case 'stopped': label.textContent = '继续'; dbg.disabled = false; break;
    case 'exited': label.textContent = '重新调试'; dbg.disabled = false; break;
    case 'error': label.textContent = '重试'; dbg.disabled = false; break;
  }
  // Publish the overlay hook for the first run as well as later refreshes.
  updateDebugBadge();
  syncRunButtons();
  if (state.ready) refreshOverlays();
}

let debugStartPending = false;

async function startDebug(): Promise<void> {
  if (!state.ready || debugStartPending) return;
  const d = state.debug;
  if (d.active && d.status === 'stopped') {
    // The toolbar button acts as "continue to next breakpoint" while paused.
    await debugCommand('continue');
    return;
  }
  if (d.active && d.status === 'running') return; // wait for a breakpoint, or use 暂停
  if (!state.health?.debug.available) {
    showBanner('调试不可用：' + (state.health?.debug.message || '未找到 Delve 调试器'), 'error');
    return;
  }
  if (state.activeRun?.status === 'running') {
    toast('请先等当前运行结束，或点击「停止」', 'warn');
    return;
  }
  const chapterId = state.chapterId;
  debugStartPending = true;
  try {
    if (!(await ensureSaved())) {
      toast('还有修改没能保存，无法启动调试', 'err');
      return;
    }
    if (chapterId !== state.chapterId) return;
    setPanelTab('terminal');
    resetTerminalOnly();
    registeredFiles.clear();
    state.hitLine = null;
    state.verified.clear();
    state.unbound.clear();
    hideBanner();
    terminal.sys('🐞 调试构建：go build -gcflags "all=-N -l" -o golearn_debug.exe .', '');
    const breakpoints: Record<string, number[]> = {};
    for (const [file, lines] of state.breakpoints) if (lines.length) breakpoints[file] = lines;
    const res = await api<{ debug: DebugSnapshot }>(chapterUrl(chapterId, 'debug/start'), {
      method: 'POST',
      body: {
        file: state.activeFile || 'main.go',
        lines: state.breakpoints.get(state.activeFile || 'main.go') || [],
        breakpoints,
        args: els.args.value.trim(),
      },
    });
    if (chapterId !== state.chapterId) return;
    onDebugState(res.debug);
  } catch (err) {
    if (chapterId !== state.chapterId) return;
    showBanner((err as Error).message, 'error');
    terminal.sys('✗ ' + (err as Error).message, 'err');
    toast((err as Error).message, 'err');
  } finally {
    debugStartPending = false;
  }
}

function resetTerminalOnly(): void {
  terminal.clear();
  state.activeRun = null;
  state.watchedRunId = '';
  syncRunButtons();
}

async function debugCommand(mode: 'continue' | 'pause' | 'next' | 'stepIn' | 'stepOut'): Promise<void> {
  if (!state.debug.active) return;
  try {
    await api(chapterUrl(state.chapterId, 'debug/command'), { method: 'POST', body: { command: mode } });
  } catch (err) {
    toast((err as Error).message, 'err');
  }
}

async function stopDebug(): Promise<void> {
  if (!state.debug.active) return;
  try {
    await api(chapterUrl(state.chapterId, 'debug/stop'), { method: 'POST', body: {} });
  } catch (err) {
    toast((err as Error).message, 'err');
  }
  onDebugState({ active: false });
}

function onDebugState(d: DebugSnapshot): void {
  if (!d.active) {
    const was = state.debug.active;
    const replacing = debugStartPending;
    state.debug = { active: false };
    state.hitLine = null;
    state.verified.clear();
    state.unbound.clear();
    registeredFiles.clear();
    refreshOverlays();
    if (was && !replacing) {
      terminal.breakOutput();
      terminal.sys('■ 调试会话已结束', '');
    }
    hideBanner();
    clearDebugPanel();
    setDebugButtons();
    return;
  }
  const prevStatus = state.debug.status;
  const sameSession = !!d.sessionId && d.sessionId === state.debug.sessionId;
  const prevActiveFrame = state.debug.activeFrame ?? 0;
  state.debug = d;
  switch (d.status) {
    case 'building': {
      setDebugButtons();
      if (prevStatus !== 'building' || !sameSession) {
        setPanelTab('terminal');
        clearDebugPanel();
        showBanner('正在编译调试版本并附加 Delve 调试器…', 'info');
      }
      break;
    }
    case 'launching': {
      // Delve is still starting the process in a stopped-at-entry state. Do
      // NOT touch the paused line / highlight here: a brand-new session is
      // still showing the overlays of the previous one until the debuggee
      // actually runs and stops somewhere.
      setDebugButtons();
      if (!sameSession) {
        state.hitLine = null;
        state.verified.clear();
        state.unbound.clear();
        registeredFiles.clear();
        terminal.clear();
        terminal.sys('🐞 调试构建：go build -gcflags "all=-N -l" .', '');
        showBanner('调试版本编译成功，Delve 正在启动程序并设置断点…', 'info');
        setPanelTab('terminal');
        clearDebugPanel();
      }
      refreshOverlays();
      break;
    }
    case 'running': {
      // First "running" snapshot of a new session: clear the stale paused
      // line left over from any previous debug session before anything else.
      if (!sameSession) {
        state.hitLine = null;
        state.debugHitKey = '';
      }
      refreshOverlays();
      if (prevStatus === 'stopped') {
        terminal.breakOutput();
        terminal.sys('▶ 继续运行…');
      } else if (prevStatus === 'building' || prevStatus === 'launching' || prevStatus === undefined || !sameSession) {
        terminal.breakOutput();
        terminal.sys(`● Delve 已附加，程序开始运行${[...state.breakpoints.values()].some((a) => a.length) ? '，等待命中断点…' : '（尚未设置断点：程序会直接运行到结束。可在行号左侧点击设置断点后重新调试）'}`, '');
      }
      hideBanner();
      clearDebugPanel();
      if (state.activePanel === 'debug') renderDebugPanel();
      setDebugButtons();
      void prevActiveFrame;
      break;
    }
    case 'stopped': {
      // The "top" frame for presentation: normally frame 0, but a manual
      // pause often lands inside runtime.gopark / time.Sleep. In that case
      // use the innermost frame of the learner's own code, which is what the
      // variables belong to and where the editor highlight should jump.
      const all = d.frames || [];
      const top = all[d.activeFrame ?? 0] || all[0];
      const inRuntime = top && top !== all[0];
      if (top && top.file && top.line) {
        state.hitLine = { file: top.file, line: top.line };
        void revealInEditor(top.file, top.line);
      }
      refreshOverlays();
      const key = `${top?.file}:${top?.line}:${d.runMs}`;
      if (state.debugHitKey !== key) {
        state.debugHitKey = key;
        const reason = d.stopReason === 'breakpoint' ? '命中断点' : d.stopReason === 'step' ? '单步完成' : d.stopReason === 'pause' ? '已暂停' : '程序暂停';
        const where = top ? `${top.file}:${top.line}  ·  ${top.name}` : '未知位置';
        const extra = inRuntime && top ? '（暂停时程序正在标准库中等待，已定位到你代码里的调用处）' : '';
        terminal.breakOutput();
        terminal.sys(`● ${reason} — ${where}${extra}`, '');
      }
      if (top) {
        const reasonTxt = d.stopReason === 'step' ? '单步完成' : d.stopReason === 'pause' ? '已暂停' : '程序已暂停';
        const where = inRuntime ? `${top.name}  （${top.file || '?'}:${top.line}，标准库调用栈已略过）` : `${top.name}  （${top.file || '?'}:${top.line}）`;
        showBanner(`${reasonTxt}：${where}\n在下方「变量与调用栈」查看局部变量；用「跳过 / 进入 / 跳出」单步执行，或「继续」运行到下一个断点。`, 'success');
      }
      renderDebugPanel();
      setDebugButtons();
      // Bring the variables panel into view automatically (one click less).
      if (state.activePanel !== 'debug') setPanelTab('debug');
      break;
    }
    case 'exited': {
      const wasStopped = prevStatus === 'stopped';
      state.hitLine = null;
      state.verified.clear();
      state.unbound.clear();
      registeredFiles.clear();
      refreshOverlays();
      terminal.breakOutput();
      const code = d.exitCode ?? 0;
      const ms = d.runMs !== undefined ? ` · 运行 ${formatDuration(d.runMs)}` : '';
      if (code === 0) {
        terminal.sys(`✓ 程序正常退出（退出码 0）${ms}`, 'ok');
        showBanner(`调试运行结束：程序正常退出。\n已设置的断点仍然保留；修改变量初值后再次点击「重新调试」即可重新开始。`, 'success');
      } else {
        const panicked = code === 2 || /panic:/.test(awaitTerminalText());
        const hint = panicked
          ? '退出码 2 常见于未恢复的 panic；详细堆栈见上方终端输出。'
          : wasStopped
            ? '程序是在断点单步之后退出到这个结果的；这里是程序自身的逻辑输出，不是调试器的错误。'
            : '程序没有停在任何断点或单步位置（或命中断点后继续运行）就结束了；退出码非零来自程序本身。';
        terminal.sys(`✗ 程序退出（退出码 ${code}）${ms} · ${hint}`, 'err');
        showBanner(`程序以退出码 ${code} 结束。\n${hint} 再次点击「重新调试」会以你最新的代码重新编译。`, panicked ? 'warn' : 'info');
      }
      renderDebugPanel();
      setDebugButtons();
      break;
    }
    case 'error': {
      state.hitLine = null;
      refreshOverlays();
      showBanner((d.error || '调试启动失败') + (d.buildOutput ? '\n' + firstLines(d.buildOutput, 8) : ''), 'error');
      if (d.buildOutput && prevStatus !== 'error') {
        terminal.breakOutput();
        terminal.sys('✗ 调试启动失败', 'err');
      }
      renderDebugPanel();
      setDebugButtons();
      break;
    }
  }
}

function firstLines(text: string, n: number): string {
  const lines = text.trim().split('\n');
  return lines.slice(0, n).join('\n') + (lines.length > n ? '\n…' : '');
}

/** Plain text of what the terminal is currently showing. */
function awaitTerminalText(): string {
  return (els.terminal.textContent || '').slice(-20000);
}

function clearDebugPanel(): void {
  els.panelDebug.innerHTML = '';
}

async function revealInEditor(file: string, line: number): Promise<void> {
  if (!state.fileStates.has(file)) return;
  if (state.activeFile !== file) selectFile(file, false);
  if (isNarrow()) setMobileView('code');
  editor.revealLine(line);
}

function renderDebugPanel(): void {
  const d = state.debug;
  const panel = els.panelDebug;
  if (!d.active) {
    panel.innerHTML = '';
    return;
  }
  const status = d.status || '';
  if (status !== 'stopped') {
    let text: string;
    switch (status) {
      case 'building': text = '正在编译调试版本（-gcflags "all=-N -l"），编译完成后自动附加调试器…'; break;
      case 'launching': text = '正在启动调试进程并安装断点…'; break;
      case 'running': text = '程序运行中。停在断点后这里会显示局部变量和调用栈；也可以点击工具栏的「暂停」。'; break;
      case 'exited': text = `本次调试已结束（退出码 ${d.exitCode ?? 0}）。断点仍然保留，点击「重新调试」再次开始。`; break;
      case 'error': text = '调试启动失败，错误详情显示在编辑器上方和终端里。'; break;
      default: text = '准备中…';
    }
    panel.innerHTML = `<div class="dbg-summary ${escapeHtmlText(status)}"><span class="dot"></span><span>${escapeHtmlText(text)}</span></div>`;
    return;
  }
  const frames = d.frames || [];
  const locals = d.locals || [];
  const active = Math.min(d.activeFrame ?? 0, Math.max(0, frames.length - 1));
  const top = frames[active];
  const skippedRuntime = active > 0;
  const html: string[] = [];
  html.push(`<div class="dbg-summary stopped"><span class="dot"></span><span>已暂停${top ? ` · <b>${escapeHtmlText(top.name)}</b>${top.file ? ` · ${escapeHtmlText(top.file)}:${top.line}` : ''}` : ''}</span><span class="dbg-tip">提示：修改代码后需重新调试才生效</span></div>`);
  html.push(`<div class="dbg-grid">`);
  // Call stack
  html.push(`<div class="dbg-col"><h4>调用栈 <span class="cnt">${frames.length} 层</span></h4>`);
  if (frames.length === 0) html.push(`<div class="dbg-empty">没有可用的栈帧。</div>`);
  if (skippedRuntime) {
    html.push(`<div class="dbg-hint" style="margin:0 0 6px">暂停时线程停在标准库 / 运行时里（<code style="font-family:var(--mono);font-size:11.5px">${escapeHtmlText(frames[0].name)}</code>），已为你定位到自己的代码；局部变量属于选中的栈帧。</div>`);
  }
  frames.forEach((f, i) => {
    const loc = f.file ? `${f.file}:${f.line}` : `位置 ${f.line}`;
    const isActive = i === active;
    const tag = isActive ? `<span class="cur">${skippedRuntime ? '你的代码' : '当前'}</span>` : '';
    html.push(`<div class="frame-item${isActive ? ' active' : ''}${f.isUser ? '' : ' sys'}" title="${escapeHtmlText(f.name + ' @ ' + loc)}">${tag}<span class="fn">${escapeHtmlText(f.name)}</span><span class="fl">${escapeHtmlText(loc)}</span></div>`);
  });
  html.push(`</div>`);
  // Locals
  html.push(`<div class="dbg-col"><h4>局部变量 <span class="cnt">${locals.length} 个${top ? ` · ${escapeHtmlText(top.name)}` : ''}</span></h4>`);
  if (locals.length === 0) {
    html.push(`<div class="dbg-empty">当前栈帧没有已赋值的局部变量。断点若停在赋值语句之前，单步一次（<span class="dbg-kbd">F10</span>）后再看；也可能是作用域里确实没有局部变量（例如只在 <code>main</code> 调用了函数）。</div>`);
  } else {
    html.push(`<table class="var-table">`);
    for (const v of locals) html.push(renderVarRow(v, 0));
    html.push(`</table><div class="dbg-hint">▸ 可展开查看切片 / 结构体 / map 的元素。变量值反映暂停那一刻的状态。</div>`);
  }
  html.push(`</div></div>`);
  panel.innerHTML = html.join('');
  for (const exp of Array.from(panel.querySelectorAll<HTMLElement>('.vexp'))) {
    exp.addEventListener('click', () => void toggleVariable(exp));
  }
}

function renderVarRow(v: Variable, depth: number): string {
  const expandable = v.children > 0;
  const indent = depth > 0 ? ` style="padding-left:${8 + depth * 16}px"` : '';
  return (
    `<tr class="var-row${depth > 0 ? ' child' : ''}">` +
    `<td class="vname"${indent}>` +
    (expandable ? `<span class="vexp" role="button" tabindex="0" data-ref="${v.children}">▸</span>` : `<span class="vexp-space"></span>`) +
    `<span class="vn">${escapeHtmlText(v.name)}</span></td>` +
    `<td class="vval"><span class="vv">${escapeHtmlText(v.value)}</span>${v.type ? `<span class="vtype">${escapeHtmlText(v.type)}</span>` : ''}</td></tr>`
  );
}

async function toggleVariable(exp: HTMLElement): Promise<void> {
  if (exp.dataset.busy === '1') return;
  const tr = exp.closest<HTMLElement>('tr')!;
  if (exp.classList.contains('open')) {
    exp.classList.remove('open');
    // Remove all following rows deeper than this one.
    let depth = Number(tr.dataset.depth || '0');
    let next = tr.nextElementSibling as HTMLElement | null;
    while (next && Number(next.dataset.depth || '0') > depth) {
      const toRemove = next;
      next = next.nextElementSibling as HTMLElement | null;
      toRemove.remove();
    }
    return;
  }
  const ref = Number(exp.dataset.ref);
  if (!ref) return;
  exp.dataset.busy = '1';
  try {
    const res = await api<{ variables: Variable[] }>(chapterUrl(state.chapterId, 'debug/variables'), { method: 'POST', body: { ref } });
    if (state.debug.status !== 'stopped') return;
    exp.classList.add('open');
    const depth = Number(tr.dataset.depth || '0') + 1;
    let anchor: HTMLElement = tr;
    for (const v of res.variables) {
      const holder = document.createElement('tbody');
      holder.innerHTML = renderVarRow(v, 0);
      const row = holder.firstElementChild as HTMLElement;
      row.dataset.depth = String(depth);
      row.classList.add('child');
      const nameCell = row.querySelector<HTMLElement>('.vname')!;
      nameCell.style.paddingLeft = `${8 + depth * 16}px`;
      anchor.insertAdjacentElement('afterend', row);
      anchor = row;
      const childExp = row.querySelector<HTMLElement>('.vexp');
      if (childExp) childExp.addEventListener('click', () => void toggleVariable(childExp));
    }
  } catch (err) {
    toast('读取变量的字段失败：' + (err as Error).message, 'warn');
  } finally {
    delete exp.dataset.busy;
  }
}

// ───────────────────────────── 面板 / 布局 / 快捷键 ─────────────────────────────

function setPanelTab(which: 'terminal' | 'debug', force = false): void {
  if (!force && state.activePanel === which) return;
  state.activePanel = which;
  for (const tab of Array.from(document.querySelectorAll<HTMLElement>('.panel-tab'))) {
    const on = tab.dataset.panel === which;
    tab.classList.toggle('active', on);
    tab.setAttribute('aria-selected', String(on));
  }
  els.panelTerminal.classList.toggle('hidden', which !== 'terminal');
  els.panelDebug.classList.toggle('hidden', which !== 'debug');
  if (which === 'debug') renderDebugPanel();
}

function setMobileView(view: 'lecture' | 'code'): void {
  document.body.classList.toggle('view-code', view === 'code');
  els.btnViewLecture.classList.toggle('active', view === 'lecture');
  els.btnViewCode.classList.toggle('active', view === 'code');
}

function initResizers(): void {
  // Vertical: lecture | workbench
  {
    const r = els.dragV;
    let startX = 0;
    let startW = 0;
    const move = (e: PointerEvent) => {
      const rect = document.getElementById('main')!.getBoundingClientRect();
      let w = startW - (e.clientX - startX);
      w = Math.max(400, Math.min(rect.width - 380, w));
      document.documentElement.style.setProperty('--wb-w', `${w}px`);
    };
    const up = () => {
      r.classList.remove('dragging');
      document.body.classList.remove('resizing');
      window.removeEventListener('pointermove', move);
      window.removeEventListener('pointerup', up);
      try { localStorage.setItem('golearn.wbw', `${els.workbench.getBoundingClientRect().width}px`); } catch { /* ignore */ }
    };
    r.addEventListener('pointerdown', (e) => {
      if (isNarrow()) return;
      startX = e.clientX;
      startW = els.workbench.getBoundingClientRect().width;
      r.classList.add('dragging');
      document.body.classList.add('resizing');
      window.addEventListener('pointermove', move);
      window.addEventListener('pointerup', up);
      e.preventDefault();
    });
    r.addEventListener('dblclick', () => {
      document.documentElement.style.removeProperty('--wb-w');
      try { localStorage.removeItem('golearn.wbw'); } catch { /* ignore */ }
    });
  }
  // Horizontal: editor | bottom panel
  {
    const r = els.dragH;
    let startY = 0;
    let startH = 0;
    const panel = () => document.querySelector<HTMLElement>('.bottom-panel')!;
    const move = (e: PointerEvent) => {
      const wb = els.workbench.getBoundingClientRect();
      let h = startH - (e.clientY - startY);
      h = Math.max(96, Math.min(wb.height - 170, h));
      document.documentElement.style.setProperty('--bottom-h', `${h}px`);
    };
    const up = () => {
      r.classList.remove('dragging');
      document.body.classList.remove('resizing-v');
      window.removeEventListener('pointermove', move);
      window.removeEventListener('pointerup', up);
      try { localStorage.setItem('golearn.bottomh', `${panel().getBoundingClientRect().height}px`); } catch { /* ignore */ }
    };
    r.addEventListener('pointerdown', (e) => {
      if (isNarrow()) return;
      startY = e.clientY;
      startH = panel().getBoundingClientRect().height;
      r.classList.add('dragging');
      document.body.classList.add('resizing-v');
      window.addEventListener('pointermove', move);
      window.addEventListener('pointerup', up);
      e.preventDefault();
    });
    r.addEventListener('dblclick', () => {
      document.documentElement.style.removeProperty('--bottom-h');
      try { localStorage.removeItem('golearn.bottomh'); } catch { /* ignore */ }
    });
  }
}

function restoreLayout(): void {
  try {
    const w = localStorage.getItem('golearn.wbw');
    if (w && /^\d+(\.\d+)?px$/.test(w)) document.documentElement.style.setProperty('--wb-w', w);
    const h = localStorage.getItem('golearn.bottomh');
    if (h && /^\d+(\.\d+)?px$/.test(h)) document.documentElement.style.setProperty('--bottom-h', h);
  } catch {
    /* ignore */
  }
}

function bindEvents(): void {
  els.btnDone.addEventListener('click', () => void toggleDone());
  els.btnOutline.addEventListener('click', (e) => {
    e.stopPropagation();
    if (els.outlinePopover.classList.contains('hidden')) openOutline();
    else closeOutline();
  });
  els.btnOutlineClose.addEventListener('click', closeOutline);
  document.addEventListener('click', (e) => {
    if (els.outlinePopover.classList.contains('hidden')) return;
    const t = e.target as HTMLElement;
    if (!t.closest('#outline-popover') && !t.closest('#btn-outline')) closeOutline();
  });
  els.btnRun.addEventListener('click', () => void startAction('run'));
  els.btnTest.addEventListener('click', () => void startAction('test'));
  els.btnVet.addEventListener('click', () => void startAction('vet'));
  els.btnDebug.addEventListener('click', () => void startDebug());
  els.btnDebugStop.addEventListener('click', () => void stopDebug());
  els.btnContinue.addEventListener('click', () => void debugCommand('continue'));
  els.btnPause.addEventListener('click', () => void debugCommand('pause'));
  els.btnStepOver.addEventListener('click', () => void debugCommand('next'));
  els.btnStepIn.addEventListener('click', () => void debugCommand('stepIn'));
  els.btnStepOut.addEventListener('click', () => void debugCommand('stepOut'));
  els.btnFormat.addEventListener('click', () => void formatFiles());
  els.btnReset.addEventListener('click', () => void resetWorkspace());
  els.btnClear.addEventListener('click', () => {
    terminal.clear();
    if (state.activeRun && state.activeRun.status === 'running') {
      // Output keeps streaming in; just show what is yet to come.
      state.runHadEcho = false;
    }
  });
  els.btnSidebar.addEventListener('click', () => {
    if (isOverlaySidebar()) {
      const open = els.sidebar.classList.toggle('mobile-open');
      els.scrim.classList.toggle('show', open);
    } else {
      els.sidebar.classList.toggle('collapsed');
    }
  });
  els.scrim.addEventListener('click', closeSidebarMobile);
  for (const tab of Array.from(document.querySelectorAll<HTMLElement>('.panel-tab'))) {
    tab.addEventListener('click', () => setPanelTab(tab.dataset.panel as 'terminal' | 'debug'));
  }
  els.btnViewLecture.addEventListener('click', () => setMobileView('lecture'));
  els.btnViewCode.addEventListener('click', () => setMobileView('code'));
  els.args.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') {
      e.preventDefault();
      void startAction('run');
    }
  });
  window.addEventListener('keydown', (e) => {
    if (e.key === 'Escape') closeOutline();
    const mod = e.ctrlKey || e.metaKey;
    if (mod && e.key.toLowerCase() === 's') {
      e.preventDefault();
      if (!state.ready) return;
      const id = state.chapterId;
      if (runtimeFor(id).saveTimer !== null) {
        window.clearTimeout(runtimeFor(id).saveTimer!);
        runtimeFor(id).saveTimer = null;
      }
      void flushSave(id).then((ok) => {
        if (ok && state.chapterId === id) toast('已保存', 'ok');
      });
      return;
    }
    if (!state.debug.active) return;
    // Debug shortcuts work whenever the editor isn't consuming the key.
    const target = e.target as HTMLElement;
    if (target.closest('input, textarea')) return;
    const stopped = state.debug.status === 'stopped';
    switch (e.key) {
      case 'F5':
        e.preventDefault();
        if (e.shiftKey) void stopDebug();
        else if (stopped) void debugCommand('continue');
        else if (state.debug.status === 'running') void debugCommand('pause');
        break;
      case 'F6':
        e.preventDefault();
        if (state.debug.status === 'running') void debugCommand('pause');
        break;
      case 'F10':
        e.preventDefault();
        if (stopped) void debugCommand('next');
        break;
      case 'F11':
        e.preventDefault();
        if (stopped) void debugCommand(e.shiftKey ? 'stepOut' : 'stepIn');
        break;
    }
  });
  window.addEventListener('popstate', () => {
    const id = new URLSearchParams(location.search).get('ch') || '';
    if (id && id !== state.chapterId) void openChapter(id, { push: false });
  });
  window.addEventListener('resize', () => {
    if (!isOverlaySidebar()) closeSidebarMobile();
    if (!isNarrow()) document.body.classList.remove('view-code');
  });
  window.addEventListener('blur', () => {
    // Save promptly when the user switches away with a pending debounce.
    if (!state.ready) return;
    const rt = runtimeFor(state.chapterId);
    if (rt.saveTimer !== null) void flushSave(state.chapterId);
  });
  window.addEventListener('beforeunload', (e) => {
    // If autosave could not reach the server, ask before discarding edits.
    if (state.ready && editorTextDirty()) {
      e.preventDefault();
      e.returnValue = '';
    }
  });
  window.addEventListener('pagehide', () => {
    // Last-chance flush for browsers that allow keepalive requests on unload.
    if (!state.ready || !editorTextDirty()) return;
    editor.saveCurrentState();
    for (const [name, fs] of state.fileStates) {
      const content = editor.contentFor(name);
      if (content === null || content === fs.saved) continue;
      try {
        void fetch(chapterUrl(state.chapterId, `files/${name.split('/').map(encodeURIComponent).join('/')}`), {
          method: 'PUT', keepalive: true, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ content }),
        });
      } catch { /* ignore */ }
    }
  });
}

// ───────────────────────────── 启动 ─────────────────────────────

async function boot(): Promise<void> {
  bindEvents();
  restoreLayout();
  initResizers();
  setPanelTab('terminal', true);
  try {
    const [course, health, prog] = await Promise.all([
      api<{ parts: Part[] }>('/api/course'),
      api<Health>('/api/health'),
      api<{ completed: string[] }>('/api/progress'),
    ]);
    state.parts = course.parts;
    state.chapters = course.parts.flatMap((p) => p.chapters);
    state.completed = new Set(prog.completed);
    state.health = health;
    els.goVersion.textContent = health.goVersion.replace(/^go version\s+/, 'Go ');
    els.goVersion.title = `${health.goVersion}\nGo 根目录：${health.goRoot}\n可执行文件：${health.goBin}`;
    renderNav();
    const wanted = state.chapters.find((c) => c.id === initialChapter) || state.chapters[0];
    setDebugButtons();
    await openChapter(wanted.id, { push: false });
    if (isNarrow()) setMobileView('lecture');
    // Expose a tiny read-only hook for diagnostics and automated smoke tests.
    (window as unknown as { __golearn?: unknown }).__golearn = {
      state, editor, chapter: () => state.chapterId,
    };
  } catch (err) {
    els.lectureBusy.classList.add('hidden');
    els.lectureBody.innerHTML = `<div class="lecture-error"><h2>无法加载课程</h2><p>${escapeHtmlText((err as Error).message)}</p><p>请确认 GoLearn 本地服务正在运行，然后刷新页面。</p></div>`;
  }
}

void boot();
