import { describe, expect, test } from "vitest";
import { laps, shift } from "./onward";

// Issue #1084: the fill of a model's download flashed at its head once a
// second, and the user asked that progress never be seen going back.
describe("a fill of work in hand", () => {
  test("keeps its fill while the share holds or grows", () => {
    const lap = laps();
    expect([0, 0.03, 0.0301, 0.0301, 0.5, 1].map(lap)).toEqual([0, 0, 0, 0, 0, 0]);
  });

  test("gets a new fill when the share falls, never the old one going back", () => {
    const lap = laps();
    expect([0.4, 0.9, 0.1, 0.2, 0.05].map(lap)).toEqual([0, 0, 1, 1, 2]);
  });

  test("starts afresh after a spell with no share", () => {
    const lap = laps();
    expect([0.8, -1, 0.1].map(lap)).toEqual([0, 0, 0]);
  });

  test("stands its head on a whole pixel, counted from the control's left edge", () => {
    expect(shift(0.03)).toBe("translateX(calc(round(0.030000 * 100cqw, var(--hair)) - 100cqw))");
    expect(shift(-0.5)).toBe(shift(0));
    expect(shift(2)).toBe(shift(1));
  });
});
