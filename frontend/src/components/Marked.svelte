<!--
  A text with the letters a search in the settings found marked, by the
  rule that chose what shows, see lib/settingsearch.ts and lib/sought.ts.
  kind says what the text is where it is no name: the line under one, or
  the words behind an info mark. Outside a search it is the text alone.
-->
<script lang="ts">
  import { marked } from "../lib/match";
  import { marksOf, type Kind } from "../lib/settingsearch";
  import { takeSought } from "../lib/sought";

  let { text, kind = "name" }: { text: string; kind?: Kind } = $props();

  const sought = takeSought();
  const pieces = $derived.by(() => {
    const { typed, mode } = sought();
    const at = marksOf(text, typed, mode, kind);
    return at === null ? [] : marked(text, at);
  });
</script>

{#if pieces.length === 0}{text}{:else}{#each pieces as p, i (i)}{#if p.hit}<mark>{p.text}</mark>{:else}{p.text}{/if}{/each}{/if}
