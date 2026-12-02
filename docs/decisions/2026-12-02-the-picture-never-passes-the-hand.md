# The picture never passes the hand

2 December 2026, for the issue of the video preview going back and forth on a slow drag to the left, in one pull request. It builds on [The video preview keeps up with the hand](2026-11-20-the-video-preview-keeps-up-with-the-hand.md), whose planner stays: one rule, `plan`, asked after every frame. This record changes what that planner may put on screen, and so what it reads.

## The problem

The user, on 1 December, with a report from their Mac:

> There is a bug in the way frames are either decoded or shown in the video preview when I slow drag from right to left. It's somehow stuttering as if the previous frame to the left is shown, but then the next thing that's shown is somehow one of the next frames to the right even though I'm constantly moving towards the left. [...] it's just stuck in this like back and forth.

And on 2 December, asking for this change:

> I don't just want a workaround or a patch to make some symptom work now. I would like to get the root cause addressed, which means that we have to better understand the underlying issue in the algorithm as it is being implemented. So we should treat it as architectural change and get 5 independent simulations in order to see what converges and how the best design should look like.

What was measured on the code as it is:

- The two drags of the report, played in the drag simulation of `engine/drag_test.go` with the report's places, 50 frames a second, a key frame every 49 frames and a video preview of 1472 by 828: about half the frames shown moved the picture to the right while the hand went left. The same drags played the other way had one such frame each.
- A sixth target was added to the simulation: the picture never passes the hand while it drags. On main it fails on 78 of the 106 simulated drags, not only on slow drags to the left. Fast drags, wandering drags and drags that turn round pass the hand too, by up to 66 frames on the reported drags.
- The simulation did not see it before because it ran at 1012 by 570. There the 192 MB of kept frames hold 62 frames and a whole span of key frames fits. At the user's size they hold 30, fewer than the 49 of a span, so the branch that reads a whole span behind a hand dragging left is off, and the read behind it, `most(lookBack, true)`, comes to nothing.

## Five simulations

Each was worked out by an agent of its own that saw none of the others, from one principle, built as a rough prototype and run in the simulation with the six targets. The numbers are one run each.

### 1. What the eye sees decides

Start from the picture. While the hand drags, the picture shows the hand's frame if it is there, otherwise the frame nearest the hand that lies between the picture and the hand, and otherwise it holds still. "Nearer the hand than the picture" is the wrong measure, because distance has no side and the eye judges direction.

- Moves: `onTheWay` becomes the between test and is used everywhere, `towardFar` goes. A picture past the hand with a key frame between them has that key frame read first, `keyBetween`. The read behind a hand dragging left stops at a key frame and reaches as far as the kept frames hold.
- Boundaries: nothing new crosses to the window.
- Result: drags missing a held target, 78 of 106 before, 5 after. The longest stand-still on the one-second video, on the mean of its 23 drags, 10.7 ms before and 25.5 ms after.
- Cost: `engine/schedule.go`, 89 lines added and 58 removed, one pull request.

### 2. Where state lives

What a kept frame costs and how they are let go of. The budget is set in bytes when the need is in frames, a cliff not a slope. Frames are let go of oldest first, so the frames the hand needs next go while the next span is read. And `lookRun.next` stands both for the next frame handed over and for where the decoder stands, which is wrong after an open at a key frame.

- Moves: while the hand drags, the kept frames may grow to two spans and a few frames, never under 192 MB and never over a cap. Frames are let go of in the order the hand reaches them last. `onTheWay` never shows a frame past the hand. `goesOn` reads where the decoder really stands, `lookRun.at`.
- Boundaries: none change. Two lines in `playing.go`.
- Result: 78 of 106 before, 6 after. The longest stand-still on the user's two drags went from 159 ms to 19 ms and from 159 ms to 55 ms. The memory kept while dragging the user's video, 629 MB instead of 201 MB, back to 201 MB at rest.
- Cost: 146 lines added and 7 removed, and a reading of the machine's whole memory for the cap, not built.

### 3. What runs together

The decoder's work laid out in time. A drag to the left wants the spans in reverse order, each read forward.

- Moves: what is shown is only between the picture and the hand. The hand's run stops at the hand. A picture right of the hand has the key frame after the hand read first. The read ahead of a hand dragging left is cut into pieces at fixed frames of each span, the highest first, each read forward, and a move of the hand its way never stops it.
- Two decoders, the record's candidate D, simulated as a switch: a second stream changed the stand-stills by 0 to 1 % on one lane and was up to 24 % slower where the lanes share the chip. One stream stays.
- Result: drags missing a target, on the one-second video 15 of 23 before and 4 after, on the reported drags 10 of 10 before and 1 after. The mean longest stand-still on the reported drags, 60.6 ms before and 52.6 ms after, 13 % faster, ± 1 % over three runs. On the one-second video it grew from 10.7 ms to 18.9 ms.
- Cost: 110 lines added and 10 removed in one file.

### 4. Who may know about whom

The rule for what goes on screen had seven copies in three places: `onTheWay`, `towardFar`, the loop in `best`, `answer` with `keptSeen`, `nearer`, `landing`, and the simulated window. `towardFar` already said the right thing, only frames between the picture and the hand. `nearer` started a run going left at a frame past the hand, so there was something nearer to show.

