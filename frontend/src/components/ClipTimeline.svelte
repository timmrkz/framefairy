<script lang="ts" module>
  // What the row under the clip timeline says about the chosen clip.
  export type ClipNumbers = {
    // The clip they are about, so a card reads them only for its own clip
    // and never for a moment the ones of the clip chosen before.
    key: string;
    start: number;
    end: number;
    seconds: number;
    pieces: number;
    saving: boolean;
  };

  // The shapes of a keyframe and a thumbnail on the clip timeline:
  // Lucide's diamond and camera, the icons of their
  // buttons, drawn filled rather than as a line, the camera with its lens
  // left open. Plan row 2.234. A keyframe the crop glides into is the
  // circle of its button, round where the diamond's points say the crop
  // switches, #750, and about as much of the track as the diamond covers.
  const DIAMOND =
    "M2.7 10.3a2.41 2.41 0 0 0 0 3.41l7.59 7.59a2.41 2.41 0 0 0 3.41 0l7.59-7.59a2.41 2.41 0 0 0 0-3.41l-7.59-7.59a2.41 2.41 0 0 0-3.41 0Z";
  const CIRCLE = "M12 3.5a8.5 8.5 0 1 0 0 17a8.5 8.5 0 1 0 0-17Z";
  // How wide the ring of a glide keyframe on its own is, in pixels on
  // screen: --frame-line in app.css, the clip's frame line it stands on,
  // so the two read as one line. A snippet's attributes cannot read the
  // token, so the number is said again here, and the glides walk checks
  // the two agree. Tim on #835, the ring was 2.25 px and looked heavy.
  const FRAME_LINE = 2;
  const CAMERA =
    "M13.997 4a2 2 0 0 1 1.76 1.05l.486.9A2 2 0 0 0 18.003 7H20a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V9a2 2 0 0 1 2-2h1.997a2 2 0 0 0 1.759-1.048l.489-.904A2 2 0 0 1 10.004 4z";
</script>

