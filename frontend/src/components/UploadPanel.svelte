<script lang="ts">
  // What a clip's short says online, where it goes and when, beside the
  // short in the video preview. The words are written by the Go side
  // before anyone types, and every rule about places and days is its own,
  // see uploads.go: this shows what it answers and sends what was changed.
  import { onMount, untrack } from "svelte";
  import type { ClipEntry, UploadChange, UploadChoices } from "../lib/api";
  import { Dictate } from "../lib/dictate.svelte";
  import Busy from "./Busy.svelte";
  import DictateButton from "./Dictate.svelte";
  import Icon from "./Icon.svelte";
  import Info from "./Info.svelte";
  import Pick from "./Pick.svelte";
  import Switch from "./Switch.svelte";

  let {
    clip,
    choices,
    onchange,
    onpolish,
    onclose,
    onopen,
    oncopy,
    onconnect,
    onterms,
    ondictate,
    onproblem,
  }: {
    clip: ClipEntry;
    choices: UploadChoices | null;
    onchange: (clip: ClipEntry, change: UploadChange) => Promise<void>;
    // Has the description rewritten so that it reads well.
    onpolish: (clip: ClipEntry) => Promise<void>;
    onclose: () => void;
    // Opens the short at a service in the browser, copies its link, and
    // opens the settings, where accounts are connected.
    onopen: (service: string) => void;
    oncopy: (link: string) => void;
    onconnect: () => void;
    onterms: () => void;
    // Somebody is about to dictate, and what went wrong as they did.
    ondictate: () => void;
    onproblem: (text: string) => void;
  } = $props();

  const view = $derived(clip.upload);
  // The clip is another object with every change of it, and its key is not.
  const key = $derived(clip.key);
  // What is being uploaded cannot be changed while it is, and what is
  // online is shown as it went.
  const fixed = $derived(!view || view.stand === "uploading" || view.stand === "online");
  const waiting = $derived(!view || !!view.writing);

  // What is typed and not saved yet. It is saved as the field is left.
  type Words = { title?: string; description?: string };
  let typed = $state<Words>({});
  const title = $derived(typed.title ?? view?.title ?? "");
  const description = $derived(typed.description ?? view?.description ?? "");
  const edited = $derived(!!view?.edited || typed.title !== undefined || typed.description !== undefined);

  // Saves what was typed. A description being dictated is saved as that
  // ends.
  async function save(on: ClipEntry = clip): Promise<void> {
    const words = $state.snapshot(typed);
    if (talking()) delete words.description;
    if (words.title === undefined && words.description === undefined) return;
    await onchange(on, words);
    if (typed.title === words.title) delete typed.title;
    if (typed.description === words.description) delete typed.description;
  }

  // Ends a dictation in hand and saves everything typed and said, for
  // Upload to go after it.
  export async function settled(): Promise<void> {
    await d.keep();
    await save();
  }

  // The description is typed and dictated into, see lib/dictate.svelte.ts.
  let field = $state<HTMLTextAreaElement>();
  const d = new Dictate({
    place: "the description of a short",
    field: () => field!,
    changed: () => {
      typed.description = field!.value;
      // The Go side stops polishing words that are typed over.
      if (view?.polishing) void save();
    },
    // What stands in the field is a person's from here, so words still
    // being written for it do not come in under it.
    pressed: () => {
      typed.description = field!.value;
      ondictate();
    },
    ended: () => {
      if (typed.description === (view?.description ?? "")) delete typed.description;
      void save();
    },
    problem: (text) => onproblem(text),
    home: () => {
      const at = document.activeElement;
      if (!at || at === document.body) field?.focus({ preventScroll: true });
    },
  });
  onMount(() => d.follows());
  const talking = () => d.listening || d.writing;

  // What changes the description other than the hand in the field, the
  // words written for it, is a step of the field's undo too.
  let shown = "";
  $effect(() => {
    const now = description;
    const same = shown === key;
    shown = key;
    if (!field || field.value === now) return;
    if (field.value && same) d.steps.did(0, field.value.length, field.value, now, true);
    field.value = now;
  });

  // Undo and Redo of the menu, while the description has the keyboard. It
  // says whether it has it.
  export function undo(how: "undo" | "redo"): boolean {
    if (!field || document.activeElement !== field) return false;
    d.step(how);
    return true;
  }

  // Dictate keeps the focus in the field when pressed with the mouse, so
  // the field's ring does not flash at every press.
  function stay(e: MouseEvent) {
    if (document.activeElement === field) e.preventDefault();
  }

  // Another clip chosen, or the panel closed, leaves the field too. What
  // was being said still goes into the clip it was said for.
  $effect(() => {
    void key;
    const on = untrack(() => clip);
    return () => {
      const last = d.leave();
      const words = $state.snapshot(typed);
      typed = {};
      if (last) void last.then((description) => onchange(on, { ...words, description }));
      else if (words.title !== undefined || words.description !== undefined) void onchange(on, words);
    };
  });

  const change = (what: UploadChange) => void onchange(clip, what);

  async function putBack() {
    await d.keep();
    typed = {};
    await onchange(clip, { back: true });
  }

  // Polish goes over everything typed and said until it is pressed. The
  // field has the keyboard after it, so Cmd+Z brings the words back.
  let pressed = $state(false);
  const polishing = $derived(pressed || !!view?.polishing);
  async function polish() {
    pressed = true;
    field?.focus({ preventScroll: true });
    await settled();
    await onpolish(clip);
    pressed = false;
  }

  const seenBy = [
    { value: "public", label: "Everyone" },
    { value: "unlisted", label: "Only with the link" },
    { value: "private", label: "Only me" },
  ];

  let copied = $state("");
  const id = $props.id();
