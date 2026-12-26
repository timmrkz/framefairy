// Typed calls into the Go side. The names match the methods of the FrameFairy
// service in main.go.
import { Call, Events } from "@wailsio/runtime";
import { SentClips } from "./sent";

// Every call into the Go side. One that fails, or takes longer than a
// person waits without noticing, goes to the app's log, and so do the
// calls of a second with more of them than the app makes on its own, which
// is what a loop gone wrong looks like. See lib/said.ts.
const call = <T>(method: string, ...args: unknown[]): Promise<T> => {
  const p = Call.ByName(`main.FrameFairy.${method}`, ...args) as Promise<T>;
  if (method === "Said" || method === "Acted") return p;
  const from = performance.now();
  counted(method);
  return p.then(
    (v) => {
      const ms = performance.now() - from;
      if (ms > SLOW) tell(`calls: ${method} took ${Math.round(ms)} ms`);
      return v;
    },
    (e: unknown) => {
      tell(`calls: ${method} failed after ${Math.round(performance.now() - from)} ms: ${e instanceof Error ? e.message : String(e)}`);
      throw e;
    },
  );
};

// What the log is told through, set by lib/said.ts, which needs this file
// and so cannot be imported here.
let tell: (line: string) => void = () => {};
export function tellTo(fn: (line: string) => void) {
  tell = fn;
}

// A call slower than this is said, in ms. Low enough to catch what a
// person feels as the app taking a moment, see SLOWLY in said.ts.
const SLOW = 150;
// More calls than this in a second are said, with which they were.
const MANY = 60;
let second = 0;
let calls = new Map<string, number>();
function counted(method: string) {
  const now = Math.floor(performance.now() / 1000);
  if (now !== second) {
    const n = [...calls.values()].reduce((a, b) => a + b, 0);
    if (n > MANY) {
      const most = [...calls].sort((a, b) => b[1] - a[1]).slice(0, 5);
      tell(`calls: ${n} in one second, ${most.map(([m, k]) => `${m} ${k}`).join(", ")}`);
    }
    second = now;
    calls = new Map();
  }
  calls.set(method, (calls.get(method) ?? 0) + 1);
}

// One piece of other people's work the app is made of or brings with it,
// and its licence. The texts are asked for one at a time, by name.
export interface LicenceNotice {
  name: string;
  version: string;
  licence: string;
  url: string;
  part: string;
  note?: string;
  texts: string[];
}

export interface TrainingStatus {
  dir: string;
  plans: number;
  decisions: number;
}

// The app's log as Settings shows it, see LogStatus in
// applog.go: the file in use, how many files there are with the older
// ones, and what they hold together. No path while the app keeps no log.
export interface LogStatus {
  path: string;
  files: number;
  bytes: number;
  lines: number;
  // The last toasts the app showed, newest first, see LoggedToast. Null
  // from a log that could not be read.
  toasts: LoggedToast[] | null;
}

// A toast the app showed, read back from its log: when, in ms since
// 1970, the video it was about and its words. Issue #421.
export interface LoggedToast {
  at: number;
  video?: string;
  text: string;
}

export interface Settings {
  llmModel: string;
  asrModel: string;
  planner: "local" | "api";
  apiModel: string;
  // How many clips a search looks for when a number was typed, 0 while it
  // follows the window, and how long the window was it was typed for. It
  // is for a window that long and no other.
  target: number;
  targetWindow?: number;
  min: number;
  max: number;
  // The colour of the pill behind the word being spoken, in the rendered
  // short. It belongs to the short.
  highlightColour: string;
  // The colour the app itself is picked out in. It belongs to the app, and
  // everything the app draws in its own colour follows it.
  appColour: string;
  // The time of the day a short dropped on a day goes online at.
  uploadAt: string;
  outputDir: string;
  // The one folder the training records of every episode go in. Empty
  // means the default, ~/.framefairy/training.
  trainingDir: string;
  // Where the captions sit, as the distance from the bottom of a 1080x1920
  // frame. One place for every clip of every episode.
  captionY: number;
  // Whether somebody has answered how clips are found, which the first
  // run asks. Go keeps it, and never takes it from saveSettings.
  chosen: boolean;
  // The video target was typed on.
  targetVideo?: string;
}

// One of the faces the captions can be written in, built into the program.
export interface CaptionFont {
  // The full name of the face, which is what a caption style names.
  name: string;
  // The family it belongs to and what it is in it, Inter and Black, the
  // two lists a font is picked from.
  family: string;
  style: string;
  // The face's PostScript name, which a machine's face is drawn by
  // straight from the system.
  postscript?: string;
  about: string;
  file: string;
  // How heavy the face says it is, from 100 to 900.
  weight: number;
  // How wide, from 1 for the narrowest to 9, 5 for a usual width, and
  // whether it leans.
  width: number;
  italic?: boolean;
  // A face installed on the machine rather than built into the app.
  machine?: boolean;
}

export interface Check {
  name: string;
  ok: boolean;
  detail: string;
  // For a tool the app carries: the version it says it is, where it is,
  // and its SHA-256, read again on every check.
  version?: string;
  path?: string;
  sha256?: string;
}

// The formats Export transcript saves in, see transcriptFormats in
// cmd/framefairy-app/export.go.
export type TranscriptFormat = "text" | "srt";

export interface PlanSummary {
  path: string;
  name: string;
  from: number;
  to: number;
  clips: number;
  model: string;
  // Who proposed the clips, the language model or a person by hand.
  by?: string;
  modified: string;
}

export interface EpisodeStatus {
  source: string;
  name: string;
  // Which file the video is now, nothing while it is missing.
  file: string;
  missing: boolean;
  transcribed: boolean;
  // How far the transcript reaches from the start without a gap, and every
  // part it has heard, which need not start at the start or meet.
  covered: number;
  heard: [number, number][];
  // From the start of the first word heard to the end of the last, absent
  // while no word is.
  said?: [number, number];
  // The whole video is transcribed and nobody speaks in it, see
  // engine.EpisodeStatus.
  speechless?: boolean;
  // How many seconds of the loudness are measured, which is the waveform,
  // which parts, from and to, and whether all of it. It runs ahead of the
  // transcript, from the moment an episode is added, where the clip
  // timeline looks first.
  measured?: number;
  measuredParts?: [number, number][] | null;
  measuredAll?: boolean;
  // All of the loudness is measured and none of it is loud enough to draw,
  // see engine.EpisodeStatus.
  silent?: boolean;
  // Changes whenever the loudness does, which is when the clip timeline
  // reads it again, see lib/loudness.ts and engine.EpisodeStatus.
  loudness?: string;
  transcriptStale: boolean;
  plans: PlanSummary[] | null;
  rendered: number;
  previews: number;
  // How many of its shorts go online on a day still to come.
  scheduled?: number;
  // Whether the episode has a work folder at all. Without one there is
  // nothing of it to keep or to throw away.
  work: boolean;
  // Whether anyone has ever searched this episode for clips. It stays true
  // when the clips are removed again.
  everSearched: boolean;
  // The words and the colour the video is told apart by in the sidebar,
  // kept in its work folder and never in its file name.
  label?: Label;
  // How the video stands in the sidebar, its dot, as Go decides it: a
  // file gone or a failed search, something that needs a look, clips
  // made, transcribed whole and ready to search, or nothing worth a mark.
  // See standing in cmd/framefairy-app/videostate.go.
  stands: "failed" | "look" | "made" | "ready" | "";
  // How far the video is transcribed, which the line under its name says.
  transcript: "whole" | "changed" | "to" | "parts" | "none";
}

// A video's label, see engine.Label. The colour is #rrggbb.
export interface Label {
  text: string;
  colour: string;
}

export interface Word {
  start: number;
  end: number;
  text: string;
  // In a caption, a word that can be corrected: key is the name the
  // caption box knows it by and sends with what is typed into it, says
  // what it reads there, all of it for a word shown in halves, and room
  // how many characters may be typed for it. See WordView in
  // engine/episode.go.
  key?: string;
  says?: string;
  room?: number;
  // In a caption, where the word starts and ends on the episode's clock.
  // A word is known by at, never by start on the clip's clock, which every
  // cut before it moves. Left out at nought.
  at?: number;
  until?: number;
  // Where a step of the arrow keys lands on the word, and where it begins
  // as a place to land on, -1 for a word that is no place of its own, see
  // LandOn in engine/landing.go.
  land?: number;
  since?: number;
}

// A word the captions light, as the workspace lays them out from the
// captions and the frames they are lit on. Go never sends one.
export interface LitWord extends Word {
  land: number;
  since: number;
  // A word lit on frames of the short, see WordFrame: start is where the
  // first of them starts and end where the last ends, in the episode.
  framed?: boolean;
  // Which caption of the clip the word is lit in, counted from nought.
  cue?: number;
}

// What a hand does to a clip on the clip timeline, see engine/shape.go:
// "trim" moves an edge of the clip, "cut" takes a part out, "move" moves the
// edges of a cut, "join" puts a cut back, "restore" takes a part out again
// exactly as it was. From and To are where the hand is, on the episode's
// clock. toWords puts edges on words, and every edge lands on the start of
// a frame, of the episode's frames as the Go side knows them.
export interface Gesture {
  kind: "trim" | "cut" | "move" | "join" | "restore";
  edge: "start" | "end" | "both" | "from" | "to" | "";
  index: number;
  from: number;
  to: number;
  toWords: boolean;
}

// What a gesture makes of a clip: its pieces, where the playhead goes while
// an edge is dragged, below nought when it stays, its captions, and how its
// crop runs then.
export interface Shaped {
  // Each with its part, see Segment.part.
  pieces: { start: number; end: number; part: number; rotate?: number }[];
  playhead: number;
  captions: CaptionsView;
  framing?: Framing;
}

