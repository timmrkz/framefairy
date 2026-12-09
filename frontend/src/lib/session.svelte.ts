// A video's session in the workspace, issue #606. It keeps the video's
// state as Go sends it, the newest there is, and says when the app chose
// another clip, once. Everything the video's work changes comes in that
// state, the clips a search wrote, how far the video is heard, what a
// render made, so nothing waits for the work to move on and reads the
// video again. See
// docs/decisions/2026-10-30-a-videos-state-in-one-session.md and
// docs/decisions/2026-11-01-every-rule-of-the-workspace-in-go.md.
import type { ClipEntry, EpisodeStatus, HeardView, Job, KeptWindow, MadeView, Marking, Turns, VideoState, WindowView } from "./api";
import type { JobStore, Work } from "./state.svelte";
import { said } from "./said";
import { unchanged } from "./unchanged";
import { equal } from "./equal";

// What the workspace does when the app chose another clip, see
// cmd/framefairy-app/choose.go, in place of before, the clip chosen until
// then. card is the card the clip was on its way as, when it was chosen
// because that card was written as it, or nothing.
export type Chose = (key: string, before: string) => void;

// fn run once ms have passed, and what calls it off.
export type After = (ms: number, fn: () => void) => () => void;

const timer: After = (ms, fn) => {
  const t = setTimeout(fn, ms);
  return () => clearTimeout(t);
};

// How long a change waits for the Go side's answer before the session
// lets go of it and of what it holds back for it, in ms. An edit or a pick
// answers in well under a second, the slowest calls in the app's logs
// in one or two, so ten is a call that is not coming: one held for
// good kept the workspace on the state before it until the app was
// started again.
export const ANSWER = 10_000;

// What a change says that was let go of, see bounded.
export class Unanswered extends Error {
  constructor() {
    super(`The change got no answer within ${ANSWER / 1000} seconds, so it may not have been saved`);
  }
}

// What a video that has not said yet what is heard of it holds: nothing.
const NOTHING_HEARD: HeardView = { saved: [], heard: [], unheard: [] };
// What a video that has not said yet how its chosen clip turns holds.
const NO_TURNS: Turns = { clip: "", parts: [] };

export class EpisodeSession {
  // The video's state, from the newest VideoState kept: null until the
  // first is in.
  status = $state.raw<EpisodeStatus | null>(null);
  // The clips of the newest state kept, each a hand changed and the Go
  // side has not answered yet as the hand left it, see edit.
  clips = $state.raw<ClipEntry[]>([]);
  // Where I and O can make a clip, from the newest state kept.
  marking = $state.raw<Marking | null>(null);
  // The clip I or O asked for while it is chosen, from the newest state
  // kept, see MadeView. Taken before the clip chosen, so whatever the
  // workspace does as the app chooses it knows it was made.
  made = $state.raw<MadeView | null>(null);
  // What of the video is heard, from the newest state kept.
  heard = $state.raw<HeardView>(NOTHING_HEARD);
  // The clip chosen as it will be once one of its parts is rotated a
  // quarter further, from the newest state kept, see Turns.
  turns = $state.raw<Turns>(NO_TURNS);
  // Go's stamp of the cards of what the video says, from the newest state
  // kept, see VideoState.cards.
  cards = $state("");
  // How many seconds removed work or a removed clip can be put back, from
  // the newest state kept, see VideoState.putBack.
  putBack = $state(0);
  // The rev of the newest state kept.
  rev = $state(0);
  // The video's jobs in the newest state kept, the clips on their way
  // among them, and a job a press started that no state kept holds yet,
  // see start. They come with the clips, so a card on its way becomes its
  // clip in the state that holds the clip, never a frame before or after.
  jobs = $state.raw<Job[]>([]);
  // The jobs of the newest state kept, and the jobs presses started as the
  // Go side answered them, until a state kept was read after them.
  private stateJobs: Job[] = [];
  private started: Job[] = [];
  // The rev of the newest answer to an edit: a state read before it
  // knows nothing of the edit, and would put back what it changed.
  private floor = 0;
  // The rev of the state the turns came with.
  private turnsRev = 0;
  // The clips as the newest state kept has them, or as an edit's answer
  // newer than it does, and the clips a hand changed while their writes
  // are on their way, by key, with how many writes of each are.
  private sent: ClipEntry[] = [];
  private hands = new Map<string, { clip: ClipEntry; writes: number }>();
  // The clip chosen, by a hand or by the app, and the video's window, from
  // the newest state kept, or what a hand did while the Go side has not
  // answered it, see Hand.
  chosen = $state("");
  window = $state.raw<WindowView | null>(null);
  private picks: Hand;
  private places: Hand;
  private chose: Chose = () => {};

