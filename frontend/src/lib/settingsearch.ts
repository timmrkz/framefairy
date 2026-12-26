// What the search over the settings shows: the areas and rows that answer
// what was typed, the way Chrome's settings search does. It is the search
// The Ether Times has over its settings, brought here with its rules.
//
// A row answers by its name, by a choice in its list, by the line under
// its name, or by the head it stands under, and an area whose head
// answers shows whole. Three ways of answering are tried in turn, and the
// first that finds anything is the one the search shows and marks, so
// what is marked is always why it shows:
//
// - exact: a name or a line under one holds what was typed as it stands,
//   or another word for the row starts with it,
// - notes: the words behind an info mark hold it from the start of a
//   word, see heldAt, which lights the mark and shows its area whole,
// - fuzzy: a name holds the letters typed in order, as a list answers its
//   search field, see match.ts, for a word typed wrong. A line under a
//   name is long enough to hold almost any letters in order, so it does
//   not answer this way.
import { containedAt, heldAt, matchedAt } from "./match";

export type SearchRow = {
  id: string;
  name: string;
  // The line under the row's name, as it is on screen.
  line?: string;
  // The choices of the row's list, the one it has among them.
  choices?: string[];
  // The head inside its area the row stands under.
  group?: string;
  // Other words people have for the row, that are not on the page.
  also?: string;
};

// note is the words behind the area's info mark. A whole area shows all its
// rows when one answers, and they all count.
export type SearchArea = { id: string; head: string; note?: string; whole?: boolean; rows: SearchRow[] };

export type Mode = "exact" | "notes" | "fuzzy";

export type Found = {
  searching: boolean;
  mode: Mode;
  // How many rows show.
  count: number;
  row: (area: string, id: string) => boolean;
};

// Which letters of a text a search marks: of a name in exact and fuzzy,
// of the line under one in exact, of the words behind an info mark in
// notes, and nothing otherwise.
export type Kind = "name" | "line" | "note";
export function marksOf(text: string, typed: string, mode: Mode, kind: Kind = "name"): number[] | null {
  if (typed.trim() === "" || !text) return null;
  if (kind === "note") return mode === "notes" ? heldAt(text, typed) : null;
  if (mode === "exact") return containedAt(text, typed);
  return mode === "fuzzy" && kind === "name" ? matchedAt(text, typed) : null;
}

const answers = (text: string | undefined, typed: string, mode: Mode, kind: Kind = "name") =>
  !!text && marksOf(text, typed, mode, kind) !== null;

const rowAnswers = (row: SearchRow, typed: string, mode: Mode) =>
  answers(row.line, typed, mode, "line") ||
  (mode === "exact" && !!row.also && heldAt(row.also, typed) !== null) ||
  [row.name, row.group, ...(row.choices ?? [])].some((t) => answers(t, typed, mode));

export function search(areas: SearchArea[], typed: string): Found {
  if (typed.trim() === "") return { searching: false, mode: "exact", count: 0, row: () => true };
  for (const mode of ["exact", "notes", "fuzzy"] as const) {
    const shown = new Map<string, Set<string>>();
    let count = 0;
    for (const a of areas) {
      const whole =
        answers(a.head, typed, mode) ||
        answers(a.note, typed, mode, "note") ||
        (a.whole === true && a.rows.some((r) => rowAnswers(r, typed, mode)));
      const rows = a.rows.filter((r) => whole || rowAnswers(r, typed, mode));
      if (rows.length === 0) continue;
      shown.set(a.id, new Set(rows.map((r) => r.id)));
      count += rows.length;
    }
    if (count > 0) {
      return { searching: true, mode, count, row: (area, id) => shown.get(area)?.has(id) ?? false };
    }
  }
  return { searching: true, mode: "exact", count: 0, row: () => false };
}

// The choices of a list other than the one it has that answer, which the
// row names under it, since they are out of sight until the list opens.
export function otherChoices(choices: string[], chosen: string | undefined, typed: string, mode: Mode): string[] {
  return choices.filter((c) => c !== chosen && answers(c, typed, mode));
}
