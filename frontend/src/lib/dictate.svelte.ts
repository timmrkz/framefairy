// Dictate in a field of text: the words appear in the field while they
// are said, where the cursor was, and the last of them change as more is
// said until a pause settles them. They can be corrected while the
// person talks on. Enter, Escape or the button keeps all of it, written
// in as one step Cmd+Z takes back. Escape removed it once, and a long
// report was lost to an Escape meant for the app, with no Cmd+Z to bring
// it back. On a Mac, Escape ends Dictation and keeps what was said. The
// Go side records and writes down, see listen.go.
//
// Report a Problem and the description of a short both use it, with
// Dictate.svelte for its microphone. The field is a textarea, and the
// browser draws its cursor, moves it and scrolls it, as in every text
// field. What the dictation does to the text is worked out in
// lib/dictating.ts, in letters and numbers, and written into the field
// where it changed. The field keeps its own steps of Undo, see
// lib/undo.ts, since the browser's know nothing of the words the page
// writes in.
import { api, onDictation, onLoudness, type Dictation } from "./api";
import { caretBox, landing } from "./caret";
import { changed, Dictating, edit, type Ask, type Span } from "./dictating";
import { revealed } from "./reveal";
import { Undo } from "./undo";

export type DictateField = {
  // The field, for the Go side: a recording is its own, and only it ends
  // it. Report a Problem's is the one listen.go ends with its window.
  id: string;
  // Where the field is, for a person. The Go side names it when another
  // field asks to dictate while this one records, see Listen in
  // listen.go.
  place: string;
  field: () => HTMLTextAreaElement;
  // The field's text changed, by what was said, by a key or by Undo.
  changed: () => void;
  // A dictation ended, with every word in the field.
  ended?: () => void;
  // What went wrong, in a sentence.
  problem: (text: string) => void;
  // A press of Dictate, before it listens.
  pressed?: () => void;
  // Gives the focus back to the field when nothing has it.
  home: () => void;
};

export const sentence = (e: unknown) => {
  const said = e instanceof Error ? e.message : String(e);
  return said.charAt(0).toUpperCase() + said.slice(1);
};

export class Dictate {
  listening = $state(false);
  // The last words are being written down after Stop.
  writing = $state(false);
  // How loud the microphone is, which the button moves with, why the last
  // recording stopped by itself, and why no sound comes from the
  // microphone, while it records.
  loud = $state(0);
  note = $state("");
  unheard = $state("");

  // The field's undo, which the page keeps, see lib/undo.ts.
  steps = new Undo();

  // Settles once the last words of a dictation are written down and in
  // the field, which whatever sends the text waits for.
  written: Promise<void> = Promise.resolve();
  // The recording in hand, and how many times the Go side was told to
  // settle or cut the words being said, see tell.
  private recording = 0;
  private asked = 0;
  // Which press of Dictate is the latest, and the last recording this
  // page finished with. While the Mac asks for the microphone, Stop
  // answers before Listen does, so a press of Dictate can still be
  // waiting when the next one is made. Only the latest press takes
  // Listen's answer, and nothing from a finished recording is taken
  // while the next one has no number yet.
  private presses = 0;
  private past = 0;
  // The asks to settle or cut go to the Go side one at a time, in the
  // order they were made, and stopping waits for them. Each call runs on
  // a goroutine of its own there, so two Shift+Enters in quick succession
  // could arrive the other way round, and the words would land under the
  // wrong new line.
  private told: Promise<unknown> = Promise.resolve();
  // The dictation in the field, while there is one, and the pieces the
  // Go side last said it has written down.
  private dictation: Dictating | null = null;
  private pieces: string[] = [];
  // A letter being put together from more than one key, like ä on a
  // German keyboard. What the Go side says meanwhile waits for it, since
  // a change to the text would end it.
  composing = false;
  private waited: Dictation | null = null;
  // The text as it was when the dictation in hand began.
  private began = "";
  private redrawing = false;
  // Where the field was scrolled to before the edit the browser is about
  // to make, which may scroll it.
  private held: number | null = null;

  constructor(private on: DictateField) {}

  private get field() {
    return this.on.field();
  }

  private ask(call: () => Promise<unknown>) {
    this.told = this.told.then(call).catch(() => {});
  }

  // The selection in the field, from where it starts to where it ends.
  selection = (): Span => [this.field.selectionStart, this.field.selectionEnd];

