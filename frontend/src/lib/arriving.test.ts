import { describe, expect, test } from "vitest";
import type { CardView, Job } from "./api";
import { arriving } from "./arriving";

// What each card says, where it lies and which carries a search is the Go
// side's, tested in cmd/framefairy-app/cards_test.go. What is tested here
// is only what a hand laid over them.
function card(key: string, over: Partial<CardView> = {}): CardView {
  return { key, job: "j", n: 1, start: 900, end: 925, span: [[900, 925]], title: "", what: "Placing the crop", left: "", fraction: -1, ...over };
}

function job(id: string, state: Job["state"], cards: CardView[]): Job {
  return { id, episode: "e", kind: "clip", label: "", state, queued: "", lane: "framing", cards };
}

const never = () => false;
const nothing = () => {};

describe("the cards on their way are the Go side's, with what a hand did laid over them", () => {
  test("a card that runs comes as the Go side sent it", () => {
    const sent = card("clips.json/02", { carries: true });
    expect(arriving([job("s", "running", [sent])], never, nothing)).toEqual([sent]);
  });

  test("a job told to stop keeps its cards' place and stops moving", () => {
    const [row] = arriving([job("s", "running", [card("s/2", { fraction: 0.4 })])], () => true, nothing);
    expect([row.what, row.still, row.fraction]).toEqual(["Stopping", true, 0.4]);
  });

  test("a card that stopped carries on with a click, and why it failed is said whole", () => {
    let carried = "";
    const failed = card("f/1", { stopped: true, failed: true, error: "nothing is said after 1:00:00", what: "Failed. Click Continue" });
    const [row] = arriving([job("f", "failed", [failed])], never, (j) => (carried = j.id));
    expect(row.full).toBe("nothing is said after 1:00:00");
    row.oncontinue?.();
    expect(carried).toBe("f");
    // A stopped card is never Stopping, whatever was pressed.
    expect(arriving([job("f", "failed", [failed])], () => true, nothing)[0].what).toBe("Failed. Click Continue");
  });

  test("a card that stopped is removed with its work, and says so while its time runs down", () => {
    const removed: string[] = [];
    const away = { spent: 3, whole: 10, together: "away h", onputback: nothing, onhold: nothing };
    const stopped = job("h", "stopped", [card("h/1", { stopped: true, what: "Stopped. Click Continue" })]);
    const [row] = arriving([stopped], never, nothing, { remove: (j) => removed.push(j.id), away: () => away });
    row.onremove?.();
    expect([removed, row.away]).toEqual([["h"], away]);
    // Once its work could not be removed it is Stopped as it was, and why
    // is a toast, never its line.
    const [back] = arriving([stopped], never, nothing, { remove: nothing, away: () => undefined });
    expect([back.away, back.what]).toEqual([undefined, "Stopped. Click Continue"]);
  });

  test("a job with no cards has none", () => {
    expect(arriving([job("d", "done", [])], never, nothing)).toEqual([]);
    expect(arriving([{ ...job("r", "running", []), cards: undefined }], never, nothing)).toEqual([]);
  });
});