// How a clip's crop runs over its pieces, worked out by the Go side for a
// clip saved and for one under the hand alike, see Framing in
// cmd/framefairy-app/views.go: its pieces with the keyframes that steer
// each, the keyframes on screen, an edge's or a cut's carried one among
// them, the crop, and the name the video preview asks the dress of its
// frames by, see ClipEntry and FrameDress in lib/frames/captions.ts.
export interface Framing {
  name?: string;
  segments: Segment[];
  cropMarks: CropMark[];
  cropLefts: number[];
  glides?: GlideSpan[];
  // Where the playhead is on the clip, see ClipEntry.places.
  places?: [number, number, number];
}

export interface Segment {
  start: number;
  end: number;
  cropX: number | null;
  moved: boolean;
  // How far the piece is rotated, in degrees to the left: 0, 90, 180 or
  // 270, by the stretch of the clip's rotations it lies in. Its crop is on
  // the picture rotated, see engine.FrameDress.
  rotate?: number;
  // The part of the clip the piece is in, counted from nought: pieces that
  // play straight on from each other, with no cut between them, have the
  // same, see engine.PieceView.
  part: number;
  // Where the playhead stands for the piece's opening edge and for its
  // closing edge, as the engine puts it, see SourceInfo.EdgePlayheads.
  up?: [number, number];
}

// A crop placed by hand on one frame: the moment the frame starts, the
// left edge of the crop there, and how far the picture was rotated when it
// was placed, the picture the left edge is on, see engine.CropMark.
export interface CropMark {
  at: number;
  x: number;
  turn?: number;
  // A circle, which the crop glides to from a circle before it, rather
  // than a diamond it switches on.
  glide?: boolean;
  // A circle that starts a glide, from the crop before it, with no crop
  // of its own, see engine.CropMark.
  opens?: boolean;
  // A circle that starts a glide from the clip's own crop, with no
  // keyframe before it.
  fromClip?: boolean;
  // A circle with no circle beside it, which does nothing yet.
  alone?: boolean;
}

// A stretch the crop glides over, from the frame the glide starts on to
// the circle's frame, each as the moment its frame starts. See
// engine.GlideSpan.
export interface GlideSpan {
  from: number;
  to: number;
}

// A stretch of the video a person rotated deg degrees to the left, 90,
// 180 or 270. A null from or to runs to that end of the video. See
// engine.Rotation.
export interface Rotation {
  from: number | null;
  to: number | null;
  deg: number;
}

export interface ClipView {
  id: string;
  slug: string;
  basename: string;
  title: string;
  reason: string;
  duration: number;
  start: number;
  end: number;
  segments: Segment[];
  // The stretches of the video a person rotated, which a frame is turned
  // by, see engine.FrameDress.
  rotations?: Rotation[];
  rejected: boolean;
  // The clip was rendered, by what its plan noted at the time, so it stays
  // when the short is uploaded and removed from its folder.
  rendered: boolean;
  // Where the short is now, when it is still there.
  short?: string;
  // The clip is not what the short shows any more, so an upload renders
  // it again first.
  changed?: boolean;
  preview?: string;
  // Where the caption line of this clip sits, as the distance from the
  // bottom of a 1080x1920 frame, when it was placed by hand.
  captionY: number;
  captionYMoved: boolean;
  // The moments of the episode the render takes a picture of the short at,
  // in time order.
  thumbnails: number[];
  // The crops placed by hand on frames of the clip, in time order.
  cropMarks?: CropMark[];
  // Where the clip's outer edges were before anything changed them, start
  // and end, which a double-click on an edge puts it back to.
  found: [number, number];
}

// One sentence of what a video says, when it is said and its words.
export interface Sentence {
  start: number;
  end: number;
  text: string;
  // The key of the clip that shows it, for a caption of a clip, which is
  // a card of its own.
  clip?: string;
  // Where a click on it puts the playhead, a frame in, as the engine says.
  land: number;
}

// A card that answers what is typed in the transcript search: where it
// starts and the clip it is named for, which find it among the cards, and
// the words to set in bold, from and to in its text.
export interface CardFound {
  start: number;
  clip?: string;
  bold: [number, number][] | null;
}

// One line of a caption, the way the render lays it out.
export interface CaptionLine {
  words: Word[];
}

export interface CaptionCue {
  start: number;
  end: number;
  lines: CaptionLine[];
  // Where it appears and goes on the episode's clock, which the clip
  // timeline draws it by.
  from: number;
  to: number;
  // Where the playhead stands for its start and for its end, see
  // CaptionView.Up in engine/episode.go.
  up: [number, number];
  // When the word the caption begins on and the word it ends on start in
  // the episode. A caption moved by hand is kept against these.
  first?: number;
  last?: number;
  // The caption appears, or goes, where it was put by hand.
  startMoved?: boolean;
  endMoved?: boolean;
}

// The caption look, with every measure as a share of the frame height.
export interface CaptionStyle {
  font: string;
  // The face the captions ask for when the machine does not have it, and
  // font is then the one they are drawn in instead.
  missing?: string;
  // The em size to draw at, as a share of the frame height, and the space
  // from one line to the next as a share of that size.
  size: number;
  lineHeight: number;
  // The size the caption style asks for, which is what the control shows.
  chosenSize: number;
  bold: boolean;
  // How libass draws the face at that bold, see engine.Thickening: the
  // face's own weight, which the browser draws it at, and how much libass
  // grows every letter, as a share of the em.
  weight?: number;
  thicken?: number;
  marginV: number;
  marginH: number;
  padX: number;
  padY: number;
  radius: number;
  primary: string;
  box: string;
  highlight: boolean;
  highlightColour: string;
  // The switches of the captions column: captions burned in at all, and the
  // box behind them. The box keeps its colour while it is off.
  text: boolean;
  boxOn: boolean;
}

export type CaptionSwitch = "text" | "box" | "highlight";

// What the mark at the head of the captions group offers: "back" puts the
// captions back as they start out, "were" puts them back as they were
// before that, with what that puts back for its title, and nothing offers
// neither. The Go side decides it, see CaptionsHead in captionsback.go.
export interface CaptionsHead {
  offers: "back" | "were" | "";
  font?: string;
  size?: number;
  y?: number;
}

export interface CaptionsView {
  captions: CaptionCue[] | null;
  style: CaptionStyle;
  // What the captions were made from, by name: the video preview asks the
  // Go side to draw them by it, the way the render burns them in, see
  // lib/frames/captions.ts.
  track?: string;
  // The clip's pieces the captions were made for, whose clock they are on.
  // A clip that was changed has its new pieces before its new captions, and
  // the captions are put in the episode by these until those arrive.
  pieces?: { start: number; end: number; part: number; rotate?: number }[];
  // On a step of a drag, captions are only the ones laid out again near
  // what the hand changed, and this says how they go with the captions
  // the clip timeline holds, see spliced in lib/splice.ts.
  splice?: Splice;
  // In the answer to an edit in the caption box, the words of the
  // captions before it that these name by another key, each old key
  // beside its new one, empty for a word the edit took out.
  moved?: Record<string, string>;
}

// The answer to an edit in the caption box: the clip, and its captions as
// the edit left them.
export interface WordAnswer {
  clip: ClipEntry;
  captions: CaptionsView | null;
}

// How the captions of a step of a drag go with the captions held from
// before: the first head of those, then the captions sent, then those from
// tail on, later on the clip's clock by shift seconds. See Splice in
// engine/captionsnear.go.
export interface Splice {
  head: number;
  tail: number;
  shift: number;
}

// The window of a video: the part of it a search reads, and how long it
// was made.
export interface KeptWindow {
  from: number;
  to: number;
  length: number;
}

// The window as the Go side sends it in the video's state, with what it
// and a search of it may be, see WindowView in cmd/framefairy-app/window.go.
export interface WindowView extends KeptWindow {
  // The longest a window may be and the shortest, and what sets the longest.
  most: number;
  least: number;
  by: string;
  // The clips typed for this window, 0 while the count follows it, what it
  // suggests, and what a search of it asks for.
  typed: number;
  suggested: number;
  count: number;
  // The most clips a search may ask for, and the longest Shortest may be.
  clipsAtMost: number;
  shortestAtMost: number;
  // The lengths of window at which the count suggested rises, so a drag
  // reads its count off them, see engine.SuggestedSteps.
  steps?: number[];
  // The round steps a dragged edge of the window may land on, finest
  // first, the ones the app places a window on, see dragStep in ruler.ts.
  rounds?: number[];
  // How long the clips a search asks for may be, as they are set.
  shortest: number;
  longest: number;
  // A search has read some of the window before, so Search looks there
  // again and keeps the clips there are.
  searched?: boolean;
  // How many seconds of the window are heard, and whether all of it is,
  // as the Go side counts it, so a search of it finds at once.
  heard: number;
  heardAll?: boolean;
}

export interface SourceView {
  // Which file this was read from, see EpisodeStatus.file.
  file: string;
  duration: number;
  width: number;
  height: number;
  cropWidth: number;
  cropHeight: number;
  // How wide the crop is on the picture rotated a quarter turn, where its
  // width and height have swapped.
  turnedCropWidth?: number;
  // The episode's frame rate. One step of the arrow keys on the clip
  // timeline is one frame of it.
  fps: number;
  // Where the picture's first frame begins, in seconds into the file, and
  // with it the grid its frames are on. Nought for most files.
  videoStart?: number;
  // The frames the video preview shows, the frames of the short, as the
  // engine names them, see lib/frames/movie.ts. The video preview reads
  // nothing of the file itself.
  grid?: { origin: number; start: number; num: number; den: number; count: number };
  // The sound's samples a second and its channels, nought for a video
  // with no sound.
  soundRate?: number;
  soundChannels?: number;
}