- Moves: the window says where the hand is and what is on screen, and draws by the order it asked, never by where a frame lies. The app's queue already does, `FrameQueue.passing`. The simulated window had a distance test the app does not have, and now draws the way the app does. One function, `Schedule.shows`, is the show rule, and `best` and `answer` go through it. The planner asks it: `keyPassed` opens at the key frame between the hand and the picture, the read behind keeps the frames nearest the hand that fit, `goesOn` counts from where the decoder stands, and `flying` falls away.
- Names crossing each boundary: window to Go 9 before and 9 after, Go to window 8 and 8, names the simulated window reads to place a frame 3 and 0, copies of the show rule 7 and 2.
- Result: 78 of 106 before, 3 after. The mean longest stand-still on the one-second video, 10.7 ms before and 19.4 ms after.
- Cost: 134 lines added and 105 removed.

### 5. One measure for the planner

The flags of the planner, `early`, `back`, `step`, `flying`, `landing`, `towardFar`, `sides`, `around`, `lookFast`, `lookSeek`, each patch one missing measure. Write it down as one cost, the frames between the picture and the hand over the next frames of the screen, and let the planner price a few candidate runs and take the cheapest.

- Moves: a new `engine/measure.go` with the show rule, `notPast`, and `choose` and `price`, which use the decoder's costs. Six of the ten flags stop deciding anything on the drag path.
- Result: 64 of 92 before, 12 after. Passes went to none, but targets 2 to 5 got worse, the worst stand-still from 21 ms to 132 ms. The price is short-sighted: it assumes nothing is read after the run it prices, and a fresh run always looks better than one half done.
- Cost: 393 lines added and 152 removed, three pull requests.

## What converges

Kept, because it came back in most of them:

- **One show rule.** The picture may show the hand's own frame, or while the hand drags a frame between the picture and the hand, never past it. All five. Four made it one function every other part asks, the way simulation 4 drew it.
- **The planner asks the show rule and copies nothing.** Its first frame is the one the show rule will put up soonest. A picture that lags behind a hand going left has the key frame between them read first, about an open's time, in simulations 1, 2, 3 and 4.
- **The read behind a hand going left keeps working where a span does not fit the kept frames.** It reads from the key frame and keeps the frames nearest the hand that fit. In 1, 2, 3 and 4 it read nothing at the user's size.
- **The decoder's place is where it stands**, not where the next frame handed over would be, found by 2 and 4.
- **One stream.** Simulation 3 measured the second and it bought nothing on one chip.
- **The simulation's targets.** Three of the five found that the sixth target judged a frame against a hand that had moved in the same millisecond, and four found that the second target's allowance counted the time to a frame past the hand. Both are fixed. Where the picture is past the hand, the second target's allowance now counts the time to the first frame between them, which is up to 3.8 ms more for each frame the picture is past the hand. Its 50 ms and 25 ms are as before.

Dropped:

- **The priced planner of simulation 5.** It is the most code and scored the worst, and its fault, a short-sighted price, needs more of it. What it found stays: the flags patch one missing measure, and the show rule is that measure.
- **Two streams**, until the decoder's lines on the user's Mac show that two make more frames than one.

Kept for a reason, from one only:

- **Kept frames that grow while the hand drags**, from simulation 2. It is the only one that made the user's drags shorter by much, and it costs memory a person would not expect. It is a separate step, for the user to decide, see What follows.

## The decision

Three layers, each using only the ones under it:

1. **The window.** It says where the hand is and which frame is on screen, and draws what it is sent in the order it asked. It decides nothing about where a frame lies. Unchanged.
2. **The show rule**, `Schedule.shows` in `engine/schedule.go`. It reads the look's place, the frame on screen and whether the hand drags, and nothing of the decoder. Which kept frame answers a look is `best`, which takes only frames the show rule allows, and of the frames kept from before only those from the key frame before the hand on: a kept frame of a stretch the hand left is a frame of where the hand had been, which flashed up for a moment on a far jump.
3. **The planner**, `plan` and `want`. It asks the show rule which frame can go up soonest, then reads around the hand as before. It knows the decoder's costs, the key frames and what is kept.

Under them the decoder, one stream at a time, as before.

## What follows

- It buys a picture that only ever moves toward the hand, the way the hand goes.
- It costs time where the picture lags behind a hand going left: the picture holds still until a frame between it and the hand is there, where it used to jump. The numbers are in the pull request.
- Kept frames that grow while the hand drags are the next step if the user wants it, with a cap from the machine's memory.
- The key frames are still guessed from the ones the decoder was seen to open at. In the user's video a span of 50 was guessed for a real 49. A guess of two seconds, then 250 frames, was tried. It made the drags quicker, but those are the simulated videos' own spans, and it hung a walk whose video has a key frame every 12 frames, so it was taken out. Reading the key frames from the file once would make the key frame between the hand and the picture exact.
- A search for the best schedule that knows the hand's whole path, run around each drag that still missed a target, met every target, so the targets can be met without passing the hand. It also showed that the simulated window asked for the frames around a place only once the hand let go, where the app asks after every frame that comes, so the simulated decoder rested where the app's would not. The simulated window now asks as the app does.
- One wandering drag on the video with a key frame every second, seed 11, still misses the second target, 95 % of its waits within 30 ms against 25, where the hand moves 180 frames a second, about as fast as the decoder makes pictures. The search meets it only because it knows where the hand goes next. The hand's pace, tried as a stand-in for that, opened the next span too late on this drag and too early where the hand stopped, and made 11 drags miss a target where 1 did, so it was taken out again. The user accepted this drag as the decoder's limit, and the simulation holds it to its 30 ms.
- It was wrong if a report from the user's Mac shows the picture passing the hand, or a slow drag to the left standing still longer than the drag line of the report before it.
