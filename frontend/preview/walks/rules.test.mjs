import { describe, expect, test } from "vitest";
import { overlaid } from "./rules.mjs";

// The walks' video runs at five frames a second. The clip has a part cut
// out between 12.6 and 13.6, and a caption over the second piece.
const frame = 0.2;
const state = {
  segments: [
    { start: 0, end: 7.2 },
    { start: 8.2, end: 12.6 },
    { start: 13.6, end: 24.8 },
  ],
  captions: [{ from: 10.5, to: 12.5 }],
};
const sample = (o) => ({ playing: false, video: false, crop: true, shade: true, captions: true, late: false, drawn: 0, ...o });

describe("what lies over the video preview", () => {
  // Seen in CI: paused in the cut at 13.0, a click put the playhead at
  // 11.1 and play was pressed, and the frame of 13.0 stayed up, with no
  // crop frame, for 15 animation frames before the frame of 11.0 came.
  test("follows the frame on screen while the frame for the playhead is on its way", () => {
    const samples = [
      sample({ at: 11.1, pictured: 65, crop: false, shade: false, captions: false, drawn: 1 }),
      sample({ at: 11.1, pictured: 65, crop: false, shade: false, captions: false, playing: true, drawn: 2 }),
      sample({ at: 11.1, pictured: 55, playing: true, drawn: 3 }),
      sample({ at: 11.2, pictured: 56, playing: true, drawn: 4 }),
    ];
    expect(overlaid(samples, state, frame)).toBeNull();
  });

  // The frame for the playhead that never comes: the picture stays on the
  // frame of 13.0 in the cut while the clip plays on from 11.1 to 12.3.
  test("wants the frame for the playhead within two frames of it", () => {
    const samples = Array.from({ length: 300 }, (_, i) =>
      sample({ at: 11.1 + (1.2 * i) / 299, pictured: 65, crop: false, shade: false, captions: false, playing: true, drawn: Math.floor(i / 10) }),
    );
    expect(overlaid(samples, state, frame)).toMatch(/^on the clip at 11\.50\d, playing, the video preview still shows frame 65, outside the clip, with no crop frame, since the playhead was at 11\.100$/);
  });

  test("wants the frame for a paused playhead within a second of the page's frames", () => {
    const samples = Array.from({ length: 62 }, (_, i) =>
      sample({ at: 11.1, pictured: 65, crop: false, shade: false, captions: false, drawn: i }),
    );
    expect(overlaid(samples, state, frame)).toBe(
      "on the clip at 11.100, paused, the video preview still shows frame 65, outside the clip, with no crop frame, since the playhead was at 11.100",
    );
  });

  test("wants the crop frame on a frame of a piece, wherever the playhead is", () => {
    const samples = [sample({ at: 13.2, pictured: 55, crop: false, shade: false })];
    expect(overlaid(samples, state, frame)).toBe("on the clip at 13.200, paused, on frame 55, the video preview shows no crop frame");
  });

  test("wants the caption on a frame of a piece under a caption", () => {
    const samples = [sample({ at: 11.1, pictured: 55, captions: false })];
    expect(overlaid(samples, state, frame)).toMatch(/the engine has a caption and the video preview shows none/);
  });

  test("wants nothing over the picture on the video", () => {
    const samples = [sample({ at: 11.1, pictured: 55, video: true, shade: false, captions: false })];
    expect(overlaid(samples, state, frame)).toBe("on the video at 11.100, paused, the video preview shows the crop frame");
  });

  test("wants no crop frame before the first frame is up", () => {
    const samples = [sample({ at: 14.1, pictured: -1, crop: false, shade: false, captions: false })];
    expect(overlaid(samples, state, frame)).toBeNull();
  });
});