// How a clip stands online, in all and at one service, see the stands in
// cmd/framefairy-app/uploads.go.
export type UploadStand = "unconnected" | "ready" | "waiting" | "uploading" | "scheduled" | "online" | "failed";

export interface UploadView {
  title: string;
  description: string;
  // The words are not the ones proposed any more, and they are being
  // written.
  edited?: boolean;
  writing?: boolean;
  // The description is being rewritten, and it was, so what goes back
  // first is the one from before.
  polishing?: boolean;
  polished?: boolean;
  // When it goes online, none for at once, or once it is, when that was,
  // and the same in words.
  day?: string;
  time?: string;
  when?: string;
  seen: string;
  stand: UploadStand;
  places: UploadPlace[];
  // It has a day, or is still at a service that shows it on one, so there
  // is something to take back.
  asked?: boolean;
}

export interface UploadPlace {
  service: "youtube" | "instagram";
  title: string;
  account?: string;
  // It goes there, or, of a short that is online there, it goes there
  // once more.
  on: boolean;
  stand: UploadStand;
  link?: string;
  error?: string;
}

// What a person changed in the Upload panel, see UploadChange in
// uploads.go.
export interface UploadChange {
  title?: string;
  description?: string;
  // The words a step back: the description from before it was polished, or
  // else the words proposed.
  back?: boolean;
  service?: string;
  on?: boolean;
  // No day is Now.
  day?: string;
  time?: string;
  seen?: string;
}

// The days shorts go online on, see uploaddays.go.
export interface UploadDays {
  days: UploadDay[];
  at: string;
  free: number;
  spread: boolean;
}

export interface UploadDay {
  date: string;
  label: string;
  short: string;
  today?: boolean;
  past?: boolean;
  items: UploadDue[];
}

export interface UploadDue {
  video: string;
  plan: string;
  clip: string;
  key: string;
  title: string;
  name: string;
  mine?: boolean;
  time: string;
  stand: UploadStand;
  picture?: string;
}

export interface UploadChoice {
  value: string;
  label: string;
}

export interface UploadChoices {
  days: UploadChoice[];
  times: UploadChoice[];
}

export interface ClipEntry extends ClipView {
  key: string;
  plan: string;
  cropLefts: number[];
  // What of the clip's pieces the video's transcript has not heard yet,
  // which has no captions until it is. The app hears it by itself, and
  // the entry changes as the words land, so its captions are asked for
  // again, issue #745.
  unheard?: [number, number][];
  // The name the video preview asks the dress of the clip's frames by,
  // see Framing.name.
  framing?: string;
  // The name of the captions drawn over the clip's frames, which the
  // frames are dressed with from the first ask, none for a clip with no
  // word said in it, see ClipEntry.Track.
  track?: string;
  // Where the crop glides, each glide from a circle into the next cut to a piece, worked
  // out by the engine, see engine.Glides.
  glides?: GlideSpan[];
  // Where the playhead is on the clip, as the engine says: on it from the
  // first moment, at its end from the second, and off it again from the
  // third, see SourceInfo.Places.
  places?: [number, number, number];
  // What it says online and how it stands there, none for a clip nobody
  // asked to upload yet.
  upload?: UploadView;
  // On the answer to an edit, when the edit was written, on the clock a
  // video's state is read by, see VideoState.
  rev?: number;
  // On the answer to an edit, where I and O make no clip now, see
  // Marking.taken.
  taken?: [number, number][];
  // On a clip in a state sent, what it holds, see VideoState.order.
  hash?: string;
}

// What the workspace shows of one video, read at one moment and sent
// whole as the video's work goes on, issue #606: its status, its clips,
// how often each part was searched and its jobs, see VideoState in
// cmd/framefairy-app/videostate.go. Of two, the one with the larger rev
// was read later, and its clips hold every clip a job of rev before it
// had said it wrote.
export interface VideoState {
  video: string;
  rev: number;
  status: EpisodeStatus;
  clips: ClipEntry[];
  jobs: Job[];
  // The video's window, or none while the video cannot be read.
  window?: WindowView | null;
  // Go's stamp of the cards of what the video says, the transcript
  // search's: they are read again when it changes, and only then.
  cards?: string;
  // How many seconds removed work, a search or a clip made by hand that
  // stopped, can be put back before Go forgets it, see removalTime in
  // cmd/framefairy-app/removal.go.
  putBack?: number;
  // The key of the clip chosen, by a hand or by the Go side, or nothing.
  chosen?: string;
  // The clip chosen when I or O asked for it, or none when the clip
  // chosen was chosen any other way, see MadeView.
  made?: MadeView | null;
  // Where I and O can make a clip, see engine.MarkingOf, or none while
  // the video's length is not known.
  marking?: Marking | null;
  // What of the video is heard, see HeardView.
  heard: HeardView;
  // The clip chosen as it will be once one of its parts is rotated a
  // quarter further, see Turns, left out of a state sent when the
  // window has it as it is.
  turns?: Turns;
  // In a state sent, every clip by its key and its hash, while clips
  // holds only those that changed, each with its hash, or kept when not
  // one changed and the state holds neither. A state read by a call
  // holds every clip and neither. lib/sent.ts makes a state sent whole,
  // and what hears it never sees these, see onVideoState.
  order?: ClipMark[];
  kept?: boolean;
}

// The clip I or O asked for while it is the clip chosen, see MadeView in
// cmd/framefairy-app/videostate.go. The playhead is on it from the state
// that chooses it, and goes to at while paused, once that is known.
export interface MadeView {
  key: string;
  at?: number;
}

// The clip chosen as it will be once one of its parts is rotated a
// quarter further, a turn for each part, worked out by the engine's own
// rule, see Turns in cmd/framefairy-app/edits.go. R turns the video
// preview by it in the frame it is pressed in.
export interface Turns {
  // The key of the clip chosen, or nothing.
  clip: string;
  parts: Turn[];
}

// The clip a part was rotated in, with how each of its parts turns now,
// see RotatedClip in edits.go.
export interface RotatedClip {
  clip: ClipEntry;
  turns: Turns | null;
}

// The clip chosen with the part part rotated a quarter further.
export interface Turn extends Framing {
  part: number;
  rotations: Rotation[];
}

// What of a video is heard, as the Go side says it, see HeardView in
// cmd/framefairy-app/videostate.go. saved is what the transcript on disk
// holds, heard what is heard, saved or still being heard, which only ever
// grows, and unheard what heard does not hold yet, the parts a search
// cannot look in.
export interface HeardView {
  saved: [number, number][];
  heard: [number, number][];
  unheard: [number, number][];
  // The part of unheard Transcribe whole video works on, the one it hears
  // or the one it hears next, or null while the whole video is not being
  // transcribed.
  whole?: [number, number] | null;
}

// A clip in a state sent, by its key and its hash, see VideoState.order.
export interface ClipMark {
  key: string;
  hash: string;
}

// Where in a video I and O can make a clip: I, which starts one, at a
// moment before inBefore, and O, which ends one, from outFrom on, and
// neither in a stretch taken, a clip or one on its way, from and to.
export interface Marking {
  inBefore: number;
  outFrom: number;
  taken: [number, number][];
}

export interface EngineEvent {
  kind: string;
  stage?: string;
  text: string;
  fraction: number;
  remaining: number;
  // The second of the episode the work has reached, where that means
  // anything, and where the part of the episode it covers began. A
  // transcription sets them on every chunk it hears.
  covered?: number;
  from?: number;
  // How many clips a search has written to its plan so far.
  found?: number;
  // On an "underway" event, every clip the job has on the way and whether
  // that is all still to come. The job carries the same, see Job.
  underway?: Underway[];
  whole?: boolean;
  duration?: number;
  elapsed: number;
  time: string;
}

// A job that was running when the app last stopped is "interrupted": its
// record in the work folder says so, and Continue carries it on. One
// called off by hand with Cancel or Stop transcribing that keeps what it
// did is "stopped", and Continue carries it on the same way. One of
// these, or one that failed, is "settled" once it is taken care of:
// carried on by a new job, its row removed, or its video taken out of the
// library. A job called off whose work nothing carries on is
// "cancelled". See docs/JOBS.md.
export type JobState =
  | "queued"
  | "running"
  | "done"
  | "failed"
  | "cancelled"
  | "interrupted"
  | "stopped"
  | "settled";

// Where a search or a render is: waiting for its turn, hearing the
// episode, finding clips, or rendering them. A job called off with
// Cancel ends in the step "stopped", in its record too.
export type JobStep =
  | "waiting"
  | "hearing"
  | "finding"
  | "framing"
  | "fitting"
  | "rendering"
  | "failed"
  | "stopped";

// A clip on its way into the list: proposed, by the model or at the
// playhead with I or O, and not written yet. Every job that makes clips
// says which it has on the way the same way, so every clip comes in the
// same way. n is which of its job's clips it is, and stays while its step
// and its edges change. A clip made by hand is at the playhead, start and
// end the same, until the words there are known.
export interface Underway {
  // What of it is kept, from and to, once its pauses are cut, before its
  // crop is placed.
  pieces?: [number, number][];
  n: number;
  start: number;
  end: number;
  title?: string;
  step: JobStep;
  // The key it will have in the clip list once it is written.
  clip?: string;
}

