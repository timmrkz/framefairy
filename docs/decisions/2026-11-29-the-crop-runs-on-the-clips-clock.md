# The crop runs on the clip's clock

How a clip's keyframes steer its crop across its cuts. Pieces stop
holding keyframes of their own, and the crop of every piece is read
from one run of keyframes for the whole clip, on the frames the short
plays.

## The problem

The user, 29 November, after the arrow in the crop frame's corner went
missing past a cut and was patched:

> What I don't understand is how this can be a bug in the first place
> if the software design is actually correct. Because a property of a
> clip, like a cut, interfering with another property like the crop
> frame position and its own associated behaviors, just tells me that
> something is somehow fundamentally wrong in the way this is
> implemented.

And before the work began:

> please make sure that while we are fundamentally improving the
> architecture and the software design, the execution and runtime
> performance remains as good or increases. In theory, if the
> architecture gets better, the code gets simpler, so the execution of
> that code should also be faster.

In 30 words: every piece holds its own copy of every keyframe, moved
past each cut to a made-up moment of that piece. Whatever reads a
copy's moment as the keyframe's own breaks.

What was measured on the code as it is:

- A keyframe is a moment of the video, `CropMark.At`, kept in the plan.
  An edge or a cut dragged over keyframes carries one onto its edge,
  `carry`, the user's rule from 10 November, and that is not in question here.
- The crop holds across a cut on the clock the short plays, so a glide
  over a cut takes the time the short takes. To get that, `markedPieces`
  gives every piece of a turn a copy of every keyframe of that turn, and
  for a piece in another part of the clip moves the copy to
  `piece start + where the keyframe is on the clip - where the piece
  starts on the clip`. That moment is no moment of the keyframe, it is
  where the keyframe would be had the piece's own stretch of video run
  on.
- Six places read those copies: the render's crop filters, the frame's
  dress for the video preview, the glide lines on the clip timeline,
  `CropAt`, `SetCrop`'s question whether keyframes steer a piece, and
  the window, which is sent them as `SegmentView.Marks` and only writes
  them into a log line.
- The arrow asked the dress which keyframe holds the crop and was told
  the copy's moment. A patch gave every keyframe two more fields,
  `Copy` and `Placed`, the moment the copy stands for. The
  next reader of a copy would have to know about them too.
- A clip of six pieces, four cuts and forty keyframes, read from its
  plan, holds 6 × 40 copies before anything is drawn.

## Five simulations

### 1. Where state lives: the keyframes live on the clip alone

The keyframes are the clip's, `Clip.CropMarks`, carried as today. No
piece holds any. Whatever needs the crop of a frame builds the run of
keyframes from the clip's pieces and keyframes on the spot, on one
clock, the frames the short plays, counted from the clip's first frame.

- Layers: the plan, then `carry` (which keyframes show and where), then
  the run on the clip's clock, then its readers.
- What moves: `markedPieces` goes, and with it `Segment.Marks`,
  `SegmentView.Marks`, `CropMark.Copy` and `Placed`. A new value, the
  crop track, holds each piece's first frame of the video and of the
  clip, and the keyframes of each turn on the clip's frames.
- Names that cross: the six readers take the clip's keyframes beside
  its pieces, which four of them already have, the dress, the app's
  framing, the render and `SetCrop`.
- Next changes: a new kind of keyframe touches `carry` and the track,
  never the pieces. A new reader asks the track.
- Cost: one pull request in `engine/` and `cmd/framefairy-app/`, about
  as many lines out as in.

### 2. Who may know about whom: only a clock knows about cuts

The crop knows nothing of pieces. A clock turns a frame of the video in
a piece into a frame of the clip and back, and it is the only thing
that knows where the cuts are. The crop's run is a function of a frame
of the clip.

- Layers: pieces, then the clock, then the run of keyframes on it, then
  the readers.
- What moves: as in 1, and the clock is a value of its own, two lists of
  frames, used by the crop and by nothing else yet.
- Names that cross: the clock's two conversions. The run keeps its
  `at`, `holder`, `gliding` and `expr`, which now count frames of the
  clip, and ffmpeg's frame counter `n` starts at the piece's first frame
  of the clip instead of the video.
- Next changes: the captions and the playhead already have a clip's
  clock of their own, `Places` and the caption track. They could share
  this one later. Not done now: they count seconds, not frames, and
  nothing is broken there.
- Cost: as 1.

### 3. What changes together: keyframes kept on the clip's clock in the plan

A keyframe is written to the plan as seconds into the short, so it
needs no translation at all.

- What moves: every cut, trim and edge drag rewrites the keyframes after
  it, because the clip's clock shifts under them.
- Next changes: every gesture on the clip timeline touches keyframes.
- Against it: a keyframe is a moment of the video, like a thumbnail, by
  the user's choice, and removing a cut moves no keyframe, the user's report
  of 13 November. This makes cuts change keyframes on every edit, the
  coupling the user asked to take away, moved from reading to writing.
  Plans already made would need converting. Dropped.

