<script lang="ts">
  // What a clip's short says online, where it goes and when, beside the
  // short in the video preview. The words are written by the Go side
  // before anyone types, and every rule about places and days is its own,
  // see uploads.go: this shows what it answers and sends what was changed.
  import { untrack } from "svelte";
  import type { ClipEntry, UploadChange, UploadChoices } from "../lib/api";
  import Icon from "./Icon.svelte";
  import Info from "./Info.svelte";
  import Pick from "./Pick.svelte";
  import Switch from "./Switch.svelte";

  let {
    clip,
    choices,
    onchange,
    onclose,
    onopen,
    oncopy,
    onconnect,
    onterms,
  }: {
    clip: ClipEntry;
    choices: UploadChoices | null;
    onchange: (clip: ClipEntry, change: UploadChange) => Promise<void>;
    onclose: () => void;
    // Opens the short at a service in the browser, copies its link, and
    // opens the settings, where accounts are connected.
    onopen: (service: string) => void;
    oncopy: (link: string) => void;
    onconnect: () => void;
    onterms: () => void;
  } = $props();

  const view = $derived(clip.upload);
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

  // Saves what was typed, and settles once it is saved, for Upload to go
  // after it.
  export async function save(on: ClipEntry = clip): Promise<void> {
    const words = $state.snapshot(typed);
    if (words.title === undefined && words.description === undefined) return;
    await onchange(on, words);
    if (typed.title === words.title) delete typed.title;
    if (typed.description === words.description) delete typed.description;
  }

  // Another clip chosen, or the panel closed, leaves the field too.
  $effect(() => {
    void clip.key;
    const on = untrack(() => clip);
    return () => {
      void save(on);
      typed = {};
    };
  });

  const change = (what: UploadChange) => void onchange(clip, what);

  async function putBack() {
    typed = {};
    await onchange(clip, { suggested: true });
  }

  const seenBy = [
    { value: "public", label: "Everyone" },
    { value: "unlisted", label: "Only with the link" },
    { value: "private", label: "Only me" },
  ];

  let copied = $state("");
</script>

<div class="upload" role="group" aria-label="Upload">
  <div class="line">
    <h3>Upload</h3>
    <span class="grow"></span>
    {#if edited && !fixed}
      <button class="quiet glyph" title="Put the suggested words back" aria-label="Put the suggested words back" onclick={putBack}>
        <Icon name="back" />
      </button>
    {/if}
    <button class="quiet glyph" title="Close. Escape does the same" aria-label="Close Upload" onclick={onclose}><Icon name="close" /></button>
  </div>
  <label class="words">
    <span class="line"><span class="grow">Title</span><span class="num">{title.length} of 100</span></span>
    <textarea
      class="title"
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
  <label class="words tall">
    <span class="line">Description</span>
    <textarea
      class:waiting={waiting && !description}
      maxlength="2200"
      value={description}
      placeholder={waiting ? "Writing the description" : "Description"}
      readonly={fixed}
      oninput={(e) => (typed.description = e.currentTarget.value)}
      onchange={() => void save()}
    ></textarea>
  </label>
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

  .tall textarea {
    flex: 1;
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
