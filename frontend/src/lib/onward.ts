// How a fill of work in hand follows its share, see Busy. How far work has
// come only ever goes forward, so the fill only ever glides forward, and it
// stands on a whole pixel of the screen, so a report that moves the work on
// by less than a pixel moves nothing.

// laps gives a counter of fills for one place that shows work: the number
// stays while the share holds or grows, and goes up when the share falls,
// which is work starting over, a step after the one before. A new number
// is a new fill standing where the share is, never the old one sliding
// back. No share, -1, is no fill, and what follows it starts afresh.
export function laps(): (fraction: number) => number {
  let last = -1;
  let lap = 0;
  return (fraction) => {
    if (fraction >= 0 && fraction < last) lap++;
    last = fraction;
    return lap;
  };
}

// shift is how far left of its place a fill as wide as its control stands,
// for share, as a transform: its head, the share of the width, on a whole
// pixel of the screen, --hair in app.css, counted from the control's left
// edge, which is where the head is measured from. 100cqw is the width of
// the fill's own box, which is a container for this.
export function shift(fraction: number): string {
  const share = Math.min(Math.max(fraction, 0), 1).toFixed(6);
  return `translateX(calc(round(${share} * 100cqw, var(--hair)) - 100cqw))`;
}
