# Go names the frames the window keeps

8 December 2026, for the issue of the video preview's frames kept twice, in Go and in the window, each with its own limit, in one pull request. It builds on [The video preview keeps up with the hand](2026-11-20-the-video-preview-keeps-up-with-the-hand.md) and [The picture never passes the hand](2026-12-02-the-picture-never-passes-the-hand.md), whose planner and show rule stay. This record changes who decides which frames the window keeps.

## The problem

The issue, from the architecture review of December:

> Two owners for one set of frames: the window evicts by its own rule, and Go plans by a copy of what it thinks is left.
>
> One owner. Go names in each answer what the window keeps, and the window keeps that list and nothing by a rule of its own. The stand-in windows follow the same list.

What was measured on the code as it is:

- The window keeps 64 frames or 192 MB, the one used longest ago going first, `keep` in `frontend/src/lib/frames/app.ts`. At the size of the user's report, 1472 by 828, 192 MB is 41 frames, not 64.
- Go plans from what the window last said it holds around the hand, `held` in `engine/schedule.go`, told with a look that rests and with each Near. Between two of them the window lets go of frames for the ones that come, and Go does not hear of it. An earlier fix, the slow drag that finds the frames the window held, forgets `held` once the hand moves, so the copy lives only while the hand rests.
- The press walk of `engine/press_test.go`, the speed walk's 29 presses, kept 64 frames whatever their size. With the window's real rule, 64 frames or 192 MB, on the simulated decoder of the user's Mac, three runs that agreed to the frame:

| size | rest between presses (ms) | word keys that found their frame missing | frames decoded | frames sent again |
| --- | ---: | ---: | ---: | ---: |
| 1012 by 570 | 150 | 0 | 241 | 5 |
| 1472 by 828 | 150 | 2 | 459 | 28 |
| 1472 by 828 | 300 | 0 | 418 | 28 |
| 1920 by 1080 | 150 | 6 | 473 | 29 |
| 1920 by 1080 | 300 | 0 | 532 | 45 |

  The bigger the video preview, the fewer frames fit in the window's 192 MB, the more the window let go of what Go counted as held, and the more the decoder read again. At 1920 by 1080 the longest press waited 145 ms for its frame.
- The stand-in windows the simulations use did not follow the window's rule: the drag simulation's window never let go of a frame, and the press walk's kept 64 with no limit in bytes. So the simulations could not see this.

## Five simulations

Each is worked through on the code as it is, from one principle. Names that cross the boundary between the window and Go are counted on the requests for frames: what the window says it holds, and what Go says to keep.

### 1. Where state lives

The set of frames the window keeps is state. It gets one home and one writer: Go, which decides every frame the window is sent. Go keeps the set beside the schedule, by frame and size, the one used last first, with the window's one limit, 192 MB. Every answer to a look, a Near and an Ahead names the set as it stands, with a number that grows with each answer, and the window keeps exactly the frames the newest set names. Requests reach Go in any order and answers come back in any order, so the number decides: an older answer's set is not applied, and its frames are kept only when the newest set names them.