// What a job says while it runs, see StepLine in cards.go: the step in
// the app's words, the time left when the work can say, and how far it
// has come, from 0 to 1, or -1 when it cannot say.
export interface StepLine {
  what: string;
  left: string;
  fraction: number;
  // Told to stop and not stopped yet: it says Stopping, keeps its fill and
  // stops moving.
  still?: boolean;
}

// A clip on its way into the clip list, as its card shows it, from a
// search or from I and O alike, see CardView in cards.go.
export interface CardView extends StepLine {
  key: string;
  job: string;
  n: number;
  start: number;
  end: number;
  // What the range picker and the clip timeline draw of it: its pieces,
  // what of it is kept once its pauses are cut, or where it is guessed to
  // lie until they are known.
  span: [number, number][];
  guessed?: boolean;
  title: string;
  step?: JobStep;
  stopped?: boolean;
  failed?: boolean;
  error?: string;
  byHand?: boolean;
  // The one card of a running search that wears the search's fill.
  carries?: boolean;
}

export interface Job {
  id: string;
  episode: string;
  kind: "search" | "render" | "clip" | "transcribe" | "model" | "llm" | "words" | "polish" | "upload";
  label: string;
  state: JobState;
  error?: string;
  result?: string;
  // What a render is of, from the moment it is queued. No clips means the
  // whole plan.
  plan?: string;
  clips?: string[];
  last?: EngineEvent;
  progress?: EngineEvent;
  queued: string;
  lane: Lane;
  // What the job keeps from changing while it waits or runs, the language
  // model and the speech model, as the Go side decides, see holdsOf in
  // setup.go.
  holds?: ("language" | "speech")[];
  // Where a search or a render is, empty for a job with no steps.
  step?: JobStep | "";
  // The window of a search, or the part a transcription hears: a part of
  // a clip or the stretch around one, issue #745. To is 0 for the end of
  // the episode.
  from?: number;
  to?: number;
  // A clip made by hand: the moment I or O was pressed at, whether it was
  // O, and the id it is written under, which its card is known by from
  // the start, see engine.NextHandClipID.
  at?: number;
  backward?: boolean;
  clipId?: string;
  // How many clips the job has written, from the event that says which
  // it has on the way, its cards, so the two always add up.
  written?: number;
  // For a search, the key of every clip it has had on the way, in the
  // order they came, so its rows keep their places, see Job.Named.
  named?: string[];
  // What the job's row says while it runs, and the card of each clip it
  // has on the way, worked out by the Go side as the job is sent, see
  // cards.go.
  line?: StepLine;
  cards?: CardView[];
  // For a search that carries on one that stopped, how many clips that
  // one had written, so it did not find nothing.
  carried?: number;
  // How many clips a search was asked for, and how short they may be.
  count?: number;
  min?: number;
  // The answer is read to its end: every clip still to come has its
  // card, so no row is held open for one the model did not name.
  whole?: boolean;
  // A search that stopped whose window the video's window was moved off,
  // so it is set aside, see markAside in window.go.
  aside?: boolean;
  // For a search that is over or stopped, how it ended, as the Go side
  // says it, see engine.SearchEnded: "found", "nothing", "silent",
  // "short", "hearing" or "finding".
  ended?: "found" | "nothing" | "silent" | "short" | "hearing" | "finding";
  // For work that stopped and was removed, how its removal stands, see
  // removal.go: the moment it is forgotten, in milliseconds since the
  // epoch and 0 while a hand holds its row, then how many seconds are
  // left, and how many it had in all.
  away?: { until: number; left: number; whole: number };
  // For work that runs, that it was told to stop and has not ended yet,
  // from the moment it was told, see Job.Stopping in jobs.go.
  stopping?: boolean;
  // Relaunch waits for the job while it runs or waits its turn, as the Go
  // side says, see Job.Waits there.
  waits?: boolean;
  // Grows with every change to any job. Of two snapshots of a job, the one
  // with the larger number is the later one.
  seq?: number;
  // The rest of the record the job holds, see Job in jobs.go. A job read
  // back as the app starts has them all, a job started since only what
  // the app asked for. Nothing here reads them.
  max?: number;
  replan?: boolean;
  pass?: number;
  silent?: boolean;
  preview?: boolean;
  done?: string[];
  asked?: string;
  steps?: { step: string; from: string; to?: string }[] | null;
  // On the answer to I or O, where I and O make no clip now, see
  // Marking.taken.
  taken?: [number, number][];
}

// The lanes the Go side runs work in, one job at a time in each: the
// speech model, the language model, ffmpeg rendering, and ffmpeg placing
// the crop of a clip made by hand.
export type Lane = "hearing" | "finding" | "rendering" | "framing" | "uploading";

export interface PlanRequest {
  From: number;
  To: number;
  Count: number;
  Min: number;
  Max: number;
  Replan: boolean;
}

export interface RenderRequest {
  Plan: string;
  Clips: string[];
  Preview: boolean;
}

// One speech model that can be installed, as the setup and the settings
// see it. The engine holds the list, so a new model is one entry there and
// nothing here changes.
export interface SpeechModel {
  name: string;
  title: string;
  about: string;
  maker: string;
  languages: string;
  // What it is to download and on disk once it is there, in bytes. Said
  // before anything starts.
  download: number;
  // The one the app offers when nobody has chosen.
  recommended: boolean;
  installed: boolean;
  // Whether the app hears with it: the first one installed, or the first
  // one offered while none is.
  inUse: boolean;
  // How it stands picked in the list, with no folder named by hand.
  standing: Standing;
}

// How a choice of model stands at rest, as the Go side judges it, see
// cmd/framefairy-app/standing.go. state is whether it can do its work
// now, says what the line under the choice says, in the settings' words,
// and detail the problem or the folder it names.
export interface Standing {
  state: "ok" | "warn" | "err";
  says: "cloud" | "fetch" | "ready" | "folder" | "problem";
  detail?: string;
}

// One model that can find clips. A model runs from memory, so what decides
// whether a machine can have one is not the download but what it takes to
// run.
export interface LanguageModel {
  name: string;
  title: string;
  // Who made it. A list of models is read by maker first: Google's Gemma
  // and Meta's Llama are the same kind of thing from two houses.
  maker: string;
  about: string;
  // Bytes to fetch, and bytes of memory to run.
  download: number;
  needs: number;
  url: string;
  installed: boolean;
  // What this machine can do with it: "fits", "tight", "too big", or
  // "unknown" where the machine would not say how much memory it has.
  fit: "fits" | "tight" | "too big" | "unknown";
  // Whether this is the one to offer this machine, which is the largest it
  // can hold. It belongs to the machine and not to the model.
  recommended: boolean;
  // Whether clips are found with it: the file named in the settings, or
  // with none named the only one there is.
  inUse: boolean;
  // How it stands as the one clips are found with.
  standing: Standing;
}

// One row of a list of models, as the list draws it. Speech models and
// language models are the same kind of thing on screen, so they are one
// component and each screen says what to put in the row.
export interface ModelRow {
  name: string;
  // What the install of it is called, which is the model's own title. What
  // the row shows may say more, like who made it.
  label: string;
  title: string;
  // What it is, for whoever asks: the title of its name.
  about: string;
  // The columns of its row: who made it, the memory it needs where that is
  // known, and its size, to download and on the disk alike.
  maker: string;
  memory: string;
  size: string;
  installed: boolean;
  // Whether it is the one in use, where there is a choice. Left out where
  // there is none, and then being installed is being in use.
  inUse?: boolean;
  // A word about this model on this machine, where there is one, the
  // title of the memory it needs.
  note?: string;
  // Whether that word is a warning rather than a fact, which the memory
  // it needs then wears.
  warn?: boolean;
}

// A service shorts are uploaded to, and the account connected there, see
// Account in engine/accounts.go.
export interface Account {
  service: "youtube" | "instagram";
  title: string;
  connected: boolean;
  name: string;
  // Whether it keeps a short until its day, so the app need not be open.
  keeps: boolean;
  // Where a person gets what connects it.
  keysAt: string;
}

// What is typed to connect an account: the client of YouTube, or the
// token of Instagram.
export interface Credentials {
  clientId: string;
  clientSecret: string;
  token: string;
}

// A company whose API can find clips, and a model of theirs the app offers
// by name. Which company a model in the cloud belongs to decides whose key
// it needs.
export interface Provider {
  name: string;
  title: string;
  // The variable the command line reads the key from.
  env: string;
  // Where a person gets a key.
  keysAt: string;
}

export interface CloudModel {
  model: string;
  title: string;
  provider: string;
}

// What a new copy of the app still needs before it can make a short. Two
// things are needed and only one of them is a question: speech is always
// local and finding clips is a choice between an API key and a local
// model.
export interface SetupState {
  speech: SpeechModel[];
  hasSpeech: boolean;
  language: LanguageModel[];
  // What this machine has, in bytes, or zero where it would not say.
  memory: number;
  planner: "local" | "api" | "";
  // The model in the cloud the settings name, and the company it belongs
  // to, as the Go side works it out.
  apiModel: string;
  provider: string;
  providers: Provider[];
  cloud: CloudModel[];
  // Whether a key can be found, for each company. Never a key itself.
  // Where each company's key is found, "keychain" or "environment", and
  // empty or missing when there is none.
  keys: Record<string, string>;
  // Each key in short, like sk-ant-api03...MwAA, and empty when it cannot
  // be said.
  keyHints?: Record<string, string>;
  // Whether a key can be found for the company of the model named.
  hasKey: boolean;
  hasLocalModel: boolean;
  // How a model in the cloud stands, by the name of its company, and how
  // the speech model in use stands.
  cloudStanding: Record<string, Standing>;
  speaking: Standing;
  // Whether llama-server can be found. A model without it is a very large
  // file that answers nothing.
  hasServer: boolean;
  // Whether anybody has answered the one question. Until then the planner
  // is a default rather than a decision.
  chosen: boolean;
  ready: boolean;
  // Whether the app opens on its setup rather than on the workspace, as
  // the Go side decides it.
  needsSetup: boolean;
  // The job of a model install in hand, so the app, opened again while one
  // runs, picks it up rather than starting a second.
  installing?: string;
  // The person's home folder, which a path from ~ is written out in full
  // from, see shownPath.
  home?: string;
  // Where the models are kept, in full, as the engine has it.
  modelsDir?: string;
}

