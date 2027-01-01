<script lang="ts">
  // Which build of the app this is, and what is happening about the next
  // one, in one card: the build and the channel it follows on top, and
  // under it one line that says where things stand, with the one thing to
  // do about it at its end. A newer build downloads by itself, so that
  // thing is Relaunch once it is here, and Check the rest of the time a
  // channel is followed. A build made on the Mac follows nothing until a
  // channel is chosen, and with nothing to look for there is no Check.
  // Relaunch is Chrome's word for it: a newer version downloads by itself,
  // the mark on Updates says it is here, and one click relaunches into it.
  // Reached from Updates at the foot of the sidebar and from Check for
  // Updates in the app menu. See docs/UPDATES.md.
  import { onDestroy, onMount } from "svelte";
  import { api, errorText, type UpdateMode } from "../lib/api";
  import Icon from "../components/Icon.svelte";
  import Info from "../components/Info.svelte";
  import Pick from "../components/Pick.svelte";
  import Split, { type Way } from "../components/Split.svelte";
  import { jobs } from "../lib/state.svelte";
  import { builtShare, line, relaunchWaitsFor, updates } from "../lib/updates.svelte";

  // What is on screen, which the sidebar's dot on Updates is read from
  // too, so the two say the same, see lib/updates.svelte.ts.
  const update = $derived(updates.shown);
  let restarting = $state(false);
  let problem = $state("");
  // Now, a few times a minute, so "just now" becomes a time by itself.
  let now = $state(Date.now());

  // A click shows at once: Check says Checking with its beam, and a pick
  // shows the channel in the list, until Go answers with where things
  // stand, see updates.svelte.ts.
  async function check() {
    problem = "";
    problem = await updates.check();
  }

  async function follow(channel: string) {
    problem = "";
    problem = await updates.follow(channel);
  }

  // How a newer build comes, downloaded from GitHub or built on this Mac,
  // turned over by the icon beside Check. It takes a click while a build is
  // looked for, downloaded or built too, which ends that work, so a slow
  // one is never waited out.
  const WAYS: Way[] = [
    { value: "", label: "Update from GitHub", icon: "update-github" },
    { value: "build", label: "Build on this Mac", icon: "update-here" },
  ];
  async function turn(way: string) {
    problem = "";
    problem = await updates.turn(way as UpdateMode);
  }

  // What the system said copies with one click, so it can go into a
  // report or a message. The button says it copied in the same frame as
  // the click, and goes back a moment later, the way the key ID in the
  // settings does. Issue #417.
  let copied = $state(false);
  let copyRefused = $state("");
  let copiedTimer: ReturnType<typeof setTimeout> | undefined;
  onDestroy(() => clearTimeout(copiedTimer));
  async function copyDetail(text: string) {
    copied = true;
    copyRefused = "";
    clearTimeout(copiedTimer);
    copiedTimer = setTimeout(() => (copied = false), 1500);
    try {
      await api.copy(text);
    } catch (e) {
      copied = false;
      copyRefused = errorText(e);
    }
  }

  async function install() {
    problem = "";
    restarting = true;
    try {
      await api.restartToUpdate();
    } catch (e) {
      restarting = false;
      problem = errorText(e);
    }
  }

  // The channel list as Go names it. A pull request followed that has gone
  // stays in the list while it is followed, so the trigger never names
  // nothing, and says what became of it. Nothing is not in the list: a
  // build made on the Mac follows nothing until a channel is picked, which
  // is a state and not a choice, so the trigger says Choose a channel.
  const following = $derived(updates.picking || update?.following || "");
  const channelOptions = $derived.by(() => {
    const listed = (update?.channels ?? []).map((c) => ({ value: c.id, label: c.label }));
    if (update?.following && !listed.some((o) => o.value === update.following)) {
      listed.push({ value: update.following, label: update.followingLabel });
    }
    return listed;
  });

  // Work running or waiting to, which Relaunch waits for.
  const working = $derived(relaunchWaitsFor(jobs.list));

  const short = (commit: string) => commit.slice(0, 7);

  // Where things stand, in the words of the line under the build.
  const standing = $derived(line(update?.standing, { working, now }));

  // What the system said when a check did not get through.
  const detail = $derived(update?.phase === "failed" ? update.detail : "");

  const turned = $derived(!!updates.picking || updates.turning !== null);
  const looking = $derived(updates.checking || turned || update?.phase === "checking");
  const downloading = $derived(update?.phase === "downloading");
  const building = $derived(update?.phase === "building");
  // How far the download or the build has come, below nothing while that
  // is not known.
  const share = $derived.by(() => {
    if (building && update) return builtShare(update.standing, now);
    return downloading && update && update.total > 0 ? update.written / update.total : -1;
  });
  // Only a Mac that has what a build needs, and a build that follows a
  // channel, has the two ways.
  const ways = $derived(update?.canBuild && !update.off && following ? WAYS : []);

  // Every second while a build is made here, which says how long it runs.
  $effect(() => {
    if (!building) return;
    now = Date.now();
    const tick = setInterval(() => (now = Date.now()), 1000);
    return () => clearInterval(tick);
  });

  onMount(() => {
    // The app listens from its start, see App.svelte. Opening the page
    // asks again, so what it shows is never older than the opening.
    updates.ask();
    const tick = setInterval(() => (now = Date.now()), 15_000);
    return () => clearInterval(tick);
  });
