// A walk over playback: the space bar, playing for a moment or to the
// end, with cuts made and put back and the playhead put anywhere, in an
// order a seed decides. Besides the rules every walk keeps, see rules.mjs,
// it watches every frame the video preview puts on screen while a clip
// plays. See docs/TESTING.md.
//
//   SEED=12 STEPS=25 BRIDGE_URL=http://127.0.0.1:8123/ node playback.mjs
import { begin, walk } from "./walk.mjs";
import { handles, inside, middle, high, ask, recordFrames, preview, engineState, clickOnTrack, doubleClickOnTrack, dragOnTrack, settle, playFor, playUntil, pressPlay } from "./bridge.mjs";
import { overlaid } from "./rules.mjs";

const w = await begin({ steps: 25 });
const { page, rng, watch } = w;
const fps = (await ask(page, "Source", watch.at.path)).fps;
const frame = 1 / fps;
const at = () => preview(page, frame);

// Whether a press of the space bar plays the clip rather than the episode
// from the playhead: when the playhead is on the clip, which the app
// shows by not dimming the chosen clip on the clip timeline. Read off the
// app, never worked out here: a walk that decided it by itself was a
// second idea of where play starts, and drifted from the app's when 2.121
// made it a state.
const playsClip = () =>
  page.evaluate(() => {
    const chosen = window.__front().querySelector(".clip-timeline .chosen");
    return !!chosen && !chosen.classList.contains("dim");
  });

// Every frame put on screen while a clip played is one of the clip's: in
// one of its pieces, a frame of give either side, since the frame that
// holds a piece's first moment starts before it.
function framesInClip(frames, p) {
  const out = frames.filter((t) => !p.some((x) => t >= x.start - frame - 1e-3 && t < x.end + frame));
  if (out.length) {
    watch.broke(
      "a playing clip shows only its own frames",
      `pieces ${p.map((x) => `${x.start.toFixed(2)}-${x.end.toFixed(2)}`).join(" ")}\nframes not in them ${out.map((t) => t.toFixed(3)).join(" ")}`,
    );
  }
}

// On every animation frame of a play, the video preview shows the video
// alone while the playhead is on the video, and the clip's crop frame and
// captions while it is on the clip, see overlaid in rules.mjs.
function overlaysFollow(overlays, state) {
  const broke = overlaid(overlays, state, frame);
  if (broke) watch.broke("the video preview shows the clip only on the clip", broke);
}

// Paused, the picture stays where it was paused: the playhead stays, and
// the frame on screen is the one that holds it, or where a play stopped on
// the clip's end, the frame that holds the moment a frame before it, the
// last the short shows, see framewire.Grid.Holding. Read before and after
// the app has settled, so whatever the pause set going has ended. A moment
// a hair before a frame's start is in that frame, counted as the engine
// counts it, in whole microseconds: a pause a millisecond before a frame
// showed that frame, and the walk, counting in seconds, wanted the one
// before, issue #704. At a whole rate, which every video of the walks has,
// the count is exact.
const holding = (t) => Math.floor((Math.round((t + 0.001) * 1_000_000) * fps) / 1_000_000);
async function staysPaused(what) {
  const a = await at();
  await settle(page);
  const b = await at();
  const holds = holding(b.at) * frame;
  const endsOn = holding(b.at - frame) * frame;
  const pictured = Math.abs(b.frame - holds) < 1e-6 || Math.abs(b.frame - endsOn) < 1e-6;
  if (!a.paused || !b.paused || Math.abs(a.at - b.at) > 1e-3 || !pictured) {
    watch.broke(
      "paused, the picture stays",
      `${what}: at ${a.at.toFixed(3)}, then ${b.at.toFixed(3)}, frame ${b.frame.toFixed(2)} on screen, paused ${a.paused} then ${b.paused}`,
    );
  }
}

// Puts the playhead a moment before the last cut, or before the clip's
// end when it has no cut, with a click on the clip timeline. Where on the
// clip timeline a moment is comes from the two edge handles, which stand
// centred on the clip's start and end. Left where it was when that place
// is close to a handle, which a click there would take hold of.
async function nearEnd(p, g) {
  const last = p[p.length - 1];
  const before = p[p.length - 2];
  const t = before ? Math.max(before.start + 0.1, before.end - 1.5) : Math.max(last.start + 0.1, last.end - 3);
  const s = middle(g.start);
  const e = middle(g.end);
  const x = s + ((t - p[0].start) / (last.end - p[0].start)) * (e - s);
  const handle = [g.start, g.end, ...g.cutEdges].some((h) => Math.abs(middle(h) - x) < 10);
  if (handle || !inside(g.track, x)) return;
  await clickOnTrack(page, x, high(g.track));
  await settle(page);
}

