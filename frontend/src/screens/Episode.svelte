<script lang="ts" module>
  // The workspaces made, for the walks, which wait on the read ahead of
  // the one in front, the way the video preview's handles find theirs,
  // see awake in Player.svelte, or while none is in front yet, the one
  // asked for, which is the one not away. A handle each workspace set as
  // it woke pointed the walks at one built behind it, asleep, so they
  // waited on nothing and pressed a key with its frame still to come.
  const made: { rested: () => Promise<void>; front: () => boolean; awake: () => boolean }[] = [];
  Object.defineProperty(window, "__readAheadRested", {
    configurable: true,
    get: () => (made.findLast((w) => w.front()) ?? made.findLast((w) => w.awake()) ?? made.at(-1))?.rested,
  });
</script>

<script lang="ts">
  import { onMount, tick, untrack } from "svelte";
  import { fade } from "svelte/transition";
  import {
    api,
    clock,
    errorText,
    nearestHeight,
    type CaptionFont,
    type CaptionStart,
    type CaptionsHead,
    type CaptionsView,
    type CaptionSwitch,
    type ClipEntry,
    type WordAnswer,
    type Framing,
    type Gesture,
    type Job,
    type StepLine,
    type KeptWindow,
    type EpisodeStatus,
    type SourceView,
    type LitWord,
    type Word,
    type Sentence,
    type CardFound,
    type VideoState,
    type UploadChange,
    type UploadChoices,
    type UploadDays,
    type UploadDue,
    onUndo,
    onUploads,
    onVideoState,
  } from "../lib/api";
  import { activeOf, clipsOf, jobs, nav, searchOf, transcriptionOf } from "../lib/state.svelte";
  import { EpisodeSession, type Chose } from "../lib/session.svelte";
  import {
    type Parts,
    Newest,
    live as going,
    unfinished,
  } from "../lib/flow";
  import { faceLook, families, installFonts, nearestFace, styleNames } from "../lib/fonts";
  import { playheadClock, type About } from "../lib/playhead";
  import { frameTable, type FrameTable } from "../lib/frames/table";
  import { captionColours, joinColour, splitColour } from "../lib/colour";
  import { suggestedCount } from "../lib/count";
  import { asleep, asking, keysElsewhere, typing, workspaceKey } from "../lib/keys";
  import {
    newsShows,
    setAside,
    setAsideTold,
    spent,
    takeUp,
    takeUpTold,
    toldSpent,
    type Removed,
    type Told,
  } from "../lib/removed";
  import { arriving, type Arriving, type Away } from "../lib/arriving";
  import { holdAhead } from "../lib/frames/queue";
  import { wordFramesOf, type WordFrame } from "../lib/frames/captions";
  import RangeWindow from "../components/RangeWindow.svelte";
  import Player, { type PlayerOffers } from "../components/Player.svelte";
  import Reflection from "../components/Reflection.svelte";
  import Busy from "../components/Busy.svelte";
  import ClipList from "../components/ClipList.svelte";
  import SaidList from "../components/SaidList.svelte";
  import SearchField from "../components/SearchField.svelte";
  import ClipTimeline, { type ClipNumbers } from "../components/ClipTimeline.svelte";
  import Icon from "../components/Icon.svelte";
  import RemovedRow from "../components/Removed.svelte";
  import Info from "../components/Info.svelte";
  import Confirm from "../components/Confirm.svelte";
  import Pick from "../components/Pick.svelte";
  import Days from "../components/Days.svelte";
  import UploadPanel from "../components/UploadPanel.svelte";
  import { Carry, type Carried } from "../lib/carry.svelte";
  import Colour from "../components/Colour.svelte";
  import { act, said } from "../lib/said";
  import type { FrameDress } from "../lib/frames/captions";
  import { toasts } from "../lib/toast.svelte";
  import { afterRest } from "../lib/rest";
  import { Lead } from "../lib/lead";
  import { atOnce, onTick, type Headline } from "../lib/headline";
  import { workspaceSounding } from "../lib/sounding";

  let {
    path,
    onchange,
    onready,
    away = false,
    inLibrary,
  }: {
    path: string;
    onchange: () => void;
    // Told once the workspace has the episode on it, see ready.
    onready?: () => void;
    // Another episode has been picked, and this workspace only stays on
    // screen until that one is ready, see App.svelte.
    away?: boolean;
    // The video as the library read it last, which it does each time the
    // app comes to the front, see App.svelte.
    inLibrary?: EpisodeStatus;
  } = $props();

  // The workspace's own element. Another episode's workspace can stand in
  // the app beside this one for a moment, see App.svelte, so whatever this
  // one looks for it looks for in itself, and keys are only taken while it
  // is the one in front, see asleep.
  let root = $state<HTMLElement>();
  // Where the sound is while this video plays, for its playheads, see
  // lib/sounding.ts.
  workspaceSounding();

  // Every step of the workspace opening, for the app's log, see
  // lib/said.ts: what it asked the Go side and what came back, and what
  // it still waits for when it is slow to be ready.
  const built = performance.now();
  const tell = (line: string) =>
    said(`workspace: ${line}, ${Math.round(performance.now() - built)} ms after it was made`, { video: path });

  // The video's state as the Go side sends it, the newest there is, kept
  // in its session, see lib/session.svelte.ts: its status, its clips and
  // how often each part was searched. A workspace is one video for as
  // long as it lives, see the workspaces in App.svelte, keyed by path.
  const session = new EpisodeSession(
    untrack(() => path),
    jobs,
    () => api.state(untrack(() => path)),
  );
  const status = $derived(session.status);
  let source = $state<SourceView | null>(null);
  // Until the workspace knows where it opens, on its clip or at the start,
  // the video preview draws nothing, see opening in Player.svelte.
  let opened = $state(false);
  const clips = $derived(session.clips);
  // The video's window, as the Go side sends it in the video's state with
  // what it and a search of it may be, see WindowView in window.go, or as
  // a hand drags it while it is dragged.
  const win = $derived(session.window);
  let drag = $state<{ from: number; to: number } | null>(null);
  const from = $derived(drag?.from ?? win?.from ?? 0);
  const to = $derived(drag?.to ?? win?.to ?? 0);
  // How long the clips a search asks for may be, as they are set.
  const min = $derived(win?.shortest ?? 20);
  const max = $derived(win?.longest ?? 30);
  // A click has to show at once, long before the job it starts reports in.
  // The store keeps the press, the same for this work as for the whole
  // video transcribed from its menu.
  const starting = $derived(jobs.isStarting(path, "clips", "search"));
  // The press of Search or Continue the work in hand was asked for by. Cancel
  // names it, so it stops that search whether or not the Go side has heard
  // of it yet, see stopWork.
  let click = "";
  let clicks = 0;
  let time = $state(0);
  // The clip chosen, by a hand or by the app, which the Go side decides
  // and sends in the video's state, see choose.go. A hand's pick shows at
  // once, see EpisodeSession.pick.
  const selected = $derived(session.chosen);
  // How many times a clip was chosen, so choosing the clip that already
  // was chosen still takes the sentences of what was said to it.
  let chosenTimes = $state(0);
  // The clip under the hand, on its card, on the range picker or on the
  // clip timeline. All three light it, so the same clip is found in the
  // other two at a glance. Going off one thing and onto the next can come
  // in either order, so going off only clears what is still this clip.
  let hovered = $state("");
  function hoverClip(key: string, on: boolean) {
    if (on) hovered = key;
    else if (hovered === key) hovered = "";
  }
  let player = $state<Player>();
  let reflection = $state<Reflection>();
  let timeline = $state<ClipTimeline>();
  // The column the video preview and the range picker stand in, which a
  // clip fitted on the clip timeline is centred under.
  let middle = $state<HTMLDivElement>();
  // What the clip timeline has to say about the chosen clip, for the row
  // under it.
  let numbers = $state<ClipNumbers>({ key: "", start: 0, end: 0, seconds: 0, pieces: 0, saving: false });
  // The playback buttons stand in the row above the clip timeline, with
  // Render, so the video preview and the range picker have nothing under
  // them but the line that parts them from it.
  // The workspace measures itself: how much height the app leaves it,
  // and how wide it is. From those two the video preview gets the biggest
  // size it can have, and the columns beside it take everything else.
  // A video whose file is gone says so in a toast, once each time it goes,
  // and its video preview shows nothing of what it showed. It stood in a
  // line over the workspace, which pushed everything down, and Tim saw a
  // toast say it a second time. Issue #311.
  const gone = $derived(
    `The video file is no longer at ${path}. Put it back there, or remove the video from the list.`,
  );
  // When the library says otherwise than the workspace, the workspace reads
  // the video again. Tim put a file back in Finder, the sidebar saw it
  // as the app came to the front, and the video preview went on showing
  // nothing: one part of the app knew and the other did not. A file
  // exported again on a drive that tells the app nothing of its changes
  // is seen the same way.
  // Once for each read of the library, so two answers that disagree for a
  // moment do not ask each other again and again.
  $effect(() => {
    if (!inLibrary || away) return;
    const { missing: gone, file } = inLibrary;
    const now = untrack(() => status);
    if (!now || (gone === now.missing && file === now.file)) return;
    untrack(() => {
      tell(`the library says the file is ${gone ? "gone" : now.missing ? "back" : "another now"}, read again`);
      void load();
    });
  });
  // A video exported again under its name while the workspace is open is
  // another file: its picture is read again, and the video preview opens on
  // it, see the queue in Player.svelte. A file still being written has no
  // picture to read yet, so what there is stays until the file changes
  // once more.
  // Asked once for each file the state names, never for what was read:
  // the picture can be read from a newer file than the state names yet.
  const file = $derived(status?.file ?? "");
  const pictureRead = $derived(!!source);
  let readings = 0;
  $effect(() => {
    if (!pictureRead || !file || untrack(() => source?.file) === file) return;
    void untrack(readAgain);
  });
  async function readAgain() {
    const asked = ++readings;
    tell("the video file is another now, read again");
    const picture = await api.source(path).catch((err) => void tell(`it cannot be read yet: ${errorText(err)}`));
    if (!picture || asked !== readings) return;
    source = picture;
    await refreshClips();
  }
  let saidGone = false;
  $effect(() => {
    const now = !!status?.missing;
    if (now === saidGone) return;
    saidGone = now;
    if (now) untrack(() => toasts.say(where(), gone, { video: path }));
  });
  let paused = $state(true);
  // The Go side chooses a search's clips only while the video is paused,
  // so it is told each time it starts and stops, see choose.go.
  $effect(() => {
    const playing = !paused;
    untrack(() => api.playing(path, playing).catch(() => {}));
  });
  // A hand at work in the clip timeline, the clip list or the transcript
  // cards while a search runs is told to the Go side once for that
  // search, which then chooses none of its clips: a clip chosen is shown
  // the way a pick is, and the playhead, the cards, the list and the clip
  // timeline went to it under a hand already at work there, Tim's reports
  // of 14 and 30 November. See AtWork in choose.go.
  let atWorkIn = "";
  // Whether the clip list follows the work in hand or a hand leads it,
  // kept here so the list made again after the transcript cards
  // remembers, see lib/lead.ts.
  const lead = new Lead();
  function atWork() {
    const id = working?.id;
    if (!id || id === atWorkIn) return;
    atWorkIn = id;
    api.atWork(path).catch(() => {});
  }
  let looping = $state(false);
  // Whether the playhead is on the chosen clip or on the video, which the
  // video preview keeps, see lib/playhead.ts. On the video the clip is
  // drawn dimmed on the clip timeline and the range picker.
  let onClip = $state(false);
  let offers = $state<PlayerOffers>({ hint: "" });

  const duration = $derived(source?.duration ?? 0);
  // What the window and a search of it may be, which the Go side works
  // out and sends with it, see engine.Options.Limits: the window no longer
  // than the model reads in one request anywhere on the video and no
  // shorter than the clips typed need at their shortest, and the clip
  // count and the shortest length held to that longest window, so
  // whatever they ask for fits wherever the window is.
  // While a hand drags the window to another length, the count follows
  // the hand: it is the count that length suggests, read off the lengths
  // Go sends at which it rises, and what Go answers when the hand lets go.
  const dragged = $derived(drag && win && Math.abs(drag.to - drag.from - (win.to - win.from)) > 0.001 ? drag.to - drag.from : null);
  const typed = $derived(dragged === null ? (win?.typed ?? 0) : 0);
  const suggested = $derived(dragged === null ? (win?.suggested ?? 1) : suggestedCount(win?.steps ?? [], dragged));
  const count = $derived(dragged === null ? (win?.count ?? 1) : suggested);
  const clipsAtMost = $derived(win?.clipsAtMost ?? 30);
  const shortestAtMost = $derived(win?.shortestAtMost ?? 180);
  // The episode's search, as the Go side keeps it: one job from Search to its
  // clips, which hears the episode as far as the window reaches and then
  // finds, see docs/JOBS.md. Everything the workspace shows about finding
  // clips comes from it, and the workspace decides nothing about when a
  // search starts or stops. It is undefined when there is nothing to say.
  const search = $derived(searchOf(session.jobs));
  const searching = $derived(going(search));
  const working = $derived(searching ? search : undefined);
  // The search while it hears the episode. Its progress says how far the
  // audio has been heard.
  const transcribing = $derived(working?.step === "hearing" ? working : undefined);
  const finding = $derived(working?.step === "finding");
  const renderingJob = $derived(activeOf(session.jobs, "rendering"));
  // A render is shown by the Render button it was started from, which
  // fills up and becomes Cancel. The head of the clip list is about
  // finding clips, so a render is not its business, and it runs in a lane
  // of its own, so it holds no search up.
  const rendering = $derived(!!renderingJob);
  // While a search runs, the head of the clip list carries it: Search becomes
  // Cancel and the line under the head fills up. Nothing is added to the
  // column and nothing moves.
  // The clips made by hand are work of the clip list too: its Cancel stops
  // them with the search, and its Continue carries them all on.
  const handWork = $derived(clipsOf(session.jobs));
  const handRunning = $derived(handWork.filter(going));
  const handStopped = $derived(handWork.filter(unfinished));
  // The video heard to its end by itself, Transcribe whole video in its
  // menu, while it hears.
  const wholeHearing = $derived.by(() => {
    const j = transcriptionOf(session.jobs);
    return j?.state === "running" && j.step === "hearing" ? j : undefined;
  });
  // Whatever hears the episode now, the search, a clip made by hand or the
  // whole video, one at a time. Its progress says which part it hears and
  // how far it has come in it.
  const hearing = $derived(transcribing ?? handRunning.find((j) => j.step === "hearing") ?? wholeHearing);
  // Transcribe whole video while it runs or waits its turn.
  const wholeWork = $derived.by(() => {
    const j = transcriptionOf(session.jobs);
    return j && going(j) ? j : undefined;
  });
  const isTranscribing = $derived(!!hearing);
  const busy = $derived(searching || starting);
  // What the search is doing right now, in the step's own words, as the
  // Go side says it, see lineOf in cmd/framefairy-app/cards.go.
  const doing = $derived(working ? lineOf(working).what : "");
  const leftOfWork = $derived(
    working?.progress && working.progress.remaining > 0
      ? `${clock(working.progress.remaining)} left`
      : "",
  );
  const stopping = $derived(jobs.isStopping(path, "clips"));
  // A Cancel Go has not answered yet. Once it has, its line and its cards
  // say Stopping themselves, see lineOf in cmd/framefairy-app/cards.go.
  const stopPressed = $derived(jobs.stopPressed(path, "clips"));

  // The pane has one shape, whatever it is busy with. The head says what
  // that is, the button does the one thing there is to do about it, and
  // the button fills up as it goes.
  const needsWords = $derived(
    !!status && !status.missing && (!status.transcribed || status.transcriptStale),
  );
  // The pane is the clip list and nothing else. The transcription is worked
  // from the range picker, at the edge it moves, so none of it belongs in
  // this head: the two ran in lanes of their own and the head carried both,
  // which is how it came to say Transcribing over a list of clips.
  const lane = $derived({ word: "Clips", count: true, job: working ?? null });
  const action = $derived.by(() => {
    // Search is the search's button, so it turns into Cancel for a search and
    // for nothing else: a clip made by hand wears the beam on I or O, which
    // it was started from. It turned into Cancel for those too, under a
    // hand that had only pressed I, and a click there stopped the clip
    // nobody meant to stop. Cancel stops all the work on the clips, the
    // search and every clip on its way, and Continue carries all of it on.
    if (busy) {
      return {
        label: stopping ? "Cancelling" : "Cancel",
        run: stopWork,
        off: stopping,
        primary: false,
        title: "Stop the work on the clips. What was heard and made is kept",
      };
    }
    // Work that was cut off or failed is carried on, not started anew: the
    // button says Continue and takes up the window the search was about,
    // wherever the window on the range picker is now, and every clip made
    // by hand that stopped with it. A clip made by hand that stopped alone
    // is carried on from its own card.
    if (stopped) {
      return {
        label: "Continue",
        run: carryOn,
        off: duration <= 0,
        primary: true,
        title: `Carry on the search of ${stopped.window.toLowerCase()}${handStopped.length ? ", and the clips made by hand" : ""}`,
      };
    }
    return {
      label: "Search",
      run: newClips,
      off: duration <= 0 || to <= 0,
      primary: true,
      title: searchedBefore
        ? `Look again for clips from ${clock(from)} to ${clock(to)}, keeping the ones there are`
        : `Look for clips from ${clock(from)} to ${clock(to)}`,
    };
  });

  // How far whatever the head is about has come.
  // How far the render has come, for the Render button.
  const renderShare = $derived(
    renderingJob?.progress && renderingJob.progress.fraction >= 0 ? renderingJob.progress.fraction : -1,
  );
  const share = $derived(
    lane.job?.progress && lane.job.progress.fraction >= 0 ? lane.job.progress.fraction : -1,
  );

  // Cancel: the search stops, and what it heard of the episode stays, so
  // the next search goes on from there. The edge on the range picker stops
  // where it is, because the engine keeps no piece heard after the stop
  // and reports none, so what was shown is what was saved.
  // It names the episode's work and the press it came after, not a job,
  // so it takes effect the moment it is pressed: it called off the jobs it
  // knew, and between Search and the Go side's answer it knew none, so it
  // stood greyed out and a press there did nothing. The Go side stops the
  // search the press asked for even if Cancel reaches it first.
  function stopWork() {
    if (!busy || stopping) return;
    jobs.stopJob(path, "clips", () => api.stopClipWork(path, click));
  }

  // The Render button's Cancel stops the render and nothing else. It
  // called the clip list's Cancel, which stopped the search and every
  // clip on its way, and left the render running.
  const renderStopping = $derived(jobs.isStopping(path, "render"));
  function stopRender() {
    const job = renderingJob;
    if (!job) return;
    jobs.stopJob(path, "render", () => api.cancelJob(job.id));
  }

  // Continue, on everything of the clip list that stopped: the search
  // carries on from what it left, on the window it was about, which the
  // range picker shows again, and every clip made by hand that stopped
  // with it. One press, so a Cancel after it stops all of them.
  function carryOn() {
    if (!stopped || !search) return;
    const id = search.id;
    const press = begin();
    for (const job of handStopped) session.start("clips", () => api.continueJob(job.id, press), "hand").catch((err) => oops(errorText(err)));
    void asked(() => api.continueJob(id, press));
  }
  // What the transcript on disk has heard, as the Go side says it.
  const saved = $derived<Parts>(session.heard.saved);

  // The search through what was said, in the clip column, #366: whether
  // it is open, what is typed in it, and the sentences it reads, read
  // again whenever the transcript on disk hears more.
  let saying = $state(false);
  let sayTyped = $state("");
  let sayMatches = $state(0);
  let sentences = $state.raw<Sentence[] | null>(null);
  // Why the cards could not be read the last time they were asked for,
  // said in the list until the next read works.
  let sentencesFailed = $state<string | null>(null);
  let sayField = $state<HTMLInputElement>();
  let saidList = $state<{ walk: (step: 1 | -1) => void; unpick: () => boolean }>();
  // They are read as soon as the video opens and kept, so the transcript
  // button shows them in the frame it is pressed, and read again whenever
  // Go's stamp of them in the video's state changes: the transcript heard
  // more, a clip set was written, by a hand or from outside the app, or
  // the look of its captions changed. When to read them is Go's to say,
  // issue #933. A column left empty until the answer came was seen as a
  // blink by Tim.
  let sentencesAsked = 0;
  let sentencesOf = "";
  // Whether the video's state and its picture are in as the workspace
  // opens, see openEpisode. The sentences are asked for once they are:
  // asked before, with a length of nothing for the video, they were asked
  // again the moment its length came, and the first answer was thrown
  // away.
  let stateRead = $state(false);
  $effect(() => {
    const of = path;
    const key = session.cards;
    if (!saved.length || !stateRead) return;
    // While the search is closed, what was read stays until it opens.
    if (!saying && sentencesOf.startsWith(`${of}|`)) return;
    if (sentencesOf === `${of}|${key}`) return;
    const ticket = ++sentencesAsked;
    untrack(() => {
      api
        .sentences(of)
        .then((list) => {
          if (ticket !== sentencesAsked || of !== path) return;
          sentences = list ?? [];
          sentencesOf = `${of}|${key}`;
          sentencesFailed = null;
        })
        .catch((err) => {
          said(`the sentences of the video could not be read: ${errorText(err)}`, { level: "warn" });
          // An old failure never covers a newer answer.
          if (ticket !== sentencesAsked || of !== path) return;
          sentencesFailed = errorText(err);
        });
    });
  });
  // The cards that answer what is typed, as the Go side answers it over
  // the cards it sent, with the words to set in bold, issue #927. Asked
  // again at every letter and whenever the cards are read again. An answer
  // stays until the next one comes, so the list never empties in between,
  // and only the answer to the last question is taken. While nothing is
  // typed there is no question, and the list is every card.
  let sayFound = $state.raw<CardFound[] | null>(null);
  let foundAsked = 0;
  $effect(() => {
    const of = path;
    const typed = sayTyped;
    void sentences;
    if (!saying || !typed.trim()) {
      foundAsked++;
      sayFound = null;
      return;
    }
    const ticket = ++foundAsked;
    untrack(() => {
      api
        .searchSaid(of, typed)
        .then((found) => {
          if (ticket === foundAsked) sayFound = found ?? [];
        })
        .catch((err) => {
          // Only the answer to the last question says it failed, once,
          // and not every letter typed before it.
          if (ticket === foundAsked) oops(errorText(err));
        });
    });
  });
  // The part not transcribed yet under the hand, in the list, lit on the
  // range picker too.
  let unheardLit = $state(-1);
  // The one whose card the playhead is in, lit on the range picker the
  // same way: a part is lit one way, by the hand or by the keys, found by
  // Tim.
  let unheardOn = $state(-1);
  // The parts of the video not heard yet, which the search cannot look
  // in, as the Go side says them, see HeardView. They give way as the work
  // hears, not as it saves, the way the edge of what is heard moves on the
  // range picker: saving comes minutes of audio at a time, and the parts
  // went in thirds of a window, found by Tim.
  const unheard = $derived(session.heard.unheard);
  // Stop transcribing pressed and the job not ended yet.
  const wholeStopping = $derived(jobs.isStopping(path, "whole"));
  // The part Transcribe whole video works on, framed on the range picker
  // the way the window of a search is while it hears, Tim's pick on #458:
  // the part it hears, or the one it hears next while it waits its turn.
  // The frame goes on the press of Stop transcribing, fading, see
  // RangeWindow. While the whole video waits its turn, behind a search, a
  // clip made by hand or a model being installed, its frame stays, dimmed,
  // so it is plain the work is only on hold, Tim's report of 23 October.
  // The look comes from its own job and not from whether a search runs:
  // a search with a model in the cloud does not hold up the hearing, found
  // by the second review of #458. Which part it is, the Go side says, see
  // HeardView.
  const wholePart = $derived(!wholeWork || wholeStopping ? null : (session.heard.whole ?? null));
  // The clip list and the cards of what was said take turns in one
  // scrolled column, so each keeps its own place: the clip list comes back
  // where it was, the chosen clip in view, and the cards open at the
  // playhead, see SaidList. The clip list came back where the cards had
  // been scrolled to, and the cards opened where the clip list had been.
  let clipListTop = 0;
  function openSaying() {
    act("search what was said");
    atWork();
    clipListTop = root?.querySelector<HTMLElement>(".pane .list")?.scrollTop ?? 0;
    saying = true;
    void tick().then(() => sayField?.focus());
  }
  function closeSaying() {
    saying = false;
    sayTyped = "";
    unheardLit = -1;
    void tick().then(() => {
      const list = root?.querySelector<HTMLElement>(".pane .list");
      if (list) list.scrollTop = clipListTop;
      showChosen();
    });
  }
  // Where the playhead and the chosen clip stood when Shift and an arrow
  // first walked the answers to what is typed, and the card it was walked
  // to last. A search let go of, by Escape, by erasing what was typed or
  // by its cross, goes back there, the way a search through a document
  // goes back to where it began, found by Tim. Unless the playhead left
  // the card it was walked to, or a card was clicked, or Enter pressed:
  // then the person went where they meant to go, and stays.
  let sayFrom: { at: number; clip: string } | null = null;
  let sayOn: [number, number] | null = null;
  function walkSaid(step: 1 | -1) {
    saidList?.walk(step);
  }
  let typedBefore = "";
  $effect(() => {
    const now = sayTyped.trim();
    const was = typedBefore;
    typedBefore = now;
    if (now || !was) return;
    untrack(() => {
      const from = sayFrom;
      const on = sayOn;
      sayFrom = null;
      sayOn = null;
      if (!from || !on || time < on[0] - 0.05 || time >= on[1]) return;
      said(`search what was said: let go of, back to ${from.at.toFixed(2)}${from.clip ? ` in ${from.clip}` : ""}`);
      if (from.clip !== selected) void select(from.clip, false, false);
      seekTo(from.at);
    });
  });

  // The space bar in the field with nothing typed plays, and the field
  // lets go of the keyboard for it. Stopping again gives the field the
  // keyboard back, so what is typed next is a search, found by Tim. Not
  // once the keyboard or the hand went somewhere else in between.
  let sayRefocus = false;
  $effect(() => {
    if (!paused || !sayRefocus) return;
    sayRefocus = false;
    if (saying && !typing()) untrack(() => sayField?.focus());
  });
  function sayElsewhere(event: Event) {
    if (event.target !== sayField) sayRefocus = false;
  }

  // Escape takes back one step at a time: the cards picked with Shift
  // first, then what was typed, so the whole of what was said is there
  // again, and then the search itself.
  function escapeSaying() {
    if (saidList?.unpick()) return;
    if (sayTyped) sayTyped = "";
    else closeSaying();
  }
  // Escape steps back out of the search wherever the keyboard is, unless
  // it is in a field of its own: the hand scrolled the sentences and
  // Escape did nothing, because the field had lost the keyboard.
  function sayKey(event: KeyboardEvent) {
    if (event.key !== "Escape" || !saying) return;
    if (event.defaultPrevented || keysElsewhere() || asleep(root)) return;
    event.preventDefault();
    escapeSaying();
  }

  // What of the audio has been heard, which is not the same as what the
  // saved transcript holds: every chunk the recogniser finishes says where
  // it got to, so the range picker's edge moves with the work, and it
  // never walks back. The Go side keeps it, see engine.Episode.Reached.
  // Everything that reads the transcript keeps to saved, because that is
  // what is on disk.
  const heard = $derived(session.heard.heard);

  // Whether the episode has been heard to the end of the window, as the
  // Go side counts it. A search of a window not heard yet hears it first,
  // which the title of Search says.
  const heardWindow = $derived(!!win?.heardAll);
  // The range picker carries the transcription: how far it has come is what
  // the track draws anyway, so there is no bar of its own.
  const waitingOnWords = $derived(
    !!status && !status.missing && (!!transcribing || !status.transcribed || status.transcriptStale),
  );
  const leftToGo = $derived(
    transcribing?.progress && transcribing.progress.remaining > 0
      ? `${clock(transcribing.progress.remaining)} left`
      : "",
  );
  // How many rows the clip list holds open. Nothing is known about the
  // clips before the search answers, but their number is: it is the one
  // asked for. So the list stands in the shape it is about to take, with
  // the light passing over it, rather than as an empty area with a line of
  // text in it. What is going on is in the info mark at the head.
  //
  // A search writes each clip the moment it is found, so while it runs the
  // rows still to come are what it was asked for less what it has taken so
  // far, see searchTook. The clips from earlier searches are in the list
  // too and are not counted against it.
  //
  // With nothing on its way and nothing in the list, the rows stand there
  // all the same, as many as Clips says and following it as it changes,
  // but still: they are what Search will fill, and nothing is filling them
  // yet. An episode whose first search was stopped, by quitting among
  // other things, had an empty column there instead.
  const comingNow = $derived(busy);
  // What the row the next clip will appear in is waiting on. While the
  // transcript has not reached the end of the window, that is the
  // transcript, and how far it has come is how much of the window it
  // covers. While a search runs, it is whatever the search says it is
  // doing.
  //
  // An empty headline means nothing new to say, which is what the moment
  // between two reports of the engine is, and the row keeps what it says.
  const windowText = $derived(`Window ${clock(from)} to ${clock(to)}`);
  // The row the next clip will appear in says which step the search is in,
  // in the Go side's words, the same words every row that shows work
  // uses, see lineOf in cmd/framefairy-app/cards.go. While it transcribes,
  // how far it has come counts only what of its window it still had to
  // transcribe, from 0. It once started half full on a window transcribed
  // half already, issue #444. Nothing more: the clips it has found so far are the cards
  // above the row, and the row said "2 of 12 found" in the place the third
  // clip was to appear.
  const next = $derived.by(() => {
    if (!busy) return null;
    // Clicked, and the job not there yet: the row already says the step
    // the search is about to take, so Continue goes from Stopped straight
    // to Transcribing, with no empty card and no word in between.
    if (!working) {
      const fraction = heardWindow ? -1 : 0;
      // Cancel pressed before the Go side answered: the row says so at
      // once, the same as for a search that runs.
      const left = heardWindow ? windowText : transcribed;
      if (stopPressed) return { what: "Stopping", left, fraction, still: true, now: true };
      return { what: heardWindow ? "Finding clips" : "Transcribing", left, fraction, now: true };
    }
    const line = lineOf(working);
    // While it hears, or waits to, and cannot say how long it has left, the
    // row says how much of its window is transcribed, as it grows, in the
    // words the row of a search that stopped uses. It said the whole
    // window, Window 0:00 to 30:00, over a window transcribed half already,
    // Tim's report of 25 October.
    const start = working.from ?? 0;
    const end = working.to && working.to > 0 ? working.to : duration;
    const hears = working.lane === "hearing" && end > start;
    const left = line.left || (hears ? transcribed : windowText);
    // Cancel pressed: the row says so in the same frame, and stands still
    // where it got to, until Go answers and says so itself. It went on
    // saying Transcribing for a second after the click.
    if (stopPressed) {
      return { what: "Stopping", left, fraction: line.fraction, still: true, now: true };
    }
    return { ...line, left };
  });

  // How much of the window is transcribed, as the rows of a search say
  // it. A search runs on the video's window, and one stopped holds it,
  // see searchHolds in window.go, so its window is the one Go counted
  // over, never the one under a dragging hand.
  const transcribed = $derived(`${clock(win?.heard ?? 0)} of ${clock(win ? win.to - win.from : 0)} transcribed`);

  // What the row says, held long enough to be read, see lib/headline.ts.
  // It keeps its own time, in onMount, because an effect that reads the
  // job is set up again on every report.
  // What a job says while it runs, as the Go side sends it with the job.
  function lineOf(job: Job): StepLine {
    return job.line ?? { what: "", left: "", fraction: -1 };
  }

  // The search's work for its own cards, once no row is left to say it,
  // and the keys of its clips in the order they came, so its rows keep
  // their places, see ClipList.
  const carry = $derived.by(() => {
    if (!working) return null;
    const { fraction, left, still } = lineOf(working);
    return { job: working.id, fraction, left, still: still || stopPressed, named: working.named ?? [] };
  });

  let shownNext = $state<Headline | null>(null);
  let shownSince = 0;
  // What a click brings about shows in the same frame as the click, not on
  // the timer's next tick: the row the Stopped note stood in was empty for
  // up to a quarter of a second after Continue, which read as a flash, and
  // Cancel went on saying Transcribing. Work starting or ending, and a
  // headline marked now, go straight in. Only the engine's own moving from
  // one step to the next waits, below.
  $effect(() => {
    const held = atOnce({ shown: shownNext, since: shownSince }, next, Date.now());
    shownSince = held.since;
    if (held.shown !== shownNext) shownNext = held.shown;
  });
  onMount(() => {
    const timer = window.setInterval(() => {
      const held = onTick({ shown: shownNext, since: shownSince }, next, Date.now());
      shownSince = held.since;
      if (held.shown !== shownNext) shownNext = held.shown;
    }, 250);
    return () => window.clearInterval(timer);
  });
  const waitNote = $derived.by(() => {
    if (!busy) return "";
    if (finding) {
      return `The model is reading the window from ${clock(from)} to ${clock(to)} and choosing ${count} moments from it. Each one appears here and on the range picker as soon as it is found.${leftOfWork ? ` About ${leftOfWork}.` : ""}`;
    }
    const first = transcribing
      ? `The video is being transcribed on this machine, no cloud and no cost.${leftToGo ? ` About ${leftToGo}.` : ""}`
      : heardWindow
        ? "The search waits while another one finds its clips."
        : "The window is not all transcribed yet.";
    return `${first} Clips are found by themselves once the window is transcribed.`;
  });
  // The whole layout is worked out by the browser, in the stylesheet at
  // the foot of this file, from the size of the app and one number that
  // has nothing to do with it: the shape of the episode. It does not
  // change while the app is being resized, so resizing it costs no JavaScript at all and the
  // workspace keeps up with the edge of the app the way a native app
  // does. Measuring a height, working out another height from it and
  // writing that back is a round trip per frame, and the parts that
  // measure each other never settle in one.
  const shape = $derived(`${source?.width || 16} / ${source?.height || 9}`);
  const ratio = $derived((source?.width || 16) / (source?.height || 9));

  const whole = $derived(from <= 0.5 && to >= duration - 0.5);
  const current = $derived(clips.find((c) => c.key === selected) ?? null);
  // The rows of removed clips whose time is over and which are still
  // closing. Until the last of them has closed, the list opens no row
  // still to come: they came at once and stood above the row still
  // closing, which went down the column as it went.
  let closing = $state<string[]>([]);
  // A removed clip stays in the plan, it only leaves the list.
  // The clip just removed keeps its place in the list for a moment, so the
  // rows do not jump and there is somewhere to put it back from.
  const shown = $derived(clips.filter((c) => !c.rejected || c.key in removed));
  // The rows the list holds, counted from the clips it shows. A search
  // waiting for the transcript opens as many more as it will look for, the
  // same as one that runs. It used to open that many in all, so a list that
  // already held as many clips had no row left for the one that says what
  // is going on, and Search looked as if it had done nothing until the
  // transcript was there. Counting the clips of the plan rather than the
  // clips shown also opened a row for every clip removed.
  // How the last search ended, when it stopped before it was done and
  // nothing is running now: cut off, because the app was closed or fell
  // over in the middle, or failed with a reason. It is said in the first
  // row still to come and points to Continue, and nothing starts by
  // itself. A search called off by hand leaves nothing to say.
  // Why a search failed, as a sentence. The engine's reasons begin in
  // lower case, the way an error does in the log.
  function reasonOf(error?: string, what = "search"): string {
    const said = error?.trim() ?? "";
    if (said) return said[0].toUpperCase() + said.slice(1);
    return what === "search" ? "The search failed, and no reason was given." : "The clip could not be made, and no reason was given.";
  }
  const halted = $derived.by(() => {
    if (!search || busy) return null;
    if (!unfinished(search)) return null;
    const start = search.from ?? 0;
    const end = search.to && search.to > 0 ? search.to : duration;
    const window = `Window ${clock(start)} to ${clock(end)}`;
    const span = { from: start, to: end, window };
    if (search.state === "failed") {
      // Why is said in a toast as it fails, see notice.go. A card is no
      // place to carry a reason, and cut to one line it lost the part
      // that said what to do, issue #311.
      return { ...span, what: "Failed. Click Continue", left: window, full: `${window}. ${reasonOf(search.error)}` };
    }
    // Called off with Cancel, or cut off by the app closing: the same row
    // either way, because either way what it did stays and Continue
    // carries it on. Only the first word says which it was.
    const byHand = search.state === "stopped";
    const what = byHand ? "Stopped. Click Continue" : "Interrupted. Click Continue";
    const how = byHand ? "Cancel stopped the search" : "The app was closed";
    // Stopped before it had heard its window, which is the first half of
    // every search of a window not heard yet: Continue hears the rest of
    // it and then finds. The Go side says which, see engine.SearchEnded.
    if (search.ended === "hearing") {
      return {
        ...span,
        what,
        left: transcribed,
        full: `${window}. ${how} while the window was transcribed for it. Continue transcribes the rest of it and then finds the clips`,
      };
    }
    return {
      ...span,
      what,
      left: window,
      full: `${window}. ${how} while the clips were found. Continue looks again`,
    };
  });
  // A search that stopped holds the window it was about, and the window
  // can still be moved. Moved anywhere else, the search is set aside: the
  // row that said it stopped closes, Continue becomes Search again, and Search
  // starts afresh in the window as it is now. Moved back, by hand or with
  // Undo, Continue carries the search on as before. Tim cancelled a search
  // to look somewhere else and could not, because the window stood locked
  // on the range picker until the search was carried on. The Go side says
  // it, from the video's one window, so the row and the video's dot in the
  // sidebar say the same, after a restart too, issue #436.
  const aside = $derived(!!halted && !!search?.aside);
  const stopped = $derived(aside ? null : halted);
  // The row as the clip list shows it. It can be removed, issue #431: it
  // says Removed and offers the search back while its time runs down, the
  // way a removed clip's row does, and then the search is forgotten, its
  // record and all, so the row, the window on the range picker and the
  // video's dot in the sidebar go with it. Its clips on the way go with it
  // too, and say Removed in the same moment, because their time is the
  // search's. Failed is said in the red of an error, as the sidebar and
  // the toast say it.
  const stoppedRow = $derived.by(() => {
    if (!stopped || !search) return null;
    const job = search.id;
    return {
      ...stopped,
      failed: search.state === "failed",
      onremove: () => putAside(job),
      away: awayOf(job),
    };
  });
  // Said in the app's log when the window leaves a stopped search or
  // comes back to it, see lib/said.ts.
  let wasAside = false;
  $effect(() => {
    const now = aside;
    if (now === wasAside) return;
    wasAside = now;
    const w = untrack(() => halted);
    if (!w) return;
    said(
      now
        ? `window: moved off the stopped search's window ${clock(w.from)} to ${clock(w.to)}, Search starts afresh`
        : `window: back on the stopped search's window ${clock(w.from)} to ${clock(w.to)}, Continue carries it on`,
      { level: "info", video: path },
    );
  });

  // The clips on their way, from every job of the episode alike: the
  // search's, from the moment the model names each, and the ones made with
  // I and O, from the moment the key is pressed. See lib/arriving.ts.
  // They come from the jobs of the newest state of the video kept, the
  // state its clips come from, so a card becomes its clip in one step:
  // never a gap where it was, and never the two of them at once. A job a
  // press has just started is laid over them until such a state holds it,
  // so its cards show in the frame the answer lands in, see
  // EpisodeSession.start.
  const arrivingNow = $derived(
    arriving(
      session.jobs,
      () => stopPressed,
      (job) => void session.start("clips", () => api.continueJob(job.id, ""), "hand").catch((err) => oops(errorText(err))),
      {
        remove: (job) => putAside(job.id),
        away: (job) => awayOf(job.id),
      },
    ),
  );

  // A clip made by hand that stopped can be removed, so it is not made,
  // issue #257, and so can a search that stopped, issue #431. Its card
  // says Removed and offers it back for as long as a removed clip's row
  // does, and then the work is forgotten, its record and all. The time is
  // the Go side's, kept by the job, see removal.go: it runs on while
  // another video is open, a hand on the row holds it, and the job says
  // how it stands, in away. Here it is only drawn. A press shows in its
  // frame: what was pressed is kept until the answer, which is the video's
  // state with the job as it now stands.
  let pressedAway = $state<Record<string, "away" | "back">>({});

  // Work that could not be removed or put back is as it was, and why is
  // said whole in a toast, never pressed into its row or card, where it
  // is cut to a line, issue #431.
  async function removal(job: string, press: "away" | "back", call: () => Promise<VideoState>) {
    pressedAway = { ...pressedAway, [job]: press };
    try {
      session.take(await call());
    } catch (err) {
      const why = `${press === "away" ? "Could not remove it" : "Could not put it back"}: ${errorText(err)}`;
      said(`clip list: the work of ${job} that stopped, ${why}`, { level: "warn", video: path });
      toasts.say(where(), why, { video: path, report: true });
    } finally {
      const { [job]: _, ...rest } = pressedAway;
      pressedAway = rest;
    }
  }

  function putAside(job: string) {
    said(`clip list: the work of ${job} that stopped removed`, { level: "info", video: path });
    void removal(job, "away", () => api.removeWork(job));
  }

  // The number of each hold and let go of removed work sent to Go, one
  // more each time, so Go leaves out one that arrives after a later one,
  // see HoldRemoval in removal.go.
  let holdPress = 0;
  function awayOf(job: string): Away | undefined {
    const press = pressedAway[job];
    const away = session.jobs.find((j) => j.id === job)?.away;
    if (press === "back" || (!away && press !== "away")) return undefined;
    // Before Go answers the press, the time it said in the video's state.
    const whole = away?.whole ?? session.putBack;
    const left = !away ? whole : away.until ? (away.until - Date.now()) / 1000 : away.left;
    return {
      spent: Math.min(whole, Math.max(0, whole - left)),
      whole,
      // A search is removed in its row and in each of its cards on the
      // way at once, and the hand on any of them holds them all.
      together: `away ${job}`,
      onputback: () => {
        said(`clip list: the work of ${job} that stopped put back`, { level: "info", video: path });
        void removal(job, "back", () => api.putWorkBack(job));
      },
      onhold: (held) => {
        api.holdRemoval(job, held, ++holdPress).catch((err) => {
          said(`clip list: the time of the work of ${job} removed could not be ${held ? "held" : "let go"}: ${errorText(err)}`, { level: "warn", video: path });
        });
      },
    };
  }
  const onTheWay = $derived(arrivingNow);

  // How many clips the search has written and has on the way. It says so
  // itself, so a clip made by hand while it runs is not counted as one of
  // its own. Read from the state the cards and the clips come from, so
  // the rows still to come and the cards add up in every frame.
  const searchKept = $derived(session.jobs.find((j) => j.id === working?.id));
  const searchTook = $derived((searchKept?.written ?? 0) + (searchKept?.cards?.length ?? 0));
  // The list is empty and nothing is on its way: the first row still to
  // come says why, in the words a row that says how work ended uses,
  // rather than leaving empty rows that look like nothing happened or
  // something broke. A video with no clips says so, since adding it only
  // transcribes it and a search may find nothing: the user saw a blank
  // card there and could not tell what it was for. Every clip removed
  // says so instead,
  // with no number: the plan keeps every clip ever removed, from earlier
  // searches and earlier days too, so a count of them was more than the
  // list had just shown.
  const emptied = $derived.by(() => {
    if (busy || stopped || shown.length > 0 || onTheWay.length > 0 || closing.length > 0) return null;
    if (clips.length === 0) {
      return {
        what: "No clips yet",
        left: "Click Search to find them",
        full: "Place the window on the range picker and press Search. The clips it finds come into these rows",
      };
    }
    if (!clips.every((c) => c.rejected)) return null;
    return { what: "All clips removed", left: "Search looks for others" };
  });
  // The newest search ended and found nothing beyond the clips there are,
  // which is an answer, not a failure. The row its next clip would have
  // appeared in says so: Tim pressed Search on a video with its one clip, and
  // the row that said Finding closed again with nothing to say what had
  // come of it. It is news rather than a state, so it runs down for as
  // long as a removed clip's row does, in a neutral colour, and closes.
  // Each search that finds nothing says so once, so Search pressed again and
  // again is a row that says Finding and then this, every time.
  //
  // Its time is kept by the search's job, the way a removed clip's is, see
  // told. It starts once the row is on screen, so the row is read here
  // without starting anything. Taken up before anything is drawn, so a
  // row coming back runs on from where it was rather than from full.
  let told = $state<Told>(untrack(() => takeUpTold(path)));
  const foundNothing = $derived.by(() => {
    if (busy || stopped) return null;
    const last = session.jobs.findLast((j) => j.kind === "search");
    // The Go side says how it ended, see engine.SearchEnded. A Continue
    // counts what the search it carries on wrote: one called off once its
    // clips were written had nothing left to write, and its row said
    // Nothing new found, Tim's report of 25 October, 21.40.
    if (last?.state !== "done" || (last.ended !== "nothing" && last.ended !== "silent" && last.ended !== "short")) return null;
    // A video nobody speaks in at all says so in a row that stays, see
    // speechless, rather than in one that runs down.
    if (last.ended === "silent" && status?.speechless) return null;
    const job = last.id;
    if (told[job] === 0) return null;
    const fades = {
      spent: toldSpent(told[job]),
      onend: () => {
        told = { ...told, [job]: 0 };
      },
      onresume: (left: number) => {
        told = { ...told, [job]: Date.now() + left * 1000 };
      },
    };
    const start = last.from ?? 0;
    const end = last.to && last.to > 0 ? last.to : duration;
    const window = `Window ${clock(start)} to ${clock(end)}`;
    // Nothing said in the window is what the video is, not a failure, so
    // it is said in the row, with no toast and no Report, #831.
    if (last.ended === "silent") {
      return {
        job,
        what: "No speech found",
        left: window,
        full: `${window}. Nobody speaks in it, so there are no clips to find`,
        fades,
      };
    }
    if (last.ended === "short") {
      return {
        job,
        what: "Nothing new found",
        left: "All clips already found",
        fades,
        full: "The video is shorter than Shortest, so it holds one clip, and that clip is already in the list",
      };
    }
    return {
      job,
      what: "Nothing new found",
      left: window,
      full: `${window}. The search found no moments beyond the clips there are`,
      fades,
    };
  });
  // The row's time starts the first time it is shown.
  $effect(() => {
    const job = foundNothing?.job;
    if (job && !(job in told)) told = { ...told, [job]: Date.now() + newsShows * 1000 };
  });
  // The news first: with every clip removed, a search that found nothing
  // says so, and the row that stands for an empty list comes after it.
  // Nobody speaks anywhere in the video, as the Go side says once all of
  // it is transcribed. The row says so for as long as that is true, since
  // an empty list with no reason looked broken, #831. A window with no
  // speech in a video with speech elsewhere says so once, in foundNothing.
  const speechless = $derived.by(() => {
    // A card of a clip made by hand still on its way, or one that failed,
    // is no clip, so the row stands under it.
    if (busy || stopped || !status?.speechless || shown.length > 0 || closing.length > 0) return null;
    return {
      what: "No speech in this video",
      left: "Nobody speaks in it",
      full: "The whole video is transcribed and nobody speaks in it, so there are no clips to find",
    };
  });
  const note = $derived(foundNothing ?? speechless ?? emptied);
  const coming = $derived(
    shown.length +
      onTheWay.length +
      (busy
        ? // The rows the search itself was asked for, not what the
          // workspace would ask for now: Continue asks for what the
          // search cut off was asked for.
          working?.whole ? 0 : Math.max(0, (working?.count || count) - searchTook)
        : shown.length === 0 && onTheWay.length === 0 && closing.length === 0
          ? // An empty list is the one row that says why, not a blank
            // row for every clip Target asks for: the user saw them
            // after adding a video and could not tell what they were.
            note
            ? 1
            : count
          : // Clips a search wrote before it was cut off stay, and one row
            // after them says what became of the rest.
            stopped || foundNothing || speechless ? 1 : 0),
  );
  // Whether the window has been searched before, all of it or a part, as
  // the Go side says in the video's state. Search then looks there again,
  // for moments its searches did not bring, and every clip there is stays.
  const searchedBefore = $derived(!!win?.searched);
  // A clip taken out leaves the track at once. Its row stays a moment
  // longer, but that row is what became of it, not a clip.
  //
  // A clip on its way has its mark from the moment its card has its place,
  // where the card says it lies, breathing the way everything not there
  // yet does, and it keeps the mark when it is written: the mark is known
  // by the clip it will be. The marks came only with the written clip, so
  // the range picker and the clip timeline said where a clip lay long
  // after its card did.
  const marks = $derived.by(() => {
    const written = shown
      .filter((c) => !(c.key in removed))
      .map((c) => ({ key: c.key, start: c.start, end: c.end, rendered: c.rendered }));
    const here = new Set(written.map((m) => m.key));
    const coming = onTheWay
      .filter((a) => !here.has(a.key) && !a.away)
      .map((a) => ({ key: a.key, start: a.span[0][0], end: a.span[a.span.length - 1][1], rendered: false, arriving: true }));
    return [...written, ...coming];
  });
  // Whether the render running is of this clip. The job says what it is
  // of from the moment it is queued: its result only says so once it is
  // over, which is how the button never saw its own render running.
  const renderingCurrent = $derived(
    !!renderingJob &&
      !!current &&
      renderingJob.plan === current.plan &&
      (!renderingJob.clips?.length || renderingJob.clips.includes(current.id)),
  );

  // A render of the clip that ended before it was done: cut off by the app
  // closing, or failed. It says so at the clip's Render button, after a
  // restart too, with Continue, and it can be removed the way a clip made
  // by hand that stopped can, issue #392. It showed nowhere, so the clip
  // looked as if it was never asked for and its record stayed.
  const renderLeft = $derived(
    current
      ? session.jobs.findLast(
          (j) =>
            j.kind === "render" &&
            !j.preview &&
            unfinished(j) &&
            j.plan === current.plan &&
            (!j.clips?.length || j.clips.includes(current.id)),
        )
      : undefined,
  );
  const renderAway = $derived(renderLeft ? awayOf(renderLeft.id) : undefined);

  // Continue on a render that ended before it was done carries it on from
  // its record, see Continue in search.go.
  async function carryOnRender(job: Job, clip: ClipEntry) {
    try {
      await session.start("render", () => api.continueJob(job.id, ""), clip.key);
    } catch (err) {
      oops(errorText(err));
    }
  }

  // The window put back where the app places it, a double-click on its
  // marks. The Go side places it, as it places every window the app
  // chooses, and answers with the state that holds it.
  async function placeWindowBack() {
    try {
      session.take(await api.placeWindow(path));
    } catch (err) {
      oops(errorText(err));
    }
  }

  // The window dragged by its marks on the range picker, moved whole or by
  // one edge. An edge stops where the window would hold too few clips or
  // more than the model reads, the least and most the Go side sends with
  // the window. When the hand lets go it is kept, and the Go side answers
  // with it put inside what a search can do with it there.
  function moveWindow(start: number, end: number, done: boolean) {
    drag = { from: start, to: end };
    if (!done || duration <= 0 || end <= start) return;
    drag = null;
    void session.place({ from: start, to: end, length: end - start }, (w) =>
      api.chooseWindow(path, w.from, w.to, w.length, true),
    );
  }

  // One clip as an edit left it.
  function putClip(updated: ClipEntry) {
    session.put(updated);
  }

  // The video's state read again, and kept in its session when no newer
  // one is there already. A read is for an edit of the clips or of their
  // captions, and takes them all as new, so the captions of the clip on
  // screen are read again with them. What a search writes comes in the
  // states the Go side sends, which keep every clip that is as it was the
  // very same clip, see EpisodeSession.take.
  async function refreshClips() {
    try {
      session.take(await api.state(path), true);
    } catch (err) {
      oops(errorText(err));
    }
  }

  // The video's state read as the workspace opens. Nothing was edited, so
  // a clip that is as the session already had it stays the very same
  // clip: taken as new, the clip on screen asked for its captions and its
  // sentences a second time while the first ask was still on its way.
  async function readClips() {
    try {
      session.take(await api.state(path));
    } catch (err) {
      oops(errorText(err));
    }
  }

  // The workspace opening: where the playhead opens comes first, before
  // anything else is asked. The video's state, which says the clip it was
  // last worked on, and its picture are asked at once, the video preview
  // and the playhead are put on that clip the moment they are in, and only
  // then the rest is read, how far it was searched, the room for windows
  // and the window, none of which the video preview waits for. They were
  // read first, one after another, with the video preview waiting.
  async function openEpisode() {
    try {
      const [, picture] = await Promise.all([
        readClips(),
        // A file that is missing has no picture to say.
        api.source(path).catch(() => null),
      ]);
      tell(
        `the Go side answered: ${status ? (status.missing ? "the file is missing" : "the file is there") : "no status"}, picture ${picture ? `${picture.width}x${picture.height} at ${picture.fps} a second, ${picture.duration.toFixed(3)} s` : "none"}, ${clips.length} clips, opens on ${selected ? `the clip ${selected}` : "no clip"}`,
      );
      if (!status) return;
      if (!status.missing) source = picture;
      stateRead = true;
      keepRemovedTrue();
      // The video preview is drawn for the picture before the clip is
      // shown, so showing it puts the playhead there. The Go side opens a
      // video on the clip chosen last, or else the first. Where the
      // playhead stood a moment before the app was closed is not kept: no
      // editor keeps it, and the start of the clip is a place that means
      // something.
      await tick();
      if (selected) await show(selected);
    } catch (err) {
      oops(errorText(err));
    } finally {
      stateRead = true;
      opened = true;
      tell(`opened, the playhead at ${time.toFixed(3)} s`);
    }
    // The window came with the video's state, placed and fitted by the
    // Go side.
    settled = true;
    tell("settled, the window is read");
  }

  // The video's state read again, and its picture once a file that was
  // missing is there again.
  async function load() {
    try {
      await refreshClips();
      if (!status) return;
      // A file that was missing as the workspace opened and is there now.
      const found = !source && !status.missing;
      if (found) {
        source = await api.source(path);
        // Its window is placed once its length is known.
        await refreshClips();
      }
      keepRemovedTrue();
    } catch (err) {
      oops(errorText(err));
    }
  }

  // Putting the playhead somewhere is a jump, not a drift, so the clip
  // timeline goes there too. A view moved by hand otherwise stays where it
  // was put, which is what the crosshair in the row below it is for.
  function seekTo(t: number, about?: About, wordStep = false) {
    player?.seek(t, about, wordStep);
    timeline?.fit(t);
  }

  // The playhead put or dragged on the range picker stands in the middle
  // of the clip timeline, which goes along with it over the whole video.
  // It moved the view only near its edge, a page at a time, issue #978.
  function seekFromPicker(t: number) {
    player?.seek(t);
    timeline?.toPlayhead(t);
  }

  // The chosen card, brought far enough into the list to be read. Walking
  // the list with the arrows otherwise chooses cards that are not on
  // screen, and the veil over each end means a card only just inside the
  // list is a card half faded away. A card walked to out of view turns
  // the page, the way the transcript does as the video plays: walked
  // down, it comes to the top, and walked up, to the foot. Brought just
  // into view, it went on standing at the foot as the walk went down,
  // found by Tim.
  function showChosen(step: 0 | 1 | -1 = 0) {
    const list = root?.querySelector<HTMLElement>(".pane .list");
    const card = list?.querySelector<HTMLElement>(".pick.current, li.next.current")?.closest("li");
    if (!list || !card) return;
    // The same veil the list fades its ends with, from the stylesheet.
    const veil = 16;
    const box = card.getBoundingClientRect();
    const view = list.getBoundingClientRect();
    const above = view.top + veil - box.top;
    const below = box.bottom - (view.bottom - veil);
    if (above <= 0.5 && below <= 0.5) return;
    if (step > 0 || (!step && above > 0)) list.scrollTop -= above;
    else list.scrollTop += below;
  }

  // seek is off for a clip chosen while the video plays, which carries on
  // where it is.
  // jump is off for a clip chosen by clicking one of its sentences, so the
  // sentences stay where they are rather than go to the clip's first.
  // step is the way the clip list was walked to it, see showChosen.
  // fit is off for a clip chosen by clicking one of its cards, whose view
  // is the card's, see the cards' onseek.
  async function select(key: string, seek = true, jump = true, step: 0 | 1 | -1 = 0, fit = true) {
    // A clip picked by a hand moves the list to it, and the hand leads
    // the list from then on, see lib/lead.ts.
    lead.hand();
    // The Go side keeps it, so the video's state says it and opening the
    // video again opens on the same clip.
    session.pick(key, (k) => api.chooseClip(path, k));
    await show(key, seek, jump, step, fit);
  }

  // A clip chosen, shown: by a hand, see select, or by the app, see the
  // move chose.
  async function show(key: string, seek = true, jump = true, step: 0 | 1 | -1 = 0, fit = true) {
    if (jump) chosenTimes++;
    const clip = clips.find((c) => c.key === key);
    // On the clip, at its start: picking a clip is a gesture about it.
    if (clip && seek) player?.seek(clip.start, "clip");
    // Picking a clip puts the clip timeline back on it, the same as the
    // crosshair in the row below, even when it is the clip that was already
    // selected and the timeline was moved by hand since.
    await tick();
    showChosen(step);
    if (fit) timeline?.fit();
  }

  // Removing a clip is one click, so putting it back is one click too, for
  // a few seconds. Every clip removed keeps its own row and its own
  // time, and removing another leaves them alone: there was one for the
  // whole list, and the second clip removed took the first one's way back
  // with it. The time is the row's own, see ClipList: it runs down along
  // the foot of the row, stands still under the pointer, and the row says
  // when it is over. It is the episode's time, see lib/removed.ts, so it
  // runs on while another episode is open and the rows are there again on
  // coming back. A list read again, after a search, a render or an undo,
  // leaves them as they are: it used to take every one of them away.
  let removed = $state<Record<string, Removed>>({});

  onMount(() => {
    removed = takeUp(path);
    return () => {
      setAside(path, $state.snapshot(removed));
      setAsideTold(path, $state.snapshot(told));
    };
  });

  // What the clip list is told about the clips removed: how much of its
  // time each has used, for the ones the plan still has removed. An undo
  // that put one back leaves it a clip again, not a row to put back.
  const removedRows = $derived(
    Object.fromEntries(
      clips.filter((c) => c.rejected && c.key in removed).map((c) => [c.key, spent(removed[c.key])]),
    ),
  );

  // The clips an undo or a redo has put back, or removed again, are no
  // longer waiting to be put back.
  function keepRemovedTrue() {
    const still = Object.entries(removed).filter(([k]) => clips.some((c) => c.key === k && c.rejected));
    if (still.length < Object.keys(removed).length) removed = Object.fromEntries(still);
  }

  function held(key: string, left: number) {
    if (!(key in removed)) return;
    removed = { ...removed, [key]: { ...removed[key], until: Date.now() + left * 1000 } };
  }

  function forget(key: string) {
    if (!(key in removed)) return;
    const { [key]: _, ...rest } = removed;
    removed = rest;
    closing = [...closing, key];
  }

  function closed(key: string) {
    closing = closing.filter((k) => k !== key);
  }

  // A clip stays chosen while there is one, unless a hand worked during
  // the search that found them, see AtWork in choose.go. Removing the chosen clip
  // chooses the next in the list, or the one before it when it was the
  // last, the way Finder and Mail move the selection on from what was
  // deleted. It used to leave nothing chosen and the clip timeline empty.
  // Found by Tim.
  async function removeClip(clip: ClipEntry) {
    // The Go side chooses the clip beside it, see choose.go, which the
    // state read after the remove says.
    const at = time;
    const chosen = selected === clip.key;
    // Whether the play is a play of the clip removed, read before the
    // remove, because the clip chosen instead leaves the playhead outside
    // it.
    const played = chosen && !paused && onClip;
    // The row is the removed clip's from the frame Remove is pressed, and
    // keeps its place while the Go side answers. It went in only after the
    // answer and a second read, and in between the list no longer showed
    // a clip removed that it did not know as one, so the row began to
    // fold and then sprang back open as the row to put it back, issue
    // #878. It is written again with the answer, in the same frame the
    // clip comes back removed, because a list read meanwhile drops a row
    // whose clip is not removed yet, see keepRemovedTrue.
    const row = (c: ClipEntry, then = ""): Removed => ({
      clip: c,
      until: removed[clip.key]?.until ?? Date.now() + newsShows * 1000,
      chosen,
      then,
      // Where the playhead goes back to when the clip is put back, only
      // when the remove moved it: paused, the clip chosen instead is shown
      // with the playhead on it, see chose.
      at: played || paused ? at : undefined,
    });
    removed = { ...removed, [clip.key]: row(clip) };
    try {
      const updated = await api.removeClip(path, clip.plan, clip.id, true);
      removed = { ...removed, [updated.key]: row(updated) };
      putClip(updated);
      await refreshClips();
      // A play of the clip removed goes on from the clip chosen instead,
      // which the hand asked for by removing the one it played. A play of
      // the video goes on where it is: Tim removed the clip he had
      // watched while the video played on past it, to go on watching, and
      // the play jumped to the next clip's start, issue #901.
      const then = chosen ? selected : "";
      if (then && played && !paused) {
        const next = clips.find((c) => c.key === then);
        if (next) player?.seek(next.start, "clip");
      }
      // The clip chosen in its place, now that the Go side has chosen it.
      if (updated.key in removed) removed = { ...removed, [updated.key]: row(updated, then) };
    } catch (err) {
      // Not removed after all, so the row is the clip's again.
      const { [clip.key]: _, ...rest } = removed;
      removed = rest;
      oops(errorText(err));
    }
  }

  // Putting a clip back takes back the remove and nothing more. The clip
  // chosen stays chosen and the play goes on where it is: putting back a
  // clip while another played used to choose the one put back and jump
  // the play to its start. Found by Tim. Only a clip that was the one
  // chosen when it was removed is chosen again, and only while the clip
  // its remove chose instead is still the one chosen, with the playhead
  // back where it was when it was removed, if the remove moved it. A play
  // of the video the remove left alone, the put back leaves alone too.
  async function putClipBack(key: string) {
    const was = removed[key];
    if (!was) return;
    const clip = was.clip;
    try {
      const updated = await api.removeClip(path, clip.plan, clip.id, false);
      putClip(updated);
      forget(key);
      // The Go side chooses it again when it was chosen as it was removed
      // and the clip chosen instead still is, see choose.go. Then the
      // playhead goes back where it was when it was removed.
      await refreshClips();
      const again = selected === updated.key;
      said(`clip list: put back ${updated.key}, ${again ? "chosen again as it was" : `the clip chosen stays ${selected || "none"}`}, ${paused ? "paused" : "playing"}`, {
        level: "info",
        video: path,
      });
      if (again && was.at !== undefined) player?.seek(was.at, "clip");
    } catch (err) {
      oops(errorText(err));
    }
  }

  // A gesture on the clip timeline let go of: an edge trimmed, a part taken
  // out or put back, a cut moved. The engine makes the change it showed
  // while the hand moved, and answers with the clip as it is now.
  async function reshape(clip: ClipEntry, g: Gesture, playhead: [number, number]) {
    try {
      const updated = await api.reshape(path, clip.plan, clip.id, g, playhead);
      putClip(updated);
    } catch (err) {
      oops(errorText(err));
    }
  }

  // Which frame of the video holds a moment, as the engine says, see
  // FrameTable. Null until it is read, and a moment is drawn where it is
  // meanwhile.
  let frames = $state.raw<FrameTable | null>(null);
  $effect(() => {
    const grid = source?.grid;
    if (!grid || !(grid.count > 0)) return;
    let gone = false;
    frameTable(path).then(
      (t) => {
        if (!gone) frames = t;
      },
      () => {},
    );
    return () => {
      gone = true;
    };
  });
  // Where the frame on the video preview begins, as its queue drew it, NaN
  // before the first. A mark, a thumbnail and the crop dragged belong to
  // the frame on screen, which is the playhead's own frame but at the end
  // of a clip played through, where the playhead stands past the last
  // frame and the picture shows the last. So that moment, and the playhead
  // only before there is a picture.
  let shownStart = $state(NaN);
  // The dress of that frame, as the Go side dressed it: which piece
  // holds it, and the keyframe on it, see FrameDress.
  let shownDress = $state.raw<FrameDress | null>(null);
  const shownMoment = $derived(Number.isFinite(shownStart) ? shownStart : time);
  // The thumbnail on the frame shown, told by the frame and never by how
  // far the playhead is from one, because the playhead is never quite
  // where it was put.
  const thumbHere = $derived.by(() => {
    if (!current) return null;
    const table = frames;
    if (!table) return null;
    const f = table.holding(shownMoment);
    return current.thumbnails?.find((t) => table.holding(t) === f) ?? null;
  });
  // Whether the short shows the frame on the video preview, which is where
  // a thumbnail or a keyframe can be. Told by the frame, as the engine
  // tells it, not by the playhead to the millisecond: a play of the clip
  // leaves the playhead on its end, past its last frame, and steps of a
  // frame leave it a hair short of a frame's start, where the clip's first
  // frame was on screen and the buttons said it was not in the short.
  // Found by Tim on #192.
  const inShort = $derived(!!current && !!shownDress?.in);

  // A thumbnail added, moved or removed, shown at once and saved straight
  // after. A from below nought adds, a to below nought removes.
  async function setThumbnail(clip: ClipEntry, from: number, to: number) {
    const ms = (t: number) => Math.round(t * 1000);
    const was = clip.thumbnails ?? [];
    const next = was.filter((t) => from < 0 || ms(t) !== ms(from));
    if (to >= 0) next.push(Math.round(to * 1000) / 1000);
    next.sort((a, b) => a - b);
    try {
      await session.edit(clip.key, (c) => ({ ...c, thumbnails: next }), () =>
        api.setThumbnail(path, clip.plan, clip.id, from, to),
      );
    } catch (err) {
      oops(errorText(err));
    }
  }

  // The keyframe on the frame shown, told by the frame, the way thumbHere
  // is. Plan row 3.26.
  const cropHere = $derived(current ? (shownDress?.mark ?? null) : null);

  // A keyframe added, moved or removed: the diamond or the circle shows at
  // once, and the crop it brings comes back with the clip. A from below
  // nought adds one at to with its crop at x, a circle where glide is
  // true, a to below nought removes the one at from, and one moved keeps
  // its kind.
  async function setCropMark(clip: ClipEntry, from: number, to: number, x: number, glide = false) {
    const ms = (t: number) => Math.round(t * 1000);
    const was = clip.cropMarks ?? [];
    const moving = was.find((m) => from >= 0 && ms(m.at) === ms(from));
    const next = was.filter((m) => m !== moving);
    if (to >= 0)
      next.push({
        at: Math.round(to * 1000) / 1000,
        x: moving?.x ?? x,
        turn: moving?.turn ?? shownDress?.turn ?? 0,
        glide: moving ? !!moving.glide : glide,
      });
    next.sort((a, b) => a.at - b.at);
    try {
      await session.edit(clip.key, (c) => ({ ...c, cropMarks: next }), () =>
        api.setCropMark(path, clip.plan, clip.id, from, to, x, glide),
      );
    } catch (err) {
      oops(errorText(err));
    }
  }

  // A diamond made a circle, or a circle a diamond: the mark changes at
  // once, and the crop it brings comes back with the clip.
  async function setCropGlide(clip: ClipEntry, at: number, glide: boolean) {
    const ms = (t: number) => Math.round(t * 1000);
    const next = (clip.cropMarks ?? []).map((m) => (ms(m.at) === ms(at) ? { ...m, glide } : m));
    try {
      await session.edit(clip.key, (c) => ({ ...c, cropMarks: next }), () =>
        api.setCropGlide(path, clip.plan, clip.id, at, glide),
      );
    } catch (err) {
      oops(errorText(err));
    }
  }

  // The two keyframe buttons, S and G: a keyframe on the frame under the
  // playhead, with the crop where it stands there now, a switch keyframe,
  // a diamond the crop switches on, for S and a glide keyframe, a circle,
  // for G, which the crop glides to from a
  // circle before. On a keyframe of
  // the button's own kind it is removed, so what one click adds one click
  // takes away, and on one of the other kind it becomes the button's.
  // Tim chose the two buttons from mockups on #750.
  function toggleCropMark(glide: boolean) {
    if (!current || renderingCurrent) return;
    if (cropHere !== null) {
      if (!!cropHere.glide === glide) void setCropMark(current, cropHere.at, -1, -1);
      else void setCropGlide(current, cropHere.at, glide);
      return;
    }
    const left = player?.cropLeftNow();
    if (!inShort || left === null || left === undefined) return;
    // The start of the frame, the moment a mark is kept at.
    const at = frames ? frames.startOf(shownMoment) : shownMoment;
    void setCropMark(current, -1, at, Math.round(left), glide);
  }

  // The button and T: the frame under the playhead becomes a thumbnail, or
  // stops being one, so what one click adds one click takes away.
  function toggleThumbnail() {
    if (!current || renderingCurrent) return;
    if (thumbHere !== null) {
      void setThumbnail(current, thumbHere, -1);
    } else if (inShort) {
      // The engine puts it on the frame, see SetThumbnail.
      void setThumbnail(current, -1, shownMoment);
    }
  }

  // I and O make a clip at the playhead, the way In and Out mark a clip in
  // every video editor: I starts it with the sentence the playhead stands
  // in, O ends it there, for a moment noticed once it has passed. It is a
  // job like a search, and any number can be on their way at once, beside
  // a search too. Its card is in the list from the moment it is asked for,
  // see lib/arriving.ts, and the clip is chosen when it is written, by the
  // rule a search's first clip is: unless another has been chosen since,
  // or the video plays.
  //
  // Everything the press changes shows in the frame it lands in: the key's
  // button wears the beam at once, and the clip on its way is chosen, so
  // its card is brought into view with the beam on it and its frame is on
  // the clip timeline, where the Go side guesses it lies, and its edges
  // slide to where they belong as they are known, see making. Its card has the key
  // of the clip it becomes, so when it is written the clip chosen is the
  // same clip. Any number can be asked for at once, so the buttons never
  // wait.
  const makingIn = $derived(jobs.isStarting(path, "clips", "in") || handRunning.some((j) => !j.backward));
  const makingOut = $derived(jobs.isStarting(path, "clips", "out") || handRunning.some((j) => !!j.backward));
  async function makeClip(backward: boolean) {
    if (duration <= 0) return;
    try {
      const at = time;
      // Its card is chosen by the Go side as it queues the clip, and stays
      // chosen as the clip it becomes, see makeClip in search.go. The next
      // state brings the choice, and the session shows it the way it shows
      // every clip the app chose, see chose below. A clip refused chooses
      // nothing, and why is said in a toast, which the Go side tells as it
      // fails, see notice.go.
      await session.start("clips", () => api.makeClip(path, at, backward), backward ? "out" : "in");
    } catch (err) {
      oops(errorText(err));
    }
  }
  // The clip on its way that is chosen, drawn on the clip timeline the way
  // a clip is: its frame, fitted, which cannot be edited until it is
  // written. It is drawn where the Go side says it lies, guessed from the
  // playhead until its sentences are known, see ClipRequest.guess, and
  // then on its pieces, and the clip timeline slides its edges there.
  const making = $derived.by((): ClipEntry | null => {
    const a = onTheWay.find((x) => x.key === selected);
    if (!a) return null;
    return { key: a.key, segments: a.span.map(([start, end]) => ({ start, end })) } as unknown as ClipEntry;
  });
  // Whether the playhead stands in a clip or a clip on its way, where I
  // and O make none. Where the clips are the Go side says in the video's
  // state, see engine.Marking.
  const inClip = $derived(!!session.marking?.taken.some(([a, b]) => time >= a && time <= b));
  // Where I or O would make no clip, because nothing is said after the
  // playhead or before it, they are not offered, so a card that can only
  // fail is never made, found by Tim on #456. Where that is, the Go side
  // says in the video's state, see engine.MarkingOf.
  const noIn = $derived(!!session.marking && !(time < session.marking.inBefore));
  const noOut = $derived(!!session.marking && !(time >= session.marking.outFrom));
  // A clip made with I or O is made around the playhead, so the playhead
  // is on it from the state that chooses it, whether that state holds its
  // card or the clip written, and it is never dimmed, issue #781: chose
  // puts it there as the app chooses it, and the Go side says which clip
  // that is, see MadeView in cmd/framefairy-app/videostate.go. Once the
  // clip is written the playhead stays on it, placed among its pieces.
  //
  // Paused, the playhead goes where the Go side says, the start of its
  // pieces once they are known, so the picture is of the clip being made,
  // and not to a start guessed first, issue #1088. Only while it is where
  // the app put it and no hand holds it: a hand that pressed the playhead
  // while the card waited had it pulled out from under it, Tim's report
  // of 9 November, issue #767.
  //
  // Its card is brought into view after it has slid open and the list has
  // moved it, 200 ms and 180 ms in ClipList.svelte, again whenever it
  // moves in the list, and once more as it is written. An edit of the
  // clip written changes neither, so a hand at work elsewhere in the list
  // is not pulled back to it. Brought into view in the frame it was asked for,
  // the card was still sliding open, at no height, and came to rest half
  // under the foot of the list.
  let followedTo = NaN;
  const madeWritten = $derived(!!session.made && current?.key === session.made.key);
  $effect(() => {
    const m = session.made;
    if (!m || m.key !== selected) return;
    const written = madeWritten;
    untrack(() => {
      if (written) player?.claim(m.key, true);
      const ours = !handHolds && Math.abs(time - followedTo) < 0.05;
      if (m.at !== undefined && paused && ours && Math.abs(time - m.at) > 0.05) {
        // The seek is a gesture about a clip the video preview may not
        // have yet, so the playhead is put on it after.
        player?.seek(m.at);
        player?.claim(m.key);
        followedTo = m.at;
      }
    });
    afterRest(showChosen, 240);
  });

  // Whether a hand holds the playhead, on the clip timeline or the range
  // picker, which the video preview is told so it shows each place alone.
  let handHolds = false;
  function holdPlayhead(held: boolean) {
    handHolds = held;
    player?.hold(held);
  }

  function inOutKey(event: KeyboardEvent) {
    const out = event.key === "o" || event.key === "O";
    if (!out && event.key !== "i" && event.key !== "I") return;
    if (!workspaceKey(event, root)) return;
    if (inClip || (out ? noOut : noIn)) return;
    event.preventDefault();
    void makeClip(out);
  }

  // L switches loop on and off, the loop button's key, the way T is the
  // thumbnail's and I and O make a clip.
  function loopKey(event: KeyboardEvent) {
    if (event.key !== "l" && event.key !== "L") return;
    if (!workspaceKey(event, root)) return;
    if (!current) return;
    event.preventDefault();
    looping = !looping;
  }

  function rotateKey(event: KeyboardEvent) {
    if (event.key !== "r" && event.key !== "R") return;
    if (!workspaceKey(event, root)) return;
    if (!current) return;
    event.preventDefault();
    void rotatePart();
  }

  // S puts a switch keyframe, which the crop switches on, on the frame
  // under the playhead, and G a glide keyframe, which it glides into, or
  // each removes the one of its kind there, the keys of the two keyframe
  // buttons, the way T is the thumbnail's. S for switch and G for glide,
  // the words the buttons say. K was the switch keyframe's key while it
  // was the only keyframe, and C while keyframes were called crop marks.
  // Tim asked for S on #778: with two kinds, K says neither.
  function cropMarkKey(event: KeyboardEvent) {
    const key = event.key.toLowerCase();
    if (key !== "s" && key !== "g") return;
    if (!workspaceKey(event, root)) return;
    if (!current) return;
    event.preventDefault();
    toggleCropMark(key === "g");
  }

  // Each number key puts the playhead that many tenths into the chosen
  // clip, the way the number keys do in a video on YouTube: 0 at its
  // start, 5 half way, 9 at 90 %. Where that is, the engine says, of the
  // clip as it plays, so a key never lands in a cut, see engine.ShareTime.
  // The jump is about the clip, so a playhead on the video comes onto it,
  // and a play goes on from there. Read from event.key, so the number pad
  // and the top row are the same, and shift is let through for the
  // keyboards whose digits need it, French and Belgian. On the others
  // shift and a digit is a sign, which is no digit. A key pressed before
  // the answer to the one before is the one that counts. Issue #539.
  const shares = new Newest();

  async function percentKey(event: KeyboardEvent) {
    if (!/^[0-9]$/.test(event.key)) return;
    if (!workspaceKey(event, root, true)) return;
    const clip = current;
    if (!clip) return;
    event.preventDefault();
    const n = Number(event.key);
    const ticket = shares.send();
    try {
      const at = await api.shareOfClip(path, clip.plan, clip.id, n / 10);
      if (!shares.keep(ticket) || current?.key !== clip.key) return;
      seekTo(at, "clip");
      said(`keys: ${n} put the playhead at ${n * 10} % of the clip`);
    } catch (err) {
      shares.keep(ticket);
      oops(errorText(err));
    }
  }

  function thumbnailKey(event: KeyboardEvent) {
    if (event.key !== "t" && event.key !== "T") return;
    if (!workspaceKey(event, root)) return;
    if (!current) return;
    event.preventDefault();
    toggleThumbnail();
  }

  // The edits of the caption box are sent one after another, each once
  // the one before it is answered, and each the way every edit of a clip
  // is, see EpisodeSession.edit, so one with no answer is let go of and
  // the clip as the hand left it is laid over the states that come
  // meanwhile. A word is named by its key,
  // and an edit can give the words after it other keys, which its answer
  // says, see WordAnswer. An edit of the same clip waiting its turn has
  // its key renamed by those, so it names the word it was made on, and
  // one whose word the edit took out is not sent. Sent at once, two edits
  // could reach the Go side in either order, and the later named its word
  // by a key the earlier had moved.
  let wordLine: Promise<unknown> = Promise.resolve();
  const waiting = new Set<{ clip: string; key: string }>();
  // The answer to the last edit, whose captions are the clip's own once
  // the clip is put, see the captions below.
  let answered: WordAnswer | null = null;

  function inLine(clip: ClipEntry, send: () => Promise<ClipEntry>, gone = () => false): Promise<void> {
    const done = wordLine.then(() => (gone() ? undefined : session.edit(clip.key, (c) => c, send)));
    wordLine = done.catch(() => {});
    return done.catch((err) => {
      oops(errorText(err));
      throw err;
    });
  }

  function editWord(clip: ClipEntry, key: string, send: (key: string) => Promise<WordAnswer>): Promise<void> {
    const edit = { clip: clip.key, key };
    waiting.add(edit);
    return inLine(
      clip,
      async () => {
        const answer = await send(edit.key);
        const moved = answer.captions?.moved ?? {};
        for (const e of waiting) if (e.clip === answer.clip.key && e.key in moved) e.key = moved[e.key];
        answered = answer;
        return answer.clip;
      },
      () => {
        waiting.delete(edit);
        return !edit.key;
      },
    ).finally(() => waiting.delete(edit));
  }

  const setWord = (clip: ClipEntry, key: string, typed: string) =>
    editWord(clip, key, (key) => api.setWord(path, clip.plan, clip.id, key, typed));
  const removeWord = (clip: ClipEntry, key: string) => editWord(clip, key, (key) => api.removeWord(path, clip.plan, clip.id, key));
  // A caption removed whole is removed from this clip alone, so only this
  // clip changes. It waits its turn with the words.
  const removeCaption = (clip: ClipEntry, first: number) => inLine(clip, () => api.removeCaption(path, clip.plan, clip.id, first));

  // onTheClip saves a change made in the video preview on the clip it was
  // made on, as it is now, whichever clip is chosen by then. A clip that
  // is gone takes nothing.
  function onTheClip(key: string, save: (clip: ClipEntry) => Promise<void>): Promise<void> {
    const clip = clips.find((c) => c.key === key);
    return clip ? save(clip) : Promise.resolve();
  }

  // A click on the arrow in the crop frame's corner, which the Go side
  // carries out and answers with the clip as it is now.
  async function cropCorner(call: () => Promise<ClipEntry>) {
    try {
      putClip(await call());
    } catch (err) {
      oops(errorText(err));
    }
  }

  async function setCrop(clip: ClipEntry, at: number, left: number) {
    try {
      const updated = await api.setCrop(path, clip.plan, clip.id, at, left);
      putClip(updated);
    } catch (err) {
      oops(errorText(err));
    }
  }

  // The face and the size of the captions belong to the whole clip set, so
  // this is the one place they are set, right next to the clip.
  async function setCaptionStyle(font: string, size: number) {
    if (!current) return;
    try {
      await api.setCaptionStyle(path, current.plan, font, size);
      await refreshClips();
    } catch (err) {
      oops(errorText(err));
    }
  }

  // The captions of the selected clip, as the render will draw them. Every
  // edit replaces the clip, so this follows along by itself.
  let captions = $state.raw<CaptionsView | null>(null);
  // The clip the captions above are of. Until a clip just chosen has its
  // own, the video preview draws none rather than the last clip's at the
  // new clip's moments.
  let captionsOf = $state<string | null>(null);

  // The clips on the cards, in the order the clip list shows them, with
  // the chosen clip and the card under the pointer: the video preview
  // reads the frame each opens on, dressed with its captions, so a card
  // clicked puts up its clip at once, see Player.ahead. The Go side
  // reads the likeliest to be clicked first, see engine.CardsInOrder. A
  // clip a search finds or Mark In makes joins them as it comes. On a
  // video of hours a card clicked for the first time took half a second,
  // issue #383, and Tim asked for every clip to be ready.
  // The words either side of the playhead the clip timeline asked to be
  // read ahead last, which go first.
  let wordsAhead: number[] = [];
  function readAhead(times = wordsAhead) {
    wordsAhead = times;
    untrack(() => {
      // Asleep, the video preview has no frames to read them into.
      // Woken, it reads them again.
      if (!player || !ready || away) return;
      const cards = shown.filter((c) => !c.rejected);
      const chosen = cards.findIndex((c) => c.key === current?.key);
      const hover = cards.findIndex((c) => c.key === hovered);
      player.ahead(times, cards, chosen, hover);
    });
  }
  // Settles once what the video preview reads ahead is in, for the walks,
  // which wait on it rather than on the clock.
  async function rested(): Promise<void> {
    await player?.rested();
  }
  onMount(() => {
    const me = { rested, front: () => !!root?.closest(".workspace.front"), awake: () => !away };
    made.push(me);
    return () => {
      const at = made.indexOf(me);
      if (at >= 0) made.splice(at, 1);
    };
  });

  // Read again as the cards change, and as the pointer comes to one: the
  // card under it is the likeliest to be clicked. And as the workspace
  // wakes: its video preview opens with frames of its own, which have
  // none of the cards', found by the review of #385.
  $effect(() => {
    void [hovered, shown, current, ready, away];
    readAhead();
  });

  // Whether the workspace has the episode on it: the window on the range
  // picker, a picture on the canvas, the clip timeline drawn and the
  // captions of the clip it opened on. Opening another episode keeps the
  // workspace before it on screen until then, and the two change places in
  // one frame, see App.svelte. It was built in front of the person, empty
  // first and then a part at a time as each answer came in, and Tim saw
  // the workspace flicker every time he picked an episode.
  let settled = $state(false);
  let pictured = $state(false);
  let drawn = $state(false);
  const ready = $derived(
    settled && (!source || (pictured && drawn && (!current || !!captions))),
  );
  let toldReady = false;
  $effect(() => {
    if (!ready || toldReady) return;
    toldReady = true;
    tell("ready, its video is on it");
    untrack(() => onready?.());
  });
  // A workspace slow to be ready says what it still waits for.
  onMount(() => {
    const timers = [3, 10].map((after) =>
      setTimeout(() => {
        if (toldReady) return;
        tell(
          `not ready ${after} s after it was made: ${[
            settled ? "" : "the window is not read yet",
            !source ? "" : pictured ? "" : "no picture on the video preview",
            !source || drawn ? "" : "the clip timeline is not drawn",
            !source || !current || captions ? "" : "the clip's captions are not read",
          ]
            .filter(Boolean)
            .join(", ")}${away ? ", asleep" : ""}${toasts.text(where()) ? `, problem: ${toasts.text(where())}` : ""}`,
        );
      }, after * 1000),
    );
    return () => timers.forEach(clearTimeout);
  });
  // What went wrong here is a toast about this video, issue #327. It
  // lies over the workspace and moves nothing, where it was once a line
  // over the workspace that pushed it down. Each time is a toast of its
  // own, and it is told to the log with what the workspace was doing.
  const where = () => `video:${path}`;
  function oops(text: string) {
    tell(`problem: ${text}`);
    toasts.say(where(), text, { video: path });
  }
  onMount(() => () => toasts.clear(where()));
  // A workspace kept while another episode is in front is asleep, see
  // App.svelte: its video preview lets go of everything it holds, so an
  // episode left while it plays goes quiet the moment another is picked,
  // and it reads nothing from the Go side by itself. Waking, it reads the
  // episode again in the background, behind what it already shows, for
  // whatever changed while it slept, a setting among them.
  let slept = false;
  $effect(() => {
    tell(away ? "asleep" : "awake");
  });
  $effect(() => {
    if (away) {
      slept = true;
      return;
    }
    if (!slept) return;
    slept = false;
    untrack(() => {
      void load();
      readSettings();
    });
  });

  // The captions as the engine has them while a caption edge is dragged on
  // the clip timeline. The caption box in the video preview follows it on
  // the way, so what is seen while dragging is what will be saved.
  let captionShape = $state<{ cues: NonNullable<CaptionsView["captions"]>; track?: string } | null>(null);
  // A colour being picked is drawn in the video preview while it is picked,
  // and saved when the hand lets go of it.
  let colourDraft = $state<{
    primary?: string;
    box?: string;
    highlight?: string;
    highlightOn?: boolean;
    textOn?: boolean;
    boxOn?: boolean;
  } | null>(null);
  // The captions the draft was made against. The draft is let go of when
  // they come back changed, so the caption box never flashes back to the
  // colour it had while the saved colour is on its way.
  let colourHeld: CaptionsView | null = null;
  // Watched, not only read: the draft is let go of once the saving is over
  // and the captions have come back. Read without being watched, the draft
  // outlived the save, and the next colour drawn was let go of instead, the
  // moment it was drawn, because the captions it was held against were the
  // ones from before the save. The colour field drew again with every
  // movement and hid it. A pick from the video preview draws once per
  // colour, and showed nothing.
  let colourSaving = $state(false);
  $effect(() => {
    if (colourDraft && !colourSaving && captions !== colourHeld) colourDraft = null;
  });
  // The clip as a drag on the clip timeline is shaping it: its pieces and
  // the captions the engine made for them. The video preview shows that
  // clip while the hand moves, the same one the timeline shows.
  let reshaped = $state<{
    cues: NonNullable<CaptionsView["captions"]>;
    pieces: NonNullable<CaptionsView["pieces"]>;
    track?: string;
    playhead?: number;
    framing?: Framing;
  } | null>(null);
  // The crop of the clip under the hand is the engine's answer, the same
  // the clip will have once the hand lets go: the pieces with their
  // framing, the keyframes an edge carries and how the crop runs, see
  // Framing.
  const shownClip = $derived.by(() => {
    if (!current || !reshaped?.framing) return current;
    const f = reshaped.framing;
    return {
      ...current,
      segments: f.segments,
      cropMarks: f.cropMarks,
      cropLefts: f.cropLefts,
      framing: f.name,
      glides: f.glides,
      places: f.places,
    };
  });
  const shownCaptions = $derived.by(() => {
    if (!captions) return captions;
    let view = captions;
    if (reshaped) view = { ...view, captions: reshaped.cues, track: reshaped.track, pieces: reshaped.pieces };
    if (captionShape) view = { ...view, captions: captionShape.cues, track: captionShape.track };
    if (colourDraft) {
      view = {
        ...view,
        style: {
          ...view.style,
          primary: colourDraft.primary ?? view.style.primary,
          box: colourDraft.box ?? view.style.box,
          highlightColour: colourDraft.highlight ?? view.style.highlightColour,
          highlight: colourDraft.highlightOn ?? view.style.highlight,
          text: colourDraft.textOn ?? view.style.text,
          boxOn: colourDraft.boxOn ?? view.style.boxOn,
        },
      };
    }
    return view;
  });
  // The colours and switches being drafted, as the video preview asks the
  // Go side to draw them, see lib/frames/captions.ts. Only what is being
  // changed: the rest is drawn as it is saved.
  const captionDrafts = $derived.by(() => {
    const d = colourDraft;
    const out: Record<string, string> = {};
    if (!d) return out;
    for (const [name, css] of [
      ["text", d.primary],
      ["box", d.box],
      ["highlight", d.highlight],
    ] as const) {
      if (css === undefined) continue;
      const c = splitColour(css);
      out[name] = c.hex;
      out[`${name}Opacity`] = String(c.alpha);
    }
    for (const [name, on] of [
      ["textOn", d.textOn],
      ["boxOn", d.boxOn],
      ["highlightOn", d.highlightOn],
    ] as const) {
      if (on !== undefined) out[name] = on ? "1" : "0";
    }
    return out;
  });
  // The colours as the controls show them.
  const textSplit = $derived(splitColour(shownCaptions?.style.primary ?? ""));
  const textColour = $derived(textSplit.hex);
  const textOpacity = $derived(Math.round(textSplit.alpha * 100));
  const boxColour = $derived(splitColour(shownCaptions?.style.box ?? "rgba(0, 0, 0, 0.5)"));
  const boxOpacity = $derived(Math.round(boxColour.alpha * 100));

  const highlightSplit = $derived(splitColour(shownCaptions?.style.highlightColour ?? ""));
  const highlightColour = $derived(highlightSplit.hex);
  const highlightOpacity = $derived(Math.round(highlightSplit.alpha * 100));

  // Whether the word being spoken sits on its pill and bounces. Off, the
  // captions are the box and the words.
  const highlightOn = $derived(shownCaptions?.style.highlight ?? true);
  // Whether captions are burned in at all, and whether the box is drawn
  // behind them. Off, nothing of the captions renders, and a short can be
  // made without any.
  const textOn = $derived(shownCaptions?.style.text ?? true);
  const boxOn = $derived(shownCaptions?.style.boxOn ?? true);
  // What the column shows for the box and the highlight. With the text off
  // nothing of the captions is drawn, so they read as off too, the way the
  // video preview shows them. Each keeps its own setting underneath, and
  // turning the text on again brings them back as they were.
  const boxShown = $derived(textOn && boxOn);
  const highlightShown = $derived(textOn && highlightOn);

  // A click on Box or Highlight. With the text off it says the captions are
  // wanted, with this part of them, so both come on.
  async function flipPart(which: "box" | "highlight", on: boolean) {
    if (!textOn) {
      await setCaptionSwitch("text", true);
      if (!on) await setCaptionSwitch(which, true);
      return;
    }
    await setCaptionSwitch(which, !on);
  }

  function drawColour(part: {
    primary?: string;
    box?: string;
    highlight?: string;
    highlightOn?: boolean;
    textOn?: boolean;
    boxOn?: boolean;
  }) {
    if (!colourDraft) colourHeld = captions;
    colourDraft = { ...colourDraft, ...part };
  }

  // A colour that was only being looked at, a pick from the video preview
  // that was left, goes back to what is saved.
  function dropColourDraft() {
    if (!colourSaving) colourDraft = null;
  }

  // A colour picker asking the video preview for a colour.
  function sampleColour(over: (hex: string | null) => void, done: (hex: string | null) => void) {
    if (!player) return done(null);
    player.sampleColour(over, done);
  }

  // A colour and how much of it is seen, for the text and for the box, the
  // share as a percentage. An empty colour is left as it is.
  async function setCaptionColours(
    text: string,
    textShare: number,
    box: string,
    boxShare: number,
    highlight = "",
    highlightShare = 100,
  ) {
    if (!current) return;
    colourSaving = true;
    try {
      await api.setCaptionColours(
        path,
        current.plan,
        text,
        textShare / 100,
        box,
        boxShare / 100,
        highlight,
        highlightShare / 100,
      );
      await refreshClips();
    } catch (err) {
      oops(errorText(err));
      colourDraft = null;
    } finally {
      colourSaving = false;
    }
  }

  // A switch of the captions column on or off, shown at once and saved
  // straight after: the text, the box, or the highlight.
  async function setCaptionSwitch(which: CaptionSwitch, on: boolean) {
    if (!current) return;
    drawColour(which === "text" ? { textOn: on } : which === "box" ? { boxOn: on } : { highlightOn: on });
    colourSaving = true;
    try {
      await api.setCaptionSwitch(path, current.plan, which, on);
      await refreshClips();
    } catch (err) {
      oops(errorText(err));
      colourDraft = null;
    } finally {
      colourSaving = false;
    }
  }

  // The text's colour or how much of it is seen, and the same for the box.
  // Choosing either while it is off says it is wanted, so it comes back on
  // with it, the way the highlight does below.
  async function setTextColour(colour: string, share: number) {
    if (captions?.style.text === false) await setCaptionSwitch("text", true);
    await setCaptionColours(colour, share, "", boxOpacity);
  }
  async function setBoxColour(colour: string, share: number) {
    if (captions?.style.text === false) await setCaptionSwitch("text", true);
    if (captions?.style.boxOn === false) await setCaptionSwitch("box", true);
    await setCaptionColours("", textOpacity, colour, share);
  }

  // The pill's colour or how much of it is seen. Choosing either while the
  // highlight is off says the pill is wanted, so it comes back on with it.
  async function setHighlightColour(colour: string, share: number) {
    if (captions?.style.text === false) await setCaptionSwitch("text", true);
    if (captions?.style.highlight === false) await setCaptionSwitch("highlight", true);
    await setCaptionColours("", textOpacity, "", boxOpacity, colour, share);
  }

  // When a caption appears or goes, moved where the words are a little off
  // from what is heard. It answers whether it was saved, so the timeline
  // knows to keep the edge where it was let go until the captions come back.
  async function setCaptionTime(
    clip: ClipEntry,
    word: number,
    edge: "start" | "end",
    at: number,
    toWords: boolean,
  ): Promise<boolean> {
    try {
      const updated = await api.setCaptionTime(path, clip.plan, clip.id, word, edge, at, toWords);
      putClip(updated);
      return true;
    } catch (err) {
      oops(errorText(err));
      return false;
    }
  }

  // The words the caption lights up, put back on the episode's clock.
  //
  // This is the list shift and an arrow key walk, and it is not the list
  // of words the transcript holds. A correction that reads as two words
  // is two words in the caption and one in the transcript, so a word
  // added by hand stood in no list the timeline had and the keys stepped
  // straight past it. A word a cut takes out is the other way round: in
  // the transcript, never in the caption, and landing on it lit nothing.
  //
  // Reading the caption is what makes both right at once, and it will go
  // on being right, because it is the same list either way: whatever
  // lights up is what these keys walk.
  //
  // And each word is where the picture lights it, by the frames the engine
  // reads it lit on, see WordFrame. A caption's times are on the clip's
  // clock, and a piece of the short starts on the frame nearest its
  // start, so a word walked to by its own time was now and then not lit
  // yet on the frame the walk landed on, while the keyboard's frame was
  // already round it. A word lit on no frame is not walked to. By the
  // words' own times only until the frames are known.
  const lit = $derived.by(() => {
    if (!current?.segments?.length || !captions?.captions?.length) return [];
    const frames = framedTrack ? (wordFrames?.frames ?? null) : null;
    const out: LitWord[] = [];
    for (const [i, cue] of captions.captions.entries()) {
      let k = 0;
      for (const line of cue.lines) {
        for (const word of line.words) {
          const f = frames?.[i]?.[k++];
          if (f && f.from < 0) continue;
          out.push({
            start: f ? f.from : (word.at ?? 0),
            end: f ? f.to : (word.until ?? 0),
            land: f ? f.land : (word.land ?? -1),
            since: f ? f.since : (word.since ?? -1),
            text: word.text,
            framed: !!f,
            cue: i,
          });
        }
      }
    }
    return out;
  });
  // Where libass puts each word of the captions shown and when the picture
  // lights it, see WordFrame, asked for once for each track: what the hand
  // drafts moves no word but for the height, and the height is the caption
  // box's own. A drag of an edge makes new captions on every step, so an
  // ask the captions moved on from is called off, and the Go side stops
  // measuring for it. The video preview places the words of the caption
  // box by them, and lit walks by them.
  //
  // Nothing is asked while the hand still shapes the clip or a caption on
  // the clip timeline: nobody walks or types into captions that change on
  // every step, and the captions the hand leaves are asked for once it
  // has let go and they are saved. Asked on every step, they held a
  // connection to the Go side beside the video preview's three layers,
  // and on a busy machine the answers to the drag queued behind them, so
  // an edge taken again while the drag before it saved stood still.
  //
  // It is asked once for a track. The captions come again from the Go
  // side whenever anything of the video changes, a key pressed in a word
  // included, as a new object with the same track, and the ask that went
  // with the object was called off and made again each time. On a busy
  // machine the answer then never came while a word was typed, and the
  // caption box drew the words itself rather than where libass puts them.
  let wordFrames = $state<{ key: string; frames: WordFrame[][] | null } | null>(null);
  const wordTrack = $derived(reshaped || captionShape ? undefined : shownCaptions?.track);
  $effect(() => {
    const track = wordTrack;
    const key = track ? `${path}\n${track}` : "";
    if (!key || untrack(() => wordFrames?.key) === key) return;
    const off = new AbortController();
    void wordFramesOf(path, track!, off.signal, (text, video) => said(text, { level: "warn", video }))
      .then((frames) => {
        if (!off.signal.aborted) wordFrames = { key, frames };
      })
      // An ask that broke off is an answer with no frames too, so the words
      // are walked by their own times and a clip walked to lands on its
      // word, rather than waiting on an answer that is not coming.
      .catch((e) => {
        if (off.signal.aborted) return;
        said(`captions: where the words stand did not come, ${errorText(e)}`, { level: "warn", video: path });
        wordFrames = { key, frames: null };
      });
    return () => off.abort();
  });
  // The track of the captions on hand once the engine has answered where
  // the picture lights their words, whether it said or not, and the same
  // once it said, and until then nothing.
  const answeredTrack = $derived(
    captions?.track && wordFrames?.key === `${path}\n${captions.track}` ? captions.track : undefined,
  );
  const framedTrack = $derived(answeredTrack && wordFrames?.frames ? answeredTrack : undefined);
  let fonts = $state<CaptionFont[]>([]);
  // The fonts as Pages offers them, a list of families and a list of the
  // styles of the one picked, and the face the captions are in now.
  const fontFamilies = $derived(families(fonts));
  const captionFace = $derived(fonts.find((f) => f.name === captions?.style.font));
  const captionFamily = $derived(
    fontFamilies.find((f) => f.name === (captionFace?.family || captionFace?.name)),
  );
  const captionStyles = $derived(captionFamily ? styleNames(captionFamily) : new Map<string, string>());

  // Where the captions sit, for every clip of every episode. Dragging the
  // box in the video preview is the same thing as typing the number in the
  // settings column, and both stay for the next video.
  let captionY = $state(0);
  // How the captions start out, and the heights they may sit at, as the Go
  // side has them, see engine.CaptionStart.
  let start = $state<CaptionStart | null>(null);
  // What the mark at the head of the captions group offers, as the Go side
  // says, see CaptionsHead: it decides whether the captions differ from how
  // they start out, and keeps the way back. Asked again whenever the
  // captions or their height change, an undo included, and at every step
  // of a drag of the captions, with the height under the hand.
  let head = $state<CaptionsHead | null>(null);
  let headAsked = 0;
  $effect(() => {
    void captions;
    const y = captionY;
    const plan = current?.plan;
    const asked = ++headAsked;
    if (!plan) {
      head = null;
      return;
    }
    void api.captionsHead(path, plan, y).then(
      (h) => {
        if (asked === headAsked) head = h;
      },
      () => {},
    );
  });

  // A click on the mark: everything about the captions back to how it
  // starts out, or back to how it was, in one step of undo each.
  async function captionsHeadClick(put: (path: string, plan: string) => Promise<void>) {
    if (!current) return;
    try {
      await put(path, current.plan);
      await refreshClips();
      // The height is kept in the settings, so it is read back from there.
      const settings = await api.getSettings();
      captionY = settings.captionY || (start?.y ?? captionY);
    } catch (err) {
      oops(errorText(err));
    }
  }

  async function setCaptionsHeight(y: number) {
    const was = captionY;
    captionY = nearestHeight(start?.heights ?? [], y);
    try {
      await api.setCaptionsHeight(path, captionY);
      // The clips come again, so the captions of the one on screen are read
      // again with them.
      await refreshClips();
    } catch (err) {
      captionY = was;
      oops(errorText(err));
    }
  }

  // R and the Rotate button: the part of the clip between two cuts that
  // the playhead stands in turns a quarter to the left, the way Preview's
  // Rotate Left does, for a phone that was turned while it recorded. It
  // turns in the video preview in the frame it is pressed in, as the Go
  // side said the part would turn, session.turns, worked out by the
  // engine's own rule, and the clip the engine answers with takes its
  // place. Plan row 3.25.
  async function rotatePart() {
    if (!current || renderingCurrent || !inShort) return;
    const clip = current;
    const at = time;
    const i = shownDress?.in ? shownDress.piece : -1;
    const turns = session.turns;
    const turn = i >= 0 && turns.clip === clip.key ? turns.parts.find((t) => t.part === clip.segments[i].part) : undefined;
    const shown = (c: ClipEntry): ClipEntry =>
      turn
        ? { ...c, rotations: turn.rotations, segments: turn.segments, cropMarks: turn.cropMarks, cropLefts: turn.cropLefts, framing: turn.name, glides: turn.glides }
        : c;
    try {
      await session.edit(clip.key, shown, async () => {
        const { clip: answer, turns } = await api.rotatePart(path, clip.plan, clip.id, at);
        session.takeTurns(turns, answer.rev ?? 0);
        return answer;
      });
    } catch (err) {
      oops(errorText(err));
    }
  }

  // A number of the search typed: how many clips, the shortest or the
  // longest. The numbers live in the workspace, next to the episode they
  // are about, and are kept the moment they change, like everything else
  // in the workspace, and the next episode opens with them. The Go side
  // holds each to what it may be, see SetSearch, and answers with the
  // state, whose window says what it made of them. A target cleared
  // follows the window again, and shows its suggestion.
  function typedIn(field: "target" | "min" | "max", e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const entry = input.value.trim();
    const number = Number(entry);
    const target = field === "target" ? (entry === "" ? 0 : Math.max(Math.round(number) || 1, 1)) : typed;
    const shortest = field === "min" && entry !== "" ? number : min;
    const longest = field === "max" && entry !== "" ? number : max;
    const kept = api.setSearch(path, target, shortest, longest, field).then((state) => {
      session.take(state);
      const w = state.window;
      if (w) input.value = String(field === "target" ? w.count : field === "min" ? w.shortest : w.longest);
    });
    numbersOnTheirWay = kept.catch(() => undefined);
    kept.catch((err) => oops(errorText(err)));
  }

  // The numbers last typed for a search, on their way to the Go side, and
  // the state they were answered with taken in. A number typed and Search
  // pressed at once: the field lets go of the keyboard as the button is
  // pressed, and the search is asked for only once the number is kept and
  // the window it may have grown is drawn, so it looks for that number in
  // that window, issue #877.
  let numbersOnTheirWay: Promise<unknown> = Promise.resolve();

  function newClips() {
    findClips(false);
  }

  // The name of a press of Search or Continue, which Cancel names.
  function begin(): string {
    click = `${Date.now()}-${++clicks}`;
    return click;
  }

  // Search. The search hears the window first if the episode has not been
  // heard that far, all of it on the Go side, see docs/JOBS.md. It names
  // the window and nothing more: how many clips and how long are the
  // numbers the Go side keeps, see asKept in search.go, so none sent
  // here can be from before the last one typed.
  async function findClips(replan: boolean) {
    const press = begin();
    await asked(async () => {
      await numbersOnTheirWay;
      return api.search(path, { From: whole ? 0 : from, To: whole ? 0 : to, Count: 0, Min: 0, Max: 0, Replan: replan }, press);
    });
  }

  // Search and Continue alike. A click shows at once: the list opens its
  // rows and the head says Cancel before the job has reported in, see
  // startJob. The Go side answers with the search, and one it would not
  // start, while the app closes or the episode is being removed, comes
  // back failed already. It never runs, and its row says why, with
  // Continue, the way any search that failed does.
  async function asked(ask: () => Promise<Job>) {
    try {
      await session.start("clips", ask, "search");
    } catch (err) {
      oops(errorText(err));
    }
  }

  // Undo and Redo, from the Edit menu and its keys. A field being typed in,
  // a word in the caption box or a number beside the clip, has an undo of
  // its own for the text in it, and keeps it: the key goes to the field
  // while it is being typed in and to the episode otherwise. Taking
  // something back shows what came back, so the clip it changed is chosen
  // and nothing changes where nobody is looking.
  let undoing = false;
  async function undo(what: "undo" | "redo") {
    // The menu tells every workspace standing in the app. Only the one in
    // front is the one the person means.
    if (asleep(root)) return;
    if (uploadPanel?.undo(what)) return;
    if (typing()) {
      document.execCommand(what);
      return;
    }
    // Nothing changes behind the box asking something.
    if (asking()) return;
    // One at a time. A key held down would otherwise ask for the same step
    // twice before the first answer is back.
    if (undoing) return;
    undoing = true;
    try {
      const done = what === "undo" ? await api.undo(path) : await api.redo(path);
      if (!done?.done) return;
      // A step that moved the window puts it where it was, which the Go
      // side keeps already, and the state read next says.
      await load();
      // The caption height is kept in the settings, so an undo of a drag
      // is read back from there.
      const settings = await api.getSettings();
      captionY = settings.captionY || (start?.y ?? 0);
      onchange();
      // The Go side chose the clip the step changed, which the state read in
      // load says, and the move chose shows it.
      // A dragged edge took the playhead along, so taking it back takes
      // the playhead back too. After the clip is chosen, because choosing
      // one puts the playhead on it. Not while the episode plays: only the
      // space bar and a click on the clip timeline change a play, see
      // edgesWhilePlaying in ClipTimeline.svelte.
      if (done.playhead !== undefined && paused) player?.seek(done.playhead);
    } catch (err) {
      oops(errorText(err));
    } finally {
      undoing = false;
    }
  }
  onMount(() => onUndo(undo));

  // A render, which fills its button from the moment it is pressed, see
  // startJob.
  async function render(clip: ClipEntry) {
    try {
      await session.start("render", () => api.render(path, { Plan: clip.plan, Clips: [clip.id], Preview: false }), clip.key);
    } catch (err) {
      oops(errorText(err));
    }
  }

  // The clip chosen going online: the Upload panel beside the short, and
  // the days of the shorts of every video in the place of the waveform.
  // What a clip says, where it goes and when is the Go side's, see
  // uploads.go, and each press answers with the clip as it is then.
  let uploadOpen = $state(false);
  let daysOpen = $state(false);
  let uploadPanel = $state<UploadPanel>();
  let choices = $state<UploadChoices | null>(null);
  let days = $state<UploadDays | null>(null);
  // How many days after today the first of the days is.
  let daysFrom = $state(0);
  const uploadStand = $derived(current?.upload?.stand ?? "ready");
  const uploadSomewhere = $derived(!!current?.upload?.places.some((p) => p.on && p.stand !== "unconnected"));
  const uploadJob = $derived(
    current ? session.jobs.find((j) => j.kind === "upload" && going(j) && j.plan === current.plan && j.clips?.[0] === current.id) : undefined,
  );
  const uploadShare = $derived(uploadJob?.progress && uploadJob.progress.fraction >= 0 ? uploadJob.progress.fraction : -1);

  async function onUpload(call: () => Promise<ClipEntry>) {
    try {
      putClip(await call());
    } catch (err) {
      oops(errorText(err));
    }
  }

  function openUpload() {
    if (!current) return;
    uploadOpen = daysOpen = true;
    daysFrom = 0;
    // The short is what stands beside the panel, so the playhead is on it.
    if (!onClip || !inShort) player?.seek(current.start, "clip");
  }

  function closeUpload() {
    uploadOpen = daysOpen = false;
  }

  // The panel is about the clip chosen, whichever that is, so choosing
  // another has its words written too.
  const uploadOf = $derived(uploadOpen && current ? current.key : "");
  $effect(() => {
    if (!uploadOf) return;
    const clip = untrack(() => current)!;
    void onUpload(() => api.openUpload(path, clip.plan, clip.id));
  });
  $effect(() => {
    if (!current) untrack(closeUpload);
  });

  const changeUpload = (clip: ClipEntry, change: UploadChange) =>
    onUpload(() => api.changeUpload(path, clip.plan, clip.id, change));

  const polishUpload = (clip: ClipEntry) => onUpload(() => api.polishUpload(path, clip.plan, clip.id));

  // Upload now or Schedule, after what is still being typed or said is
  // saved.
  async function upload(clip: ClipEntry) {
    await uploadPanel?.settled();
    await onUpload(() => api.upload(path, clip.plan, clip.id));
  }

  async function uploadAgain(clip: ClipEntry) {
    for (const place of clip.upload?.places ?? [])
      if (place.stand === "online") await changeUpload(clip, { service: place.service, on: true });
  }

  const takeUploadBack = (clip: ClipEntry) => onUpload(() => api.takeUploadBack(path, clip.plan, clip.id));

  // The lists of the panel and of the days, read as either opens, because
  // their first day is today.
  const dayTimes = $derived((choices?.times ?? []).map((t) => ({ ...t, label: `at ${t.label}` })));
  $effect(() => {
    if (!uploadOpen && !daysOpen) return;
    api
      .uploadChoices()
      .then((c) => (choices = c))
      .catch((err) => oops(errorText(err)));
  });

  // The days, read as they open, as another two weeks are asked for, and
  // each time the Go side says a short of any video has another day.
  const daysRead = new Newest();
  async function readDays() {
    if (!daysOpen || away) return;
    const mine = daysRead.send();
    try {
      const read = await api.uploadDays(path, daysFrom);
      if (daysRead.keep(mine)) days = read;
    } catch (err) {
      oops(errorText(err));
    }
  }
  $effect(() => {
    void [daysOpen, daysFrom, away];
    untrack(() => void readDays());
  });
  onMount(() => onUploads(() => void readDays()));

  async function onDays(call: () => Promise<void>) {
    try {
      await call();
    } catch (err) {
      oops(errorText(err));
    }
    await readDays();
  }

  // A clip let go over a day, off its card or off another day. One of
  // another video is only told to the Go side, because its card is there.
  const hand = new Carry((what, day) => {
    said(`days: a clip put on ${day}`, { video: what.video });
    void onDays(async () => {
      const clip = await api.uploadOn(what.video, what.plan, what.clip, day);
      if (what.video === path) putClip(clip);
    });
  });
  const carried = (clip: ClipEntry) =>
    hand.from(
      (): Carried | null =>
        daysOpen && !clip.rejected && clip.upload?.stand !== "online"
          ? { video: path, plan: clip.plan, clip: clip.id, title: clip.title || clip.slug }
          : null,
    );

  // A short on a day clicked: its clip is chosen, in its own video.
  function pickDue(due: UploadDue) {
    if (due.video === path) return void select(due.key);
    api
      .chooseClip(due.video, due.key)
      .catch(() => {})
      .finally(() => nav.go({ name: "episode", path: due.video }));
  }

  // Escape closes the panel, once no field, list or bubble wants it.
  function uploadKey(e: KeyboardEvent) {
    if (e.key !== "Escape" || !uploadOpen || !workspaceKey(e, root)) return;
    e.preventDefault();
    closeUpload();
  }

  // The captions of the clip on its way that is chosen, laid out as they
  // will be once it is written, from the moment its pieces are known. Asked
  // for once for every change of its pieces, not on every job event.
  const makingCaptions = $derived.by(() => {
    const a = making ? onTheWay.find((x) => x.key === making.key) : undefined;
    return a && !a.guessed ? `${a.job}\n${a.n}\n${JSON.stringify(a.span)}` : "";
  });
  $effect(() => {
    const clip = current;
    if (!clip) {
      const [job, n] = makingCaptions.split("\n");
      if (!makingCaptions) {
        captions = null;
        return;
      }
      let dropped = false;
      api
        .arrivingCaptions(job, Number(n))
        .then((view) => {
          if (!dropped && view) captions = view;
        })
        .catch(() => {});
      return () => (dropped = true);
    }
    // An edit of the caption box answers the clip with its captions, and
    // which words they name by another key, so they are drawn at once and
    // not asked for again.
    if (answered?.clip === clip && answered.captions) {
      captions = answered.captions;
      captionsOf = clip.key;
      return;
    }
    // Another clip's captions are drawn nowhere while this one's come: not
    // on the clip timeline, in the colours or by the words the keyboard
    // walks to.
    if (untrack(() => captionsOf) !== clip.key) captions = null;
    let dropped = false;
    api
      .captions(path, clip.plan, clip.id)
      .then((view) => {
        if (dropped) return;
        captions = view;
        captionsOf = clip.key;
      })
      .catch(() => {
        if (dropped) return;
        // None to draw, and none on the way, so nothing waits for them.
        captions = null;
        captionsOf = clip.key;
      });
    return () => (dropped = true);
  });

  // The app chose another clip, see choose.go: a search's first clip or
  // its earliest, the clip beside one removed or one put back, or the
  // clip an undo changed. It is shown the way a hand's pick is, the
  // playhead on it while the video is paused. A card chosen that is
  // written is no other clip, because a card has the key of the clip it
  // becomes, so nothing is chosen then. Everything else the video's work
  // changes, the clips a search wrote, how far the video is heard, the
  // window moved on, comes in the video's state, issue #606: nothing
  // waits for the work to end and reads the video again.
  //
  // A clip made with I or O is shown where the playhead is, and the
  // playhead is put on it at once, see followedTo: it is made around the
  // playhead, so it is not dimmed while the video plays.
  const chose: Chose = (key) => {
    if (!opened) return;
    if (session.made?.key === key) {
      // Written already, paused, the playhead goes to its start the way it
      // does for any clip chosen. On its way, it stays until the Go side
      // says where its pieces start.
      void show(key, paused && session.clips.some((c) => c.key === key));
      player?.claim(key);
      followedTo = time;
      return;
    }
    void show(key, paused);
  };
  onMount(() => session.open(chose, onVideoState));

  // Playing moves nothing. An editor's timeline follows its playhead while
  // it plays, and that is a setting there, off as often as on, because a
  // view somebody put somewhere is a view they meant. Here it was neither
  // asked for nor announced: scroll to where you want to look, press the
  // space bar, and the track jumped somewhere else before a frame had
  // played. Finding the playhead is what the crosshair under the track is
  // for, and going back to the clip is what clicking its card does. Two
  // controls that say what they do, and no third that does it uninvited.

  // Shift and the arrows up and down walk the clip list, the way shift and
  // the arrows left and right walk its words. Shift is what means a clip
  // or a caption throughout: without it the arrows move the playhead a
  // frame, with it they move it a word and a clip. Each step takes the
  // next clip and puts the playhead at its start, which is where a short
  // begins and so the one frame worth seeing first.
  function walkClips(event: KeyboardEvent) {
    if (event.key !== "ArrowUp" && event.key !== "ArrowDown") return;
    if (!event.shiftKey) return;
    if (event.metaKey || event.ctrlKey || event.altKey || event.defaultPrevented) return;
    // A box asking something, and an edge being nudged, take the arrows
    // for themselves.
    if (keysElsewhere() || asleep(root)) return;
    if (document.activeElement?.getAttribute("role") === "slider") return;
    // While the transcript is shown in the column, its cards are walked.
    if (saying) {
      event.preventDefault();
      walkSaid(event.key === "ArrowDown" ? 1 : -1);
      return;
    }
    const list = shown.filter((c) => !(c.key in removed));
    if (!list.length) return;
    event.preventDefault();
    const here = list.findIndex((c) => c.key === selected);
    const step = event.key === "ArrowDown" ? 1 : -1;
    // With nothing chosen, down takes the first and up the last. The list
    // goes round: down from the last card is the first, and up from the
    // first is the last.
    const next = here < 0 ? (step > 0 ? 0 : list.length - 1) : here + step;
    const clip = list[(next + list.length) % list.length];
    if (!clip) return;
    select(clip.key, true, true, step);
    seekTo(clip.start, "clip");
  }

  // Walking the words runs off the end of a clip into the one beside it:
  // shift and the left arrow from the first word of a clip is the last
  // word of the one before it, and the right arrow from the last word is
  // the first word of the next. A clip's words are not there to walk on
  // to, they arrive with its captions, so the clip is chosen and where to
  // land in it is held until they do.
  //
  // It is held by the clip it is about. A clip whose captions never arrive
  // would otherwise leave this standing, and the next clip chosen by any
  // other means would be jumped about in for no reason anyone could see.
  let landOn = $state<{ key: string; last: boolean } | null>(null);

  function walkClip(back: boolean) {
    const list = shown.filter((c) => !(c.key in removed));
    const here = list.findIndex((c) => c.key === selected);
    if (here < 0) return;
    const next = list[here + (back ? -1 : 1)];
    if (!next) return;
    // The captions on hand belong to the clip being left, so they are put
    // down before the new clip is chosen. Until the new ones arrive there
    // are no words, which is what the landing below waits for.
    captions = null;
    landOn = { key: next.key, last: back };
    select(next.key);
  }

  $effect(() => {
    const want = landOn;
    if (!want || current?.key !== want.key || !lit.length) return;
    // Where the picture lights the words, once the engine has said.
    if (captions?.track && !answeredTrack) return;
    landOn = null;
    const places = lit.filter((w) => w.land >= 0);
    const word = want.last ? places[places.length - 1] : places[0];
    if (!word) return;
    const at = word.land;
    seekTo(at, undefined, true);
    // The word landed on is the keyboard's word, as any word walked to is.
    untrack(() => player?.keyAt(at));
  });

  onMount(() => {
    window.addEventListener("keydown", walkClips);
    window.addEventListener("keydown", thumbnailKey);
    window.addEventListener("keydown", cropMarkKey);
    window.addEventListener("keydown", rotateKey);
    window.addEventListener("keydown", loopKey);
    window.addEventListener("keydown", percentKey);
    window.addEventListener("keydown", inOutKey);
    window.addEventListener("keydown", sayKey);
    window.addEventListener("keydown", uploadKey);
    window.addEventListener("focusin", sayElsewhere);
    window.addEventListener("pointerdown", sayElsewhere, true);
    return () => {
      window.removeEventListener("focusin", sayElsewhere);
      window.removeEventListener("pointerdown", sayElsewhere, true);
      window.removeEventListener("keydown", walkClips);
      window.removeEventListener("keydown", sayKey);
      window.removeEventListener("keydown", uploadKey);
      window.removeEventListener("keydown", thumbnailKey);
      window.removeEventListener("keydown", cropMarkKey);
      window.removeEventListener("keydown", rotateKey);
      window.removeEventListener("keydown", loopKey);
      window.removeEventListener("keydown", percentKey);
      window.removeEventListener("keydown", inOutKey);
    };
  });

  onMount(() => {
    installFonts()
      .then((list) => (fonts = list))
      .catch(() => {});
    tell(`made${away ? ", asleep" : ""}`);
    holdAhead(path);
    readSettings();
    openEpisode();
  });

  function readSettings() {
    Promise.all([api.getSettings(), api.captionStart()]).then(([settings, starts]) => {
      start = starts;
      captionY = settings.captionY || starts.y;
    });
  }
