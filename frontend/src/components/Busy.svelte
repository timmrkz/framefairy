<script lang="ts" module>
  // Where the pointer was last seen in this window, by any move or press.
  // A control that appears under a pointer standing still is not :hover
  // until the pointer moves again, see runDown.
  let seen: { x: number; y: number } | null = null;
  if (typeof document !== "undefined") {
    const see = (e: PointerEvent) => (seen = { x: e.clientX, y: e.clientY });
    document.addEventListener("pointermove", see, { capture: true, passive: true });
    document.addEventListener("pointerdown", see, { capture: true, passive: true });
    // A pointer that stands still while what is under it changes is told
    // where it is by an over the browser makes up, see runDown.
    document.addEventListener("pointerover", see, true);
    document.addEventListener("pointerout", (e) => !e.relatedTarget && (seen = null), true);
  }

  // Whether the pointer stands on node, at x and y, or where it was last
  // seen.
  function under(node: Element | null | undefined, x = seen?.x, y = seen?.y): boolean {
    if (!node || x === undefined || y === undefined) return false;
    return node.contains(document.elementFromPoint(x, y));
  }
</script>

<script lang="ts">
  import { untrack } from "svelte";
  import { together as joined, type Member } from "../lib/together";

  // Work running in the control it was started from. Everything in the app
  // that runs wears this, so running work looks the same wherever it is:
  //
  //   the beam   light travelling clockwise round the edge of the control,
  //              for as long as the work runs
  //   the motes  specks of that light drifting up through the control,
  //              behind its own words
  //   the fill   how far the work has come, when that is known, with a
  //              light passing over what is done
  //
  // The control it sits in needs nothing of its own: app.css gives any
  // control holding a beam a stacking context, so the beam lies over the
  // control's background and its line and under its words, and says in
  // --beam-edge how far outside the control the line round it lies. The
  // beam runs on that line, not a pixel inside it, and the fill and the
  // motes stay inside it, with corners that are the inside of its corners.
  //
  // It is the one way work in hand is drawn, so it is used, never copied.
  // Where there is no edge to run round, the range picker, rim is off and
  // the motes and the fill are the same as everywhere else.
  //
  // Work that is paused is still, not gone. How far it got is as true as
  // it was, so the fill stays as it is, and what says the work is running,
  // the beam, the motes and the light over the fill, stops. The head keeps
  // its line and loses the glow thrown ahead of it, because nothing is
  // going ahead. So running and paused are told apart by movement, and a
  // paused piece of work reads as the same thing, stopped.
  //
  // The same fill tells time running out: given drain, a number of
  // seconds, it starts full and runs down to nothing over that time, and
  // says so with onend. There is no beam and no motes then, because
  // nothing is being worked on. It stands still while the pointer or the
  // keyboard is on the control, so nobody is rushed, and runs on the
  // moment the pointer is seen anywhere else, and onresume tells
  // the time left each time it runs on. onhold says each time it stands
  // still and runs on again, and that it runs on when it goes while it
  // stands still, for time kept elsewhere, the Go side's for removed work.
  // The control gives it its colour,
  // the same way it does for work, through --lit, --wash-from and
  // --wash-to. Given spent, it starts that many seconds in, for time that
  // ran on while it was not on screen.
  //
  // Given together, a name, every run-down of that name is one time told
  // in several places: the hand on any of them holds them all, so none
  // runs out while another stands still. A search that stopped is removed
  // in its row and in each of its cards on the way at once, and its time
  // ran on in the cards while the hand rested on Put it back in the row,
  // so the search went from under the hand, issue #431.
  //
  // Given seldom, the beam is not work at all but a mark on something
  // special, the key ID that was bought: the comet alone comes round once,
  // springing away and easing in, only ever forward, and the rim is dark
  // for the rest of a round of nine seconds. The same beam, coming by now
  // and then. With once as well it comes round the one time and rests,
  // so the beam answers a hand, the pointer reaching the key ID or a
  // click copying it, and a new Busy is a new round.
  let {
    fraction = -1,
    rim = true,
    motes = true,
    still = false,
    seldom = false,
    once = false,
    drain = 0,
    spent = 0,
    together = "",
    onend,
    onresume,
    onhold,
  }: {
    fraction?: number;
    rim?: boolean;
    motes?: boolean;
    still?: boolean;
    seldom?: boolean;
    once?: boolean;
    drain?: number;
    spent?: number;
    together?: string;
    onend?: () => void;
    onresume?: (left: number) => void;
    onhold?: (held: boolean) => void;
  } = $props();

  // The time running out, kept here and nowhere else. The clock is the
  // time: it decides when the time is over and how much is left, and the
  // fill is drawn from it. Held, the fill stands where the clock says, as
  // a plain transform with no animation at all. Let go, it is a new
  // animation from there to nothing over the time left, carried by the
  // compositor.
  //
  // An animation is never paused and played again. WebKit, which draws the
  // app on a Mac, plays a paused animation on from its timeline's last
  // frame rather than from now, so the fill jumped ahead as the pointer
  // left the row and back again as it came in: a fill that grew back
  // under the hand. Pausing it with a play state in the stylesheet did
  // the same and gave the time back as well. Seen in WebKitGTK 2.52 under
  // a pointer moved by XTest, and gone with this.
  function runDown(node: HTMLElement) {
    return untrack(() => {
      const host = node.closest(".beam")?.parentElement;
      const whole = drain * 1000;
      let left = Math.max(0, whole - spent * 1000);
      let since = performance.now();
      let timer = 0;
      let held = false;
      let fill: Animation | null = null;
      // Where the fill stands with this much time left.
      const at = () => `translateX(${((whole > 0 ? left / whole : 0) - 1) * 100}%)`;
      const stand = () => {
        fill?.cancel();
        fill = null;
        node.style.transform = at();
      };
      const run = () => {
        stand();
        fill = node.animate([{ transform: at() }, { transform: "translateX(-100%)" }], {
          duration: left,
          easing: "linear",
          fill: "forwards",
        });
      };
      const over = () => onend?.();
      const hold = () => {
        if (held) return;
        held = true;
        left = Math.max(0, left - (performance.now() - since));
        clearTimeout(timer);
        stand();
        onhold?.(true);
      };
      const go = () => {
        if (!held) return;
        held = false;
        since = performance.now();
        run();
        timer = window.setTimeout(over, left);
        onresume?.(left / 1000);
        onhold?.(false);
      };
      // Held while the pointer or the keyboard is anywhere on the control.
      //
      // Where the pointer is, is where the page last saw it, not what an
      // enter and a leave on the control said. WebKit sends the control no
      // leave when it moves out from under a pointer that stands still, as
      // a removed clip's row does when the row above it closes, and no
      // leave comes after that either, wherever the hand goes. The time
      // stood still for good, under a hand long gone to the clip timeline,
      // until the hand came back over the row and off it again. Found by
      // Tim. So every move of the pointer and everything it comes onto,
      // anywhere in the app, says whether it is on the control.
      // A row that appears under the pointer, as a removed picture's tile
      // does under the bin just pressed, is not :hover until the pointer
      // moves. The time ran for the moment until it did, and stood still
      // a little short of full on Tim's Mac. So where the pointer was last
      // seen says it.
      let pointer = !!host?.matches(":hover") || under(host);
      let focused = !!host?.contains(document.activeElement);
      // The run-downs this one is held and let go with, itself among them.
      // When the hand comes onto this one or leaves it, every one of them
      // looks again.
      const self: Member = { holding: () => pointer || focused, settle: () => {} };
      const group = joined(together, self);
      const { holding, settleAll } = group;
      self.settle = () => (holding() ? hold() : go());
      // A pointer that stands still while what is under it changes, as
      // the bin just pressed goes and the removed picture takes its place,
      // is told of it by events the browser makes up. They can name the
      // tile round the control, or say the pointer went off the app, for
      // the frame before it is seen on the control again. The time ran for
      // that frame and stood a hair short of full on CI's Chromium
      // (2.263). So the pointer is let go of only where the page finds
      // nothing of the control under it, and off the app only once no
      // over has said otherwise for two frames. An over on the tile with
      // the control under the pointer says otherwise too: WebKit, which
      // counts nothing that comes up under a still pointer as under it,
      // may send no over on the control at all.
      let outside = 0;
      const moved = (e: PointerEvent) => {
        const on = e.target instanceof Node && !!host?.contains(e.target);
        const here = on || ((outside !== 0 || pointer) && under(host, e.clientX, e.clientY));
        if (here) {
          cancelAnimationFrame(outside);
          outside = 0;
        }
        if (on === pointer || (!on && here)) return;
        pointer = on;
        settleAll();
      };
      // Off the app altogether, which is the one place nothing is then
      // under the pointer to say so.
      const gone = (e: PointerEvent) => {
        if (e.relatedTarget || !pointer) return;
        cancelAnimationFrame(outside);
        outside = requestAnimationFrame(() => {
          outside = requestAnimationFrame(() => {
            outside = 0;
            pointer = false;
            settleAll();
          });
        });
      };
      const tookFocus = () => {
        focused = true;
        settleAll();
      };
      const leftFocus = (e: FocusEvent) => {
        focused = host?.contains(e.relatedTarget as Node | null) ?? false;
        settleAll();
      };
      // A row that appears under the pointer, as a removed clip's row
      // does under the trash can just pressed, starts held, full, and its
      // time starts once the pointer leaves it. Held before the clock
      // starts, not stopped just after: finding the pointer lays the page
      // out, and on a busy machine that took long enough to come off the
      // time, so the fill stood a hair short of full under the hand.
      if (pointer || focused || holding()) {
        held = true;
        stand();
        onhold?.(true);
      } else {
        since = performance.now();
        run();
        timer = window.setTimeout(over, left);
      }
      // Come up under the hand, it holds the others too.
      if (pointer || focused) settleAll();
      document.addEventListener("pointerover", moved, true);
      document.addEventListener("pointermove", moved, { capture: true, passive: true });
      document.addEventListener("pointerout", gone, true);
      host?.addEventListener("focusin", tookFocus);
      host?.addEventListener("focusout", leftFocus);
      return () => {
        clearTimeout(timer);
        cancelAnimationFrame(outside);
        fill?.cancel();
        if (held) onhold?.(false);
        document.removeEventListener("pointerover", moved, true);
        document.removeEventListener("pointermove", moved, true);
        document.removeEventListener("pointerout", gone, true);
        host?.removeEventListener("focusin", tookFocus);
        host?.removeEventListener("focusout", leftFocus);
        group.leave();
      };
    });
  }

  // How far work has come only ever goes forward, so the fill only ever
  // glides forward. A share smaller than the last one is work that started
  // over, a step after the one before, and it gets a fill of its own
  // standing where the share is, rather than the old fill sliding back.
  let last = -1;
  let laps = 0;
  const lap = $derived.by(() => {
    if (fraction >= 0 && fraction < last) laps++;
    last = fraction;
    return laps;
  });

  // Where the motes rise and how long each one takes. Fixed rather than
  // drawn at random, because a random number would be a new one on every
  // render and the motes would jump about while the work ran.
  const specks = [
    { at: 14, wait: 0, over: 2.6, sway: 5 },
    { at: 33, wait: 900, over: 3.1, sway: -4 },
    { at: 52, wait: 400, over: 2.4, sway: 6 },
    { at: 71, wait: 1500, over: 2.9, sway: -6 },
    { at: 88, wait: 1100, over: 2.7, sway: 4 },
  ];
