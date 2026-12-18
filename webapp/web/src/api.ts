// REST client and shared types for the GoLearn backend.

export interface Chapter {
  id: string;
  number: number;
  title: string;
  partId: string;
  partTitle: string;
  hasTests: boolean;
}
export interface Part {
  id: string;
  title: string;
  chapters: Chapter[];
}
export interface SourceFile {
  name: string;
  content: string;
}
export interface Run {
  id: string;
  chapter: string;
  kind: 'run' | 'test' | 'vet' | 'debug';
  args: string[];
  status: 'running' | 'success' | 'failed' | 'stopped' | 'timeout';
  exitCode: number;
  startedAt: string;
  endedAt?: string;
  durationMs: number;
  truncated: boolean;
  outputText?: string;
}
export interface Frame {
  id: number;
  index: number;
  name: string;
  file: string;
  line: number;
  column: number;
  isUser: boolean;
}
export interface Variable {
  name: string;
  value: string;
  type?: string;
  children: number;
}
export interface DebugSnapshot {
  active: boolean;
  sessionId?: string;
  status?: 'building' | 'launching' | 'running' | 'stopped' | 'exited' | 'error';
  /** True while Delve is still completing the launch handshake (not yet executing user code). */
  launching?: boolean;
  chapter?: string;
  stopReason?: string;
  threadId?: number;
  frames?: Frame[];
  locals?: Variable[];
  /** Index into frames of the innermost frame in the learner's own code. */
  activeFrame?: number;
  buildOutput?: string;
  error?: string;
  exitCode?: number;
  buildMs?: number;
  runMs?: number;
}
export interface BreakpointReport {
  lines: number[];
  verified: number[];
  unbound: number[];
}
export interface SnippetResult {
  ok: boolean;
  output: string;
  exitCode: number;
  durationMs: number;
  timedOut: boolean;
  truncated: boolean;
  error?: string;
}
export interface Health {
  ok: boolean;
  goVersion: string;
  goRoot: string;
  goBin: string;
  debug: { available: boolean; message?: string };
}

export class ApiError extends Error {
  status: number;
  constructor(message: string, status: number) {
    super(message);
    this.status = status;
  }
}

export async function api<T>(path: string, options: { method?: string; body?: unknown; signal?: AbortSignal } = {}): Promise<T> {
  const init: RequestInit = { method: options.method || 'GET', signal: options.signal, headers: {} };
  if (options.body !== undefined) {
    (init.headers as Record<string, string>)['Content-Type'] = 'application/json';
    init.body = JSON.stringify(options.body);
  }
  let res: Response;
  try {
    res = await fetch(path, init);
  } catch (err) {
    if ((err as Error).name === 'AbortError') throw err;
    throw new ApiError('无法连接到本地 GoLearn 服务，请确认服务仍在运行。', 0);
  }
  const text = await res.text();
  let data: any = null;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = null;
    }
  }
  if (!res.ok) {
    const msg = data && typeof data.error === 'string' ? data.error : `请求失败（HTTP ${res.status}）`;
    throw new ApiError(msg, res.status);
  }
  return data as T;
}

export function chapterUrl(id: string, suffix: string): string {
  return `/api/chapters/${encodeURIComponent(id)}/${suffix}`;
}

export async function putFile(chapter: string, name: string, content: string): Promise<void> {
  const encoded = name.split('/').map(encodeURIComponent).join('/');
  await api(chapterUrl(chapter, `files/${encoded}`), { method: 'PUT', body: { content } });
}