  // read reads the video's state again, for a change that got no answer,
  // and after keeps the time, see ANSWER.
  constructor(
    readonly path: string,
    private store: JobStore,
    private read?: () => Promise<VideoState>,
    private after: After = timer,
  ) {
    this.picks = new Hand((call) => this.bounded(call, "the pick of a clip", false));
    this.places = new Hand((call) => this.bounded(call, "the window put somewhere", false));
  }

  // call, or Unanswered once ANSWER has passed without its answer. Then
  // the call is called off, which ends it on the Go side when it takes a
  // context, the log says what was let go of, and the video's state is
  // read again, since what is on screen may be a change that never landed.
  private bounded<T>(call: Promise<T>, what: string, fresh: boolean): Promise<T> {
    return new Promise<T>((resolve, reject) => {
      const stop = this.after(ANSWER, () => {
        (call as Partial<{ cancel: () => unknown }>).cancel?.();
        said(`clip list: ${what} had no answer after ${ANSWER} ms, let go, the state is read again`, { video: this.path });
        reject(new Unanswered());
        this.read?.().then(
          (state) => this.take(state, fresh),
          () => {},
        );
      });
      call.then(
        (v) => {
          stop();
          resolve(v);
        },
        (err: unknown) => {
          stop();
          reject(err);
        },
      );
    });
  }

  // The workspace is on the page: from now on the session says when the
  // app chose another clip with chose, and takes every state of the video
  // hear brings, onVideoState in lib/api.ts. The function it returns is
  // for when the workspace is gone, and then it hears nothing more.
  open(chose: Chose, hear: (fn: (state: VideoState) => void) => () => void = () => () => {}): () => void {
    this.chose = chose;
    return hear((state) => {
      if (state.video === this.path) this.take(state);
    });
  }

  // A state of the video, sent by the Go side, read by the workspace or
  // answering a call. It is kept when it is newer than every state and
  // every edit's answer kept before it, while an edit is written too,
  // with the clip the hand changed laid over it, so the cards on their
  // way and the clips always come from one state. Held back for the edit
  // instead, the card of a clip made by hand went with its job while its
  // clip waited in the state held, and for a frame the list showed
  // neither. fresh makes every clip in it a new one, so the captions of
  // the clip on screen are read again after an edit of them, the clips
  // kept when the state is older than them.
  // A state sent as work goes on keeps each clip it holds unchanged the
  // very same clip, so nothing about the clip on screen is drawn again.
  // Its jobs go to the store whether it is kept or not, those the store
  // has no newer snapshot of, so the jobs on screen are never older than
  // the state. Whether it was kept.
  take(state: VideoState, fresh = false): boolean {
    let kept = false;
    // The Go side leaves the turns out of a state when they are the ones
    // it sent last, see trim in videostate.go, so the turns a state
    // carries are taken though the state itself is held for an edit or
    // passed over as read before one. Lost with it, R turned the video
    // preview only once its answer came.
    if (state.turns && state.rev >= this.turnsRev) {
      this.turnsRev = state.rev;
      this.turns = same(this.turns, state.turns);
    }
    if (state.rev > this.rev && state.rev > this.floor) {
      this.rev = state.rev;
      this.status = same(this.status, state.status);
      this.sent = fresh ? state.clips : unchanged(this.sent, state.clips);
      this.show(fresh);
      this.marking = this.marked(state.marking ?? null, state.rev);
      this.made = same(this.made, state.made ?? null);
      this.heard = same(this.heard, state.heard);
      this.cards = state.cards ?? "";
      this.putBack = state.putBack ?? 0;
      this.stateJobs = state.jobs;
      this.started = this.started.filter((j) => !state.jobs.some((k) => k.id === j.id) && (j.seq === undefined || j.seq > state.rev));
      this.showJobs();
      kept = true;
      this.choose(state);
      this.frame(state);
    } else if (fresh) {
      // A newer state came first, and still the captions are read again.
      this.sent = this.sent.map((c) => ({ ...c }));
      this.show(true);
    }
    this.store.take(state);
    return kept;
  }