### 4. What runs together: no run at all, each frame asks the keyframes

The crop of a frame is worked out from the clip's keyframes each time it
is asked, walking them, with no run built in advance.

- What moves: `cropRun` goes, the readers call one function.
- Against it: the dress asks up to 250 frames around the one shown, and
  the render's ffmpeg expression needs every stretch between keyframes
  at once anyway. Per frame it walks forty keyframes where a run halves
  to one. Slower on the path a person waits on, the video preview.
  Dropped, but its point is kept: nothing is copied.

### 5. What a test has to build: the crop of a moment from pieces and keyframes

A test of the crop after a cut should need the pieces, the keyframes
and a moment, and nothing else. Today it needs `markedPieces`, the turn
of each piece and `SegmentViews` before it can ask, and a test of the
dress built its pieces' keyframes by hand, which a real clip never has.

- What moves: the same as 1 and 2. The track is built from the clip's
  pieces and keyframes, and a test builds nothing else.
- Next changes: a test of a new reader needs no copies to be right.
- Cost: the tests that set `Marks` on a piece, fourteen lines, set them
  on the clip.

### 6. Added after the review: one clock for the whole clip

The review found that 1, 2 and 5 are one design, so a sixth was worked
through. The clip has one clock, shared by the crop, the playhead,
`Places`, and the captions, `CaptionMoment`, and every part of the app
that turns a moment of the video into a moment of the short asks it.

- What moves: the crop's frames, the playhead's seconds and the
  captions' seconds come from one value made from the clip's pieces.
- Names that cross: every reader of `Places` and of the caption track,
  in the engine and in the app, about twenty.
- For it: today the clip has two clocks, frames for the crop and seconds
  for the playhead and the captions. If they drifted apart, the user
  would see the same kind of bug, one property of a clip disturbing
  another.
- Against it now: the playhead and the captions work in seconds, which
  the video preview and libass need, and nothing is broken there. Moving
  them is a change of its own, several times the size of this one.
  Not done here. The crop track keeps its clock in one place, so this
  can follow without touching the crop again.

## What converges

Four of five keep the keyframes on the clip alone, and the same four
read the crop from one run on the clip's frames. 1, 2 and 5 are one
design seen from three sides, and 6 is that design grown to the
playhead and the captions, left for later. 3 is dropped because it makes cuts write
keyframes, the very coupling the user named. 4 is dropped for the video
preview's speed, and its point, nothing copied, is in the decision.

Kept from 2 alone: the clock is a value of its own inside the track,
so nothing else learns where a piece starts on the clip.

## The decision

```
plan            crop_marks, moments of the video        clips.go readCropMarks
  ↓
carry           which keyframes show, and where          cropmarks.go carry, carried
  ↓
crop track      each piece's first frame of the video     cropmarks.go cropTrack
                and of the clip, the keyframes on
                frames of the clip, each with its turn
  ↓
crop run        the crop of a frame of the clip           cropmarks.go cropRun
  ↓
readers         render, dress, glide lines, CropAt, SetCrop
```

- `Clip.CropMarks` stays the one list of keyframes a clip shows.
  `Segment` and `SegmentView` hold none.
- The track is built one way, from the pieces and keyframes as the
  window is sent them, by the render, the video preview and the glide
  lines alike, so the three cannot crop a frame differently. The review
  found the one case where two ways of building it did.
- The track turns frame `k` of the video in piece `i` into frame
  `k - first[i] + onClip[i]` of the clip, in whole frames, so nothing
  is rounded twice.
- Each keyframe goes onto the clip's clock through the piece that holds
  it, and steers every piece of its turn, as today.
- The run is the one there is, `cropRun`, counting frames of the clip.
  The render's expression counts `n + onClip[i]` where it counted
  `n + first[i]`.
- The dress names the keyframe that holds the crop by its own moment,
  the one the clip timeline shows. `Copy` and `Placed` go.
- `SetCrop` asks whether any keyframe of the piece's turn shows, which
  is what the copies answered.

## What follows

- It costs one pull request, in `engine/cropmarks.go`, `engine/dress.go`,
  `engine/clips.go`, `engine/edit.go`, `engine/render.go` and the app's
  framing.
- It buys a crop no cut can confuse, one place that knows where a piece
  is on the clip, and no copies made when a plan is read.
- Speed: reading a clip makes no copies, the render writes its filters
  from one track, and a frame's dress builds one track where it copied
  keyframes for a run per piece. Measured before and after with
  `engine/framing_bench_test.go`: every path timed got faster, the
  render's filters by a quarter, see the pull request.
- It was wrong if a crop moves by a frame past a cut where it did not
  before, other than where the old copies rounded seconds to a frame, or
  if a reader still needs to know which piece a keyframe was placed in.
