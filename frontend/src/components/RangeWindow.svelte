<script lang="ts">
  // The whole episode as one slim track: the ruler, the clips as marks and
  // the playhead, which a press anywhere takes hold of. While clips are
  // being found, the window they are found in is drawn over the track.
  // At rest the window is not drawn at all, only marked at its corners: a
  // bar on the top border and one on the bottom border, over them, with a
  // triangle at each end whose tip reaches into the track.
  // Laid over a short episode searched whole, the window hid every clip
  // just found, and a frame round it read as the same window, so nothing
  // of the mark lies over the track but the tips. It says where Search looks
  // next, which the Go side decides, see window.go, or where
  // Continue carries on a search that stopped. Moved off that, the search
  // is set aside and Search starts afresh where it is, see aside in
  // Episode.svelte. A triangle
  // drags its edge, a bar drags the whole window, and a double-click puts
  // it back where the app would have it. While clips are found the mark
  // turns into the window, and back into the mark when they are. Nothing
  // on the range picker says what has been searched: any part can be
  // searched, as often as anyone likes.
  import { onMount } from "svelte";
  import { fade } from "svelte/transition";
  import { clock } from "../lib/api";
  import { hoverClip } from "../lib/hover";
  import Busy from "./Busy.svelte";
  import Info from "./Info.svelte";
  import Playhead from "./Playhead.svelte";
  import { scrub as scrubPlayhead } from "../lib/scrub";
  import { dragStep, fitsAt, pickerSteps, rulerStep, timeWidth } from "../lib/ruler";

  let {
    duration,
    from = 0,
    to = 0,
    shown = false,
    marks = [],
    selected = "",
    hovered = "",
    onhover,
    onmark,
    playhead = -1,
    onseek,
    onhold,
    dimmed = false,
    locked = false,
    onmove,
    onreset,
    least = 0,
    leastSays = "",
    most = Infinity,
    rounds = [],
    reachSays = "",
    resumes = false,
    unheard = [],
    unheardLit = -1,
    unheardOn = -1,
    part = null,
    partWaiting = false,
    partKey = "",
    onhoverunheard,
  }: {
    duration: number;
    // The window of the search in hand, drawn while shown, and fading out
    // from the frame it no longer is: Cancel pressed, or its search ended.
    from?: number;
    to?: number;
    shown?: boolean;
    marks?: {
      key: string;
      start: number;
      end: number;
      rendered: boolean;
      // A clip on its way, where its card says it lies. It keeps its mark
      // when it is written, because its card has the key of the clip.
      arriving?: boolean;
    }[];
    selected?: string;
    // The clip under the hand, here, on the clip timeline or in the clip
    // list. Its mark is lit the way it is under the pointer.
    hovered?: string;
    onhover?: (key: string, on: boolean) => void;
    onmark?: (key: string) => void;
    playhead?: number;
    onseek?: (time: number) => void;
    // The hand has taken hold of the playhead, or let go of it, so a play
    // can wait under the hand, see hold in Player.svelte.
    onhold?: (held: boolean) => void;
    // Whether the playhead is on the video rather than on the chosen clip,
    // so the chosen clip's mark is drawn dimmed, as its frame is.
    dimmed?: boolean;
    // Clips are being found for the window, which wears the shimmer.
    locked?: boolean;
    // The window at rest dragged by its outline, with where its edges are
    // now, while the hand moves, and done when it lets go. What it may be
    // is the workspace's to say, which gives back where it put it.
    onmove?: (from: number, to: number, done: boolean) => void;
    // A double-click on the outline, which puts the window back where the
    // app would have it.
    onreset?: () => void;
    // The shortest the window may be, with room for the clips asked for,
    // and the longest, as much as the model reads at once, each with what
    // it is in words, said on the handle that runs into it.
    least?: number;
    leastSays?: string;
    most?: number;
    reachSays?: string;
    // The round steps a dragged edge may land on, as Go sends them, see
    // dragStep in lib/ruler.ts.
    rounds?: readonly number[];
    // A search stands stopped on the window, so the mark is where Continue
    // carries it on rather than where Search looks.
    resumes?: boolean;
    // The parts of the video not transcribed yet, always, so where a search
    // has to transcribe first, and how much is left to Transcribe whole
    // video, is seen without opening the cards of what was said. Tim
    // picked dots on what is not transcribed over dots on what is: a
    // video transcribed to its end is a plain range picker, issue #432.
    unheard?: [number, number][];
    // The one of them whose card is under the hand, lit a step.
    unheardLit?: number;
    // The one whose card the playhead is in, lit the same way.
    unheardOn?: number;
    // The part of the video Transcribe whole video works on, or nothing.
    // It is framed, breathing and shedding the motes, the way the window
    // of a search is while it hears, over the dots of that part, which
    // still say what is not transcribed yet. Tim's pick on #458.
    // When it goes, on Stop transcribing, everything in it stands still
    // where it is and it fades, so nothing moves on after the press.
    // While the work waits its turn, behind a search, a clip made by hand
    // or anything else that has the hearing, it keeps its breath, dimmed,
    // and sheds no motes: the work is on hold, not gone. Tim's report of
    // 23 October. partKey names the work, so the frame of the next work
    // is a frame of its own and never the one still fading.
    part?: [number, number] | null;
    partWaiting?: boolean;
    partKey?: string;
    // The one of them under the hand here, by its place among them, or -1,
    // so its card is lit too, while the cards are open.
    onhoverunheard?: (index: number) => void;
  } = $props();

  // What the mark is, in its titles.
  const says = $derived(resumes ? "Where Continue carries on the search that stopped" : "Where Search looks next");

  let track: HTMLDivElement;
  let width = $state(0);

  // Everything on the track is placed by the stylesheet, in whole pixels.
  // In shares of the width the window and its edges land on halves of a
  // pixel, which is what made one border of the window look thicker than
  // the others, so a place is its share of the track's width rounded,
  // round(share * 100cqw, 1px), see .track and .over. It was worked out
  // here from the width a ResizeObserver read, which comes a frame after
  // the layout, so while the app was resized every mark, the window, the
  // playhead and the minutes moved a frame behind the track they stand
  // on. The stylesheet places them in the same pass as the track.
  // share is where a moment is, as a share of the episode. inner is the
  // track's own width from inside .over, which is its border wider.
  function share(t: number): number {
    return Math.min(Math.max(t, 0), duration) / Math.max(duration, 0.001);
  }
  const inner = "(100cqw - 2px)";
  // Pixels a second, for a drag, which reads it as the hand moves.
  const scale = $derived(width / Math.max(duration, 0.001));
  function on(t: number, of = "100cqw"): string {
    return `round(${share(t)} * ${of}, 1px)`;
  }

  const whole = $derived(from <= 0.5 && to >= duration - 0.5);

  // Where the window is drawn, beside the track rather than in it, in the
  // box the track and its border fill. An edge on a minute is drawn on
  // that minute's line: the line is the pixel after the moment's own, the
  // track's border being the first, so the window reaches over it at its
  // end and starts on it at its start, and both edges sit on their lines
  // alike. It was one short at the end, so the end missed its line and
  // the start did not. A window that starts or ends with the episode
  // reaches the outside of the border and takes its round corner, so it
  // lies on the range picker's own edge rather than inside it.
  // A frame is never narrower than its line, and it is laid from its end,
  // so a part of the whole video running out keeps its end where it is
  // and ends as one line of the frame's width, see .window below. Laid
  // from its start, a frame narrower than its two lines took the room of
  // both and stepped past the part's end, Tim's report of 19 November.
  function frameOver(a: number, b: number) {
    const first = a <= 0.5;
    const last = b >= duration - 0.5;
    const left = first ? "0px" : `(${on(a, inner)} + 1px)`;
    const right = last ? "100cqw" : `(${on(b, inner)} + 2px)`;
    const wide = `max(calc(${right} - ${left}), var(--frame-line))`;
    return { style: `--frame-w: ${wide}; left: calc(${right} - var(--frame-w)); width: var(--frame-w)`, first, last };
  }
  const frame = $derived(frameOver(from, to));
  // Each time the search's window is shown is a frame of its own, so a
  // search started while the frame of the last one still fades never takes
  // that frame over, the way partKey keeps the part's apart.
  let shownTimes = 0;
  const shownKey = $derived(shown ? ++shownTimes : shownTimes);
  // The part Transcribe whole video works on, framed the way the window of
  // a search is while it hears, Tim's pick on #458.
  const partFrame = $derived(part ? frameOver(part[0], part[1]) : null);
  // A frame of work going, the part's or the search's window: its breath
  // and its motes stop where they are, and it fades from however bright
  // the breath had it. The fade is an animation of its own over the
  // breath's, so it starts from there and does not jump to full first.
  // Slower than a toast's, because it is a frame leaving the middle of the
  // workspace, not a note in its corner, and Tim found both went
  // abruptly, the part's on 23 October and the search's window on 24
  // October.
  function going(node: Element) {
    node.classList.add("going");
    return fade(node, { duration: 400 });
  }
  onMount(() => {
    // Nothing measured while the workspace is put away, see App.svelte.
    const observer = new ResizeObserver(() => {
      if (track.isConnected && track.clientWidth) width = track.clientWidth;
    });
    observer.observe(track);
    return () => observer.disconnect();
  });

  // Dragging the playhead, the same way as on the clip timeline, see
  // lib/scrub.ts. A press anywhere on the track takes hold of it, a clip's
  // mark too, and so does the line past the track's border, and the video
  // preview follows the hand. A press on a mark let go where it was
  // pressed chooses its clip.
  let scrubbing = $state(false);

  function scrub(event: PointerEvent) {
    if (event.button !== 0) return;
    event.preventDefault();
    // Keeping the press from selecting text also keeps it from taking the
    // focus away, which every other click in the app does. A field that
    // kept it, Target say, took the I and O meant for the playhead just
    // put here.
    const focused = document.activeElement as HTMLElement | null;
    if (focused && focused !== document.body) focused.blur();
    scrubPlayhead(
      event,
      timeAt,
      (t) => onseek?.(t),
      (held) => {
        scrubbing = held;
        onhold?.(held);
      },
      tapped(event),
    );
  }

  // What a press let go where it was pressed does: on a clip's mark it
  // chooses the clip. The track holds the pointer from the press on, so
  // the mark's own click cannot be relied on to come, see the mark.
  function tapped(event: PointerEvent): (() => void) | undefined {
    const key = (event.target as Element | null)?.closest?.<HTMLElement>(".clipmark")?.dataset.key;
    return key !== undefined && onmark ? () => onmark(key) : undefined;
  }

  // The step of the ruler, a line every so often, see ticks below. A
  // dragged edge lands on its lines.
  const ruled = $derived(
    duration > 0 && width > 0 ? rulerStep(duration, width, timeWidth(clock(duration)), pickerSteps(duration)) : 0,
  );

  // An edge dragged lands on a round step, so a window is something that
  // can be said out loud, and every line of the ruler is one of its
  // places, see dragStep in lib/ruler.ts. The ends of the episode win over
  // it. The window snapped this way before it was taken away, and Tim
  // missed it.
  const grid = $derived(ruled > 0 ? dragStep(rounds, duration, width, ruled) : 0);

  function round(t: number): number {
    return grid > 0 ? Math.round(t / grid) * grid : Math.round(t);
  }

  // Dragging the window at rest by its outline: a bar moves all of it, a
  // handle one edge. It follows the hand the whole way, so the Search button's
  // title and the Target's suggestion say where it is while it moves.
  let moving = $state<"" | "move" | "from" | "to">("");

  function grabWindow(what: "move" | "from" | "to", event: PointerEvent) {
    if (event.button !== 0 || !onmove) return;
    event.preventDefault();
    event.stopPropagation();
    const focused = document.activeElement as HTMLElement | null;
    if (focused && focused !== document.body) focused.blur();
    const target = event.currentTarget as HTMLElement;
    target.setPointerCapture(event.pointerId);
    const startX = event.clientX;
    const was = { from, to };
    const place = (clientX: number): [number, number] => {
      const by = (clientX - startX) / Math.max(scale, 1e-9);
      if (what === "from") return [startAt(was.to, Math.max(round(was.from + by), 0)), was.to];
      if (what === "to") return [was.from, endAt(was.from, Math.min(round(was.to + by), duration))];
      // Moved whole, the start lands on the step and the window keeps
      // its length.
      const size = was.to - was.from;
      const start = Math.min(Math.max(round(was.from + by), 0), Math.max(duration - size, 0));
      return [start, start + size];
    };
    moving = what;
    const move = (e: PointerEvent) => {
      const was = held;
      held = "";
      const placed = place(e.clientX);
      if (held && held !== was) knocked();
      onmove?.(...placed, false);
    };
    const up = (e: PointerEvent) => {
      target.removeEventListener("pointermove", move);
      target.removeEventListener("pointerup", up);
      target.removeEventListener("pointercancel", up);
      moving = "";
      onmove?.(...place(e.clientX), true);
      held = "";
    };
    target.addEventListener("pointermove", move);
    target.addEventListener("pointerup", up);
    target.addEventListener("pointercancel", up);
  }

  // The shortest a window may be, never longer than the episode, and the
  // furthest an end may go from its start, as far as the model reads.
  const shortest = $derived(Math.min(Math.max(least, 0), duration));

  // What holds a handle back while it is dragged, so the marks can say so.
  let held = $state<"" | "least" | "reach">("");

  // An edge held back stops exactly at its limit. The limit is a wall, and
  // a wall wins over the step: stopping at the step before it would give
  // away room the model has, or leave too little for the clips.
  function endAt(start: number, want: number): number {
    const lo = Math.min(start + shortest, duration);
    const hi = Math.min(start + most, duration);
    if (want > hi) {
      held = "reach";
      return hi;
    }
    if (want < lo) {
      held = "least";
      return lo;
    }
    return want;
  }

  function startAt(end: number, want: number): number {
    const lo = Math.max(end - most, 0);
    const hi = Math.max(end - shortest, 0);
    if (want < lo) {
      held = "reach";
      return lo;
    }
    if (want > hi) {
      held = "least";
      return hi;
    }
    return want;
  }

  // The moment a handle runs into a limit, the marks flash twice in the
  // colour of a warning, so a hand that keeps pulling knows it is the
  // limit and not the app that stopped. Once each time it runs in, not for
  // as long as it is held there. The colour changes outright, on and off,
  // rather than fading, so no colour is ever mixed half way between the
  // red and the accent. The window flashed this way before it was taken
  // away, and Tim missed it.
  let flashing = $state(false);
  let flashes: ReturnType<typeof setTimeout>[] = [];
  function knocked() {
    flashes.forEach(clearTimeout);
    flashing = true;
    flashes = [
      setTimeout(() => (flashing = false), 90),
      setTimeout(() => (flashing = true), 170),
      setTimeout(() => (flashing = false), 260),
    ];
  }

  function resetWindow(event: MouseEvent) {
    event.stopPropagation();
    onreset?.();
  }

  // The part not transcribed yet under the hand is lit, and lights its
  // card in the list while the cards are open, the way a clip's mark
  // lights its card, found by Tim. Lit only with the cards open, it lit
  // one way and not the other, Tim's report of 24 October. The parts take
  // no pointer, so a press on one is a press on the track, and which is
  // under the hand is read from where it is. A mark over a part is the
  // mark's.
  let unheardHere = $state(-1);

  function hoverUnheard(event: PointerEvent) {
    const over = event.type === "pointerleave" || !track || (event.target as Element | null)?.closest?.(".clipmark") ? -1 : timeAt(event.clientX);
    const i = over < 0 ? -1 : unheard.findIndex(([a, b]) => a <= over && over < b);
    if (i === unheardHere) return;
    unheardHere = i;
    onhoverunheard?.(i);
  }

  function timeAt(clientX: number): number {
    const box = track.getBoundingClientRect();
    const share = Math.max(0, Math.min(1, (clientX - box.left) / box.width));
    return share * duration;
  }

  // A time every so often, the smallest step that leaves room for the
  // times, and each written where it ends clear of the track's edge, see
  // lib/ruler.ts. Which there are is decided from the width, a frame after
  // a resize, and where they stand by the stylesheet, at once. Its step,
  // ruled, is worked out above, beside the drag's.
  const ticks = $derived.by(() => {
    if (!ruled) return [];
    const out: { t: number; label: boolean }[] = [];
    for (let t = ruled; t < duration; t += ruled) {
      out.push({ t, label: fitsAt(share(t) * width, timeWidth(clock(t)), width) });
    }
    return out;
  });