export const api = {
  platform: () => call<string>("Platform"),
  // Lines for the app's own log, each with the moment it was said, in ms
  // since 1970, its level and the video it is about, see lib/said.ts.
  said: (lines: { at: number; text: string; level?: string; video?: string; act?: string; toast?: boolean }[]) => call<void>("Said", lines),
  // What the person did, said at once so the Go side's lines for it carry
  // its id, see lib/said.ts.
  acted: (act: { id: string; at: number; what: string; video?: string }) => call<void>("Acted", act),
  // Writes a report of a problem to the Desktop and shows it in Finder,
  // and gives its path, see screens/Report.svelte. Without a video it
  // names the one last worked on in the app.
  reportProblem: (what: string, video: string) => call<string>("ReportProblem", what, video),
  // Opens the report window, or brings it forward when it is open, see
  // bugs.go. how is what was clicked, for the log.
  openReport: (how: string) => call<void>("OpenReport", how),
  reportAbout: (text: string) => call<void>("ReportAbout", text),
  reportWindowOpen: () => call<boolean>("ReportWindowOpen"),
  // The draft of a report, what is written and the pictures attached,
  // kept until a report is made from it.
  reportDraft: () => call<ReportDraft>("ReportDraft"),
  saveReportText: (text: string) => call<void>("SaveReportText", text),
  // Asks for pictures in the system's open box and attaches them. A
  // pasted picture comes as its bytes in base64.
  attachPictures: () => call<ReportDraft>("AttachPictures"),
  attachPasted: (name: string, data: string) => call<ReportDraft>("AttachPasted", name, data),
  removePicture: (id: string) => call<ReportDraft>("RemovePicture", id),
  putBackPicture: (id: string) => call<ReportDraft>("PutBackPicture", id),
  clearReport: () => call<ReportDraft>("ClearReport"),
  // Starts recording what the person says into field, which is at place,
  // and gives the recording's number. Only that field ends it. What is said is written down while it is said,
  // see onDictation, and stopping gives every piece of it. Cancelling
  // drops it. See listen.go.
  listen: (field: string, place: string) => call<number>("Listen", field, place),
  stopListening: (field: string) => call<Dictation>("StopListening", field),
  cancelListening: (field: string) => call<void>("CancelListening", field),
  // Settles the words shown as being heard, text, as the piece after the
  // first pieces the window has, when the person clicks into them.
  settleListening: (recording: number, pieces: number, text: string) => call<void>("SettleListening", recording, pieces, text),
  // Cuts what is being said where something is typed at its end, after
  // the first pieces the window has. What came before is the next piece.
  breakListening: (recording: number, pieces: number) => call<void>("BreakListening", recording, pieces),
  licences: () => call<LicenceNotice[]>("Licences"),
  licenceText: (name: string) => call<string>("LicenceText", name),
  // Where macOS put the title bar and its buttons, in whole CSS pixels, or
  // zeros where the system draws its own title bar.
  chrome: (window: ChromeWindow) => call<Chrome>("Chrome", window),
  // The episodes opened last, newest first, at most n.
  opened: (n: number) => call<string[]>("Opened", n),
  openEpisode: (path: string) => call<void>("OpenEpisode", path),
  // A clip chosen by a hand, answered with the rev it was kept at, see
  // EpisodeSession.pick. Every other clip chosen the Go side chooses.
  chooseClip: (path: string, key: string) => call<VideoState>("ChooseClip", path, key),
  // Whether the video plays: the Go side chooses a search's clips only
  // while it is paused.
  playing: (path: string, playing: boolean) => call<void>("Playing", path, playing),
  // A hand at work in the clip timeline or the transcript cards: the Go
  // side then chooses none of the clips of the search that runs, so what
  // the hand works in stays where it put it, see AtWork in choose.go.
  atWork: (path: string) => call<void>("AtWork", path),
  // The window put back where the app places it, a double-click on its
  // marks, as a step undo takes back, answered with the state after it.
  placeWindow: (path: string) => call<VideoState>("PlaceWindow", path),
  // The window as a hand moved it, a step that undo takes back when
  // byHand, answered with the state after it, whose window the Go side
  // fitted to what a search can read.
  chooseWindow: (path: string, from: number, to: number, length: number, byHand: boolean) =>
    call<VideoState>("ChooseWindow", path, from, to, length, byHand),
  getSettings: () => call<Settings>("GetSettings"),
  training: () => call<TrainingStatus>("Training"),
  clearTraining: () => call<void>("ClearTraining"),
  appLog: () => call<LogStatus>("AppLog"),
  // Whether Settings is open, so the log is sent to it as it is written,
  // see onAppLog.
  watchAppLog: (on: boolean) => call<void>("WatchAppLog", on),
  showAppLog: () => call<void>("ShowAppLog"),
  // Every file of the log goes, and what comes back is the new one, which
  // holds the line that says so.
  removeAppLog: () => call<LogStatus>("RemoveAppLog"),
  // What changed in the settings, and only that, see SaveSettings.
  saveSettings: (changed: Partial<Settings>) => call<void>("SaveSettings", changed),
  // How many clips a search looks for and how long they may be, as typed
  // in the workspace of the video at path, beside the episode they are
  // about, and kept for the next one. A target of 0 follows the window.
  // typed names the field typed in, "target", "min" or "max". The Go
  // side holds each to what it may be, and answers with the state after.
  setSearch: (path: string, target: number, min: number, max: number, typed: "target" | "min" | "max") =>
    call<VideoState>("SetSearch", path, target, min, max, typed),
  checkSetup: () => call<Check[]>("CheckSetup"),
  // What a new copy of the app still needs, and the three ways to answer
  // it. Setup only reads, the other three change something.
  setup: () => call<SetupState>("Setup"),
  installSpeechModel: (name: string) => call<Job>("InstallSpeechModel", name),
  installLanguageModel: (name: string) => call<Job>("InstallLanguageModel", name),
  // Takes a model off the machine to give its room back. It refuses while
  // one is being installed, or while the work that reads it runs.
  removeSpeechModel: (name: string) => call<void>("RemoveSpeechModel", name),
  removeLanguageModel: (name: string) => call<void>("RemoveLanguageModel", name),
  // Makes an installed model the one clips are found with, and says the
  // path it is found at.
  useLanguageModel: (name: string) => call<string>("UseLanguageModel", name),
  // Puts a key in the keychain under the company it is for.
  saveAPIKey: (provider: string, key: string) => call<void>("SaveAPIKey", provider, key),
  // The accounts shorts are uploaded to, see accounts.go. connectAccount
  // answers once the service took it, for YouTube after a sign-in in the
  // browser, or once cancelConnecting called it off.
  accounts: () => call<Account[]>("Accounts"),
  connectAccount: (service: string, credentials: Credentials) => call<void>("ConnectAccount", service, credentials),
  cancelConnecting: () => call<void>("CancelConnecting"),
  disconnectAccount: (service: string) => call<void>("DisconnectAccount", service),
  openAccountPage: (service: string) => call<void>("OpenAccountPage", service),
  // A clip's short going online, see uploads.go. Each answers with the
  // clip as it is then.
  openUpload: (path: string, plan: string, clip: string) => call<ClipEntry>("OpenUpload", path, plan, clip),
  changeUpload: (path: string, plan: string, clip: string, change: UploadChange) =>
    call<ClipEntry>("ChangeUpload", path, plan, clip, change),
  // Keeps the description as it is being typed and dictated, for when the
  // app closes on it.
  keepUploadDraft: (path: string, plan: string, clip: string, text: string) => call<void>("KeepUploadDraft", path, plan, clip, text),
  // Rewrites the description so that it reads well.
  polishUpload: (path: string, plan: string, clip: string) => call<ClipEntry>("PolishUpload", path, plan, clip),
  upload: (path: string, plan: string, clip: string) => call<ClipEntry>("Upload", path, plan, clip),
  uploadOn: (path: string, plan: string, clip: string, day: string) =>
    call<ClipEntry>("UploadOn", path, plan, clip, day),
  takeUploadBack: (path: string, plan: string, clip: string) => call<ClipEntry>("TakeUploadBack", path, plan, clip),
  openLink: (path: string, plan: string, clip: string, service: string) =>
    call<void>("OpenLink", path, plan, clip, service),
  openTerms: () => call<void>("OpenTerms"),
  // The days of the shorts of every video, from days after today on, see
  // uploaddays.go.
  uploadDays: (path: string, from: number) => call<UploadDays>("UploadDays", path, from),
  uploadChoices: () => call<UploadChoices>("UploadChoices"),
  spreadUploads: (path: string) => call<void>("SpreadUploads", path),
  putSpreadBack: (path: string) => call<void>("PutSpreadBack", path),
  setUploadTime: (at: string) => call<void>("SetUploadTime", at),
  // The Licence row in the settings, see licence.go. saveLicence checks a
  // licence key and keeps it in the keychain, and an empty one removes the
  // kept one. takeLicenceLink hands over, once, what became of the key a
  // framefairy:// link brought.
  licence: () => call<LicenceState>("Licence"),
  saveLicence: (key: string) => call<LicenceState>("SaveLicence", key),
  takeLicenceLink: () => call<LicenceLink>("TakeLicenceLink"),
  // Puts text on the clipboard: the key ID, for support.
  copy: (text: string) => call<void>("Copy", text),
  // Opens the page where the company makes keys, in the browser.
  openKeysPage: (provider: string) => call<void>("OpenKeysPage", provider),
  // Names the model in the cloud, and with it the company.
  chooseCloudModel: (model: string) => call<void>("ChooseCloudModel", model),
  choosePlanner: (planner: "local" | "api") => call<void>("ChoosePlanner", planner),
  library: () => call<EpisodeStatus[]>("Library"),
  // The state of a video as it is now, see VideoState.
  state: (path: string) => call<VideoState>("State", path),
  // The next state of a video sent with every clip, see lib/sent.ts.
  sendWhole: (path: string) => call<void>("SendWhole", path),
  addEpisodes: () => call<Added>("AddEpisodes"),
  // Which files the app takes as videos, in words, from the one list there
  // is, VideoExtensions in engine/episode.go.
  videoNames: () => call<string>("VideoNames"),
  // Asks for a folder and says which one, or nothing when it was cancelled.
  chooseFolder: (title: string) => call<string>("ChooseFolder", title),
  // Loads the local model for the first search of an episode while the
  // transcript is still on its way. Nothing comes back and nothing waits.
  // Where the transcription stops for now: the end of the window the first
  // search is waiting for. The speech model's chunk is cut exactly there.
  // 0 lets go, and a transcription that had stopped there carries on.
  removeEpisode: (path: string, deleteWork: boolean) =>
    call<void>("RemoveEpisode", path, deleteWork),
  source: (path: string) => call<SourceView>("Source", path),
  // A search asked for before the transcript covers its window is held by
  // the interface until it does. These note it with the episode, and take
  // the note away when it is called off, so an app closed in that wait
  // leaves the episode saying so.
  captions: (path: string, plan: string, clip: string) => call<CaptionsView>("Captions", path, plan, clip),
  // The moment of the episode a share of a clip shows, the share of the
  // clip as it plays, its cuts taken out. The number keys put the playhead
  // there, see engine.ShareTime.
  shareOfClip: (path: string, plan: string, clip: string, share: number) =>
    call<number>("ShareOfClip", path, plan, clip, share),
  // The captions of a clip on its way, laid out as they will be once it is
  // written, or null until its job knows what it keeps.
  arrivingCaptions: (job: string, n: number) =>
    call<CaptionsView | null>("ArrivingCaptions", job, n),
  // What a gesture on the clip timeline makes of a clip, worked out by
  // the engine while the hand moves and saved by reshape when it lets go,
  // so what is drawn is what is saved. See engine/shape.go.
  // track is the track of the captions held, which the answer's captions
  // are put together with, see Splice.
  shape: (path: string, plan: string, clip: string, g: Gesture, track = "") =>
    call<Shaped>("Shape", path, plan, clip, g, track),
  // The playhead where the hand took hold and where the gesture left it,
  // so an undo takes the playhead back with the clip.
  reshape: (path: string, plan: string, clip: string, g: Gesture, playhead: [number, number]) =>
    call<ClipEntry>("Reshape", path, plan, clip, g, playhead),
  fonts: () => call<CaptionFont[]>("Fonts"),
  captionStart: () => call<CaptionStart>("CaptionStart"),
  render: (path: string, req: RenderRequest) => call<Job>("Render", path, req),
  // Search: looks for clips in a window, hearing the episode that far first.
  // click names the press, so a Cancel pressed after it stops it whichever
  // of the two reaches the Go side first, see stopClipWork.
  search: (path: string, req: PlanRequest, click: string) => call<Job>("Search", path, req, click),
  // Continue: carries on a search or a render that stopped. click as for
  // search, "" where no Cancel can follow it.
  continueJob: (id: string, click: string) => call<Job>("Continue", id, click),
  // Transcribe whole video in a video's menu: hears it to its end, with no
  // search after. Asked again while it runs, it gives the job that runs.
  transcribe: (path: string) => call<Job>("Transcribe", path),
  // Export transcript: the words of the whole video with every correction
  // made in a clip's caption box, as text or as subtitles, saved where the
  // system's save box says. Gives where, or "" when the box was cancelled.
  exportTranscript: (path: string, format: TranscriptFormat) =>
    call<string>("ExportTranscript", path, format),
  // Cancel at the head of the clip list: stops all the work on the clips
  // of an episode, and the search the press named click asked for, even
  // one the Go side has not heard of yet. It needs no answer to anything
  // first, so it takes effect the moment it is pressed.
  stopClipWork: (path: string, click: string) => call<void>("StopClipWork", path, click),
  makeClip: (path: string, at: number, backward: boolean) => call<Job>("MakeClip", path, at, backward),
  // What the video says, sentence by sentence, as far as it has been
  // heard, for searching it in the clip column.
  sentences: (path: string) => call<Sentence[] | null>("Sentences", path),
  // The cards that answer what is typed in the search in the clip
  // column, and the words to set in bold in each, over the cards as
  // Sentences would send them now.
  searchSaid: (path: string, typed: string) => call<CardFound[] | null>("SearchSaid", path, typed),
  // Corrects one word of the caption box of one clip, the word key names,
  // to what was typed into it.
  setWord: (path: string, plan: string, clip: string, key: string, typed: string) =>
    call<WordAnswer>("SetWord", path, plan, clip, key, typed),
  // Removes one word from the captions of one clip alone, the word of the
  // caption box key names.
  removeWord: (path: string, plan: string, clip: string, key: string) =>
    call<WordAnswer>("RemoveWord", path, plan, clip, key),
  // Removes the words of one caption from the captions of one clip alone,
  // the caption known by the moment its first word starts in the episode.
  removeCaption: (path: string, plan: string, clip: string, first: number) =>
    call<ClipEntry>("RemoveCaption", path, plan, clip, first),
  // When a caption appears or goes, where the words are a little off from
  // what is heard. word is the word it begins or ends on and at the moment,
  // both in the episode. A moment below nought puts it back where its
  // words put it. toWords puts it on the word nearest at, the way shift does.
  setCaptionTime: (
    path: string,
    plan: string,
    clip: string,
    word: number,
    edge: "start" | "end",
    at: number,
    toWords: boolean,
  ) => call<ClipEntry>("SetCaptionTime", path, plan, clip, word, edge, at, toWords),
  // The captions as they would be with a caption edge moved, worked out by
  // the engine while the hand moves and saved by setCaptionTime when it
  // lets go, so what is drawn is what is saved. Nothing is written.
  shapeCaptionTime: (
    path: string,
    plan: string,
    clip: string,
    word: number,
    edge: "start" | "end",
    at: number,
    toWords: boolean,
  ) => call<CaptionsView>("ShapeCaptionTime", path, plan, clip, word, edge, at, toWords),
  // A thumbnail added, moved or removed. A from below nought adds one at
  // to, and a to below nought removes the one at from.
  setThumbnail: (path: string, plan: string, clip: string, from: number, to: number) =>
    call<ClipEntry>("SetThumbnail", path, plan, clip, from, to),
  // A keyframe added, moved or removed. A from below nought adds one at to
  // with its crop at x, a to below nought removes the one at from, and
  // both move it with its crop.
  setCropMark: (path: string, plan: string, clip: string, from: number, to: number, x: number, glide: boolean) =>
    call<ClipEntry>("SetCropMark", path, plan, clip, from, to, x, glide),
  setCropGlide: (path: string, plan: string, clip: string, at: number, glide: boolean) =>
    call<ClipEntry>("SetCropGlide", path, plan, clip, at, glide),
  clipPlayed: (plan: string, clip: string) => call<void>("ClipPlayed", plan, clip),
  removeClip: (path: string, plan: string, clip: string, removed: boolean) =>
    call<ClipEntry>("RemoveClip", path, plan, clip, removed),
  setCrop: (path: string, plan: string, clip: string, at: number, left: number) =>
    call<ClipEntry>("SetCrop", path, plan, clip, at, left),
  // The two arrows in the crop frame's corner, see cmd/framefairy-app/cropback.go.
  resetCrop: (path: string, plan: string, clip: string, at: number) =>
    call<ClipEntry>("ResetCrop", path, plan, clip, at),
  putCropBack: (path: string, plan: string, clip: string) => call<ClipEntry>("PutCropBack", path, plan, clip),
  rotatePart: (path: string, plan: string, clip: string, at: number) =>
    call<RotatedClip>("RotatePart", path, plan, clip, at),
  setCaptionStyle: (path: string, plan: string, font: string, size: number) =>
    call<void>("SetCaptionStyle", path, plan, font, size),
  // The colour of the caption text and of the box behind it, as #rrggbb,
  // each with how opaque it is from 0 to 1, and the colour of the pill
  // behind the word being spoken. An empty colour is left alone.
  setCaptionColours: (
    path: string,
    plan: string,
    text: string,
    textOpacity: number,
    box: string,
    boxOpacity: number,
    highlight: string,
    highlightOpacity: number,
  ) =>
    call<void>(
      "SetCaptionColours",
      path,
      plan,
      text,
      textOpacity,
      box,
      boxOpacity,
      highlight,
      highlightOpacity,
    ),
  // One of the switches of the captions column: the text at all, the box
  // behind it, or the pill behind the word being spoken.
  setCaptionSwitch: (path: string, plan: string, which: CaptionSwitch, on: boolean) =>
    call<void>("SetCaptionSwitch", path, plan, which, on),
  // Where the captions sit, for every clip of every episode. Dragging the
  // box in the video preview saves it, so the next video starts there too.
  setCaptionsHeight: (path: string, y: number) => call<void>("SetCaptionsHeight", path, y),
  // What the mark at the head of the captions group offers, and its
  // clicks, see cmd/framefairy-app/captionsback.go.
  captionsHead: (path: string, plan: string, y: number) => call<CaptionsHead>("CaptionsHead", path, plan, y),
  putCaptionsBack: (path: string, plan: string) => call<void>("PutCaptionsBack", path, plan),
  putCaptionsAsTheyWere: (path: string, plan: string) => call<void>("PutCaptionsAsTheyWere", path, plan),
  // Take back the last thing done to an episode's clips, or do again what
  // was taken back. The answer names the clip it changed.
  undo: (path: string) => call<Undone>("Undo", path),
  redo: (path: string) => call<Undone>("Redo", path),
  jobs: () => call<Job[]>("Jobs"),
  cancelJob: (id: string) => call<void>("CancelJob", id),
  // Remove work that stopped, hold its time while a hand is on its row,
  // and put it back. The Go side keeps the time and forgets the work once
  // it is up. Removing and putting back answer with the video's state.
  removeWork: (id: string) => call<VideoState>("RemoveWork", id),
  holdRemoval: (id: string, held: boolean, press: number) => call<void>("HoldRemoval", id, held, press),
  putWorkBack: (id: string) => call<VideoState>("PutWorkBack", id),
  reveal: (path: string) => call<void>("Reveal", path),
  // No words take the label away, and the answer is then null.
  setLabel: (path: string, text: string, colour: string) => call<Label | null>("SetLabel", path, text, colour),
  // Updates, see docs/UPDATES.md. Following a channel looks at once, and a
  // newer build downloads by itself and waits for a restart.
  updates: () => call<UpdateState>("Updates"),
  followChannel: (channel: string) => call<UpdateState>("FollowChannel", channel),
  setUpdateMode: (mode: UpdateMode) => call<UpdateState>("SetUpdateMode", mode),
  checkForUpdates: () => call<UpdateState>("CheckForUpdates"),
  restartToUpdate: () => call<void>("RestartToUpdate"),
  // The question Cmd+Q asked taken away: the next Cmd+Q asks again.
  stayOpen: () => call<void>("StayOpen"),
  // Opens the commit the running build was made from, on GitHub.
  openCommit: () => call<void>("OpenCommit"),
};

