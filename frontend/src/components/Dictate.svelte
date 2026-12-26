<script lang="ts">
  import { onDestroy } from "svelte";
  import type { Dictate } from "../lib/dictate.svelte";
  import { Spring } from "../lib/spring";
  import Busy from "./Busy.svelte";
  import Icon from "./Icon.svelte";

  // Dictate's microphone, the one of Report a Problem and of the
  // description of a short, see lib/dictate.svelte.ts. Square, the
  // microphone alone, the way a toolbar shows it: what it does is in its
  // title. Its name says what a press does now, Dictate, Stop or Writing,
  // for the keyboard and a screen reader.
  let {
    d,
    say,
    disabled = false,
    class: kind = "act",
    onmousedown,
  }: {
    d: Dictate;
    // What to say into it, for its title.
    say: string;
    disabled?: boolean;
    class?: string;
    onmousedown?: (e: MouseEvent) => void;
  } = $props();

  // How far the microphone has grown, from 0 at rest to 1 for a raised
  // voice. It hangs on a spring that each reading, ten a second, pulls to
  // the loudness: it swells with a word, goes a little past it and
  // settles, and falls back between words with a small bounce under its
  // rest, see lib/spring.ts. A bounce of 0.5 in 0.25 s, a little past
  // what Apple calls as bouncy as an interface goes, and quick: followed
  // like a meter's needle, with none, it looked stiff, and on a spring of
  // 0.4 in 0.4 s it still looked slow and hardly bouncing. It reaches
  // nine tenths of a reading in about 0.1 s, the time between two. It is
  // worked out every frame, so it moves between readings rather than
  // jumping to them, and it is written straight to the icon as a scale:
  // no layout, no transition, nothing else moves.
  let mic = $state<HTMLSpanElement>();
  const grown = new Spring(0.25, 0.5);
  let frame = 0;
  let then = 0;
  const still = matchMedia("(prefers-reduced-motion: reduce)");
  function grow(now: number) {
    const target = d.listening && !still.matches ? d.loud : 0;
    const rests = grown.step(target, then ? Math.min(now - then, 100) : 16);
    if (mic) mic.style.transform = `scale(${(16 + 8 * grown.at) / 28})`;
    then = now;
    frame = rests ? 0 : requestAnimationFrame(grow);
    if (!frame) then = 0;
  }
  $effect(() => {
    void [d.loud, d.listening, mic];
    if (!frame) frame = requestAnimationFrame(grow);
  });
  onDestroy(() => cancelAnimationFrame(frame));
</script>

<button
  type="button"
  class="dictate {kind}"
  class:listening={d.listening}
  {onmousedown}
  onclick={() => void d.press()}
  disabled={d.writing || disabled}
  data-loud={d.loud}
  aria-label={d.listening ? "Stop" : d.writing ? "Writing" : "Dictate"}
  title={d.listening
    ? "Stop. Keeps what you said, and Enter or Escape does the same. Cmd+Z undoes it"
    : d.writing
      ? "Writing down what you said"
      : `Dictate. ${say} The speech model on this computer writes it into the field as you talk, and you can correct it while it does`}
>
  {#if d.listening || d.writing}<Busy />{/if}
  <span class="grows" bind:this={mic}><Icon name="mic" size={28} line={1.5 * (28 / 16)} /></span>
</button>

<style>
  /* Square, as tall as every control in the row and as wide. */
  .dictate {
    flex: none;
    width: var(--control-h);
    padding: 0;
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }

  /* The microphone moves with the voice, so the person sees that sound
     comes in. It grows from 16 px to 24 px about its middle, and a little
     past that as it bounces, in a box of 28 px that never changes, so
     nothing in the row moves and the icon does not shift by a pixel as it
     grows. It is drawn at 28 px and scaled down to rest, with a line as
     much thicker, so at rest it is the icon every other button has, and
     grown it is drawn from a picture at least as large as it is shown,
     never one blown up: WebKit draws a scale of a small picture blurred,
     and a size that changed instead snapped to whole pixels as it grew
     and shook. It stays white, like every icon in the app. */
  .grows {
    display: block;
    flex: none;
    width: 28px;
    height: 28px;
    transform: scale(calc(16 / 28));
    transform-origin: 50% 50%;
  }
</style>