  // A press of the video's work, Search, Continue, I and O or Render:
  // the store shows it from this frame, and the job the Go side answers
  // with is laid over the jobs of the newest state kept, the way a pick is
  // laid over the clip chosen, until a state kept was read after it. That
  // state holds the job, with any clip it wrote, so its card hands over to
  // its clip in one step. Its cards show in the frame the answer lands in.
  // A press of I or O answers with where I and O make no clip now, its
  // own clip included, so a second press is judged by it before the next
  // state comes.
  async start(work: Work, call: () => Promise<Job>, what = ""): Promise<Job> {
    let taken: Job["taken"];
    const job = await this.store.startJob(
      this.path,
      work,
      async () => {
        const answer = await call();
        taken = answer.taken;
        delete answer.taken;
        return answer;
      },
      what,
    );
    if (job.seq === undefined || job.seq > this.rev) {
      this.started = [...this.started, job];
      this.showJobs();
    }
    if (taken && job.seq !== undefined) this.handTook(taken, job.seq);
    return job;
  }

  // Where I and O make no clip, as the newest answer to a hand said it,
  // and the number of the clock it was said at. Laid over the marking of
  // every state read before it, the way the job of a press is laid over
  // its jobs, and let go once a state read after it is kept.
  private took: { taken: [number, number][]; rev: number } | null = null;

  private handTook(taken: [number, number][], rev: number) {
    if (rev < this.rev || (this.took && rev < this.took.rev)) return;
    this.took = { taken, rev };
    if (this.marking) this.marking = { ...this.marking, taken };
  }

  // The marking of a state of rev, with where I and O make no clip as a
  // hand's answer said it, when that answer is newer than the state.
  private marked(marking: Marking | null, rev: number): Marking | null {
    if (this.took && this.took.rev <= rev) this.took = null;
    const now = marking && this.took ? { ...marking, taken: this.took.taken } : marking;
    return same(this.marking, now);
  }

  private showJobs() {
    this.jobs = [...this.stateJobs, ...this.started.filter((j) => !this.stateJobs.some((k) => k.id === j.id))];
  }

  // The clips on screen: the clips sent, each a hand changed as the hand
  // left it. fresh makes each a new one, and otherwise a clip that is as
  // it was stays the very same clip.
  private show(fresh = false) {
    const now = this.sent.map((c) => this.hands.get(c.key)?.clip ?? c);
    this.clips = fresh ? now : unchanged(this.clips, now);
  }

  // The clip a state says is chosen, once no pick is on its way that the
  // state was read before. A card picked has the key of the clip it
  // becomes, so a state that holds the clip written says it is chosen
  // under the same key, and nothing changes on screen.
  // Each state that says another clip than the one on screen is logged,
  // held or taken, with its rev: a walk saw a card on its way gone for
  // half a second before its clip was chosen, and nothing said which
  // state had taken it.
  private choose(state: VideoState) {
    const now = state.chosen ?? "";
    const says = `the state of rev ${state.rev} says ${now || "no clip"} is chosen`;
    if (this.picks.holds(state)) {
      if (now !== this.chosen) said(`clip list: ${says}, held while the pick of ${this.chosen || "no clip"} is on its way`, { video: this.path });
      return;
    }
    if (now === this.chosen) return;
    const before = this.chosen;
    said(`clip list: ${says}, in place of ${before || "no clip"}`, { video: this.path });
    this.chosen = now;
    this.chose(now, before);
  }

  // The window a state says, once no move of a hand is on its way that the
  // state was read before.
  private frame(state: VideoState) {
    if (this.places.holds(state)) return;
    this.window = same(this.window, state.window ?? null);
  }

  // A clip chosen by a hand, shown at once while choose tells the Go side,
  // which answers with the state of the video read after the pick. What
  // that state says is chosen is drawn, which is the clip picked, or the
  // clip a card picked was written as. A pick that is refused leaves the
  // clip chosen to the next state. What it returns is done once the
  // answer is in.
  pick(key: string, choose: (key: string) => Promise<VideoState>): Promise<void> {
    this.chosen = key;
    return this.picks.ask(
      () => choose(key),
      (state) => this.take(state),
      (late) => this.choose(late),
    );
  }

  // The window as a hand put it, shown at once while place tells the Go
  // side, which answers with the state of the video read after it, whose
  // window it fitted to what a search can do with it. How much of it is
  // heard is Go's to count, so until it answers the window claims none,
  // rather than what was heard of the window before.
  place(w: KeptWindow, place: (w: KeptWindow) => Promise<VideoState>): Promise<void> {
    if (this.window) this.window = { ...this.window, ...w, heard: 0, heardAll: undefined };
    return this.places.ask(
      () => place(w),
      (state) => this.take(state),
      (late) => this.frame(late),
    );
  }

