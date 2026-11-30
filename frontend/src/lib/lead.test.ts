import { describe, expect, test } from "vitest";
import { Lead } from "./lead";

describe("who leads the clip list", () => {
  test("the list follows a search until a hand scrolls it, and then stays as its cards come", () => {
    const lead = new Lead();
    expect(lead.jobs(["search-1"])).toBe(true);
    expect(lead.follows).toBe(true);
    lead.hand();
    expect(lead.follows).toBe(false);
    // Each card that comes is the same job's.
    expect(lead.jobs(["search-1"])).toBe(false);
    expect(lead.jobs(["search-1"])).toBe(false);
    expect(lead.follows).toBe(false);
  });

  test("a new search follows again", () => {
    const lead = new Lead();
    lead.jobs(["search-1"]);
    lead.hand();
    lead.jobs([]);
    expect(lead.jobs(["search-2"])).toBe(true);
    expect(lead.follows).toBe(true);
  });

  test("a clip made by hand while a search runs follows again", () => {
    const lead = new Lead();
    lead.jobs(["search-1"]);
    lead.hand();
    expect(lead.jobs(["search-1", "clip-2"])).toBe(true);
    expect(lead.follows).toBe(true);
  });

  test("rows shown before their job is known follow once it is", () => {
    const lead = new Lead();
    lead.hand();
    // The rows came, with no job yet.
    expect(lead.jobs([""])).toBe(false);
    expect(lead.follows).toBe(false);
    // The job comes a moment after them: new work.
    expect(lead.jobs(["search-1"])).toBe(true);
    expect(lead.follows).toBe(true);
  });

  test("the work going for a moment as a search ends is no new work", () => {
    const lead = new Lead();
    lead.jobs(["search-1"]);
    lead.hand();
    // The rows still to come go, and the row that says what it found
    // comes, with the search's job over.
    expect(lead.jobs([])).toBe(false);
    expect(lead.jobs([""])).toBe(false);
    expect(lead.follows).toBe(false);
  });

  test("a job seen before, after the list was made again, is no new work", () => {
    // The workspace keeps the lead while the transcript cards take the
    // list's place, so the list made again asks the same one.
    const lead = new Lead();
    lead.jobs(["search-1"]);
    lead.hand();
    expect(lead.jobs(["search-1"])).toBe(false);
    expect(lead.follows).toBe(false);
  });
});
