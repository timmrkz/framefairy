// A clip carried by the hand onto a day, from its card in the clip list or
// from the day it is on. The place it is let go over says so itself, with
// data-day, so what is carried knows nothing of where it can go.
import type { Attachment } from "svelte/attachments";

export interface Carried {
  video: string;
  plan: string;
  clip: string;
  title: string;
  picture?: string;
}

// How far the hand goes before a press is a carry and no click.
const FAR = 5;

export class Carry {
  // What is in the hand, where the hand is, and the day under it.
  what = $state<Carried | null>(null);
  x = $state(0);
  y = $state(0);
  day = $state("");

  constructor(private drop: (what: Carried, day: string) => void) {}

  // Lets a hand carry what off the element. A press that goes nowhere is
  // the element's own click, as if this were not here.
  from(what: () => Carried | null): Attachment<HTMLElement> {
    return (node) => {
      let end: (() => void) | null = null;
      const press = (e: PointerEvent) => {
        const thing = what();
        if (!thing || e.button !== 0 || end) return;
        const [x, y] = [e.clientX, e.clientY];
        const move = (m: PointerEvent) => {
          if (m.pointerId !== e.pointerId) return;
          if (!this.what && Math.hypot(m.clientX - x, m.clientY - y) < FAR) return;
          this.what = thing;
          this.x = m.clientX;
          this.y = m.clientY;
          const over = document.elementFromPoint(m.clientX, m.clientY)?.closest<HTMLElement>("[data-day]");
          this.day = over?.dataset.day ?? "";
        };
        const up = (m: PointerEvent) => {
          if (m.pointerId !== e.pointerId) return;
          const day = this.day;
          const carried = !!this.what;
          end?.();
          if (!carried) return;
          // The click the browser sends after it is no click on a card.
          window.addEventListener("click", swallow, { capture: true, once: true });
          setTimeout(() => window.removeEventListener("click", swallow, { capture: true }));
          if (day) this.drop(thing, day);
        };
        const key = (k: KeyboardEvent) => {
          if (k.key !== "Escape" || !this.what) return;
          k.preventDefault();
          k.stopPropagation();
          end?.();
        };
        const cancel = () => end?.();
        end = () => {
          window.removeEventListener("pointermove", move);
          window.removeEventListener("pointerup", up);
          window.removeEventListener("pointercancel", cancel);
          window.removeEventListener("keydown", key, true);
          this.what = null;
          this.day = "";
          end = null;
        };
        window.addEventListener("pointermove", move);
        window.addEventListener("pointerup", up);
        window.addEventListener("pointercancel", cancel);
        window.addEventListener("keydown", key, true);
      };
      node.addEventListener("pointerdown", press);
      return () => {
        node.removeEventListener("pointerdown", press);
        end?.();
      };
    };
  }
}

function swallow(e: MouseEvent) {
  e.preventDefault();
  e.stopPropagation();
}
