// Terminal rendering: a simple append-only log with ANSI escape stripping.
// Everything coming from the program is written as text nodes, never HTML.

export interface TerminalEntry {
  kind: 'echo' | 'output' | 'sys';
  text?: string;
  args?: string;
  tone?: 'ok' | 'err' | 'info' | '';
  running?: boolean;
}

// Strip CSI/OSC escape sequences (colors, cursor movement) that would
// otherwise show up as garbage in the browser terminal.
const ANSI_RE = /\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[@-Z\\-_]/g;

export function stripAnsi(s: string): string {
  return s.replace(ANSI_RE, '');
}

/** Renders command echoes, system lines and streamed program output. */
export class TerminalView {
  private outEl: HTMLElement | null = null; // current streaming output element
  private caret: HTMLElement | null = null;
  /** When true, the next stderr/stdout chunk starts a fresh line. */
  private atLineStart = true;

  constructor(private term: HTMLElement, private empty: HTMLElement) {}

  private show(): void {
    this.empty.classList.add('hidden');
  }

  /** Ends the current output stream (so following text is a new block). */
  endStream(): void {
    this.outEl = null;
    this.caret = null;
    this.atLineStart = true;
  }

  /** A new command started: echo the command line. */
  echo(program: string, args: string[], running: boolean, suffix = ''): void {
    this.endStream();
    this.show();
    const line = document.createElement('div');
    line.className = 'cmd-echo';
    const prompt = document.createElement('span');
    prompt.className = 'prompt';
    prompt.textContent = '❯';
    const cmd = document.createElement('span');
    cmd.className = 'cmd-text';
    // Show what actually runs, with quoting for args that contain spaces.
    const rendered = args.map((a) => (/[\s"]/.test(a) ? JSON.stringify(a) : a)).join(' ');
    cmd.textContent = program + ' ' + rendered + (running ? '  ' : suffix ? '  ' + suffix : '');
    line.appendChild(prompt);
    line.appendChild(cmd);
    if (running) {
      const sp = document.createElement('span');
      sp.className = 'cmd-spin';
      sp.innerHTML = '<span class="spinner" style="vertical-align:-1px"></span>';
      line.appendChild(sp);
    }
    this.term.appendChild(line);
  }

  /** Adds a system annotation line (exit status, markers). */
  sys(text: string, tone: '' | 'ok' | 'err' = ''): void {
    this.endStream();
    this.show();
    const line = document.createElement('div');
    line.className = 'sys-line' + (tone ? ' ' + tone : '');
    line.textContent = text;
    this.term.appendChild(line);
  }

  /** Raw text for a system line that includes a highlighted part. */
  divider(): void {
    this.endStream();
    this.show();
    const d = document.createElement('div');
    d.className = 'run-divider';
    this.term.appendChild(d);
  }

  /** Append streamed program output. */
  write(text: string, kind: 'stdout' | 'stderr' = 'stdout'): void {
    if (!text) return;
    this.show();
    let clean = stripAnsi(text).replace(/\r\n/g, '\n').replace(/\r/g, '\n');
    if (!clean) return;
    // After a breakpoint stop/resume or an exit message, the output block
    // ends; the next chunk must not glue onto the old text node.
    if (this.outEl && this.outEl.classList.contains(kind === 'stderr' ? 'is-stderr' : 'is-stdout')) {
      this.outEl.appendChild(document.createTextNode(clean));
      return;
    }
    const el = document.createElement('span');
    el.className = 'out-text ' + (kind === 'stderr' ? 'is-stderr' : 'is-stdout');
    el.appendChild(document.createTextNode(clean));
    const holder = document.createElement('div');
    holder.appendChild(el);
    this.term.appendChild(holder);
    this.outEl = el;
    this.scrollToBottom();
  }

  /** Force the next chunk to start a fresh output block. */
  breakOutput(): void {
    this.outEl = null;
  }

  clear(): void {
    this.term.replaceChildren();
    this.endStream();
    this.empty.classList.remove('hidden');
  }

  setEmptyVisible(visible: boolean): void {
    this.empty.classList.toggle('hidden', !visible);
  }

  scrollToBottom(): void {
    const scroller = this.term.parentElement;
    if (!scroller) return;
    scroller.scrollTop = scroller.scrollHeight;
  }
}