const gestures = [
  {
    name: "play",
    weight: 4,
    when: () => true,
    async run() {
      const state = await engineState(page, watch.at);
      const p = state.segments;
      const from = (await at()).at;
      const clip = await playsClip();
      const ms = 300 + rng.int(2700);
      const stop = await recordFrames(page, frame);
      await page.evaluate(() => document.body.focus());
      // Plays ms of the episode by the playhead, not by the clock, and
      // pauses in the frame it has gone that far, or lets a clip that
      // reached its end first stand, see playFor.
      await playFor(page, ms / 1000);
      const { frames, moved, overlays } = await stop();
      if (!frames.length && !moved) watch.broke("the space bar plays", `played ${ms} ms of the episode from ${from.toFixed(3)} and no frame came`);
      if (clip) framesInClip(frames, p);
      overlaysFollow(overlays, state);
      await staysPaused(`after playing ${ms} ms of the episode`);
      return `play ${clip ? "the clip" : "the episode"} from ${from.toFixed(2)} for ${ms} ms of the episode`;
    },
  },
  {
    // loop says whether L loops the clip on the way, when the walk makes
    // this first, see the end of this file. Otherwise the seed says.
    name: "end",
    weight: 1,
    when: () => true,
    async run(g, { loop } = {}) {
      const state = await engineState(page, watch.at);
      const p = state.segments;
      const made = loop !== undefined;
      const off = (why) => {
        if (made) watch.broke("a clip is played to its end on every walk", why);
        return `nothing, ${why}`;
      };
      if (!(await playsClip())) return off("the playhead is on the video");
      // Played from anywhere, a clip has up to half a minute to reach its
      // end, every frame of it drawn, which took half a minute when plays
      // ran in real time and is still most of what a walk draws. So the
      // playhead goes a moment before the last cut first, which is
      // still a cut to jump on the way, or before the end when there is
      // none.
      await nearEnd(p, g);
      if (!(await playsClip())) return off("a click on the clip timeline put the playhead on the video");
      const from = (await at()).at;
      // A clip at its end starts over, so as long as the whole clip, from
      // its first piece's start to its last piece's end: playUntil counts
      // the jump over each cut as time gone on, so the pieces alone come
      // short of the end by the cuts between them.
      const length = p[p.length - 1].end - p[0].start;
      const stop = await recordFrames(page, frame);
      await page.evaluate(() => document.body.focus());
      // Played with the sound card held until the app has settled on the
      // press, see pressPlay. Not held, a settle in WebKit with motion
      // lasted as long as the play, and the loop below came after its end.
      if (!(await pressPlay(page))) {
        await stop();
        return off("the space bar started no play");
      }
      const end = p[p.length - 1].end;
      // Half the time L loops the clip on the way and L again stops the
      // loop a moment before the end, once the next time through is worked
      // out, which is how Tim heard the clip's start play on after the
      // play had stopped at its end.
      const looped = made ? (loop ? 1 : 0) : rng.next() < 0.5 ? 0.3 + rng.next() * 2 : 0;
      // Each wait ends at the latest once the play has gone on by the
      // whole clip and a second more, in the episode's own time, so a clip
      // that plays on breaks the rule below. A play that stalls is ended by
      // the timeout of make walks, which prints the step.
      if (looped) {
        await page.keyboard.press("l");
        await playUntil(page, { past: end - looped, most: length + 1 });
        await page.keyboard.press("l");
      }
      await playUntil(page, { most: length + 1 });
      const { frames, overlays } = await stop();
      framesInClip(frames, p);
      overlaysFollow(overlays, state);
      // At the clip's end, the play stops: no more than half a second of
      // animation frames with the playhead there and the button on Pause.
      const stood = overlays.filter((o) => o.playing && o.at >= end - 1.5 * frame).length;
      if (stood > 30) {
        watch.broke("a clip played to its end stops there", `${stood} animation frames played on with the playhead at the end ${end.toFixed(3)}${looped ? ", loop switched off on the way" : ""}`);
      }
      const v = await at();
      if (!v.paused || Math.abs(v.at - end) > frame + 0.1) {
        watch.broke("a clip played to its end stops there", `end ${end.toFixed(3)}, stopped ${v.paused} at ${v.at.toFixed(3)}`);
      }
      await staysPaused("at the end");
      return `play the clip from ${from.toFixed(2)} to its end${looped ? `, loop on and off ${looped.toFixed(1)} s before it` : ""}`;
    },
  },
  {
    // The clip starts with the bridge's episode, so there is nothing of
    // the episode before it until its start is trimmed.
    name: "trim",
    weight: 1,
    when: (g) => g.end.x - (g.start.x + g.start.w) > 400 && g.start.x - g.track.x < 40,
    async run(g) {
      const px = 80 + rng.int(220);
      await dragOnTrack(page, middle(g.start), high(g.track), px, false);
      return `drag the clip's start by ${px} px`;
    },
  },
  {
    // Plays the episode from before the clip on into it, which is on the
    // video the whole way, so the video preview shows the video alone.
    name: "into",
    weight: 2,
    when: (g) => g.start.x - g.track.x > 40,
    async run(g) {
      const state = await engineState(page, watch.at);
      const start = state.segments[0].start;
      const x = g.track.x + 4 + rng.next() * (g.start.x - g.track.x - 12);
      await clickOnTrack(page, x, high(g.track));
      await settle(page);
      const from = (await at()).at;
      const stop = await recordFrames(page, frame);
      await page.evaluate(() => document.body.focus());
      await page.keyboard.press("Space");
      // Half the time the hand skips ahead on the way, shift and the right
      // arrow, or the arrow alone, after every 0.3 s of the episode played:
      // on the video either is a skip through the episode, and the clip
      // stays dimmed.
      const skip = rng.next() < 0.5 ? rng.pick(["Shift+ArrowRight", "ArrowRight"]) : "";
      const past = (to) => page.evaluate((to) => Number(window.__front().querySelector(".screen").dataset.playhead) > to, to);
      // Either way the play goes on until the playhead is past the clip's
      // start, or has stopped, or has gone on by the way there and five
      // seconds more of the episode.
      const most = start - from + 5;
      if (skip) {
        let gone = 0;
        while (gone <= most && !(await past(start + 1.5))) {
          // The next skip once the play has gone on 0.3 s from where this
          // one landed.
          await page.keyboard.press(skip);
          await settle(page);
          const now = await playUntil(page, { past: (await at()).at + 0.3, most: most - gone });
          gone += now.gone;
          if (!now.playing) break;
        }
      } else {
        await playUntil(page, { past: start + 1.5, most });
      }
      await page.evaluate(() => {
        if (document.querySelector('button[aria-label="Play"]')) return;
        const key = { key: " ", code: "Space", bubbles: true, cancelable: true };
        document.body.dispatchEvent(new KeyboardEvent("keydown", key));
        document.body.dispatchEvent(new KeyboardEvent("keyup", key));
      });
      const { overlays } = await stop();
      const to = (await at()).at;
      if (to < start + 1) watch.broke("the episode plays on into the clip", `played from ${from.toFixed(3)} to ${to.toFixed(3)}, the clip starts at ${start.toFixed(3)}`);
      const lit = overlays.find((o) => o.playing && !o.video);
      if (lit) watch.broke("the episode plays on into the clip", `the clip lit up at ${lit.at.toFixed(3)}${skip ? ` with ${skip} pressed on the way` : ""}`);
      overlaysFollow(overlays, state);
      await staysPaused("after playing into the clip");
      return `play the episode from ${from.toFixed(2)} into the clip to ${to.toFixed(2)}${skip ? `, ${skip} on the way` : ""}`;
    },
  },
  {
    name: "cut",
    weight: 2,
    when: (g) => g.end.x - (g.start.x + g.start.w) > 60,
    async run(g) {
      const from = Math.max(g.start.x + g.start.w + 10, g.track.x + 4);
      const to = Math.min(g.end.x - 10, g.track.x + g.track.w - 4);
      const x = from + rng.next() * (to - from);
      await doubleClickOnTrack(page, x, high(g.track));
      return `double-click in the clip at ${Math.round(x)} px`;
    },
  },
  {
    name: "join",
    weight: 1,
    when: (g) => g.cuts.some((c) => inside(g.track, middle(c))),
    async run(g) {
      const c = rng.pick(g.cuts.filter((c) => inside(g.track, middle(c))));
      await doubleClickOnTrack(page, middle(c), high(g.track));
      return `double-click on the cut at ${Math.round(middle(c))} px`;
    },
  },
  {
    name: "seek",
    weight: 2,
    when: () => true,
    async run(g) {
      const x = g.track.x + 4 + rng.next() * (g.track.w - 8);
      await clickOnTrack(page, x, high(g.track));
      return `click the clip timeline at ${Math.round(x)} px`;
    },
  },
  {
    name: "walk",
    weight: 1,
    when: () => true,
    async run() {
      const key = rng.next() < 0.7 ? "Shift+ArrowRight" : "Shift+ArrowLeft";
      await page.evaluate(() => document.body.focus());
      await page.keyboard.press(key);
      return key;
    },
  },
];

// Every walk plays the clip to its end first, once with L on and off on
// the way and once without, whatever its seed draws later. Left to the
// seeds, none of the three CI walks played the loop to the end, #479.
await walk(w, gestures, {
  look: handles,
  first: [
    ["end", { loop: true }],
    ["end", { loop: false }],
  ],
  async show(page) {
    const v = await at();
    return `at ${v.at.toFixed(2)}${v.paused ? "" : " playing"}`;
  },
});
