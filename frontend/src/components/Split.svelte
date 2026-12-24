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
  // when the words change length and the next click turns it back. The beam
  // of the work runs on the word half, the control that started it, see
  // Busy.svelte.
  //
  // With one way there is no icon half and the word half is a plain
  // button.
  import type { Snippet } from "svelte";
  import { cubicOut } from "svelte/easing";
  import Icon from "./Icon.svelte";

  let {
    ways,
    value,
    onturn,
    disabled = false,
    children,
  }: {
    // The two ways, or none where there is nothing to turn to.
    ways: Way[];
    // The one it is done now. The caller sets it on onturn, so the icon
    // never says what the button does not do.
    value: string;
    onturn: (value: string) => void;
    disabled?: boolean;
    // The word half, a button.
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

<span class="split" class:whole={!other}>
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
</span>

<style>
  .split {
    display: flex;
    flex: none;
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
    position: relative;
    display: flex;
    grid-area: 1 / 1;
    place-self: center;
  }

  /* The line the halves share is the primary button's where one half is. */
  .split > :global(button.primary) {
    position: relative;
    z-index: 1;
  }
</style>
