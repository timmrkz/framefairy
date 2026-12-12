import { describe, expect, test, vi } from "vitest";

import type { ClipEntry, EpisodeStatus, Job, VideoState, WindowView } from "./api";
import { ANSWER, EpisodeSession, Unanswered } from "./session.svelte";
import { said } from "./said";
import { JobStore } from "./state.svelte";

vi.mock("./api", () => ({ api: {}, onJob: () => {}, onVideoState: () => {} }));
vi.mock("./said", () => ({ said: vi.fn() }));

const none = () => {};

const job = (id: string, kind: string, state: string, seq: number, more: Partial<Job> = {}): Job =>
  ({ id, episode: "/v.mp4", kind, state, seq, ...more }) as Job;

// Every clip the session says the app chose, in the order it said them.
function session(jobs = new JobStore()) {
  const heard: string[] = [];
  const here = new EpisodeSession("/v.mp4", jobs);
  const close = here.open((key: string, before: string) => heard.push(`chose ${key} ${before || "none"}`));
  return { jobs, heard, session: here, close };
}

// The workspace shows the video's state as the Go side sends it, issue
// #606. A state read before another, or before an edit was written, comes
// last now and then on a busy machine, and taken it put back a clip just
// removed or a trim just made until the next read, the family of #323 and
// #572.
describe("a video's state in its session", () => {
  const clip = (key: string, more: Partial<ClipEntry> = {}): ClipEntry =>
    ({ key, plan: "/v.mp4.framefairy/logs/clips.json", cropLefts: [0], start: 10, end: 30, ...more }) as ClipEntry;
  const state = (rev: number, more: Partial<VideoState> = {}): VideoState => ({
    video: "/v.mp4",
    rev,
    status: { source: "/v.mp4", measured: rev } as EpisodeStatus,
    clips: [clip("a")],
    jobs: [],
    heard: { saved: [], heard: [], unheard: [] },
    turns: { clip: "", parts: [] },
    ...more,
  });

  test("keeps the newest state, whichever order they come in", () => {
    const here = new EpisodeSession("/v.mp4", new JobStore());
    expect(here.take(state(5))).toBe(true);
    expect(here.take(state(3))).toBe(false);
    expect(here.status?.measured).toBe(5);
    expect(here.take(state(6))).toBe(true);
    expect([here.rev, here.status?.measured]).toEqual([6, 6]);
  });

  test("keeps how long Go says removed work and clips can be put back", () => {
    // The window kept its own ten seconds once, and a removed row ran down
    // over them whatever Go kept the work for, #931.
    const here = new EpisodeSession("/v.mp4", new JobStore());
    here.take(state(5, { putBack: 25 }));
    expect(here.putBack).toBe(25);
    expect(here.take(state(4, { putBack: 7 }))).toBe(false);
    expect(here.putBack).toBe(25);
  });

  test("a read asked to be fresh makes the clips new, though a newer state came first", () => {
    const here = new EpisodeSession("/v.mp4", new JobStore());
    here.take(state(5));
    const was = here.clips[0];
    // The state the read asked for after a caption style edit comes after
    // one the Go side sent.
    expect(here.take(state(6))).toBe(true);
    expect(here.clips[0]).toBe(was);
    expect(here.take(state(4), true)).toBe(false);
    expect(here.clips[0]).not.toBe(was);
    expect(here.clips[0]).toEqual(was);
  });

  test("takes no state read before an edit's answer, and the first read after it", () => {
    const here = new EpisodeSession("/v.mp4", new JobStore());
    here.take(state(5));
    here.put(clip("a", { rejected: true, rev: 8 }));
    // Read before the clip was removed, so it holds it as it was.
    expect(here.take(state(7))).toBe(false);
    expect(here.clips[0].rejected).toBe(true);
    expect(here.take(state(9, { clips: [clip("a", { rejected: true })] }))).toBe(true);
    expect(here.clips[0].rejected).toBe(true);
  });

  // Where I and O make no clip comes with an edit's answer, so a key
  // pressed right after an edge is let go is judged by the clip as it is
  // now, not by a state read before the edit, issue #1090.
  test("takes where I and O make no clip from an edit's answer, and from a state after it", () => {
    const here = new EpisodeSession("/v.mp4", new JobStore());
    here.take(state(5, { marking: { inBefore: 100, outFrom: 0, taken: [[10, 30]] } }));
    here.put(clip("a", { start: 20, rev: 8, taken: [[20, 30]] }));
    expect(here.marking?.taken).toEqual([[20, 30]]);
    expect(here.marking?.inBefore).toBe(100);
    expect(here.clips[0]).not.toHaveProperty("taken");
    expect(here.take(state(7, { marking: { inBefore: 100, outFrom: 0, taken: [[10, 30]] } }))).toBe(false);
    expect(here.marking?.taken).toEqual([[20, 30]]);
    here.take(state(9, { marking: { inBefore: 100, outFrom: 0, taken: [[20, 40]] } }));
    expect(here.marking?.taken).toEqual([[20, 40]]);
  });

  // The Go side sends the turns only when they changed, so turns a state
  // carries are taken whatever becomes of the state. Held while R's edit
  // was written and then passed over as read before its answer, the
  // turns after the first R were lost, and the next R turned the video
  // preview only once its answer came, two frames late.
  test("takes the turns of every state in turn, though the state is held or passed over", async () => {
    const here = new EpisodeSession("/v.mp4", new JobStore());
    here.take(state(5));
    const turned = { clip: "a", parts: [{ part: 1, rotations: [], segments: [], cropMarks: [], cropLefts: [], name: "t", glides: [] }] } as unknown as VideoState["turns"];
    let answer!: (c: ClipEntry) => void;
    const edited = here.edit("a", (c) => c, () => new Promise((done) => (answer = done)));
    here.take(state(8, { turns: turned }));
    here.take(state(9, { turns: undefined }));
    answer(clip("a", { rev: 9 }));
    await edited;
    expect(here.turns).toEqual(turned);
    here.take(state(4, { turns: { clip: "", parts: [] } }));
    expect(here.turns).toEqual(turned);
  });

  test("shows an edit at once over every state that comes while it is written, and the answer after", async () => {
    const here = new EpisodeSession("/v.mp4", new JobStore());
    here.take(state(5));
    let answer!: (c: ClipEntry) => void;
    const edited = here.edit("a", (c) => ({ ...c, thumbnails: [12] }), () => new Promise((done) => (answer = done)));
    expect(here.clips[0].thumbnails).toEqual([12]);
    // A state read before the edit was written comes while it is, with a
    // clip a search wrote meanwhile.
    expect(here.take(state(6, { clips: [clip("a"), clip("b")] }))).toBe(true);
    expect([here.status?.measured, here.clips.map((c) => c.thumbnails)]).toEqual([6, [[12], undefined]]);
    answer(clip("a", { thumbnails: [12], rev: 7 }));
    await edited;
    expect([here.clips.map((c) => c.key), here.clips[0].thumbnails, here.clips[0].rev]).toEqual([["a", "b"], [12], 7]);
    // Read before the answer, so it is not taken.
    expect(here.take(state(7, { clips: [clip("a")] }))).toBe(false);
    expect(here.take(state(8, { clips: [clip("a", { thumbnails: [12] })] }))).toBe(true);
  });

  test("leaves a state newer than an edit's answer as it is", async () => {
    const here = new EpisodeSession("/v.mp4", new JobStore());
    here.take(state(5));
    let answer!: (c: ClipEntry) => void;
    const edited = here.edit("a", (c) => ({ ...c, end: 25 }), () => new Promise((done) => (answer = done)));
    // Read after the edit was written, and after the clip was trimmed again
    // from the other end, which the answer knows nothing of.
    here.take(state(9, { clips: [clip("a", { start: 12, end: 25 })] }));
    answer(clip("a", { end: 25, rev: 8 }));
    await edited;
    expect([here.rev, here.clips[0].start, here.clips[0].end]).toEqual([9, 12, 25]);
  });

  test("keeps the answer of the later of two edits of one clip, though it comes first", async () => {
    const here = new EpisodeSession("/v.mp4", new JobStore());
    here.take(state(5));
    const answers: ((c: ClipEntry) => void)[] = [];
    const first = here.edit("a", (c) => ({ ...c, end: 25 }), () => new Promise((done) => answers.push(done)));
    const second = here.edit("a", (c) => ({ ...c, start: 12 }), () => new Promise((done) => answers.push(done)));
    answers[1](clip("a", { start: 12, end: 25, rev: 7 }));
    await second;
    answers[0](clip("a", { end: 25, rev: 6 }));
    await first;
    expect([here.clips[0].start, here.clips[0].end, here.clips[0].rev]).toEqual([12, 25, 7]);
  });

  test("shows the edit of the last of two writes of one clip until both have answered", async () => {
    const here = new EpisodeSession("/v.mp4", new JobStore());
    here.take(state(5));
    const answers: ((c: ClipEntry) => void)[] = [];
    const first = here.edit("a", (c) => ({ ...c, end: 25 }), () => new Promise((done) => answers.push(done)));
    const second = here.edit("a", (c) => ({ ...c, start: 12 }), () => new Promise((done) => answers.push(done)));
    expect([here.clips[0].start, here.clips[0].end]).toEqual([12, 25]);
    answers[0](clip("a", { end: 25, rev: 6 }));
    await first;
    expect([here.clips[0].start, here.clips[0].end]).toEqual([12, 25]);
    answers[1](clip("a", { start: 12, end: 25, rev: 7 }));
    await second;
    expect([here.clips[0].start, here.clips[0].end, here.clips[0].rev]).toEqual([12, 25, 7]);
  });

  test("puts the clip back when the edit is refused, and takes the state that came meanwhile", async () => {
    const here = new EpisodeSession("/v.mp4", new JobStore());
    here.take(state(5));
    const edited = here.edit("a", (c) => ({ ...c, thumbnails: [12] }), async () => {
      here.take(state(6));
      throw new Error("the plan is gone");
    });
    await expect(edited).rejects.toThrow("the plan is gone");
    expect(here.clips[0].thumbnails).toBeUndefined();
    expect(here.status?.measured).toBe(6);
  });

  // The time the session keeps, held by the test: what it was asked to
  // wait for, and the moment it has passed.
  function clock() {
    const waits: { ms: number; fn: () => void; off: boolean }[] = [];
    return {
      waits,
      after: (ms: number, fn: () => void) => {
        const w = { ms, fn, off: false };
        waits.push(w);
        return () => (w.off = true);
      },
      pass: () => waits.filter((w) => !w.off).forEach((w) => w.fn()),
    };
  }

  // A call the Go side never answers, the way one does while the plan's
  // lock is held elsewhere, and whether it was called off.
  function hung<T>() {
    const off = { called: false };
    const p = new Promise<T>(() => {}) as Promise<T> & { cancel: () => void };
    p.cancel = () => (off.called = true);
    return { p, off };
  }

  test("lets go of an edit with no answer, calls it off, says so, and reads the state again", async () => {
    const time = clock();
    let read: Promise<VideoState> | undefined;
    const here = new EpisodeSession("/v.mp4", new JobStore(), () => (read = Promise.resolve(state(9, { clips: [clip("a", { end: 28 })] }))), time.after);
    here.take(state(1));
    const write = hung<ClipEntry>();
    const edited = here.edit("a", (c) => ({ ...c, end: 25 }), () => write.p);
    // The search goes on while the edit waits, and its clips show.
    here.take(state(2, { clips: [clip("a"), clip("b")] }));
    expect([here.rev, here.clips.map((c) => c.key), here.clips[0].end]).toEqual([2, ["a", "b"], 25]);
    expect(time.waits.map((w) => w.ms)).toEqual([ANSWER]);
    time.pass();
    await expect(edited).rejects.toBeInstanceOf(Unanswered);
    expect(write.off.called).toBe(true);
    expect(vi.mocked(said)).toHaveBeenCalledWith(expect.stringContaining("the edit of a had no answer"), { video: "/v.mp4" });
    // The clip is as the states have it, and the state read again after
    // the edit is let go of is taken, which the session heard before the
    // test does.
    expect(read).toBeDefined();
    await read;
    expect([here.rev, here.clips.map((c) => c.key), here.clips[0].end]).toEqual([9, ["a"], 28]);
  });

  test("keeps no time for an edit that was answered", async () => {
    const time = clock();
    const here = new EpisodeSession("/v.mp4", new JobStore(), undefined, time.after);
    here.take(state(1));
    await here.edit("a", (c) => ({ ...c, end: 25 }), async () => clip("a", { end: 25, rev: 2 }));
    expect(time.waits.map((w) => w.off)).toEqual([true]);
  });

  test("lets go of a pick with no answer, and shows what the states say is chosen", async () => {
    const time = clock();
    const here = new EpisodeSession("/v.mp4", new JobStore(), undefined, time.after);
    here.take(state(1, { chosen: "a" }));
    const choose = hung<VideoState>();
    const picked = here.pick("b", () => choose.p);
    here.take(state(2, { chosen: "c", clips: [clip("a"), clip("b"), clip("c")] }));
    expect([here.rev, here.chosen]).toEqual([2, "b"]);
    time.pass();
    await picked;
    expect(choose.off.called).toBe(true);
    expect(here.chosen).toBe("c");
  });

  test("keeps a clip that did not change the very same clip, unless it is read for an edit", () => {
    const here = new EpisodeSession("/v.mp4", new JobStore());
    here.take(state(5));
    const was = here.clips[0];
    here.take(state(6, { clips: [clip("a"), clip("b", { start: 40 })] }));
    expect(here.clips[0]).toBe(was);
    here.take(state(7, { clips: [clip("a"), clip("b", { start: 40 })] }), true);
    expect(here.clips[0]).not.toBe(was);
  });

  test("hands its jobs to the store unless the store has newer news of them, and keeps those of the state it keeps", () => {
    const jobs = new JobStore();
    const { session: here } = session(jobs);
    jobs.apply(job("s", "search", "running", 4, { step: "finding", written: 2 }));
    here.take(state(5, { jobs: [job("s", "search", "running", 3, { step: "finding", written: 1 })] }));
    expect(jobs.list[0].written).toBe(2);
    // The cards on the way come from the state the clips come from.
    expect(here.jobs.map((j) => j.written)).toEqual([1]);
    here.take(state(4, { jobs: [job("s", "search", "running", 2, { step: "finding", written: 0 })] }));
    expect(here.jobs.map((j) => j.written)).toEqual([1]);
    here.take(state(7, { jobs: [job("s", "search", "done", 6, { step: "finding", written: 3 })] }));
    expect([jobs.list[0].state, here.jobs[0].written]).toEqual(["done", 3]);
  });

  test("shows the clip a state says is chosen, and says the app chose another", () => {
    const { heard, session: here } = session();
    here.take(state(5, { chosen: "p/a" }));
    here.take(state(6, { chosen: "p/a" }));
    here.take(state(7, { chosen: "p/b" }));
    expect(here.chosen).toBe("p/b");
    expect(heard).toEqual(["chose p/a none", "chose p/b p/a"]);
  });

  test("knows a clip made with I or O as the app chooses it, from the same state", () => {
    // The workspace puts the playhead on a clip made with I or O as the
    // app chooses it, whether the state holds its card or the clip
    // written, issue #781, so the state that chooses it says so first.
    const here = new EpisodeSession("/v.mp4", new JobStore());
    const seen: string[] = [];
    here.open((key) => seen.push(`${key} made ${here.made?.key === key}`));
    here.take(state(5, { chosen: "p/a" }));
    here.take(state(6, { chosen: "h/1", made: { key: "h/1" } }));
    here.take(state(7, { chosen: "h/1", made: { key: "h/1", at: 12 } }));
    expect(here.made).toEqual({ key: "h/1", at: 12 });
    here.take(state(8, { chosen: "p/a" }));
    expect(seen).toEqual(["p/a made false", "h/1 made true", "p/a made false"]);
    expect(here.made).toBe(null);
  });

  test("keeps a hand's pick on screen until its answer, the state read after it, and says nothing of it", async () => {
    const { heard, session: here } = session();
    here.take(state(5, { chosen: "p/a" }));
    let answer: (s: VideoState) => void = () => {};
    const picked = here.pick("p/b", () => new Promise((r) => (answer = r)));
    expect(here.chosen).toBe("p/b");
    // Read before the Go side had the pick.
    here.take(state(6, { chosen: "p/a" }));
    expect(here.chosen).toBe("p/b");
    answer(state(7, { chosen: "p/b" }));
    await picked;
    expect([here.chosen, here.rev]).toEqual(["p/b", 7]);
    expect(heard).toEqual(["chose p/a none"]);
  });

  test("keeps a card picked chosen as the clip it is written as, with nothing more to choose", async () => {
    // Issue #697 and #777: O pressed, and its card picked. The Go side had
    // the pick and wrote the clip, and the state that says so came before
    // the pick's answer on a busy machine. The card has the key of the
    // clip it becomes, so the clip written is the one on screen already.
    const { heard, session: here } = session();
    const key = "clips-hand.json/h01";
    const making = job("job", "clip", "running", 3, { cards: [{ key, job: "job", n: 1, start: 5, end: 12, span: [[5, 12]], title: "", what: "", left: "", fraction: -1 }] } as Partial<Job>);
    const made = job("job", "clip", "done", 4, { result: key });
    here.take(state(5, { chosen: "p/a", jobs: [making] }));
    let answer: (s: VideoState) => void = () => {};
    const picked = here.pick(key, () => new Promise((r) => (answer = r)));
    here.take(state(6, { chosen: key, clips: [clip("a"), clip(key)], jobs: [made] }));
    expect([here.chosen, here.clips.map((c) => c.key)]).toEqual([key, ["a", key]]);
    answer(state(7, { chosen: key, clips: [clip("a"), clip(key)], jobs: [made] }));
    await picked;
    expect([here.chosen, here.rev]).toEqual([key, 7]);
    expect(heard).toEqual(["chose p/a none"]);
  });

  test("keeps a card picked on screen while its pick is on its way, when a state says another clip is chosen", async () => {
    const { heard, session: here } = session();
    here.take(state(5, { chosen: "p/a" }));
    let answer: (s: VideoState) => void = () => {};
    const picked = here.pick("clips-hand.json/h01", () => new Promise((r) => (answer = r)));
    // Read before the Go side had the pick, while a card picked before it
    // was written.
    here.take(state(6, { chosen: "clips-hand.json/h02", clips: [clip("a"), clip("clips-hand.json/h02")] }));
    expect(here.chosen).toBe("clips-hand.json/h01");
    answer(state(7, { chosen: "clips-hand.json/h01", clips: [clip("a"), clip("clips-hand.json/h02")] }));
    await picked;
    expect(here.chosen).toBe("clips-hand.json/h01");
    expect(heard).toEqual(["chose p/a none"]);
  });

  test("shows what the app chose while a pick was on its way once the pick is answered, when it chose after it", async () => {
    const { heard, session: here } = session();
    here.take(state(5, { chosen: "p/a" }));
    let answer: (s: VideoState) => void = () => {};
    const picked = here.pick("p/b", () => new Promise((r) => (answer = r)));
    // A search's first clip, chosen after the pick was answered at 6.
    here.take(state(7, { chosen: "p/c" }));
    expect(here.chosen).toBe("p/b");
    answer(state(6, { chosen: "p/b" }));
    await picked;
    expect(here.chosen).toBe("p/c");
    expect(heard).toEqual(["chose p/a none", "chose p/c p/b"]);
  });

  test("draws the window its state carries, and keeps a hand's place on screen until its answer", async () => {
    const { session: here } = session();
    const win = (from: number, to: number) => ({ from, to, length: to - from, most: 1800, least: 60 }) as WindowView;
    here.take(state(5, { window: { ...win(0, 600), heard: 600, heardAll: true } }));
    expect([here.window?.from, here.window?.to]).toEqual([0, 600]);
    let answer: (s: VideoState) => void = () => {};
    const placed = here.place({ from: 600, to: 1200, length: 600 }, () => new Promise((r) => (answer = r)));
    expect([here.window?.from, here.window?.to]).toEqual([600, 1200]);
    // What was heard of the window before is not said of the one placed:
    // that is Go's to count once it answers.
    expect([here.window?.heard, here.window?.heardAll]).toEqual([0, undefined]);
    // Read before the Go side had the window moved.
    here.take(state(6, { window: win(0, 600) }));
    expect([here.window?.from, here.window?.to]).toEqual([600, 1200]);
    // The Go side fitted it as it kept it.
    answer(state(7, { window: win(600, 1100) }));
    await placed;
    expect([here.window?.from, here.window?.to, here.window?.least]).toEqual([600, 1100, 60]);
  });

  // A clip made by hand while another clip's edit is being written, the
  // order of the card lost for a frame. The press answers with its job,
  // and the state that holds its clip comes before the edit's answer. In
  // every step from the press the list has the card or the clip, and
  // never both, because the state that holds the clip holds the job too.
  test("shows the card of a clip made during an edit, and its clip in its place in the state that holds it", async () => {
    const jobs = new JobStore();
    const { session: here } = session(jobs);
    const key = "clips-hand.json/h01";
    const making = job("job", "clip", "running", 6, { cards: [{ key, job: "job", n: 1, start: 5, end: 12, span: [[5, 12]], title: "", what: "", left: "", fraction: -1 }] } as Partial<Job>);
    const made = job("job", "clip", "done", 7, { result: key });
    const shows = () => {
      const card = here.jobs.some((j) => j.state === "running" && j.cards?.some((c) => c.key === key));
      const written = here.clips.some((c) => c.key === key);
      return card ? "card" : written ? "clip" : "neither";
    };
    here.take(state(5, { chosen: "a" }));
    let answer!: (c: ClipEntry) => void;
    const edited = here.edit("a", (c) => ({ ...c, end: 25 }), () => new Promise((done) => (answer = done)));
    const seen = [shows()];
    await here.start("clips", async () => making, "out");
    seen.push(shows());
    expect(jobs.isStarting("/v.mp4", "clips")).toBe(false);
    // Read before the edit was written: its clip is laid over it.
    here.take(state(7, { chosen: key, clips: [clip("a"), clip(key)], jobs: [made] }));
    seen.push(shows());
    expect(here.clips[0].end).toBe(25);
    answer(clip("a", { end: 25, rev: 8 }));
    await edited;
    seen.push(shows());
    expect(seen).toEqual(["neither", "card", "clip", "clip"]);
    expect([here.chosen, here.clips.map((c) => c.key), here.clips[0].end]).toEqual([key, ["a", key], 25]);
  });

  test("takes where I and O make no clip from a press's answer, its own clip included", async () => {
    const { session: here } = session();
    here.take(state(5, { marking: { inBefore: 100, outFrom: 0, taken: [[10, 30]] } }));
    const started = job("job", "clip", "running", 7, { taken: [[10, 30], [40, 70]] } as Partial<Job>);
    const answered = await here.start("clips", async () => started, "in");
    expect(here.marking?.taken).toEqual([[10, 30], [40, 70]]);
    expect(answered).not.toHaveProperty("taken");
    // A state read before the press says what was before it.
    here.take(state(6, { marking: { inBefore: 100, outFrom: 0, taken: [[10, 30]] } }));
    expect(here.marking?.taken).toEqual([[10, 30], [40, 70]]);
    // Read after it, the state says where the clip is now.
    here.take(state(7, { marking: { inBefore: 100, outFrom: 0, taken: [[10, 30], [42, 60]] } }));
    expect(here.marking?.taken).toEqual([[10, 30], [42, 60]]);
  });

  test("lays a job a press started over the state until a state read after it is kept", async () => {
    const jobs = new JobStore();
    const { session: here } = session(jobs);
    here.take(state(5));
    const started = job("job", "clip", "running", 7);
    await here.start("clips", async () => started, "in");
    expect(here.jobs.map((j) => j.id)).toEqual(["job"]);
    // Read before the job was queued.
    here.take(state(6));
    expect(here.jobs.map((j) => j.id)).toEqual(["job"]);
    // Read after, and the job was forgotten by then.
    here.take(state(7));
    expect(here.jobs).toEqual([]);
  });

  test("hears the states of its own video while it is open", () => {
    const jobs = new JobStore();
    const here = new EpisodeSession("/v.mp4", jobs);
    let send: (s: VideoState) => void = () => {};
    const close = here.open(none, (fn) => {
      send = fn;
      return () => (send = () => {});
    });
    send(state(5, { video: "/other.mp4" }));
    expect(here.rev).toBe(0);
    send(state(5));
    expect(here.rev).toBe(5);
    close();
    send(state(6));
    expect(here.rev).toBe(5);
  });
});
