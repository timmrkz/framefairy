// The sequences about the clip list: cards, clips made, removed and put
// back, and the shorts rendered from them. They are cases found by hand,
// kept so they stay fixed. Their steps are said in steps.mjs beside this
// file, and in common/ for the steps of every folder. See ../sequences.mjs.
export default [
  {
    // Putting a clip back takes back its remove and nothing more. Tim
    // played a clip, removed another and put it back, and the one put
    // back was chosen and played from its start. Issue #323.
    name: "a clip put back while another plays leaves the play alone",
    steps: [["remove clip"], ["make here", "i"], ["put back"], ["put back another while playing"]],
  },
  {
    // A clip is always chosen while there is one: removing the chosen clip
    // chooses the next, or the one before it at the end of the list, and
    // putting it back chooses it again. Tim found nothing chosen. Issue
    // #331.
    name: "removing the chosen clip chooses the one beside it, and put back it is chosen again where the playhead was",
    steps: [
      ["remove clip"],
      ["make here", "i"],
      ["put back"],
      ["remove the chosen", "first"],
      ["put back"],
      ["chosen again"],
      // Tim removed the clip he had watched while the video played on
      // past it, to go on watching, and the play jumped to the next
      // clip's start. A play of the clip removed goes on from the next
      // clip, a play of the video where it is. Issue #901.
      ["remove the chosen while playing", "after"],
      ["remove the chosen while playing", "in"],
      ["remove the chosen", "last"],
      // The clip chosen when it was removed is the one exception: putting
      // it back takes the remove back as it was, chosen, and the playhead
      // stays.
      ["put back the chosen"],
    ],
  },
  {
    // Found by Tim on 20 October: the edge of a clip's card in the
    // transcript curved round its corners, where the clip list's is a
    // straight bar the corners cut off. Both are one bar, a pixel wider.
    name: "the edge of a clip's card is the same in the transcript and the clip list",
    steps: [["edges alike"]],
  },
  {
    // Found in the second review of the search on 21 October: two clips
    // over the same words have a card each that begin at the same moment,
    // and Shift and the down arrow stuck on the first, because the step to
    // the second left the playhead where it was. And a card of a clip
    // not chosen, clicked, chooses it and puts the playhead in the middle
    // of the clip timeline at the zoom it had, Tim's report of 14
    // November.
    name: "Shift and the arrows walk past two cards that begin at the same moment, and a card clicked centres the playhead",
    steps: [["walk two at once"], ["card centres", "another clip"]],
  },
  {
    // Found by Tim on 20 October: the clip chosen with the keys had its
    // mark on the range picker and its frame on the clip timeline a step
    // darker than the hand on its card made them, and a clip's card under
    // the hand was a step darker than the chosen one.
    name: "the hand and the keys light a clip the same",
    steps: [["one light", "clips"]],
  },
  {
    // Found by Tim on 20 October: Shift and the arrows brought a clip
    // walked to just into view, so the walk went on at the foot of the
    // list. They turn the page, the way the transcript does as it plays.
    name: "Shift and the arrows turn the page of the clip list",
    steps: [["walk the clip list"]],
  },
  {
    // Issue #383, found by Tim on a video of hours: a clip card clicked
    // moved the crop frame at once and took the captions off the picture,
    // the clip's picture came a few frames later and its captions a few
    // after that. All three change together, in one frame, also when the
    // Go side is slow to give the clip's captions. Two cameras, so the
    // clips have their crops far apart, in HEVC, which the Go side decodes.
    // A clip made by hand stops the transcription the add started, so
    // made before it ends, the clips are made from however much of the
    // video was transcribed by then, which differs from run to run. On a
    // busy runner the clip made at 24 s started at 19.60 s, as the one at
    // 20 s does. Transcribed to its end first, every run makes its clips
    // from the same transcript.
    name: "a clip card clicked changes the picture, the crop frame and the captions in one frame",
    steps: [
      ["add cameras", 120, 60, "hevc"],
      ["wait for", "Search"],
      ["transcribed"],
      ["pick cards", 8],
    ],
  },
  {
    // Issue #383, found by Tim on a video of almost three hours: a clip
    // card clicked for the first time took half a second to put up its
    // clip, the frame decoded from the key frame before it and its
    // captions asked of the Go side after the click.
    name: "a clip card clicked puts up its clip from what was read while the hand rested",
    steps: [
      ["add cameras", 120, 60, "hevc"],
      ["wait for", "Search"],
      ["pick rested cards", 6],
    ],
  },
  {
    // Plan row 2.177. Tim added a video of 15 s with Shortest at 20 s:
    // its search failed, the range picker had no line on it and the
    // clip timeline showed a minute.
    name: "a video shorter than a clip is its own clip, with rulers that fit it",
    steps: [
      // Held, so the rulers are looked at with no clip yet, the
      // way Tim saw them once the search had failed.
      ["speech", "hold"],
      ["add", 15],
      ["wait for", "Search"],
      ["head"],
      ["rulers fit", 15],
      ["speech", "go"],
      ["wait for", "Search"],
      ["cards", 1],
      ["whole clip", 15],
      ["rulers fit", 15],
    ],
  },
  {
    // Tim removed the one clip of a video of 15 s and pressed Search, and
    // every search failed with "there is nothing to make a clip of in
    // this video": the clip removed still counted as the one moment the
    // video has. Search brings it back, and Search with it in the list finds
    // nothing more, fails nothing either, and says so where its clip
    // would have appeared.
    name: "a video shorter than a clip gets its clip again once it was removed",
    steps: [
      // The row that closes by itself has its time run on by hand, so
      // the app's timers are Playwright's from the start, see fakeClock.
      ["fake clock"],
      ["add", 15],
      ["wait for", "Search"],
      ["head"],
      ["wait for", "Search"],
      ["whole clip", 15],
      ["remove clip"],
      ["head"],
      ["wait for", "Search"],
      ["whole clip", 15],
      // The clip made again is the clip that was removed, so the removed
      // one is not offered back, and undoing its removal does not bring
      // it back beside the new one. Both showed the video twice.
      ["no row", "Nothing new found"],
      ["no put back"],
      ["undo refused"],
      ["whole clip", 15],
      ["head"],
      ["wait for", "Search"],
      ["whole clip", 15],
      // Tim saw the row of that search close again with nothing to say.
      // It says so now, as news: it runs down like a removed clip's row
      // and closes.
      ["row closes", ["Nothing new found", 10]],
      // Search again is a new search, and it says so again.
      ["head"],
      ["wait for", "Search"],
      ["row closes", ["Nothing new found", 10]],
    ],
  },
  {
    // Tim removed a clip, worked on in the workspace, and the time to put
    // it back stood still, the fill and all, until his hand passed over
    // the row again. On his Mac a row moved out from under a hand that
    // stood still is never told the hand is off it, and the time waited
    // for that word. Plan row 2.240.
    name: "a row to put back runs down once the hand is elsewhere, though it moved from under a still hand",
    steps: [["trim", "start", 300], ["make while paused", "i"], ["remove two, hand still"]],
  },
  {
    // Tim removed clips with the bin, and once a row's time ran out it
    // closed to a thin strip and then the list jumped up the rest in one
    // frame: the space between the rows stayed until the row was gone.
    // Plan row 2.275.
    name: "a removed row closes with the space after it, in one movement",
    steps: [["trim", "start", 300], ["make while paused", "i"], ["row folds"]],
  },
  {
    // The walk above hung on a busy machine, issue #508: the clip made
    // with I was written, and its job over, before the press had its
    // answer, and the app never chose it. What the press had set aside
    // for the clip was looked at only when a job changed, and none
    // changed after the answer came.
    name: "a clip made with I is chosen when the answer to the press comes after the clip",
    steps: [["trim", "start", 300], ["make with its answer late", "i"], ["made on the clip"], ["made at one zoom"]],
  },
  // Where a short goes, its name, a render again over it and a render
  // cut on whole frames are the engine's rules, tested in Go, see
  // TestTwoEpisodesKeepTheirOwnShorts, TestARenderAgainWritesOverOnlyItsOwnShort
  // and TestARenderCutsOnWholeFrames. The sequences here look at what the
  // app shows of a render.
  {
    // Found while 2.125 was proven: with a folder for shorts named in the
    // settings, which the bridge does, a clip never learnt it was
    // rendered, because only the episode's own out folder was looked in.
    // Render went on saying Render and Show in folder never came. After
    // a restart too, because where the short went is kept on disk.
    // And then it goes online, on the short this render made: its card
    // carried onto a day, taken off that day in the Upload panel beside
    // the short, and uploaded with the title a person typed. Before
    // that its description is dictated into and polished.
    name: "a short rendered into the folder for shorts is known as rendered, and goes online from the video preview",
    steps: [
      ["render"],
      ["rendered"],
      ["by its words"],
      ["restart"],
      ["rendered"],
      ["carry it onto a day"],
      ["say it and polish it"],
      ["upload it now"],
    ],
  },
  {
    // Issue #392: a render the app closed on came back after the restart
    // as a job that said it was cut off, and nothing showed it. The clip
    // looked as if it was never rendered or asked for, there was no
    // Continue, and its record stayed in the work folder.
    name: "a render cut off by the app closing says so at its Render button, and Continue carries it on",
    steps: [["render cut off", "continue"]],
  },
  {
    name: "a render cut off by the app closing can be removed, and is forgotten",
    steps: [["render cut off", "remove"]],
  },
  {
    // Issue #384: Tim rendered a clip, uploaded the short and removed it
    // and its pictures from the folder. The clip lost its green dot and its
    // green mark, as if it had never been rendered.
    name: "a clip stays rendered after its short is removed from its folder",
    steps: [["thumbnail"], ["render"], ["rendered"], ["short removed"], ["restart"], ["rendered, short gone"]],
  },
  {
    // Tim played the episode and pressed I to make a clip of what he was
    // watching, and the clip came up dimmed: no gesture had put the
    // playhead on it, so it counted as on the video. A clip made with I
    // or O is made around the playhead, so the playhead is on it from the
    // frame it is there, on its way and once it is written, and the play
    // goes on as it was.
    // goes on as it was. Paused, the playhead is put on the clip's start
    // while it is on its way, and it was dimmed there too until it was
    // written.
    name: "a clip made with I while the episode plays or is paused is not dimmed",
    steps: [
      ["trim", "start", 300],
      ["make while playing", "i"],
      ["made on the clip"],
      ["made at one zoom"],
      ["trim", "start", 300],
      ["make while paused", "i"],
      ["made on the clip"],
      ["made at one zoom"],
    ],
  },
  {
    // Issue #697: a busy machine wrote the clip made with O before the
    // pick of its card had its answer, and for a frame no card was
    // chosen and the clip timeline was dimmed. The window picks the card
    // no more, the Go side chooses it as it queues the clip, #781, so the
    // order with the pick held is gone, and the answer to the press held
    // is walked above. Issue #1088: its frame was first guessed, then
    // drawn again where the clip was written, and the view fitted twice.
    // Now it is fitted once and the frame slides to where it belongs.
    name: "a clip made with O while the episode plays is not dimmed",
    steps: [
      ["trim", "start", 300],
      ["make while playing", "o"],
      ["made on the clip"],
      ["made at one zoom"],
      ["keys off in the clip"],
    ],
  },
  {
    // Issue #781: while an edit of a clip was written, the window held
    // back every state of the video, and the clip made with O meanwhile
    // had its card from the job list alone. The state with the clip came,
    // the list took the job as done, and the card went while its clip
    // waited in the state held back.
    name: "a clip made with O while a thumbnail is written keeps its card until its clip comes",
    steps: [
      ["trim", "start", 300],
      ["make while an edit is written", "o"],
    ],
  },
];
