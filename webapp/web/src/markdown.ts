// Markdown →安全 HTML 渲染，以及讲义里交互元素（代码块工具栏、折叠答案等）。
import { marked } from 'marked';
import hljs from 'highlight.js/lib/core';
import go from 'highlight.js/lib/languages/go';
import powershell from 'highlight.js/lib/languages/powershell';
import json from 'highlight.js/lib/languages/json';
import plaintext from 'highlight.js/lib/languages/plaintext';

hljs.registerLanguage('go', go);
hljs.registerLanguage('powershell', powershell);
hljs.registerLanguage('json', json);
hljs.registerLanguage('text', plaintext);

export interface Heading {
  id: string;
  text: string;
  level: 2 | 3;
}

export interface RenderedLecture {
  html: string;
  headings: Heading[];
  codeBlocks: number;
}

function escapeHtml(s: string): string {
  return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
}

export function escapeHtmlText(s: string): string {
  return escapeHtml(s);
}

const LANG_LABEL: Record<string, string> = { go: 'Go', powershell: 'PowerShell', text: '输出示例', json: 'JSON' };

function isRunnableGo(code: string): boolean {
  return /^\s*package\s+main\s*$/m.test(code) && /func\s+main\s*\(\s*\)/.test(code);
}

/** Renders a lecture's Markdown into trusted HTML (source is local tutorial content). */
export function renderMarkdown(markdown: string): RenderedLecture {
  const headings: Heading[] = [];
  let codeBlocks = 0;
  const seen = new Map<string, number>();

  // GitHub-style alerts are not used by this tutorial, but details/summary are.
  const renderer = new marked.Renderer();

  renderer.heading = function (this: any, token: any) {
    // marked v5+ passes a token object; older versions pass (text, level, raw).
    const text: string = typeof token === 'object' && token !== null ? token.text : String(token);
    const depth: number = typeof token === 'object' && token !== null ? token.depth : Number(arguments[1]);
    const inner = this.parser.parseInline(token.tokens);
    const plain = text.replace(/[`*_~]/g, '').trim();
    if (depth === 1) {
      return `<h1>${inner}</h1>\n`;
    }
    if (depth === 2 || depth === 3) {
      const base = 'sec-' + depth + '-' + plain.replace(/\s+/g, '-').replace(/[^\p{L}\p{N}\-_.]/gu, '').slice(0, 60);
      const n = (seen.get(base) || 0) + 1;
      seen.set(base, n);
      const id = n === 1 ? base : `${base}-${n}`;
      headings.push({ id, text: plain, level: depth });
      return `<h${depth} id="${escapeHtml(id)}">${inner}</h${depth}>\n`;
    }
    return `<h${depth}>${inner}</h${depth}>\n`;
  } as any;

  renderer.code = function (this: any, token: any) {
    // marked v18 passes a token: { text, lang, escaped }
    let code: string;
    let lang: string;
    if (typeof token === 'string') {
      code = token;
      lang = String(arguments[1] || '');
    } else {
      code = token.text;
      lang = token.lang || '';
    }
    const language = (lang || 'text').toLowerCase().split(/\s+/)[0];
    codeBlocks += 1;
    let highlighted: string;
    if (hljs.getLanguage(language)) {
      highlighted = hljs.highlight(code, { language, ignoreIllegals: true }).value;
    } else {
      highlighted = escapeHtml(code);
    }
    const idx = codeBlocks;
    const runnable = language === 'go' && isRunnableGo(code);
    const label = LANG_LABEL[language] || language.toUpperCase();
    // Raw source is embedded for copy & run buttons; encodeURIComponent keeps
    // the data attribute UTF-8 safe without bloating the DOM text node.
    const encoded = encodeURIComponent(code);
    const runBtn = runnable
      ? `<button class="code-btn run-snippet" data-snippet="${idx}" title="在独立临时模块中编译运行这段完整程序"><svg><use href="#i-play"/></svg><span>运行看看</span></button>`
      : '';
    return (
      `<div class="code-card${runnable ? ' runnable' : ''}" data-code-id="${idx}" data-code="${encoded}" data-lang="${escapeHtml(language)}">` +
      `<div class="code-head"><span class="code-lang lg-${escapeHtml(language)}">${escapeHtml(label)}</span>` +
      `<span class="code-actions">${runBtn}` +
      `<button class="code-btn copy-code" title="复制代码"><svg><use href="#i-copy"/></svg><span>复制</span></button></span></div>` +
      `<pre><code class="hljs language-${escapeHtml(language)}">${highlighted}</code></pre>` +
      `<div class="code-snippet-out hidden" aria-live="polite"></div>` +
      `</div>\n`
    );
  } as any;

  // Links to other local lecture files become in-app navigation buttons.
  renderer.link = function (this: any, token: any) {
    const href: string = typeof token === 'object' && token !== null ? token.href : String(arguments[0]);
    const title: string | null = typeof token === 'object' && token !== null ? token.title : arguments[1] ? String(arguments[1]) : null;
    let label: string;
    if (typeof token === 'object' && token !== null && token.tokens) label = this.parser.parseInline(token.tokens);
    else if (typeof token === 'object' && token !== null) label = escapeHtml(token.text || '');
    else label = String(arguments[2] ?? '');
    if (/^https?:\/\//i.test(href)) {
      return `<a href="${escapeHtml(href)}" target="_blank" rel="noopener noreferrer"${title ? ` title="${escapeHtml(title)}"` : ''}>${label}</a>`;
    }
    return `<a href="#" class="md-link md-link-local" data-href="${escapeHtml(href)}" title="${escapeHtml(title || href)}">${label}</a>`;
  } as any;

  const tokens = marked.lexer(markdown, { gfm: true });
  // The leading blockquote right below the H1 holds the chapter's metadata
  // (source link, run commands). Style it like a meta strip.
  for (let i = 0; i < tokens.length; i++) {
    const t: any = tokens[i];
    if (t.type === 'heading') continue;
    if (t.type === 'space') continue;
    if (t.type === 'blockquote') t._lead = true;
    break;
  }
  renderer.blockquote = function (this: any, token: any) {
    const inner = this.parser.parse(token.tokens);
    if (token._lead) return `<blockquote class="lead-quote">${inner}</blockquote>\n`;
    return `<blockquote>${inner}</blockquote>\n`;
  } as any;

  const html = marked.parser(tokens, { gfm: true, renderer });
  return { html, headings, codeBlocks };
}