</script>

<span class="beam" class:still aria-hidden="true">
  {#if drain > 0}
    <span class="fill"><i class="run" {@attach runDown}></i></span>
  {/if}
  {#if rim && !still && drain <= 0}<span class="ring" class:seldom class:once></span>{/if}
  {#if motes && !still && drain <= 0}
    <span class="motes">
      {#each specks as m (m.at)}
        <i
          class="mote"
          style="left: {m.at}%; animation-delay: {m.wait}ms; animation-duration: {m.over}s; --sway: {m.sway}px"
        ></i>
      {/each}
    </span>
  {/if}
  {#if fraction >= 0}
    <!-- The fill is as wide as the control and slides in from the left,
         so it is moved and never laid out again: a width that changes is
         worked out on the main thread every frame, a transform is carried
         by the compositor. It stands on a whole pixel of the screen, see
         .fill. A share that falls is work starting over, which is a new
         fill where the share is, never the old one going back. Its share
         is on it as it came, for what reads it. -->
    {#key lap}
      <span class="fill"
        ><i
          data-share={fraction}
          style="transform: translateX(round(calc({(Math.min(Math.max(fraction, 0), 1) - 1).toFixed(6)} * 100cqw), var(--hair)))"
        ></i></span
      >
    {/key}
  {/if}
</span>

<style>
  /* Behind the words of the control and over its background and its
     line. The control makes the stacking context this is negative in, so
     nothing else on the page is disturbed by it, and the browser paints
     a context's own border before anything inside it, so the beam lies on
     the line.

     It covers the control and the line round it, which lies --beam-edge
     outside what the control holds: the control's border, or the lines
     round a row of a card. Its corners are the control's own, which are
     the corners of the outside of that line, so the light follows the
     line round the corners too. A box inside a control is only ever as
     big as the inside of its border, and a beam that size ran a pixel
     inside the line, which Tim saw. */
  .beam {
    position: absolute;
    inset: calc(-1 * var(--beam-edge, 0px));
    z-index: -1;
    border-radius: inherit;
    overflow: hidden;
    pointer-events: none;
  }

  /* The beam. A comet of light turns behind the control and only the
     rim of it shows, so what is seen is a light running round the edge,
     clockwise, over and over.

     It is one square turning rather than a gradient whose angle is
     animated: an angle needs @property to animate at all, and a square
     turning is a transform, which the compositor does without painting
     anything again. */
  .ring {
    position: absolute;
    inset: 0;
    border-radius: inherit;
    /* How thick the light is: as thick as the line it runs on. The mask
       below keeps this rim and throws the middle away. */
    padding: max(1px, var(--beam-edge, 0px));
    -webkit-mask:
      linear-gradient(#000 0 0) content-box,
      linear-gradient(#000 0 0);
    -webkit-mask-composite: xor;
    mask:
      linear-gradient(#000 0 0) content-box,
      linear-gradient(#000 0 0);
    mask-composite: exclude;
    overflow: hidden;
  }

  /* Twice as wide as the control and square, so it covers every corner
     whatever shape the control is, and the same light reaches all four.
     There are two of these turning, the bright comet and a broad faint
     wash behind it, at five turns and three turns of the same round, so
     they are never in the same place twice inside a round. Both are short
     arcs of the circle: a wide button's long edge is nearly half the
     circle from the middle, so an arc of half the circle would light a
     whole edge at once and read as a border that is simply on. They
     are never in the same place twice inside a round, so the rim never
     shows the same picture twice, and the round is three times what one
     turn used to be. */
  .ring::before,
  .ring::after {
    content: "";
    position: absolute;
    top: 50%;
    left: 50%;
    width: 200%;
    aspect-ratio: 1;
    transform: translate(-50%, -50%);
    animation-duration: 6.5s;
    animation-iteration-count: infinite;
  }

  /* The comet. Five turns to the round, and no two of them alike: it
     gets away, eases right off through one long side, comes back hard
     through the next, sits down again and finishes quickly. Slowest to
     fastest is near three to one, which is enough to see without ever
     looking like a fault. It never stops and it never goes back: a light
     that hesitates on a border reads as broken and a light that backs up
     reads as a stutter, so the slowest part is still three fifths of
     the round's own pace. A plain turn for an engine that cannot read the
     curve, then the curve. */
  .ring::before {
    background: conic-gradient(
      from 0deg,
      transparent 0%,
      transparent 82%,
      var(--accent) 90%,
      var(--accent-hi) 96%,
      var(--lit, var(--accent-lit)) 99%,
      transparent 100%
    );
    animation-name: turn;
    animation-timing-function: linear;
    animation-timing-function: linear(
      0,
      0.073 7%,
      0.206 16%,
      0.294 26%,
      0.366 38%,
      0.43 46%,
      0.534 54%,
      0.681 63%,
      0.764 72%,
      0.823 82%,
      0.883 90%,
      0.956 96%,
      1
    );
  }

  /* The wash behind it. Three turns to the round, at one speed, against
     the comet's five, so the two meet at a different place every time and
     the pair only comes back to where it started once in a round. */
  .ring::after {
    background: conic-gradient(
      from 0deg,
      transparent 0%,
      transparent 40%,
      var(--accent) 52%,
      var(--accent) 58%,
      transparent 71%,
      transparent 100%
    );
    animation-name: lap;
    animation-timing-function: linear;
    opacity: 0.5;
  }

  @keyframes turn {
    from {
      transform: translate(-50%, -50%) rotate(0turn);
    }
    to {
      transform: translate(-50%, -50%) rotate(5turn);
    }
  }

  @keyframes lap {
    from {
      transform: translate(-50%, -50%) rotate(0turn);
    }
    to {
      transform: translate(-50%, -50%) rotate(3turn);
    }
  }

  /* The beam that comes by now and then: the comet alone, once round in
     the first fifth of a round of nine seconds, and the rim rests. It
     fades in as it sets off, springs away and eases into its arrival,
     and fades out still going, a little past where it started. It never
     goes back, the same rule as the beam that runs with work: a bounce
     that backed up read as the light reversing. The curve only rises,
     so the light only ever moves forward. */
  .ring.seldom::after {
    display: none;
  }

  .ring.seldom::before {
    animation-name: once;
    animation-duration: 9s;
    animation-timing-function: linear;
  }

  .ring.seldom.once::before {
    animation-iteration-count: 1;
    animation-fill-mode: forwards;
  }

  @keyframes once {
    0% {
      transform: translate(-50%, -50%) rotate(0turn);
      opacity: 0;
      animation-timing-function: cubic-bezier(0.3, 0.75, 0.35, 1);
    }
    3% {
      opacity: 1;
    }
    13% {
      opacity: 1;
    }
    20%,
    100% {
      transform: translate(-50%, -50%) rotate(1.15turn);
      opacity: 0;
    }
  }

  /* Inside the line, cut to the inside of its corners: a border as wide
     as the line, which nothing is drawn in, makes the inside of the box
     exactly what the line leaves, and the browser rounds the inside of a
     border by the corner less the line, so no corner of the fill or a
     mote is a hair rounder than the line round it. The same for the fill
     below. */
  .motes {
    position: absolute;
    inset: 0;
    border: var(--beam-edge, 0px) solid transparent;
    border-radius: inherit;
    overflow: hidden;
  }

  /* The motes the beam sheds. A speck of light with no edge to it, so a
     fraction of a pixel has nothing to step, and it is gone before it
     reaches the top. */
  .mote {
    position: absolute;
    bottom: -3px;
    width: 3px;
    height: 3px;
    border-radius: 50%;
    background: var(--lit, var(--accent-lit));
    box-shadow: 0 0 4px var(--lit, var(--accent-lit));
    opacity: 0;
    animation-name: drift;
    animation-timing-function: cubic-bezier(0.35, 0, 0.5, 1);
    animation-iteration-count: infinite;
  }

  @keyframes drift {
    from {
      transform: translate(0, 0) scale(0.5);
      opacity: 0;
    }
    18% {
      opacity: 0.85;
    }
    to {
      transform: translate(var(--sway), calc(-1 * var(--control-h))) scale(1);
      opacity: 0;
    }
  }

  /* How far the work has come, inside the control: the app's colour with
     a bright head at the front. A wash rather than the colour itself,
     because the words of the control stand over it. */
  .fill {
    position: absolute;
    inset: 0;
    border: var(--beam-edge, 0px) solid transparent;
    border-radius: inherit;
    overflow: hidden;
    /* What 100cqw means to the fill inside: its own width. */
    container-type: inline-size;
  }

  /* The fill stands on a whole pixel of the screen, so a report that
     moves the work on by less than a pixel, as a large download's does
     every second, moves nothing and starts no glide. It is drawn on a
     surface of its own all the time, not only while it glides. A fill
     that went onto one for each glide and back after it can be drawn
     another way for those moments: in the user's recording of a model
     downloading, its head dimmed for the length of every glide, once a
     second, and came back. */
  .fill i {
    will-change: transform;
    display: block;
    position: relative;
    width: 100%;
    height: 100%;
    overflow: hidden;
    /* Square, so the head is a straight line of light. */
    border-radius: 0;
    background: linear-gradient(
      90deg,
      var(--wash-from, var(--accent-fill)) 0%,
      var(--wash-to, var(--accent-fill-hi)) 100%
    );
    /* The head of the fill: a line of light with a glow thrown ahead of
       it, so where the work has got to is something to look at rather
       than the place one shade becomes another. */
    box-shadow:
      inset -2px 0 var(--lit, var(--accent-lit)),
      10px 0 14px -6px var(--lit, var(--accent-lit));
    /* How it follows the number. Work reports in steps, so it eases to
       each. */
    transition: transform 0.25s cubic-bezier(0.4, 0, 0.2, 1);
  }

  /* The light passing over what is done, so what is done is alive to look
     at rather than a flat wash, and a fill never stands still while the
     work runs. */
  .fill i::after {
    content: "";
    position: absolute;
    inset: 0;
    background: linear-gradient(
      90deg,
      transparent 0%,
      rgba(255, 255, 255, 0.16) 50%,
      transparent 100%
    );
    animation: sheen 2.4s cubic-bezier(0.45, 0, 0.2, 1) infinite;
  }

  /* Time running out: the fill from full to nothing, carried by the
     compositor like every other fill, see runDown. */
  .fill i.run {
    transition: none;
  }

  /* The light over it runs the way the time does, right to left. Carried
     over from the fill of work, it ran left to right, against the fill
     it lay on. */
  .fill i.run::after {
    animation-direction: reverse;
  }

  /* Paused: the fill and the line at its head, and nothing that moves. */
  .still .fill i {
    box-shadow: inset -2px 0 var(--lit, var(--accent-lit));
  }

  .still .fill i::after {
    animation: none;
    opacity: 0;
  }

  /* Where the rim cannot be cut out of the square, there is no beam and
     the control wears a steady rim instead. Everything else stays. */
  @supports not ((mask-composite: exclude) or (-webkit-mask-composite: xor)) {
    .ring {
      display: none;
    }

    .beam {
      box-shadow: inset 0 0 0 1px var(--accent-hi);
    }
  }

  /* Nothing moves, and the beam is a steady rim of the app's colour, so a
     control with work in it still says so. */
  @media (prefers-reduced-motion: reduce) {
    .fill i::after {
      animation: none;
      opacity: 0;
    }

    .ring::before {
      animation: none;
      background: var(--accent-hi);
    }

    .ring.seldom::before {
      background: none;
    }

    .ring::after {
      animation: none;
      background: none;
    }

    .mote {
      display: none;
    }
  }
</style>
