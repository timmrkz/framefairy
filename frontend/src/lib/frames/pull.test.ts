import { describe, expect, test } from "vitest";
import { runs } from "./pull";

// The frames the window keeps come as runs, the way the Go side writes
// them, see engine.Keeps.Text, and a run that cannot be read names
// nothing rather than a frame of its own making.
describe("runs", () => {
  test("names every frame of each run", () => {
    expect(runs("")).toEqual([]);
    expect(runs("7")).toEqual([7]);
    expect(runs("33-35,52,90-91")).toEqual([33, 34, 35, 52, 90, 91]);
  });

  test("passes over a run it cannot read", () => {
    expect(runs("x,5-3,-2,1.5,8")).toEqual([8]);
    expect(runs("0-200000")).toEqual([]);
  });
});
