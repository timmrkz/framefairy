<script lang="ts">
  // The days shorts go online on, in the place of the clip timeline: two
  // weeks side by side, each short a picture on its day. The Go side says
  // which days, what is on them and at what time, see uploaddays.go. A
  // clip is carried onto a day, see lib/carry.svelte.ts.
  import type { UploadDays, UploadDue } from "../lib/api";
  import type { Carry } from "../lib/carry.svelte";
  import Icon from "./Icon.svelte";
  import Info from "./Info.svelte";

  let {
    days,
    selected,
    carry,
    onpick,
  }: {
    days: UploadDays | null;
    // The key of the clip chosen.
    selected: string;
    carry: Carry;
    onpick: (due: UploadDue) => void;
  } = $props();

  // As many as fit on a day. The rest are counted.
  const most = 4;
</script>

<div class="days asks" role="group" aria-label="The days shorts go online on">
  {#each days?.days ?? [] as day (day.date)}
    <div
      class="day"
      class:today={day.today}
      class:past={day.past}
      class:over={!!carry.what && carry.day === day.date}
      data-day={day.past ? undefined : day.date}
      data-date={day.date}
      role="group"
      aria-label={day.label}
    >
      <span class="head num">{day.short}{#if day.items.length > most}<span class="more">{day.items.length}</span>{/if}</span>
      <div class="items" class:one={day.items.length === 1} class:two={day.items.length === 2}>
        {#each day.items.slice(0, most) as due (due.video + due.key)}
          <button
            class="due"
            class:on={due.mine && due.key === selected}
            class:other={!due.mine}
            class:failed={due.stand === "failed"}
            data-key={due.key}
            title="{due.title}, {due.name}"
            aria-label="{due.title}, {due.time}"
            onclick={() => onpick(due)}
            {@attach carry.from(() => (due.stand === "online" ? null : due))}
          >
            <span class="picture" style={due.picture ? `background-image: url("${due.picture}")` : ""}>
              {#if due.stand === "online"}<span class="done"><Icon name="check" size={12} /></span>{/if}
            </span>
            <span class="num">{due.time}</span>
          </button>
        {/each}
      </div>
    </div>
  {/each}
  <span class="ask corner">
    <Info label="What the days are" side="right">
      The shorts of every video, on the day they go online. Drag a clip from the list onto a day, or from one day to
      another. Click one to work on it. The shorts of other videos are dimmed.
    </Info>
  </span>
</div>

{#if carry.what}
  <div
    class="carried"
    style="left: {carry.x}px; top: {carry.y}px;{carry.what.picture ? ` background-image: url("${carry.what.picture}")` : ''}"
  >
    {#if !carry.what.picture}{carry.what.title}{/if}
  </div>
{/if}

<style>
  .days {
    position: relative;
    display: grid;
    grid-template-columns: repeat(14, minmax(0, 1fr));
    height: var(--wave-h, 112px);
    background: var(--well);
    border: 1px solid var(--line);
    border-radius: var(--radius-m);
    overflow: hidden;
  }

  .day {
    display: flex;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
    padding: 0 6px 6px;
    border-left: 1px solid var(--ink-3);
  }

  .day:first-child {
    border-left: none;
  }

  .head {
    display: flex;
    justify-content: space-between;
    flex: none;
    height: 26px;
    line-height: 26px;
    font-size: 12px;
    color: var(--muted);
    white-space: nowrap;
    overflow: hidden;
  }

  .today .head {
    color: var(--text);
    font-weight: 600;
  }

  .past .head,
  .more {
    color: var(--faint);
  }

  .day.over {
    background: var(--accent-wash);
  }

  .items {
    flex: 1;
    min-height: 0;
    display: grid;
    grid-template: repeat(2, minmax(0, 1fr)) / repeat(2, minmax(0, 1fr));
    gap: 4px;
  }

  .items.one {
    grid-template: minmax(0, 1fr) / minmax(0, 1fr);
  }

  .items.two {
    grid-template-rows: minmax(0, 1fr);
  }

  .due {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 2px;
    min-width: 0;
    height: auto;
    padding: 0;
    border: none;
    background: none;
    color: var(--muted);
    font-size: 11px;
    line-height: 14px;
    touch-action: none;
  }

  .due:hover:not(:disabled) {
    background: none;
    color: var(--text);
  }

  .due.on {
    color: var(--text);
  }

  .due.failed {
    color: var(--err);
  }

  /* As tall as the day leaves it, in the shape of a short, and never wider
     than its place. */
  .picture {
    position: relative;
    flex: 1;
    min-height: 0;
    max-width: 100%;
    aspect-ratio: 9 / 16;
    border-radius: var(--radius-s);
    background: var(--ink-3) center / cover no-repeat;
  }

  .other .picture {
    opacity: 0.55;
  }

  .due:hover .picture {
    opacity: 1;
  }

  .due.on .picture {
    box-shadow: 0 0 0 var(--frame-line) var(--accent-hi);
  }

  .done {
    position: absolute;
    top: 3px;
    right: 3px;
    display: grid;
    place-items: center;
    width: 16px;
    height: 16px;
    border-radius: 50%;
    background: var(--ok);
    color: #fff;
  }

  /* What is in the hand, under it, and nothing the pointer finds. */
  .carried {
    position: fixed;
    z-index: 50;
    display: grid;
    place-items: center;
    width: 60px;
    height: 107px;
    padding: 4px;
    border-radius: var(--radius-s);
    background: var(--ink-3) center / cover no-repeat;
    box-shadow:
      0 0 0 var(--frame-line) var(--accent-hi),
      0 10px 24px rgba(0, 0, 0, 0.6);
    font-size: 11px;
    line-height: 14px;
    text-align: center;
    overflow: hidden;
    transform: translate(-50%, -50%);
    pointer-events: none;
  }
</style>