export interface JobUpdate {
  job: Job;
}

export function onJob(fn: (u: JobUpdate) => void): () => void {
  return Events.On("job", (ev) => fn(ev.data as JobUpdate));
}

// A failure, told once by the Go side as it happens: a job of a video
// that failed while it waited or ran, or was refused as it was asked for,
// see notice.go. Its words are the Go side's, and the toast shows them.
export interface Notice {
  video: string;
  job: string;
  kind: string;
  text: string;
  // Whether the toast offers Report, for what the person cannot put
  // right alone.
  report: boolean;
}

export function onNotice(fn: (n: Notice) => void): () => void {
  return Events.On("notice", (ev) => fn(ev.data as Notice));
}

// Where macOS put the title bar and its buttons, in whole CSS pixels. All
// zeros means the system draws its own title bar, which is every other
// system, and then the stylesheet keeps its own numbers.
export interface Chrome {
  // The title bar's height, which is the height of the bar the app draws.
  bar: number;
  // The left edge of the first of those buttons and the right edge of the
  // last, so the name of what is on screen starts after them.
  left: number;
  right: number;
}

// The windows with a title bar of their own, each measured on its own:
// the app's window can be fullscreen while the report window is not.
export type ChromeWindow = "app" | "report";

// A window is told again whenever the answer changes: a resize, either
// way through fullscreen, another display, another scale, light or dark,
// or back from the Dock. The app's window on "chrome", the report window
// on "chrome-report", see chromeEvent in chrome.go. Each name is written
// out, so the test of the events in events_test.go reads it.
export function onChrome(window: ChromeWindow, fn: (c: Chrome) => void): () => void {
  if (window === "report") return Events.On("chrome-report", (ev) => fn(ev.data as Chrome));
  return Events.On("chrome", (ev) => fn(ev.data as Chrome));
}

