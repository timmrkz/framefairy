<script lang="ts">
  import { slide } from "svelte/transition";
  import { clock, type ClipEntry, type UploadStand } from "../lib/api";
  import type { Attachment } from "svelte/attachments";
  import type { Arriving, Away } from "../lib/arriving";
  import { hoverClip } from "../lib/hover";
  import { newsShows } from "../lib/removed";
  import Removed from "./Removed.svelte";

  import Busy from "./Busy.svelte";
  import Icon from "./Icon.svelte";
  import type { ClipNumbers } from "./ClipTimeline.svelte";
  import { afterRest } from "../lib/rest";
  import type { Lead } from "../lib/lead";

  let {
    clips,
    live = null,
    arriving = [],
    selected,
    hovered = "",
    onhover,
    removed = {},
    emptied = null,
    coming = 0,
    at = Infinity,
    waiting = true,
    next = null,
    carry = null,
    stopped = null,
    onselect,
    onremove,
    onputback,
    onforget,
    onclosed,
    onheld,
    leads,
    carried: carriedBy,
  }: {
    clips: ClipEntry[];
    // What lets the hand carry a card onto a day, while the days are shown,
    // see lib/carry.svelte.ts.
    carried?: (clip: ClipEntry) => Attachment<HTMLElement>;
    // The chosen clip as the clip timeline has it, its start, length and
    // pieces while an edge or a cut is dragged, so its card follows the
    // hand rather than catching up once the edit is saved.
    live?: ClipNumbers | null;
    // The clips on their way, whoever proposed them, each in its place in
    // the episode among the clips that are there, wearing the work that is
    // being done to it. A clip made by hand is one from the moment I or O
    // is pressed, and a clip the model named is one from the moment it is
    // named. Each hands over to the clip itself, in the same place, when
    // it is written.
    arriving?: Arriving[];
    selected: string;
    // The clip under the hand, here or on either track, and what the hand
    // on a card says about it. A card lit from elsewhere looks the way it
    // does under the pointer.
    hovered?: string;
    onhover?: (key: string, on: boolean) => void;
    // How many clips are on the way: the number the search was asked for,
    // while the transcript is still coming or the search is running. That
    // many rows wait in place, so the list is already the shape it is
    // about to be, and the info mark at the head says what is going on.
    coming?: number;
    // Where in the episode those rows stand: the end of the window being
    // searched. What a search finds lies in its window, so it lands before
    // them, and a clip after the window comes after them. A window drawn
    // between the second clip and the third puts them between the two,
    // and the card that comes takes their place without anything moving.
    at?: number;
    // Whether anything is on its way to fill those rows. They breathe while
    // it is and stand still while nothing is, the way paused work does.
    waiting?: boolean;
    // What the first of those rows is waiting on, while it waits: what is
    // being done, how long is left, and how far it has come, -1 when that
    // is not known. That row wears the work running, because it is where
    // the next clip will appear.
    // still is work that has been told to stop and has not said so yet:
    // it keeps its fill and stops moving, the way Busy draws it.
    next?: { what: string; left: string; fraction: number; still?: boolean } | null;
    // The search's own work, for its cards to wear once no row is left to
    // come: how far the whole search has come and how long it has left.
    // The row that said so went as the last clips were named, with the
    // search at sixty per cent, and its fill went with it, so the search
    // went on with nothing to say how far it was. One of its cards carries
    // it on to the end, the one the Go side marks, see CardView.Carries,
    // and the others wear the beam alone, because a card is not as far
    // along as the search it came from. named is the keys of its clips in
    // the order the model named them, which is the order of their places.
    carry?: { job: string; fraction: number; left: string; still?: boolean; named: string[] } | null;
    // How the last search ended, when it stopped before it was done and
    // nothing is running now. It is said in the row its next clip would
    // have appeared in, the same row that says what a search is doing
    // while it runs, so the end of the story is where the story was told.
    // It stays until a search starts: after a restart too, because the
    // engine keeps it with the episode.
    // It can be removed, so the search is not carried on, and then says
    // Removed and offers itself back while away runs down. Failed is said
    // in red, cut off or called off in the colour of a warning.
    stopped?: {
      what: string;
      left: string;
      full: string;
      failed?: boolean;
      onremove?: () => void;
      away?: Away;
    } | null;
    // The clips just taken out. Each keeps its place in the list for a
    // moment, showing what happened to it and offering it back, so the rows
    // do not jump out from under the pointer.
    // With how many seconds of their time each has used.
    removed?: Record<string, number>;
    // What became of the clips there were, when every one of them was
    // removed and nothing is on its way: said in the first row still to
    // come, the way a search that stopped says so there, so an empty list
    // reads as something that happened rather than something broken.
    // A search that found nothing new says so the same way, with why in
    // full where the pointer reads it. Given fades, the row is news: it
    // runs down the way a removed clip's row does, in a neutral colour,
    // and onend closes it.
    emptied?: {
      what: string;
      left: string;
      full?: string;
      fades?: { spent: number; onend: () => void; onresume: (left: number) => void };
    } | null;
    onselect: (key: string) => void;
    // Takes a clip out of the list. It stays in the plan, so it can come
    // back.
    onremove?: (clip: ClipEntry) => void;
    onputback?: (key: string) => void;
    // A clip taken out whose time to be put back has run out.
    onforget?: (key: string) => void;
    // A clip's row has closed and is gone from the list.
    onclosed?: (key: string) => void;
    // How much time a clip taken out has left, told when the hand leaves
    // its row, because the time stood still while the hand was on it.
    onheld?: (key: string, left: number) => void;
    // Whether the list brings the work into view or a hand leads it. The
    // workspace keeps it, so the list made again remembers the hand.
    leads: Lead;
  } = $props();

  // A search writes each clip the moment it is found, so the list fills in
  // one row at a time and the rows still to come shrink as it does. What
  // is handed in already counts the clips that are there.
  const ghosts = $derived.by(() => {
    const n = Math.max(0, coming - clips.length - arriving.length);
    return Array.from({ length: n }, (_, i) => i);
  });
  const carried = $derived(ghosts.length === 0 ? carry : null);

  // The places a running search's clips take. A search asks for a number
  // of clips, and that many rows stand from the start: the first says
  // what the search is doing, the others wait. Each clip it names comes
  // into the row that says so, the row that says so moves on into the
  // next one waiting, and a card once there stays where it is until the
  // search is over. The list is the same height the whole time and
  // nothing in it moves.
  //
  // A card used to come in at its moment in the episode, which was above
  // the rows waiting or between cards already there, so the rows under it
  // slid down one and the last row waiting closed, every time a clip was
  // named. Tim saw cards replaced rather than filled in, and a stack that
  // never stood still. In the episode's order is where the clips go once
  // the search is over, in one step and without sliding, see rows.
  //
  // A place is kept by the row's key, which is the card's and stays the
  // clip's, in the order the Go side says the search named them, see
  // Job.Named, until the search is over.
  const places = $derived(new Map((carry?.named ?? []).map((key, i) => [key, i])));

  // The one card of the search that wears its fill, which the Go side
  // marks, see CardView.Carries. While no card of the search is on its
  // way, the row still to come wears it, and once one is, that row wears
  // the beam alone, so there is one fill.
  const carrying = $derived(carry ? (arriving.find((a) => a.job === carry.job && a.carries)?.key ?? "") : "");

  // The clips there are and the clips on the way, in the order they are
  // spoken, which is the order of the range picker and the clip timeline.
  //
  // A clip on its way and the clip it becomes are one row, because a card
  // has the key of the clip it becomes from the start, and the clip takes
  // the row over when the list has it. They were two rows, one going and
  // one coming, and between the two the list was a row short for a
  // moment, which the browser answered by pulling a list that was
  // scrolled down back up, every card jumping at once.
  type Row = {
    key: string;
    start: number;
    clip?: ClipEntry;
    arriving?: Arriving;
    ghost?: number;
    // Its place among a running search's rows, see places.
    place?: number;
  };
  const rows = $derived.by((): Row[] => {
    const here = new Set(clips.map((c) => c.key));
    const all: Row[] = [
      ...clips.map((clip) => ({ key: clip.key, start: clip.start, clip })),
      ...arriving.filter((a) => !here.has(a.key)).map((a) => ({ key: a.key, start: a.start, arriving: a })),
    ];
    // The running search's rows stand together where its window is, see
    // at, each card and clip in its place and the rows still to come after
    // them. A row still to come is known by its place, not by how many are
    // left, so the one a clip comes into is the one that goes, and the
    // others keep their rows.
    let taken = 0;
    for (const r of all) {
      const place = places.get(r.key);
      if (place === undefined) continue;
      r.place = place;
      r.start = at;
      taken = Math.max(taken, place + 1);
    }
    for (const g of ghosts) all.push({ key: `ghost-${taken + g}`, start: at, ghost: g, place: taken + g });
    // A row of the search stands before a clip that starts where the
    // window ends, and the search's rows keep their own order.
    const rank = (r: Row) => (r.place !== undefined ? r.place - 1e6 : 0);
    return all.sort((a, b) => a.start - b.start || rank(a) - rank(b));
  });

  // A row that opens or closes takes the space after it with it. The list
  // puts --gap between its rows, and slide alone folds the row's height,
  // padding and border but not that space, which stood until the row was
  // gone and then went in one frame: Tim saw a removed row close to a
  // strip and the list jump up the rest, plan row 2.275. The row's own
  // margin runs from nothing to minus the gap as it folds, so the cards
  // under it move the card and the space together, at one pace.
  function fold(node: Element) {
    const base = slide(node, { duration: 200 });
    return { ...base, css: (t: number, u: number) => `${base.css?.(t, u) ?? ""}; margin-bottom: calc(var(--gap) * ${-u});` };
  }

  // A clip taken out slides away. A clip on the way does not: it becomes
  // the clip itself, in the same place and the same frame, so the list
  // never shows the two of them at once.
  function leave(node: Element, row: Row) {
    return row.clip ? fold(node) : { duration: 0 };
  }

  // A clip on the way that makes the list longer comes in the way a clip
  // that is taken out goes, so a card appearing among the others is seen
  // appearing. One that takes the place of a row still to come is already
  // there, the size it will be: it slid open from nothing while the row it
  // took went at once, so for a moment the list was a row short and every
  // card under it jumped up and slid back down.
  let settled = 0;
  $effect(() => {
    settled = rows.length;
  });
  function enter(node: Element, row: Row) {
    const grows = rows.length > settled;
    return row.arriving && grows ? fold(node) : { duration: 0 };
  }

  // The work in hand stays in view: the block of rows from the first card
  // on its way or row still to come to the last. They stand together, at
  // the window's place in the list, with a clip made by hand wherever its
  // moment is. When the block, with the row above it, fits the column the
  // list moves just far enough to show all of it, and when it does not,
  // the row above it goes to the top. It moves when a card comes or goes or a search starts, never on
  // a report of how far something has come, which would fight a hand that
  // is scrolling. Three rules did this before, one for the row of the next
  // clip as a search began, one for it as each clip landed and one for the
  // last clip, and with several cards on their way each followed a
  // different one, so what was in view depended on which ran last.
  let list = $state<HTMLOListElement>();
  const work = $derived(
    rows.filter((r) => r.arriving || r.ghost !== undefined).map((r) => r.key).join(" "),
  );

  // Unless a hand leads the list, see lib/lead.ts.
  let shown = "";
  let showing = 0;
  const jobs = $derived([...new Set([carry?.job ?? "", ...arriving.map((a) => a.job)])].join(" "));
  $effect(() => {
    const now = work;
    const fresh = leads.jobs(jobs.split(" "));
    if (now === shown && !fresh) return;
    shown = now;
    if (!now || !leads.follows) return;
    // After a row has slid open or closed, 200 ms, so the block is
    // measured where it comes to rest.
    clearTimeout(showing);
    showing = afterRest(showWork, 220);
  });
  // The wheel, a finger and the scroll bar, heard before the list moves.
  $effect(() => {
    const scroller = list?.parentElement;
    if (!scroller) return;
    const take = () => {
      leads.hand();
      clearTimeout(showing);
    };
    const how = { capture: true, passive: true };
    const kinds = ["wheel", "touchmove", "pointerdown"];
    for (const k of kinds) scroller.addEventListener(k, take, how);
    return () => {
      for (const k of kinds) scroller.removeEventListener(k, take, how);
    };
  });
  function showWork() {
    const scroller = list?.parentElement;
    if (!list || !scroller || !leads.follows) return;
    const rowsNow = [...list.querySelectorAll<HTMLElement>(":scope > li.next, :scope > li.ghost")];
    if (!rowsNow.length) return;
    const veil = parseFloat(getComputedStyle(list).paddingTop) || 0;
    const view = scroller.getBoundingClientRect();
    // A row of room above the block, when there is a row above it: a card
    // lands in its place in the episode, which is often just above the
    // rows still to come, and it lands in view rather than just out of it.
    const first = rowsNow[0];
    const above = first.previousElementSibling
      ? first.getBoundingClientRect().top - first.previousElementSibling.getBoundingClientRect().top
      : 0;
    const top = first.getBoundingClientRect().top - above;
    const bottom = rowsNow[rowsNow.length - 1].getBoundingClientRect().bottom;
    const room = view.height - 2 * veil;
    let by = 0;
    if (bottom - top > room || top < view.top + veil) by = top - (view.top + veil);
    else if (bottom > view.bottom - veil) by = bottom - (view.bottom - veil);
    // At once when the system asks for less motion, the way it is asked
    // for everywhere else in the app.
    const calm = matchMedia("(prefers-reduced-motion: reduce)").matches;
    if (Math.abs(by) >= 1) scroller.scrollBy({ top: by, behavior: calm ? "instant" : "smooth" });
  }

  // What a card says of its short online, nothing while nobody asked.
  const uploads: Partial<Record<UploadStand, string>> = {
    waiting: "Uploading",
    uploading: "Uploading",
    scheduled: "Scheduled",
    online: "Uploaded",
    failed: "Not uploaded",
  };
