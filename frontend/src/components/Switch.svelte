<script lang="ts">
  // A switch, the way the Mac draws one: on in the app's colour. What it
  // shows is what the caller says, so it never shows a state the Go side
  // refused.
  let {
    on,
    label,
    title = "",
    disabled = false,
    onswitch,
  }: { on: boolean; label: string; title?: string; disabled?: boolean; onswitch: (on: boolean) => void } = $props();
</script>

<button type="button" role="switch" aria-checked={on} aria-label={label} {title} {disabled} class={{ on }} onclick={() => onswitch(!on)}></button>

<style>
  button {
    position: relative;
    flex: none;
    width: 32px;
    height: 20px;
    padding: 0;
    border: none;
    border-radius: 10px;
    background: var(--line);
    transition: background 0.12s ease;
  }

  button::after {
    content: "";
    position: absolute;
    top: 2px;
    left: 2px;
    width: 16px;
    height: 16px;
    border-radius: 50%;
    background: #fff;
    transition: transform 0.12s ease;
  }

  button.on,
  button.on:hover:not(:disabled) {
    background: var(--accent);
  }

  button.on::after {
    transform: translateX(12px);
  }

  @media (prefers-reduced-motion: reduce) {
    button,
    button::after {
      transition: none;
    }
  }
</style>
