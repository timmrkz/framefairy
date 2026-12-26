<script lang="ts">
  import { onMount, tick } from "svelte";
  import {
    api,
    clock,
    onReportDraft,
    onUndo,
    type ReportDraft,
    type ReportPicture,
  } from "../lib/api";
  import { asking, keyFocus, typing } from "../lib/keys";
  import Removed from "../components/Removed.svelte";
  import { newsShows } from "../lib/removed";
  import Busy from "../components/Busy.svelte";
  import DictateButton from "../components/Dictate.svelte";
  import Icon from "../components/Icon.svelte";
  import Info from "../components/Info.svelte";
  import Confirm from "../components/Confirm.svelte";
  import { toasts } from "../lib/toast.svelte";
  // A line in the app's log. said is the words being dictated here.
  import { said as log } from "../lib/said";
  import { Dictate, sentence } from "../lib/dictate.svelte";
  import { Undo } from "../lib/undo";
  import { afterRest } from "../lib/rest";

  // Report a Problem, in the window Bugs in the sidebar opens: what the
  // person says happened, the pictures they attach, and one button that
  // puts it on the Desktop with the app's log, as the one file they send
  // us. The Go side writes it and shows it in Finder, see report.go,
  // bugs.go and docs/LOGGING.md. Plan rows 2.188 and 2.244. What is
  // written and attached is a draft the Go side keeps until Report, so
  // closing the window loses nothing.

  let what = $state("");
  let making = $state(false);
  // Why a report could not be made, or pictures attached. It is a toast
  // over the window, issue #327: beside the buttons it wrapped over
  // three lines and stood where nothing else was about it. Each time is
  // a toast of its own.
  const oops = (text: string) => toasts.say("report", text);

  let field: HTMLTextAreaElement;
  let report: HTMLButtonElement;

  // Dictate, see lib/dictate.svelte.ts.
  const d = new Dictate({
    id: "report",
    place: "Report a Problem",
    field: () => field,
    changed: () => read(),
    problem: oops,
    pressed: () => unclear(),
    home: () => home(),
  });
  onMount(() => d.follows());

  // The field's text, as it is sent. While somebody dictates it holds
  // what is still being heard too, and Report waits until that is
  // kept.
  const read = () => {
    what = field.value;
    keepText();
  };

  // The field is kept as it changes, a moment after the last change, and
  // at once when the window goes.
  let saving: ReturnType<typeof setTimeout> | null = null;
  let loaded = false;
  function keepText() {
    if (!loaded) return;
    if (saving) clearTimeout(saving);
    saving = afterRest(saveNow, 300);
  }
  function saveNow() {
    if (saving) clearTimeout(saving);
    saving = null;
    if (loaded) api.saveReportText(what).catch(() => {});
  }

  // The pictures attached, in the order they came, and the ones removed
  // a moment ago, by id. A removed one keeps its place, says so
  // and offers itself back, and then the grid closes over it.
  let pictures = $state<ReportPicture[]>([]);
  let removed = $state<Record<string, { picture: ReportPicture }>>({});
  let attaching = $state(false);
  // The pictures on screen: the attached and the removed in their places.
  const tiles = $derived.by(() => {
    const all = [...pictures.map((p) => ({ p, gone: false })), ...Object.values(removed).map((r) => ({ p: r.picture, gone: true }))];
    return all.sort((a, b) => order(a.p.id) - order(b.p.id));
  });
  const order = (id: string) => Number(id.slice(1)) || 0;

  // Whether there is nothing to report: no words and no pictures. Report
  // and Clear are off then, issue #415. Words still being written down
  // after a dictation may be on their way, so Report waits for them
  // rather than being off.
  const nothing = $derived(!what.trim() && pictures.length === 0 && !d.writing);

  // Clear empties the report, the words and every picture, once the box
  // over the page has asked, issue #415. A report that turned out to be
  // for nothing had to be emptied by hand, a picture at a time.
  let clearing = $state(false);
  // What the last Clear took, while Cmd+Z can still bring it back and
  // Cmd+Y take it again, as Tim asked: whether it took words, the
  // pictures, and whether it is undone now. The words go as one step of
  // the field's undo, so the field's Cmd+Z brings them back, and the
  // pictures follow that step. Anything done after it, a letter typed or
  // a picture added or removed, ends it, as in any editor.
  let cleared: { text: boolean; pics: ReportPicture[]; undone: boolean } | null = null;
  const unclear = () => (cleared = null);

  async function clearAll() {
    clearing = false;
    log("report: cleared", { level: "info" });
    // The box lets go of the focus as it closes, and the field can only
    // take it, and its undo the words, once it has.
    await tick();
    const pics = [...pictures];
    removed = {};
    pictures = [];
    field.focus({ preventScroll: true });
    const text = !!field.value;
    if (text) {
      d.steps.did(0, field.value.length, field.value, "", true);
      field.value = "";
    }
    what = "";
    // A save still to come would bring the words back.
    if (saving) clearTimeout(saving);
    saving = null;
    cleared = { text, pics, undone: false };
    try {
      took(await api.clearReport());
    } catch (e) {
      oops(sentence(e));
    }
  }

  // Undo of Clear puts its pictures back one call at a time, and Redo
  // clears with a call of its own. Each waits for the one before to be
  // answered, or a Redo pressed while Undo was still putting pictures
  // back cleared between them, and the pictures put back after it stayed
  // in the report with the words gone, issue #554.
  let turn: Promise<void> = Promise.resolve();

  // Undo and Redo in the Edit menu, and the field's own Cmd+Z. After
  // Clear they bring everything back and clear it again. Otherwise they go
  // to the field, as on every page with no workspace, or Cmd+Z in it
  // would do nothing.
  async function undo(how: "undo" | "redo") {
    if (asking()) return;
    const c = cleared;
    if (!c || c.undone !== (how === "redo")) {
      // The field's own, unless another field has the focus.
      if (document.activeElement === field || !typing()) d.step(how);
      else document.execCommand(how);
      return;
    }
    c.undone = how === "undo";
    log(`report: ${how === "undo" ? "Undo brings back" : "Redo clears again"} the words and ${c.pics.length} pictures`, { level: "info" });
    field.focus({ preventScroll: true });
    if (c.text) d.step(how);
    const before = turn;
    let done = () => {};
    turn = new Promise((r) => (done = r));
    try {
      if (how === "redo") {
        if (saving) clearTimeout(saving);
        saving = null;
        pictures = pictures.filter((p) => !c.pics.some((q) => q.id === p.id));
        await before;
        try {
          took(await api.clearReport());
        } catch (e) {
          oops(sentence(e));
        }
        return;
      }
      pictures = [...pictures, ...c.pics].sort((a, b) => order(a.id) - order(b.id));
      await before;
      let last: ReportDraft | null = null;
      for (const p of c.pics) {
        try {
          last = await api.putBackPicture(p.id);
        } catch (e) {
          oops(sentence(e));
        }
      }
      // A Redo pressed meanwhile has taken the pictures away again, and
      // shows what its clear leaves.
      if (last && c.undone) took(last);
    } finally {
      done();
    }
  }
  onMount(() => onUndo(undo));

  // took shows what the Go side says the draft holds now, with why a
  // picture was left out.
  function took(d: ReportDraft) {
    pictures = d.pictures ?? [];
    for (const id of Object.keys(removed)) if (pictures.some((p) => p.id === id)) delete removed[id];
    if (d.error) oops(d.error.endsWith(".") ? d.error : d.error + ".");
  }

  // A drop says what came of it on its own.
  function dropped(d: ReportDraft) {
    unclear();
    took(d);
  }

  async function attach() {
    if (attaching) return;
    unclear();
    attaching = true;
    try {
      took(await api.attachPictures());
    } catch (e) {
      oops(sentence(e));
    } finally {
      attaching = false;
      home();
    }
  }

  // stay keeps the focus in the field when Dictate or Attach is pressed
  // with the mouse. WebKit takes it from the field to nothing and the page
  // gave it back, so the field's ring went out and came back: Tim saw it
  // flash at every press of the microphone (30 October). Chromium gives
  // the button the focus instead. The keyboard still reaches both.
  function stay(e: MouseEvent) {
    if (document.activeElement === field) e.preventDefault();
  }

  // home gives the focus back to the field when nothing has it, the way
  // a Mac app gives it back to where it was when a panel closes. A
  // button pressed with the mouse takes none in WebKit, so Attach left it
  // on nothing, and with it the keys: Tim attached a recording while he
  // dictated, ended with Escape, and Tab and the arrows did nothing (30
  // October).
  function home() {
    const at = document.activeElement;
    if (!at || at === document.body) field.focus({ preventScroll: true });
  }

  function removePicture(p: ReportPicture) {
    unclear();
    removed[p.id] = { picture: p };
    pictures = pictures.filter((q) => q.id !== p.id);
    api.removePicture(p.id).then(took, (e) => oops(sentence(e)));
  }

  // The picture is back in its place at once, the way a removed one goes
  // at once, so nothing closes over it while the Go side answers. Turned
  // away, at ten pictures, it stands as removed again.
  function putBack(id: string) {
    const r = removed[id];
    if (!r) return;
    unclear();
    pictures = [...pictures, r.picture];
    delete removed[id];
    const again = () => {
      if (!pictures.some((p) => p.id === id)) removed[id] = r;
    };
    api.putBackPicture(id).then(
      (d) => {
        took(d);
        again();
      },
      (e) => {
        pictures = pictures.filter((p) => p.id !== id);
        again();
        oops(sentence(e));
      },
    );
  }

  // A picture or a recording pasted into the field is attached, the way
  // Mail takes one. Text pastes as text.
  function pasted(e: ClipboardEvent) {
    const files = [...(e.clipboardData?.files ?? [])].filter((f) => f.type.startsWith("image/") || f.type.startsWith("video/"));
    if (files.length === 0) return;
    e.preventDefault();
    unclear();
    for (const f of files) {
      const reader = new FileReader();
      reader.onload = () => {
        const data = String(reader.result).replace(/^data:[^,]*,/, "");
        api.attachPasted(f.name || "Pasted picture.png", data).then(took, (err) => oops(sentence(err)));
      };
      reader.readAsDataURL(f);
    }
  }

  // Delete or Backspace on a tile removes its picture.
  function tileKey(e: KeyboardEvent, p: ReportPicture) {
    if (e.key === "Delete" || e.key === "Backspace") {
      e.preventDefault();
      removePicture(p);
    }
  }

  // typed follows an edit the person made.
  function typed() {
    unclear();
    d.typed(what);
  }

  // Enter and Escape keep what was said while somebody dictates, see
  // Dictate.key, and Tab is the page's.
  function key(e: KeyboardEvent) {
    if (d.key(e)) return;
    if (e.key === "Tab" && !e.isComposing && !e.altKey && !e.metaKey && !e.ctrlKey) tab(e);
  }

  // Tab goes from the field to Report, then through the pictures and
  // back to the field, and Shift+Tab the other way, issue #404. Tim ends
  // a dictation with Enter and makes the report with Tab and Enter. macOS
  // only tabs between buttons when full keyboard access is on, so WebKit
  // passed over Report to the first picture, or with none to nothing on
  // the page. The page moves the focus itself, as Confirm.svelte does.
  // While dictating Tab does nothing: only Enter, Escape and the button
  // end a dictation, as Tim asked.
  const stops = () => [field, report, ...document.querySelectorAll<HTMLElement>(".pictures figure, .pictures button.back")];
  const named = (e: Element | null) => (e === field ? "the field" : e === report ? "Report" : (e?.getAttribute("aria-label") ?? e?.textContent?.trim() ?? "nothing"));
  function tab(e: KeyboardEvent) {
    const here = document.activeElement as HTMLElement | null;
    if (!here || !stops().includes(here)) return;
    e.preventDefault();
    const open = stops().filter((s) => s === here || !(s as HTMLButtonElement).disabled);
    const next = open[(open.indexOf(here) + (e.shiftKey ? -1 : 1) + open.length) % open.length];
    keyFocus(next);
    if (next !== here) log(`report: ${e.shiftKey ? "Shift+Tab" : "Tab"} moved the focus from ${named(here)} to ${named(next)}`);
  }

  // The draft from before, the window's last time open or the app's last
  // run, and what a drop on the window attaches.
  onMount(() => {
    api
      .reportDraft()
      .then((draft) => {
        if (draft.text && !what) {
          field.value = draft.text;
          what = draft.text;
        }
        took({ ...draft, error: "" });
      })
      .catch(() => {})
      .finally(() => (loaded = true));
    const noDraft = onReportDraft(dropped);
    const leave = () => saveNow();
    window.addEventListener("pagehide", leave);
    return () => {
      noDraft();
      window.removeEventListener("pagehide", leave);
      saveNow();
    };
  });

  async function make() {
    if (making) return;
    making = true;
    d.note = "";
    // Pressed while the last words of a dictation are written down, it
    // shows it is making the report at once and waits for them, so they
    // are in it, issue #404.
    if (d.writing) log("report: Report waits for the last words of the dictation", { level: "info" });
    await d.written;
    // Nothing was said after all, so there is nothing to report.
    if (!what.trim() && pictures.length === 0) {
      making = false;
      return;
    }
    // Nothing is kept from here: the Go side lets go of the draft and
    // closes the window, which would otherwise keep the text again as it
    // went.
    if (saving) clearTimeout(saving);
    saving = null;
    loaded = false;
    try {
      // Finder shows the report, and the Go side closes this window.
      await api.reportProblem(what, "");
      // The report holds it all, and the next one starts empty.
      field.value = "";
      what = "";
      d.steps = new Undo();
      pictures = [];
      removed = {};
    } catch (e) {
      oops(e instanceof Error ? e.message : String(e));
    } finally {
      making = false;
      loaded = true;
    }
  }
