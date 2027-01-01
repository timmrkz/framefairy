// Where the app's updates stand, read in two places: the Updates page,
// which says it in words, and Updates at the foot of the sidebar, which
// wears a dot for it. Both read the one state kept here, so the sidebar
// never says less than the page, or something else. Where things stand, the
// line, the sidebar's dot and the names in the channel list, is Go's to say,
// see updatestanding.go. See docs/UPDATES.md.

import { api, errorText, onUpdates, type Job, type UpdateMode, type UpdateStanding, type UpdateState } from "./api";
import { live } from "./flow";

// The work Relaunch waits for, in the words of the work, the first there
// is, or "" when there is none: quitting into the new build would stop it
// half way, issue #382. Which work it waits for, the Go side says on each
// job, see Job.waits, and it refuses a Relaunch pressed all the same, see
// queue.closeIfIdle.
export function relaunchWaitsFor(list: Job[]): string {
  const job = list.find((j) => live(j) && j.waits);
  if (!job) return "";
  switch (job.kind) {
    case "search":
      return "the search";
    case "render":
      return "the render";
    case "clip":
      return "the clip being made";
    case "transcribe":
      return "the transcription";
    case "words":
      return "the title being written";
    case "upload":
      return "the upload";
    default:
      return "the download";
  }
}

// A check that finds nothing is over in a tenth of a second, which is a
// flash nobody can read. So looking is shown for at least this long.
const LOOK_AT_LEAST = 1400;

// A time Go sent, in milliseconds, or NaN for none. Go's zero time
// is the year 1, and is left out of what is sent.
function instant(time: string | undefined): number {
  const at = time ? Date.parse(time) : NaN;
  return isFinite(at) && at >= Date.UTC(2000, 0, 1) ? at : NaN;
}

// The hour and minute of at, as the clock on the Mac shows them.
function clock(at: number): string {
  const t = new Date(at);
  return `${String(t.getHours()).padStart(2, "0")}:${String(t.getMinutes()).padStart(2, "0")}`;
}

// How long work has run, like "42 s" or "3 min 5 s".
export function elapsed(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000));
  return s < 60 ? `${s} s` : `${Math.floor(s / 60)} min ${s % 60} s`;
}

// About how long is left, in steps of five seconds so it does not
// flicker, and in whole minutes from a minute on, rounded up.
export function left(ms: number): string {
  const s = Math.max(5, Math.ceil(ms / 5000) * 5);
  return s < 60 ? `about ${s} s left` : `about ${Math.ceil(s / 60)} min left`;
}

// The line under the build, as Go says it, with the times it gives said
// as long ago as they are now: when the newest commit was built, while it
// waits to be signed, how long a build on this Mac has run and about how
// long is left, and when the app last checked. How long ago a time was
// goes on changing, so that is said here, and so is the name of the work
// Relaunch waits for, since the jobs are here, see relaunchWaitsFor.
export function line(st: UpdateStanding | undefined, how: { working?: string; now?: number } = {}): { mark: string; head: string; more: string } {
  if (!st) return { mark: "", head: "", more: "" };
  const now = how.now ?? Date.now();
  let more = how.working && st.waiting ? st.waiting.replace("the work", how.working) : st.more;
  const built = instant(st.built);
  if (!isNaN(built)) {
    const minutes = Math.floor((now - built) / 60_000);
    more += minutes < 1 ? " Built just now." : ` Built at ${clock(built)}, ${minutes} min ago.`;
  }
  const began = instant(st.began);
  if (!isNaN(began)) {
    // Measured from the build before. Past that there is nothing left to
    // say but how long it has run.
    const rest = st.took ? st.took - (now - began) : 0;
    const said = !st.took ? ", measuring the time left" : rest > 0 ? `, ${left(rest)}` : "";
    more += ` ${elapsed(now - began)} so far${said}.`;
  }
  const checked = instant(st.checked);
  if (!isNaN(checked)) more += now - checked < 60_000 ? " Checked just now." : ` Checked at ${clock(checked)}.`;
  return { mark: st.mark, head: st.head, more: more.trim() };
}

// How far a build on this Mac is, from how long the one before took, 0 to
// 1, or -1 when none was measured or it takes longer than that one.
export function builtShare(st: UpdateStanding | undefined, now = Date.now()): number {
  const began = instant(st?.began);
  const share = st?.took ? (now - began) / st.took : -1;
  return share >= 0 && share < 1 ? share : -1;
}

export class Updates {
  // What is on screen, which trails what Go last said while a check
  // is held.
  shown = $state<UpdateState | null>(null);
  #latest: UpdateState | null = null;
  #lookingSince = 0;
  #held: ReturnType<typeof setTimeout> | undefined;

  // Check pressed, and the channel picked, until Go answers with where
  // things stand, so a click shows at once.
  checking = $state(false);
  picking = $state("");
  // The way updates come that was picked, until Go answers.
  turning = $state<UpdateMode | null>(null);

  // Takes what Go said, unless something newer was heard already:
  // an answer can come after an event sent later.
  heard(u: UpdateState) {
    if (this.#latest && u.seq < this.#latest.seq) return;
    this.#latest = u;
    if (u.phase === "checking") {
      if (this.shown?.phase !== "checking") this.#lookingSince = Date.now();
      clearTimeout(this.#held);
      this.shown = u;
      return;
    }
    // Only the looking is held. Everything else the answer brings, the
    // channel list above all, is shown at once.
    const rest = LOOK_AT_LEAST - (Date.now() - this.#lookingSince);
    if (this.shown?.phase === "checking" && rest > 0) {
      clearTimeout(this.#held);
      this.shown = { ...u, phase: "checking", standing: this.shown.standing };
      this.#held = setTimeout(() => this.#latest && (this.shown = this.#latest), rest);
      return;
    }
    this.shown = u;
  }

  // Check, answered with where things stand. Says what went wrong, or
  // nothing.
  async check(): Promise<string> {
    this.checking = true;
    try {
      this.heard(await api.checkForUpdates());
      return "";
    } catch (e) {
      return errorText(e);
    } finally {
      this.checking = false;
    }
  }

  // Follows a channel, answered with where things stand for it. Should
  // Go say no, what is followed is asked for again.
  async follow(channel: string): Promise<string> {
    this.picking = channel;
    try {
      this.heard(await api.followChannel(channel));
      return "";
    } catch (e) {
      this.ask();
      return errorText(e);
    } finally {
      this.picking = "";
    }
  }

  // Turns to the other way updates come, answered with where things stand.
  async turn(mode: UpdateMode): Promise<string> {
    if (this.turning !== null) return "";
    this.turning = mode;
    try {
      this.heard(await api.setUpdateMode(mode));
      return "";
    } catch (e) {
      return errorText(e);
    } finally {
      this.turning = null;
    }
  }

  // Asks where things stand. Asking also reads the channel list, and what
  // that read found is sent as an event, which can arrive before the
  // answer to the asking does. The answer is then the older of the two,
  // and heard leaves it.
  ask() {
    api
      .updates()
      .then((u) => this.heard(u))
      .catch(() => {});
  }

  // Listens from the start of the app until it closes.
  listen(): () => void {
    const off = onUpdates((u) => this.heard(u));
    this.ask();
    return () => {
      off();
      clearTimeout(this.#held);
    };
  }
}

export const updates = new Updates();