export interface Undone {
  done: boolean;
  // The key of the clip it changed, as the clip list has it.
  clip?: string;
  // Where it put the window on the range picker, when it moved it.
  window?: KeptWindow;
  // Where it put the playhead, when the step was a gesture that moved it.
  playhead?: number;
}

// Undo and Redo in the Edit menu. The menu has the keys, so this is how
// they reach the app. The event goes to every window, and only the one
// the person is in takes it: Cmd+Z typing in the report window must not
// take back an edit of a clip in the app's window behind it.
export function onUndo(fn: (what: "undo" | "redo") => void): () => void {
  return Events.On("undo", (ev) => {
    if (document.hasFocus()) fn(ev.data as "undo" | "redo");
  });
}

// Acknowledgements in the Help menu, which is where apps keep the notices
// of the work they are made with.
// Cmd+Q heard by the Go side: "ask" while work runs and the key has to be
// pressed again, "going" once the app is on its way out.
export function onQuit(fn: (what: "ask" | "going") => void): () => void {
  return Events.On("quit", (ev) => fn(ev.data as "ask" | "going"));
}

// An account was connected or removed, or a short got another day or went
// online, in any video.
export function onUploads(fn: () => void): () => void {
  return Events.On("uploads", () => fn());
}

export function onAcknowledgements(fn: () => void): () => void {
  return Events.On("acknowledgements", () => fn());
}

// What is being written down while somebody dictates: every piece settled
// so far, in order, and what follows them, still being heard. See
// listen.go.
export interface Dictation {
  recording: number;
  // The field it is written into, see listen.
  field: string;
  said: string[];
  hearing: string;
  error?: string;
  // Why the recording stopped by itself, with said all of it.
  ended?: string;
  // Why the microphone hears nothing, while it goes on recording.
  unheard?: string;
  // How many settleListening and breakListening calls said holds.
  asked: number;
}

// How loud the microphone is while it records, from 0 for a quiet room to
// 1 for a raised voice, ten times a second. See listen.go.
export interface Loudness {
  recording: number;
  field: string;
  level: number;
}

export function onLoudness(fn: (n: Loudness) => void): () => void {
  return Events.On("loudness", (ev) => fn(ev.data as Loudness));
}

export function onDictation(fn: (d: Dictation) => void): () => void {
  return Events.On("dictation", (ev) => fn(ev.data as Dictation));
}

// A picture or a screen recording attached to a report, which the window
// shows from /report-picture?id=, a recording by a still of its first
// frame. recording is the ending it is kept under, and seconds how long it
// is.
export interface ReportPicture {
  id: string;
  name: string;
  width: number;
  height: number;
  recording?: string;
  seconds?: number;
  // Removed by the person and kept to be put back. Never true in a draft
  // the window is sent, which leaves removed pictures out.
  removed?: boolean;
}

// A report before it is made. error says why pictures just given were
// left out.
export interface ReportDraft {
  text: string;
  pictures: ReportPicture[];
  error?: string;
}

// The app's log as Settings shows it, sent while Settings watches it as
// lines are written, see watch in applog.go.
export function onAppLog(fn: (st: LogStatus) => void): () => void {
  return Events.On("applog", (ev) => fn(ev.data as LogStatus));
}

// The report window opened or closed, for Bugs in the sidebar.
export function onReportWindow(fn: (open: boolean) => void): () => void {
  return Events.On("report-window", (ev) => fn(Boolean(ev.data)));
}

// What became of files dropped on the report window.
export function onReportDraft(fn: (d: ReportDraft) => void): () => void {
  return Events.On("report-draft", (ev) => fn(ev.data as ReportDraft));
}

export function onEpisodeChanged(fn: (path: string) => void): () => void {
  return Events.On("episode", (ev) => fn(ev.data as string));
}

// What became of files given to the app, picked with Add or dropped on
// it, see Added in drop.go: the videos added, the one to open and why
// anything was left out.
export type Added = { added: string[]; open?: string; error?: string };

export function onDropped(fn: (d: Added) => void): () => void {
  return Events.On("dropped", (ev) => fn(ev.data as Added));
}

// The state of a video, sent whenever it changed, at most four times a
// second, see VideoState, and made whole, see lib/sent.ts. It is made
// whole once for everything that hears it, and the clips sent are kept
// from the first that hears on, which is the job store as the app starts.
const sentClips = new SentClips((video) => api.sendWhole(video));
const hearers = new Set<(state: VideoState) => void>();
let hearing = false;
export function onVideoState(fn: (state: VideoState) => void): () => void {
  hearers.add(fn);
  if (!hearing) {
    hearing = true;
    Events.On("video", (ev) => {
      const state = sentClips.whole(ev.data as VideoState);
      if (state) for (const hear of [...hearers]) hear(state);
    });
  }
  return () => hearers.delete(fn);
}

// What the setup and the settings show of the models, sent whole when the
// models folder changed outside the app, a model deleted in Finder or put
// there by hand, see tellSetup in reconcile.go.
export function onSetup(fn: (state: SetupState) => void): () => void {
  return Events.On("setup", (ev) => fn(ev.data as SetupState));
}

export { clock } from "./clock";