  // The end of the selection that moves, where the cursor is drawn.
  head = () => (this.field.selectionDirection === "backward" ? this.field.selectionStart : this.field.selectionEnd);

  // reveal scrolls the field the least that shows the line of letter at,
  // or lines lines under it, with the padding round it, from where the
  // field was at top, see lib/reveal.ts. The page does it before the
  // browser would, after an edit in the same task, so the browser finds
  // the cursor in view and scrolls nothing itself: WebKit on a Mac puts a
  // cursor out of view in the middle of the field.
  reveal(at: number, top = this.field.scrollTop, lines = 0) {
    this.scroll(this.place(at, top, lines), top);
  }

  // place is where reveal would put the field's top, and top itself when
  // that line is in view already.
  place(at: number, top = this.field.scrollTop, lines = 0): number {
    const field = this.field;
    const cs = getComputedStyle(field);
    const line = parseFloat(cs.lineHeight);
    const [over, under] = caretBox(field, at);
    const f = { top, height: field.clientHeight, end: field.scrollHeight, pad: parseFloat(cs.paddingTop), foot: parseFloat(cs.paddingBottom), line };
    return revealed(f, over + lines * line, under + lines * line);
  }

  // scroll puts the field's top at top, and has WebKit draw the cursor
  // again. WebKit draws it again only where its place on the screen
  // changed (recomputeCaretRect in WebKit's FrameSelection.cpp). An arrow
  // key at the edge, or words that start a new line, move the cursor a
  // line while the page scrolls the field by the same line, so its place
  // stays: the cursor stayed drawn on the line it left, and the new one
  // was drawn only as it blinked, and cursors were left on the lines the
  // field scrolled past. The cursor's colour said another
  // way, auto or the text's colour, which are the same colour here, has
  // the field drawn again. Once a frame, since twice would be no change.
  // It is drawn again whenever the field ends anywhere but from, where it
  // was before the key or the edit, even when the browser scrolled it
  // there itself: WebKit reveals the cursor as it makes an edit, before
  // the page is told of it, and a new line at the foot of the field was
  // left drawn on the line it left in Playwright's WebKit.
  scroll(top: number, from = this.field.scrollTop) {
    const field = this.field;
    if (top !== field.scrollTop) field.scrollTop = top;
    if (top === from || this.redrawing) return;
    this.redrawing = true;
    field.style.caretColor = field.style.caretColor ? "" : "currentcolor";
    requestAnimationFrame(() => (this.redrawing = false));
  }

  // show writes the dictation's text into the field where it changed, and
  // puts the selection where it is now, which was the selection before.
  // Neither scrolls the field. The field follows the words at its end the
  // way a terminal follows its output: while its last line is in view, it
  // keeps it in view as the words come, with the padding under it,
  // wherever the cursor is. Scrolled up, by the wheel or by a key that
  // takes the cursor up past the top, it stays where it was put. setRangeText forgets which way a selection runs,
  // so it is read first.
  private show(d: Dictating, sel: Span) {
    const field = this.field;
    const cs = getComputedStyle(field);
    const follow = field.scrollHeight - field.clientHeight - field.scrollTop <= parseFloat(cs.paddingBottom) + parseFloat(cs.lineHeight) / 2;
    const top = field.scrollTop;
    const seen = this.place(this.head()) === top;
    const dir = field.selectionDirection;
    if (field.value !== d.text) {
      const [a, b, put] = changed(field.value, d.text);
      field.setRangeText(put, a, b);
    }
    if (field.selectionStart !== sel[0] || field.selectionEnd !== sel[1] || field.selectionDirection !== dir) field.setSelectionRange(sel[0], sel[1], dir);
    if (follow && d.end === d.text.length) this.scroll(this.place(d.end), top);
    else if (seen && sel[0] === d.end && sel[1] === d.end) this.reveal(d.end, top);
  }

  // tell passes on to the Go side what the person did to the words still
  // being said, and what it says until it has taken that in is passed
  // over, since it would show those words a second time.
  private tell(a: Ask | null) {
    if (!a || !this.recording) return;
    const r = this.recording;
    this.asked++;
    if ("cut" in a) this.ask(() => api.breakListening(r, a.cut));
    else this.ask(() => api.settleListening(r, a.settle, a.words));
  }