<script lang="ts">
  // The episode up close, always: the waveform and where the playhead
  // stands. With a clip selected it is that clip, with its pieces and the
  // cuts between them, and either edge can be dragged to trim. Edges land
  // on the frame, and with shift on words the way the render cuts them. Two fingers move along the episode
  // and pinch to zoom, the way an editing timeline does.
  import { onMount, tick, untrack } from "svelte";
  import {
    api,
    clock,
    type Gesture,
    type ClipEntry,
    type LitWord,
    type CaptionCue,
    type CropMark,
    type Framing,
    type GlideSpan,
  } from "../lib/api";
  import { cutsOf, type CaptionDraft } from "../lib/flow";
  import type { FrameTable } from "../lib/frames/table";
  import { Presses } from "../lib/twice";
  import { scrub as scrubPlayhead } from "../lib/scrub";
  import { spliced } from "../lib/splice";
  import { hoverClip } from "../lib/hover";
  import { arrowStep, type About } from "../lib/playhead";
  import { asleep, keysElsewhere } from "../lib/keys";
  import { keyOnPick } from "../lib/picked";
  import { said } from "../lib/said";
  import Info from "./Info.svelte";
  import Playhead from "./Playhead.svelte";
  import { afterRest } from "../lib/rest";
  import { columnLevels, HeldLoudness, LoudnessLooks, silent } from "../lib/loudness";

  let {
    path,
    clip,
    duration,
    loudnessStamp = "",
    soundless = false,
    time,
    shown = NaN,
    locked = false,
    frames = null,
    lit = [],
    onseek,
    onahead,
    onhold,
    dimmed = false,
    onreshape,
    onwalkclip,
    looping = false,
    playing = false,
    captions = [],
    captionTrack = "",
    lighting = null,
    captionPieces,
    arriving = false,
    guessed = false,
    captionLook = null,
    oncaptiontime,
    oncaptionshape,
    onremovecaption,
    onshape,
    thumbnails = [],
    onthumbnail,
    cropMarks = [],
    oncropmark,
    marks = [],
    hovered = "",
    onhover,
    onmark,
    centre,
    numbers = $bindable({ key: "", start: 0, end: 0, seconds: 0, pieces: 0, saving: false }),
    drawn = $bindable(false),
    waiting = false,
  }: {
    path: string;
    // The workspace is still opening and does not yet know the clip it
    // opens on. Nothing is read until it does: the minute around the start
    // of the episode was read first and then thrown away for the clip.
    waiting?: boolean;
    // Without a clip the timeline follows the playhead through the episode.
    clip: ClipEntry | null;
    duration: number;
    // Go's stamp of the video's loudness, which is the waveform: it
    // changes whenever the loudness does, as it is measured and heard, and
    // the loudness is read again then, see EpisodeStatus.loudness.
    loudnessStamp?: string;
    // The whole video is measured and none of it is loud enough to draw,
    // as Go says, EpisodeStatus.silent: the flat line alone read as an
    // empty clip timeline, so the track says No sound over it.
    soundless?: boolean;
    time: number;
    // Where the frame on the video preview begins, the frame a mark lights
    // for, which at the end of a clip played through is its last frame
    // while the playhead stands past it. NaN goes by the playhead.
    shown?: number;
    locked?: boolean;
    // Which frame of the video holds a moment, as the engine says, see
    // FrameTable. Null until it is read.
    frames?: FrameTable | null;
    // The words the caption lights up, on the episode's clock. Shift and
    // an arrow key step through these, because these are the words anyone
    // can see. They are not the words of the transcript: a correction that
    // reads as two words is two here and one there, so a word added by
    // hand is in this list and in no other, and a word a cut takes out is
    // in the transcript and never in this one.
    lit?: LitWord[];
    // Puts the playhead at a moment. A gesture about the clip itself, an
    // edge, a trim or a caption, says so, and the playhead is then on the
    // clip whatever the moment, and a step while the episode plays on the
    // video says that, see placeOf in lib/playhead.ts. A step from word to
    // word says so, and the word it lands on bounces in the video preview.
    onseek: (t: number, about?: About, wordStep?: boolean) => void;
    // Paused and at rest, the moments Shift and an arrow would step to
    // next, the word after the playhead and the word before, so their
    // frames are read before the step asks for them.
    onahead?: (times: number[]) => void;
    // The hand has taken hold of the playhead, or let go of it, so a play
    // can wait under the hand, see hold in Player.svelte.
    onhold?: (held: boolean) => void;
    // Whether the playhead is on the video rather than on the clip, so
    // everything drawn for the clip is dimmed as one: its rules are not in
    // play.
    dimmed?: boolean;
    // A gesture let go of: an edge of the clip trimmed, a part taken out,
    // the edges of a cut moved, a cut put back. The engine makes the change
    // it showed while the hand moved, see engine/shape.go.
    // It comes with where the playhead stood when the hand took hold and
    // where the gesture left it, so an undo puts both back. Every call
    // that saves a change to the clip names the clip the hand worked on,
    // because the save goes out after the hand let go, and by then
    // another clip may be the chosen one.
    onreshape?: (clip: ClipEntry, g: Gesture, playhead: [number, number]) => Promise<void>;
    // Walking the words has run off the end of the clip. The words of the
    // clip beside it are not here to walk on to, they arrive with its
    // captions, so the workspace is asked and it takes it from there.
    onwalkclip?: (back: boolean) => void;
    // Whether the clip loops. Walking its words then comes round inside it
    // rather than walking off to the clip beside it.
    looping?: boolean;
    // Whether the playhead is playing, so the view can keep it in sight.
    playing?: boolean;
    // The clip's captions, on the clip's clock, as the render shows them.
    // They are drawn along the foot of the track, and either edge of one
    // can be dragged where the words are a little off from what is heard.
    captions?: CaptionCue[];
    // The clip's pieces the captions were made for, whose clock they are
    // on, see CaptionsView in lib/api.ts. Without them, the clip's own.
    captionPieces?: { start: number; end: number }[];
    // The track of those captions, see CaptionsView: a step of a drag sends
    // only the captions near what the hand changed, to go with these.
    captionTrack?: string;
    // The word the frame on screen lights, as the engine drew it there: of
    // which track, which caption and which word, counted across its lines.
    lighting?: { track: string; caption: number; word: number } | null;
    // The clip is on its way, being made: its caption blocks come in one
    // after another as they arrive, so the clip is built in front of the
    // person rather than appearing whole.
    arriving?: boolean;
    // The clip on its way is known only where the Go side guesses it lies,
    // with no pieces yet: its frame is drawn and nothing in it reads as
    // kept.
    guessed?: boolean;
    // The colours the captions are burned in, as the video preview draws
    // them: the words, the box behind them and the pill behind the word
    // being spoken. A block wears all three, so a colour picked for the
    // short is seen here too.
    captionLook?: { text: string; box: string; highlight: string } | null;
    // A caption edge let go of: the word it begins or ends on and the new
    // moment, both in the episode, or a moment below nought to put it back
    // where its words put it. True when it was saved.
    oncaptiontime?: (
      clip: ClipEntry,
      word: number,
      edge: "start" | "end",
      at: number,
      toWords: boolean,
    ) => Promise<boolean>;
    // The captions as the engine has them with a caption edge where the
    // hand is, so the caption box in the video preview follows the drag.
    // Null once the captions have come back with it saved.
    oncaptionshape?: (shape: { cues: CaptionCue[]; track?: string } | null) => void;
    // A caption block clicked and then removed with delete, known by the
    // moment its first word starts in the episode. It throws when the
    // caption could not be removed, and the block comes back.
    onremovecaption?: (clip: ClipEntry, first: number) => Promise<void>;
    // The clip as a drag of an edge or a cut has it, its pieces and the
    // captions the engine made for them, or null when no drag is shaping
    // it. The video preview shows the same clip as the timeline on the way,
    // with the crop as the engine says it runs then, framing.
    // Playhead is where the playhead goes with the edge dragged, which it
    // reaches a frame after the clip is handed over, see seekSoon, and
    // nothing while it stays where it is.
    onshape?: (
      shape: {
        cues: CaptionCue[];
        pieces: { start: number; end: number; part: number }[];
        track?: string;
        playhead?: number;
        framing?: Framing;
      } | null,
    ) => void;
    // The clip's thumbnails, the moments of the episode the render takes a
    // picture of the short at. Each is a mark along the foot of the track.
    thumbnails?: number[];
    // A thumbnail dragged to another frame, from where it was to where it
    // was let go, both in the episode.
    onthumbnail?: (clip: ClipEntry, from: number, to: number) => Promise<void>;
    // The clip's keyframes, each a crop placed by hand on one frame. Each
    // is a diamond, or a circle, which the crop glides to from a circle, on the top
    // rule of the track. Plan row 3.26.
    cropMarks?: CropMark[];
    // A keyframe dragged to another frame, from where it was to where it
    // was let go, or removed, with to below nought.
    oncropmark?: (clip: ClipEntry, from: number, to: number) => Promise<void>;
    // Every clip of the episode, the way the range picker has them, so
    // the timeline zoomed out shows where the others are. The chosen one
    // is the frame and has no mark.
    marks?: {
      key: string;
      start: number;
      end: number;
      rendered: boolean;
      // A clip on its way, where its card says it lies. It keeps its mark
      // when it is written, because its card has the key of the clip.
      arriving?: boolean;
    }[];
    // A mark clicked, which chooses that clip, as on the range picker.
    onmark?: (key: string) => void;
    // Where across the app a fitted clip stands, the middle of the video
    // preview and the range picker. The track runs under all three columns
    // and the clip list is wider than the settings, so the middle of the
    // track is not the middle of the picture above it.
    centre?: () => number | undefined;
    // The clip under the hand, here, on the range picker or in the clip
    // list. Its mark is lit the way it is under the pointer, and when it is
    // the clip up close, its frame is.
    hovered?: string;
    onhover?: (key: string, on: boolean) => void;
    // What the clip is, for its card in the clip list and the row under
    // the timeline: its edges as they are dragged, how long it comes out
    // and in how many pieces, and whether an edit is still on its way to
    // disk.
    numbers?: ClipNumbers;
    // Whether the first reading of the loudness has come back, so the
    // track has something of the episode on it. The workspace
    // is not put in front of the person before, see ready in Episode.svelte.
    drawn?: boolean;
  } = $props();

  // The numbers travel out of here rather than standing over the
  // waveform, so the range picker and the waveform have nothing between
  // them.
  $effect(() => {
    numbers = {
      key: clip?.key ?? "",
      start,
      end,
      seconds: Math.round(drawnPieces.reduce((sum, p) => sum + p.end - p.start, 0)),
      pieces: drawnPieces.length,
      saving,
    };
  });

  // How much of the episode the timeline shows when no clip is selected.
  const loose = 60;
  // The most the timeline shows, the whole episode, or a minute while its
  // length is not known yet. It was never less than a minute, so a fifteen
  // second episode took the first quarter of the timeline and left the
  // rest an empty ruler with nothing to play. Without a clip it shows
  // the minute around the playhead, or all of a shorter episode.
  const widest = $derived(duration > 0 ? duration : loose);
  const roomy = $derived(Math.min(loose, widest));

  let track: HTMLDivElement;
  // The track and the playhead drawn over it, the whole of what a hand
  // can be over on the clip timeline.
  let over: HTMLDivElement;
  let canvas: HTMLCanvasElement;
  let width = $state(0);
  // Whether the track is in the page. A workspace put away is taken out
  // of it, see shelf in App.svelte, and a canvas out of the page has no
  // height and no colour of its own. A waveform drawn then, for a clip a
  // search chose while another video was in front, came out one pixel
  // high and black, and stayed so when the workspace came back. Issue
  // #759.
  let inPage = $state(false);
  let view = $state({ from: 0, to: 1 });
  // The whole loudness of the video as far as it is measured, which every
  // view is drawn from, see lib/loudness.ts. A swipe or a pinch asks the
  // Go side for nothing: the waveform is drawn in the same frame as the
  // hand moves, however fast it moves and however slow Go is.
  let loudness = $state.raw(silent);
  let viewFor = "";
  // Whether a view has been taken yet. It is state, because the effects
  // that follow the clip and the playhead return early until it is true,
  // and an effect that returned having read nothing else never runs
  // again.
  let loaded = $state(false);
  // True while the view is where a hand put it. Until it is let go of, the
  // clip and the playhead stop pulling it back.
  let held = $state(false);
  // The closest the timeline goes, in seconds.
  const nearest = 2;

  const segments = $derived(clip?.segments ?? []);
  const first = $derived(segments.length ? segments[0].start : 0);
  const last = $derived(segments.length ? segments[segments.length - 1].end : 0);
  const span = $derived(Math.max(view.to - view.from, 0.001));

  function x(t: number): number {
    return ((t - view.from) / span) * 100;
  }

  // The track's inside, a pixel in from either side, is where x() puts a
  // moment, so a moment under the hand is read from the same place.
  function timeAt(clientX: number): number {
    const box = track.getBoundingClientRect();
    return view.from + ((clientX - box.left - 1) / Math.max(box.width - 2, 1)) * span;
  }

  // Where a moment is drawn when what it stands for is a frame: on the
  // start of its frame, the way editors draw the playhead, a keyframe and
  // a marker. A thumbnail is kept on the middle of its frame and the
  // playhead anywhere in one, so drawn where they are they stood up to a
  // frame apart on the frame they share, and a mark lit by the playhead
  // stood beside it. Plan row 2.234.
  function onFrame(t: number): number {
    return frames ? frames.startOf(t) : t;
  }
  // Whether two moments are on one frame, as the engine's table says, so
  // an edge is put back where it was found only when it is not on its
  // frame already.
  function oneFrame(a: number, b: number): boolean {
    return frames ? frames.holding(a) === frames.holding(b) : a === b;
  }

  // Dragging the playhead, the same way as on the range picker, see
  // lib/scrub.ts.
  let scrubbing = $state(false);
  // An edge, a cut or a caption held under the hand.
  let gripping = $state(false);
  // Whether the hand held an edge, a cut or a caption during this play,
  // taken while it played or held when the play started. From then on the
  // play turns no page, see the page turn below, until the play stops, and
  // a new play turns pages again.
  let workedOn = $state(false);
  $effect(() => {
    if (!playing) workedOn = false;
    else if (gripping) workedOn = true;
  });
  // Whether a swipe or a pinch during this play moved the view, so the
  // play turns no page until its playhead is in the view again, see the
  // page turn below. Not state: only the page turn reads it, as time moves.
  let lookedAway = false;

  // One seek a frame while an edge is dragged, for the playhead that goes
  // with it, the same pace the playhead itself is dragged at.
  //
  // edgesWhilePlaying: an edge of the clip or of a cut, dragged or
  // clicked while the episode plays, moves no playhead and never stops
  // the play: the play takes in the clip as it is now ahead of the
  // playhead, see setProgram in lib/frames/queue.ts. The edit is saved
  // and drawn at once. Only the space bar and a click on the clip
  // timeline move a play, rule 6 of docs/VIDEO-PREVIEW.md. Tim saw the
  // play stutter with the hand on a cut's edge.
  let wanted = 0;
  let queued = 0;

  let wantedAbout: "clip" | undefined;

  function seekSoon(t: number, about?: "clip") {
    wanted = t;
    wantedAbout = about;
    if (queued) return;
    queued = requestAnimationFrame(() => {
      queued = 0;
      onseek(wanted, wantedAbout);
    });
  }

  // A double-click is told from the two presses rather than from the
  // browser's dblclick. The first press moves the playhead under the
  // pointer, so the second lands on the playhead's line, or on a cut's
  // edge, and a dblclick goes to whatever the second landed on. Over the
  // line it went nowhere, so a double-click in the clip did nothing at all
  // while one on a cut's edge did something. Told here, it is the same
  // gesture wherever the second press lands, see lib/twice.ts.
  const presses = new Presses();

  function twice(event: PointerEvent): boolean {
    return presses.twice({ at: event.timeStamp, x: event.clientX, y: event.clientY });
  }

  // What a double-click does: on a cut it removes the cut, so the part
  // plays again. Inside the clip it cuts a part out where it lands, a few
  // pixels wide, to be dragged to its size. Anywhere else it does nothing.
  function doubled(clientX: number) {
    if (!editable || !onreshape || !clip) return;
    const at = timeAt(clientX);
    // A cut is as wide as its handles reach, six pixels past either edge.
    // A click on an edge puts the playhead on it, so the second press of a
    // double-click there lands on the playhead's line, a hair outside the
    // cut, and cut a new part beside it instead of removing this one.
    const reach = Math.abs(timeAt(clientX + 6) - at);
    const hit = cuts.find((c) => at >= c.from - reach && at <= c.to + reach);
    if (hit) {
      void removeCut(hit.index);
      return;
    }
    if (!wholeClip || at < wholeClip.start || at > wholeClip.end) return;
    // What those forty pixels are worth in seconds, here, at this zoom.
    // timeAt is linear and unclamped, so the difference is the same
    // anywhere on the track, and reading it costs no layout: it is a
    // measurement read, never turned back into a size.
    const wide = Math.abs(timeAt(clientX + cutAtOnce) - at);
    void cutHere(at, wide);
  }

  // A gesture on the clip, and what the engine makes of it. The hand says
  // where it is and the engine says where that lands, see engine/shape.go:
  // on a frame or on a word, how far an edge may go, where the playhead
  // stands, which pieces the clip is left with and what its captions say.
  // Nothing about that is decided here. The timeline draws the answer, so
  // what is drawn is what the same gesture saves when the hand lets go.
  //
  // One question at a time, and always about where the hand is now: a drag
  // moves faster than the answers come, and the ones in between are of
  // places the hand has already left. After the hand lets go the answer
  // stays until the saved clip and its captions come back, which are the
  // same, so nothing jumps on the way. Raw, because the answer is only
  // ever replaced whole, and held is told from the captions by being the
  // very same list: kept deep, held was a proxy of it and never the same,
  // so the answer let go the moment the save came back, and for a frame
  // the captions as they were stood past the clip as it is, issue #825.
  let hand = $state<Gesture | null>(null);
  let saving = $state(false);
  let shaped = $state.raw<null | {
    pieces: { start: number; end: number; part: number; rotate?: number }[];
    framing?: Framing;
    cues: CaptionCue[];
    track?: string;
    held: CaptionCue[];
    playhead?: number;
  }>(null);
  let nextGesture: Gesture | null = null;
  let asking = false;
  // Whether a place the hand took the edge to is still to be answered and
  // drawn: a gesture asked or waiting to be, or a press waiting for the
  // drag before it. It is on the page as data-shaping, for the walks, which
  // let go only once the edge stands where the hand is, see busy.
  let shaping = $state(false);
  let starting = 0;
  function busy() {
    const now = asking || nextGesture !== null || starting > 0;
    if (now !== shaping) shaping = now;
  }
  let shapeFor = 0;
  // Who the playhead belongs to: every press on the clip timeline takes it,
  // and an answer that comes back for an earlier press puts the playhead
  // nowhere. A click on an edge and then at once on the track had the
  // edge's late answer put the playhead back on the edge.
  let owner = 0;
  // Where the playhead stood when the hand took hold, and where the
  // engine's answers have put it since. Kept here rather than read from
  // time when the hand lets go, because the last seek may not have
  // landed yet. Where it stood is read before the press moves it, so an
  // undo puts it back where it was before the edge was pressed, see press.
  let heldAt = 0;
  let leftAt = 0;
  let pressedFrom = 0;
  let pressedTo = 0;

  function shape(g: Gesture) {
    if (!hand) {
      heldAt = pressedFrom;
      leftAt = pressedTo;
    }
    hand = g;
    nextGesture = g;
    void ask();
    busy();
  }

  // Who waits for the last answer: letting go saves the gesture once the
  // place the hand left it is answered, see letGo.
  let waiters: (() => void)[] = [];
  function idle(): Promise<void> {
    if (!asking && !nextGesture) return Promise.resolve();
    return new Promise((done) => waiters.push(done));
  }

  async function ask() {
    if (asking) return;
    if (!nextGesture || !clip) {
      nextGesture = null;
      busy();
      const done = waiters;
      waiters = [];
      for (const w of done) w();
      return;
    }
    const g = nextGesture;
    const asked = clip;
    const mine = shapeFor;
    const following = owner;
    const held = captions;
    // The captions a step's answer goes with: the last step's, so a step
    // sends only what changed since it, however far the hand has gone, or
    // the clip's own before the first. The Go side checks they are of
    // this clip from these words, and sends all of them when not.
    const base = shaped?.track ? { cues: shaped.cues, track: shaped.track } : { cues: captions, track: captionTrack };
    nextGesture = null;
    asking = true;
    try {
      const answer = await api.shape(path, asked.plan, asked.id, g, base.track);
      // The playhead goes with the edge being dragged, so it is on the
      // clip, even a hair outside the pieces drawn so far. Not while the
      // episode plays: only the space bar and a click on the clip
      // timeline change a play, and an edge is neither, see edgesWhilePlaying.
      const follows = following === owner && clip?.key === asked.key && !!answer && answer.playhead >= 0 && !playing;
      if (mine === shapeFor && clip?.key === asked.key && answer) {
        shaped = {
          pieces: answer.pieces,
          framing: answer.framing,
          cues: spliced(base.cues, answer.captions?.captions ?? [], answer.captions?.splice),
          track: answer.captions?.track,
          held,
          playhead: follows ? answer.playhead : undefined,
        };
      }
      if (follows && answer) {
        leftAt = answer.playhead;
        seekSoon(answer.playhead, "clip");
      }
    } catch {
      // A gesture the engine says no to shows the last one it said yes to.
      // Letting go says what is wrong.
    } finally {
      asking = false;
      void ask();
    }
  }

  // The hand let go. The same gesture is saved, and a gesture that never
  // moved anything is let go of with nothing saved. The place the hand
  // left it is answered first, so the playhead stands on the edge saved:
  // a hand that let go while an answer was on its way left the last place
  // unasked, and the playhead stood where the edge had been a few frames
  // before.
  async function letGo(save: boolean, on: ClipEntry) {
    const g = hand;
    hand = null;
    if (!save || !g || !onreshape) {
      nextGesture = null;
      busy();
      shapeFor++;
      shaped = null;
      return;
    }
    saving = true;
    const key = edgeOf(g);
    pending = pending === "" || pending === key ? key : "*";
    unsent++;
    const before = saved;
    const run = (async () => {
      // Saved in the order they were let go, so an edge taken again while
      // the drag before it saves lands where the hand left it last.
      await before;
      await idle();
      unsent--;
      await reshape(g, [heldAt, leftAt], on);
    })();
    const done = run.then(tick, tick);
    saved = done;
    void done.then(() => {
      if (saved === done) pending = "";
    });
    await run;
  }

  // The last gesture saved, and the clip it hands back drawn. The next
  // press on another edge waits for it, so its gesture starts from the
  // clip as saved. The edges stay where a hand can take them while it
  // saves: they were taken off the page, and a press on an edge just let
  // go of went to the playhead standing on it, found by Tim.
  let saved: Promise<void> = Promise.resolve();
  // Which edge the saves on their way are of, "" when none is, "*" when
  // they are of more than one. The engine shapes a gesture against the
  // clip as saved, and a gesture says where its own edge goes and nothing
  // else, so the same edge taken again is answered right before the drag
  // before it is saved. It went with the hand from the start instead of
  // standing still until the save came back, which on a busy machine was
  // long enough to see (2.259). Another edge would be answered with the
  // first one back where it was, so it waits.
  let pending = "";
  // Saves let go of and not yet sent, which keep the timeline saving.
  let unsent = 0;
  const edgeOf = (g: Gesture) => (g.kind === "move" ? `move ${g.index}` : `${g.kind} ${g.edge}`);

  // A click on a cut's button moves no playhead, so it stays where it is.
  async function reshape(g: Gesture, playhead: [number, number] = [time, time], on = clip) {
    if (!onreshape || !on) return;
    saving = true;
    try {
      await onreshape(on, g, playhead);
    } finally {
      saving = unsent > 0;
    }
  }

  const reshaping = $derived(!!hand || saving);
  const samePieces = (a: { start: number; end: number }[], b: { start: number; end: number }[]) =>
    a.length === b.length &&
    a.every((p, i) => Math.abs(p.start - b[i].start) < 0.002 && Math.abs(p.end - b[i].end) < 0.002);
  $effect(() => {
    if (shaped && !reshaping && (captions !== shaped.held || !samePieces(segments, shaped.pieces))) {
      shaped = null;
    }
  });
  // Another clip chosen is another clip's gesture. The key and not the
  // clip, because an edit hands back the same clip as a new object, and
  // that must not let go of the answer while its captions are on their way.
  const clipKey = $derived(clip?.key);
  $effect(() => {
    void clipKey;
    shapeFor++;
    shaped = null;
    hand = null;
  });
  const shapedShown = $derived(!!shaped && (reshaping || captions === shaped.held));

  // The pieces as they are drawn: the engine's answer to the gesture in
  // hand, or the clip as it is saved. A cut being drawn takes its part out
  // of the pieces at once rather than being a block laid over them, so the
  // wash parts under the hand and the count under the timeline follows the
  // drag. What is happening is shown while it happens.
  const drawnPieces = $derived(
    shapedShown && shaped ? shaped.pieces : segments.map((s) => ({ start: s.start, end: s.end, part: s.part, rotate: s.rotate })),
  );
  const start = $derived(drawnPieces.length ? drawnPieces[0].start : 0);
  const end = $derived(drawnPieces.length ? drawnPieces[drawnPieces.length - 1].end : 0);
  const editable = $derived(!!clip && !locked && !saving);

  // The clip from its first piece to its last, cuts and all. It is one
  // clip however many holes are in it, and the rules above and below say
  // so by running the whole way.
  const wholeClip = $derived(drawnPieces.length ? { start, end } : null);

  // A cut is a part the clip leaves out, see cutsOf.
  const cuts = $derived(cutsOf(drawnPieces));
  // A cut the saved clip does not have yet is one being drawn.
  const savedCuts = $derived(
    segments.slice(1).map((p, i) => ({ from: segments[i].end, to: p.start })),
  );
  function drawing(c: { from: number; to: number }): boolean {
    return hand?.kind === "cut" && !savedCuts.some((s) => Math.abs(s.from - c.from) < 0.002);
  }

  // What an edge does with the hand: a gesture on the clip, made from how
  // far the hand has gone since the press, so a press beside the edge's
  // line does not make it jump. The engine says where the edge lands and
  // where the playhead goes, see edgePlayhead in engine/shape.go, and shift
  // puts the edge on words, read on every move, so letting go of shift
  // part way through goes back to frames.
  //
  // The gesture starts from where the edge is drawn, read once nothing on
  // its way can still move it. The hand can let go before the last place
  // it left is answered and take the edge again at once. Read at the
  // press, the edge was where the answer before had it, a frame behind
  // the hand, and the drag went on from there, back against the hand.
  // The late answer drew the edge where the hand had left it, but it was
  // the press before's, so it put the playhead nowhere, and the playhead
  // stood a frame away from the edge (#284). So the same edge taken again
  // starts once that answer is in, and the playhead goes onto the edge
  // then, unless the hand has pressed somewhere else since. Another edge
  // waits for the saves on their way as well, see pending.
  type Begun = { at: number; make: (delta: number, shift: boolean) => Gesture };
  function gestureGrip(key: string, begin: () => Begun | null) {
    const press = owner;
    // The clip the hand takes hold of. The release can come a while
    // later, after the saves before it, and the gesture is saved on this
    // clip even when another one is chosen by then.
    const on = clip;
    const pressed = begin();
    if (!pressed || !on) return null;
    const settled = pending === "" || pending === key;
    let begun = settled && !asking && !nextGesture ? pressed : null;
    let last: [number, boolean] | null = null;
    const go = (delta: number, shift: boolean) => {
      if (begun) shape(begun.make(delta, shift));
    };
    if (!begun) {
      starting++;
      busy();
    }
    const started = begun
      ? Promise.resolve()
      : (settled ? idle() : saved).then(() => {
          starting--;
          begun = begin();
          if (!begun) return busy();
          if (begun.at !== pressed.at && press === owner && !playing) {
            pressedTo = begun.at;
            seekSoon(begun.at, "clip");
          }
          if (last) go(...last);
          busy();
        });
    return {
      at: playing ? null : pressed.at,
      drag(delta: number, shift: boolean) {
        last = [delta, shift];
        go(delta, shift);
      },
      async release(moved: boolean) {
        await started;
        if (moved && begun) await letGo(true, on);
      },
    };
  }

  // Where the playhead stands for each edge of a piece drawn, as the
  // engine puts it, see SourceInfo.EdgePlayheads: the answer to the hand
  // while an edge or a cut is held, or the clip as it is saved.
  const drawnUps = $derived(
    ((shapedShown && shaped?.framing ? shaped.framing.segments : segments) ?? []).map((p) => p.up ?? [p.start, p.end]),
  );

  // An edge of the clip is dragged to trim it, and a double-click puts it
  // back where the clip was found.
  function edgeGrip(edge: "start" | "end"): Grip | null {
    if (!clip || locked || !onreshape) return null;
    const opens = edge === "start";
    const grip = gestureGrip(`trim ${edge}`, () => {
      // Where the drag before it left it, saved or on its way.
      const was = opens ? start : end;
      return {
        at: opens ? (drawnUps[0]?.[0] ?? was) : (drawnUps[drawnUps.length - 1]?.[1] ?? was),
        make: (delta, shift) => ({ kind: "trim", edge, index: 0, from: was + delta, to: 0, toWords: shift }),
      };
    });
    return grip && { ...grip, about: "clip", twice: () => void resetEdge(edge) };
  }

  // An edge of a cut is dragged the way a clip edge is, and the other edge
  // stays where it was. A double-click removes the cut.
  function cutGrip(index: number, side: "from" | "to"): Grip | null {
    if (!clip || locked || !onreshape) return null;
    const grip = gestureGrip(`move ${index}`, () => {
      const drawn = cuts.find((c) => c.index === index);
      if (!drawn) return null;
      const { from, to } = drawn;
      return {
        at: side === "from" ? (drawnUps[index]?.[1] ?? from) : (drawnUps[index + 1]?.[0] ?? to),
        make: (delta, shift) => {
          const t = (side === "from" ? from : to) + delta;
          return {
            kind: "move",
            edge: side,
            index,
            from: side === "from" ? t : from,
            to: side === "to" ? t : to,
            toWords: shift,
          };
        },
      };
    });
    return grip && { ...grip, about: "clip", twice: () => void removeCut(index) };
  }

  // How wide a cut taken out by a double-click starts, in pixels of the
  // track rather than in seconds.
  //
  // Seconds are the wrong measure for something whose whole job is to be
  // seen and taken hold of. A quarter of a second is wider than the whole
  // view with the timeline zoomed right in, so the cut arrives with both
  // its edges off screen and nothing to drag. On a four hour episode
  // zoomed right out it is a hair nobody can see, let alone grab. The
  // same number cannot be right at both ends of a range that wide, and
  // the thing that has to stay the same is what the hand sees.
  //
  // Forty, because the two edge handles are twelve wide each and centred
  // on the edges, so forty apart leaves clear block between them: both
  // edges can be told apart and either one grabbed without catching the
  // other.
  const cutAtOnce = 40;

  // A double-click in the clip takes a part out where it lands. Where it
  // goes exactly, and whether there is room for it, is the engine's.
  async function cutHere(at: number, wide: number) {
    await reshape({ kind: "cut", edge: "", index: 0, from: at - wide / 2, to: at + wide / 2, toWords: false });
  }

  // A double-click on an edge of the clip puts it back where the clip was
  // found, the way a double-click on a caption's edge puts that back where
  // its words put it. An edge already there stays where it is.
  async function resetEdge(edge: "start" | "end") {
    if (!clip) return;
    const at = edge === "start" ? clip.found[0] : clip.found[1];
    const now = edge === "start" ? first : last;
    if (oneFrame(at, now)) return;
    await reshape({ kind: "trim", edge, index: 0, from: at, to: 0, toWords: false });
  }

  // A double-click on a cut removes it, the way a double-click takes an
  // edit point out in an editing timeline. Not a single click, because a
  // cut is easy to land on by accident while moving the playhead.
  async function removeCut(index: number) {
    const cut = cuts.find((c) => c.index === index);
    if (!cut) return;
    await reshape({ kind: "join", edge: "", index: 0, from: (cut.from + cut.to) / 2, to: 0, toWords: false });
  }

  // The Go side is told where the view is, so the loudness is measured
  // there first, and answers with the readings of the view the window
  // does not hold, the way the video preview is answered with a frame,
  // see LoudnessLooks. The waveform is drawn from the loudness in hand.
  // The words Shift and an arrow walk are the caption's, see lit, so a
  // view asks for none: it asked for ten minutes of them after every
  // swipe, issue #932.
  //
  // It is told on every move, a swipe's too, because a look of a view
  // the window holds costs Go a few numbers, issue #937.
  function load(from: number, to: number) {
    view = { from, to };
    loaded = true;
    tell(from, to);
  }

  // The view as it is, nothing around it. What to measure after the view
  // is Go's to decide: a view widened here by one on each side made Go
  // fill three views before the one shown, #968.
  function tell(from: number, to: number) {
    looks.look(path, from, to);
  }

  // The loudness is read whole when the video opens, and again whenever
  // Go's stamp of it changes, which is when more is heard before all is
  // measured, and once the measuring has ended, never while the view
  // moves. A clip timeline out of the page reads nothing
  // until it is back, see HeldLoudness.
  const holding = new HeldLoudness((of, got) => {
    if (of !== path) return;
    loudness = got;
    looks.readWhole();
    drawn = true;
  });
  const looks = new LoudnessLooks(
    () => loudness,
    (of, got) => {
      if (of !== path) return;
      loudness = got;
      drawn = true;
    },
  );
  $effect(() => {
    holding.want(path, loudnessStamp, inPage);
  });

  // Brings a moment into the view without changing how much of the episode
  // the view shows. How close the timeline stands is the hand's: a pinch
  // sets it, and fitting a clip sets it, and nothing else may. Following
  // the playhead is not a reason to change it. It used to be: pressing the
  // space bar took the view back to a minute wide, so zooming in and
  // playing threw the zoom away every time.
  //
  // A view the moment is already well inside does not move at all, or it
  // would shuffle along every time the playhead crossed the middle.
  function bring(at: number) {
    const shown = span;
    const whole = Math.max(duration, shown);
    if (at > view.from + shown * 0.1 && at < view.from + shown * 0.9) return;
    const from = Math.max(0, Math.min(at - shown * 0.25, whole - shown));
    load(from, from + shown);
  }

  // Clicking a clip in the list puts the timeline back on it, even when it
  // is the clip that is already selected and the view was moved by hand.
  // Given a moment, the timeline goes there instead: putting the playhead
  // somewhere, a card clicked say, is asking to look there, clip or no
  // clip. The range picker centres it instead, see toPlayhead.
  export function fit(at?: number) {
    if (at === undefined) {
      fitView();
      return;
    }
    // With a clip chosen, looking somewhere else is a move by hand: the
    // view stays where it was put until the crosshair in the row below
    // takes it back to the clip. With no clip it simply follows the
    // playhead.
    held = !!clip;
    viewFor = clip?.key ?? "";
    bring(at);
  }

  // The crosshair in the row below goes to the playhead. Always, clip or no
  // clip. So does the playhead put or dragged on the range picker, which
  // the clip timeline follows in its middle over the whole video.
  //
  // Going back to the clip is what clicking the clip in the list does, and
  // it does it even for the clip already chosen, so the crosshair does not
  // need to do it as well. A control that went to the clip with one chosen
  // and to the playhead without could not be relied on for either.
  //
  // The playhead lands in the middle, because the whole reason to ask is to
  // see where it is. Everywhere else it sits a quarter in, where there is
  // room ahead of it for what is coming.
  //
  // With a clip chosen this counts as putting the view somewhere by hand,
  // or the effect below would pull it straight back to the clip. With no
  // clip the view follows the playhead by itself and has to keep doing so.
  // A moment given is where the playhead is going, for a hand that put it
  // there in the same act, a card clicked, before time says it, and a key
  // the clip that act chooses, so the view is that clip's already and is
  // not fitted to it once it comes.
  //
  // The middle is where the line is drawn, the start of the playhead's
  // frame, see the Playhead below. Centred on the moment itself, the line
  // stood up to a frame left of the middle and wandered as the hand moved
  // on the range picker.
  export function toPlayhead(at = time, key?: string) {
    held = !!(key ?? clip);
    viewFor = key ?? clip?.key ?? "";
    const whole = Math.max(duration, span);
    const from = Math.max(0, Math.min(onFrame(at) - span / 2, whole - span));
    load(from, from + span);
  }

  // Where the timeline sits when nobody has moved it: the clip with a little
  // room around it, or the minute around the playhead.
  // A double-click fits the clip to the view, unless it lands on a cut, in
  // which case it puts that cut back.
  //
  // It has to be decided here rather than on the cut itself. The track takes
  // the pointer on the way down so a drag keeps working when it leaves the
  // track, and while a pointer is captured every click and double-click is
  // dealt to the element holding it. A handler on the cut is never reached.
  // How far across the track the middle of the video preview lies, from
  // nought at its left edge to one at its right. A measurement read when a
  // clip is fitted, never turned into a size.
  function centreOn(): number | undefined {
    const x = centre?.();
    const box = track?.getBoundingClientRect();
    if (x === undefined || !box || box.width <= 0) return undefined;
    const at = (x - box.left) / box.width;
    return at > 0.2 && at < 0.8 ? at : undefined;
  }

  function fitView() {
    held = false;
    if (clip && clip.segments.length) {
      const a = clip.segments[0].start;
      const b = clip.segments[clip.segments.length - 1].end;
      const pad = Math.max(8, (b - a) * 0.3);
      const shown = b - a + 2 * pad;
      // The clip stands under the video preview, so the frame here lines up
      // with the window on the range picker and the crop above it. Never so
      // far over that less than half the room is left on either side.
      const at = centreOn();
      const from = at === undefined
        ? a - pad
        : Math.min(a - pad / 2, Math.max(b + pad / 2 - shown, (a + b) / 2 - at * shown));
      viewFor = clip.key;
      load(Math.max(0, from), Math.min(duration, from + shown));
      return;
    }
    const from = Math.max(0, Math.min(time - roomy * 0.25, widest - roomy));
    viewFor = "";
    load(from, Math.min(from + roomy, widest));
  }

  // Whether the playhead is on the clip for Shift and an arrow: from a frame
  // before its first piece to a frame after its last, its cuts included. A
  // clip playing on the clip crosses its cuts, and a step in a cut walks
  // the words heard there and stays on the clip.
  // The arrow keys step the playhead a frame at a time, as in every video
  // tool, unless a field or an edge of the clip has the keyboard. On a
  // clip, Shift steps by words, which is the thing the picture is showing:
  // the caption lights up the word being spoken, so this walks that light
  // one word at a time.
  //
  // Outside a clip there is no caption, so nothing on screen to step
  // through, and Shift skips SKIP seconds, transcribed or not. It walked
  // the words heard there, and stopped dead at the end of them, in the
  // middle of the video, wherever nothing had been heard yet. Issue #377.
  //
  // While the episode plays on the video, a step skips through the
  // episode the same way and stays on the video, the clip and its cuts
  // included: the play started outside the clip, so moving on is all it
  // asks for, and the clip lighting up under it was a clip nobody chose.
  // On the clip and paused, a step lands where its frame says, see
  // placeOf.
  function onKey(event: KeyboardEvent) {
    // Delete removes the caption block picked, and any other key lets the
    // pick go and does what it does, see keyOnPick.
    const pick = keyOnPick(picked, event, canRemoveCaption(event));
    if (pick.picked !== picked) picked = pick.picked;
    if (pick.remove !== null) {
      event.preventDefault();
      removeCaption(pick.remove);
      return;
    }
    if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return;
    if (event.metaKey || event.ctrlKey || event.altKey || event.defaultPrevented) return;
    if (keysElsewhere() || asleep(track)) return;
    // The edges of a clip and the window on the range picker take the
    // arrows for themselves while they hold the keyboard.
    if (document.activeElement?.getAttribute("role") === "slider") return;
    const back = event.key === "ArrowLeft";
    event.preventDefault();
    // On the video the clip is not active, so a step goes over it, cuts
    // and all, and stays on the video, paused as well as playing. Tim on
    // #938: only a clip that is active is walked by its words.
    const through = dimmed;
    // Where the key goes is lib/playhead.ts, arrowStep.
    const to = arrowStep({
      time,
      // Until the table of frames is read, a frame step stays.
      stepped: frames ? frames.beside(time, back) : time,
      back,
      shift: event.shiftKey,
      through,
      clip: wholeClip,
      lit,
      looping,
    });
    if (to === "clip") onwalkclip?.(back);
    else if (to) {
      const at = Math.max(0, Math.min(to.to, duration));
      onseek(at, through ? "video" : undefined, to.word);
      keepInSight(at, back);
    }
  }

  // Paused, with nothing under the hand, the words Shift and an arrow go to
  // from here are read ahead, the way onKey walks them. A drag gets no
  // frames ahead: where the hand goes next cannot be told. Plan row 2.269.
  // It runs on every move of the playhead while paused, a play just ended
  // too: FrameQueue.ahead drops what it was asked already, so this needs
  // no guard of its own.
  //
  // Outside a clip nothing is read ahead, and no words are handed over,
  // so the words of the place before are not read either: a hand that
  // let go of a drag waits for them, see AppFrames.ahead. A skip lands
  // SKIP seconds away, further than a stream reads on, so the frames
  // there would cost a seek each, back and on, at every move of the
  // playhead, a click too, and the decoder would be busy with them when
  // the hand goes somewhere else. Where the keys go is arrowStep's, the
  // one onKey asks, and only a step onto a word is read ahead.
  $effect(() => {
    if (playing || scrubbing || gripping || !onahead) return;
    const times: number[] = [];
    for (const back of [false, true]) {
      const to = arrowStep({ time, stepped: time, back, shift: true, through: dimmed, clip: wholeClip, lit, looping });
      if (to && to !== "clip" && to.word) times.push(Math.max(0, Math.min(to.to, duration)));
    }
    onahead(times);
  });

  // A swipe or a pinch is one line in the log, from where the view stood
  // when the fingers began to where it stood when they came to rest. The
  // rest is waited for by the log line alone: Go is told of every move as
  // it happens, see load.
  let settle = 0;
  let swipedFrom: { from: number; to: number } | null = null;

  function logOnRest(how: "swiped" | "pinched") {
    swipedFrom ??= { ...view };
    clearTimeout(settle);
    settle = afterRest(() => {
      const was = swipedFrom;
      swipedFrom = null;
      if (was) said(`clip timeline: ${how} from ${was.from.toFixed(2)}–${was.to.toFixed(2)} s to ${view.from.toFixed(2)}–${view.to.toFixed(2)} s`, { video: path });
    }, 150);
  }

  // Puts the view somewhere, kept inside the episode and between the
  // closest the timeline goes and the whole of it.
  function showing(from: number, to: number) {
    const shown = Math.min(Math.max(to - from, nearest), widest);
    const at = Math.min(Math.max(from, 0), widest - shown);
    view = { from: at, to: at + shown };
  }

  // Two fingers on the trackpad: a swipe moves along the episode, a pinch
  // zooms around the pointer. A pinch reaches a page as a wheel with the
  // control key held, which is how every trackpad says it.
  //
  // It is heard over the whole clip timeline, the playhead included, and
  // not over the track alone. A click puts the playhead under the hand,
  // and the playhead is drawn over the track rather than in it, so a swipe
  // that began there never reached the track: the view stood still, the
  // playhead stayed under the hand, and no swipe after it went anywhere
  // until the hand was moved. Tim found it.
  function wheel(event: WheelEvent) {
    if (!duration) return;
    const zooming = event.ctrlKey || event.metaKey;
    const along = event.deltaX + (event.shiftKey ? event.deltaY : 0);
    if (!zooming && Math.abs(along) < 0.5) return;
    event.preventDefault();
    held = true;
    if (playing) lookedAway = true;
    if (zooming) {
      const at = timeAt(event.clientX);
      const share = Math.min(Math.max((at - view.from) / span, 0), 1);
      // The closest the timeline goes is a wall, not a slope. The width is
      // held between the closest and the whole episode here, before the
      // edges are worked out from it, because working them out from a
      // width that is then held somewhere else leaves the width standing
      // at the wall and the edges still moving: a pinch that could go no
      // closer slid the view sideways instead of doing nothing. At the
      // wall the width does not change, so neither edge moves either.
      const shown = Math.min(Math.max(span * Math.exp(event.deltaY * 0.01), nearest), widest);
      showing(at - share * shown, at + (1 - share) * shown);
    } else {
      const shift = (along / Math.max(width, 1)) * span;
      showing(view.from + shift, view.to + shift);
    }
    tell(view.from, view.to);
    logOnRest(zooming ? "pinched" : "swiped");
  }

  // The edges of the clip as the view last saw them, so it can tell the
  // edge that moved. Not state: the view reads them and nothing else.
  let edgesSeen = { key: "", a: 0, b: 0 };
  // The edges the frame was last drawn at, the same for the slide.
  let edgesDrawn = { key: "", a: 0, b: 0, on: false };
  // Whether the frame of a clip on its way is sliding to edges it was
  // just told, until the slide ends. Only then, so a view moved or a
  // page turned moves the frame with the waveform under it.
  let gliding = $state(false);
  let frameEl = $state<HTMLDivElement>();
  // Whether the frame slides to the edges it is told, decided before it
  // is drawn at them, so it wears .gliding as its edges change. Decided
  // after, a style read anywhere in the app between the two drew the
  // frame there at once, and it jumped instead. A clip written the moment
  // after it was on its way slides too: on a quick machine its sentences
  // and its pieces can come in the state that writes it. A new clip's
  // frame is drawn where it is at once: a slide that ended unseen, with
  // motion reduced or the frame never moved, left gliding on, and the
  // next clip's frame slid in from the last one's.
  $effect.pre(() => {
    if (waiting || !clip || !clip.segments.length) return;
    const a = Math.max(0, clip.segments[0].start);
    const b = Math.min(duration, clip.segments[clip.segments.length - 1].end);
    const seen = edgesDrawn;
    edgesDrawn = { key: clip.key, a, b, on: arriving };
    if (seen.key !== clip.key) gliding = false;
    else if ((arriving || seen.on) && (a !== seen.a || b !== seen.b)) gliding = true;
  });
  // A slide that never started ends here: with motion reduced, or edges
  // that moved by less than a pixel, no transition runs and none ends, and
  // the frame would slide under the hand later. Asked once the frame has
  // its new edges, which is when a transition starts.
  $effect(() => {
    if (gliding && frameEl && !frameEl.getAnimations().length) gliding = false;
  });
  // A slide ends when nothing slides any more. Edges told again while
  // they slid cancel the slide there and start one to the new edges, and
  // that cancel took the slide off and put the frame there at once.
  function slid() {
    if (!frameEl?.getAnimations().length) gliding = false;
  }

  // A new clip gets a new view, fitted, and that is the only time the clip
  // timeline zooms by itself. After that only the hand zooms it. An edge
  // moved past the side of the view, by a drag or an undo, scrolls the view
  // so the edge stands a tenth in, at the zoom it has, the way an editor's
  // timeline scrolls with a trim. The view zoomed out to the whole clip
  // instead, and a clip dragged long stood at a zoom where its caption
  // blocks were too narrow to be drawn, and they all went, Tim's report of
  // 10 November: "When I want to zoom, I will zoom." With no clip the view
  // follows the playhead, so there is always a timeline saying where you
  // are in the episode. A view moved by hand is left alone until the clip
  // changes or the playhead leaves it.
  $effect(() => {
    if (waiting) return;
    if (clip && clip.segments.length) {
      // Inside the episode, the way the view is, or a clip that reached
      // past either end was never inside the view and was read again and
      // again, without end.
      const a = Math.max(0, clip.segments[0].start);
      const b = Math.min(duration, clip.segments[clip.segments.length - 1].end);
      const seen = untrack(() => edgesSeen);
      const same = seen.key === clip.key;
      edgesSeen = { key: clip.key, a, b };
      if (viewFor !== clip.key) {
        fitView();
        return;
      }
      if (!same) return;
      // A clip on its way is fitted once, where the Go side guesses it
      // lies, and its edges then slide to where they belong as they are
      // known, at the zoom it has, see .gliding. Fitted again as it came,
      // the view zoomed twice, issue #1088. A view the hand moved or a
      // playhead in its hand meanwhile stays where it is.
      if (arriving && (held || scrubbing)) return;
      const { from: lo, to: hi } = untrack(() => view);
      const shown = hi - lo;
      // Only the edge that moved, so a clip longer than the view is not
      // chased from one end to the other.
      let from: number;
      if (a !== seen.a && a < lo) from = a - shown * 0.1;
      else if (b !== seen.b && b > hi) from = b + shown * 0.1 - shown;
      else return;
      // At the end of the episode the view ends on its end, exactly.
      const whole = Math.max(duration, shown);
      const at = Math.max(0, Math.min(from, whole - shown));
      load(at, at === whole - shown ? whole : at + shown);
      return;
    }
    // A view moved by hand stays where it was put, wherever the playhead
    // goes. The crosshair, a double-click or another clip lets go of it.
    if (held) return;
    // While it plays, the page turn below keeps the playhead in sight, and
    // nothing else moves the view. This one got there first, at a tenth from
    // the edge, and put the playhead a quarter in rather than a twentieth.
    if (playing && loaded && viewFor === "") return;
    const shown = view.to - view.from;
    const middle = time > view.from + shown * 0.15 && time < view.from + shown * 0.85;
    const from = Math.max(0, Math.min(time - roomy * 0.25, widest - roomy));
    // Nothing to do while the playhead is well inside the window, and
    // nothing to do when the window it wants is the one already loaded.
    if (loaded && viewFor === "" && (middle || Math.abs(from - view.from) < 0.5)) return;
    // A view that is already about the playhead just moves along with it.
    // Only a view that is about something else, or none at all, is laid
    // out afresh.
    if (loaded && viewFor === "") {
      bring(time);
      return;
    }
    fitView();
  });

  // While it plays, the view keeps the playhead in sight, the way an
  // editor's timeline does by default, Premiere's and Resolve's alike: when
  // the playhead reaches the last twentieth of the view, the view turns a
  // page and the playhead stands a twentieth in, the same distance from the
  // other side, so nearly the whole view is still ahead of it. A quarter in
  // was tried first and left too little to look ahead to. It turns rather
  // than slides, so the waveform holds still to be read between turns. A
  // view moved by hand, or one about the clip, is left where it was put
  // only while nothing plays: a playhead nobody can see is worse than a
  // view that moved, and after a turn the view is held, the way a move by
  // hand holds it, until the crosshair or the clip takes it back.
  //
  // Once the hand takes hold of an edge, a cut or a caption during a play,
  // that play turns no page, even after it lets go: only the person's own
  // actions move the view while they work on the clip. A page turned under
  // a dragged edge moved the edge by almost a whole view, found by Tim. A
  // new play turns pages again.
  //
  // A swipe or a pinch during a play that leaves the playhead out of the
  // view leaves the view where the hand put it. The play turns pages again
  // once its playhead is in the view, clear of its last twentieth: when it
  // walks into a view swiped ahead of it, after the crosshair, or in a new
  // play. A swipe was turned straight back to the playhead, Tim's report
  // of 17 November: "if I scroll somewhere else, I should not be pulled
  // back to the playhead position."
  const PAGE_EDGE = 0.05;
  $effect(() => {
    if (!playing) {
      lookedAway = false;
      return;
    }
    // The hand holds the playhead inside the view, see scrubHere.
    if (!loaded || workedOn || scrubbing) return;
    const t = time;
    const shown = view.to - view.from;
    const inSight = t >= view.from && t < view.to - shown * PAGE_EDGE;
    if (inSight) lookedAway = false;
    if (inSight || lookedAway) return;
    untrack(() => turnPage(t, false));
  });

  // Turns the page so the playhead at t stands a twentieth in from the
  // side it came from, on to the right, back to the left, and holds the
  // view there the way a page turned by a play does.
  function turnPage(t: number, back: boolean) {
    held = !!clip;
    viewFor = clip?.key ?? "";
    const shown = view.to - view.from;
    const whole = Math.max(duration, shown);
    const from = Math.max(0, Math.min(t - shown * (back ? 1 - PAGE_EDGE : PAGE_EDGE), whole - shown));
    if (Math.abs(from - view.from) < 0.001) return;
    load(from, from + shown);
  }

  // The keys keep the playhead in sight the same way: a step that lands in
  // the last twentieth of the view the way it goes, or anywhere out of the
  // view, turns the page. Shift and an arrow skipping 5 s outside a clip,
  // or walking the words past the clip's edge, left the view behind, where
  // a play turned it. Tim saw it on #677.
  function keepInSight(t: number, back: boolean) {
    if (!loaded) return;
    const shown = view.to - view.from;
    const ahead = back ? t >= view.from + shown * PAGE_EDGE : t < view.to - shown * PAGE_EDGE;
    if (ahead && t >= view.from && t <= view.to) return;
    turnPage(t, back);
  }

  // The waveform, drawn the way an editor draws one: one column of the
  // screen per column of the picture, each a whole pixel wide and a whole
  // pixel tall. Zoomed out a column is the loudest reading that falls in
  // it. Zoomed in past the measurement the outline runs between the
  // readings instead, or the track steps in blocks eight pixels wide.
  //
  // It used to draw one bar per reading, wherever that reading landed,
  // which at most zooms is a bar a fraction of a pixel wide at a fractional
  // position. A bar like that is spread across two pixels at part strength,
  // and how much of it falls in which pixel changes with every step of the
  // zoom, so the whole waveform brightened and dimmed as it was zoomed.
  // Zoomed out it was worse: several readings landed in one pixel and were
  // drawn over each other, so some pixels took two part-strength bars and
  // came out brighter than their neighbours. Nothing here is ever drawn
  // between two pixels, so there is nothing left to shimmer.
  $effect(() => {
    void loudness;
    void width;
    void view;
    // Drawn again as the track comes back into the page, and not drawn
    // while it is out of it, see inPage.
    if (!canvas || !width || !inPage || !canvas.isConnected) return;
    const ratio = window.devicePixelRatio || 1;
    const w = Math.max(1, Math.round(width * ratio));
    const h = Math.max(1, Math.round(canvas.clientHeight * ratio));
    // Told its size only when that changed. Telling a canvas its size
    // throws its pixels away and makes it new, a picture as wide as the
    // clip timeline at twice the pixels, and that happened on every step
    // of a swipe. Plan row 2.242.
    if (canvas.width !== w) canvas.width = w;
    if (canvas.height !== h) canvas.height = h;
    const ctx = canvas.getContext("2d")!;
    ctx.clearRect(0, 0, w, h);
    ctx.fillStyle = getComputedStyle(canvas).getPropertyValue("--wave").trim();

    // The level to draw in each column, in decibels, see columnLevels.
    // Nothing at all where no reading falls, so a column past what is
    // measured stays empty rather than reading as silence.
    const loudest = columnLevels(loudness, view.from, view.to, w);

    const pad = Math.round(2 * ratio);
    const room = Math.max(1, h - 2 * pad);
    for (let x = 0; x < w; x++) {
      if (loudest[x] === -Infinity) continue;
      const level = Math.max(0, Math.min(1, (loudest[x] + 60) / 60));
      const tall = Math.max(1, Math.round(level * room));
      ctx.fillRect(x, Math.round((h - tall) / 2), 1, tall);
    }
  });

  onMount(() => {
    // A workspace put away for later is taken out of the page, see
    // App.svelte, and its track then measures nothing. It keeps the width
    // it had, and what it drew, until it is back. Going out of the page
    // and coming back each change its size, so the observer hears both.
    const observer = new ResizeObserver(() => {
      inPage = track.isConnected && track.clientWidth > 0;
      if (inPage) width = track.clientWidth;
    });
    observer.observe(track);
    // Not the listener Svelte would attach: a wheel we act on is ours, and
    // a passive one cannot say so.
    over.addEventListener("wheel", wheel, { passive: false });
    window.addEventListener("keydown", onKey);
    window.addEventListener("pointerdown", unpick, true);
    return () => {
      observer.disconnect();
      over.removeEventListener("wheel", wheel);
      window.removeEventListener("keydown", onKey);
      window.removeEventListener("pointerdown", unpick, true);
      clearTimeout(settle);
    };
  });

  // The captions along the foot of the track. A caption appears when its
  // first word is said and goes when the next appears, or a moment after
  // its last word when a pause follows, and where that is a little off
  // from what is heard, either edge is dragged. The two sides of the line
  // between two captions are two edges: the left side is where the one
  // before goes, the right side where the one after appears. An edge moves
  // its own caption: dragged in it leaves a gap, dragged out it stops at
  // the caption beside it, except that a start in running speech may go
  // back into the last word of the caption before, see startFloor in
  // engine/edit.go. An edge only sets when its caption shows: dragged in
  // over a word it leaves the word out, and dragged back out shows it
  // again. A word removed in the caption box stays removed.
  //
  // Where the edge lands and which words it crosses is the engine's to
  // say, see ShapeCaptionTime in engine/episode.go, the same way a gesture
  // on the clip is, see shape above: the timeline asks while the hand
  // moves, one question at a time and always about where the hand is now,
  // and draws the captions it answers with, and the video preview shows
  // them. Letting go saves the same edge, so what is drawn is what is
  // saved. The interface kept a copy of the rule, and the two drifted
  // apart: a word the start of the clip cuts into went from the drag and
  // came back when it was let go.
  let capDraft = $state<CaptionDraft | null>(null);
  let capMoving = $state(false);
  let capSaving = $state(false);
  let capShaped = $state<CaptionCue[] | null>(null);
  // The captions a draft was made against. The draft is let go of when
  // they come back changed, so the block never jumps back to where it was
  // while the saved captions are on their way.
  let capHeld: CaptionCue[] | undefined;
  // landed hears where the engine puts the playhead for the dragged edge,
  // on the episode's clock, which only the engine knows.
  let capNext: {
    word: number;
    edge: "start" | "end";
    at: number;
    toWords: boolean;
    landed?: (at: number) => void;
  } | null = null;
  let capAsking = false;
  let capFor = 0;

  function askCaption(
    word: number,
    edge: "start" | "end",
    at: number,
    toWords: boolean,
    landed?: (at: number) => void,
  ) {
    capNext = { word, edge, at, toWords, landed };
    void capAsk();
  }

  async function capAsk() {
    if (capAsking || !capNext || !clip) return;
    const q = capNext;
    const asked = clip;
    const mine = capFor;
    capNext = null;
    capAsking = true;
    try {
      const answer = await api.shapeCaptionTime(path, asked.plan, asked.id, q.word, q.edge, q.at, q.toWords);
      if (mine === capFor && clip?.key === asked.key && capDraft && answer) {
        capShaped = answer.captions ?? [];
        oncaptionshape?.({ cues: capShaped, track: answer.track });
        const c = capShaped[capDraft.index];
        if (q.landed && c) q.landed(c.up[q.edge === "start" ? 0 : 1]);
      }
    } catch {
      // An edge the engine says no to shows the last answer it gave.
      // Letting go says what is wrong.
    } finally {
      capAsking = false;
      void capAsk();
    }
  }

  // Letting go of the draft, and of any answer still on its way.
  function dropCaption() {
    capFor++;
    capNext = null;
    capDraft = null;
    capShaped = null;
    oncaptionshape?.(null);
  }

  // The clip as a gesture shapes it goes to the video preview too, so it
  // shows the same clip as the timeline while the hand moves.
  $effect(() => {
    onshape?.(
      shapedShown && shaped
        ? {
            cues: shaped.cues,
            pieces: shaped.pieces,
            track: shaped.track,
            playhead: shaped.playhead,
            framing: shaped.framing,
          }
        : null,
    );
  });
  const shownCues = $derived(shapedShown && shaped ? shaped.cues : captions);
  // The captions are put in the episode by the pieces they were made for.
  // An undo, a cut made or put back with a double-click, hands over the
  // clip's new pieces a moment before its new captions, and the old
  // captions read by the new pieces were drawn somewhere else for that
  // moment and back, and the block under the playhead popped.
  const cuePieces = $derived(
    shapedShown && shaped ? shaped.pieces : captionPieces?.length ? captionPieces : segments,
  );


  const captionBlocks = $derived.by(() => {
    if (!clip || !shownCues?.length || !cuePieces.length) return [];
    const list = shapedShown ? shownCues : capDraft && capShaped?.length === shownCues.length ? capShaped : shownCues;
    return list.map((c, i) => {
      const { from, to } = c;
      // A caption on screen on both sides of a cut is drawn on both sides
      // and never over the cut, where nothing of the clip is shown. One
      // block across it read as the caption filling the part the cut took.
      const parts = cuePieces
        .map((p) => ({ from: Math.max(from, p.start), to: Math.min(to, p.end) }))
        .filter((part) => part.to > part.from);
      // Where the caption is as saved, which is what lights it and pops it
      // while one of its edges is dragged, see wordHere.
      const saved = shownCues[i];
      const rest = { from: saved.from, to: saved.to };
      return { i, c: saved, from, to, rest, parts: parts.length ? parts : [{ from, to }] };
    });
  });

  // Which word of a block the frame on screen lights, by when it starts in
  // the episode, or -2 when the playhead is not on the block. The block is
  // lit while it is on a word and pops when the word changes, with the
  // pill in the video preview, from the same frame, so it pops as the
  // playhead moves and never because an edge is dragged: while one is,
  // the frame is drawn with the captions in the hand, which light no word
  // of the block. A word is known by when it starts rather than by
  // where it is in the caption, so taking out a word before it is no new
  // word. The block popped each time a dragged left edge passed the
  // playhead, which a click on the block puts at its first word, and a
  // dragged right edge never came near it, so the two edges looked
  // different, found by Tim. It starts in the episode, not on the clip's
  // clock, which a cut before it moves, see Word.at.
  // A frame dressed with other captions, those before a change while the
  // layer of the new ones is on its way, lights what it lit before, so the
  // block does not go dark and pop again for the same word.
  let litAt = $state(-1);
  $effect(() => {
    if (!lighting || lighting.track !== captionTrack) return;
    const c = captions?.[lighting.caption];
    const word = c ? (c.lines ?? []).flatMap((l) => l.words)[lighting.word] : undefined;
    litAt = word ? (word.at ?? 0) : -1;
  });
  function wordHere(b: { c: CaptionCue; rest: { from: number; to: number } }): number {
    if (time < b.rest.from || time >= b.rest.to) return -2;
    return (b.c.lines ?? []).some((l) => l.words.some((w) => (w.at ?? 0) === litAt)) ? litAt : -1;
  }

  // A caption block clicked is picked, and delete removes it, see
  // keyOnPick. Its words leave the captions as a removed word does, and
  // the clip keeps its time. A caption is known by the moment its first
  // word starts, which stays the same when the captions around it change.
  let picked = $state<number | null>(null);
  // Removed blocks leave at once, and the engine's answer, the captions
  // without them, takes over when it lands.
  let goneCaps = $state<Set<number>>(new Set());
  const shownBlocks = $derived(
    captionBlocks.filter((b) => b.c.first === undefined || !goneCaps.has(b.c.first)),
  );
  $effect(() => {
    void captions;
    untrack(() => {
      if (goneCaps.size) goneCaps = new Set();
      if (picked !== null && !captions?.some((c) => c.first === picked)) picked = null;
    });
  });
  // Another clip has other captions.
  $effect(() => {
    void clip?.key;
    untrack(() => (picked = null));
  });

  // A press of the pointer anywhere but on a caption block lets the pick
  // go, the same as the word picked in the caption box, and so does any
  // key but delete, see keyOnPick.
  function unpick(event: PointerEvent) {
    if (picked === null) return;
    const on = event.target as Element | null;
    if (on?.closest?.(".caption") && track.contains(on)) return;
    picked = null;
  }

  function canRemoveCaption(event: KeyboardEvent): () => boolean {
    return () => !!onremovecaption && !locked && !event.defaultPrevented && !keysElsewhere() && !asleep(track);
  }

  function removeCaption(first: number) {
    if (!clip) return;
    goneCaps = new Set([...goneCaps, first]);
    onremovecaption?.(clip, first).catch(() => {
      // The workspace says what went wrong, and the block comes back.
      const back = new Set(goneCaps);
      back.delete(first);
      goneCaps = back;
    });
  }

  // The other clips in view, as marks across the middle of the track.
  // Clips may overlap, and inside the chosen clip its own captions are
  // what is worked on, so another clip's mark gives way there: drawn over
  // the captions, it hid them, and the caption the video preview shows,
  // in the accent over a mark in the accent, could not be seen at all.
  // What is left of a mark on either side still says where that clip is,
  // and the range picker shows the two lying over each other.
  const shownMarks = $derived.by(() => {
    const out: {
      id: string;
      key: string;
      at: number;
      start: number;
      end: number;
      rendered: boolean;
      arriving?: boolean;
    }[] = [];
    for (const m of marks) {
      // The chosen clip is drawn whole, so it has no mark. With none
      // chosen every clip has one: compared to no clip at all, a written
      // clip, which has no card to pick, matched, and with nothing chosen
      // the clip timeline showed no written clip, only the ones on their way.
      const chosen = !!clip && m.key === clip.key;
      if (chosen || m.end <= view.from || m.start >= view.to) continue;
      const pieces = wholeClip
        ? [
            { start: m.start, end: Math.min(m.end, wholeClip.start) },
            { start: Math.max(m.start, wholeClip.end), end: m.end },
          ]
        : [{ start: m.start, end: m.end }];
      pieces.forEach((p, i) => {
        if (p.end - p.start > 0.001) out.push({ ...m, ...p, id: `${m.key}-${i}`, at: m.start });
      });
    }
    return out;
  });

  // A caption block keeps its height and its line at every zoom, and only
  // its width follows the zoom. One narrower than it is tall, 16 pixels,
  // has no room for its line inside its padding and would vanish into the
  // waveform, so instead it joins the block nearest to it, on whichever
  // side the gap is smaller, and the two are drawn as one block. That goes
  // on until every block is wide enough or the clip's captions are one
  // block. Zoomed out, the lane shows phrases, and zoomed in, every caption
  // is a block of its own again. The lane was hidden whole while the middle
  // caption was narrower, and a clip zoomed out to stood bare, Tim's report
  // of 10 November, and he picked joined blocks from the mockups.
  const captionLeast = 16;
  type LaneBlock = {
    key: string | number;
    blocks: typeof shownBlocks;
    from: number;
    to: number;
    parts: { from: number; to: number }[];
  };
  const laneBlocks = $derived.by((): LaneBlock[] => {
    if (!shownBlocks.length || !width || !(span > 0)) return [];
    const least = (captionLeast * span) / width;
    // The caption whose edge is in the hand joins nothing, and nothing
    // joins it, so the edge being dragged stays on screen under the hand.
    const held = capDraft?.index;
    type Group = { blocks: typeof shownBlocks; from: number; to: number };
    const holds = (g: Group) => held !== undefined && g.blocks.some((b) => b.i === held);
    // One pass from left to right: a block too narrow joins the one before
    // it when that gap is the smaller, and is carried on to the next one
    // otherwise, and what it joined is looked at again.
    const groups: Group[] = [];
    const join = (g: Group, b: Group) => {
      g.blocks.push(...b.blocks);
      g.from = Math.min(g.from, b.from);
      g.to = Math.max(g.to, b.to);
      return g;
    };
    let carried: Group | null = null;
    shownBlocks.forEach((block, k) => {
      const own: Group = { blocks: [block], from: block.from, to: block.to };
      let g: Group | null = carried ? join(carried, own) : own;
      carried = null;
      const next = shownBlocks[k + 1];
      while (g.to - g.from < least && !holds(g)) {
        const before = groups.at(-1);
        const left = before && !holds(before) ? g.from - before.to : Infinity;
        const right = next && next.i !== held ? next.from - g.to : Infinity;
        if (left === Infinity && right === Infinity) break;
        if (left <= right) {
          g = join(groups.pop()!, g);
          continue;
        }
        carried = g;
        g = null;
        break;
      }
      if (g) groups.push(g);
    });
    return groups.map((g) => {
      if (g.blocks.length === 1) {
        const b = g.blocks[0];
        return { key: b.c.first ?? `at ${b.i}`, blocks: g.blocks, from: b.from, to: b.to, parts: b.parts };
      }
      // Joined across a cut, the block is drawn on both sides of it and
      // never over it, the way a single caption is.
      const parts = cuePieces
        .map((p) => ({ from: Math.max(g.from, p.start), to: Math.min(g.to, p.end) }))
        .filter((part) => part.to > part.from);
      const first = g.blocks[0];
      return {
        key: `${first.c.first ?? `at ${first.i}`} joined`,
        blocks: g.blocks,
        from: g.from,
        to: g.to,
        parts: parts.length ? parts : [{ from: g.from, to: g.to }],
      };
    });
  });

  // The word of a lane block the playhead is on, see wordHere, from
  // whichever of its captions it is on.
  function laneWordHere(g: LaneBlock): number {
    for (const b of g.blocks) {
      const w = wordHere(b);
      if (w !== -2) return w;
    }
    return -2;
  }

  // Where a click on a caption puts the playhead: into its first word, the
  // same step the arrow keys take into a word. That is the first word the
  // picture lights, on the frames it lights it on, see lit. Read from the
  // word's own time instead, a first word lit for a single frame was
  // landed beside that frame, where the caption was not up yet, and the
  // click showed no caption and the block did not pop. Tim found it, and
  // shift and an arrow, which walk the lit words, went where the click
  // should have. While the captions are being reshaped by the hand, the
  // lit words are the old captions', and the word's own time is read.
  function firstWordOf(i: number, c: CaptionCue): number | null {
    const shown = shownCues === captions ? lit.find((w) => w.cue === i && w.land >= 0) : undefined;
    if (shown) return shown.land;
    return c.lines?.[0]?.words?.[0] ? c.up[0] : null;
  }

  $effect(() => {
    if (capDraft && !capMoving && !capSaving && captions !== capHeld) dropCaption();
  });

  // An edge of a caption is dragged where the hand has it, and the engine
  // puts it on a whole frame of the clip, and with shift on words, the way
  // an edge of the clip is, asked on every move. How far it may go, and
  // which word it lands on, is the engine's to say. The playhead goes with
  // it the way it goes with every edge, onto the frame the engine says the
  // caption appears on or the last it is up on, see CaptionCue.up, and a
  // double-click puts a moved edge back.
  function captionEdgeGrip(i: number, edge: "start" | "end"): Grip | null {
    if (!clip || locked || capSaving || !oncaptiontime || !captions?.length) return null;
    const on = clip;
    const c = captions[i];
    if (!c) return null;
    const word = edge === "start" ? c.first : c.last;
    const from = edge === "start" ? c.from : c.to;
    capHeld = captions;
    capFor++;
    return {
      at: playing ? null : c.up[edge === "start" ? 0 : 1],
      about: "clip",
      twice: () => resetCaption(i, edge),
      drag(delta, shift) {
        capMoving = true;
        if (word === undefined) return;
        const at = from + delta;
        capDraft = { index: i, edge, at, toWords: shift };
        askCaption(word, edge, at, shift, playing ? undefined : (to: number) => seekSoon(to, "clip"));
      },
      async release(moved) {
        capMoving = false;
        const d = capDraft;
        if (!moved || !d || word === undefined) {
          dropCaption();
          return;
        }
        capSaving = true;
        const ok = await oncaptiontime(on, word, edge, d.at, d.toWords);
        capSaving = false;
        if (!ok) dropCaption();
      },
    };
  }

  // A caption block puts the playhead on its first word and picks it, so
  // delete removes it.
  // A joined block puts it on the first word of its first caption and
  // picks nothing, since delete would take several captions the lane does
  // not show apart. Zoomed in, each is a block to pick again.
  function captionGrip(i: number): Grip | null {
    const b = shownBlocks.find((x) => x.i === i);
    if (!b) return null;
    const joined = (laneBlocks.find((g) => g.blocks[0].i === i)?.blocks.length ?? 1) > 1;
    if (onremovecaption && !locked && b.c.first !== undefined && !joined) picked = b.c.first;
    return { at: firstWordOf(b.i, b.c) ?? b.from, about: "clip" };
  }

  // A double-click on an edge moved by hand puts it back where all its
  // words put it, which shows the words it hid again, see SetCaptionTime.
  function resetCaption(i: number, edge: "start" | "end") {
    const c = captions?.[i];
    if (!c || !clip || !oncaptiontime || locked) return;
    const word = edge === "start" ? c.first : c.last;
    const moved = edge === "start" ? c.startMoved : c.endMoved;
    if (word === undefined || !moved) return;
    oncaptiontime(clip, word, edge, -1, false);
  }

  // Where in the episode this is. Without them a swipe leaves you nowhere,
  // and the step is round and wide enough that the labels never crowd.
  // A thumbnail or a keyframe being dragged. It is drawn where the hand
  // is, the playhead goes with it so the video preview shows the frame
  // under the hand, and it stays where it was let go until the clip comes
  // back with it saved. The two are one kind of mark, taken hold of,
  // dragged and removed the same way.
  type MarkKind = "thumbnail" | "crop";
  let markDrag = $state<null | { kind: MarkKind; from: number; to: number }>(null);
  const shownAt = (kind: MarkKind, at: number) =>
    markDrag && markDrag.kind === kind && markDrag.from === at ? markDrag.to : at;
  const thumbMarks = $derived(
    thumbnails
      .map((at) => ({ at, shown: shownAt("thumbnail", at) }))
      .filter((m) => m.shown >= view.from && m.shown <= view.to),
  );
  // While an edge or a cut is dragged, the keyframes are the ones the
  // engine answers the hand with, an edge carrying those it reaches, so
  // they move with it and not only once it is let go, Tim on #778.
  const cropDots = $derived(
    (shapedShown && shaped?.framing ? shaped.framing.cropMarks : cropMarks)
      .map((m) => ({ at: m.at, shown: shownAt("crop", m.at), glide: !!m.glide, opens: !!m.opens, alone: !!m.alone }))
      .filter((m) => m.shown >= view.from && m.shown <= view.to),
  );
  // The stretches the crop glides over, each from a circle into the next,
  // as the engine works them out, see engine.Glides, as shares of the
  // track. Each is drawn along the top rule, from dark to light, so the
  // two circles read as joined, Tim's ask on #750, in the look he picked
  // from a sheet, number 4. A keyframe being dragged takes the ends on it
  // along, and an edge or a cut being dragged takes the line with it, as
  // the engine answers the hand, see drawnPieces.
  const glideLines = $derived(
    ((shapedShown && shaped?.framing ? shaped.framing.glides : clip?.glides) ?? []).flatMap((g) => {
      const left = Math.max(0, x(onFrame(shownAt("crop", g.from))));
      const right = Math.min(100, x(onFrame(shownAt("crop", g.to))));
      return right > left ? [{ key: `${g.from}-${g.to}`, left, width: right - left }] : [];
    }),
  );
  const markChange = (kind: MarkKind) => (kind === "thumbnail" ? onthumbnail : oncropmark);

  // The stretch each piece the clip draws is rotated in, for the rotate
  // icon in the middle of its wash: the pieces of one part, as the Go side
  // says each piece's part, turned alike, from the first one's start to the
  // last one's end, or null for a piece as filmed. Issue #348. How far
  // each piece is turned, the Go side says with it.
  const turnedRuns = $derived.by(() => {
    const turns = drawnPieces.map((p) => p.rotate ?? 0);
    return drawnPieces.map((p, i) => {
      if (!turns[i]) return null;
      let first = i;
      let last = i;
      const meets = (a: number, b: number) => drawnPieces[b].part === drawnPieces[a].part && turns[a] === turns[b];
      while (first > 0 && meets(first - 1, first)) first--;
      while (last + 1 < drawnPieces.length && meets(last, last + 1)) last++;
      return { from: drawnPieces[first].start, to: drawnPieces[last].end };
    });
  });

  // Where the playhead is drawn. While an edge is held it is where the
  // engine's answer to the hand puts it, the answer the edge and the
  // keyframes riding on it are drawn from, so all three move in one frame.
  // The video preview's frame comes a frame or more later, and a keyframe
  // lit by it flickered on and off at every step of a drag, Tim on #778.
  const handHead = $derived(reshaping ? shaped?.playhead : undefined);
  const head = $derived(handHead ?? time);

  // The frame on the video preview, which is how a mark knows it is the
  // one on screen. A state, never a distance. While an edge is held, the
  // frame the answer puts the playhead on, see head.
  const playFrame = $derived(frames ? frames.holding(handHead ?? (Number.isFinite(shown) ? shown : time)) : -1);

  // The frame a moment falls in, inside a piece the clip keeps: a moment
  // that was cut out is not in the short, so a mark held over a cut stays
  // on the frame of the piece nearest the hand, its first or its last, as
  // the engine puts the playhead for its edges. A mark is drawn on the
  // start of its frame, where it stays once let go, and never past the
  // clip's edge. The engine keeps it on that frame, see SetThumbnail and
  // SetCropMark.
  function markFrame(t: number): number {
    let best = t;
    let gap = Infinity;
    for (const p of segments) {
      const [least, most] = p.up ?? [p.start, p.end];
      const at = Math.min(Math.max(t, least), most);
      if (Math.abs(at - t) < gap) {
        gap = Math.abs(at - t);
        best = at;
      }
    }
    return onFrame(best);
  }

  // A thumbnail or a keyframe: the playhead goes onto it, the mark is
  // dragged to another frame with the playhead going along, and a
  // double-click removes it, the way it removes a cut.
  function markGrip(kind: MarkKind, at: number): Grip {
    // The clip the mark is on, which the change is saved on.
    const on = clip;
    return {
      at,
      twice: () => {
        if (!locked && on) void markChange(kind)?.(on, at, -1);
      },
      drag(delta) {
        if (locked || !on || !markChange(kind)) return;
        const to = markFrame(at + delta);
        markDrag = { kind, from: at, to };
        seekSoon(to);
      },
      async release(moved) {
        const d = markDrag;
        if (!moved || !d) {
          markDrag = null;
          return;
        }
        cancelAnimationFrame(queued);
        queued = 0;
        onseek(d.to);
        if (onFrame(d.to) === onFrame(d.from)) {
          markDrag = null;
          return;
        }
        try {
          if (on) await markChange(kind)?.(on, d.from, d.to);
        } finally {
          markDrag = null;
        }
      },
    };
  }

  // One press for the whole clip timeline. Every press, wherever it lands,
  // goes through here and is handled the same way: it takes the playhead,
  // puts it where the thing pressed says at once, tells a double-click by
  // the two presses, starts a drag after two pixels, measures the drag
  // from the press, and lets go. What is pressed only says where the
  // playhead goes, what a drag and a release do and what a double-click
  // does. Each used to have a handler of its own, and they drifted: one
  // moved the playhead on the press, one when the hand let go, one only
  // after the engine answered, and Tim asked why a click did something
  // different on every kind of thing.
  //
  // What a press reaches is found here, in a fixed order, the nearest of
  // a kind first: a thumbnail or a keyframe, a clip edge, a cut's edge, a
  // caption's edge, a caption, and then the playhead and the track. What
  // is drawn on top only decides what is seen. The playhead drawn over a
  // cut's edge it was dragged with took the press from the edge. A mark
  // comes first because it is small and sits on the clip's rules, often
  // on the clip's first frame, where an edge reaches over it: an edge
  // first left a keyframe there with no way to be taken hold of.
  type Grip = {
    // Where the playhead goes on the press, or null where it stays.
    at: number | null;
    about?: "clip";
    // The hand has gone delta seconds from the press, shift held or not.
    drag?: (delta: number, shift: boolean) => void;
    release?: (moved: boolean) => Promise<void> | void;
    // A double-click here. Without one it is a double-click in the clip.
    twice?: () => void;
  };
  const gripOrder = ["mark", "edge", "cut", "capedge", "caption"];

  function gripOf(el: HTMLElement): Grip | null {
    const d = el.dataset;
    switch (d.grip) {
      case "edge":
        return edgeGrip(d.edge === "end" ? "end" : "start");
      case "cut":
        return cutGrip(Number(d.index), d.side === "to" ? "to" : "from");
      case "mark":
        return markGrip(d.kind === "crop" ? "crop" : "thumbnail", Number(d.at));
      case "capedge":
        return captionEdgeGrip(Number(d.index), d.edge === "end" ? "end" : "start");
      case "caption":
        return captionGrip(Number(d.index));
    }
    return null;
  }

  function gripAt(x: number, y: number): Grip | null {
    const near = (el: HTMLElement) => {
      const b = el.getBoundingClientRect();
      return Math.abs(b.left + b.width / 2 - x);
    };
    const under = [
      ...new Set(
        document
          .elementsFromPoint(x, y)
          .map((el) => el.closest<HTMLElement>("[data-grip]"))
          .filter((el): el is HTMLElement => !!el && over.contains(el)),
      ),
    ].sort((a, b) => gripOrder.indexOf(a.dataset.grip ?? "") - gripOrder.indexOf(b.dataset.grip ?? "") || near(a) - near(b));
    for (const el of under) {
      const g = gripOf(el);
      if (g) return g;
    }
    return null;
  }

  // The playhead dragged here stops at the edges of the view, and the
  // view stays where it is under the hand. It went on into frames nobody
  // could see, issue #978. With no clip the view follows the playhead by
  // itself, so a drag holds it, the way a swipe does, and a playhead let
  // go at its edge is not chased, until a play, a key or a seek on the
  // range picker moves the view.
  function scrubHere(event: PointerEvent, tap?: () => void) {
    scrubPlayhead(
      event,
      (clientX) => Math.min(Math.max(timeAt(clientX), view.from, 0), view.to, duration),
      onseek,
      (on) => {
        scrubbing = on;
        if (on && !clip) held = true;
        onhold?.(on);
      },
      tap,
    );
  }

  function press(event: PointerEvent) {
    if (event.button !== 0) return;
    owner++;
    cancelAnimationFrame(queued);
    queued = 0;
    const grip = gripAt(event.clientX, event.clientY);
    // Another clip's mark: a press let go where it was pressed chooses the
    // clip, and a drag from it moves the playhead, the same as on the
    // range picker. A second press on it chooses it again, and cuts
    // nothing out of the clip it just chose.
    const mark = (event.target as Element | null)?.closest?.<HTMLElement>(".clipmark")?.dataset.key;
    if (mark !== undefined && !grip) {
      scrubHere(event, () => onmark?.(mark));
      return;
    }
    if (twice(event)) {
      event.preventDefault();
      if (grip?.twice) grip.twice();
      else doubled(event.clientX);
      return;
    }
    // The track and the playhead: the playhead goes under the hand.
    if (!grip) {
      scrubHere(event);
      return;
    }
    event.preventDefault();
    pressedFrom = time;
    pressedTo = grip.at ?? time;
    if (grip.at !== null) onseek(grip.at, grip.about);
    if (!grip.drag && !grip.release) return;
    const target = event.currentTarget as HTMLElement;
    target.setPointerCapture(event.pointerId);
    gripping = true;
    // A paused video preview is held under the hand while an edge, a cut
    // or a caption is dragged, the way it is while the playhead is: each
    // place shows its frame alone, and the play is cued where the hand
    // lets go. Cued at every place, it opened and decoded the sound there
    // for every move of the drag, a third of what a drag cost, and nobody
    // heard it. A play goes on under the hand as it did.
    const holds = !playing;
    if (holds) onhold?.(true);
    const startX = event.clientX;
    const pressed = timeAt(startX);
    let moved = false;
    const move = (e: PointerEvent) => {
      if (!moved && Math.abs(e.clientX - startX) > 2) moved = true;
      if (moved) grip.drag?.(timeAt(e.clientX) - pressed, e.shiftKey);
    };
    const up = () => {
      target.removeEventListener("pointermove", move);
      target.removeEventListener("pointerup", up);
      target.removeEventListener("pointercancel", up);
      gripping = false;
      if (holds) onhold?.(false);
      void grip.release?.(moved);
    };
    target.addEventListener("pointermove", move);
    target.addEventListener("pointerup", up);
    target.addEventListener("pointercancel", up);
  }

  const ticks = $derived.by(() => {
    if (!width || span <= 0) return [];
    const steps = [1, 2, 5, 10, 15, 30, 60, 120, 300, 600, 900, 1800, 3600];
    const room = Math.max(1, Math.floor(width / 96));
    const step = steps.find((s) => span / s <= room) ?? 3600;
    const out: number[] = [];
    for (let t = Math.ceil(view.from / step) * step; t <= view.to; t += step) {
      out.push(Math.round(t));
    }
    return out;
  });