- Moves: the window's limits, `KEPT_FRAMES` and `KEPT_BYTES`, its eviction in `keep` and `used`, and the lists it sends of what it holds around a place, go. Go's `held`, `heldOf` and `hold` go: Go knows. `Hand.Holds` goes, `Near` takes no `has`.
- Crosses: window to Go, what it holds, 4 names before (`kept`, a look's `has`, Near's `has`, Ahead's `has`) and 2 after (`kept`, Ahead's `has` for the cards only). Go to window, 1 before (`X-Frames-Keep`, the words' frames to keep as used last) and 2 after (`X-Frames-Keep` and its number).
- A window Go does not know, by its name, holds nothing. A look for a frame the set names says the window lost it, an answer that never arrived, and Go takes it out.
- Next changes: a different limit, or a limit from the machine's memory, is one constant in Go.
- Cost: `engine/schedule.go`, `cmd/framefairy-app/frames.go`, `app.ts`, `pull.ts`, the stand-in windows. One pull request.

### 2. Who may know about whom

The window owns its frames and Go never remembers them. Every request carries what the window holds, the whole set, and Go plans from the newest request alone.

- Moves: `held` is replaced by the set of the newest request. The window keeps its rule.
- What it leaves: the window still lets go of frames between two requests as frames come in, and Go plans on the set of the last request until the next. While the hand rests no request comes, and the reading ahead fills the window and lets go of the frames around the hand, which Go goes on counting. It is the issue's cause with a shorter life.
- Crosses: window to Go, up to 192 MB of frames named on every request, 830 numbers at a small video preview.
- Cost: less code than 1, and two rules still, one in each place.

### 3. What changes together

One store of frames, in Go only. The window keeps what is on screen and the cards, and asks Go for every other frame. Go answers from its kept frames.

- Moves: the window's `kept`, `near`, `tell` and every list of what it holds go, and so do `Near` and `HasNear` on the Go side.
- What it costs: a step with the arrow keys that now finds its frame in the window becomes a request. `HasNear` records that a slow drag waited for a look at every step, 10 ms in the cloud, where the window that held its frames took 1 ms. Each frame crosses again, 4.9 MB at the user's size.
- Cost: the most code removed, and every step slower. Dropped for the speed rule.

### 4. What runs together

Go's own kept frames and the window's are the same frames, read once, held twice, up to 384 MB together. Let Go keep only what it has not handed to the window, and name what the window keeps, one budget for both.

- Moves: as in 1, and Go's kept frames let go of a frame once it is handed to the window.
- What it costs: a play started where the hand rests takes its first frames from Go's kept ones, `playing.go`, and Near and the reading ahead hand over kept ones. Each would decode again what the window holds, and the window would have to send it back. That is a new road from the window to Go for pixels.
- Cost: the most change to the planner and to plays. The memory is a separate question, for later, see What follows.

### 5. What a test has to build

The stand-in windows of the simulations should behave as the app's window does, or they prove nothing about it, which is how the issue went unseen. If the rule of what the window keeps lives in the window, each stand-in copies it, three copies of one rule. If it lives in Go, a stand-in keeps what the schedule names and copies nothing.

- Moves: as in 1. `simWindow` and `pressWindow` follow the set the schedule names, and `pressKept` goes.
- Crosses: what a stand-in needs from the schedule, one call, `Schedule.Keeps`.
- Cost: as 1, and the stand-ins get shorter.

## What converges

Kept, because it came back in most of them:

- **Go owns the set of frames the window keeps.** Simulations 1, 4 and 5. It plans from the set it keeps and needs no word from the window about it.
- **Every answer names the set, with a number**, so answers that cross on the way apply in the order Go made them. In 1, 4 and 5.
- **One limit**, Go's, 192 MB, the window's limit until now. The cap of 64 frames goes: at a small video preview more frames fit, which only helps.
- **The stand-ins follow the same set.** In 1 and 5, and 4 needs it.

Dropped:

- **The window as owner**, simulation 2, which keeps the cause.
- **One store in Go only**, simulation 3, which makes every step of the arrow keys a request.

Kept for later, from one only:

- **Go letting go of what the window holds**, simulation 4. It would save up to 192 MB, and it would make plays and Near decode again. It is a choice of memory against speed for the user.

The cards keep their own store in the window, for as long as their cards are there, as now: the card list decides it, not a limit. The frame of a card clicked stays in it while its clip is chosen, where it moved to the frames sent last before and fell under their limit.

## The decision

Three layers, each using only the ones under it:

1. **The window.** It says where the hand is and which frame is on screen, keeps the frames the newest set names and the cards' frames, and draws what it is sent. It decides nothing about which frames to keep.
2. **The set of frames the window keeps**, `windowFrames` in `engine/windowframes.go`, by frame and size, the one used last first, within 192 MB. Written by the schedule as it hands frames over, as the window says it shows a frame it holds, and as it asks for one it should hold. Read by the planner, `want`, Near and Ahead, and named in every answer, `Schedule.Keeps`.
3. **The planner**, as before, asking the set where it asked `held`.

## What follows

- It buys one rule for the window's frames, which Go plans from as it is, at any size of the video preview. The numbers before and after are in the pull request.
- It costs a list of numbers in the head of every answer, up to the frames that fit in 192 MB.
- Go still keeps its own copy of the frames it read, up to 192 MB more. Letting go of it is simulation 4, for the user to decide.
- It was wrong if a word key or an arrow key finds its frame missing in the window more often than before at the user's size, or if a report shows the window holding frames Go does not name.