  // take shows what the Go side says: what it has written down and what it
  // is still writing down. A cursor put in the words being said, by a click or
  // a key, settles them first, so they are not changed under it, and they
  // can be corrected while the person talks on.
  private take(m: Dictation) {
    const d = this.dictation;
    if (!d) return;
    if (this.composing) return void (this.waited = m);
    this.pieces = m.said ?? [];
    const before = this.selection();
    if (d.inside(before)) return this.tell(d.settle());
    const sel = d.hear(this.pieces, m.hearing, before);
    for (const [a, b, n] of d.moves.splice(0)) this.steps.moved(a, b, n);
    this.show(d, sel);
    this.on.changed();
  }

  // compose is the start of a letter put together from more than one
  // key, and composed its end, which shows what the Go side said
  // meanwhile.
  compose = () => {
    this.composing = true;
  };
  composed = () => {
    this.composing = false;
    const m = this.waited;
    this.waited = null;
    if (m) this.take(m);
  };

  // editing takes a key in the field before the browser makes the edit.
  // Cmd+Z and Cmd+Shift+Z go to undo, the field's own steps unless the
  // page says otherwise, and a word typed right after a word that was
  // said gets a space in front of it, as the letter is typed, so the two
  // are one step.
  editing = (e: InputEvent, undo: (how: "undo" | "redo") => void = (how) => void this.step(how)) => {
    this.held = this.field.scrollTop;
    if (e.inputType === "historyUndo" || e.inputType === "historyRedo") {
      e.preventDefault();
      return void undo(e.inputType === "historyUndo" ? "undo" : "redo");
    }
    if (!this.dictation || e.isComposing || e.inputType !== "insertText" || !e.data) return;
    const put = this.dictation.typing(this.selection(), e.data);
    if (put === e.data) return;
    e.preventDefault();
    document.execCommand("insertText", false, put);
  };

  // typed follows an edit the person made, which the browser has made in
  // the field, from was, the text before it: the dictation's, or else the
  // one given. It is a step of the field's undo, and the dictation in
  // hand is told of it. The cursor's line is put in view from where the
  // field was before the edit, whatever the browser did to it meanwhile.
  typed = (fallback: string) => {
    const field = this.field;
    const was = this.dictation?.text ?? fallback;
    const [a, b, put] = edit(was, field.value, field.selectionEnd);
    this.steps.did(a, b, was.slice(a, b), put);
    this.follow(a, b, put);
    this.reveal(this.head(), this.held ?? field.scrollTop);
    this.held = null;
    this.on.changed();
  };

  // moving puts the line an arrow key takes the cursor to in view before
  // the browser moves it there, so the browser has no need to scroll. It
  // scrolled the field a line at a time on Linux and by half the field on
  // the user's Mac, see lib/reveal.ts.
  moving = (e: KeyboardEvent) => {
    if (e.isComposing || this.composing) return;
    const field = this.field;
    const to = landing(field.value, field.selectionStart, field.selectionEnd, field.selectionDirection === "backward", e);
    if (to) this.reveal(to[0], field.scrollTop, to[1]);
  };

  // follow tells the dictation in hand of a change in the field, made by
  // a key or by Undo, and the Go side what it means for the words still
  // being said, see edited in lib/dictating.ts.
  private follow(a: number, b: number, put: string) {
    if (!this.dictation) return;
    for (const x of this.dictation.edited(a, b, put, this.listening)) this.tell(x);
    this.dictation.moves.length = 0;
  }

  // step takes the field's last step back, or does again the last one
  // taken back, with the cursor after it. It says whether there was one.
  step(how: "undo" | "redo"): boolean {
    const field = this.field;
    const c = how === "undo" ? this.steps.undo(field.value) : this.steps.redo(field.value);
    if (!c) return false;
    const top = field.scrollTop;
    field.setRangeText(c[2], c[0], c[1], "end");
    this.follow(...c);
    this.scroll(this.place(field.selectionEnd), top);
    this.on.changed();
    return true;
  }

  // finish ends the dictation with every piece the speech model wrote
  // down, and the selection stays where the person has it. What was said,
  // with whatever was typed and corrected meanwhile, is one step Cmd+Z
  // takes back.
  private finish(said: string[]) {
    const d = this.dictation;
    this.dictation = null;
    this.waited = null;
    if (!d) return;
    this.show(d, d.hear(said, "", this.selection(), true));
    this.steps.end(this.began, d.text);
    this.on.home();
    this.on.changed();
    this.on.ended?.();
  }

