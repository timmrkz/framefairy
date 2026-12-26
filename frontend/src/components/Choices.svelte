<!--
  Under a row of the settings while a search shows it, its list's choices,
  when one it does not have answers what was typed, marked: a choice is
  out of sight until the list opens, so a model not chosen is found this
  way. See lib/settingsearch.ts.
-->
<script lang="ts">
  import { otherChoices } from "../lib/settingsearch";
  import { takeSought } from "../lib/sought";
  import Marked from "./Marked.svelte";

  let { choices, chosen }: { choices: string[]; chosen?: string } = $props();

  const sought = takeSought();
  const others = $derived(otherChoices(choices, chosen, sought().typed, sought().mode));
</script>

{#if others.length > 0}
  <span class="small muted"
    >In the list: {#each others as c, i (i)}{#if i > 0},{" "}{/if}<Marked text={c} />{/each}</span
  >
{/if}