</script>

<div class="clip-timeline" data-shaping={shaping || undefined}>
  <!-- Nothing above the waveform: the range picker sits right over it, and
       what the clip is and what to do with it are in the row below. The
       playhead is drawn over the track rather than in it: the track clips
       what is inside it, which is what keeps the waveform inside its
       rounded corners, and the playhead is the one thing that has to reach
       past them. -->
  <!-- One press for all of it, the track and what is drawn over it, the
       marks and the playhead, see press. -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class={["over", { scrubbing }]} bind:this={over} onpointerdown={press}>
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    class={["track asks", { scrubbing }]}
    bind:this={track}
    aria-label="The clip timeline"
  >
    <canvas bind:this={canvas}></canvas>
    {#if soundless}
      <span class="nosound">No sound</span>
    {/if}
    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <span
      class="ask corner"
      onpointerdown={(e) => e.stopPropagation()}
      ondblclick={(e) => e.stopPropagation()}
    >
      <Info label="What the clip timeline is" side="right">
        The video up close. Click or drag to move the playhead, swipe with two fingers to travel
        and pinch to zoom. The arrow keys step a frame, with shift a word, and shift with up or
        down goes to the next clip. Each number key puts the playhead that many tenths into the clip,
        5 half way and 0 at its start.<br /><br />
        Drag a clip edge to trim it and double-click it to put it back where the clip was found.
        Double-click in the clip to cut a part out, drag its edges to
        size it and double-click it to remove it. Shift puts the edges of a clip or a cut on whole
        words. Across the middle are the captions: drag an edge to retime one and double-click a moved
        edge to reset it. The diamonds along the top are keyframes and the cameras along the foot
        thumbnails: click one to go to it, drag it to another frame and double-click it to remove it.
      </Info>
    </span>
    <!-- The ruler in two layers, the same as on the range picker: the line
         under what is drawn on the track, the time over it. A time written
         inside its own line is held at the line's level, because an element
         with a z-index makes a stacking context, and then anything laid
         over the track swallows it. -->
    {#each ticks as t (t)}
      <div class="tick" style="left: {x(t)}%"></div>
    {/each}
    {#each ticks as t (t)}
      <span class="num time" style="left: {x(t)}%">{clock(t)}</span>
    {/each}
    <!-- The other clips, the same marks the range picker draws, so the
         timeline zoomed out shows where they all are. A click chooses one,
         and a drag from one moves the playhead. -->
    {#each shownMarks as m (m.id)}
      <button
        class={[
          "clipmark",
          {
            rendered: m.rendered,
            lit: m.key === hovered,
            waiting: m.arriving,
          },
        ]}
        style="left: {x(m.start)}%; width: {x(m.end) - x(m.start)}%"
        aria-label="Clip at {clock(m.at)}"
        title="Choose the clip at {clock(m.at)}"
        data-key={m.key}
        {@attach hoverClip(m.key, onhover)}
        onclick={(e) => {
          // A pointer's press is the track's, see press. A key's is the
          // button's, and so is a click sent by a program.
          if (e.detail === 0) onmark?.(m.key);
        }}
      ></button>
    {/each}
    <!-- Everything drawn for the chosen clip, its frame, its pieces, its
         cuts and their edges, its trim edges, its captions and their edges
         and its thumbnails, in one place, so it is dimmed as one thing
         while the playhead is on the video, see .chosen.dim in app.css.
         It lays nothing out: each part is still placed on the track. -->
    <div class={["chosen", { dim: dimmed, lit: !!clip && clip.key === hovered }]}>
      {#each guessed ? [] : drawnPieces as p, i (i)}
        <div
          class={[
            "piece",
            {
              coming: arriving,
              first: i === 0,
              last: i === drawnPieces.length - 1,
              turned: !!turnedRuns[i],
            },
          ]}
          style="left: {x(p.start)}%; width: {x(p.end) - x(p.start)}%{turnedRuns[i]
            ? `; --left: ${x(p.start)}; --run-left: ${x(turnedRuns[i].from)}; --run-w: ${x(turnedRuns[i].to) - x(turnedRuns[i].from)}`
            : ''}"
        ></div>
      {/each}
      <!-- A cut is drawn over the pieces rather than between them, so a cut
           being dragged wider is seen taking the piece rather than waiting
           for the piece to give way. -->
      {#each cuts as c (c.index)}
        <div
          class={[
            "cut",
            {
              editable,
              drawing: drawing(c),
            },
          ]}
          style="left: {x(c.from)}%; width: {x(c.to) - x(c.from)}%"
          title={editable
            ? "A part the clip leaves out. Drag an edge to change it, double-click to remove it."
            : "A part the clip leaves out."}
        ></div>
      {/each}
      {#if clip && !locked && onreshape}
        <!-- The handles come after every cut, so a handle is never drawn
             under the next cut's block. -->
        {#each cuts as c (c.index)}
          <div
            class={["cutedge", { active: hand?.kind === "move" && hand.index === c.index }]}
            style="left: {x(c.from)}%"
            role="slider"
            tabindex="-1"
            aria-label="Where cut {c.index + 1} starts"
            aria-valuenow={c.from}
            data-grip="cut"
            data-index={c.index}
            data-side="from"
          ></div>
          <div
            class={["cutedge", { active: hand?.kind === "move" && hand.index === c.index }]}
            style="left: {x(c.to)}%"
            role="slider"
            tabindex="-1"
            aria-label="Where cut {c.index + 1} ends"
            aria-valuenow={c.to}
            data-grip="cut"
            data-index={c.index}
            data-side="to"
          ></div>
        {/each}
      {/if}
      {#if clip && !locked}
        <div
          class={["edge", { active: hand?.kind === "trim" && hand.edge === "start" }]}
          style="left: {x(start)}%"
          role="slider"
          tabindex="-1"
          aria-label="Clip start"
          aria-valuenow={start}
          title={!oneFrame(clip.found[0], first)
            ? "Where the clip starts, moved by hand. Drag to trim it, double-click to put it back where the clip was found."
            : "Where the clip starts. Drag to trim it."}
          data-grip="edge"
          data-edge="start"
        ></div>
        <div
          class={["edge", { active: hand?.kind === "trim" && hand.edge === "end" }]}
          style="left: {x(end)}%"
          role="slider"
          tabindex="-1"
          aria-label="Clip end"
          aria-valuenow={end}
          title={!oneFrame(clip.found[1], last)
            ? "Where the clip ends, moved by hand. Drag to trim it, double-click to put it back where the clip was found."
            : "Where the clip ends. Drag to trim it."}
          data-grip="edge"
          data-edge="end"
        ></div>
      {/if}
      {#if laneBlocks.length}
        <!-- The captions across the middle of the track, each a block from
             where it appears to where it goes, and captions too narrow to
             be seen joined into one block, see laneBlocks. -->
        <div
          class={["captions", { arriving }]}
          style="--cap-text: {captionLook?.text ?? 'var(--text)'}; --cap-box: {captionLook?.box ??
            'transparent'}; --cap-pill: {captionLook?.highlight ?? 'var(--accent)'}"
        >
          <!-- A block is known by when its first word starts in the episode,
               which no cut moves, and not by its place in the list: a cut
               that takes a caption out before it gives it another place, and
               the block under the playhead was drawn afresh and popped. -->
          {#each laneBlocks as g (g.key)}
            <!-- A press puts the playhead on the caption's first word, where
                 the video preview shows it spoken. That is where it appears,
                 except for the first caption of a clip, which is on screen
                 from the clip's first frame, before its first word. A joined
                 block puts it on its first caption's. -->
            <!-- A block takes no focus. The keys walk the words wherever the
                 focus is, and a block that kept it from a click wore the
                 focus ring the moment a key was pressed, round a caption the
                 video preview had long left. -->
            <!-- Drawn afresh on every word of the caption shown, which is what
                 starts its pop again. A key on the list would not do it: the
                 list is only looked at again when the captions change. -->
            {#key laneWordHere(g)}
              {#each g.parts as part, k (k)}
                <!-- svelte-ignore a11y_click_events_have_key_events, a11y_interactive_supports_focus -->
                <div
                  class={[
                    "caption",
                    {
                      showing: laneWordHere(g) !== -2,
                      "from-start": Math.abs(part.from - start) < 1e-6,
                      "to-end": Math.abs(part.to - end) < 1e-6,
                      picked: g.blocks.length === 1 && g.blocks[0].c.first !== undefined && picked === g.blocks[0].c.first,
                    },
                  ]}
                  data-first={g.blocks[0].c.first}
                  data-joined={g.blocks.length > 1 ? g.blocks.length : undefined}
                  style="left: {x(part.from)}%; width: calc({Math.max(x(part.to) - x(part.from), 0)}% - 2px); --i: {g.blocks[0].i}"
                  role="button"
                  title={g.blocks.length > 1
                    ? `${g.blocks.length} captions, too close to show apart at this zoom. Put the playhead where the first appears.`
                    : onremovecaption && !locked
                      ? "Put the playhead where this caption appears. Delete then removes it."
                      : "Put the playhead where this caption appears"}
                  data-grip="caption"
                  data-index={g.blocks[0].i}
                ><i></i></div>
              {/each}
            {/key}
          {/each}
        </div>
        <!-- A joined block has the edges of its first and last caption, the
             edges inside it are in no place a hand could tell apart. -->
        {#if !locked && oncaptiontime && !shapedShown}
          {#each laneBlocks as g (g.key)}
            {const first = $derived(g.blocks[0])}
            {const last = $derived(g.blocks[g.blocks.length - 1])}
            <div
              class={["capedge start", { active: capDraft?.index === first.i && capDraft.edge === "start" }]}
              style="left: {x(first.from)}%"
              role="slider"
              tabindex="-1"
              aria-label="When caption {first.i + 1} appears"
              aria-valuenow={first.c.start}
              title={first.c.startMoved
                ? "When this caption appears, moved from where its words put it. Drag to move it, and double-click to put it back."
                : "When this caption appears. Drag to move it."}
              data-grip="capedge"
              data-index={first.i}
              data-edge="start"
            ></div>
            <div
              class={["capedge end", { active: capDraft?.index === last.i && capDraft.edge === "end" }]}
              style="left: {x(last.to)}%"
              role="slider"
              tabindex="-1"
              aria-label="When caption {last.i + 1} goes"
              aria-valuenow={last.c.end}
              title={last.c.endMoved
                ? "When this caption goes, moved from where its words put it. Drag to move it, and double-click to put it back."
                : "When this caption goes. Drag to move it."}
              data-grip="capedge"
              data-index={last.i}
              data-edge="end"
            ></div>
          {/each}
        {/if}
      {/if}
    </div>
  </div>
    {#if wholeClip}
      <!-- The clip, whole, from its first piece to its last. The rules above
           and below run the length of it whatever is cut out in between,
           because the holes are inside one clip and not between several: a
           rule that broke at every cut would read as three clips standing in
           a row. Drawn over the track rather than in it, so its rules lie on
           the track's top and bottom border, the way the window lies on the
           range picker's, where inside the track they stood just within the
           border with a grey line showing past them. See .frames. -->
      <div class="frames">
        <div class={["chosen", { dim: dimmed, lit: !!clip && clip.key === hovered }]}>
          <!-- Lit, the chosen clip, the way the hand on it lights it
               anywhere else, see .clipmark.selected in app.css. -->
          <div
            class={[
              "span frame",
              {
                lit: !!clip,
                gliding: gliding && !gripping,
              },
            ]}
            bind:this={frameEl}
            ontransitionend={slid}
            ontransitioncancel={slid}
            style="left: calc(1px + (100% - 2px) * {x(wholeClip.start) / 100}); width: calc((100% - 2px) * {(x(wholeClip.end) - x(wholeClip.start)) / 100})"
          ></div>
        </div>
      </div>
    {/if}
    {#if clip}
      <!-- The thumbnails and the keyframes, each a mark of one kind: the
           icon of its button drawn filled, with nothing behind it but its
           shape, in the app's light colour, and white while the playhead
           is on its frame, under the hand or being dragged. A keyframe is
           centred on the clip's top rule and a thumbnail on its bottom
           rule, so the two on one frame stand at either end of the
           playhead's line, which runs on past both. They are drawn over the track, like the
           playhead, because the track clips what is inside it, and on its
           inside, see .inside, so a mark stands where the waveform has its
           frame. Taken hold of, dragged and removed the same way. Plan
           rows 3.26 and 2.234. -->
      <div class="inside">
      <div class={["chosen", { dim: dimmed, lit: !!clip && clip.key === hovered }]}>
        {#each thumbMarks as m, i (m.at)}
          <div
            class={[
              "mark thumb",
              {
                here: !!frames && frames.holding(m.shown) === playFrame,
                active: markDrag?.kind === "thumbnail" && markDrag.from === m.at,
              },
            ]}
            style="left: round({x(onFrame(m.shown))}%, 1px)"
            role="slider"
            tabindex="-1"
            aria-label="Thumbnail {i + 1}"
            aria-valuenow={m.shown}
            title={locked
              ? "A thumbnail. Click to see it"
              : "A thumbnail. Click to see it, drag it to another frame, double-click to remove it"}
            data-grip="mark"
            data-kind="thumbnail"
            data-at={m.at}
          >
            {@render solid(CAMERA, 18, true)}
          </div>
        {/each}
        {#each glideLines as g (g.key)}
          <div class="glide" style="left: {g.left}%; width: {g.width}%"></div>
        {/each}
        {#each cropDots as m, i (m.at)}
          <div
            class={[
              "mark cropdot",
              {
                here: !!frames && frames.holding(m.shown) === playFrame,
                active: markDrag?.kind === "crop" && markDrag.from === m.at,
                alone: m.alone,
              },
            ]}
            style="left: round({x(onFrame(m.shown))}%, 1px)"
            role="slider"
            tabindex="-1"
            aria-label="Keyframe {i + 1}"
            aria-valuenow={m.shown}
            title={locked
              ? "A keyframe. Click to see it"
              : m.alone
                ? "Needs a second glide keyframe to glide. Click to see it, drag it to another frame, double-click to remove it"
                : m.opens
                ? "A glide keyframe. The crop glides from here, from the crop before it, into the next glide keyframe. Click to see it, drag it to another frame, double-click to remove it"
                : m.glide
                ? "A glide keyframe. The crop glides into it from the glide keyframe before. With the playhead on it, drag the crop to place it. Click to see it, drag it to another frame, double-click to remove it"
                : "A switch keyframe. The crop switches on it. With the playhead on it, drag the crop to place it. Click to see it, drag it to another frame, double-click to remove it"}
            data-grip="mark"
            data-kind="crop"
            data-glide={m.glide || undefined}
            data-alone={m.alone || undefined}
            data-at={m.at}
          >
            {#if m.alone}
              {@render ring(18)}
            {:else}
              {@render solid(m.glide ? CIRCLE : DIAMOND, 18)}
            {/if}
          </div>
        {/each}
      </div>
      </div>
    {/if}
    {#if head >= view.from && head <= view.to}
      <!-- On the track's inside, a pixel in from the border, where the
           waveform and every mark are placed. At rest on the start of the
           frame it is in, where a mark lit by it stands. -->
      <Playhead at={onFrame(head)} from={view.from} {span} edge={1} z={3} {scrubbing} held={handHead !== undefined} />
    {/if}
  </div>
</div>

<!-- A shape filled with the colour of the element it is in, with a ring of
     the track's dark round it, so it reads over the waveform and over the
     app's colour alike. The ring is the line drawn under the fill, so half
     of it shows, outside the shape. -->
<!-- A glide keyframe with no other beside it does nothing yet, so it is
     drawn empty, a ring of the same size and colour that fills in once a
     second one is put, the way an unset radio button reads. The well's
     outline around it is the solid mark's, so the two stand alike on the
     rule. Tim picked it from a sheet of eight on #778, over a dimmed
     circle that looked like a mistake. The ring is as wide as the clip's
     frame line and its outer edge is the solid circle's, so what it is
     thinner by goes to the dark inside, #835. -->
{#snippet ring(size: number)}
  {const line = $derived((FRAME_LINE * 24) / size)}
  <svg width={size} height={size} viewBox="0 0 24 24" aria-hidden="true">
    <circle cx="12" cy="12" r="8.5" fill="var(--well)" stroke="var(--well)" stroke-width={(3 * 24) / size} />
    <circle class="hollow" cx="12" cy="12" r={8.5 - line / 2} fill="none" stroke="currentColor" stroke-width={line} />
  </svg>
{/snippet}

{#snippet solid(d: string, size: number, lens = false)}
  <svg width={size} height={size} viewBox="0 0 24 24" aria-hidden="true">
    <path {d} fill="currentColor" stroke="var(--well)" stroke-width={(3 * 24) / size} stroke-linejoin="round" paint-order="stroke" />
    {#if lens}
      <circle cx="12" cy="13" r="3" fill="var(--well)" />
    {/if}
  </svg>
{/snippet}

<style>
  .clip-timeline {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  /* The box the playhead is drawn over, exactly the track and nothing
     more, so a position worked out for the track is right here too. */
  .over {
    position: relative;
  }

  .track {
    position: relative;
    /* As tall as the height of the app allows, set by the workspace. */
    height: var(--wave-h, 112px);
    background: var(--well);
    border: 1px solid var(--line);
    border-radius: var(--radius-m);
    overflow: hidden;
    cursor: pointer;
    touch-action: none;
    /* Its width is the unit the icon on a rotated stretch is placed in,
       see .piece.turned. */
    container-type: inline-size;
  }

  .track.scrubbing {
    cursor: grabbing;
  }

  canvas {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
  }

  /* Over the flat line of a video with no sound, in the middle of the
     track, on the track's own colour, so the line stops either side of it
     and the word reads as what the line means. On a whole pixel, see
     .clipmark in app.css. */
  .nosound {
    position: absolute;
    left: 0;
    right: 0;
    top: round(down, calc(50% - 8px), 1px);
    width: fit-content;
    height: 16px;
    margin: 0 auto;
    padding: 0 6px;
    font-size: 11px;
    line-height: 16px;
    color: var(--faint);
    background: var(--well);
    pointer-events: none;
  }

  .tick {
    position: absolute;
    top: 0;
    bottom: 0;
    border-left: 1px solid var(--ink-3);
    pointer-events: none;
    z-index: 1;
  }

  /* At the top, the same as on the range picker: two tracks that both say
     where you are say it in the same place and in the same colour, and
     that colour keeps the times behind the waveform they are about. In a
     layer of its own, over everything drawn on the track, because a time
     nothing can read is worse than no time at all. */
  .time {
    position: absolute;
    z-index: 4;
    top: 3px;
    margin-left: 4px;
    font-size: 11px;
    color: var(--faint);
    white-space: nowrap;
    pointer-events: none;
  }

  /* Over the track, its whole box, rounded the same, so the clip's frame
     lies on the track's border and a clip that runs out of view is cut at
     the track's edge. A share across it is a share of the track's inside,
     a pixel in from either side, where the waveform and the pieces are
     drawn, so the frame is placed with that pixel added. */
  .frames {
    position: absolute;
    inset: 0;
    border-radius: var(--radius-m);
    overflow: clip;
    pointer-events: none;
  }

  /* Over the track, as wide as its inside, so a share across it is where
     the same moment is in the track. */
  .inside {
    position: absolute;
    top: 0;
    bottom: 0;
    left: 1px;
    right: 1px;
    pointer-events: none;
  }

  /* The clip, whole. Two rules, above and below, from its first piece to
     its last. They are what says this is one clip: they run the length of
     it whether or not there are holes in it, and the vertical edges at
     either end close it. Before this, every piece carried its own rules
     and a clip with a cut in it read as two clips side by side. */
  .span {
    position: absolute;
    top: 0;
    bottom: 0;
    /* Its line and corners are the frame in app.css, the same as the crop
       in the video preview and the window on the range picker. */
    pointer-events: none;
    /* Over the time lines, the cuts and the captions, so the clip is one
       solid frame that nothing on the track crosses. */
    z-index: 2;
  }

  /* A clip on its way: its edges slide from where it was guessed to lie
     to where its pieces put it, so the eye follows what became of the
     frame drawn at the press, rather than see it jump, issue #1088. A
     clip written follows the hand at once. */
  .span.gliding {
    transition:
      left 0.2s ease-out,
      width 0.2s ease-out;
  }

  /* What a clip on its way keeps fades in as its pieces come, while its
     frame slides to them, rather than show before the frame is there. */
  .piece.coming {
    transition: opacity 0.2s ease-out;
  }

  @starting-style {
    .piece.coming {
      opacity: 0;
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .span.gliding,
    .piece.coming {
      transition: none;
    }
  }

  /* What the clip keeps. The wash is the one thing that says which parts
     of the span are in it, so nothing else needs to. */
  .piece {
    position: absolute;
    top: 0;
    bottom: 0;
    background: var(--accent-wash);
    pointer-events: none;
  }

  /* A rotated stretch has the Rotate button's icon, Lucide's rotate-ccw,
     large in its middle: the accent at half strength, so the waveform
     still shows through it, with a dark glow round it that parts it from
     the waveform and from the empty track alike. Tim chose it from a
     sheet of sixteen, issue #348. A small mark in a corner ran into the
     keyframes, an icon cut out of the wash showed the black of the track
     in one place and the grey of the waveform in the next, the wash drawn
     over it a second time was too faint, and a solid dark was too
     strong. The glow is the icon's lines drawn wider and softened, with
     the icon itself taken out, so it lies only outside it. It is as tall
     as the track leaves between the keyframes along the top rule and the
     thumbnails along the foot, 10 px each and a space of 4 px, and never
     wider than the stretch less a space of 8 px each side, so it shrinks
     as the clip timeline is zoomed out and the stretch narrows, and sits
     in its middle as it is zoomed. The stretch may be several pieces:
     each draws its own share of the one icon, placed from the stretch's
     middle in the track's own width, 1cqw a hundredth of it, the unit x()
     places everything in. A mask is drawn from the lines at the size it
     is shown, so it is sharp at every size. */
  .piece.turned {
    --stamp: max(0px, min(calc(var(--wave-h, 112px) - 28px), calc(var(--run-w) * 1cqw - 16px)));
    --icon: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='%23000' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8'/%3E%3Cpath d='M3 3v5h5'/%3E%3C/svg%3E");
  }

  .piece.turned::before,
  .piece.turned::after {
    content: "";
    position: absolute;
    inset: 0;
    mask-size: var(--stamp) var(--stamp);
    mask-position: calc((var(--run-left) + var(--run-w) / 2 - var(--left)) * 1cqw - var(--stamp) / 2) 50%;
    mask-repeat: no-repeat;
  }

  .piece.turned::before {
    background: color-mix(in srgb, var(--well) 85%, transparent);
    mask-image:
      url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='%23000' stroke-width='2.6' stroke-linecap='round' stroke-linejoin='round'%3E%3Cfilter id='b' x='-30%25' y='-30%25' width='160%25' height='160%25'%3E%3CfeGaussianBlur stdDeviation='.33'/%3E%3C/filter%3E%3Cg filter='url%28%23b%29'%3E%3Cpath d='M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8'/%3E%3Cpath d='M3 3v5h5'/%3E%3C/g%3E%3C/svg%3E"),
      var(--icon);
    mask-composite: exclude;
  }

  .piece.turned::after {
    background: var(--accent-fill-hi);
    mask-image: var(--icon);
  }

  /* The wash at the clip's two ends takes the frame's corners, so none of
     it shows outside them. */
  .piece.first {
    border-radius: var(--frame-radius) 0 0 var(--frame-radius);
  }

  .piece.last {
    border-radius: 0 var(--frame-radius) var(--frame-radius) 0;
  }

  .piece.first.last {
    border-radius: var(--frame-radius);
  }

  /* A part the clip leaves out. It is the track's own background and
     nothing else: what is not in the clip looks like everything else that
     is not in the clip, which is the plainest way to say it. It used to
     be hatched, and a hatch over a waveform is a second pattern laid on a
     first, which is why the track read as a display with too few pixels.
     The two edit points carry the meaning instead, the way an editor
     marks the place two shots were joined. */
  .cut {
    position: absolute;
    top: 0;
    bottom: 0;
    border-left: 1px solid var(--accent-hi);
    border-right: 1px solid var(--accent-hi);
    pointer-events: none;
    z-index: 1;
  }

  /* A cut the hand can reach takes the pointer, so a double-click can put
     it back. It does not stop the drag underneath: the pointer event goes
     on up to the track, which is what moves the playhead, so scrubbing
     across a cut works exactly as it did. */
  .cut.editable {
    pointer-events: auto;
  }

  /* The cut the hand is drawing, before the engine has been asked. It is
     already a cut, because the wash parts under the hand as it moves, so
     all it needs is to stand out as the one being worked on. */
  .cut.drawing {
    border-left-width: 2px;
    border-right-width: 2px;
    pointer-events: none;
  }

  /* The edges of a cut are grabbed the way the clip's own edges are, so
     they are the same width and the same shape. They are drawn in the
     accent's lighter shade rather than the accent, because what they move
     is the hole and not the clip. */
  .cutedge {
    position: absolute;
    top: 0;
    bottom: 0;
    width: 12px;
    margin-left: -6px;
    cursor: ew-resize;
    /* Over the playhead and the handles of the captions, the way the
       clip's own edges are. A cut's edge dragged takes the playhead with
       it, so the playhead stands on the edge, and the caption before the
       cut ends there with a handle of its own. A press there took hold of
       one of them instead of the edge, found by Tim. The cut's edge is the
       one a hand there means. */
    z-index: 7;
  }

  .cutedge::after {
    content: "";
    position: absolute;
    left: 5px;
    top: 0;
    bottom: 0;
    width: 2px;
    background: var(--accent-hi);
    opacity: 0.55;
  }

  .cutedge:hover::after,
  .cutedge.active::after {
    left: 4px;
    width: 4px;
    opacity: 1;
  }

  /* The captions in a band across the middle of the track, where the
     waveform is at its quietest, with room above and below them. The band
     is 24 pixels, a block of 16 with 4 above and below it, and it lands on
     a whole pixel whatever height the track is. */
  .captions {
    position: absolute;
    left: 0;
    right: 0;
    top: round(down, calc(50% - 12px), 1px);
    height: 24px;
    pointer-events: none;
    /* Over everything else on the track, the clip frame, the time lines
       and their times and the playhead, the way the captions lie over the
       picture in the short, so a box that lets the picture through lets
       the track through here and nothing is drawn across a caption. */
    z-index: 5;
  }

  /* A block is the caption in the colours the short burns it in: the box
     colour, as see-through as the box is in the short, over the waveform
     the way the box lies over the picture, and a bar in the colour of the
     words. The colours are the short's and never change with the state,
     because a dimmed colour is another colour. At rest the bar is a
     hairline, and under the pointer it grows.

     The caption the video preview is showing wears the highlight colour
     over its box, the pill over the box the way the short draws it, each
     as see-through as it is set to be, so it shows two colours, the
     highlight and the words. It bounces into place with the pop in
     app.css.

     A block is drawn a pixel short of its time at each end, so two
     captions that meet show a gap. */
  .caption {
    position: absolute;
    top: 4px;
    height: 16px;
    margin-left: 1px;
    box-sizing: border-box;
    /* No padding: six pixels of it either side made every block at least
       twelve wide, so a caption a few pixels long before a cut reached
       into the cut. The line keeps its inset in its margin instead, which
       gives way when the block is narrow. */
    padding: 0;
    display: flex;
    align-items: center;
    background: var(--cap-box);
    border-radius: 3px;
    pointer-events: auto;
    cursor: pointer;
  }

  .caption.showing {
    z-index: 1;
    background:
      linear-gradient(var(--cap-pill), var(--cap-pill)),
      var(--cap-box);
    /* The pop the word makes in the video preview, as tall as the band the
       block stands in at its peak, 16 pixels grown to 24, and hardly wider,
       so it never runs into the caption beside it. */
    --pop-from-x: 0.97;
    --pop-from-y: 0.7;
    --pop-peak-x: 1.03;
    --pop-peak-y: 1.5;
    animation: pop 0.22s ease-out;
  }

  /* A block on the clip frame's edge pops from that edge, so it never
     reaches past the frame or leaves the edge behind, however often a
     dragged edge passing its words starts the pop again, issue #825. A
     block on both edges grows only upwards and downwards. */
  .caption.showing.from-start {
    transform-origin: left center;
  }

  .caption.showing.to-end {
    transform-origin: right center;
  }

  .caption.showing.from-start.to-end {
    --pop-from-x: 1;
    --pop-peak-x: 1;
  }

  .caption i {
    display: block;
    flex: 1;
    min-width: 0;
    margin: 0 min(6px, 25%);
    height: 2px;
    border-radius: 1px;
    background: var(--cap-text);
    transition: height 0.16s cubic-bezier(0.34, 1.56, 0.64, 1);
  }

  /* The picked block wears the frame the picked word wears in the caption
     box, so the two read as one way of picking a caption. */
  .caption.picked {
    outline: 1px solid var(--accent-hi);
    outline-offset: 1px;
  }

  .caption:hover i,
  .caption.showing i {
    height: 4px;
    border-radius: 2px;
  }

  @media (prefers-reduced-motion: reduce) {
    .caption i {
      transition: none;
    }

    .caption.showing {
      animation: none;
    }
  }

  /* An edge is grabbed on its own side of the gap, so where two captions
     meet the left side is the one before going and the right side the one
     after appearing. It stands in the band, as tall as it. */
  .capedge {
    position: absolute;
    top: round(down, calc(50% - 12px), 1px);
    height: 24px;
    width: 8px;
    cursor: ew-resize;
    z-index: 6;
  }

  .capedge.end {
    margin-left: -8px;
  }

  /* The handle: a white line with a dark edge, which shows on any colour
     a caption can have. */
  .capedge::after {
    content: "";
    position: absolute;
    top: 4px;
    bottom: 4px;
    width: 2px;
    background: var(--text);
    box-shadow: 0 0 0 1px rgba(0, 0, 0, 0.7);
    border-radius: 1px;
    opacity: 0;
  }

  .capedge.start::after {
    left: 1px;
  }

  .capedge.end::after {
    right: 1px;
  }

  /* The handle shows while the pointer is on it and while it is dragged,
     and goes again when the hand lets go. */
  .capedge:hover::after,
  .capedge.active::after {
    opacity: 1;
  }

  /* A thumbnail or a keyframe: the icon its button wears, alone, drawn
     filled, with nothing behind it but its shape. The app's light colour,
     and white while the playhead is on its frame, under the hand or being
     dragged, the same for both kinds, so one is never the other drawn
     inside out. Even sizes centred on the playhead's own grid, and like
     the playhead on a whole pixel, rounded in its style, so the mark's
     middle and the line's are the same pixel. Left between two pixels,
     the Mac put the line and the icon on different pixels, and drew the
     mark half a pixel left of the playhead on its frame, found by Tim on
     #750. Plan row 2.234. */
  .mark {
    position: absolute;
    width: 18px;
    height: 18px;
    margin-left: -9px;
    display: grid;
    place-items: center;
    color: var(--accent-hi);
    pointer-events: auto;
    cursor: ew-resize;
    touch-action: none;
    z-index: 7;
  }

  .mark :global(svg) {
    display: block;
    pointer-events: none;
  }

  .mark:hover,
  .mark.here,
  .mark.active {
    color: #fff;
  }

  /* A keyframe is centred on the clip's top rule, which lies on the
     track's border and a pixel in from it. */
  .cropdot {
    top: calc(var(--frame-line) / 2 - 9px);
  }

  /* The stretch the crop glides over from a circle into the next, over the
     top rule and as thick: the black of the well where it leaves the first
     circle, brightening to the brightest point of the app's colour at the
     second, so it reads as the way from one into the other. Under the
     marks, which stand on it. Number 4 of a sheet of nine drawn for Tim on
     #750, his pick. */
  .glide {
    position: absolute;
    top: 0;
    height: var(--frame-line);
    background: linear-gradient(90deg, var(--well), var(--accent-lit));
    pointer-events: none;
    z-index: 6;
  }

  /* A thumbnail is centred on the clip's bottom rule, at the other end of
     the playhead's line, and a pixel higher: the camera's body sits below
     the middle of its icon, under the bump on top, so centred by its box
     it looked a pixel low. Tim asked for the pixel. */
  .thumb {
    bottom: calc(var(--frame-line) / 2 - 8px);
  }


  .edge {
    position: absolute;
    top: 0;
    bottom: 0;
    width: 12px;
    margin-left: -6px;
    cursor: ew-resize;
    /* Over the handles of the captions. The first caption is on screen
       from the clip's first frame, so its handle stood on the clip's start
       edge, and a hand that reached for the clip in the band of the
       captions moved the caption instead. The clip edge is the one a hand
       there means. */
    z-index: 7;
  }

  /* The frame draws the clip's sides, so the edge only shows itself when
     it is reached or dragged, wider and brighter. */
  .edge::after {
    content: "";
    position: absolute;
    left: 5px;
    top: 0;
    bottom: 0;
    width: 2px;
    background: transparent;
    border-radius: 2px;
  }

  .edge:hover::after,
  .edge.active::after {
    left: 4px;
    width: 4px;
    background: var(--accent-hi);
  }

  /* The caption blocks of a clip on its way come in one after another, in
     the order they are said, the way a clip is built. */
  .captions.arriving .caption {
    animation: arrive 180ms ease-out both;
    animation-delay: calc(var(--i) * 70ms);
  }

  @keyframes arrive {
    from {
      opacity: 0;
      transform: scale(0.6);
    }
  }
</style>