  // follows listens to the Go side while the page is open, and gives what
  // stops it.
  follows(): () => void {
    const loudness = onLoudness((n) => {
      if (this.listening && n.field === this.on.id && n.recording > this.past && (!this.recording || n.recording === this.recording)) this.loud = n.level;
    });
    const dictation = onDictation((d) => {
      if (!this.listening || d.field !== this.on.id || d.recording <= this.past || (this.recording && d.recording !== this.recording)) return;
      if (d.error || d.ended) {
        if (d.error) this.on.problem(sentence(d.error));
        if (d.ended) this.note = sentence(d.ended) + ".";
        this.listening = false;
        this.loud = 0;
        this.finish(d.said ?? this.pieces);
        return;
      }
      this.unheard = d.unheard ? sentence(d.unheard) : "";
      if ((d.asked ?? 0) < this.asked) return;
      this.take(d);
    });
    return () => {
      loudness();
      dictation();
      // A recording is not left running behind another page. One whose
      // words are wanted was ended by leave before.
      if (this.listening) api.cancelListening(this.on.id).catch(() => {});
    };
  }

  // press starts a dictation, or ends the one in hand, keeping what was
  // said.
  async press() {
    if (this.writing) return;
    if (this.listening) return this.keep();
    this.on.pressed?.();
    this.note = "";
    this.unheard = "";
    this.listening = true;
    this.recording = 0;
    this.asked = 0;
    this.pieces = [];
    this.told = Promise.resolve();
    // What is said goes where the cursor is, or where it was when the
    // button was pressed, which a textarea keeps.
    const field = this.field;
    const at = field.selectionEnd;
    this.dictation = new Dictating(field.value, at);
    this.began = field.value;
    this.steps.begin();
    field.focus({ preventScroll: true });
    field.setSelectionRange(at, at);
    const press = ++this.presses;
    try {
      const r = await api.listen(this.on.id, this.on.place);
      if (press !== this.presses) return;
      this.recording = r;
    } catch (e) {
      if (press !== this.presses) return;
      this.listening = false;
      this.finish([]);
      this.on.problem(sentence(e));
    }
  }

  // keep stops listening and keeps everything that was said, the rest
  // written in once the speech model has it.
  keep(): Promise<void> {
    if (this.listening) this.written = this.stop().then(() => this.finish(this.pieces));
    return this.written;
  }

  // stop stops listening and waits for the last words.
  private async stop() {
    this.listening = false;
    this.loud = 0;
    this.writing = true;
    try {
      await this.told;
      // It may have stopped by itself just before, and then says why.
      const d = await api.stopListening(this.on.id);
      this.past = Math.max(this.past, d.recording);
      if (d.recording === this.recording) {
        this.pieces = d.said ?? this.pieces;
        if (d.ended) this.note = sentence(d.ended) + ".";
      }
    } catch (e) {
      this.on.problem(sentence(e));
    }
    this.writing = false;
  }

  // leave ends a dictation whose field is about to be another text's, or
  // to go: the field is not written in any more. It gives the text with
  // the last words in it once they are written down, or nothing when
  // nobody was dictating.
  leave(): Promise<string> | null {
    const d = this.dictation;
    this.dictation = null;
    this.waited = null;
    this.steps = new Undo();
    if (!d) return null;
    if (this.listening) this.written = this.stop();
    return this.written.then(() => {
      d.hear(this.pieces, "", [0, 0], true);
      return d.text;
    });
  }

  // key is told every key while the page is open. Enter and Escape keep
  // what was said, the way the button does. Removing it is Cmd+Z after,
  // one step, so no key throws words away for good. While dictating Tab
  // does nothing: only Enter, Escape and the button end a dictation. It
  // says whether it took the key.
  key = (e: KeyboardEvent): boolean => {
    if (!this.listening) return false;
    if (e.key === "Tab" && !e.isComposing && !e.altKey && !e.metaKey && !e.ctrlKey) {
      e.preventDefault();
      return true;
    }
    if (e.key === "Enter" && !e.isComposing && !e.shiftKey && !e.altKey && !e.metaKey && !e.ctrlKey) {
      e.preventDefault();
      void this.keep();
      return true;
    }
    if (e.key === "Escape" && !e.isComposing) {
      e.preventDefault();
      e.stopPropagation();
      void this.keep();
      return true;
    }
    return false;
  };
}
