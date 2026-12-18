// CodeMirror 6 wrapper: one editor instance with per-file undo history, Go
// syntax highlighting, and a gutter for breakpoints / the current debug line.
import { EditorState, StateEffect, StateField, RangeSet, Annotation, type Extension, type Range } from '@codemirror/state';
import {
  EditorView, keymap, lineNumbers, highlightActiveLine, highlightActiveLineGutter, drawSelection, dropCursor,
  GutterMarker, gutter, Decoration, type DecorationSet, type BlockInfo,
} from '@codemirror/view';
import { defaultKeymap, history, historyKeymap, indentWithTab } from '@codemirror/commands';
import { bracketMatching, foldGutter, foldKeymap, indentOnInput, HighlightStyle, syntaxHighlighting } from '@codemirror/language';
import { go } from '@codemirror/lang-go';
import { closeBrackets, closeBracketsKeymap } from '@codemirror/autocomplete';
import { searchKeymap, highlightSelectionMatches, search } from '@codemirror/search';
import { oneDark } from '@codemirror/theme-one-dark';
import { tags as t } from '@lezer/highlight';

interface Overlay {
  set: number[];
  unbound: number[];
  hit: number | null;
}

interface OverlayState {
  markers: RangeSet<GutterMarker>;
  decorations: DecorationSet;
}

const setOverlay = StateEffect.define<Overlay>();
const syncAnnotation = Annotation.define<boolean>();

class BpMarker extends GutterMarker {
  constructor(readonly cls: string) {
    super();
  }
  eq(other: GutterMarker): boolean {
    return other instanceof BpMarker && other.cls === this.cls;
  }
  toDOM(): Node {
    const el = document.createElement('span');
    el.className = this.cls;
    return el;
  }
}

function buildOverlay(state: EditorState, data: Overlay): OverlayState {
  // Both the gutter markers and the line decorations are CodeMirror RangeSets:
  // gutter markers are {from, to, value: GutterMarker}; decorations use deco.range(pos).
  const markers: { from: number; to: number; value: GutterMarker }[] = [];
  const dset: Range<Decoration>[] = [];
  const doc = state.doc;
  const push = (line: number, markerCls: string, deco: Decoration) => {
    if (!Number.isInteger(line) || line < 1 || line > doc.lines) return;
    const pos = doc.line(line).from;
    markers.push({ from: pos, to: pos, value: new BpMarker(markerCls) });
    dset.push(deco.range(pos));
  };
  for (const l of data.set) push(l, 'bp-dot', Decoration.line({ class: 'bp-line' }));
  for (const l of data.unbound) push(l, 'bp-dot unbound', Decoration.line({ class: 'bp-line bp-unbound' }));
  if (data.hit !== null) push(data.hit, 'bp-dot hit', Decoration.line({ class: 'bp-line bp-hit' }));
  markers.sort((a, b) => a.from - b.from);
  dset.sort((a, b) => a.from - b.from);
  return { markers: RangeSet.of(markers, true), decorations: Decoration.set(dset, true) };
}

const overlayField = StateField.define<OverlayState>({
  create: () => ({ markers: RangeSet.empty, decorations: Decoration.none }),
  update(value, tr) {
    for (const e of tr.effects) {
      if (e.is(setOverlay)) return buildOverlay(tr.state, e.value);
    }
    if (tr.docChanged) {
      // Decorations and markers follow their text when lines are inserted or
      // removed above them; a fresh overlay from the controller re-syncs them
      // to the recorded line numbers.
      return { markers: value.markers.map(tr.changes), decorations: value.decorations.map(tr.changes) };
    }
    return value;
  },
});

const highlight = HighlightStyle.define([
  { tag: [t.keyword, t.controlKeyword, t.moduleKeyword, t.operatorKeyword, t.definitionKeyword], color: '#ff8fb3' },
  { tag: [t.string, t.special(t.string), t.regexp], color: '#a7e39b' },
  { tag: [t.number, t.integer, t.float, t.bool, t.null], color: '#f6c177' },
  { tag: [t.comment, t.lineComment, t.blockComment], color: '#7d93a8', fontStyle: 'italic' },
  { tag: [t.typeName, t.className, t.namespace], color: '#7fd8f5' },
  { tag: [t.function(t.variableName), t.function(t.propertyName), t.labelName], color: '#c9a8ff' },
  { tag: [t.definition(t.typeName), t.definition(t.variableName), t.definition(t.propertyName)], color: '#8fd9f2' },
  { tag: [t.operator, t.punctuation, t.derefOperator], color: '#9fb7cc' },
  { tag: [t.propertyName], color: '#ffc98a' },
  { tag: [t.meta, t.processingInstruction], color: '#8fb3d1' },
  { tag: [t.invalid], color: '#ff8f8f' },
]);

const appTheme = EditorView.theme(
  {
    '&': { backgroundColor: '#0f1822', color: '#d7e2ed' },
    '.cm-gutters': { backgroundColor: '#0f1822', color: '#4d637b', border: 'none' },
    '.cm-foldGutter': { width: '16px' },
    '.cm-breakpoint-gutter': { width: '22px', cursor: 'pointer' },
    '&.cm-focused': { outline: 'none' },
  },
  { dark: true },
);

export interface EditorEvents {
  onChange?: (content: string) => void;
  onToggleBreakpoint?: (line: number) => void;
  onCursor?: (line: number, col: number) => void;
}