</script>

<svelte:window onkeydowncapture={key} />

<section class="scroll">
  <div class="card">
    <div class="item">
      <!-- A plain textarea: the browser draws the cursor, moves it and
           scrolls, and lib/dictating.ts says what a dictation does to the
           text. -->
      <div class="box">
        <textarea
          class="telling selectable"
          bind:this={field}
          readonly={making}
          aria-label="What happened"
          placeholder={d.listening ? "" : "What happened, and what were you doing when it did?"}
          spellcheck="true"
          oninput={typed}
          onbeforeinput={(e) => d.editing(e, undo)}
          onkeydown={d.moving}
          oncompositionstart={d.compose}
          oncompositionend={d.composed}
          onpaste={pasted}
        ></textarea>
      </div>
    </div>
    <div class="item">
      <DictateButton {d} say="Say what happened." onmousedown={stay} disabled={making} />
      <button
        class="act square attach"
        onmousedown={stay}
        onclick={attach}
        disabled={attaching || making}
        aria-label="Attach screenshots or recordings"
        title="Attach screenshots or screen recordings. You can also drop them on this window or paste them"
      >
        {#if attaching}<Busy />{/if}
        <Icon name="attach" />
      </button>
      <!-- Only what the microphone hears, and why a recording stopped by
           itself. What the buttons are doing shows on the buttons, how the
           page works is in the info mark, and what went wrong is a toast.
           Tim found standing lines there read as news that was not true
           yet. -->
      <div class="words">
        {#if d.listening && d.unheard}
          <span class="error selectable">{d.unheard}</span>
        {:else if !d.listening && !d.writing && d.note}
          <span>{d.note}</span>
        {/if}
      </div>
      <!-- Beside the button rather than in the card's corner, where it
           pushed the field off the middle of its row, and always there,
           as Tim asked, since what goes in a report is worth seeing
           before it is made. -->
      <span class="ask always">
        <Info label="How a report works" side="right">
          Say what happened with the microphone, or type it. Enter or Escape keeps what you said, and Cmd+Z undoes it. Attach
          screenshots or screen recordings with the paperclip, by dropping them on this window or by pasting them, up
          to ten of 10 MB each.
          What you write and attach stays here when you close the window, and Clear empties it all after asking, which Cmd+Z undoes. Report saves one zip file on the Desktop,
          shows it in Finder and closes this window. It holds what you wrote, the pictures and recordings without what
          else their files hold, like a place or a device, the app's log, which build this is, what Mac it runs on and your settings. Never a video, its
          words or its captions, and your home folder is written as ~. You can look inside before you send it.
        </Info>
      </span>
      <!-- Clear and then Report, the buttons of words on the right as the
           buttons of icons are on the left, as Tim asked. Clear asks
           first and Cmd+Z undoes it, so a slip of the hand costs nothing. -->
      <button
        class="act danger clear"
        onclick={() => (clearing = true)}
        disabled={nothing || making || d.listening || d.writing || attaching}
        title="Empties this report, what you wrote and everything attached, after asking"
      >
        Clear
      </button>
      <button bind:this={report} class="act primary report" onclick={make} disabled={nothing || making || d.listening || attaching} title="Saves the report on the Desktop, shows it in Finder and closes this window">
        {#if making}<Busy />{/if}
        {making ? "Making…" : "Report"}
      </button>
    </div>
  </div>
  {#if tiles.length > 0}
    <!-- The pictures attached, in the order they came, each with a bin
         on hover. A removed one keeps its place for a moment, says so and
         offers itself back, the way a removed clip's row does. -->
    <div class="shots">
    <ul class="pictures" aria-label="Pictures">
      {#each tiles as t (t.p.id)}
        <li class="tile" data-id={t.p.id}>
          {#if t.gone}
            <!-- Go keeps a picture removed until the next report, and
                 Cmd+Z puts it back however long ago, so the tile's time
                 decides nothing: it is news, shown as long as news is. -->
            <Removed
              tile
              drain={newsShows}
              onputback={() => putBack(t.p.id)}
              onend={() => delete removed[t.p.id]}
            />
          {:else}
            <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
            <figure
              tabindex="0"
              title={t.p.name}
              aria-label={t.p.recording ? `${t.p.name}, a recording of ${clock(t.p.seconds ?? 0)}` : `${t.p.name}, ${t.p.width} by ${t.p.height}`}
              onkeydown={(e) => tileKey(e, t.p)}
            >
              <img src="/report-picture?id={t.p.id}" alt={t.p.name} draggable="false" />
              {#if t.p.recording}
                <!-- How long a recording is, in the corner Photos and
                     Finder show it in. -->
                <span class="length">{clock(t.p.seconds ?? 0)}</span>
              {/if}
            </figure>
            <button class="glyph small quiet danger bin" title="Remove" aria-label="Remove {t.p.name}" onclick={() => removePicture(t.p)}>
              <Icon name="trash" />
            </button>
          {/if}
        </li>
      {/each}
    </ul>
    </div>
  {/if}
  {#if clearing}
    <Confirm title="Clear the report?" oncancel={() => (clearing = false)}>
      <p>Everything you wrote and attached will be deleted. You can undo it with Cmd+Z.</p>
      {#snippet actions()}
        <button onclick={() => (clearing = false)}>Cancel</button>
        <button class="danger" onclick={clearAll}>Clear</button>
      {/snippet}
    </Confirm>
  {/if}
</section>

<style>
  /* The same page as the settings and the updates, kept to a width that
     reads, in the middle of the app. */
  section {
    padding: var(--gap) var(--edge) var(--edge);
    display: flex;
    flex-direction: column;
    gap: var(--gap);
    flex: 1;
    min-height: 0;
    width: 100%;
    max-width: 880px;
    margin: 0 auto;
  }

  /* The card and the pictures keep their own height, and the page
     scrolls once the pictures reach past the window's foot. Left to
     shrink, the card gave way to the pictures and its field was
     squeezed to nothing behind the buttons. */
  section > :global(*) {
    flex: none;
  }

  .always {
    opacity: 1;
    pointer-events: auto;
  }

  /* A field of ten whole lines of the card's 19 px, with the padding of a
     control round them. */
  .box {
    position: relative;
    flex: 1;
    display: flex;
  }

  .telling {
    flex: 1;
    height: calc(10 * 19px + 2 * 8px + 2px);
    box-sizing: border-box;
    overflow-y: auto;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    font: inherit;
    line-height: 19px;
    color: inherit;
    background: var(--ink-2);
    border: 1px solid var(--line);
    border-radius: var(--radius-s);
    padding: 8px 12px;
    margin: 0;
    resize: none;
  }

  /* What the field is for, before anything is in it, in the grey it had
     before the field was a textarea. */
  .telling::placeholder {
    color: var(--muted);
  }

  .act {
    flex: none;
  }

  /* The paperclip is square like the microphone beside it, as tall as
     every control in the row and as wide. */
  .act.square {
    width: var(--control-h);
    padding: 0;
  }

  .act.square {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 6px;
  }

  /* The pictures under the card, a space below it, in tiles of one size
     with a space between them: three across, four once the page is wide
     enough for four of 150 px. Every tile has the shape 16 to 10, the
     picture whole inside it. A tile's width and height are rounded down
     to whole pixels, so every tile and the bin in its corner stand on
     whole pixels, and what that leaves, less than a pixel a tile, stays
     at the end of the row. The width is worked out from the room the
     page has, 100cqw of .shots, in the stylesheet. */
  .shots {
    container: shots / inline-size;
  }

  .pictures {
    --cols: 3;
    --tile-w: round(down, calc((100cqw - (var(--cols) - 1) * var(--gap)) / var(--cols)), 1px);
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    grid-template-columns: repeat(var(--cols), var(--tile-w));
    grid-auto-rows: round(down, calc(var(--tile-w) * 10 / 16), 1px);
    gap: var(--gap);
  }

  @container shots (min-width: 636px) {
    .pictures {
      --cols: 4;
    }
  }

  .tile {
    position: relative;
    min-width: 0;
  }

  .tile figure {
    margin: 0;
    position: absolute;
    inset: 0;
    background: var(--ink-2);
    border: 1px solid var(--line);
    border-radius: var(--radius-s);
    overflow: hidden;
  }

  .tile figure:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 1px;
  }

  /* The picture fills the tile's inside and is fitted into it whole, in
     its middle, as large as the tile lets it be, small ones too. Sized by
     max-width and max-height in a grid, it was drawn at its own size and
     cut off, a strip of a tall one or a corner of a small one. */
  .tile img {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    object-fit: contain;
    display: block;
  }

  /* The bin in the tile's top right corner, only while the pointer is on
     the tile or the keyboard is in it. It is the quiet trash can of every
     list, with no box of its own: on a solid grey square it looked pasted
     on, Tim found, next to how it looks under the hand. A shade falls
     from that corner instead, so it reads on any picture, and the tile's
     edge lifts the way a row's does. It is the sidebar's bin, 24 px
     square and 6 px in from the corner, see .tools in App.svelte, and
     close to the clip list's. A space in, and as tall as a control, it
     stood too far into the picture, Tim found. */
  .tile .bin {
    position: absolute;
    top: 6px;
    right: 6px;
    width: 24px;
    height: 24px;
    opacity: 0;
    pointer-events: none;
    color: var(--text);
  }

  /* A recording's length, at the foot of the tile on the right, the way
     Photos and Finder show a video's, on a shade of its own so it reads
     on any frame. */
  .tile .length {
    position: absolute;
    right: 0;
    bottom: 0;
    padding: 12px var(--gap) 4px 16px;
    font-size: var(--size-s);
    line-height: 16px;
    font-variant-numeric: tabular-nums;
    color: var(--text);
    background: radial-gradient(circle at 100% 100%, var(--backdrop), transparent 100%);
    pointer-events: none;
  }

  .tile figure::after {
    content: "";
    position: absolute;
    inset: 0;
    background: radial-gradient(circle at 100% 0, var(--backdrop), transparent calc(3 * var(--control-h)));
    opacity: 0;
    pointer-events: none;
  }

  .tile:hover figure,
  .tile:focus-within figure {
    border-color: var(--faint);
  }

  .tile:hover figure::after,
  .tile:focus-within figure::after,
  .tile:hover .bin,
  .tile:focus-within .bin {
    opacity: 1;
  }

  .tile:hover .bin,
  .tile:focus-within .bin {
    pointer-events: auto;
  }

</style>