</script>

<ol bind:this={list}>
  {#each rows as row (row.key)}
    {const clip = $derived(row.clip)}
    {const a = $derived(row.arriving)}
    {const g = $derived(row.ghost)}
    {const lead = $derived(g === 0 && !!(next || stopped || emptied))}
    <!-- No row slides to a new place. While a search runs nothing moves,
         see places, and once it is over its clips go to their moments in
         the episode in one step. A list whose cards slid past each other
         read as a list that could not keep still. -->
    <li
      in:enter={row}
      out:leave={row}
      onoutroend={() => clip && onclosed?.(clip.key)}
      data-key={clip?.key ?? a?.key}
      class={{
        ghost: g !== undefined,
        waiting: g !== undefined && !lead && waiting,
        next: !!a || lead,
        current: !!a && a.key === selected,
        "clip-edge": !!a && a.key === selected,
        stopped: !!a?.stopped || (lead && !next && !!stopped),
        failed: !!a?.failed || (lead && !next && !!stopped?.failed),
        told: lead && !next && !stopped && !!emptied?.fades,
        lit: !!clip && clip.key === hovered,
      }}
      style={g !== undefined && !lead ? `--wait-in: ${(row.place ?? g) * 800}ms` : undefined}
      title={lead && !next && !stopped?.away ? (stopped?.full ?? emptied?.full) : undefined}
      aria-live={a || (lead && next) ? "polite" : undefined}
      {@attach clip ? hoverClip(clip.key, onhover) : undefined}
    >
      {#if g !== undefined}
        <!-- A row still to come. They are as many as the search was asked
             for, so the list does not fill out from four rows to twelve,
             and the shimmer over them is the only thing that says it is
             still working. Each row is a step further into the shimmer's
             round than the one above, so every card is tipped at its own
             angle and the light runs down the column rather than the whole
             column being one sheet. The step is a twelfth of the round, and
             twelve is what a search is asked for, so a full list covers the
             round exactly once. The first says what the search is doing,
             or how it ended. -->
        {#if g === 0 && next}
          <Busy fraction={carrying ? -1 : next.fraction} still={next.still} />
          <span class="title">{next.what}</span>
          <span class="meta muted num">{next.left}</span>
        {:else if g === 0 && stopped?.away}
          <Removed
            drain={stopped.away.whole}
            spent={stopped.away.spent}
            together={stopped.away.together}
            onputback={stopped.away.onputback}
            onhold={stopped.away.onhold}
          />
        {:else if g === 0 && stopped}
          <span class="title">{stopped.what}</span>
          <span class="meta muted num">{stopped.left}</span>
          {#if stopped.onremove}
            <button
              class="drop quiet danger"
              title="Remove this search, so it is not carried on"
              aria-label="Remove the search that stopped"
              onclick={() => stopped.onremove?.()}
            >
              <Icon name="trash" />
            </button>
          {/if}
        {:else if g === 0 && emptied}
          {#if emptied.fades}
            <Busy
              drain={newsShows}
              spent={emptied.fades.spent}
              onend={emptied.fades.onend}
              onresume={emptied.fades.onresume}
            />
          {/if}
          <span class="title">{emptied.what}</span>
          <span class="meta muted num">{emptied.left}</span>
        {/if}
      {:else if a}
        {#if a.stopped && a.away}
          <!-- A clip made by hand that stopped, being removed. Its time
               is the episode's, see Episode, so the range picker drops its
               mark at once and leaving the video takes nothing with it. -->
          <Removed
            drain={a.away.whole}
            spent={a.away.spent}
            together={a.away.together}
            onputback={a.away.onputback}
            onhold={a.away.onhold}
          />
        {:else if a.stopped}
          <button class="pick carry" title={a.error} onclick={() => a.oncontinue?.()}>
            <span class="title">{a.what}</span>
            <span class="meta muted num">{a.left}</span>
          </button>
          {#if a.onremove}
            <button
              class="drop quiet danger"
              title={a.byHand ? "Remove this clip, so it is not made" : "Remove this search and the clips it had on the way, so it is not carried on"}
              aria-label={a.byHand ? `Remove the clip that stopped at ${clock(a.start)}` : "Remove the search that stopped"}
              onclick={() => a.onremove?.()}
            >
              <Icon name="trash" />
            </button>
          {/if}
        {:else}
          {const search = $derived(carry && carry.job === a.job ? carry : null)}
          {const own = $derived(carried && a.key === carrying ? carried : null)}
          {const left = $derived(own ? own.left : a.left)}
          {const fill = $derived(search && a.key === carrying ? search : null)}
          <Busy fraction={fill ? fill.fraction : a.fraction} still={a.still || fill?.still} />
          <span class="title">{a.title || a.what}</span>
          <span class="meta muted num">{a.title ? a.what : clock(a.start)}{left ? `, ${left}` : ""}</span>
        {/if}
      {:else if clip && clip.key in removed}
        <Removed
          drain={newsShows}
          spent={removed[clip.key]}
          onputback={() => onputback?.(clip.key)}
          onend={() => onforget?.(clip.key)}
          onresume={(left) => onheld?.(clip.key, left)}
        />
      {:else if clip}
        <!-- Where the clip starts, how long it comes out and in how many
             pieces: the card is the one place that says it. -->
        {const now = $derived(live && live.key === clip.key ? live : null)}
        {const pieces = $derived(now ? now.pieces : clip.segments.length)}
        <button
          class={[
            "pick",
            {
              current: clip.key === selected,
              "clip-edge": clip.key === selected,
            },
          ]}
          onclick={() => onselect(clip.key)}
          {@attach carriedBy?.(clip)}
        >
          <span class="title">{clip.title || clip.slug}</span>
          <span class="meta muted num">
            {clock(now ? now.start : clip.start)}, {now ? now.seconds : Math.round(clip.duration)} s, {pieces}
            {pieces === 1 ? "piece" : "pieces"}
            {#if clip.rendered}<span class="dot ok" title="This clip is rendered"></span>{/if}
            {#if clip.upload && uploads[clip.upload.stand]}
              <span
                class="upload {clip.upload.stand}"
                title={clip.upload.stand === "online" || clip.upload.stand === "scheduled"
                  ? `${uploads[clip.upload.stand]}, ${clip.upload.when}`
                  : uploads[clip.upload.stand]}
                >{clip.upload.stand === "scheduled" ? clip.upload.when?.split(",")[0] : uploads[clip.upload.stand]}</span
              >
            {/if}
          </span>
        </button>
        {#if onremove}
          <button
            class="drop quiet danger"
            title="Take this clip out of the list"
            aria-label="Remove {clip.title || clip.slug}"
            onclick={() => onremove(clip)}
          >
            <Icon name="trash" />
          </button>
        {/if}
      {/if}
    </li>
  {/each}
</ol>

<style>
  /* Every clip is a card of its own with air around it, rather than a row
     in a box. A list of things you pick one of reads as a stack of things,
     not as a block with lines drawn in it, and a card can be picked up by
     the eye at a glance. The space at the top and the bottom is what the
     veil over the ends of the list fades, so at rest nothing is faded and
     a card only goes under it once the list is scrolled. */
  ol {
    list-style: none;
    margin: 0;
    /* No space at the sides: a card ends exactly where the head above it
       and the button beside that end, which is what makes a column read as
       one column. */
    padding: var(--veil, 16px) 0;
    display: flex;
    flex-direction: column;
    gap: var(--gap);
  }

  /* The edge is drawn inside the card rather than around it, so the card's
     content is a whole number of pixels wide whatever the column does. */
  li {
    position: relative;
    /* Brought into view clear of the veil over either end of the list. */
    scroll-margin: var(--veil, 16px) 0;
    border-radius: var(--radius-m);
    background: var(--ink-1);
    box-shadow: inset 0 0 0 1px var(--ink-3);
    overflow: hidden;
  }

  /* The trash can waits until the pointer is on the row, so the list stays
     a list of clips and not a row of buttons. */
  .drop {
    position: absolute;
    top: 50%;
    right: 6px;
    transform: translateY(-50%);
    display: flex;
    align-items: center;
    justify-content: center;
    width: 26px;
    height: 26px;
    padding: 0;
    border: none;
    border-radius: var(--radius-s);
    background: transparent;
    color: var(--muted);
    opacity: 0;
    pointer-events: none;
  }

  li:hover .drop,
  .drop:focus-visible {
    opacity: 1;
    pointer-events: auto;
  }



  .pick {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    justify-content: center;
    gap: 2px;
    width: 100%;
    height: var(--card-h);
    padding: 0 10px;
    border: none;
    border-radius: 0;
    background: transparent;
    text-align: left;
  }

  /* The chosen clip, in the same grey every chosen row in the app uses,
     with the app's own colour down its edge, .clip-edge in app.css, so it
     is plain which card it is without reading any of them. A card under
     the hand, or lit by the hand on its clip somewhere else, takes the
     same grey: a card is lit one way, by the hand or by the keys. The
     hand lit it a step less than the keys did, found by Tim. */
  li:hover .pick,
  li.lit .pick,
  .pick.current,
  .next.current {
    background: var(--ink-3);
  }

  .title {
    font-weight: 600;
    width: 100%;
    padding-right: 26px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .meta {
    display: flex;
    align-items: center;
    gap: 6px;
  }

  /* How its short stands online, in what the card has left. */
  .pick .meta {
    width: 100%;
    white-space: nowrap;
  }

  .upload {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .upload.scheduled {
    color: var(--accent-lit);
  }

  .upload.online {
    color: var(--ok);
  }

  .upload.failed {
    color: var(--err);
  }

  /* A card that is not there yet: the size of a clip, wearing the same
     shimmer as every other place in the app waiting to be filled. */
  .ghost {
    height: var(--card-h);
    background: var(--ink-2);
  }

  /* A row still to come answers the pointer the way a clip's row does,
     a step brighter, because it is already a row of the list. The shimmer
     is the row's own breath and goes on under it, so the two are seen
     together. */
  .ghost:hover {
    background: var(--ink-3);
  }

  .next:hover {
    background: var(--ink-3);
  }

  /* The row the next clip will appear in, saying what it is waiting on,
     laid out as a clip's row is, a line of what and a line of how long. */
  .next {
    /* As tall as a clip, whatever it says, so a clip on its way and the
       clip it becomes are the same card. */
    height: var(--card-h);
    /* Part of the row after it shows below it when it is brought into
       view: a third of a row, past the veil over the foot of the list. */
    scroll-margin-bottom: calc(var(--veil, 16px) + var(--gap) + 20px);
    /* And the clip that landed just above it, which is the one that was
       chosen, stays in view with it. */
    scroll-margin-top: calc(var(--veil, 16px) + var(--gap) + var(--card-h));
    display: flex;
    flex-direction: column;
    justify-content: center;
    gap: 2px;
    padding: 0 10px;
    background: var(--ink-1);
  }
  /* The last row has no row after it to show, so it asks for the veil
     only. Asking for a third of a row that is not there scrolled the list
     into its own padding as a clip landed, and the next change snapped it
     back, every card jumping at once. */
  .next:not(:has(+ li)) {
    scroll-margin-bottom: var(--veil, 16px);
  }

  /* Removed fills the card from edge to edge, the way it fills a clip's
     row, not the card less the room its words keep from the edge. Tim saw
     a strip of the card on either side of a removed search, issue #431. */
  .next:has(> :global(.gone)) {
    padding: 0;
  }


  /* A search that found nothing new: news that runs down and closes, the
     way a removed clip's row does, but in grey, because nothing was taken
     away and nothing went wrong. */
  .told {
    --lit: var(--muted);
    --wash-from: color-mix(in srgb, var(--text) 6%, transparent);
    --wash-to: color-mix(in srgb, var(--text) 12%, transparent);
  }

  /* A search that stopped before it was done: the same row, still, in the
     colour of a warning. Not the red of what was taken away, because
     nothing was lost: Search looks again. */
  .stopped .title {
    color: var(--warn);
  }

  /* One that failed in the red of an error, the way the video's dot in
     the sidebar and the toast that says why are, so the app says one
     thing about it, issue #431. */
  .failed .title {
    color: var(--err);
  }

  /* A clip on the way that stopped is carried on with a click, the one
     thing it offers, laid out as the row it would have been. */
  .carry {
    padding: 0;
  }

  .carry:hover {
    background: transparent;
  }

  /* One line, as tall as every other row, whatever the reason says. The
     whole of it is in the row's title. */
  .stopped .meta {
    display: block;
    width: 100%;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
</style>