export class CodeEditor {
  private view: EditorView;
  private states = new Map<string, EditorState>();
  private current = '';
  private overlays = new Map<string, Overlay>();
  private syncDoc = false;

  constructor(parent: HTMLElement, private events: EditorEvents) {
    this.view = new EditorView({ state: EditorState.create({ doc: '', extensions: [EditorView.lineWrapping] }), parent });
  }

  private fileExtensions(name: string): Extension[] {
    return [
      lineNumbers(),
      foldGutter({ openText: '▾', closedText: '▸' }),
      highlightActiveLineGutter(),
      highlightActiveLine(),
      drawSelection(),
      dropCursor(),
      history(),
      indentOnInput(),
      bracketMatching(),
      closeBrackets(),
      highlightSelectionMatches(),
      search({ top: true }),
      go(),
      oneDark,
      appTheme,
      syntaxHighlighting(highlight),
      EditorView.lineWrapping,
      keymap.of([...closeBracketsKeymap, ...defaultKeymap, ...searchKeymap, ...historyKeymap, ...foldKeymap, indentWithTab]),
      overlayField,
      // Render the overlay's line decorations (breakpoint lines, paused line).
      EditorView.decorations.from(overlayField, (v) => v.decorations),
      gutter({
        class: 'cm-breakpoint-gutter',
        markers: (v) => v.state.field(overlayField, false)?.markers ?? RangeSet.empty,
        initialSpacer: () => new BpMarker('bp-slot'),
        domEventHandlers: {
          mousedown: (view, line: BlockInfo) => {
            const ln = view.state.doc.lineAt(line.from).number;
            this.events.onToggleBreakpoint?.(ln);
            return true;
          },
        },
      }),
      EditorView.updateListener.of((u) => {
        if (u.docChanged && !this.syncDoc && !u.transactions.some((tr) => tr.annotation(syncAnnotation))) {
          this.events.onChange?.(u.state.doc.toString());
        }
        if (u.selectionSet || u.docChanged) {
          const head = u.state.selection.main.head;
          const l = u.state.doc.lineAt(head);
          this.events.onCursor?.(l.number, head - l.from + 1);
        }
      }),
      EditorView.contentAttributes.of({ 'aria-label': `${name} 源代码编辑器` }),
    ];
  }

  focus(): void {
    this.view.focus();
  }

  getFileName(): string {
    return this.current;
  }

  getContent(): string {
    return this.view.state.doc.toString();
  }

  /**
   * Returns the live text of a file that has been opened in the editor
   * (visible or cached background tab), or null when the file was never
   * loaded in this chapter. Callers must not treat null as empty text.
   */
  contentFor(name: string): string | null {
    if (name === this.current) return this.view.state.doc.toString();
    return this.states.get(name)?.doc.toString() ?? null;
  }

  /** Opens a file with the given content, reusing its undo history if kept. */
  openFile(name: string, content: string): void {
    const existing = this.states.get(name);
    this.current = name;
    if (existing) {
      this.view.setState(existing);
      if (existing.doc.toString() !== content) {
        // The file changed outside the editor (format / reset / disk save).
        this.view.dispatch({ changes: { from: 0, to: this.view.state.doc.length, insert: content }, annotations: [syncAnnotation.of(true)] });
      }
    } else {
      const state = EditorState.create({ doc: content, extensions: this.fileExtensions(name) });
      this.states.set(name, state);
      this.view.setState(state);
      this.view.dispatch({ effects: setOverlay.of(this.overlays.get(name) || { set: [], unbound: [], hit: null }) });
    }
  }

  /** Updates the cached text of a background file (e.g. after gofmt). */
  setCachedContent(name: string, content: string): void {
    if (name === this.current) {
      this.replaceContent(content, false);
      return;
    }
    const old = this.states.get(name);
    if (!old) return;
    this.states.set(name, old.update({ changes: { from: 0, to: old.doc.length, insert: content } }).state);
  }

  /** Remembers the live state so switching back keeps cursor and undo history. */
  saveCurrentState(): void {
    if (this.current) this.states.set(this.current, this.view.state);
  }

  /** Replaces the document text programmatically without firing onChange. */
  replaceContent(content: string, resetHistory: boolean): void {
    this.syncDoc = true;
    try {
      this.view.dispatch({
        changes: { from: 0, to: this.view.state.doc.length, insert: content },
        annotations: [syncAnnotation.of(true)],
      });
    } finally {
      this.syncDoc = false;
    }
    if (resetHistory) this.states.delete(this.current);
    else this.saveCurrentState();
  }

  /**
   * Forgets every cached state and overlay. Called on chapter switches and
   * workspace resets so files with the same name never leak across chapters.
   */
  resetAll(): void {
    this.states.clear();
    this.overlays.clear();
    this.current = '';
  }

  /** Updates the breakpoint / execution-line overlay for one file. */
  setOverlay(file: string, overlay: Overlay): void {
    this.overlays.set(file, overlay);
    if (file === this.current) {
      this.view.dispatch({ effects: setOverlay.of(overlay) });
    }
  }

  /** Scrolls a 1-based line into the middle of the viewport. */
  revealLine(line: number): void {
    const doc = this.view.state.doc;
    const target = Math.min(Math.max(1, line), doc.lines);
    const pos = doc.line(target).from;
    this.view.dispatch({ selection: { anchor: pos }, effects: EditorView.scrollIntoView(pos, { y: 'center' }) });
  }

  lineCount(): number {
    return this.view.state.doc.lines;
  }

  destroy(): void {
    this.view.destroy();
  }
}
