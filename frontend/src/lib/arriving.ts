// The clips on their way into the list, from every job alike, as the Go
// side says each card shows, see CardView in cmd/framefairy-app/cards.go:
// where it lies, what it says and how far it has come, whether it stopped,
// and which card of a search wears its fill. A clip the model named and a
// clip made with I or O come in the same way. What is laid over them here
// is only what a hand did that the Go side has not answered yet: Stopping
// pressed, and Continue and Remove on a card that stopped.
import type { CardView, Job } from "./api";

export type Arriving = CardView & {
  // Told to stop and not stopped yet, so it keeps its fill and stops
  // moving.
  still?: boolean;
  // Why a card that failed failed, said whole in Report a Problem.
  full?: string;
  // A card that stopped is carried on with a click, or Continue at the
  // head of the list, and removed with its bin, so it is not made, issue
  // #257, or with the search it was on the way from, issue #431.
  oncontinue?: () => void;
  onremove?: () => void;
  // The removal under way: the card says Removed and offers the clip back
  // while its time runs down, see Removed.
  away?: Away;
};

// A card being removed: how much of its time it has used, in seconds,
// what putting it back does, and what a hand on it holding its time and
// letting it go does. The time is the Go side's, which forgets the work
// once it is up, see removal.go, so the card only draws it. together
// names the work it is removed with, so every card of it and its row hold
// and run down as one, see Busy.
export type Away = {
  spent: number;
  // How many seconds it has in all, as Go keeps them, JobAway.whole.
  whole: number;
  together?: string;
  onputback: () => void;
  onhold: (held: boolean) => void;
};

// What the episode does with work that stopped, a search or a clip made
// by hand: remove it, and say how its removal stands. Work that could not
// be removed is Stopped again, and why is a toast.
export type Hand = {
  remove: (job: Job) => void;
  away: (job: Job) => Away | undefined;
};

// arriving is every card the jobs of an episode have on the way, with
// what a hand did laid over them. stopping is the jobs told to stop that
// have not said so yet, which keep their fill and stop moving.
export function arriving(
  jobs: Job[],
  stopping: (job: Job) => boolean,
  carryOn: (job: Job) => void,
  hand?: Hand,
): Arriving[] {
  const out: Arriving[] = [];
  for (const job of jobs) {
    for (const card of job.cards ?? []) {
      if (card.stopped) {
        out.push({
          ...card,
          full: card.failed ? card.error : undefined,
          oncontinue: () => carryOn(job),
          onremove: hand ? () => hand.remove(job) : undefined,
          away: hand?.away(job),
        });
      } else if (stopping(job)) out.push({ ...card, what: "Stopping", still: true });
      else out.push(card);
    }
  }
  return out;
}