</script>

<section class="scroll">
  {#if problem}<p class="error selectable">{problem}</p>{/if}

  {#if update}
    <div class="card asks">
      <!-- The build, and where the next one comes from. -->
      <div class="item build">
        <Icon name="update" size={24} />
        <div class="words">
          <span class="version num selectable">{update.version}</span>
          <span class="muted small num">
            {#if update.commit}Commit <button
                class="link num"
                style="--custom-contextmenu: commit"
                title="Opens this commit on GitHub"
                onclick={() => api.openCommit().catch((e) => (problem = errorText(e)))}>{short(update.commit)}</button
              >{#if update.here}, built on this Mac{/if}{:else}Built on this Mac{/if}
          </span>
        </div>
        <span class="grow"></span>
        <!-- A word in front of the list, Follows, said nothing the list
             does not say. How updates work is behind the mark beside it,
             which shows while the pointer is on the card. It is not in the
             card's corner, as a mark usually is, because the list is: a
             mark there sat on the list's edge. And a title on the list
             alone was not seen, since macOS shows one only after the
             pointer has rested a second. -->
        {#if !update.off}
          <span class="ask">
            <Info label="How updates work" side="right">
              The list says where this app updates from: main, or one pull request. Every push to
              it makes a new build. The app looks when it starts, when you choose a channel and every
              minute, every twenty seconds while a newer commit is being built or signed, and downloads the
              newest build by itself. <b>Relaunch</b> restarts the app into it, and if you quit instead,
              it goes in on the way out. A build made on this Mac follows nothing until you choose a
              channel. The commit under the version opens on GitHub.{#if update.canBuild}
                The icon beside <b>Check</b> says how a newer build comes, and a click turns it over: the
                arrow downloads GitHub's build, the laptop builds the newest commit on this Mac instead,
                which also works while GitHub's builds are down or slow.{/if}
            </Info>
          </span>
          <Pick
            value={following}
            options={channelOptions}
            onpick={follow}
            id="channel"
            label="Channel"
            placeholder="Choose a channel"
            align="right"
            fit
            title="Where this app updates from: main, or one pull request. It downloads the newest build by itself"
            tone={update.tone || undefined}
            disabled={channelOptions.length === 0}
          />
        {/if}
      </div>

      <!-- Where things stand, and the one thing to do about it. -->
      {#snippet act()}
        {const ready = $derived(update.phase === "ready" && !turned)}
        {#if ready || (!update.off && following)}
          <Split
            {ways}
            value={updates.turning ?? update.mode}
            onturn={turn}
            disabled={restarting}
            busy={ready ? restarting : looking || downloading || building}
            fraction={ready || looking ? -1 : share}
          >
            {#if ready}
              <button
                class="act primary"
                onclick={install}
                disabled={restarting || !!working}
                title={working ? `Waits until ${working} is done` : "Quits and comes back as the new build"}
                ><span>{restarting ? "Relaunching" : "Relaunch"}</span></button
              >
            {:else}
              <button
                class="act"
                onclick={check}
                disabled={looking || downloading || building}
                title={update.mode === "build"
                  ? "Build the newest commit of the channel now"
                  : "Look for a newer build of the channel now"}
              >
                <span
                  >{looking
                    ? "Checking"
                    : downloading
                      ? "Downloading"
                      : building
                        ? "Building"
                        : update.phase === "failed"
                          ? "Try again"
                          : "Check"}</span
                >
              </button>
            {/if}
          </Split>
        {/if}
      {/snippet}
      <div class={["item", { told: !!detail }]}>
        <!-- A dot is work, running or waiting to be picked up. Something
             that needs a look is the triangle, the way the settings mark a
             missing key, in the colour of a warning or of a failure. Work
             on a pull request in conflict keeps its dot, in the colour of
             a warning. -->
        <span class="mark {standing.mark}" aria-hidden="true">
          {#if standing.mark === "ok"}
            <Icon name="check" />
          {:else if standing.mark === "warn" || standing.mark === "err"}
            <Icon name="warn" />
          {:else}
            <span
              class={[
                "dot",
                {
                  busy: standing.mark === "look",
                  ready: standing.mark === "new",
                  warn: update.standing.conflict && (standing.mark === "look" || standing.mark === "new"),
                },
              ]}
            ></span>
          {/if}
        </span>
        <div class="words">
          <span class="head">{standing.head}</span>
          <span class="muted small selectable">{standing.more}</span>
        </div>
        {#if detail}
          <!-- What the system said, apart from the words above it, on one
               line that scrolls sideways, so a long address never wraps
               the row into a wall of text, and Try again on the same row
               as it, the way a field and its button sit in the settings.
               Issue #417. -->
          <div class="said">
            <div class="detail">
              <code class="selectable" title="What the system said">{detail}</code>
              <button
                class={["quiet copy", { copied }]}
                title={copied ? "Copied" : "Copy what the system said, for a report"}
                aria-label={copied ? "Copied" : "Copy what the system said"}
                onclick={() => copyDetail(detail)}><Icon name={copied ? "check" : "copy"} size={14} /></button
              >
            </div>
            {@render act()}
          </div>
          {#if copyRefused}<span class="small error refused">{copyRefused}</span>{/if}
        {:else}
          {@render act()}
        {/if}
      </div>
    </div>
  {/if}
</section>

<style>
  /* The same page as the settings, kept to a width that reads, in the
     middle of the app. */
  section {
    padding: var(--gap) var(--edge) var(--edge);
    display: flex;
    flex-direction: column;
    gap: var(--gap);
    flex: 1;
    min-height: 0;
    width: 100%;
    max-width: 880px;
    margin: 0 auto;
  }

  /* The build is the head of the page, so its version is set larger. The
     card, its rows and the mark before the words are app.css's .card, the
     same as the settings. */
  .version {
    font-size: var(--size-l);
    font-weight: 600;
  }

  .grow {
    flex: 1;
  }



  .build .words {
    flex: none;
  }

  /* The trigger is as wide as the channel it names and no wider, see fit
     in Pick. The list hangs from its right edge, the edge of the card, and
     grows away from it into the card as far as its longest name needs. */
  .build :global(button.pick) {
    width: max-content;
  }

  .act {
    flex: none;
  }

  /* A row that says what the system said wraps: the mark and the words
     on its first line, as in every other row, and under them the field
     and Try again on a line of their own, starting where the words start,
     past the mark's 24 px and the row's 12 px gap, both from .card in
     app.css, which the walk holds them to. */
  .item.told {
    flex-wrap: wrap;
    row-gap: var(--gap);
  }

  .told > .said,
  .told > .refused {
    flex-basis: calc(100% - 24px - 12px);
    margin-left: calc(24px + 12px);
  }

  .said {
    display: flex;
    align-items: center;
    gap: var(--gap);
    min-width: 0;
  }

  /* What the system said: a field at the height of every control, its
     words at one width the way code is, on one line that scrolls, and
     the button that copies them at its end. */
  .detail {
    display: flex;
    align-items: center;
    flex: 1;
    height: var(--control-h);
    border: 1px solid var(--line);
    border-radius: var(--radius-s);
    background: var(--ink-2);
    box-sizing: border-box;
    min-width: 0;
  }

  .detail code {
    flex: 1;
    min-width: 0;
    overflow-x: auto;
    white-space: pre;
    padding: 0 var(--control-pad);
    font-family: ui-monospace, "SF Mono", Menlo, monospace;
    font-size: var(--size-s);
    line-height: calc(var(--control-h) - 2px);
    color: var(--muted);
    /* No scroll bar: with macOS set to show them always, or a mouse
       plugged in, WebKit draws one about 15 px high inside the line and
       pushes the words up. It scrolls with the trackpad, the wheel with
       Shift and a drag across it, and Copy takes the whole of it. */
    scrollbar-width: none;
  }

  .detail code::-webkit-scrollbar {
    display: none;
  }

  /* Square, the way the trash can is, inside the field's own line. */
  .detail .copy {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex: none;
    width: calc(var(--control-h) - 2px);
    height: calc(var(--control-h) - 2px);
    padding: 0;
    color: var(--muted);
  }

  .detail .copy.copied {
    color: var(--ok);
  }
</style>