  // How the chosen clip's parts turn, as an edit answered: R pressed
  // again before the next state came turns by these, see RotatedClip.
  takeTurns(turns: Turns | null, rev: number) {
    if (!turns || rev < this.turnsRev) return;
    this.turnsRev = rev;
    this.turns = same(this.turns, turns);
  }

  // One clip as an edit left it, from the edit's answer. No state read
  // before the edit is kept after it. A state kept already that is newer
  // than the answer holds the edit, and so does the answer of a later
  // edit of the clip that came first, and either is left as it is.
  // The answer itself is kept, less where I and O make no clip, which goes
  // to the marking: what answered an edit is the very clip on screen after
  // it, and the caption box tells its own edit's answer by that.
  put(clip: ClipEntry) {
    const taken = clip.taken;
    delete clip.taken;
    const rev = clip.rev ?? 0;
    this.floor = Math.max(this.floor, rev);
    const had = this.sent.find((c) => c.key === clip.key)?.rev ?? 0;
    if (clip.rev === undefined || (rev >= this.rev && rev >= had)) this.sent = this.sent.map((c) => (c.key === clip.key ? clip : c));
    // Where I and O make no clip comes with the edit, newer than any state
    // kept, so the keys follow an edge let go at once.
    if (taken) this.handTook(taken, rev);
    this.show();
  }

  // One clip changed on screen at once, the way a hand left it, while
  // write saves it. The states that come while it writes are kept, the
  // cards and the other clips in them, with the clip laid over them as
  // the hand left it, because each may have been read before the edit
  // and would undo it on screen for a moment. Its answer takes the
  // change's place, and a write that is refused takes it away and throws,
  // so the clip is as the newest state has it. A write with no answer is
  // let go of the same way, see bounded, and throws Unanswered.
  async edit(key: string, to: (clip: ClipEntry) => ClipEntry, write: () => Promise<ClipEntry>): Promise<void> {
    const on = this.clips.find((c) => c.key === key);
    const hand = this.hands.get(key);
    if (on) this.hands.set(key, { clip: to(on), writes: (hand?.writes ?? 0) + 1 });
    this.show();
    try {
      const answer = await this.bounded(write(), `the edit of ${key}`, true);
      this.done(key);
      this.put(answer);
    } catch (err) {
      this.done(key);
      this.show();
      throw err;
    }
  }

  // A write of a clip a hand changed has answered or was let go of. The
  // clip is shown as the hand left it until the last of its writes has.
  private done(key: string) {
    const hand = this.hands.get(key);
    if (!hand) return;
    if (hand.writes > 1) this.hands.set(key, { ...hand, writes: hand.writes - 1 });
    else this.hands.delete(key);
  }
}

// The value kept, when the one that came says the same, so nothing that
// reads it runs again for a state that changed elsewhere.
function same<T>(was: T, now: T): T {
  return was !== null && equal(was, now) ? was : now;
}

// What a hand did that the Go side has not answered yet: a pick, or a
// window put somewhere. It is shown at once, and the Go side answers with
// the state of the video read after it. A state read before that answer
// may know nothing of what the hand did and would put back what was there
// for a moment, so asking counts the calls not answered and at is the rev
// of the newest answer. The newest state that came while one was on its
// way, the answer among them, is kept, so what it says is shown once
// every call is answered.
class Hand {
  private asking = 0;
  private at = 0;
  private late: VideoState | null = null;

  // bound holds a call to the time it may take, see EpisodeSession.bounded.
  constructor(private bound: (call: Promise<VideoState>) => Promise<VideoState>) {}

  // Whether what a state says is held back: kept for later while a call
  // is on its way, or older than the newest answer.
  holds(state: VideoState): boolean {
    if (this.asking > 0) {
      if (!this.late || state.rev > this.late.rev) this.late = state;
      return true;
    }
    return state.rev < this.at;
  }

  // call is answered with a state, which take keeps. A call that is
  // refused leaves what is shown to the next state. show is given the
  // newest state that came meanwhile, once nothing is on its way.
  ask(call: () => Promise<VideoState>, take: (state: VideoState) => void, show: (late: VideoState) => void): Promise<void> {
    this.asking++;
    return this.bound(call())
      .then((state) => {
        this.at = Math.max(this.at, state.rev);
        take(state);
      })
      .catch(() => {
        this.at = 0;
      })
      .finally(() => {
        this.asking--;
        const late = this.late;
        if (this.asking === 0 && late) {
          this.late = null;
          show(late);
        }
      });
  }
}
