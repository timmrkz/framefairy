import { expect, test } from "vitest";
import { sentence } from "./steps";

test("a line of the engine's reads as a sentence", () => {
  expect(sentence("fetching 12 MB of 500 MB")).toBe("Fetching 12 MB of 500 MB");
  expect(sentence("  ")).toBe("");
});
