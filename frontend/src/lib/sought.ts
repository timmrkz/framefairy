// What the search over the settings typed, and how it answered, handed by
// the page to every text it draws, so each marks by the rule that chose
// what shows, see lib/settingsearch.ts. Outside the settings there is
// none, and a text is drawn as it is.
import { getContext, setContext } from "svelte";
import type { Mode } from "./settingsearch";

export type Sought = { typed: string; mode: Mode };

const KEY = Symbol("sought");
const NONE: Sought = { typed: "", mode: "exact" };

export function giveSought(now: () => Sought) {
  setContext(KEY, now);
}

export function takeSought(): () => Sought {
  return getContext<(() => Sought) | undefined>(KEY) ?? (() => NONE);
}