// What a machine can do with a model, in words, and whether that is a
// warning. One place, because the setup and the settings say the same
// thing and two wordings of one fact read as two facts.
//
// best is the one the machine is offered, the largest it can hold. Saying
// so never hides the warning: the best of them on a small machine is still
// tight on it, and somebody about to spend a download deserves to know.
export function fitNote(
  fit: LanguageModel["fit"],
  best = false,
): { note: string; warn: boolean } {
  switch (fit) {
    case "fits":
      return { note: best ? "Best for this machine" : "Fits this machine", warn: false };
    case "tight":
      return { note: best ? "The best of these here, and tight on it" : "Tight on this machine", warn: true };
    case "too big":
      return { note: "Too big for this machine", warn: true };
    default:
      return { note: best ? "The safest of these" : "", warn: false };
  }
}

// A model as a row of a list, in the words the setup and the settings
// both use, so one fact is never worded two ways. What a model is made of,
// how it was quantised and how many parameters it has, is for whoever asks:
// it goes in the row's title with the languages a speech model hears, and
// the row itself says who made it, what it needs and how big it is.
export function speechRow(m: SpeechModel): ModelRow {
  return {
    name: m.name,
    label: m.title,
    title: m.title,
    about: `${m.about} ${m.languages}.`,
    maker: m.maker,
    memory: "",
    size: size(m.download),
    installed: m.installed,
  };
}

export function languageRow(m: LanguageModel, pickable = false): ModelRow {
  const { note, warn } = fitNote(m.fit, m.recommended);
  const needs = memorySize(m.needs);
  return {
    name: m.name,
    label: m.title,
    title: m.title,
    about: m.about,
    maker: m.maker,
    memory: `needs ${needs} of memory`,
    size: size(m.download),
    inUse: pickable ? m.inUse : undefined,
    installed: m.installed,
    note,
    warn,
  };
}

// A size in bytes the way a download is always quoted: metric, a thousand
// bytes to the kilobyte, and never more than one decimal. Under a megabyte
// it is kilobytes, for a file as small as a log.
export function size(bytes: number): string {
  if (!isFinite(bytes) || bytes <= 0) return "";
  if (bytes < 999_500) return `${Math.max(1, Math.round(bytes / 1e3))} KB`;
  if (bytes >= 1e9) return `${(bytes / 1e9).toFixed(1)} GB`;
  return `${Math.round(bytes / 1e6)} MB`;
}

// Memory, which is counted the other way. A machine sold as 32 GB has
// 34,359,738,368 bytes of it, so quoting that as 34.4 GB would be true and
// unrecognisable: nobody would find it on the box their machine came in.
// A download counts in thousands and memory counts in 1024s, because that
// is how each of them is quoted everywhere else.
export function memorySize(bytes: number): string {
  if (!isFinite(bytes) || bytes <= 0) return "";
  const gb = bytes / (1 << 30);
  if (gb < 1) return `${Math.round(bytes / (1 << 20))} MB`;
  return `${gb >= 10 ? Math.round(gb) : Math.round(gb * 10) / 10} GB`;
}

export function errorText(err: unknown): string {
  if (err instanceof Error) return err.message;
  if (typeof err === "string") return err;
  try {
    return JSON.stringify(err);
  } catch {
    return String(err);
  }
}

// How the captions look before anybody changes them, and the heights they
// may sit at, as the Go side has them, see engine.CaptionStart. The
// interface keeps no copy of either.
export interface CaptionStart {
  font: string;
  size: number;
  // Where the captions sit, and every height they may sit at, from the
  // lowest up, as the distance from the bottom of a 1080x1920 frame.
  y: number;
  heights: number[];
  // How far apart two heights are.
  step: number;
  primary: string;
  box: string;
  highlightColour: string;
}

// The height of these nearest to y, which is where a drag of the captions
// lands, and the higher of two as near. With none, y as it is.
export function nearestHeight(heights: number[], y: number): number {
  let best: number | undefined;
  for (const h of heights) if (best === undefined || Math.abs(h - y) <= Math.abs(best - y)) best = h;
  return best ?? y;
}

// Where the playhead lands when it is stepped by words, which is what
// shift and an arrow key do.
//
// A second was what they took before, and a second is nothing in
// particular: it lands in the middle of a word as often as not, it walks
// four words at a time where someone speaks quickly and none at all across
// a pause. A word is the thing the picture is showing. The caption lights
// up the word being spoken, so stepping to the next word steps that light
// one word on, which is what the keys are for.
//
// **It is decided by which word the playhead is in, not by how far it is
// from one.** That is the whole of why this works, and comparing against a
// distance is why it did not. The playhead is not where it was put: a
// video element answers with the frame it is showing, so a playhead sent
// half a frame into a word comes back somewhere else inside that frame,
// and it can come back later than it was sent. Stepping back then measured
// the distance to the word it was already on, found it far enough, and
// sent the playhead to the same place again. That is a key that does
// nothing at all, and there was no way out of it but the mouse.
//
// Deciding by the word cannot do that, because the answer is always a
// different word from the one the playhead is in, however the clock
// rounds.
//
// **Where it lands on a word is the engine's to say,** a frame in, never
// on its edge, and which words lit together are one place, see LandOn in
// engine/landing.go. Each word comes with it, land, and with where it
// begins as a place, since.
//
// Null means there is nowhere to go: no words heard here yet, or the
// playhead is already before the first or past the last of them.
export function wordStep(all: LitWord[], at: number, back: boolean): number | null {
  const words = all.filter((w) => w.land >= 0);
  if (!words.length) return null;
  // The last word that has begun, and whether the playhead is still in it.
  let here = -1;
  for (let i = 0; i < words.length; i++) {
    if (at >= words[i].since) here = i;
    else break;
  }
  const inside = here >= 0 && at < words[here].end;
  // Back out of a word is the word before it. Back out of the silence
  // after a word is that word, because it is the one just spoken.
  const target = back ? (inside ? here - 1 : here) : here + 1;
  return words[target]?.land ?? null;
}

// Which build of the app is running, which channel it follows and how far a
// newer build has come. See docs/UPDATES.md.
export interface UpdateChannel {
  id: string;
  name: string;
  version: string;
  // A pull request that no longer merges into main. Its build can still
  // be installed.
  conflict: boolean;
  // A pull request with no build on GitHub yet.
  noBuild: boolean;
  // How the list names it.
  label: string;
}

// How a newer build comes: downloaded from GitHub, or built on this Mac.
export type UpdateMode = "" | "build";

// The line under the build, as Go says it, see updatestanding.go. The
// times are said by the window as how long ago they were, see line in
// updates.svelte.ts, and none is left out.
export interface UpdateStanding {
  // A dot is work, running or waiting to be picked up: look pulses, new
  // stands still. Something that needs a look is the triangle, warn or
  // err. ok is the check, and idle and off show nothing.
  mark: string;
  head: string;
  more: string;
  // more while work runs that Relaunch waits for.
  waiting?: string;
  // When the newest commit was built, while it waits to be signed.
  built?: string;
  // When the build being made on this Mac began, and how long the one
  // before took, in milliseconds.
  began?: string;
  took?: number;
  // When the last check ended, where it counts.
  checked?: string;
  // The dot on Updates in the sidebar, as the classes of app.css's .dot,
  // and whether the pull request followed conflicts with main.
  dot: string;
  conflict: boolean;
}

export interface UpdateState {
  version: string;
  commit: string;
  // Where the running build came from, empty for one made by make.
  channel: string;
  // Why this build does not update itself, empty when it does.
  off: string;
  channels: UpdateChannel[] | null;
  picked: string;
  follows: string;
  // The channel followed when it is not on the list any more, a pull
  // request merged or closed. Nothing downloads until another is picked.
  gone: string;
  // What became of the pull request in gone, as the channel list says:
  // merged, closed, or empty when the list does not say.
  ended: string;
  // The newest commit of the channel followed when its build has not come
  // yet, when that build ended while it waits to be signed, and the newest
  // commit when its build failed.
  building: string;
  built: string;
  unbuilt: string;
  phase: string;
  // How a newer build comes, whether this Mac can build one, whether the
  // running build was made here, and the build being made here.
  mode: UpdateMode;
  canBuild: boolean;
  here: boolean;
  step: string;
  began: string;
  took: number;
  next: string;
  nextName: string;
  nextCommit: string;
  // When the last check ended, whatever it found. Go's zero time before
  // the first.
  checked: string;
  written: number;
  total: number;
  // What went wrong in a person's words, with what to do, and what the
  // system said, as it said it, for a report. Issue #417.
  problem: string;
  detail: string;
  // Higher for every change, so the newer of an answer and an event is
  // kept.
  seq: number;
  // What the window shows of it: the name of the build running, the
  // channel followed and its name, the colour of the list, and the line
  // under the build.
  runningLabel: string;
  following: string;
  followingLabel: string;
  tone: "" | "warn" | "err";
  standing: UpdateStanding;
}

export function onUpdates(fn: (u: UpdateState) => void): () => void {
  return Events.On("updates", (ev) => fn(ev.data as UpdateState));
}

// Whether a licence key is kept, described without reading it, and
// whether what a link did waits to be shown.
export interface LicenceState {
  saved: boolean;
  about: string;
  waiting: boolean;
}

// What became of the key a link brought, LicenceLink in licence.go:
// "unlocked" the app with it, no key being kept before, the "same" key as
// the one kept, "replaced" the one kept, which before names, or "refused",
// with the reason. Empty when no link waits.
export interface LicenceLink {
  what: "" | "unlocked" | "same" | "replaced" | "refused";
  about: string;
  before?: string;
  reason: string;
}

// A framefairy://unlock link opened the app. What became of it waits on
// the Go side for takeLicenceLink.
export function onLicenceLink(fn: () => void): () => void {
  return Events.On("licence-link", () => fn());
}

// Check for Updates in the app menu, which opens the settings where the
// answer is shown.
export function onShowUpdates(fn: () => void): () => void {
  return Events.On("show-updates", () => fn());
}
