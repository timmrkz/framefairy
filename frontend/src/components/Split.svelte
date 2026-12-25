<script lang="ts" module>
  export type Way = { value: string; label: string; icon: string };
</script>

<script lang="ts">
  // A button whose work can be done one of two ways, like a newer build
  // downloaded from GitHub or made on this Mac. Its word half, handed in,
  // does the work. Its icon half wears the icon of the way it is done now,
  // and a click on it turns to the other at once, with no list between: a
  // list of two is one click too many. The icon stands at the right end,
  // since the row it is in grows to the left, so it stays under the pointer
  // when the words change length and the next click turns it back.
  //
  // The two halves are one button, so the work it started runs on both:
  // the beam goes round the whole of it and the fill crosses it from end
  // to end, see Busy.svelte. It lies over the colours and lines of the
  // halves and under their words, so the word half brings its words in a
  // span.
  //
  // With one way there is no icon half and the word half is a plain
  // button.
  import type { Snippet } from "svelte";
  import { cubicOut } from "svelte/easing";
  import Busy from "./Busy.svelte";
  import Icon from "./Icon.svelte";

  let {
    ways,
    value,
    onturn,
    disabled = false,
    busy = false,
    fraction = -1,
    children,
  }: {
    // The two ways, or none where there is nothing to turn to.
    ways: Way[];
    // The one it is done now. The caller sets it on onturn, so the icon
    // never says what the button does not do.
    value: string;
    onturn: (value: string) => void;
    // Whether the icon half takes no click.
    disabled?: boolean;
    // Whether the work runs, and how far it has come when that is known.
    busy?: boolean;
    fraction?: number;
    // The word half, a button with its words in a span.
    children: Snippet;
  } = $props();

  const now = $derived(ways.find((w) => w.value === value) ?? ways[0]);
  const other = $derived(ways.find((w) => w !== now));
  const rolls = typeof matchMedia !== "undefined" && matchMedia("(prefers-reduced-motion: reduce)").matches ? 0 : 180;

  // An icon rolls in from below its half and out above it, by top and not
  // by a transform. WebKit moves a transform on a thread of its own, apart
  // from the page, and on macOS 27.3 an icon was seen left there a frame
  // into its roll, below the edge of its half, so the button had no icon.
  // top is moved by the page itself.
  const roll = (_: Element, from: number) => ({
    duration: rolls,
    easing: cubicOut,
    css: (_t: number, left: number) => `top: ${left * from}px`,
  });
</script>

<span class="split" class:whole={!other} class:busy>
  {@render children()}
  {#if now && other}
    <button
      class="flip"
      aria-label="{now.label}. Switch to {other.label}"
      title="{now.label}. A click switches to {other.label}"
      {disabled}
      onclick={() => onturn(other.value)}
    >
      {#key now.icon}
        <!-- The icon now rolls up and out, and the other comes after it. -->
        <span in:roll={26} out:roll={-26}><Icon name={now.icon} /></span>
      {/key}
    </button>
  {/if}
  {#if busy}<span class="work busyhost"><Busy {fraction} /></span>{/if}
</span>

<style>
  .split {
    position: relative;
    isolation: isolate;
    display: flex;
    flex: none;
  }

  /* The whole button's line, drawn by the halves and only as wide here,
     so the light runs on it. */
  .split > .work {
    position: absolute;
    inset: 0;
    border: var(--line-w) solid transparent;
    border-radius: var(--radius-s);
    pointer-events: none;
    --beam-edge: var(--line-w);
  }

  .split.busy:has(> :global(.primary)) > .work {
    --lit: #fff;
  }

  /* The words stand over the light. A half that takes no click while the
     work runs keeps its strength, as any button at work does. */
  .split > :global(button > span) {
    position: relative;
    z-index: 1;
  }

  .split.busy > :global(button:disabled) {
    opacity: 1;
  }

  /* The halves meet with no corners and share one line. */
  .split:not(.whole) > :global(button:first-child) {
    border-top-right-radius: 0;
    border-bottom-right-radius: 0;
  }

  /* As wide as it is high, like every button that is one icon. */
  .flip {
    display: grid;
    flex: none;
    width: var(--control-h);
    padding: 0;
    margin-left: calc(-1 * var(--line-w));
    border-top-left-radius: 0;
    border-bottom-left-radius: 0;
    overflow: hidden;
  }

  .flip > span {
    display: flex;
    grid-area: 1 / 1;
    place-self: center;
  }

  /* The line the halves share is the primary button's where one half is. */
  .split > :global(button.primary + button) {
    width: calc(var(--control-h) - var(--line-w));
    margin-left: 0;
    border-left: 0;
  }
</style>