</script>

<!-- What becomes of the clip's short online, after Render: the button
     that opens the panel, and with the panel open the press itself. -->
{#snippet uploadButtons(clip: ClipEntry, rendering: boolean)}
  {#if uploadStand === "uploading" || uploadStand === "waiting"}
    <button title={rendering ? "The short is uploaded once it is rendered. Cancel takes that back" : "Stop the upload"} onclick={() => takeUploadBack(clip)}
      >{#if uploadJob}<Busy fraction={uploadShare} />{/if}{rendering ? "Cancel upload" : "Cancel"}</button
    >
  {:else if !uploadOpen}
    {#if clip.short && !rendering}
      <button
        class:primary={uploadStand !== "online" && uploadStand !== "scheduled"}
        title={uploadStand === "online" ? "It is online. Its links are here" : "Put this short on YouTube and Instagram, now or on a day"}
        onclick={openUpload}
        >{uploadStand === "online" ? "Uploaded" : uploadStand === "scheduled" ? "Scheduled" : "Upload…"}</button
      >
    {/if}
  {:else if uploadStand === "scheduled" || (uploadStand === "failed" && clip.upload?.asked)}
    {#if uploadStand === "failed"}
      <button class="primary" title="Try it again now" onclick={() => upload(clip)}>Try again</button>
    {/if}
    <button title="It stays off YouTube and Instagram" onclick={() => takeUploadBack(clip)}>Remove from schedule</button>
  {:else if uploadStand === "online"}
    <button title="Put this short online once more, one more upload beside the one that is there" onclick={() => uploadAgain(clip)}
      >Upload again</button
    >
  {:else}
    <button
      class="primary"
      disabled={!uploadSomewhere}
      title={!uploadSomewhere ? "Connect YouTube or Instagram and switch one on" : clip.upload?.day ? `Goes online ${clip.upload.when}` : "Put this short online now"}
      onclick={() => upload(clip)}>{clip.upload?.day ? "Schedule" : "Upload now"}</button
    >
  {/if}
{/snippet}

<!-- What moves the days, and gives every short one. -->
{#snippet dayButtons()}
  <button class="glyph" aria-label="The week before" title="The week before" onclick={() => (daysFrom -= 7)}><Icon name="chevron-left" /></button>
  <button title="Two weeks from today" onclick={() => (daysFrom = 0)}>Today</button>
  <button class="glyph" aria-label="The week after" title="The week after" onclick={() => (daysFrom += 7)}><Icon name="chevron" /></button>
  {#if days?.spread}
    <button title="Take the days One a day gave away again" onclick={() => onDays(() => api.putSpreadBack(path))}>Put them back</button>
  {:else}
    <button
      disabled={!days?.free}
      title={days?.free
        ? "Give every rendered short of this video that has no day one of its own, from tomorrow on"
        : "Every rendered short of this video has its day"}
      onclick={() => onDays(() => api.spreadUploads(path))}>One a day</button
    >
  {/if}
  <span class="at">
    <Pick
      value={days?.at ?? ""}
      options={dayTimes}
      label="Time"
      title="The time a clip put on a day goes online"
      onpick={(at) => onDays(() => api.setUploadTime(at))}
    />
  </span>
{/snippet}

{#snippet uploadBeside()}
  {#if current}
    <UploadPanel
      bind:this={uploadPanel}
      clip={current}
      {choices}
      {away}
      onchange={changeUpload}
      ondraft={(clip, text) => api.keepUploadDraft(path, clip.plan, clip.id, text)}
      onpolish={polishUpload}
      onclose={closeUpload}
      onopen={(service) => current && api.openLink(path, current.plan, current.id, service).catch((err) => oops(errorText(err)))}
      oncopy={(link) => api.copy(link).catch((err) => oops(errorText(err)))}
      onconnect={() => nav.go({ name: "settings" })}
      onterms={() => api.openTerms().catch((err) => oops(errorText(err)))}
      ondictate={() => !paused && player?.toggle()}
      onproblem={oops}
    />
  {/if}
{/snippet}

{#snippet strip()}
  <RangeWindow
    {duration}
    {from}
    {to}
    shown={busy && !stopping}
    resumes={!!stopped}
    {marks}
    {selected}
    {hovered}
    onhover={hoverClip}
    onmark={select}
    playhead={time}
    onseek={seekFromPicker}
    onhold={holdPlayhead}
    dimmed={!onClip}
    locked={busy}
    {unheard}
    unheardLit={saying ? unheardLit : -1}
    unheardOn={saying ? unheardOn : -1}
    part={wholePart}
    partWaiting={!wholeHearing}
    partKey={wholeWork?.id ?? ""}
    onhoverunheard={saying ? (i) => (unheardLit = i) : undefined}
    onmove={moveWindow}
    onreset={() => void placeWindowBack()}
    least={win?.least ?? 0}
    leastSays={typed > 0 ? `room for ${typed} clips of ${min} s` : `room for a clip of ${min} s`}
    most={win?.most ?? duration}
    rounds={win?.rounds ?? []}
    reachSays={win?.by === "budget"
      ? "all the budget pays for"
      : win?.by === "memory"
        ? "all this computer's memory holds"
        : "all the model reads at once"}
  />
{/snippet}



<!-- The one number the stylesheet needs and cannot know: the shape of
     this episode. It stays put while the app is resized, so the whole
     layout below is the browser's own work from there on. -->
<section bind:this={root} style="--ar: {ratio}">
  {#if source}
    <Reflection bind:this={reflection} shown={!status?.missing} />
    <div class="stage">
      <div class="settings">
        <div class="group asks">
          <div class="row grouphead">
            <h3>New clips</h3>
            <span class="ask">
              <Info label="What finding clips does">
                The model reads the window chosen on the <b>range picker</b> and answers with the
                moments worth clipping. A part it has read is marked there. <b>Target</b> is how
                many clips it looks for. It gives fewer when fewer moments are strong enough.
                <b>Shortest</b> and <b>Longest</b> are how long each clip may run, in seconds,
                once the pauses and asides it leaves out are gone.
              </Info>
            </span>
          </div>
          <label class="setting">
            <span>Target</span>
            <span class="field"
              ><input
                class="num"
                type="number"
                min="1"
                max={clipsAtMost}
                title={comingNow
                  ? "The search on its way looks for this many. Change it for the next one"
                  : `How many clips the model looks for. Until you change it, it follows the window: ${suggested} for this one, 6 for half an hour and by the square root of its length for others. Type a number to set your own for this window, and clear it to follow the window again. A window of another length follows its own. The model gives fewer when fewer moments are strong enough. At most ${clipsAtMost}, as many as fit at ${min} s each in the longest window the model can read`}
                disabled={comingNow}
                value={comingNow && working?.count ? working.count : typed > 0 ? typed : suggested}
                onchange={(e) => typedIn("target", e)}
              /></span
            >
          </label>
          <label class="setting">
            <span>Shortest</span>
            <span class="field"
              ><input
                class="num"
                type="number"
                min="5"
                max={shortestAtMost}
                title={comingNow
                  ? "The search on its way asks for clips this long. Change it for the next one"
                  : `At most ${shortestAtMost} s, so ${count} clips of it fit in the longest window the model can read`}
                disabled={comingNow}
                value={min}
                onchange={(e) => typedIn("min", e)}
              /><span class="unit">s</span></span
            >
          </label>
          <label class="setting">
            <span>Longest</span>
            <span class="field"
              ><input
                class="num"
                type="number"
                min="5"
                max="180"
                title={comingNow ? "The search on its way asks for clips this long. Change it for the next one" : undefined}
                disabled={comingNow}
                value={max}
                onchange={(e) => typedIn("max", e)}
              /><span class="unit">s</span></span
            >
          </label>
        </div>
        {#if captions}
          <div class="group asks">
            <div class="row grouphead">
              <h3>Captions</h3>
              <span class="ask">
                <Info label="What the caption settings do">
                  The face, the size and the colours for every clip of this episode:
                  the words, the box behind them and the pill behind the word being spoken. A word too long
                  for a line is hyphenated onto the next. The number beside a colour is how much of it is seen: 100 is
                  solid, and a box at 0 leaves only the words. <b>Height</b> is how far above the bottom of the clip the captions
                  sit, for every episode: drag the caption box in the video preview, or type it here.
                  With the captions any other way than they start out, the mark in this corner turns
                  anticlockwise and puts them back. Once they are back it turns clockwise instead and
                  puts them where you had them, so nothing is lost by trying.
                </Info>
              </span>
              <span class="grow"></span>
              <!-- The way back and the way there again, in one place: the
                   mark turns the captions back to where they belong, and
                   once they are there it turns the other way and offers the
                   height they had. It is not there when there is nothing to
                   undo either way. -->
              {#if head?.offers === "back"}
                <button
                  class="quiet glyph undo-mark"
                  title="Put the captions back as they start out: {start?.font}, {start ? Math.round(start.size) : ""}, {start ? Math.round(start.y) : ""} from the bottom, in the colours they start in"
                  aria-label="Put the captions back"
                  onclick={() => captionsHeadClick(api.putCaptionsBack)}
                >
                  <Icon name="back" />
                </button>
              {:else if head?.offers === "were"}
                <button
                  class="quiet glyph undo-mark"
                  title="Put the captions back as you had them: {head.font}, {Math.round(head.size ?? 0)}, {Math.round(head.y ?? 0)} from the bottom, with their colours"
                  aria-label="Put the captions back as you had them"
                  onclick={() => captionsHeadClick(api.putCaptionsAsTheyWere)}
                >
                  <Icon name="forward" />
                </button>
              {/if}
            </div>
            <label class="setting" for="caption-font">
              <span>Font</span>
              <!-- The list of families stands in the same box as the numbers,
                   with its own mark where their unit is, so every setting
                   in the column ends in the same place whatever draws it. -->
              <span class="field">
                <!-- The families of the app, then the ones installed on
                     the machine under a head of their own, the way a
                     pop-up menu on the Mac parts its kinds of thing, each
                     drawn in its own regular face, with a field to search
                     them. A family picked comes in the style nearest the
                     one the captions are in. A face the video asks for and
                     the machine does not have is named on the field in the
                     colour of a warning, and the captions are drawn in the
                     app's own meanwhile. -->
                <Pick
                  value={captions.style.missing || captionFamily?.name || captions.style.font}
                  options={fontFamilies.map((family) => ({
                    value: family.name,
                    label: family.name,
                    group: family.machine ? "Installed" : undefined,
                    ...faceLook(nearestFace(family)),
                  }))}
                  onpick={(name) => {
                    const family = fontFamilies.find((f) => f.name === name);
                    if (family) setCaptionStyle(nearestFace(family, captionFace).name, 0);
                  }}
                  id="caption-font"
                  label="Font"
                  search="Search fonts"
                  hang="left"
                  title={captions.style.missing
                    ? `${captions.style.missing} is not installed on this computer, so the captions are drawn in ${captions.style.font}`
                    : "The font the captions are written in"}
                  tone={captions.style.missing ? "warn" : undefined}
                  align="right"
                />
              </span>
            </label>
            <label class="setting" for="caption-style">
              <span>Style</span>
              <!-- The faces of the family, Regular, Bold, Condensed Light,
                   each drawn as itself. A face the machine does not have
                   has no family here to offer the styles of. -->
              <span class="field">
                <Pick
                  value={captions.style.missing ? "" : captions.style.font}
                  options={(captionFamily?.faces ?? []).map((face) => ({
                    value: face.name,
                    label: captionStyles.get(face.name) ?? face.name,
                    ...faceLook(face),
                  }))}
                  onpick={(name) => setCaptionStyle(name, 0)}
                  id="caption-style"
                  label="Style"
                  placeholder={captions.style.missing ? "Not installed" : ""}
                  disabled={!!captions.style.missing}
                  hang="left"
                  title="How heavy, how wide and how slanted the font is"
                  align="right"
                />
              </span>
            </label>
            <label class="setting">
              <span>Size</span>
              <span class="field">
                <input
                  class="num"
                  type="number"
                  min="24"
                  max="200"
                  step="4"
                  value={Math.round(captions.style.chosenSize)}
                  onchange={(e) => setCaptionStyle("", Number(e.currentTarget.value))}
                />
              </span>
            </label>
            <!-- The colours follow the hand in the video preview while they
                 are picked, and are saved when the picker lets go. -->
            <!-- The text and how much of it is seen, the same pair as the
                 box under it. -->
            <!-- Its name is its switch, the way Highlight's is: off, no
                 captions are burned in at all, and a short can be made
                 without any. -->
            <div class="setting">
              <button
                class="name"
                class:off={!textOn}
                aria-pressed={textOn}
                title={textOn
                  ? "The captions are burned into the clip. Click to turn them off and render without captions"
                  : "Off: the clip is rendered without captions. Click to burn them in again"}
                onclick={() => setCaptionSwitch("text", !textOn)}>Text</button
              >
              <span class="field pair" class:off={!textOn}>
                <Colour
                  title="The colour the captions are written in"
                  label="Text colour"
                  value={textColour}
                  presets={captionColours}
                  oninput={(hex) =>
                    hex ? drawColour({ primary: joinColour(hex, textOpacity / 100), textOn: true }) : dropColourDraft()}
                  onchange={(hex) => setTextColour(hex, textOpacity)}
                  onsample={sampleColour}
                />
                <input
                  class="num"
                  type="number"
                  min="0"
                  max="100"
                  step="5"
                  title="How much of the caption text is seen. 100 is solid, less lets the picture through"
                  aria-label="Text opacity"
                  value={textOpacity}
                  oninput={(e) => {
                    const v = Math.min(100, Math.max(0, Number(e.currentTarget.value)));
                    if (Number.isFinite(v)) drawColour({ primary: joinColour(textColour, v / 100), textOn: true });
                  }}
                  onchange={(e) =>
                    setTextColour(textColour, Math.min(100, Math.max(0, Number(e.currentTarget.value) || 0)))}
                /><span class="unit">%</span>
              </span>
            </div>
            <!-- The box and how much of it is seen, side by side, because
                 they are one thing: what is behind the words. -->
            <div class="setting">
              <button
                class="name"
                class:off={!boxShown}
                aria-pressed={boxShown}
                title={!textOn
                  ? "Off with the text. Click to turn the captions on again, with the box"
                  : boxOn
                    ? "The captions sit on a box. Click to turn it off, so the words stand on the picture"
                    : "Off: the words stand on the picture. Click to put the box behind them again"}
                onclick={() => flipPart("box", boxOn)}>Box</button
              >
              <span class="field pair" class:off={!boxShown}>
                <Colour
                  title="The colour of the box behind the captions"
                  label="Box colour"
                  value={boxColour.hex}
                  presets={captionColours}
                  oninput={(hex) =>
                    hex ? drawColour({ box: joinColour(hex, boxOpacity / 100), boxOn: true }) : dropColourDraft()}
                  onchange={(hex) => setBoxColour(hex, boxOpacity)}
                  onsample={sampleColour}
                />
                <input
                  class="num"
                  type="number"
                  min="0"
                  max="100"
                  step="5"
                  title="How much of the box behind the captions is seen. 0 leaves only the words, 100 hides the picture behind them"
                  aria-label="Box opacity"
                  value={boxOpacity}
                  oninput={(e) => {
                    const v = Math.min(100, Math.max(0, Number(e.currentTarget.value)));
                    if (Number.isFinite(v)) drawColour({ box: joinColour(boxColour.hex, v / 100), boxOn: true });
                  }}
                  onchange={(e) =>
                    setBoxColour(boxColour.hex, Math.min(100, Math.max(0, Number(e.currentTarget.value) || 0)))}
                /><span class="unit">%</span>
              </span>
            </div>
            <!-- The pill behind the word being spoken, beside the other two
                 colours of the captions and the same pair as they are, so
                 every colour the short and the clip timeline show is set
                 in one place and in one way. Its name is also its switch,
                 the way an entry in a chart's legend turns its line on and
                 off: at rest it reads like every other name, under the hand
                 it lifts like a quiet button, and off it is struck through
                 and its colour steps back. Nothing moves either way. -->
            <div class="setting">
              <button
                class="name"
                class:off={!highlightShown}
                aria-pressed={highlightShown}
                title={!textOn
                  ? "Off with the text. Click to turn the captions on again, with the highlight"
                  : highlightOn
                  ? "The word being spoken sits on a pill that bounces. Click to turn it off, so the captions are the box and the words"
                  : "Off: the captions are the box and the words. Click to light up the word being spoken again"}
                onclick={() => flipPart("highlight", highlightOn)}>Highlight</button
              >
              <span class="field pair" class:off={!highlightShown}>
                <Colour
                  title="The colour of the pill behind the word being spoken"
                  label="Highlight colour"
                  value={highlightColour}
                  presets={captionColours}
                  oninput={(hex) =>
                    hex
                      ? drawColour({ highlight: joinColour(hex, highlightOpacity / 100), highlightOn: true })
                      : dropColourDraft()}
                  onchange={(hex) => setHighlightColour(hex, highlightOpacity)}
                  onsample={sampleColour}
                />
                <input
                  class="num"
                  type="number"
                  min="0"
                  max="100"
                  step="5"
                  title="How much of the pill behind the word being spoken is seen. 100 is solid, less lets the box and the picture through"
                  aria-label="Highlight opacity"
                  value={highlightOpacity}
                  oninput={(e) => {
                    const v = Math.min(100, Math.max(0, Number(e.currentTarget.value)));
                    if (Number.isFinite(v))
                      drawColour({ highlight: joinColour(highlightColour, v / 100), highlightOn: true });
                  }}
                  onchange={(e) =>
                    setHighlightColour(
                      highlightColour,
                      Math.min(100, Math.max(0, Number(e.currentTarget.value) || 0)),
                    )}
                /><span class="unit">%</span>
              </span>
            </div>
            <label class="setting">
              <span>Height</span>
              <span class="field">
                <input
                  class="num"
                  type="number"
                  min={start?.heights[0]}
                  max={start?.heights.at(-1)}
                  step={start?.step}
                  value={Math.round(captionY)}
                  onchange={(e) => setCaptionsHeight(Number(e.currentTarget.value))}
                /><span class="unit">px</span>
              </span>
            </label>
          </div>
        {/if}
      </div>
      <div class="middle" bind:this={middle}>
        <Player
          bind:this={player}
          bind:paused
          bind:looping
          bind:onClip
          bind:offers
          {path}
          {source}
          missing={!!status?.missing}
          onframe={(frame) => reflection?.take(frame)}
          clip={shownClip}
          heading={reshaped?.playhead ?? null}
          making={making?.key}
          opening={!opened}
          bind:pictured
          bind:frameStart={shownStart}
          bind:dressed={shownDress}
          sleeping={away}
          bind:time
          captions={shownClip && captionsOf === shownClip.key ? shownCaptions : null}
          {wordFrames}
          drafts={captionDrafts}
          onplayclip={(c) => api.clipPlayed(c.plan, c.id).catch(() => {})}
          oncrop={(key, at, left) => onTheClip(key, (c) => setCrop(c, at, left))}
          onresetcrop={(key, at) => onTheClip(key, (c) => cropCorner(() => api.resetCrop(path, c.plan, c.id, at)))}
          onputcropback={(key) => onTheClip(key, (c) => cropCorner(() => api.putCropBack(path, c.plan, c.id)))}
          oncaptiony={(y) => setCaptionsHeight(y)}
          onword={(key, word, typed) => onTheClip(key, (c) => setWord(c, word, typed))}
          onremoveword={(key, word) => onTheClip(key, (c) => removeWord(c, word))}
          locked={renderingCurrent}
          oncaptionmoved={(y) => (captionY = y)}
          captionHeights={start?.heights ?? []}
          captionStep={start?.step ?? 0}
          {strip}
          beside={uploadOpen && current ? uploadBeside : undefined}
        />
      </div>
      <aside>
        <div class="pane asks">
          <div class="row listhead">
            {#if saying}
              <!-- The search through what was said takes the place of the
                   head, the way the field over the font list does, and
                   Escape or the cross gives the head back. -->
              <SearchField
                framed
                bind:field={sayField}
                bind:value={sayTyped}
                placeholder="Search transcript"
                aria-label="Search transcript"
                onkeydown={(e) => {
                  atWork();
                  if (e.key === "Escape") {
                    e.preventDefault();
                    e.stopPropagation();
                    escapeSaying();
                  }
                  // A space at the start of nothing is no search, so with
                  // nothing typed the space bar plays and stops, and the
                  // field lets go of the keyboard, found by Tim. The
                  // player hears the same key on the window after this,
                  // with the keyboard back in the workspace.
                  if (e.code === "Space" && !e.shiftKey && !sayTyped.trim()) {
                    e.preventDefault();
                    sayField?.blur();
                    sayRefocus = paused;
                  }
                  // Shift and the arrows up and down walk the cards from
                  // the field too, where they would select its text.
                  if ((e.key === "ArrowDown" || e.key === "ArrowUp") && e.shiftKey && !e.metaKey && !e.ctrlKey && !e.altKey) {
                    e.preventDefault();
                    e.stopPropagation();
                    walkSaid(e.key === "ArrowDown" ? 1 : -1);
                  }
                  // Enter stays at the card walked to.
                  if (e.key === "Enter" && sayFrom) {
                    e.preventDefault();
                    said("search what was said: Enter stays at the card walked to");
                    sayFrom = null;
                  }
                }}
              >
                {#if sayTyped.trim()}
                  <!-- How many cards match, the number fading in anew
                       as it changes, the way a toast comes. -->
                  <span class="saycount muted num" title="Cards that match">
                    {#key sayMatches}<span in:fade={{ duration: 150 }}>{sayMatches}</span>{/key}
                  </span>
                {/if}
                <button class="glyph quiet" title="Close the search, Escape does the same" aria-label="Close the search" onclick={closeSaying}>
                  <Icon name="close" size={12} />
                </button>
              </SearchField>
            {:else}
            <h2>{lane.word}</h2>
            {#if lane.count}
              <span class="muted num">{shown.length}</span>
            {/if}
            <!-- Nothing about the transcription here. It has a place of
                 its own now, at the edge it moves, on the range picker.
                 A thirteen pixel mark in the head of a list about something
                 else was a thing nobody could name. -->
            <span class="ask">
              <Info label={waitNote ? "What is happening" : "What the clip list is"} side="right">
                {#if waitNote}
                  {waitNote}
                {:else}
                  Every clip found, in the order they were spoken, and on the
                  <b>range picker</b> as marks. Click one to work on it, the trash can takes it
                  out. <b>Search</b> looks in the window chosen on the <b>range picker</b>.
                {/if}
              </Info>
            </span>
            <span class="grow"></span>
            <button class="glyph" title="Search the transcript" aria-label="Search the transcript" onclick={openSaying}>
              <Icon name="transcript" />
            </button>
            <button
              class="search"
              class:primary={action.primary}
              onclick={action.run}
              disabled={action.off}
              title={`${action.title}${busy && leftOfWork ? `, ${leftOfWork}` : ""}`}
            >
              <!-- A search says how it is going in the row its next clip
                   will appear in, where it can say what it is doing as
                   well, so the button only offers to stop it. -->
              {action.label}
            </button>
            {/if}
          </div>
          <!-- A hand in the clip list or the cards is a hand at work, so
               the search chooses none of its clips, see AtWork. -->
          <div class="scroll list" onpointerdowncapture={atWork} onwheelcapture={atWork}>
            {#if saying}
              <SaidList
                bind:this={saidList}
                sentences={saved.length ? sentences : []}
                typed={sayTyped}
                found={sayFound}
                {unheard}
                {unheardLit}
                clips={shown}
                {selected}
                chosen={chosenTimes}
                bind:matches={sayMatches}
                bind:holeOn={unheardOn}
                onhover={hoverClip}
                onhoverhole={(i) => (unheardLit = i)}
                playhead={time}
                playing={!paused}
                failed={sentencesFailed}
                onseek={(at, clip, walked, land) => {
                  if (walked && sayTyped.trim()) {
                    sayFrom ??= { at: time, clip: selected };
                    sayOn = [at, walked.end];
                  } else if (!walked) sayFrom = null;
                  // A sentence of a clip makes that clip the one worked on,
                  // the way its mark does, found by Tim.
                  atWork();
                  // Where the engine lands a click on the card, a frame
                  // in, and the start of what is not transcribed yet.
                  const to = land ?? at;
                  const other = clip && clip !== selected ? clip : undefined;
                  if (walked) {
                    if (other) void select(other, false, false);
                    seekTo(to);
                    return;
                  }
                  // A card clicked puts the playhead in the middle of the
                  // clip timeline, at the zoom it has, the way the
                  // crosshair does, Tim's report of 14 November. The one
                  // move of the view, for the clip it chooses too, so the
                  // clip is not fitted first and read for nothing. A card
                  // walked to with the keys turns the page instead, see
                  // SaidList.
                  timeline?.toPlayhead(to, other);
                  if (other) void select(other, false, false, 0, false);
                  player?.seek(to);
                }}
              />
            {:else}
            <ClipList
              clips={shown}
              live={current ? numbers : null}
              arriving={onTheWay}
              {selected}
              {hovered}
              onhover={hoverClip}
              {coming}
              at={stopped ? stopped.to : to}
              waiting={comingNow}
              next={shownNext}
              {carry}
              stopped={stoppedRow}
              removed={removedRows}
              emptied={note}
              onforget={forget}
              onheld={held}
              onclosed={closed}
              onselect={select}
              onremove={removeClip}
              onputback={putClipBack}
              leads={lead}
              {carried}
            />
            {/if}
          </div>
        </div>
      </aside>
    </div>

    <!-- data-framed names the track of captions whose words the clip
         timeline puts the playhead into by the frames the picture lights
         them on, see lit, and data-answered the track the engine has
         answered for, with frames or none. A walk clicks a caption block
         once a click goes by the frames, issue #290. Nothing on screen
         reads them. -->
    <div class="detail" data-framed={framedTrack} data-answered={answeredTrack} onpointerdowncapture={atWork} onwheelcapture={atWork}>
      <!-- The days lie in the place of the clip timeline, which stays as
           it is under them, so going back is at once. -->
      <div class="tracks">
      <div class="track" class:under={daysOpen} inert={daysOpen}>
      <ClipTimeline
        bind:this={timeline}
        {path}
        waiting={!opened}
        clip={current ?? making}
        {duration}
        loudnessStamp={status?.loudness ?? ""}
        soundless={!!status?.silent}
        {time}
        shown={shownMoment}
        locked={renderingCurrent || (!current && !!making)}
        arriving={!current && !!making}
        guessed={!current && !!making && !!onTheWay.find((a) => a.key === making.key)?.guessed}
        {frames}
        {lit}
        bind:numbers
        bind:drawn
        onseek={(t, about, wordStep) => {
          atWork();
          player?.seek(t, about, wordStep);
        }}
        onahead={readAhead}
        onhold={holdPlayhead}
        dimmed={!onClip}
        onreshape={reshape}
        onwalkclip={walkClip}
        {looping}
        playing={!paused}
        thumbnails={current?.thumbnails ?? []}
        onthumbnail={setThumbnail}
        cropMarks={current?.cropMarks ?? []}
        oncropmark={(clip, from, to) => setCropMark(clip, from, to, -1)}
        {marks}
        {hovered}
        onhover={hoverClip}
        onmark={select}
        centre={() => {
          const box = middle?.getBoundingClientRect();
          return box && box.width > 0 ? box.left + box.width / 2 : undefined;
        }}
        captions={captions?.captions ?? []}
        captionTrack={captions?.track}
        lighting={shownDress?.track && shownDress.showing ? { track: shownDress.track, caption: shownDress.showing[0], word: shownDress.showing[1] } : null}
        captionPieces={captions?.pieces}
        captionLook={shownCaptions
          ? {
              text: shownCaptions.style.primary,
              box: shownCaptions.style.box,
              highlight: shownCaptions.style.highlight
                ? shownCaptions.style.highlightColour
                : "transparent",
            }
          : null}
        oncaptiontime={setCaptionTime}
        onremovecaption={removeCaption}
        oncaptionshape={(shape) => (captionShape = shape)}
        onshape={(next) => (reshaped = next)}
      />
      </div>
      {#if daysOpen}
        <div class="track"><Days {days} {selected} carry={hand} onpick={pickDue} /></div>
      {/if}
      </div>
      <!-- One row under the clip up close, so the range picker and the
           waveform stand together: what plays on the left, what the
           selected clip is in the middle, and what becomes of it on the
           right. -->
      <div class="row">
        <!-- What plays, as the three marks anyone knows: the triangle, the
             two bars, and the tape going round. The row keeps its width
             whatever they say, because an icon is an icon wide. -->
        <button
          class="glyph"
          onclick={() => player?.toggle()}
          aria-label={paused ? "Play" : "Pause"}
          title={paused
            ? "Play from the playhead. The space bar does the same"
            : "Pause. The space bar does the same"}
        >
          <Icon name={paused ? "play" : "pause"} />
        </button>
        {#if daysOpen}
          {@render dayButtons()}
        {:else}
        {#if current}
          <button
            class="glyph"
            class:on={looping}
            aria-pressed={looping}
            aria-label="Loop the clip"
            onclick={() => (looping = !looping)}
            title={looping
              ? "Stop looping, so the clip stops at its end. L does the same"
              : "Play the clip again at its end. L does the same"}
          >
            <Icon name={looping ? "loop-off" : "loop"} />
          </button>
        {/if}
        {#if current}
          <!-- The frame under the playhead as a thumbnail. It is not a
               mode, so it never looks pressed: its picture says what a
               click does, a plus to add one and a minus when the
               playhead stands on one. -->
          <button
            class="glyph"
            aria-label={thumbHere !== null ? "Remove this thumbnail" : "Make this frame a thumbnail"}
            disabled={renderingCurrent || (thumbHere === null && !inShort)}
            onclick={toggleThumbnail}
            title={thumbHere !== null
              ? "Remove the thumbnail at the playhead. T does the same"
              : inShort
                ? "Make the frame under the playhead a thumbnail. Render writes it beside the clip. T does the same"
                : "Put the playhead in the clip to make a thumbnail of the frame there"}
          >
            <Icon name={thumbHere !== null ? "thumbnail-remove" : "thumbnail-add"} />
          </button>
          <!-- The two keyframes, each made the way a thumbnail is: a plus to
               put one on the frame under the playhead with the crop where it
               stands, a minus when the playhead stands on one of its kind.
               A diamond, where the crop switches, and a circle: from one
               circle the crop glides into the next, #750. -->
          <button
            class="glyph"
            aria-label={cropHere === null
              ? "Put a switch keyframe"
              : cropHere.glide
                ? "Make this a switch keyframe"
                : "Remove this switch keyframe"}
            disabled={renderingCurrent || (cropHere === null && !inShort)}
            onclick={() => toggleCropMark(false)}
            title={cropHere === null
              ? inShort
                ? "Put a switch keyframe on the frame under the playhead. The crop switches there and holds until the next keyframe. S does the same"
                : "Put the playhead in the clip to put a keyframe on the frame there"
              : cropHere.glide
                ? "Make the keyframe at the playhead a switch keyframe, with no glide into or out of it. S does the same"
                : "Remove the switch keyframe at the playhead. S does the same"}
          >
            <Icon name={cropHere !== null && !cropHere.glide ? "keyframe-remove" : "keyframe-add"} />
          </button>
          <button
            class="glyph"
            aria-label={cropHere === null
              ? "Put a glide keyframe"
              : cropHere.glide
                ? "Remove this glide keyframe"
                : "Make this a glide keyframe"}
            disabled={renderingCurrent || (cropHere === null && !inShort)}
            onclick={() => toggleCropMark(true)}
            title={cropHere === null
              ? inShort
                ? "Put a glide keyframe on the frame under the playhead. From one of these the crop glides into the next. G does the same"
                : "Put the playhead in the clip to put a keyframe on the frame there"
              : cropHere.glide
                ? "Remove the glide keyframe at the playhead. G does the same"
                : "Make the keyframe at the playhead a glide keyframe, which the crop glides to from a glide keyframe before. G does the same"}
          >
            <Icon name={cropHere !== null && cropHere.glide ? "glide-remove" : "glide-add"} />
          </button>
          <!-- Rotate Left, the way Preview and Photos rotate: the part of
               the clip between two cuts the playhead stands in, a quarter
               turn to the left a click, four clicks round. -->
          <button
            class="glyph"
            aria-label="Rotate this part of the clip to the left"
            disabled={renderingCurrent || !inShort}
            onclick={rotatePart}
            title={inShort
              ? "Rotate the part of the clip between two cuts under the playhead a quarter turn to the left. R does the same"
              : "Put the playhead in the clip to rotate the part of it there"}
          >
            <Icon name="rotate" />
          </button>
        {/if}
        <!-- Mark In and Mark Out, the way every editor marks a clip: the
             two square brackets on the buttons, and I and O on the keys.
             Each makes a clip at the playhead, and only where no clip is:
             inside one, its edges are dragged instead. -->
        <button
          class="glyph"
          disabled={duration <= 0 || inClip || noIn}
          onclick={() => makeClip(false)}
          aria-label="Mark In"
          title={makingIn
            ? "Making a clip"
            : inClip
              ? "The playhead is in a clip. Drag its edges to change it"
              : noIn
                ? "Nothing is said after the playhead, so no clip can start here"
                : "Mark In: start a clip with the sentence under the playhead, as long as Shortest. I does the same"}
          >{#if makingIn}<Busy />{/if}<Icon name="mark-in" /></button
        >
        <button
          class="glyph"
          disabled={duration <= 0 || inClip || noOut}
          onclick={() => makeClip(true)}
          aria-label="Mark Out"
          title={makingOut
            ? "Making a clip"
            : inClip
              ? "The playhead is in a clip. Drag its edges to change it"
              : noOut
                ? "Nothing is said before the playhead, so no clip can end here"
                : "Mark Out: end a clip with the sentence under the playhead, grown back to Shortest. O does the same"}
          >{#if makingOut}<Busy />{/if}<Icon name="mark-out" /></button
        >
        <!-- One job, whatever is chosen: go to the playhead. Going back to
             the clip is what clicking it in the list does. -->
        <button
          class="glyph"
          onclick={() => timeline?.toPlayhead()}
          aria-label="Go to the playhead"
          title="Go to the playhead"
        >
          <Icon name="locate" />
        </button>
        <!-- Where the playhead is, to the frame, the way an editor shows
             it beside its transport: a field as tall as the buttons, as
             wide at the start of the video as at its end. What the clip
             is, its start, length and pieces, its card in the list says,
             so the row says it no more. Asked for by Tim, issue #361. -->
        <output
          class="timecode num selectable"
          class:long={duration >= 3600}
          aria-label="Playhead"
          title="Where the playhead is: hours, minutes, seconds and the millisecond its frame starts on"
          >{playheadClock(frames ? frames.startOf(time) : time, duration >= 3600)}</output
        >
        {/if}
        <button
          class="glyph"
          class:on={daysOpen}
          aria-pressed={daysOpen}
          aria-label="Days"
          title={daysOpen ? "Back to the waveform" : "The days shorts go online on, in the place of the waveform"}
          onclick={() => (daysOpen = !daysOpen)}
        >
          <Icon name="days" />
        </button>
        {#if numbers.saving}<span class="muted">Saving</span>{/if}
        <span class="grow"></span>
        {#if offers.hint}<span class="muted num">{offers.hint}</span>{/if}
        {#if current}
          {#if current.short}
            <button onclick={() => api.reveal(current.short!)}>Show in folder</button>
          {/if}
          <!-- The one act that matters, so it says how it is going in the
               button it was started from, and becomes the way to stop it,
               the same as Search does for a search. -->
          {@const inHand = renderingCurrent || jobs.isStarting(path, "render", current.key)}
          {#if !inHand && renderLeft && renderAway}
            <span class="renderaway">
              <RemovedRow
                drain={renderAway.whole}
                spent={renderAway.spent}
                together={renderAway.together}
                onputback={renderAway.onputback}
                onhold={renderAway.onhold}
              />
            </span>
          {:else if !inHand && renderLeft}
            {@const left = renderLeft}
            <button
              class="drop quiet danger"
              title="Remove this render, so it is not carried on"
              aria-label="Remove the render that was cut off"
              onclick={() => putAside(left.id)}><Icon name="trash" /></button
            >
            <button
              class="primary render"
              class:failed={left.state === "failed"}
              onclick={() => carryOnRender(left, current)}
              disabled={!!working}
              title={working
                ? "Carry the render on once the work running now is done"
                : left.state === "failed"
                  ? "The render failed. Continue renders the clip again"
                  : "The render was cut off when the app closed. Continue carries it on"}>Continue</button
            >
          {:else}
          <button
            class="render"
            class:primary={inHand || !current.short}
            onclick={() => (inHand ? stopRender() : render(current))}
            disabled={inHand ? renderStopping || !renderingCurrent : !!working}
            title={inHand
              ? `Stop the render${leftOfWork ? `, ${leftOfWork}` : ""}`
              : working
                ? "Render once the work running now is done"
                : "Write the clip, and its thumbnails beside it"}
            >{#if inHand}<Busy fraction={renderingCurrent ? renderShare : -1} />{/if}{inHand
              ? renderStopping
                ? "Cancelling"
                : "Cancel"
              : current.rendered
                ? "Render again"
                : "Render"}</button
          >
          {/if}
          {@render uploadButtons(current, inHand)}
        {/if}
      </div>
    </div>
  {/if}
</section>

<style>
  /* The whole workspace, worked out here rather than in JavaScript.
     Everything below is one expression the browser evaluates in the same
     pass as the resize, so dragging the edge of the app moves the
     workspace with it instead of a frame or two behind it.

     One number comes from outside: --ar, the shape of the episode. It
     does not change because the app was resized. The rest is the size of the app
     itself and the tokens from app.css. */
  section {
    /* The height left in the app: everything but the bar at the top, the
       space above the workspace and the edge at the foot. */
    --space: calc(100dvh - var(--bar-h) - var(--gap) - var(--edge));
    /* The middle column, the rest of the app's width once the two sides,
       --spans from app.css, have theirs, with a space either side of it. */
    --mid-w: calc(100dvw - var(--spans) - 2 * var(--gap));
    /* Everything down the height that is neither the picture nor a track:
       four spaces, one under the picture, two around the line that parts
       the workspace from the clip up close, one over the row at the foot,
       the line itself, and the row of controls, as tall as a control. */
    --down: calc(4 * var(--gap) + 1px + var(--control-h));
    /* How tall the picture would be if it were as wide as the middle
       column. */
    --widest: calc(var(--mid-w) / var(--ar));
    /* The picture takes the height first, until it is that wide, leaving
       the tracks at least their smallest. What it cannot use goes to the
       two tracks, the range picker a third of it and the clip timeline
       the rest, so nothing is left over at the foot of the app. */
    --pic-h: max(200px, min(var(--widest), calc(var(--space) - var(--down) - 1.5 * var(--wave-min))));
    --tracks: calc(var(--space) - var(--down) - var(--pic-h));
    --picker-h: calc(var(--tracks) / 3);
    --wave-h: calc(var(--tracks) - var(--picker-h));
    --pic-w: calc(var(--pic-h) * var(--ar));

    /* A gap on every side but the foot, where the reflection of the video
       preview shows. The right was once the edge, twice the gap, and the
       clips stood further from the side of the app than from anything
       else, found by Tim. */
    padding: var(--gap) var(--gap) var(--edge);
    display: flex;
    flex-direction: column;
    gap: var(--gap);
    flex: 1;
    min-height: 0;
    overflow: auto;
    /* What the reflection of the video preview is placed in, and kept
       behind everything else in, see Reflection.svelte. */
    position: relative;
    isolation: isolate;
  }

  /* Every height a whole number of pixels, where the browser can do the
     rounding. A track half a pixel tall puts everything below it half a
     pixel out, and a line, a label or a mark drawn between two pixels is
     soft, and is painted in a different place once a fade puts it on a
     surface of its own.

     And every size rounded so it only ever moves the way the edge of the
     app does. Each is rounded down once, and what is left of it goes to
     the one size worked out after it, never back to one before. The clip
     timeline was rounded down to an even number, so the range picker,
     half of it, was whole too, and the picture took what was left. That
     could only change in steps of three pixels, so as the app shrank the
     picture shrank a pixel, another, and then grew three, and the range
     picker under it and the clip list beside it went with it: the shaking
     Tim recorded, a sawtooth of two, two and six on his screen. Now the
     picture is rounded first, from the app alone, and the range picker
     and the clip timeline share what it leaves, a third and the rest,
     within a pixel of one half the other. */
  @supports (height: round(down, 3px, 2px)) {
    section {
      /* The height the tracks leave at their smallest is whole by its
         sum, and only the browser's arithmetic makes it 462.99999, which
         rounded down took a pixel from the picture on one step in a few
         hundred and gave it to the clip timeline. So it is rounded to the
         nearest pixel, and only the height the shape of the picture
         gives, which is a fraction, is rounded down. A size worked out by
         multiplying or dividing comes out a hair under a whole pixel just
         as often, 539.99999 for a middle column of 960, so a hundredth of
         a pixel is added before it is rounded down: far more than the
         arithmetic is ever off by, and far less than anything seen. */
      --pic-h: max(
        200px,
        min(
          round(down, calc(var(--widest) + 0.01px), 1px),
          round(calc(var(--space) - var(--down) - 1.5 * var(--wave-min)), 1px)
        )
      );
      --tracks: round(calc(var(--space) - var(--down) - var(--pic-h)), 1px);
      --picker-h: round(down, calc(var(--tracks) / 3), 1px);
      /* The picture's width is its height times its shape, rounded down,
         except where the width is what holds it in: there it is the
         middle column's width exactly. A width worked out from a height
         that was itself rounded down came a pixel or two short of the
         column, and the picture, centred in what was left, stood 0, 1, 0,
         1 pixels in as the app was dragged. The second term is the
         column's width while the picture's height is the one the column
         allows, and far below anything else otherwise, so the larger of
         the two is the column where the width holds the picture and its
         shape everywhere else. And never wider than the column, which a
         picture held at its smallest height on a narrow app would be. */
      --pic-w: min(
        var(--mid-w),
        max(
          round(down, calc(var(--pic-h) * var(--ar) + 0.01px), 1px),
          calc(
            var(--mid-w) -
              max(
                round(down, calc(var(--widest) + 0.01px), 1px) - var(--pic-h),
                var(--pic-h) - round(down, calc(var(--widest) + 0.01px), 1px)
              ) *
              100000
          )
        )
      );
    }
  }

  /* Nothing in the column may shrink below its own height, or the player
     would reach into the timeline under it. */
  section > :global(*) {
    flex-shrink: 0;
  }


  /* The playhead's time, in a field of its own beside the buttons: as
     tall as a control, with the border a field has, and as wide as the
     time with the most figures this video can have, so the row never
     moves as the playhead does. Tabular figures, so each figure stands
     where the one before it stood. The border, the background and the
     corners are a field's, from app.css, and the room either side of
     the time is a field's padding, 12px, with its border. */
  .timecode {
    box-sizing: border-box;
    flex: none;
    height: var(--control-h);
    width: calc(9ch + 26px);
    display: inline-flex;
    align-items: center;
    justify-content: center;
    border: 1px solid var(--line);
    border-radius: var(--radius-s);
    background: var(--ink-2);
    white-space: nowrap;
  }

  .timecode.long {
    width: calc(11ch + 26px);
  }

  /* What plays and what the timeline looks at say it with a mark rather
     than a word: the three of them are known everywhere, and a mark cannot
     change length as you use it. They are as tall as every other control in
     the row and as wide as they are tall. */
  /* Square, as tall as every control and as wide, and never squeezed: in
     a row narrower than its controls a button gave way first, and stood
     taller than it was wide. Found by Tim on #192. */
  .detail .row .glyph {
    display: flex;
    align-items: center;
    justify-content: center;
    flex: none;
    width: var(--control-h);
    padding: 0;
  }

  h2 {
    font-size: var(--size-l);
    font-weight: 600;
  }

  .grow {
    flex: 1;
  }

  /* Three columns: the settings the sidebar lies over when it opens, the
     video preview, and the clips. The two beside the picture are the same
     width, from the app's width alone, and the middle one takes the rest,
     so a wider app makes all three wider and a taller or shorter one moves
     none of them. */
  .stage {
    display: grid;
    grid-template-columns: var(--side-w) 1fr var(--clips-w);
    gap: var(--gap);
    align-items: stretch;
    /* Exactly the picture, the space under it and the range picker. The
       columns beside them are that tall too, and the line under the
       workspace sits right below the range picker. */
    height: calc(var(--pic-h) + var(--gap) + var(--picker-h));
    flex: none;
    min-height: 0;
  }

  /* The room the video preview has. It is measured, and what the player
     makes of it is what the whole workspace is tall. */
  .middle {
    min-width: 0;
  }

  .settings {
    display: flex;
    flex-direction: column;
    gap: 14px;
    min-width: 0;
    padding-right: var(--gap);
    border-right: 1px solid var(--line);
    /* On an app too short for every setting, the last of them would lie
       under the clip panel with no way to reach it. It scrolls instead,
       and only then. */
    overflow-y: auto;
    scrollbar-width: none;
    /* A column that scrolls cuts off whatever reaches past its edge, and
       the lift under the Highlight name reaches seven pixels to the left of
       the names. The column takes eight pixels of the edge beside it and
       gives them back as padding, so the names stay where they are and the
       lift is whole. */
    margin-left: -8px;
    padding-left: 8px;
  }

  /* A name and a small field beside it read worse the further apart they
     are, so the settings take a little of a wider app and leave the
     rest. The column itself still grows, which is what keeps the video
     preview where it is. */
  .group {
    display: flex;
    flex-direction: column;
    gap: 8px;
    max-width: 320px;
  }

  /* As tall as a control, so the head is a whole number of pixels high
     and the mark in it lands on a whole pixel. An element painted between
     two pixels is painted differently once it is faded in, because a fade
     puts it on a surface of its own and that surface starts on a whole
     pixel, so the mark appeared to step as it arrived. */
  .grouphead {
    gap: 4px;
    height: var(--control-h);
  }

  /* A mark that undoes something, .undo-mark in app.css, sits at the end
     of the row the thing is in, and is only there while there is
     something to undo. */
  .grouphead .glyph {
    color: var(--muted);
  }

  .grouphead .glyph:hover:not(:disabled) {
    color: var(--text);
  }

  /* The head of a group of settings is the head of an area of the
     workspace, the same as the head of the clip list, so it is the same
     size. Two heads of the same kind at two sizes read as a hierarchy that
     is not there. */
  h3 {
    font-size: var(--size-l);
    font-weight: 600;
    margin: 0;
  }

  /* The name on the left, the control on the right, every control the same
     width, so the column reads as one list. */
  .setting {
    display: flex;
    align-items: center;
    gap: 8px;
    color: var(--muted);
  }

  .setting > span:first-child {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .field {
    position: relative;
    flex: none;
  }

  /* A name that is also a switch. At rest it is every other name: the same
     place, colour and weight, so the column reads as one. Under the hand it
     lifts like a quiet button, the room for that taken out of the gap
     before it so the word itself never moves. Off, it is struck through,
     the way a legend shows a line that is hidden. */
  .setting > button.name {
    flex: 1;
    min-width: 0;
    height: var(--control-h);
    /* Six pixels of lift and the button's own border, which is there but
       unseen, so the word starts where the names above it start. */
    margin-left: -7px;
    padding: 0 6px;
    border-color: transparent;
    background: transparent;
    color: inherit;
    text-align: left;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .setting > button.name:hover {
    background: var(--lift);
    color: var(--text);
  }

  .setting > button.name.off {
    text-decoration: line-through;
    color: var(--faint);
  }

  /* A colour that has nothing to do while its switch is off. */
  .field.off {
    opacity: 0.45;
  }

  .field.off input {
    cursor: default;
  }

  .field,
  .setting input {
    width: 116px;
  }

  .setting input {
    color: var(--text);
  }

  /* What a search on its way was asked for is held while it runs: the
     number went to the model with the prompt, so changing it changes
     nothing the model does. Dimmed the way a button that cannot be pressed
     is, in app.css, the field and its unit together. The input alone left
     the unit bright beside a dimmed number. */
  .setting .field:has(input:disabled) {
    opacity: 0.45;
  }

  .setting input:disabled {
    cursor: default;
  }

  /* The stepper the system draws inside a number field would stand between
     the number and its unit, so the field is plain. The number is typed, or
     nudged with the arrow keys. */
  .setting input[type="number"] {
    appearance: textfield;
  }

  .setting input::-webkit-outer-spin-button,
  .setting input::-webkit-inner-spin-button {
    appearance: none;
    margin: 0;
  }

  /* Every number in the column ends in the same place, whether it wears a
     unit or not, so the numbers read as one column. */
  .setting input {
    text-align: right;
    padding-right: 29px;
  }

  /* The box and its opacity share the width one field has, the colour
     first and the number after it, which still ends where every other
     number in the column ends. */
  .field.pair {
    display: flex;
    gap: 4px;
  }

  .pair input.num {
    flex: 1;
    min-width: 0;
  }

  /* The unit stands in a place of its own, as wide as the longest one and
     read from its left, so every unit is the same one space from its
     number. */
  .unit {
    position: absolute;
    top: 0;
    right: 8px;
    width: 16px;
    line-height: var(--control-h);
    pointer-events: none;
  }

  /* The clip list is exactly as tall as the video preview with the track
     and the controls under it, and scrolls inside that. Its own length never
     stretches the block, which would leave a gap beside the preview. */
  aside {
    position: relative;
    border-left: 1px solid var(--line);
    min-height: 240px;
  }

  .pane {
    position: absolute;
    top: 0;
    right: 0;
    bottom: 0;
    left: var(--gap);
    display: flex;
    flex-direction: column;
  }

  /* No box around the clips, and no line under the head. The list simply
     goes under a veil at each end: a card that scrolls out of sight fades
     away rather than being cut off at an edge, which is what tells you
     there is more of it. The space inside the scroller is what the veil
     eats, so at rest the first and last card are whole. */
  .list {
    flex: 1;
    min-height: 0;
    --veil: 16px;
    mask-image: linear-gradient(
      to bottom,
      transparent 0,
      #000 var(--veil),
      #000 calc(100% - var(--veil)),
      transparent 100%
    );
    -webkit-mask-image: linear-gradient(
      to bottom,
      transparent 0,
      #000 var(--veil),
      #000 calc(100% - var(--veil)),
      transparent 100%
    );
  }

  /* The days over the clip timeline, in one place. */
  .tracks {
    display: grid;
  }

  .track {
    grid-area: 1 / 1;
    min-width: 0;
  }

  .track.under {
    visibility: hidden;
  }

  .at {
    width: 96px;
  }

  .detail {
    display: flex;
    flex-direction: column;
    gap: var(--gap);
    padding-top: var(--gap);
    border-top: 1px solid var(--line);
  }

  /* As tall as a control, whether a clip is chosen or not, so choosing one
     never moves the two tracks above it, and the controls stand one gap
     under the clip timeline like everything else in the workspace. The
     row was once taller than its controls, from when it held the clip's
     title on two lines, and the room left over stood above the controls
     as half again a gap, found by Tim. */
  .detail .row {
    height: var(--control-h);
  }

  /* A button in the row that cannot be pressed is dimmed by its colours,
     not by opacity as everywhere else, because the reflection of the video
     preview lies behind the row and would show through it, see
     Reflection.svelte. The colours are what the opacity of --dimmed gave
     over the app's own ground, --ink-0, so it looks the same as before. */
  .detail .row button:disabled {
    opacity: 1;
    background: color-mix(in srgb, var(--ink-2) calc(var(--dimmed) * 100%), var(--ink-0));
    border-color: color-mix(in srgb, var(--line) calc(var(--dimmed) * 100%), var(--ink-0));
    color: color-mix(in srgb, var(--text) calc(var(--dimmed) * 100%), var(--ink-0));
  }

  .detail .row button.primary:disabled {
    background: color-mix(in srgb, var(--accent) calc(var(--dimmed) * 100%), var(--ink-0));
    border-color: color-mix(in srgb, var(--accent) calc(var(--dimmed) * 100%), var(--ink-0));
    color: color-mix(in srgb, #fff calc(var(--dimmed) * 100%), var(--ink-0));
  }


  /* A whole number of pixels high, so everything in it sits on whole
     pixels. No line under it: the veil over the top of the list is what
     parts the head from the clips now. */
  .listhead {
    position: relative;
    gap: 6px;
    height: var(--control-h);
  }

  /* What is running fills the button it was started from, behind its own
     words. The control that started the work is the one that should say
     how the work is going, and it leaves the head with nothing drawn
     across it. Busy.svelte is the whole of it, here and everywhere else
     something runs. */

  .listhead .grow {
    flex: 1;
  }

  .saycount {
    flex: none;
    line-height: 16px;
  }

  label {
    color: var(--muted);
  }

  label input {
    color: var(--text);
  }



  /* A render removed says so in the place of its buttons, the way a row
     of the clip list does, as high as the controls beside it. */
  .renderaway {
    display: flex;
  }

  .renderaway :global(.gone) {
    height: var(--control-h);
    border-radius: var(--radius-s);
  }

  /* A render that failed says so in the red of an error, the way the row
     of a search that failed does. */
  .render.failed {
    color: var(--err);
  }
</style>
