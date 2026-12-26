// Whether a name answers what was typed in the search field over a list.
//
// It answers when it holds what was typed, or when the letters typed come
// in it in order, in pieces. A piece that starts a word is free, so amtyp
// finds American Typewriter and brnar Bridge Narrow. A piece that starts
// in the middle of a word is allowed once for every two letters typed, so
// a letter left out, helvtica for Helvetica, or a few letters from inside
// the name, tms for Times, still find it. What it keeps out is a name
// where every letter typed was picked out of somewhere else in it, which
// is how a long name came up for almost anything. Spaces typed count for
// nothing, and neither does the case.
export function matches(name: string, typed: string): boolean {
  return matchedAt(name, typed) !== null;
}

// Which letters of the name answered what was typed, by their place in
// it, or null when the name does not answer. Nothing typed is answered by
// every name, with no letters marked. Where the letters typed come in
// several pieces, the one with the fewest pieces from the middle of a
// word is the one marked.
export function matchedAt(name: string, typed: string): number[] | null {
  const want = typed.toLowerCase().replace(/\s+/g, "");
  if (!want) return [];
  const have = name.toLowerCase();
  const whole = have.indexOf(typed.trim().toLowerCase().replace(/\s+/g, " "));
  if (whole >= 0) return run(whole, typed.trim().replace(/\s+/g, " ").length);
  // Letters typed that do not all come in the name in order answer it in
  // no way, which one walk along it tells before anything is worked out.
  // Most names a search passes are of that kind.
  let next = 0;
  for (let at = 0; at < have.length && next < want.length; at++) if (have[at] === want[next]) next++;
  if (next < want.length) return null;
  const starts = [...name].map((c, i) => {
    if (i === 0) return true;
    const before = name[i - 1];
    if (!/[\p{L}\p{N}]/u.test(before)) return true;
    // A capital after a small letter starts a word, as in FreeSerif, and
    // so does a digit after a letter, as in Bodoni 72 written Bodoni72.
    if (/\p{Lu}/u.test(c) && /\p{Ll}/u.test(before)) return true;
    return /\p{N}/u.test(c) !== /\p{N}/u.test(before);
  });
  // The fewest pieces from the middle of a word the rest of the letters
  // need, and where the next letter is taken for it, worked out once per
  // place, so a name full of the same letter costs no more than any other.
  const known = new Map<string, [number, number]>();
  const fewest = (letter: number, last: number): [number, number] => {
    if (letter === want.length) return [0, -1];
    const key = `${letter} ${last}`;
    const seen = known.get(key);
    if (seen !== undefined) return seen;
    let best: [number, number] = [Infinity, -1];
    for (let at = last + 1; at < have.length && best[0] > 0; at++) {
      if (have[at] !== want[letter]) continue;
      const piece = at === last + 1 || starts[at] ? 0 : 1;
      const cost = piece + fewest(letter + 1, at)[0];
      if (cost < best[0]) best = [cost, at];
    }
    known.set(key, best);
    return best;
  };
  if (fewest(0, -1)[0] > Math.ceil(want.length / 2)) return null;
  const at: number[] = [];
  for (let letter = 0, last = -1; letter < want.length; letter++) {
    last = fewest(letter, last)[1];
    at.push(last);
  }
  return at;
}

// Where a longer text, like what an info mark explains, holds what was
// typed, as it stands and from the start of a word. Letters picked out of
// a long text in order would answer almost anything, and so would a few
// letters inside its words, so these take it whole, and from three
// letters on, as fewer are found in any text.
export function heldAt(text: string, typed: string): number[] | null {
  const want = typed.trim().replace(/\s+/g, " ").toLowerCase();
  if (want.length < 3) return null;
  const have = text.toLowerCase();
  for (let at = have.indexOf(want); at >= 0; at = have.indexOf(want, at + 1)) {
    if (at === 0 || !/[\p{L}\p{N}]/u.test(text[at - 1])) return run(at, want.length);
  }
  return null;
}

// Where a name holds what was typed as it stands, anywhere in it.
export function containedAt(name: string, typed: string): number[] | null {
  const want = typed.trim().replace(/\s+/g, " ").toLowerCase();
  if (!want) return [];
  const at = name.toLowerCase().indexOf(want);
  return at < 0 ? null : run(at, want.length);
}

function run(from: number, length: number): number[] {
  return Array.from({ length }, (_, i) => from + i);
}

// A text cut into the pieces that answered and the pieces between, to be
// drawn with the ones that answered marked. Letters that answered in one
// word are marked with the letters between them, so licnce marks Licence
// whole, rather than Lic and nce. Letters in two words stay two marks.
export function marked(text: string, at: number[] | null): { text: string; hit: boolean }[] {
  const on = new Set(at ?? []);
  const sorted = [...on].sort((a, b) => a - b);
  for (let i = 1; i < sorted.length; i++) {
    const between = text.slice(sorted[i - 1] + 1, sorted[i]);
    if (/^[\p{L}\p{N}]*$/u.test(between)) for (let j = sorted[i - 1] + 1; j < sorted[i]; j++) on.add(j);
  }
  const out: { text: string; hit: boolean }[] = [];
  for (let i = 0; i < text.length; i++) {
    const hit = on.has(i);
    const last = out[out.length - 1];
    if (last && last.hit === hit) last.text += text[i];
    else out.push({ text: text[i], hit });
  }
  return out;
}
