import { afterEach, describe, expect, test, vi } from "vitest";

import type { Job, UpdateStanding, UpdateState } from "./api";
import { builtShare, elapsed, left, line, relaunchWaitsFor, Updates } from "./updates.svelte";

// Where things stand is Go's to say, and tested there, see
// updatestanding_test.go. What is left here is the hold on looking, how
// long ago a time was, and what Relaunch waits for.

const upToDate: UpdateStanding = { mark: "ok", head: "Up to date", more: "This is the newest build of PR #400.", dot: "", conflict: false };

const at = (u: Partial<UpdateState>): UpdateState => ({
  version: "0.3.0-pr400.102dc91",
  commit: "102dc91",
  channel: "pr-400",
  off: "",
  channels: [],
  picked: "",
  follows: "",
  gone: "",
  ended: "",
  building: "",
  built: "",
  unbuilt: "",
  phase: "current",
  mode: "",
  canBuild: false,
  here: false,
  step: "",
  began: "",
  took: 0,
  next: "",
  nextName: "",
  nextCommit: "",
  checked: "",
  written: 0,
  total: 0,
  problem: "",
  detail: "",
  seq: 1,
  runningLabel: "PR #400",
  following: "pr-400",
  followingLabel: "PR #400",
  tone: "",
  standing: upToDate,
  ...u,
});

// A check that finds nothing is over in a tenth of a second, so looking
// is shown for at least 1.4 s, and the answer after it. On the page's
// fake clock, so the test spends none of it.
describe("a check", () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  test("is shown looking for 1.4 s, then what it found", () => {
    vi.useFakeTimers();
    const u = new Updates();
    u.heard(at({ phase: "checking" }));
    vi.advanceTimersByTime(100);
    u.heard(at({ phase: "current", checked: "now" }));
    expect(u.shown?.phase).toBe("checking");
    // What the answer brings besides is shown at once.
    expect(u.shown?.checked).toBe("now");
    vi.advanceTimersByTime(1299);
    expect(u.shown?.phase).toBe("checking");
    vi.advanceTimersByTime(1);
    expect(u.shown?.phase).toBe("current");
  });

  test("that took longer than 1.4 s shows what it found at once", () => {
    vi.useFakeTimers();
    const u = new Updates();
    u.heard(at({ phase: "checking" }));
    vi.advanceTimersByTime(2000);
    u.heard(at({ phase: "current" }));
    expect(u.shown?.phase).toBe("current");
  });

  test("asked again while it looks keeps the time of the first look", () => {
    vi.useFakeTimers();
    const u = new Updates();
    u.heard(at({ phase: "checking" }));
    vi.advanceTimersByTime(1000);
    u.heard(at({ phase: "checking" }));
    vi.advanceTimersByTime(100);
    u.heard(at({ phase: "current" }));
    expect(u.shown?.phase).toBe("checking");
    vi.advanceTimersByTime(300);
    expect(u.shown?.phase).toBe("current");
  });
});

// An answer to a click can come after an event Go sent later.
test("an older state heard late does not replace the newer one", () => {
  const u = new Updates();
  u.heard(at({ phase: "ready", seq: 5 }));
  u.heard(at({ phase: "current", seq: 4 }));
  expect(u.shown?.phase).toBe("ready");
});

// The line under the build says the times Go gives as how long ago they
// are, on a clock the test sets.
describe("the line under the build", () => {
  const now = Date.UTC(2026, 10, 13, 9, 30);

  test("says a check just now, and later its hour and minute", () => {
    const checked = new Date(2026, 10, 13, 7, 5).toISOString();
    const then = Date.parse(checked);
    expect(line({ ...upToDate, checked }, { now: then + 10_000 }).more).toBe("This is the newest build of PR #400. Checked just now.");
    expect(line({ ...upToDate, checked }, { now: then + 3_600_000 }).more).toBe("This is the newest build of PR #400. Checked at 07:05.");
  });

  test("says when a newer commit was built and how long it has waited to be signed", () => {
    const built = new Date(2026, 11, 2, 16, 21).toISOString();
    const signing = { ...upToDate, more: "98cd3b0 waits for a Mac on GitHub to sign and publish it.", built };
    expect(line(signing, { now: Date.parse(built) + 15 * 60_000 }).more).toBe("98cd3b0 waits for a Mac on GitHub to sign and publish it. Built at 16:21, 15 min ago.");
  });

  // What is left is measured from the build before, and never guessed.
  test("says how long a build on this Mac has run and about how long is left", () => {
    const building = { ...upToDate, more: "9f8e7d6. Running make.", began: new Date(now - 42_000).toISOString() };
    expect(line(building, { now }).more).toBe("9f8e7d6. Running make. 42 s so far, measuring the time left.");
    expect(line({ ...building, took: 90_000 }, { now }).more).toBe("9f8e7d6. Running make. 42 s so far, about 50 s left.");
    expect(line({ ...building, took: 40_000 }, { now }).more).toBe("9f8e7d6. Running make. 42 s so far.");
    expect(builtShare(building, now)).toBe(-1);
    expect(builtShare({ ...building, took: 84_000 }, now)).toBe(0.5);
    expect(builtShare({ ...building, took: 40_000 }, now)).toBe(-1);
    expect(builtShare(undefined, now)).toBe(-1);
    expect(elapsed(185_000)).toBe("3 min 5 s");
    expect(left(61_000)).toBe("about 2 min left");
  });

  test("names the work Relaunch waits for", () => {
    const ready = { ...upToDate, more: "Relaunch to finish updating.", waiting: "Relaunch once the work is done." };
    expect(line(ready, { working: "the search", now }).more).toBe("Relaunch once the search is done.");
    expect(line(ready, { now }).more).toBe("Relaunch to finish updating.");
  });

  test("is empty before anything is known", () => {
    expect(line(undefined)).toEqual({ mark: "", head: "", more: "" });
  });
});

// Relaunch waits for the work the Go side says it waits for, and not for
// the whole video's transcription, which the app carries on by itself
// once it opens again.
describe("what Relaunch waits for", () => {
  const job = (j: Partial<Job>) => ({ id: "j", episode: "/v.mp4", state: "running", ...j }) as Job;
  test("the whole video's transcription is not waited for", () => {
    expect(relaunchWaitsFor([job({ kind: "transcribe" })])).toBe("");
  });
  test("a part of a clip being transcribed is", () => {
    expect(relaunchWaitsFor([job({ kind: "transcribe", from: 120, to: 150, waits: true })])).toBe("the transcription");
  });
  test("a search beside the whole video's transcription is", () => {
    expect(relaunchWaitsFor([job({ kind: "transcribe" }), job({ kind: "search", waits: true })])).toBe("the search");
  });
  test("work that ended is not", () => {
    expect(relaunchWaitsFor([job({ kind: "render", state: "done", waits: true })])).toBe("");
  });
});
