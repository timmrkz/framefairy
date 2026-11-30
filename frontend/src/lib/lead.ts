// Who leads the clip list: the work in hand, which the list brings into
// view as its cards come, or a hand. A hand that scrolls the list, takes
// hold of it or picks a clip leads it from then on, and the work no
// longer pulls it back: Tim scrolled to other cards while a search found
// clips, and each card that came pulled him back, his report of 30
// November, issue #1044. The list follows again once new work starts, a
// job it has not seen: a search, or a clip made by hand.
//
// It is a job and not the rows that says the work is new. The rows of a
// search can show before its job does, and they go for a moment as a
// search ends, before the row that says what it found comes.
//
// The workspace keeps one for its video, so the transcript cards opened
// over the list and closed again do not forget the hand.
export class Lead {
  #hand = false;
  #seen = new Set<string>();

  // A hand moved the list, took hold of it or picked a clip.
  hand() {
    this.#hand = true;
  }

  // The jobs that have work in the list now. Answers whether one of them
  // is new, and then the list follows the work again.
  jobs(ids: Iterable<string>): boolean {
    let fresh = false;
    for (const id of ids) {
      if (!id || this.#seen.has(id)) continue;
      this.#seen.add(id);
      fresh = true;
    }
    if (fresh) this.#hand = false;
    return fresh;
  }

  // Whether the list brings the work into view.
  get follows(): boolean {
    return !this.#hand;
  }
}