</script>

<!-- Enter and Escape keep what was said while somebody dictates, and
     Tab waits, see Dictate.key. -->
<svelte:window onkeydowncapture={(e) => d.key(e)} />

<div class="upload" role="group" aria-label="Upload">
  <div class="line">
    <h3>Upload</h3>
    <span class="grow"></span>
    {#if (edited || view?.polished) && !fixed}
      {@const back = view?.polished ? "Put back the description from before Polish" : "Put the suggested words back"}
      <button class="quiet glyph" title={back} aria-label={back} onclick={putBack}>
        <Icon name="back" />
      </button>
    {/if}
    <button class="quiet glyph" title="Close. Escape does the same" aria-label="Close Upload" onclick={onclose}><Icon name="close" /></button>
  </div>
  <label class="words">
    <span class="line"><span class="grow">Title</span><span class="num">{title.length} of 100</span></span>
    <textarea
      class="title"
      title="The title on YouTube. Instagram has none, so there it is the first line of the text, over the description"
      class:waiting={waiting && !title}
      rows="1"
      maxlength="100"
      value={title}
      placeholder={waiting ? "Writing the title" : "Title"}
      readonly={fixed}
      oninput={(e) => (typed.title = e.currentTarget.value.replace(/\s*\n\s*/g, " "))}
      onkeydown={(e) => {
        if (e.key === "Enter") e.preventDefault();
      }}
      onchange={() => void save()}
    ></textarea>
  </label>
  <div class="words tall">
    <div class="line over">
      <label class="grow" for="{id}-description">Description</label>
      {#if !fixed}
        <button
          class="polish"
          title="Rewrites the description so that it reads well and still says the same. Cmd+Z brings yours back"
          disabled={polishing || !description.trim()}
          onclick={polish}
        >
          {#if polishing}<Busy />{/if}
          <Icon name="polish" />{polishing ? "Polishing" : "Polish"}
        </button>
      {/if}
    </div>
    <div class="box">
      <textarea
        id="{id}-description"
        bind:this={field}
        class:waiting={waiting && !description}
        maxlength="2000"
        placeholder={d.listening ? "" : waiting ? "Writing the description" : "Description"}
        readonly={fixed}
        spellcheck="true"
        oninput={() => d.typed(description)}
        onbeforeinput={(e) => d.editing(e)}
        onkeydown={d.moving}
        onblur={() => void save()}
        oncompositionstart={d.compose}
        oncompositionend={d.composed}
      ></textarea>
      {#if !fixed}
        <span class="mic"><DictateButton {d} class="quiet" say="Say what the short is about." onmousedown={stay} /></span>
      {/if}
    </div>
    {#if d.listening && d.unheard}
      <span class="error">{d.unheard}</span>
    {:else if !d.listening && !d.writing && d.note}
      <span>{d.note}</span>
    {/if}
  </div>
  <div class="where">
    {#each view?.places ?? [] as place (place.service)}
      <div class="line place">
        <span class="grow name" title={place.error || place.account}>
          {place.title}
          <span class="muted" class:error={!!place.error}>{place.error || place.account}</span>
        </span>
        {#if place.link}
          <button
            class="quiet glyph"
            title="Copy the link"
            aria-label="Copy the {place.title} link"
            onclick={() => {
              oncopy(place.link!);
              copied = place.link!;
            }}><Icon name={copied === place.link ? "check" : "copy"} /></button
          >
          <button class="link" title={place.link} aria-label="Open on {place.title}" onclick={() => onopen(place.service)}>Open</button>
        {:else if place.stand === "online"}
          <span class="muted">Uploaded</span>
        {/if}
        {#if place.stand === "unconnected"}
          <button class="link" onclick={onconnect}>Connect</button>
        {:else if place.stand !== "online"}
          {#if place.service === "instagram" && view?.day}
            <Info label="About Instagram and days">
              YouTube keeps the short and shows it on the day. Instagram has no days of its own, so the app has to be
              open then. If it was not, the reel goes online as soon as the app opens.
            </Info>
          {/if}
          <Switch on={place.on} label={place.title} disabled={fixed} onswitch={(on) => change({ service: place.service, on })} />
        {/if}
      </div>
    {/each}
    {#if view}
      <div class="line" class:dated={!!view.day && view.stand !== "online"}>
        <span class="muted grow">{view.stand === "online" ? "Uploaded" : "When"}</span>
        {#if view.stand === "online"}
          <span class="num">{view.when}</span>
        {:else}
          <span class="pick day">
            <Pick
              value={view.day ?? ""}
              options={choices?.days ?? []}
              label="Day"
              title="The day it goes online"
              disabled={fixed}
              onpick={(day) => change({ day })}
            />
          </span>
          {#if view.day}
            <span class="pick time">
              <Pick
                value={view.time}
                options={choices?.times ?? []}
                label="Time"
                title="The time it goes online"
                disabled={fixed}
                onpick={(time) => change({ time })}
              />
            </span>
          {/if}
        {/if}
      </div>
      <div class="line">
        <span class="muted grow">Seen by</span>
        <span class="pick seen">
          <Pick
            value={view.day ? "public" : view.seen}
            options={seenBy}
            label="Seen by"
            title={view.day
              ? "On its day YouTube shows it to everyone"
              : "Who sees it on YouTube. Everyone sees a reel on Instagram"}
            disabled={fixed || !!view.day}
            onpick={(seen) => change({ seen })}
          />
        </span>
      </div>
    {/if}
  </div>
  <p class="terms muted">Uploading says this short keeps to <button class="link" onclick={onterms}>YouTube's terms</button>.</p>
</div>

<style>
  .upload {
    container-type: inline-size;
    display: flex;
    flex-direction: column;
    gap: 10px;
    height: 100%;
    /* On an app too short for all of it, it scrolls. The room at the
       sides is for the ring of a field that has the keyboard. */
    overflow-y: auto;
    scrollbar-width: none;
    margin: 0 -3px;
    padding: 0 3px;
    animation: come 0.24s 0.08s ease-out both;
  }

  @keyframes come {
    from {
      opacity: 0;
      transform: translateX(12px);
    }
  }

  h3 {
    margin: 0;
    font-size: var(--size-l);
    font-weight: 600;
  }

  .line {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }

  .grow {
    flex: 1;
    min-width: 0;
    white-space: nowrap;
  }

  .glyph {
    display: flex;
    align-items: center;
    justify-content: center;
    flex: none;
    width: var(--control-h);
    padding: 0;
    color: var(--muted);
  }

  .glyph:hover {
    color: var(--text);
  }

  .upload > .line:first-child {
    flex: none;
    height: var(--control-h);
    gap: 0;
  }

  .words {
    display: flex;
    flex-direction: column;
    gap: 4px;
    flex: none;
    color: var(--muted);
    line-height: 20px;
  }

  .tall {
    flex: 1 0 84px;
    min-height: 0;
  }

  textarea {
    display: block;
    box-sizing: border-box;
    width: 100%;
    padding: 5px 9px;
    border: 1px solid var(--line);
    border-radius: var(--radius-s);
    background: var(--ink-2);
    color: var(--text);
    font: inherit;
    line-height: 20px;
    resize: none;
  }

  .over {
    align-items: flex-end;
  }

  .polish {
    color: var(--text);
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }

  .box {
    position: relative;
    flex: 1;
    min-height: 0;
    display: flex;
  }

  .box textarea {
    padding-right: calc(var(--control-h) + 8px);
  }

  /* Dictate, in the corner of the text it writes into. */
  .mic {
    position: absolute;
    top: 3px;
    right: 3px;
  }

  /* A line, and a second one for a title that needs it. */
  .title {
    field-sizing: content;
    max-height: 52px;
  }

  @supports not (field-sizing: content) {
    .title {
      height: 52px;
    }
  }

  .where {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 8px 24px;
    flex: none;
  }

  .seen {
    width: 164px;
  }

  /* A day and its time side by side need the row, on an app too narrow
     for two of them. */
  @container (max-width: 520px) {
    .where .dated {
      grid-column: 1 / -1;
    }

    .seen {
      width: 104px;
    }
  }

  .where .line {
    height: var(--control-h);
  }

  .name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .name .muted {
    margin-left: 4px;
  }

  .name .error {
    color: var(--err);
  }

  .pick {
    flex: 0 1 auto;
    min-width: 0;
  }

  .day {
    width: 116px;
  }

  .time {
    width: 84px;
  }

  .terms {
    flex: none;
    margin: 0;
    font-size: 12px;
    line-height: 18px;
  }

  @media (prefers-reduced-motion: reduce) {
    .upload {
      animation: none;
    }
  }
</style>