</script>

<!-- The playhead is drawn over the track rather than in it. The track
     clips what is inside it, which is what keeps the marks inside its
     rounded corners, and the playhead is the one thing that has to reach
     past them: it runs on past the track's top and bottom border, and at
     the very start or the very end it would otherwise be cut off by the
     corner. -->
<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="over" onpointermove={unheard.length || unheardHere >= 0 ? hoverUnheard : undefined} onpointerleave={unheard.length || unheardHere >= 0 ? hoverUnheard : undefined}>
<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  class={[
    "track asks",
    {
      locked,
      scrubbing,
    },
  ]}
  bind:this={track}
  onpointerdown={scrub}
  aria-label="The range picker"
>
  <!-- What has not been heard yet, dots under the minutes so their lines
       still show through. -->
  {#each unheard as [a, b], i (i)}
    <div
      class={[
        "unheard",
        {
          lit: i === unheardLit || i === unheardOn || i === unheardHere,
          first: a < 0.5,
          last: b > duration - 0.5,
        },
      ]}
      style="--at: {on(a)}; --to: {on(b)}"
    ></div>
  {/each}
  <!-- Every clip is a mark, and a mark is pressed to work on its clip. -->
  {#each marks as m (m.key)}
    <button
      class={[
        "clipmark",
        {
          rendered: m.rendered,
          selected: m.key === selected,
          dim: dimmed && m.key === selected,
          lit: m.key === hovered,
          waiting: m.arriving,
        },
      ]}
      style="left: {on(m.start)}; width: max(calc({on(m.end)} - {on(m.start)}), 4px)"
      aria-label="Clip at {clock(m.start)}"
      data-key={m.key}
      {@attach hoverClip(m.key, onhover)}
      onclick={(e) => {
        // A pointer's press is the track's, see tapped. A key's is the
        // button's, and so is a click sent by a program, which have no
        // presses to count.
        if (e.detail === 0) onmark?.(m.key);
      }}
    ></button>
  {/each}
  <!-- The ruler, in two layers, and they have to be two.

       The line goes under the window, because a minute that falls on the
       window's edge would otherwise paint over half of its border. The
       time goes over everything, because it says where you are on the
       track and nothing laid over the track may take that away.

       A time written inside its own line cannot have both: an element with
       a z-index makes a stacking context, so the time would be held at the
       line's level however high its own is, and the window drawn over it
       would swallow it. -->
  {#each ticks as tick (tick.t)}
    <div class="tick" style="left: {on(tick.t)}"></div>
  {/each}
  {#each ticks as tick (tick.t)}
    {#if tick.label}
      <span class="num time" style="left: {on(tick.t)}">{clock(tick.t)}</span>
    {/if}
  {/each}
  <span class="num time start">0:00</span>
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <span class="ask corner" onpointerdown={(e) => e.stopPropagation()}>
    <Info label="What the range picker is" side="right">
      The whole video, with its clips as marks. Press or drag anywhere to move the playhead, and
      click a mark to work on its clip. A drag that starts on a mark moves the playhead too. The marks at the four corners are where Search looks next, or
      where Continue carries on a search that stopped: drag a bar between them to look somewhere
      else, drag a triangle to make it shorter or longer, and double-click to put it back. Moved
      off a search that stopped, Search starts afresh where they are. It is at least as long as its clips need and at most as long as
      the model reads at once, and flashes red when a triangle runs into either. While clips are
      being found, the window is drawn over the track. While the whole video is transcribed, the
      window can be placed for the next search, which goes first. How far a search has come is on its cards in
      the clip list.
    </Info>
  </span>
</div>
<!-- Only looked at, never taken hold of: the window of a search in hand
     is the search's, and a press on it is a press on the track. Drawn
     beside the track rather than in it, over its border, because the
     track clips what is inside it to its round corners and cut into the
     window and its breath. The part Transcribe whole video works on is
     drawn the same way, by the same lines, because it is the same thing:
     work in hand on a stretch of the video. -->
{#snippet stretch(f: { style: string; first: boolean; last: boolean }, busy: boolean, all: boolean, behind: boolean)}
  <div
    class={[
      "window frame",
      {
        waiting: busy,
        locked: busy,
        whole: all,
        behind,
        first: f.first,
        last: f.last,
      },
    ]}
    style={f.style}
  >
    <!-- The motes of work in hand rise through it while its clips are
         found, the ones every control of the app sheds, with no rim and no
         fill: how far the search has come is said on the clip cards, and
         only there. -->
    {#if busy && !behind}<Busy rim={false} />{/if}
  </div>
{/snippet}
{#if shown}
  {#key shownKey}
    <div class="searched" out:going|global>
      {@render stretch(frame, locked, whole, false)}
    </div>
  {/key}
{/if}
{#if partFrame}
  {#key partKey}
    <div class="part" out:going|global>
      {@render stretch(partFrame, true, false, partWaiting)}
    </div>
  {/key}
{/if}
{#if !shown && to > from && duration > 0}
  <!-- The window at rest, marked at its four corners and not drawn over
       the track. A bar on the top border and one on the bottom border
       join the marks, and past them only the tips of the triangles reach
       into the track, so nothing lies over a clip. It is
       drawn beside the track rather than in it, because the track clips
       what is inside it. The four triangles are the handles, the left two
       for where the window starts and the right two for where it ends, and
       a bar moves the whole of it. -->
  <div
    class={[
      "aim",
      {
        moving: moving !== "",
        flashing,
      },
    ]}
    style={frame.style}
  >
    {#each ["top", "bottom"] as side (side)}
      <div
        class={[`bar ${side}`, { held: moving === "move" }]}
        role="slider"
        tabindex="-1"
        aria-label={says}
        aria-valuenow={from}
        title="{says}, {clock(from)} to {clock(to)}. Drag to look somewhere else, double-click to put it back"
        onpointerdown={(e) => grabWindow("move", e)}
        ondblclick={resetWindow}
      ></div>
      {#each ["from", "to"] as const as edge (edge)}
        <div
          class="tip {side} {edge}"
          role="slider"
          tabindex="-1"
          aria-label={edge === "from" ? "Where the window starts" : "Where the window ends"}
          aria-valuenow={edge === "from" ? from : to}
          title="{edge === 'from' ? 'Where the window starts' : 'Where the window ends'}, {clock(
            edge === 'from' ? from : to,
          )}. Drag to make it shorter or longer, double-click to put it back. At least {leastSays ||
            'room for a clip'}, at most {reachSays || 'all the model reads at once'}"
          onpointerdown={(e) => grabWindow(edge, e)}
          ondblclick={resetWindow}
        ></div>
      {/each}
    {/each}
  </div>
{/if}
{#if playhead >= 0}
  <!-- Over the window and the clips. -->
  <Playhead at={share(playhead) * duration} span={Math.max(duration, 0.001)} z={6} {scrubbing} onpointerdown={scrub} />
{/if}
</div>

<style>
  /* A container for its width, so whatever stands on the track is placed
     in shares of it by the stylesheet, see share above. */
  .track {
    position: relative;
    container-type: inline-size;
    /* Half the clip timeline, to within a pixel, set by the workspace so
       the two grow together and fill the height of the app. */
    height: var(--picker-h, 56px);
    flex: none;
    background: var(--well);
    border: 1px solid var(--line);
    border-radius: var(--radius-m);
    overflow: hidden;
    cursor: pointer;
    touch-action: none;
  }

  .track.scrubbing {
    cursor: grabbing;
  }

  /* The ruler behind the track, the same as on the clip timeline. It is
     under the window, because a tick that falls on the edge of the window
     would paint over half of its border and leave the window looking as if
     it were behind the track. */
  .tick {
    position: absolute;
    top: 0;
    bottom: 0;
    border-left: 1px solid var(--ink-3);
    pointer-events: none;
    z-index: 2;
  }

  /* The same place and the same colour as the times on the clip
     timeline, and quiet enough to stay behind what the track is about,
     but never behind anything laid over the track. Over the window, which
     is 3, so the window does not swallow the minutes it covers. A layer of its own rather
     than a child of the line, which sits under the window. */
  .time {
    position: absolute;
    z-index: 4;
    top: 3px;
    margin-left: 4px;
    font-size: 11px;
    color: var(--faint);
    white-space: nowrap;
    pointer-events: none;
  }

  /* Clear of the handle of a window that starts with the episode. */
  .start {
    left: 0;
    margin-left: 12px;
  }

  /* One box, the same line on all four sides and round corners, so where
     the window starts and ends is as plain as how tall it is. Nothing else
     is drawn on its edges: a second bar beside the border is what made one
     side look thicker than the others and the corners look broken. */
  .window {
    position: absolute;
    top: 0;
    bottom: 0;
    z-index: 3;
    /* The motes rise inside it and no further, and lie under nothing
       outside it. */
    isolation: isolate;
    overflow: hidden;
    background: var(--accent-wash);
    /* Only looked at: a press on it is a press on the track, which moves
       the playhead. */
    pointer-events: none;
    /* Narrower than its two lines, the line at its start thins away and
       the line at its end stays, so a part running out ends as one line
       on its end, not two lines pushed past it, Tim's report of 19
       November. */
    border-left-width: clamp(0px, var(--frame-w) - var(--frame-line), var(--frame-line));
  }

  .window.whole {
    background: transparent;
    border-color: transparent;
  }

  /* While clips are being found for it, the window cannot be moved. The
     window wears the shimmer, the same light that lies over every place
     in the app waiting to be filled, because that is what this window
     is: the clips in it are on their way. Stripes were tried and they
     tile badly, the diagonal starts over at the edge of the repeat, which
     shows as a seam down the middle of the window. */
  .window.locked,
  .window.locked.whole {
    background-color: var(--accent-wash);
    border-color: var(--accent);
  }

  /* The whole video's part while it waits its turn: the same frame
     and breath in less of the colour, the accent at the 30 % the app
     already has, and its wash at 30 % of its own. Half of each was too
     little to read as on hold, Tim's report of 24 October. The breath is
     the frame's opacity, so the dimming is done in the colours and the
     two never fight. */
  .window.locked.behind {
    background-color: color-mix(in srgb, var(--accent-wash) 30%, transparent);
    border-color: var(--accent-fill);
  }

  /* What a frame of work fades in, the part's or the search's window:
     the same box the frames are laid out in, so the frame inside is where
     it would be without it, and over the track the same way. */
  .part,
  .searched {
    position: absolute;
    inset: 0;
    z-index: 3;
    pointer-events: none;
    /* Cut to the range picker's outline, so nothing of a frame lies
       past its round corners. */
    clip-path: inset(0 round var(--radius-m));
  }

  /* Going, nothing in it moves on: the breath and the motes stop where
     they are while it fades. */
  .going,
  .going :global(*) {
    animation-play-state: paused !important;
  }

  /* On the range picker's own edge, its round corner. */
  .window {
    --left: var(--frame-radius);
    --right: var(--frame-radius);
  }

  .window.first {
    --left: var(--radius-m);
  }

  .window.last {
    --right: var(--radius-m);
  }

  /* The whole video, the range picker's own outline. */
  .window.first.last {
    border-radius: var(--radius-m);
  }

  /* A frame that reaches one end of the video takes the range picker's
     own outline on that side, round corners and all, drawn whole and cut
     to the frame. Its own corners would be its own: a frame narrower
     than a round corner shrinks the corner with it, and its straight
     line at the other side ran over the range picker's round corner,
     the last minutes of a whole video's transcription, Tim's report of
     21 November. The line at its other side is its own, and what of it
     lies past the round corner is cut by .part and .searched. */
  .window.first:not(.last) {
    border-left-width: 0;
    border-top-left-radius: 0;
    border-bottom-left-radius: 0;
  }

  .window.last:not(.first) {
    border-right-width: 0;
    border-top-right-radius: 0;
    border-bottom-right-radius: 0;
  }

  .window.first:not(.last)::before,
  .window.last:not(.first)::before {
    content: "";
    position: absolute;
    top: calc(-1 * var(--frame-line));
    bottom: calc(-1 * var(--frame-line));
    width: 100cqw;
    box-sizing: border-box;
    border: var(--frame-line) solid;
    border-color: inherit;
    border-radius: var(--radius-m);
    pointer-events: none;
  }

  .window.first:not(.last)::before {
    left: 0;
  }

  .window.last:not(.first)::before {
    right: 0;
  }

  /* The motes are cut to the inside of the window's own line, corners
     and all, by a shape of their own. The window's overflow cuts them as
     well, but a mote moves on a layer of its own, and on the Mac a layer
     like that inside a box whose corners are not all alike, round at the
     range picker's end and nearly square at the other, was seen over the
     line at the round bottom corner: Tim saw it start round and break,
     plan row 2.274. The motes rise from the bottom and are gone before
     the top, which is why the top corner stayed round. */
  .window :global(.beam) {
    clip-path: inset(
      0 round max(var(--left) - var(--frame-line), 0px) max(var(--right) - var(--frame-line), 0px)
        max(var(--right) - var(--frame-line), 0px) max(var(--left) - var(--frame-line), 0px)
    );
  }

  /* The window at rest, marked at its corners. A bar three pixels thick
     lies on the top border and on the bottom one, over it, the way the
     clip's frame lies on the clip timeline's, and a triangle hangs from
     each end of it, its tip reaching seven pixels past the bar along the
     window's edge. The bars and the triangles
     are what takes the pointer, each more to the hand than it is drawn,
     and the whole of the mark lights up while any of it is under the
     pointer or held, because it is one thing. */
  /* No layer of its own, so its parts take their own places among the
     track's: the bars under the playhead, whose line would otherwise be
     lost along them, and the triangles over it, because a playhead
     standing on the window's start, where a search leaves it, took every
     press meant for the handles there. */
  .aim {
    position: absolute;
    top: 0;
    bottom: 0;
    pointer-events: none;
    --aim: var(--accent);
  }

  /* Under :where, so being under the pointer weighs no more than being
     held, and the flash after it wins over both: the hand is always on a
     triangle when it runs into a limit. */
  .aim:where(:has(.bar:hover, .tip:hover)),
  .aim.moving {
    --aim: var(--accent-hi);
  }

  .aim.flashing {
    --aim: var(--err);
  }

  .bar {
    position: absolute;
    left: 0;
    right: 0;
    height: 9px;
    z-index: 5;
    pointer-events: auto;
    cursor: grab;
    background: linear-gradient(var(--aim), var(--aim)) no-repeat;
    background-size: 100% 3px;
  }

  .bar.top {
    top: -3px;
    background-position: 0 3px;
  }

  .bar.bottom {
    bottom: -3px;
    background-position: 0 3px;
  }

  .bar.held {
    cursor: grabbing;
  }

  /* A handle, fourteen pixels to the hand around a triangle eight wide
     and ten tall, which starts on the bar and ends seven pixels in. */
  .tip {
    position: absolute;
    width: 14px;
    height: 16px;
    z-index: 7;
    pointer-events: auto;
    cursor: ew-resize;
    touch-action: none;
  }

  .tip::after {
    content: "";
    position: absolute;
    width: 8px;
    height: 10px;
    background: var(--aim);
  }

  .tip.top {
    top: -3px;
  }

  .tip.bottom {
    bottom: -3px;
  }

  .tip.top::after {
    top: 3px;
  }

  .tip.bottom::after {
    bottom: 3px;
  }

  .tip.from {
    left: -6px;
  }

  .tip.to {
    right: -6px;
  }

  .tip.from::after {
    left: 6px;
  }

  .tip.to::after {
    right: 6px;
  }

  .tip.top.from::after {
    clip-path: polygon(0 0, 100% 0, 0 100%);
  }

  .tip.top.to::after {
    clip-path: polygon(0 0, 100% 0, 100% 100%);
  }

  .tip.bottom.from::after {
    clip-path: polygon(0 0, 100% 100%, 0 100%);
  }

  .tip.bottom.to::after {
    clip-path: polygon(100% 0, 100% 100%, 0 100%);
  }

  /* A part not transcribed yet, dots over the track and under the
     minutes and the clips, with a dashed line down each edge, as Tim
     picked them. */
  .unheard {
    position: absolute;
    top: 0;
    bottom: 0;
    left: var(--at);
    width: calc(var(--to) - var(--at));
    z-index: 1;
    pointer-events: none;
  }

  /* Under the hand, here or on its card, or the keys on its card, half
     the grey of a lit card, with the range picker's own border over it,
     which is the range picker's and not the part's. With the border gone
     the range picker looked broken, found by Tim. The whole grey of a
     card was far too strong on the range picker, Tim's report of 24
     October. */
  .unheard.lit {
    background: color-mix(in srgb, var(--ink-3) 50%, transparent);
  }

  /* Its dots, the card's, rising from the foot, so the minutes stand
     clear above them. Every part shows the one grid of dots laid from
     the start of the range picker, never a grid of its own, so what is
     heard only peels dots away at a part's edges and no dot ever moves.
     A grid for each part, centred in it or laid from a moment its work
     picked, was laid again each time a part was split, shrunk, stopped
     or carried on, and the dots walked sideways, Tim's reports of 24 and
     25 October and of 9 November. The edge cuts through a dot as it
     passes, so it wipes them away smoothly. With no edge at all, a part
     whose dots began a few pixels in looked as if it began there, so its
     sides are dashed, see below, Tim's report of 26 October, 12.27. The
     foot row stands a pixel up from the range picker's foot, where it
     looked clutched to it, found by Tim. Lit, the part takes the grey of
     a card under the hand and keeps its fade, found by Tim. */
  .unheard::before {
    content: "";
    position: absolute;
    inset: 0;
    background: var(--halftone) left calc(0px - var(--at)) bottom 1px / var(--dot-pitch) var(--dot-pitch);
    mask-image: var(--halftone-fade);
  }

  .unheard.lit::before {
    background-image: var(--halftone-lit);
  }

  /* Its edges, a dashed line down each side, so where it begins and ends
     is plain wherever its dots fall, Tim's report of 26 October, 12.27.
     A dash beside each row of dots: tiles of the dots' pitch laid from
     the same foot. They are as strong as the dots beside them, in their
     colour, --halftone-ink, and with their fade, so none stands in the
     top third: in the grey of a card's edge they were too bright, Tim's
     report of 26 October, 14.22. None along the top or the foot, where
     the range picker's own border is, and none where the part meets the
     start or the end of the video, which the border marks. Under the
     hand they go into the grey, the way a card's do. */
  .unheard::after {
    content: "";
    position: absolute;
    inset: 0;
    border-left: 1px solid var(--halftone-ink);
    border-right: 1px solid var(--halftone-ink);
    mask-image: var(--halftone-dash-y), var(--halftone-fade);
    mask-size:
      100% var(--dot-pitch),
      100% 100%;
    mask-repeat: repeat-y, no-repeat;
    mask-position:
      0 calc(100% - 1px),
      0 0;
    mask-composite: intersect;
    pointer-events: none;
  }

  .unheard.first::after {
    border-left: none;
  }

  .unheard.last::after {
    border-right: none;
  }

  .unheard.lit::after {
    border-color: transparent;
  }

  /* The box the playhead is drawn over, exactly the track and nothing
     more, so a position worked out for the track is right here too. */
  .over {
    position: relative;
    container-type: inline-size;
  }
</style>
