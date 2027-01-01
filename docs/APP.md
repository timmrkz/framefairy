# framefairy-app, the desktop app

The app does what the command line does, on screen: it transcribes an
episode, finds the moments worth clipping, lets you check and adjust them on
a timeline and renders them as vertical shorts. It runs the same engine as
`framefairy`, so both give the same results from the same files.

Install the tools and models first, as [INSTALL.md](INSTALL.md) describes.

## Build and start

```
make run
```

That builds everything and starts the app. `make` alone builds it into
`bin/framefairy-app`. [BUILD.md](BUILD.md) covers the details and building
without make.

Building needs Node.js, because make builds the interface before the app.
The result is a plain program for now. The signed macOS app, the Windows installer and live reloading of the
interface come with the packaging work.

## Using it

### The first run

A new copy of the app on a machine with nothing on it needs two models
before it can make anything: a **speech model**, which hears the video, and
a **clip model**, which reads the transcript and picks the moments. Both run
on this machine and neither ships with the app, so both are downloads.
Until both are here the setup is the whole app: no sidebar, no workspace,
nothing to press that would not work.

The setup is one page with a card for each, so both can download at the
same time: nobody waits for the speech model before starting the clip
model. Something a first run may need later is another card. Each card has
the list of its models and, at its head, one mark once one of them is
here. Nothing starts by itself, because a download of gigabytes is
something a person agrees to. Every button that fetches a model says
**Download**.

A model in the cloud is not offered in the setup. It needs a key and costs
money a video, so it is chosen later in the settings by somebody who wants
it. A machine that already finds clips in the cloud, chosen there before,
needs no clip model of its own, and its card says so. A machine that can
hold none of the clip models, one of 8 GB, has no way through without the
cloud, so its clip card, and only its, offers a model in the cloud and the
row its key is saved in, in place of the list. That row is the one in the
settings, `ApiKey.svelte`, so a key is saved, refused and removed the same
way in both. Once the speech model is here and the key is saved, the app
finds clips in the cloud and opens on its first page.

The rows of a list are one line each and read like a table without its
lines: the name, who made it, the memory it needs, its size and the button,
each in a column of its own, so the same fact stands in the same place in
every row. The size is the download before the model is here and the room
it takes once it is. The clip model's card says how much memory this
machine has, and only offers the models it can hold, see engine.Fit. The
memory a model needs wears the colour of a warning when the machine has
little more than that, and says so under the pointer. Every Download is
the same plain button, and none is lit over the others. The model the app
recommends for this machine says so under the pointer. A model that
does not fit would swap, and a model that swaps answers in
minutes rather than seconds. A `.gguf` already in `~/.framefairy/models`
is used as it is, whether the app fetched it or not. The app watches that
folder, and the one over it, so a model deleted in Finder or put there by
hand shows in the setup and the settings at once: the Go side sends what
they show of the models whole, on the `setup` event, see `tellSetup` in
`reconcile.go`, and only when it changed. The app's own download is not
heard while it writes its part file, only as it is renamed into place.
A model copied in by hand is heard as it is written, and so is the
`tokens.txt` of a speech model's folder, and every look at the library,
as the app comes back to the front, looks at the models too.

**A download is work in hand, and it looks it.** The row of the model
on its way wears the beam and the fill for how far it has come across the
whole row, the way a clip card on its way does, and its button reads
**Cancel** while it runs. What has arrived stays, and **Download** carries
on from it. The row keeps its shape: its maker stays, the memory it needs
turns into how much has arrived, *1.8 GB of 5.2 GB*, and its size into
how long is left, each in its own column and lined up the way the rest of
the column is, so a row on its way reads like the rows around it. They are counted in
thousands, the way the size is, so a model said to be 5.2 GB arrives as
5.2 GB of 5.2 GB.

A model is only half of the local way. `llama-server`, from llama.cpp, is
what runs it, and a model without one is fifteen gigabytes that answer
nothing. So the clip model's card says so while it is missing. It is taken
the way ffmpeg is: the one beside the app, checked to be the file the app
was built with, and no other, see **The tools are the app's own** below.

Once both models are here the setup is over and the app opens on its first
page, with no button to press in between. The answer to how clips are found
is saved then, as this machine, and can be changed in the settings.

### Episodes

The sidebar lists your episodes and how far each one is. **Add episode**, at
the bottom of it, opens a file dialog. Which files it takes is said once,
in [Which files are videos](#which-files-are-videos).
Transcription starts right away in the background.

A video dragged from Finder and dropped anywhere on the app is added the
same way, whatever page is open, and opens. While a file is held over
the app, the app wears the frame of what is chosen, with the accent's
wash inside it. A video already in the list opens rather than being added
twice, and a file that is not a video is not added. A toast says so by
its name, "notes.pdf cannot be added because it is not a video", the
way Add says why it could not add a file, see [Toasts](#toasts). Add and
a drop are one path, `takeFiles` in
`drop.go`: the same files are taken, the same reasons given, and the
video just added opens, or a video given again. The reason stays until
it is read or the next files are taken. The window marks the whole page as where a
drop lands, `data-file-drop-target`, once the first-run setup is done,
and not while a box asks first or the app asks about quitting. Plan row
2.192.

A drop is the one way into the library that does not come from a box the
system draws. Wails hands the dropped paths to the page and the page
hands them back, so the paths pass through the page on their way. They
meet the same checks as Add's: a video's extension, a picture the
decoder can read, and no link, see `engine.Episode.Linked`. That was decided
knowingly, since the page is the app's own.

The app opens on the episode that was open when it was left. With no
episode in the library, the page says **Add a video** and has the
**Add** button on it, since there is nothing to pick. Removing the
episode that is open goes to the one opened before it, the way closing a
tab shows the one before, and the page for no episode shows only when
there is none left to show.

The episodes are listed in the order they were added, the newest at the
foot, where one just added is brought into view. Once there are two, the
sort mark at the right of the head of the sidebar, an arrow up beside an
arrow down as Reminders, Notes and Files have it, opens a list of
**Added**, with a clock, and **Name**, with A over Z. A tick marks the one
that is on. The sidebar stays open while
that list is, and after it closes until the pointer moves away. Escape
closes one thing at a time: the list, then the sidebar hovering opened. By name, Folge 2 comes before Folge 10. The choice is kept by
the app, like whether the sidebar stays open. A library from before this
kept no order, so its episodes stay in the order they were in, sorted by
where they are on disk, and the ones added from now on go at the foot.

Three dots show at the end of a row while the pointer is on it, and open
what can be done with that video, the way Finder offers it on a
right-click: its **label**, a row about its words, **Show in folder** and
**Remove**, which asks first. The dots lie in a row, the way the Mac draws More, not one over the
other as Android does. They are the sort mark's size, lit the same way and
in its column, so the marks of the sidebar stand one under the other. A
row is lit while the pointer is anywhere on it, its dots included, and the
dots take the pointer over the row's whole height, so a pointer going down
the column of dots goes from one to the next and nothing goes dark on the
way. The user saw the row go dark each time the pointer reached its dots. The
menu hangs under the row and is exactly as wide as it, so it reaches no
further over the workspace than the sidebar does, and the sidebar stays
open while it is. Its icons stand in the sidebar's column of icons and its
words where the sidebar's words start. Its rows are as tall as the rows of
videos above it and run from edge to edge, the way a list's do in
`Pick.svelte`.

The row about the words says the one thing that can be done with them
now, asked for by the user. Two rows of which one never works were
two things to read for one. Each is an action, which closes the menu the
way a menu item does on the Mac. How far the work has come is not the
menu's to show, the user's call:

- **Transcribe video** while the transcript has not reached the video's
  end and nothing transcribes it, whether it was stopped by hand, by the
  app closing or by failing. It transcribes the video to its end with no
  search after, a job of its own, `engine.JobTranscribe`, see [JOBS.md](JOBS.md),
  and carries on from what was heard. Why it failed is said in a toast as
  it fails.
- **Stop transcribing** while it runs. What was transcribed stays, and
  the menu says Transcribe video again from the frame it is clicked. It
  stays stopped until Transcribe video is clicked.

A video added is transcribed to its end by itself, the same job, the
user's workflow: add, let it transcribe, place the window, search. It and
the work on the video's clips go one at a time, the user's report of 26
October, 12.27. A search or a clip made by hand of the video goes first
and stops its transcription, the way Stop transcribing does. The search
transcribes what its window lacks, so a window transcribed already is
searched at once, and once the search or the clip has ended, done,
stopped or failed, the transcription starts again by itself and
transcribes the rest of the video. In two searches of 20 minutes,
transcribing took about 17 s of 41 s. A transcription that failed, or
that was stopped with Stop transcribing, is not started again by
itself. Nor after a search that failed as it transcribed, which would
fail again. Relaunch on the Updates page does not wait for it, since it
can take an hour: what it transcribed stays, and it carries on once the
app opens again. The stop shows on the press, in the
menu, the video's dot and the range picker, though the transcription
ends only once the speech model has heard the piece it is in: the menu
said Stop transcribing for three and a half seconds after Search, the user's
report of 26 October, 14.22. While they run, Transcribe video
cannot be clicked, and its title says to transcribe once the search is
done. The menu once offered Continue transcribing, Transcribe the rest
and Stop transcribing the rest, for a transcription that waited behind a
search and carried on after it, and nobody could read them. A search of
another video takes the speech model for a while, see below, and the
transcription carries on after it by itself.

- **Export transcript** once the transcript reaches the end. It hangs its
  formats on the right of the menu, the way Export To does in Pages, and
  a format opens the system's save box on "<video> transcript" with the
  format's ending. **Text** is the words in paragraphs, each opening with
  the time it starts at, to read or paste into show notes. **Subtitles**
  is an srt file, at most two lines of 42 characters and 7 seconds each,
  which YouTube, Apple Podcasts and every video editor take. WebVTT is
  left out because everything that takes it takes srt too. Every word
  reads the way it was corrected in the caption box of a clip that is not
  removed, `engine.CorrectedTranscript`, and where two clips correct the
  same word differently, the clip in the plan changed last wins. A word
  removed from a clip's captions is still said, so it stays. The file
  always gets the format's ending, whatever name is typed, so the save
  box can never replace the video or any other kind of file. A name typed
  without it is given the ending, and a file already there under that
  name was never asked about, so it is left alone and a toast says to
  pick another name. A file the box asked to replace is replaced whole,
  written beside it and moved in place, and a link is replaced and not
  what it leads to. It is the one file the app writes outside the
  library, where the person says in the system's own box.

While it runs, the range picker frames the part it works on the way it
frames the window of a search that hears, the same line, breath and
motes, over that part's dots, which still say what is not transcribed
yet, the user's pick. Its left edge follows the work as it hears.
Whenever it waits its turn, behind a search
of another video that finds with the local model, a clip made by hand of
another video or a model being installed, its frame stays, in less of the colour and with no motes,
still breathing, so it reads as on hold and not as gone, the user's reports of
23 and 24 October. It goes on hold the moment that search takes the
hearing, so its dots stand still from Search on, and what the speech
model was still hearing then is let go, so nothing is kept that was not
shown and the edge does not jump when it carries on. A search with a model in the cloud holds
nothing up, so the frame stays as it is. Stop transcribing stops everything on the
range picker in the frame it is clicked: the dots stay where they are,
because what the speech model was still hearing is let go, and the frame
stands still and fades out.
The window stays marked on the range picker while the whole video is
transcribed, so it can be placed for the next search, which goes first.
The dots follow the work again once other work hears, or once the video
is transcribed to its end. A stop on its last piece keeps the dots on
that piece, like a stop anywhere else: the piece was once written down
as heard without its words, and never heard again, the user's report of 11
November. The video's
dot in the sidebar pulses the way it does for all work, from the frame
Transcribe video is clicked until the frame Stop transcribing is.
Nothing else says how far it has come, the user's calls: a number in
the menu, and then one in the video's row, were more to read for what
the range picker already shows. The library is read again each
time the work goes on to another part of the video, after a search or a
clip made by hand took the hearing for a while, so what it says was heard
never goes back.

A label is a few words and a colour beside the video's name, in its row
and in the title bar. It is how videos with the same file name are told
apart, a folder of episodes that are each `youtube.mp4` above all. The
video keeps its name and is never touched: the label is kept in its work
folder, `label.json`, see `engine.Label`. The colours are the accent
colours of the settings, the same row of round colours with the colour
well at its end, `Swatches.svelte`.

The menu shows the label as it is, its words chosen so typing replaces
them. A video with no label has an empty field with no colour chosen, and
the name of its folder in grey in the field, which Tab takes, the way Tab
takes a suggestion in a field on the Mac. The moment the field has words,
by Tab or by typing, a colour is chosen, one no other video wears yet, and
the pill shows in the row. A colour clicked in an empty field takes the
folder's name with it. An empty field is no label, so the field, the
colours and the row never disagree, and a menu opened for Show in folder
leaves the video as it was. A round before opened the menu on the
folder's name and a colour, which the user read as a label the video did not
have.

Everything saves at once: a colour when it is clicked, the words with
Return, when the field is left or when the menu closes. Return closes the
menu after a colour is clicked too, and the menu wears no focus ring of
its own. The pill follows
the words while they are typed, and Escape puts back what was there. Escape
in the colour well puts back the colour from before it opened, and on a
video with no label that is no colour and no words, so a shade looked at
there leaves no label behind. The cross at the end of the field shows
while it has words and removes the label, and so does Return on a field
with no words. A label keeps at most 40 characters on one line, an emoji
counted as one. A video at the root of a drive, with no folder to name,
has its file's name as the hint.

A save the Go side refuses, a full disk or a work folder that cannot be
written, says so in a toast, and the row and the title bar go back to the
label the video still has. The pill shows only what is kept or still on
its way.

The sidebar is a narrow rail until the pointer reaches the left edge, and it
opens over the workspace while it is there. The button at the top keeps it
open, with one click, whether hovering opened it or it was a rail.
Clicking it while the sidebar is kept closes it at once, even with the
pointer still on it. Hovering opens it again once the pointer has left and
come back. The button says which it will do, in its title and its icon:
a panel with the arrow out to keep it, the arrow in to close it, the way
Notion's sidebar does, since a sidebar hovering opened looks the same as
one kept open. It closes when the app's window loses the focus, as it does
to the report window Bugs opens, since a Mac tells the window nothing
of the pointer going then, and the next move of the pointer says where
it is. Only the keyboard going into it opens it, not the focus coming
back to the button last clicked. Hovering opens it only on a real move
of the pointer onto it, and only while the app is in front, taking in no
move made while another app is: macOS hands
the app moves that move nothing, while Mission Control shows it above
all, and a sidebar that answered them opened and closed over and over
under a still pointer. The log says every time it opens or closes and
what did it. Closed, it leaves room for the settings column of the workspace,
which is exactly what it covers when it opens. Open, it casts a shadow on
the workspace to its right and none on the title bar above it. **Add episode**,
**Settings** and **Updates** sit at the bottom of it and stay reachable as
marks on the rail. Updates says which build is running, and a still dot on
its mark says a newer one is ready. Its page has the build and its commit,
the channel it follows, where things stand, and Check or Relaunch. On a Mac
that can build the app, an icon joined to that button,
`Split.svelte`, turns over whether a newer build is downloaded or built
here. The two halves are one button, so the beam of the work runs round
both and the fill crosses both. See
[UPDATES.md](UPDATES.md). Every mark is in the same place on the rail as it is in the open
sidebar, to the pixel, so opening the sidebar never moves the mark out from
under the pointer that came for it. There is no page of jobs: work in
hand is the lamp of the episode it is for and shows where it was started,
and a page that listed it all again said everything twice. It was
removed, see below under **Work in the background**.

The episodes stay on the rail too, as their lamps. **An episode's row is
one line and the rail's own 36 pixel box**, so shut it is a square around
its lamp, exactly like every other mark on the rail, and open it is the
same square with the name beside it. It keeps that height and its lamp
keeps its column whether the sidebar is shut or open, so the rail is one
column of marks from the top to the bottom and nothing in it moves as the
sidebar goes over. The name is what waits for the room, along with the two
marks on the row, which need a pointer on the row anyway. What the episode
has, its transcript and its clip sets, is in the row's own title: it is
one line about state on a rail of lamps, and it made the row two lines
tall, which left the lamp adrift in a box half again its size.

The marks on an episode's row, on the right of it, show it in the file
manager and remove it. **Remove** asks in a box over the workspace whether to
keep the episode's files or delete them. While it asks, it has the
keyboard: the space bar presses the button that has it, and Undo, the
arrows and I and O leave the episode behind it alone. The box names the folder they are
in, `<episode>.framefairy` beside the video. Keeping it means adding the episode
again picks up the transcript, the clip sets and the rendered clips where
this left off, which is why it is the highlighted answer. Deleting it takes
the whole folder, rendered clips and all. Only the transcript and the clip
sets live on, because a copy of them is kept outside the folder, see
**What comes back** below. Whatever is
running on that episode is stopped either way, so a removed episode never
goes on transcribing and holding up the episodes added after it. From the
moment removing begins, nothing new starts on it until it is added again,
not even the transcription a stopped search would otherwise carry on.
Once it is out of the list, nothing about how its work ended is said any
more. Added again, a video says only what its folder still holds: kept,
a search or a transcription that stopped says so again with Continue, the
way it does after a restart, and deleted, it has its transcript and clips
back and nothing else. The user
removed a video, added the same file again, and its menu offered Continue
transcribing for work the new video never had.
Deleting also waits for the work to stop, and if something will not stop,
nothing is deleted and the episode stays where it is with a line saying
so. The answer clicked says Removing at once and the box takes no second
click while the work stops, which is a moment when a search runs. The
workspace of the episode closes before the list is read again, so it asks
nothing more of an episode that is gone. A folder deleted under a running transcription comes back,
half written, for an episode that is no longer in the library. The video file
itself always stays, and so do the training records, which live in one
folder of their own and are thrown away in the settings and nowhere else.

The list of episodes is the app's own, `library.json` in its config folder,
because a video can be anywhere on disk. A list the app cannot read, written
by a build that keeps it in another shape after a switch on the Updates page,
is set aside whole as `library.unreadable.json`, never saved over, and a toast
says so the first time the window reads the library. The app opens with no
videos, and a build that can read the list set aside puts its videos back as
it opens, see `openLibrary` in `settings.go`. Settings it cannot read in full
are kept the same way, as `settings.unreadable.json`, before the next change
saves over them. Everything else about a video is in
its work folder, so deleting that folder by hand, in Finder, is the same as
**Remove** with the folder deleted: the video leaves the list, its work
stops, and adding it again brings back only its transcript and clips. The app watches the
folders of every video in the list, so it hears of such a change at once,
whoever made it. It looks at every video once as it starts, before the
window can ask about any, and again whenever it comes back to the front,
for whatever the watch could not hear. Either way the change lands in `reconcile`, in `reconcile.go`, which
reads the disk and lets go of every video whose folder is gone, closing its
workspace if it was open. A video whose file went or came back says so in
the sidebar at once. A video's shorts are watched too, each file and not
its folder, which can be any folder with any number of files in it, so a
short deleted or moved in Finder is gone from its clip at once, and **Show
in folder** with it, while the clip still says it was rendered. It tells a deleted folder by a mark the
folder carries from the moment the video is added, `added.json`, and not by
the folder alone. The app never makes a folder again that is gone, whatever
still runs for the video, see `engine.MakeDir`. But everything in a folder
can be deleted and the folder itself left, and what the app writes next is
then all it holds, plan row 2.247. A folder like that is deleted once the
video is let go. A video deleted
together with its folder leaves the list the same way, plan row 2.250. Only
a video whose own folder is gone too, on a drive taken out or in a folder
moved away, keeps its place and says File not found until it is back, see
`deletedOutside` in `settings.go`. Only a mark that is not there means a
deleted folder. A mark the disk cannot show for a moment, a network share
or a drive waking from sleep, leaves the video and its folder as they are,
and the next look decides. With no folder beside it there is nothing to
keep or to throw away, so the box says so and offers one **Remove**.

**What comes back.** The user removes videos while testing, or for any
other reason, and wants a video added again to come back with the
progress made on it. So a copy of what a person made of a video, its
transcript with how far transcription got and its clip sets, with the
words fixed in their captions and which clips were rendered, is kept
outside its folder, in `~/.framefairy/kept/`, by a fingerprint of the
video's content, `engine.EpisodeKey`. The copy is kept up to date as the
files are written, by the watch on the disk, before Remove deletes a
folder, as the app starts, and after a run of the command line, so it
does not matter how the folder goes. Adding the same file again, under
any name and in any folder, puts the copy back into a folder with no
transcript and no clips of its own, as part of the add, before its
transcription is asked for. The transcript is fitted to the file it
comes back to, so a video transcribed to its end is not transcribed
again, and one cut off carries on from where it got. The rendered clips themselves are not kept: a short
deleted with the folder leaves its clip green and without **Show in
folder**. See `engine/kept.go` and
[the decision record](decisions/2026-11-25-a-removed-videos-work-comes-back.md).

Anything that cannot be taken back asks in that same box, and nothing else
does. Its buttons read left to right from the safest answer to the one that
cannot be taken back: **Cancel**, then what is recommended, then what is
destructive. The box opens on **Cancel**, the arrow keys and Tab move
between its buttons, Enter takes the one that is highlighted, and Escape
leaves everything as it was.

What is destructive is never the highlighted answer and never the one the
keyboard starts on. It is marked as what it does instead, in the colour of
a warning, so it is read before it is clicked rather than after. Making it
the default would mean that Enter, or a second Return still held down from
somewhere else, throws work away, and the whole reason this box exists is
that a click which throws work away has to be a click you meant.

### Which files are videos

This is the one place in the docs that says which files the app takes as
videos, and `VideoExtensions` in `engine/episode.go` is the one place in
the code. Add's box, a drop on the app, `ScanFolder` and the words the
app shows on the Add button and the page for no video all read that list.
`TestVideosAreNamedOnce` in `engine/videos_test.go` fails when this
section and the list disagree, or when any other doc, code or interface
text names the endings itself.

A file is added as a video when all of this holds:

| Check | Where |
| --- | --- |
| Its name ends in `.mp4`, `.mov`, `.m4v` or `.mkv`, in capitals or not | `IsVideo` in `engine/episode.go` |
| The decoder reads a first frame from it, or says nothing for 30 s, asked once it is in the list | `checkAdded` and `undecodable` in `cmd/framefairy-app/library.go` |
| Neither it nor the work folder beside it is a link | `Episode.Linked` in `engine/owns.go` |
| No video in the list would share its work folder, as `ep.mp4` and `ep.mov` would | `AddEpisodes` in `cmd/framefairy-app/settings.go` |

The ending decides first. A file with another ending is left out by its
name, whatever it holds, and a file with one of these endings that holds
no picture the decoder can read is left out with the decoder's reason.
A decoder that gives no frame and no reason within 30 s says nothing
about the file, only about a busy or hung machine, so the video is
taken and the log keeps a warning.

### The bar

A bar runs across the top of the app. It holds the close, minimise and zoom
buttons on macOS, it is what the app is dragged by, and it says what is on
screen: the name of the episode, or **Settings**, **Updates** or **Acknowledgements**, and in the report window **Report a Problem**. No screen
writes its own name below it, and the sidebar opens under it, so the name is
always there to read.

On macOS the bar **is** the title bar. macOS lays that out and centres its
three buttons in it, and nothing an app can set moves them by a pixel.
So the app takes the height it was given rather than
asking for one, and then the buttons are on the bar's middle because the
bar is what they were centred in. Everywhere else the system draws its own
title bar above the app and this one is an ordinary header.

The bar drags the app because the page marks it so, `--wails-draggable`
in `Bar.svelte`, and Wails starts the drag from a press the page got. The
app asks Wails for no drag strip of its own: Wails starts such a drag on
every press near the top, the one macOS takes to resize the app by its
top edge too, and the app then jumped back and forth between the drag
and the resize. A press on the bar of a window that is not in front
brings it forward first, see `macWindow` in `main.go`.

The Go side measures and the stylesheet lays out. `FrameFairy.Chrome` answers
three numbers in whole pixels, the title bar's height and the left and
right edge of those buttons, and the interface is told again
on its window's event whenever the answer changes, `chrome` for the app's
window and `chrome-report` for the report window, each measured on its own: a resize, either way
through fullscreen, another display, another scale, light or dark, back
from the Dock. Nothing is ever moved, so there is nothing that can snap
back, and nothing is measured on the page. The three numbers land on the
shell as `--bar-h`, `--lights-l` and `--lights-r`, and the bar lays itself
out from them. `--bar-h` is in `app.css` as well, which is
what the first frame uses and what every other system keeps. In native
fullscreen there is no title bar and no buttons, so the height stays as it
was and the name moves to the left edge rather than the bar collapsing.

The name of what is on screen, and its label beside it, are centred in
the bar a person sees. That is not the bar's middle: macOS draws the edge
of the window over the top 2 points of the page, and the line at the foot
takes the last point, so the name's box runs from under the edge to the
line. macOS centres its buttons under the edge alone, half a point lower,
and AppKit's frame for the close button says the middle of the whole bar,
so neither is a measure for the name. Away from the buttons, on other systems and in fullscreen, the
name is centred in the whole bar. The name's box is
trimmed to the capitals and the baseline, so it is the letters that are
centred and not the space a line of text reserves around them, and then it
is padded back out so a name with a tail below the baseline, `YouTube.mp4`,
keeps it. A name too long for the bar ends in an ellipsis.

The colour of the app's window itself is the page's own background,
`--ink-0`, see `behindThePage` in `cmd/framefairy-app/main.go`. It is
only ever seen where the page does not paint: along the side of a window
that grows, until WebKit draws the page at its new size, and on macOS 26
in the sliver between the window's rounded corner and the webview's. The
side that grows is a band as wide as the hand moved, so it is the colour
of the workspace around it. The sliver at the top corners lies in the
bar, which is `--ink-1`.

### The workspace

Selecting an episode opens its workspace. It is three columns, the settings
on the left, the video preview in the middle and the clips on the right, with
the clip up close under all three. It fits the app without scrolling.

The video preview leaves a faint reflection at the foot of the workspace,
as if the video shone towards the person in front of it: the frame on
screen, upside down, stretched along the bottom edge of the app under
the middle of it, blurred and faded out upwards. It lies behind
everything in the workspace, so it only shows in the room between the
controls, and nothing that is read or worked with changes. A new frame
is settled on over a quarter of a second, so a cut fades over rather
than flashing, and while the video preview shows black it fades out
rather than darkening the foot of the app. It reads the frame the video
preview already has, 9216 of its pixels, and nothing else, and blurs and
fades those 64 by 36 cells itself, so playback does no work for it but
that, see `frontend/src/lib/frames/reflection.ts` and
`frontend/src/components/Reflection.svelte`. The cells are drawn on
every pixel of the screen under the band, laid over the colour of the
app and mixed with a noise of less than one of the 256 steps a screen
has, so the faint shade never falls into bands. The graphics chip draws
them where the app has WebGPU, see `frontend/src/lib/frames/reflected.ts`,
so the processor's work stays the blur on the cells, and the processor
draws them where it has none. Stretched as a canvas of 64 by 36, its
few steps fell into flat blocks that stepped from cell to cell, and the user
saw them as pixels. No filter and no mask in the stylesheet either: a
blur there is worked out anew over the whole band every time the
reflection changes, which without a graphics chip took more of the
processor than the video. How tall and wide it is are the `--reflection-` tokens in
`app.css`, how blurred and how strong are `BLUR` and `STRENGTH` in
`reflection.ts`. A button in
the row under the clip timeline that cannot be pressed is dimmed by its
colours there rather than by opacity, so the reflection does not show
through it.

The video preview plays the episode from its own queue of frames, see
`frontend/src/lib/frames/`. The app reads the samples of the picture and
the sound straight from the episode file, a range at a time, decodes them
with the system's decoders a few frames ahead of the playhead, draws each
frame onto one canvas and hands the sound to the sound card, which keeps
the time. Each frame is drawn when the sound heard reaches where that
frame begins, through the clip's pieces, whatever moment the play began
at. A cut is frames never queued: the last frame before a cut is followed
straight by the first frame after it, both always drawn, and the sound
meets at the sample, faded over 15 ms either side the way the render
fades it. So a clip plays in the video preview the way it plays in the
short.

Between cuts the sound is one stream, as the decoder puts it out, and its
samples are counted the way any player counts them: the stamps in the
file only say where the stream starts. They need not say more to the
sample. Every AAC packet decodes to 1024 samples, but the user's `start.mp4`
says its packets last 1008, 1056 and 1008 in turn, and a clock of 600
ticks a second, QuickTime's, says where a packet starts only to the
nearest 80 samples at 48 kHz. Placed by its stamp, a packet missed the
one before by 16 to 40 samples at most packets, and every miss was a
click, about 30 a second, heard as a crackle over the whole play. So
only the first packet out of a run goes where its stamp says, and one
after a packet that came out as nothing, where the stream itself has a
gap.

Paused, the picture is the frame that holds the playhead, exactly, wherever
the playhead was put: a click, a drag, a step of an arrow key or a word.
A moment a millisecond or less before a frame's start is in that frame,
because every moment the app keeps is kept to the millisecond. Every edge
of a clip is on the start of a frame: the engine puts it there as the
clip enters the plan, from a search, by hand or from a gesture,
`PieceOnFrames` in `engine/render.go`, and the render cuts on that frame.
So on a clip edge the frame that holds the playhead is the frame the
short has there. The window counts no frame of its own: it looks a moment
up where the engine says each frame of the video holds from and begins,
`/frames/table` and `lib/frames/table.ts`. A
piece plays and ends with the frame that holds the moment a frame before
its end, the short's last. A clip picked shows the short's first frame,
and the playhead on the clip's end shows its last.
The play from there is already prepared, its first frames and its first
sound decoded, so the space bar starts it at once rather than decoding the
same frames again. The picture moves about 80 ms after the space bar in
the harness, most of it the sound card's own latency and the first
frame's own time on screen, since the picture waits for the sound to be
heard. While it plays, the playhead is the sound being heard, so it
jumps a cut with the sound and stands in the frame on screen. It moves
once a frame of the video, not on every refresh of the screen, because
everything that follows it is drawn by its frame: the mark on the clip
timeline, the time field and the captions. Moved on every refresh, the
whole workspace worked itself out again 120 times a second on a screen
of 120 Hz for a video of 25 frames a second. The playhead's line is the
one thing that moves on every refresh, on the range picker and on the
clip timeline alike, because both are one component, `Playhead.svelte`.
The video preview writes where the sound is, `--sound` in seconds, on
every playhead of its workspace, see `lib/sounding.ts`, and each line
stands there in its own view, on a pixel of the screen. So it no longer
steps a pixel or two a frame of the video, nothing else is worked out
again, and a third view that shows the playhead glides by using the
component. It never goes back while playing. A press while it plays, on the clip timeline or the range picker, holds the
play under the hand, like a nail, for as long as the button is down: the
playhead goes to the press and stays there, follows the hand once it
moves, and the play goes on from where the hand lets go, the clip's or
the episode's by where that is, across the clip's edge as well. The
button says Pause the whole time, and only the sound is held, the way a
pause holds it. Before, the play went on from the press at once and ran
away from the hand before a drag could start. Only the space bar and a click on the
clip timeline change a play. A clip's pieces changing while it plays, a
cut made, moved or put back, an edge trimmed or a step undone or redone,
moves no playhead and never stops the play: a play of the clip as it is
now takes over a moment ahead of the sound heard, and goes on from the
playhead with no stop. An end pulled in and put
back with Cmd+Z plays on to the end put back. The user's rule: an edit
while it plays never disturbs the play, and an edge of the clip dragged
past the playhead leaves the playhead outside the clip, on the video. The play then goes on as a play of the
video, past where the clip ended and on to the episode's end, the clip
dimmed as on the video, without a stop or a jump.
A drag on a cut's edge used to start the play again on every step,
which stuttered. Loop switched on or off changes only where the play
ends, never what plays: the picture stops at that end and the sound
stops there too, in the silence the clip fades out to, however often L
is pressed on the way. The end is that of the time through the sound
is in, not the playhead: the playhead moves on with the page's frames,
so on a busy machine L can come after the sound has crossed the clip's
end and before the playhead has, and the play then ends after one more
time through rather than a moment into the clip's start.

The sound goes on while the app is behind another window. macOS stops the
page's animation frames there, and the frames are what fed the sound, a
second ahead, so it ran out a second after the app was covered and came
back with the first frame the app got. Now the sound is fed 3 s ahead the
moment the page says it is hidden, and while no frame comes a timer goes on
feeding it, since a timer behind another window may run only once a second.
The picture catches up with the first frame.

WebKit counts a window that other windows cover as a hidden page and
stops drawing it. The user saw part of the app flicker when Mission Control
showed it after a while behind other apps, and a page WebKit had to
draw again as it was shown is the likeliest cause, not proven yet. The
app's web view is told to keep its page drawn while it is covered,
`keepDrawing` in `cmd/framefairy-app/sight.go`. WebKit then asks only
whether the app is on screen at all, so a minimised or hidden app is
still a hidden page, and an app on another Space keeps drawing. The log
says each time the app goes out of sight and comes back, with how long it
was away, see [LOGGING.md](LOGGING.md).

While a window is resized, WebKit draws the page a frame or more after
the window has its new size, pinned to the top, so for a moment the
bottom of the window holds nothing the page drew. The web view would
paint that white, its own background, which the user saw flash under the
workspace as the window grew. Both windows tell their web view to paint
no background, `darkBehind` in `cmd/framefairy-app/refresh.go`, so what
shows there is the window's own colour, `--ink-0`, the page's own
background. The log says when a WebKit no longer takes the setting.

A clip played from a playhead that stands in one of its cuts plays from
where that cut ends, see `playFrom` in `lib/playhead.ts`: the queue is
given the clip's pieces and a seek to the end of the cut before it plays,
so not one frame or sample of the cut is queued. A double-click that cuts
a part out leaves the playhead in it, and the space bar then played the
part just cut, which the render does not have. The playback walk found it
while 2.121 fixed it, and holds it fixed: it records every frame the queue
draws while a clip plays and fails on one from inside a cut.

The canvas is as many device pixels as the stylesheet makes it, and the
frame is drawn into it in its own shape, so a 4K episode is never kept at
its full size. Opening another episode closes the queue of the one before,
its decoders and its sound card with it.

The queue reads the index of MP4 and MOV, and the episode's decoder
decodes whatever picture and sound ffmpeg does.

The sound is decoded on the Go side, by ffmpeg, plan row 2.153: the same
sound the render and the transcript are made of, whatever decoder the
webview has. The user heard picture and sound out of step in a file from
DaVinci Resolve, which keeps the encoder's 44 ms of silence at the front
of its sound and holds the picture back by an empty edit of the same 44
ms. ffmpeg and the queue's own reading of the file agreed on all of it, so
what was left was the Mac's own AAC decoder in the webview, and rather than
measure what it does with those 44 ms, the queue no longer uses it.
A play's sound comes with the play, a stream of its own beside its
frames, see `/frames/play` below. The page does not read the sound in the
file at all, plain sound in a MOV included, which the page once turned
into samples itself. The Go side reads it from the episode's decoder,
`EpisodeFrames.Sound`, cursors of sound beside the cursors of picture,
two kept and one opened as the decoder starts, so a play or a jump starts
no ffmpeg for its sound either, and cuts each piece at the sample and
fades it in and out at its edges the way the render does,
`engine.Stretch`. A cursor reads the sound by the rule the ffmpeg program
reads it by for the render and the transcript, `soundSeek` in
`engine/levels.go`: seeked a fifth of a second early and cut at the
moment by the samples' own timestamps, or read from the file's start
where that would be before the picture starts.
`TestTheEpisodesDecoderHearsWhatFFmpegDoes` holds the two to the sample.
Read from the start, it does not seek, the way the ffmpeg program does
not: a seek there lost what the file says to skip of its first packet,
and the sound came 1024 samples late. The page hands each stretch to the
sound card as it comes, at the place on the play's clock it is stamped
with, so the stretches meet with no gap. The Go side closes a stream nobody
has read from for 20 seconds, and a play paused or cued and left
standing is one: the space bar then starts a play of its own, and a
play that was playing starts again from the playhead, `lost` in
`lib/frames/queue.ts`. Taken for the play's end, the space bar after a
long pause would have ended the play at once.

A frame the page makes from what the Go side decoded is in full range,
and says so, with the picture's light as the Go side reads it from the
file's transfer tag, see `framewire.Picture`.
WebKit draws a frame made from a buffer as full range whatever the frame
says: the user's `start.mp4`, HEVC with 10-bit colour in video range, which
the Go side decodes for WebKit, came out pale, its black a grey of 17
where QuickTime shows 1. Labelled video range it stayed so. Now
VideoToolbox is asked for full range, and ffmpeg too, `out_range=pc`, so
what WebKit assumes is what the frame holds. Every file ffmpeg reads
plays, whatever its container, Matroska and MPEG-TS among them, because
the page reads nothing of the file, see step 5 of
[VIDEO-PREVIEW.md](VIDEO-PREVIEW.md). A file the episode's decoder cannot
read, a codec it has no decoder for, says so in one sentence where the
picture would be, with the reason, and nothing else in the workspace
changes. A sound it cannot decode plays the picture without it and says
so at the foot of the picture.

Every file's picture is decoded by ffmpeg on the Go side, the first step
of [VIDEO-PREVIEW.md](VIDEO-PREVIEW.md), plan row 2.156, by the episode's
decoder, `framefairy-frames`, which make puts beside the app and the app
always ships: one program per episode on ffmpeg's libraries, which keeps
the file open and its decoders ready, so a jump moves a cursor that is
open instead of starting ffmpeg. An app without it says so the way it
says a missing ffmpeg, and there is no second way to the frames. The frame
queue holds the decoder of its episode from the moment the episode opens
in the video preview, `/frames/hold`, until it closes, `/frames/release`:
the decoder starts at once and opens its cursors on the file before any
frame is asked for, and a held decoder is never closed for standing
unused, so a click after an hour paused is as quick as the first. One
nobody holds is closed after a minute unused, and at once when more than
two stand unheld, the one used longest ago first, `decodersSpare` in
`frames.go`: every workspace kept holds its decoder while it is awake, and
the ten built as the app starts left ten programs running for a minute.
The webview's
decoders and the Mac's own below are still in the code, unused, until the
step that removes them. A paused frame is a look at the Go side, which
decides how its decoder gets there, see
[VIDEO-PREVIEW.md](VIDEO-PREVIEW.md), so a drag over the clip timeline
shows frames as fast as they can be made and starts no ffmpeg for every
place it passes. Every move of the hand is a seek, which
withdraws the frame the seek before asked for, and a frame takes longer to
come than the hand takes to move. A frame that comes for an ask withdrawn
on the way is put up while the frame for where the hand is now is still
coming, unless a frame asked for later is on screen already, `passing` in
`lib/frames/queue.ts`. Thrown away, as it was, the picture stood still
for a whole drag on a busy machine, found by the user on an HEVC episode at
1080p. The decoder drops the frames before the moment asked for as they
come out of decoding, before they are scaled. A stream the Go side stops, to make
room or after standing unused, says `X-Frames-Closed`, and the play it
was starts again or is dropped, see above. Before, a system could say it decodes a file and then fail on
it: WebKit says yes to HEVC with 10-bit colour and its decoder then fails
on the first frame, "Decoder failure". For such a file, and for one the
system said no to, the Go side decoded the picture, plan row 2.141.

There is one way to the frames, step 3 of
[VIDEO-PREVIEW.md](VIDEO-PREVIEW.md). Until then the webview's own
decoders, the Mac's VideoToolbox through cgo, `NativePictures` and
`engine.Pictures` with `/frames/native` and `/frames/decode`, plain sound
read and turned into samples by the page, and the choice between them
were in the code as well, each with its own way of failing. They are
removed, and the page reads nothing of the file at all, see step 5 of
[VIDEO-PREVIEW.md](VIDEO-PREVIEW.md). The frames come from the episode's
decoder on the grid of frames the engine named, which the page hands
back with every ask. A paused frame is a look, and a play is two streams
the page opens and pulls from, one of frames and one of sound:

    /frames/look?path=&frame=&w=&h=&grid=&shown=   one frame
    /frames/play?path=&w=&h=&grid=&rate=&ch=&pieces=&at=   {"pictures": ..., "sound": ...}
    /frames/play/go?id=              a cued or paused play takes the decoder
    /frames/play/hold?id=            a paused play gives it back
    /frames/read?id=&n=              up to n frames, or n chunks of sound
    /frames/close?id=

A play's frames are scaled to `w` by `h` in RGBA, 8 bits each, each after where
on the play's clock it is drawn, the moment it stands for, where its
frame begins and whether it is the first or last of its piece, each a
float64 in 8 bytes. ffmpeg decodes a frame ahead of what was pulled and
waits: WebKit takes whatever a response writes without pushing back, so
one long response would have let it decode the whole episode into memory
while the page stood paused. A stream nobody pulls from for 20 seconds is
closed, and at most six of a kind are open. It only reads a file of an
episode in the library.

What makes it quick, since a new place costs moving a cursor of the
episode's decoder and decoding from the key frame before:

- The frames shown last are kept, 40 of them and never more than 192 MB,
  so stepping back or a still close by costs nothing.
- A frame is decoded at the size of the canvas and no larger than the
  file's own.
- A play reads the piece after a cut while the one before plays, so the
  frame after the cut is waiting when it is due.
- On the Mac the graphics chip decodes, and the frame is made smaller
  and turned into 10-bit colours on the processor by the one chain every
  system uses, see
  [VIDEO-PREVIEW.md](VIDEO-PREVIEW.md).
- A pull is read in a Worker, `lib/frames/pull.worker.ts`, each frame
  straight into a buffer of its own as it arrives and kept as it is, the
  app's own frame, `lib/frames/picture.ts`, so nothing on the page waits
  for it. Where a Worker cannot reach the Go side, the same code runs on
  the page.
- The canvas is a WebGPU canvas in the extended mode wherever the webview
  has WebGPU, so the video preview can show HDR, and a 2D canvas where it
  has none, `lib/frames/screen.ts`. A frame's bytes are written to the
  GPU as they are, and the look of standard video, or the light of HDR,
  is put on there in floats, `lib/frames/light.ts`.

Measured on the cloud machine, four cores and no system decoder, with the
bridge's HEVC 10-bit episode at 320 by 180 in Chromium: a click on the
clip timeline shows its frame 65 to 115 ms later, a frame from a stream
already open comes 1 to 5 ms after it is asked for, a play of three
seconds draws every frame with none late, and the arrow keys show the next
frame and the one before within a few milliseconds. The prototype,
measured before the queue used it, with an HEVC 10-bit episode at 1920 by
1080 read as fast as it came and drawn on a canvas:

| Size | First frame after a jump | Frames a second after it | MB a second |
| ---: | ---: | ---: | ---: |
|  640 by 360 | 266 to 277 ms | 122 to 141 |  27 to 35 |
| 1280 by 720 | 145 to 337 ms |  48 to 105 |  63 to 109 |
| 1920 by 1080 | 174 to 288 ms |  66 to 89 | 187 to 223 |

A podcast needs 25 or 30 a second.

It used to be a `<video>` element, and everything about it was a
workaround. The element answers a seek before its frame is on screen,
answers a paused seek with the start of the frame it shows, runs its clock
ahead of the picture as playing starts and then stands, drops a seek while
the machine is busy, and has no clock at all before it has read the file.
A still read by the engine stood in for the picture while it caught up,
and a cut was a seek in the middle of playing, which held the last frame
before the cut for as long as the seek took. The frame queue has none of
that to work around, because the app decides every frame it draws.

**The space bar plays the clip or the video, and the playhead says which.**
The playhead is either on the chosen clip or on the video, and the gesture
that put it there decides, never a clock. Picking a clip puts it
on the clip, at its start. So does a click on the clip's start edge, a
trim, a click on a caption, and a click or a drag into any frame of the
clip, cuts included, from the frame that holds its start. A click
on the end edge, a landing in the frame that holds the moment a frame
before its end, and the clip playing to its end, leave it on the clip at
its end. Any frame before or after the clip is on the video, and so is
having no clip chosen. It goes by frames and not by seconds because what
is on screen is a frame: a clip's start kept to the millisecond can lie a
hair before its frame, and a click on that frame is on the clip. A step
taken on the video, playing or paused, is the one exception: an arrow,
with Shift or without, skips through the episode and leaves the playhead
on the video, through the clip and its cuts, so a hand that moves along
the clip timeline past a dimmed clip does not light it up. As the user put it:
a clip passed over is not active. On the clip, a step lands where its
frame says.

On the clip, the space bar plays the clip from the playhead: its cuts are
jumped and it stops at its end, or with loop on goes back to its start.
From inside a cut it plays from the end of that cut, and from the clip's
end it starts the clip over, the way QuickTime starts over at the end of a
video. On the video, the space bar plays the episode straight on from the
playhead, through the chosen clip and its cuts, with no jump and no stop,
so any part of the episode can be heard with a clip chosen. Playing through
the clip leaves the playhead on the video, and loop changes nothing there.
While the playhead is on the video the chosen clip is dimmed as one thing,
wherever it is drawn: its mark on the range picker, and on the clip
timeline everything drawn for it, its frame, its pieces, its cuts and their
edges, its trim edges, its caption blocks and their edges and its
thumbnails. So it shows that the clip's rules are not in play. It is one
rule, `.chosen.dim` with `.clipmark.selected.dim` in `app.css`, at the
brightness of a button that cannot be pressed, `--dimmed`, and it changes
in the frame the playhead does. With the hand on the clip somewhere else,
its card or its mark, it is lit whole. The video preview then shows the
video alone, with no crop frame, no shade and no captions, even while the
episode plays on through the clip's own moments: what plays is the
episode, not the short. On the clip, the crop frame and the captions are
back in the same frame.

It used to be measured: the clip played when the playhead was within half
a frame of its start. The paused video element on the Mac answered with
where the frame it showed began, up to a frame before the moment it was
sent to, so a clip just picked measured as before its own start, and the
space bar played the episode straight through its cuts and past its end.
See the rules in `frontend/src/lib/playhead.ts`.

Opening an episode that already has clips opens on one of them: the clip it
was last worked on, or the first one where it has never been opened. The
playhead goes to the start of that clip, because that is what choosing a
clip does. Where the playhead stood when the app was closed is not kept, no
editor keeps that, and the start of a clip is a place that means something.
Which clip it was lives in the episode's own folder, so it goes when the
folder goes. The video preview draws nothing until the workspace knows
where it opens, `opening` in `Player.svelte`, so the first frame on screen
is the clip's. It drew the episode's first frames as it opened and then
left them for the clip, a flicker the user saw on every episode. The queue
opens the file meanwhile, so the clip's frame comes no later. Where the
playhead opens is the first thing the workspace works out, `openEpisode`
in `Episode.svelte`: the episode, its picture, its clips and the clip last
worked on are asked at once, and the playhead is on the clip before
anything else is asked, how far the episode was searched, the room for
windows and the window, none of which the video preview needs. Those
were asked first, one after another, with the video preview waiting. The
walk `an episode opens on its clip, with no frame of its start on the
way` reads every frame drawn from the click on, and where the playhead
stood as the window was asked, which only the opening asks. The coverage
and the room are read again whenever work elsewhere ends, so they cannot
say what came first.

**Picking another episode changes the workspace in one frame.** The new
episode's workspace is built behind the one on screen, unseen and inert,
in the same place, and the two change places once the new one has the
episode on it: its window on the range picker, a frame on the canvas, its
clip timeline drawn and the captions of the clip it opened on, `ready` in
`Episode.svelte`. A second at most, so a slow disk never keeps the old
episode up. Meanwhile neither takes clicks or keys, `asleep` in
`lib/keys.ts`, and an episode left while it plays goes quiet at once. The
workspace was torn down and built again in front of the person, empty for
a moment and then a part at a time as each answer came in, and the user saw
that as a flicker on every episode picked. It is the pending state of
React's transitions, which keep what is on screen until what replaces it
is ready rather than going back to nothing first.

**The workspaces of the last ten episodes opened are kept**, `KEPT` in
`App.svelte`, so going back to one is one frame, from another episode and
from the settings alike. Only the one in front is awake. A kept one is
taken out of the page, `shelf` in `App.svelte`, so a resize of the app
lays out one workspace and nothing that looks the workspace up by the
document finds a second one, and it keeps what is drawn on its canvases
and how far its clip list was scrolled. Nothing is drawn on a canvas
while it is out of the page, where it has no height and no colour of its
own: a waveform drawn there came out a pixel high and black. The clip
timeline draws its waveform again as it comes back, `inPage` in
`ClipTimeline.svelte`. The video preview of a kept one lets go of
everything costly, `sleeping` in `Player.svelte`:
the frame queue is closed, with its decoder on the Go side, the frames it
kept and its sound card, and only what it played and the frame on the
canvas stay. Waking, a new queue starts from what it played, in the task
after the frame that shows the workspace again, so starting a sound card
and a decoder does not hold that frame back. The new queue leaves the
frame on the canvas alone until its own first frame replaces it: it does
not set the canvas to the size it already has, which clears it, and it
draws nothing again for the captions before it has a frame of its own.
Each of those showed black for a frame or more. What it plays is the frames
the engine names for the episode and its sound, from the source, see
`lib/frames/movie.ts`, and nothing of the file is read by the interface.
Nothing of the file is taken from the webview's cache, which took a file
written long ago as unchanged for minutes. The workspace reads the
episode and the settings again behind what it already shows. Asleep, it
reads nothing by itself. An
eleventh episode opened lets go of the one opened longest ago. Asleep,
a workspace is its page, its canvases and the frames it plays, about 10 MB,
so ten is about 100 MB. As the app starts, it opens on the episode that
was open when it was left, the way a Mac app comes back with the document
it had open, and the workspaces of the episodes opened before it are
built one at a time behind it. `Opened` on the Go side lists them by when
each was last put on screen, which `OpenEpisode` notes in the episode's
`chosen.json`. An episode opened only before that was noted comes after
the rest, by when its `chosen.json` was last written. The workspaces are
built one at a
time behind whatever is on screen and put to sleep once each has its
frame, so the first episode picked is on screen in one frame too. Building a
workspace from nothing took 70 to 215 ms in the walks' browser for an
episode of an hour, a chain of calls each waiting on the one before, and
longer on the Mac. Going back to a kept one is the layout of the
workspace put back and nothing else, 17 to 30 ms in the same browser, and
it has its picture, its clip timeline and its captions in that frame.
Only a picture is the video preview being ready: the sound stopping before
the first frame once counted, and a workspace built as the app started
went to sleep with nothing on its canvas.

An episode that is not kept is built the moment it is picked, and the
parts of that are started together rather than one after another. The
episode's decoder is asked for as the workspace starts to build,
`holdAhead` in `lib/frames/queue.ts`, rather than once the workspace
knows what the episode is. The clip timeline asks for the episode's
loudness, the whole of it, and for the words of its view once the
episode has answered, and never twice for the same view. The
engine holds the transcripts of the last ten videos read, each by its
`engine.Episode`, and reads one once however many calls ask for it at
the same moment, and again only once a file of it changed: a workspace opening asked for the same transcript up to
seven times, and each read it from the file. The longest window the range
picker may draw is worked out without a search from every line, which
took forty milliseconds of an hour's transcript in the frame the
workspace opened in, `Reach.Anywhere` in `engine/reach.go`, which the
app now works out and sends with the window. An hour's episode not
kept is on screen in 200 ms in the walks' browser, from 240, and what is
left is the workspace itself being laid out.

Putting the playhead somewhere on the range picker is asking to look there,
so the clip timeline goes there too. With a clip chosen that counts as moving
the view by hand, and the view stays where it was put. **The playhead is
dragged the same way on both**: a press anywhere on the track or on the
playhead takes hold of it, and the video preview follows the hand,
one seek a frame, until it lets go. The range picker only went there once
the hand let go, and the user asked for it to behave like the clip timeline. It
is one function, `scrub` in `frontend/src/lib/scrub.ts`, used by both. The
playhead is taken hold of by its line, a few pixels either side, and on both tracks it shows the arrows left and right under
the pointer, the way a clip's edges do. The empty track shows the hand.
The two differed: the clip timeline seemed to show the arrows on the
playhead only because the playhead so often stands on the chosen clip's
edge. **The playhead looks the same on both**, one rule, `.playhead` in
`app.css`: a line and nothing else, running 12 px past the track's top and
bottom border, 2.234. On the range picker it had a head above the track
and on the clip timeline a line alone, and the user asked for the two to match.

The **crosshair** in the row under the timeline goes to the playhead, always,
clip or no clip, and puts it in the middle of the view, because the reason to
ask is to see where it is. Going back to the clip is what clicking the clip in
the list does, the one already chosen included, so the crosshair does not do it
as well: a control that went to the clip with one chosen and to the playhead
without could not be relied on for either.

The two sides beside the picture are measured from the app's own edges,
so the picture stands in the middle of the app: on the left the rail, a
space and the settings, on the right the clips and the edge. Each side is
a fifth of the app's width, from the width alone, so a taller or shorter
app moves neither, a wider one widens both and a narrower one gives the
picture the room, and the settings never go under 204, where their names
and fields still fit whole. So the clip list is 32 pixels wider than the
settings, the rail and a space less the edge, and on an app of 960 the
settings are 204, the picture 416 and the clips 236. The two sides are
rounded once together and then split, so they are equal or a pixel apart
and the middle column only ever moves one way. The open sidebar is the
left side, so it covers the settings column and nothing else.

On the way here the sides were once what the picture left, so a shorter
app, with a narrower picture, made them wider, unequal, and on a half
pixel every other step, so the settings fields shook. Then they were the
same width as each other and 280 at least, which made no room for the
rail and squeezed the picture on a small app to 296.

The video preview fills the middle column: a black viewer as wide as the
column, with the picture in it as big as the room allows in the shape of
the episode. Where the width holds the picture in, it is the column's
width exactly. Where the height does, on a short app, it stands in the
middle of the viewer with black either side, the way a video player
shows a picture of another shape. The crop and the captions stand on the
picture, not the viewer. Once the picture is as wide as it may be, the
height left over goes to the two tracks: the clip timeline grows and the
range picker stays half of it, to within a pixel, so nothing is left empty
at the foot of the app.

**Every size moves only the way the edge of the app moves.** Each size is
a whole number of pixels, rounded down once, and what rounding leaves goes
to the size worked out after it, never back to one before: across, the
two side columns together first, then each half of them, then the middle
column the rest. Down, the picture first, from the app alone, then the
range picker a third of what is left and the clip timeline the rest. A
part of a sum that is whole by its own arithmetic is rounded to the
nearest pixel, because the browser's arithmetic can make 463 into
462.99999. The clip timeline used to be rounded to an
even number first, so the range picker could be exactly half, and the
picture took the rest. That rest changes in steps of three pixels, so as
the app was dragged smaller the picture shrank a pixel, another, and grew
three, and the range picker under it and the clip list beside it went with
it: the shaking the user recorded. In the harness, shrinking the app a pixel at
a time, the picture, the range picker, the clip timeline and the clip list
moved back on 48 steps of 150, and now on none. The picture growing into
that rest also pushed the clip list 1 to 4 pixels past the edge of the
app.

The two tracks are one episode seen from two distances, so they lie on one
floor, `--well`, a step darker than the workspace around them and never
black, the way the editors people know draw a timeline. What is chosen on
them, the window on the range picker and the clip on the clip timeline, is
marked by its frame and the wash in it, and nothing around it is darkened.
The range picker used to darken everything outside the window while a
search ran, so it changed colour as searches came and went and never
matched the clip timeline. The video preview still darkens what lies
outside the crop while the playhead is in a clip, because that part is cut
from the short. Anywhere else, in a cut or between clips, nothing is laid
over the video preview at all. The crop used to stay there as a grey
dashed frame with the shade round it, which laid a short over a part of
the episode that is in none.

All of that is one expression in the stylesheet, worked out from the size
of the app itself and the tokens in `app.css`. The one thing it cannot
know comes in as a custom property, the shape of the episode, and it does
not change because the app was resized. So dragging the edge of the app costs no JavaScript at all and the
workspace keeps up with the edge instead of arriving a frame behind it. The waveform is the
one thing still told its size in pixels, because a canvas has to be, and
nothing is laid out from the answer.

Two things are called what they are, here and everywhere else. The slim strip
under the video preview, the whole episode at a glance, is the **range
picker**. The waveform under the whole workspace, the episode up close, is the
**clip timeline**.

Nothing explains itself in a line of text that is always on screen. Every
control says what it is for when the pointer rests on it, and the small info
marks open a bubble that says more, on hover or on a click. A bubble is a few
sentences, never an essay, and it hangs from the page rather than from the
area it belongs to, so nothing clips it and nothing lies over it. An area
with an info mark carries no tooltip of its own: one explanation, in one
place.

**Every word of a bubble can be read, always.** It hangs under its mark,
over it, or beside it, the first of those that holds the whole of it
inside the app, and a long text that fits nowhere at the narrow width is
made wider, which makes it shorter. It never covers its own mark. Only an
app too small for it at any width gets a bubble as tall as the app that
scrolls. The rule is `placeBubble` in `frontend/src/lib/bubble.ts`, with
tests that put a mark everywhere in apps of several sizes. The clip
timeline's bubble used to fit neither under nor over its mark, went under
it anyway and ran off the foot of the app. Moving into the bubble keeps it
open: an eight pixel bridge on the side facing the mark carries the
pointer across the gap. It used to sit inside a bubble that clipped its
overflow, so over the mark the bridge never worked, and the range picker's
bubble scrolled by those eight pixels.

- **The transcription is the first step of a search, and nothing else.**
  A search is one job on the Go side, see [JOBS.md](JOBS.md): it hears the
  episode from where the transcript ends to the end of its window, stops
  exactly on its edge, and then finds. Adding a video transcribes all of
  it by itself, the way **Transcribe video** in its menu in the sidebar
  does, see above, and a search of the video stops it and starts it
  again once the search has ended. So there is nothing to control
  about it in the workspace but the search: **Search** starts it and
  **Cancel** stops it, and what was transcribed stays, so the next search goes
  on from there. While another
  episode's search finds its clips, a search that hears waits and carries
  on after, because the two models want the same memory.
- **What is not there yet says so by waiting.** The part of the clip
  timeline the transcript has not reached and the rows the clip list will
  have are places waiting to be filled: the shimmer passes over them, the
  same light the window on the range picker shows while clips are being
  found for it. On the clip timeline the waveform is there for the whole
  episode within seconds of adding it, see below, and nothing is drawn
  over it for the part not heard yet: a grey band across the middle,
  where the captions stand, looked like a hole in the sound rather than
  words still to come, and said nothing the clip cards do not. The
  range picker carries none of the reading either. It once did, the part
  not transcribed darker and the part being heard filling, but how far
  the work has come is said on the clip cards, the transcribing and the
  finding alike, and the range picker said only the first half of it.
  The user had it taken away: while clips are found the window breathes and
  the motes of work in hand rise through it. What it does show, always,
  is where the transcript has not reached yet, the dots of a part not
  transcribed, see What was not transcribed is said below. That is no
  progress, it is where a search has to transcribe first. The user picked
  dots on what is not transcribed over dots on what is, so a video
  transcribed to its end is a plain range picker.

  **The width it is measured at is the width it grows from.** Which way a
  list grows is the placement's to decide, and it decides from the width
  it measures, before the stylesheet has run its rules. A list told to be
  the trigger's width and then widened to fit its longest name is measured
  first and widened after, so the placement hangs the trigger's width on
  the right edge and every pixel the list then gains goes out the other
  way, over the edge every field in that column ends on. `max-content` is
  the width before anything is measured, so the placement measures what it
  will get.

  A name longer than the app has room for is the one case a list cannot
  grow into, and the whole of a name is in the row's title either way. The row under the pointer and the row the
  keyboard is on are the same row, in `--ink-3`, and what is chosen is in
  the accent with a tick that keeps its place whether or not it is there.
  The trigger keeps room for the longest thing the list can say, so a row
  never changes width as it is used. The one exception is a list that
  stands alone at the end of a row, where nothing beside it moves, and
  whose short names would sit in a box made for the longest: `fit` makes
  its trigger as wide as what it says now. The channel on the Updates page
  is one. It is built on
  [bits-ui](https://bits-ui.com), the headless half of shadcn-svelte, which
  brings the keyboard, the roles, the focus, the typeahead and the floating
  placement, and no look at all.
- **Correcting a word:** click it in the caption box, in the picture, where
  a short will show it. A word under the pointer is framed in the accent and
  the pointer becomes a caret, so what can be corrected says so without a
  word of instruction. The caret lands where the hand clicked, letters are
  typed and taken out from there, Enter saves and Escape leaves the word as
  it was. The playhead goes to the word clicked, so the word open is the
  word the captions light, and no other is purple beside it. A word holds
  at most 60 characters, with any words typed beside it, and the engine
  says with each word how many are left for it, so what is typed or pasted
  past them is not let in, rather than the whole word refused when it is
  saved. Clicking a word stops the picture, because a caption that moved on
  under the caret would leave the hand correcting a word that is no longer
  there. Playing the other way round ends the correction: a click on the
  video preview or anything else that plays saves the word the way Enter
  does, takes the caret and any highlighted letters out of it, and lets the
  captions follow the picture again. A click on the video preview lands on
  the crop frame, which refuses the pointer so it can be dragged, so the
  word used to keep the caret while the video played. Moving the playhead
  any other way ends it the same way, since the word is corrected at the
  moment it was opened at: a click on a thumbnail's camera or a keyframe's
  diamond takes no focus, and the word used to stay open with the caption
  held on the old moment while the frame moved on. The frame and the caret belong to the interface and not to the
  render: nothing of them is ever burned into a short, and **the frame is
  all the interface adds**. A word being corrected takes no background of
  its own. One would read as a second highlight pill, in the app's colour,
  on a word nobody is speaking, and on the word that is being spoken it
  would take away the colour the render really burns in. The captions in the picture are drawn by libass
  from the short's own caption file, see [CAPTIONS.md](CAPTIONS.md), and
  the caption box over them draws nothing until a word is opened. Then it
  shows the words itself, the letters typed included, until the word is
  saved. Until then each word of the caption box stands where libass drew
  it, on the pill it draws behind the word at rest, so the frame round a
  word is the edge of its pill, with the pill's corners. The caption box
  holds the caption and the word of the frame on screen, not of the
  playhead, so while a clip plays the frame and the pill go on to the
  next word on the same frame. Shift and the arrows walk to the frame where
  the picture lights the next word, and the keyboard's frame comes with the
  pill, never before it.
  - **From the keyboard:** Shift and the arrows walk the playhead from
    word to word, and the word walked to wears the same frame the pointer
    puts on a word. Enter opens that word with the whole of it selected,
    the way Enter renames what is chosen in the Finder, so typing replaces
    it. Enter again saves it, the caret goes, and the frame stays on the
    word. Escape in an open word leaves it as it was and goes back to the
    frame. Enter opens the word in the frame, and a word clicked and let go
    of keeps the frame. The frame is the caption holding the keyboard:
    anything else takes it away, a press of the pointer wherever it lands, a field
    getting the keyboard, Escape, any other key, the arrows without Shift
    among them, and the clip playing. It is the same with the highlight
    off, and that is what it is for there: with no pill nothing else says
    which word is spoken.
    The caret went on blinking in a word already saved, because WebKit
    keeps the selection in a field the keyboard has left, so a word let go
    of takes its selection with it.
    A walk past the last word of a clip lands on the first word of the
    next, and past the first word on the last of the one before, and that
    word wears the frame too. The walk could not catch that landing by
    itself, because the clip changes first with no words in it, and the
    playhead only reaches the word once the clip's captions have arrived,
    so the frame was lost on the way. The workspace now tells the video
    preview where it landed, see `keyAt` in `Player.svelte`.
  - **A colour picked with the pointer lets go of the keyboard**, so Shift
    and the arrows walk the words again straight after. Left with Escape,
    it lets go too.
  - **Escape lets go of the keyboard everywhere**. It closes a
    list, a list to search or the colour pop-up and leaves no ring on its
    trigger, see `letGo` in `Pick.svelte`. In a field being typed in, the
    size of the captions, a setting, the report, it lets go of the field
    and keeps what was typed, see `escapeLetsGo` in `lib/keys.ts`. The
    plain list once kept the keyboard on its trigger and lit its ring on
    Escape, while the list of fonts did not, and Escape did nothing in a
    field. Whatever takes Escape for itself, a word being corrected or the
    report while it listens, keeps it.
  - **A list lets go of the keyboard however it closes**, with a row
    picked as well as with Escape. A trigger left holding it
    took the next letter as a pick from the shut list, so R changed the
    caption face, and the space bar opened the list instead of playing.
  - **A button pressed with the pointer keeps no keyboard**, the way a
    button on the Mac does not, see `letButtonGo` in `App.svelte`. In
    Chromium, on Windows and in the preview, a clicked button kept it, and
    Enter then pressed the button again instead of opening a word: a click
    on Highlight and then Enter switched the highlight back on.
  - **A correction belongs to the clip it is typed in.** It is kept in the
    clip's plan entry, `corrections`, against the word the recogniser
    heard, and the clip's words are made with it, `Transcript.Of` in
    `engine/words.go`. Every other clip over the same word reads it as it
    was heard, a search and the model read what was heard, and a clip
    removed and made again where it was starts from what was heard. The user
    chose this: everything done to a clip goes with it. Corrections used to
    be kept for the whole episode in `logs/corrections.json`, which is no
    longer read, so the corrections made before are gone.
  - **A correction may hold more than one word.** Where the recogniser heard
    one word and two were said, writing both splits the word it measured
    between them, so the captions break and highlight them one by one.
    Writing one word again makes it one word again. Each of the words is a
    field of its own in the caption box: "weil" made "weil es", a click on
    "es" opens "es", and delete on it removes "es" and leaves "weil". The
    engine names each of the words, `key` in the captions, and the caption
    box sends that name with what was typed into the one word. An edit
    answers which names it moved, so a word clicked while the word before
    it is saved stays open, and a second word saved before the first is
    answered keeps the first. Before the engine named the words, the field
    went on reading "weil es" with "es" drawn after it as well, a click on
    either opened both, and removing either removed both.
    A word the captions hyphenate is drawn in two halves, and clicking
    either one hands back the whole of it to correct, with the other half
    out of the way while it is being typed.
  - **Removing a word:** delete, the key marked delete on the Mac and the
    forward delete key alike, removes the word in the frame, and a word
    typed empty and saved is removed the same way. The word leaves the
    caption box with the key, before the engine has answered, and comes
    back if the engine refuses. A removal is the clip's, not the
    episode's: it is kept in the clip's plan entry, `removed_words`, by
    the moment the word was heard, so the word is gone from this clip's
    captions and its render, and Cmd+Z brings it back. One of the words a
    correction made, like a word typed in beside another, is taken out of
    what the correction reads instead, so the words after it close up the
    way they moved on when it was typed. Removed with its caption, it
    keeps its room, so no other caption changes. The episode still says it, so every other clip
    shows it, a search and the model read it, and a clip removed and made
    again where it was has it, see `RemovedWords` in
    `engine/removedwords.go`. It used to be a correction to nothing in
    `corrections.json`, kept for the whole episode: the user removed a caption,
    removed its clip, made it again with I where it had been, and the
    caption was still gone. A word
    removed then corrected again comes back with the new text. Delete in a word open for typing is the field's own and takes
    out letters. The caption the word stood in stays as it was, with the
    word gone from it: the captions are laid out as if the word were still
    there, reading what it read when it was removed, and then it is left
    out, see `Captions` in `engine/lines.go`. A removal changes nothing a
    word reads, so the word keeps what it read, behind a mark no typed
    word can have, in the words the captions are laid out from. The
    time it held is no pause, the room it took on its line stays taken, so
    no word of the next caption is pulled up into it, and no other caption
    moves. A caption whose first or last word it was draws in to the words
    it still shows, the same as when its edge is dragged in over the word,
    except where the speech runs on into the next caption, where the
    caption before stays up until the next appears, see **Caption
    timing**. A caption whose
    words are all removed goes and leaves its time empty, and the one
    before it goes when it did. It used to stay up through that time, so
    the block before a removed caption grew across its place on the clip
    timeline, which the user read as two captions merging. Before, the gap it left
    read as a pause, so the caption ended at the word before it, nothing
    was on screen for a moment, and the words after it went on to a
    caption of their own. Removing a word lost its way when the words
    became one list: the engine refused an empty word and the caption box
    put the old one back.
  - **Removing a caption:** a click on a caption block on the clip
    timeline puts the playhead on its first word and picks the block, which
    wears the frame a picked word wears in the caption box. Delete, the key
    marked delete on the Mac and the forward delete key alike, then removes
    every word of that caption at once, the way removing each word would,
    in one step that Cmd+Z takes back whole. The clip keeps its time, the
    place the caption had stays empty, and every other caption appears
    and goes when it did. The block leaves with the key and
    comes back if the engine refuses. A press anywhere else, or Escape,
    lets the pick go, and so does any other key: a block clicked only to put
    the playhead there, then Shift and an arrow to a word, means delete is
    for that word, and a frame stepped with an arrow means nothing is
    picked any more. Found by the user. The engine finds
    the caption by the moment its first word starts, `RemoveCaption` in
    `engine/corrections.go`, and removes its words from the clip as
    removing each would, so the caption goes with the clip, and a word
    typed back afterwards comes back as any removed word does.
  - **Putting a word back:** Cmd+Z, or type it into the word beside it,
    "das" made "das ein". Both end the same way: the word is back where
    it was heard, with its own time, lit while it is said, and no
    correction is left on either word. The engine sees a word typed
    before or after what its neighbour read, beside a removed word, as
    that word coming back, `putBack` in `engine/corrections.go`. Each
    removed word there takes one, the nearest first, and a word that
    reads as the recogniser heard it keeps no correction. Typed back
    otherwise, "das eine", it comes back corrected. It used to take its
    time from the neighbour it was typed into, so it was lit while the
    neighbour was said and not while it was.
  - **The captions run on the clip's clock and a correction belongs to the
    episode.** A clip's clock has its cuts taken out of it, so the two
    clocks run apart by however much the cuts hold. The middle of the
    caption word is read back through the clip's pieces to find the word of
    the episode it stands for, and the middle rather than the edge because
    both halves of a split word have to point at the one word they came
    from. The engine places each word in the episode, `CaptionView`, so
    the way back is a word it sends.
- **Moving the captions:** drag the caption box up or down by its handle,
  a ring around the box that draws itself in the accent the moment the
  pointer comes near and is invisible the rest of the time. The whole of
  the box that is not a word takes hold of it, the ring reaches a little
  past its edges so there is somewhere to take hold even where a word runs
  to the end of a line, and the words themselves stay one click from being
  corrected. Its pointer is the up and down one, not the hand: the crop
  frame it sits inside is moved sideways and wears the hand, and two
  things that move in different directions should not say the same thing
  about themselves. The handle is there because the box stopped being
  grabbable the day the words in it became fields: what was left was the
  padding and the spaces between words, a few pixels of a preview, with
  nothing to say where they were. It lands on a
  step of a grid that appears while it moves, and it stays inside the frame.
  **There is one place for every clip of every episode**, because a place
  that suits one video suits the next one, so the drag saves it as a setting
  rather than as an edit of that clip. It stands as **Height** with the other
  caption settings on the left, where it can be typed instead. **Put the
  captions back**, a mark at the head of the captions group, shows once
  anything about the captions differs from how they start out, the height
  or the face, the size, the colours and the switches of the clip set. Its
  click puts all of it back in one step of undo, and it then turns into
  **Put the captions back as you had them**, one step too, while the
  captions still look as they start out. The Go side decides it all,
  `CaptionsHead`, `PutCaptionsBack` and `PutCaptionsAsTheyWere` in
  `cmd/framefairy-app/captionsback.go`, the way it does the crop's arrow
  below. A click on the box without dragging plays or pauses.
- **Moving the crop:** drag the frame sideways when the automatic crop is
  off. The frame is there while the playhead is in the clip, and only
  then. The new place applies to the whole clip, every piece of it, since a
  clip has one crop. A part turned with Rotate is the one exception and
  keeps a crop of its own. Where the crop on the frame shown stands
  anywhere but where the app places it, and a drag there, or on the
  switch keyframe that holds the crop there, could move it, the frame's
  top right corner shows **Automatic crop**, an anticlockwise arrow,
  while the pointer is on the frame. Its click moves the crop frame to
  the app's place, exactly as a drag would, so on a keyframe or after one
  it moves that keyframe's crop, and it never puts or removes a
  keyframe. Then it turns clockwise into **Put the crop back**, which
  moves the crop frame back to where it stood, and nothing more, the way
  the captions are put back. Each arrow shows only on a frame whose crop
  it would move: before a clip's switch keyframe the crop can stand where
  the app placed it, and the arrow would do nothing there. The Go side
  decides all of it and says it in the frame's dress, `corner`, and a
  click is `ResetCrop` or `PutCropBack`, which keep the way back beside
  the video's undo steps while the clip is as the click left it, see
  [the decision record](decisions/2026-11-28-go-decides-the-crop-arrow.md).
  The window only draws the arrow it is sent. Each arrow says
  its name in a tooltip, and the frame itself has none. At the picture's
  right edge the arrow stands clear of the video preview's info mark. A
  click on the frame without dragging plays or pauses.
- **Clip list:** beside the player, exactly as tall as the video preview with
  the range picker under it, every clip found, in time order, with its start
  and length. A green dot marks a rendered clip. Click one to select it,
  which also puts the clip timeline back on it.
    - Put back on the clip, the clip timeline centres it under the video
      preview and the range picker, not under the middle of the app. The
      clip list is wider than the settings once the app is narrow, so the
      middle column stands a little left of the middle, and a clip centred
      on the whole track stood up to 38 px right of the picture above it.
      Where the middle column lies is read when the clip is fitted, from
      `.middle`, never kept as a size.
    - The clips lie on a surface of their own, the grey of every row in
      the app, parted from each other by lighter lines than the ones that
      part one area of the workspace from another.
    - **A new video is transcribed by itself, and searched when Search
      is pressed.** Adding a video is all it takes for its transcript: the
      Go side transcribes it from its start to its end, and the range
      picker shows its first window, no longer than the model can read at
      once, which can be moved while the video is transcribed.
      **The windows grow with the episode**, as the square root of its
      length, so a short episode shows its first clips soon and a long one
      is not cut into dozens: half an hour makes windows of 10 minutes,
      an hour of 15, two hours of 20 and four hours of 30. The rule is
      rounded to the nearest of 10, 15, 20 and 30 minutes, so a window is
      a length a person reads at a glance and never one like 23 minutes,
      and longer videos keep windows of 30. A video of 15 minutes or less
      is one window. The episode is walked from its start in windows that
      long, so each starts on a multiple of its length, and a window of
      half an hour starts on the range picker's lines of a long video.
      The last one takes what is left. When the window moves on by itself, after a search, it takes
      the next one. See `engine/suggest.go`.
      The search hears the episode to the end of the window and then
      finds. Until it finds, the first row of the clip list says Waiting
      for the transcript, and the window is locked for as long as the
      search runs. **Cancel** calls it off, and what was heard stays. The
      local model is loaded while the episode is heard, so the search
      starts finding with it in memory. **While clips are found, no search
      hears**, on this episode or any other, so the model has the machine
      to itself: a search that hears when another comes to finding saves
      what it heard, waits its turn, and carries on after. **Hearing stops
      exactly at the end of the window**: the piece of audio the speech
      model hears is cut on the window's edge, so it hears nothing past
      it, and the search finds at once. A word that runs across the edge
      is not in the window, and is heard whole by the next search that
      needs it. The app once searched a video's first window by itself
      the moment it was added, and the user turned that off: it searched a
      window nobody had chosen, while the user wanted to place the window
      during the transcription first. See `transcribeRest` in
      `cmd/framefairy-app/export.go`, and the path tests follow it.
    - **The target follows the window.** Until it is changed, Target
      holds how many clips the next window suggests, as a number like any
      other: 6 for half an hour of clips of 20 to 30 seconds,
      one for every twelve clip lengths, and other windows in proportion
      to the square root of their length, 3 for six or ten minutes, 8 for
      an hour. A number typed there is for the window it was typed for, and
      kept with that window's length. A window of another length, drawn
      anew or the first window of the next episode, follows its own
      suggestion again. Three typed for the six minutes of one
      episode went on asking for three in the half hour of the next.
      Cleared, the field follows the window again and shows its
      suggestion. What may be typed comes with the window in the video's
      state, so the Go side holds every number to it: no more clips than
      fit in the longest window a search reads, no clip longer than its
      share of that window, and a shortest over the longest moves the
      longest with it, and the other way round. A window the Go side
      lengthens to hold the clips typed keeps the target typed for it.
      See `SetSearch` in `cmd/framefairy-app/edits.go` and `windowFor` in
      `cmd/framefairy-app/window.go`. Search sends the window alone, once
      a number just typed is kept, and the Go side looks for the numbers it
      keeps, see `asKept` in `cmd/framefairy-app/search.go`: Search sent
      the numbers it read, and a number typed and searched at once on a
      busy Mac searched for the one before it. The suggestion used to be a grey placeholder in an empty
      field, and a browser steps an empty number field from zero, so the
      down arrow on a suggested 6 landed on 1. Twelve
      because the model, asked for 8 in half an hour, gave 6: it gives
      fewer when fewer moments are strong enough, and asking for more only
      asks it to fill places with weaker ones. The square root because in
      proportion to the length, six minutes were asked for one clip, and a
      short window is still worth a choice. The local model thinks in
      proportion to the window, see [ENGINE.md](ENGINE.md), so a smaller
      window is also found sooner.
    - **What a search is doing is in the row its next clip appears in.**
      The first of the rows still to come wears the beam and the fill and
      says two things: Waiting for the transcript with the window it is
      waiting to cover, then Finding clips, then how many are found, with
      about how long is left under it. Loading the model, reading and
      thinking are the machine's steps and are not spelled out. A headline
      stays at least two and a half seconds and a count of clips at least
      one, so it can be read, while the fill and the time left move at
      once. The time left moves in steps of five seconds. Only the search
      reports on that row: what ffmpeg says while it frames a clip goes to
      the log. **Search** becomes **Cancel** the moment it is pressed, and
      Cancel takes a press from that moment on, never greyed out while the
      Go side has not answered yet. It names the episode's work and the
      press of Search it came after, not a job, so it needs nothing from the
      Go side first: a search the Go side has not heard of yet is called
      off as it arrives and never starts, and says Stopped with Continue
      like any search Cancel stopped. A search that waits for the
      transcript is called off before it starts, and one that runs stops. A render is not a search, so it leaves this head alone:
      **Search** stays Search and cannot be pressed until the render is done,
      because one lane does the work. The render shows in the **Render**
      button it was started from, which fills from the moment it is
      pressed and says **Cancel**, and a click on it stops the render.
    - **How far a search is, is measured.** The fill is the share of the
      search that is done, measured against how long the same parts took
      the last time on this machine. Inside a part, what the model counts
      itself beats the clock: the transcript it has read, what it has
      thought against its budget, the clips it has written. Asking a local
      model again about the clips well off the length is a part of its
      own, so the fill is not full while the cards still say *Fitting to
      the length*. A local model
      this machine has never timed is measured against a search timed on
      an M2 Max until its own first search has finished. A model in the
      cloud the app knows by name is measured against a first guess the
      same way, and one written in by hand shows the beam without a fill
      until it has been timed. Anthropic's models that think by
      themselves are asked for a summary of their thought as it goes, so
      the fill moves on while they think rather than waiting in silence.
      The engine keeps the timings, see [ENGINE.md](ENGINE.md).
    - **Clips arrive one at a time.** The engine writes each clip to the
      plan the moment it is framed, while the model is still writing the
      next, so the list fills in a row at a time and the rows still to come
      shrink as it does. The first clip found is put on screen as soon as
      it lands, unless another clip was picked after the search began: a
      clip taken away from the hand that is working on it is worse than
      one shown a little later. When the search is over, the earliest of
      the clips it found, the first of them in the list, is the one chosen,
      with the playhead at its start, as long as the clip chosen is still
      the one the search chose and the video is paused. A hand at work in
      the clip timeline, the clip list or the transcript cards while the
      search runs, a card clicked or picked, the list or the cards
      scrolled, the playhead put or the view moved, keeps the search from
      choosing any of its clips: they come into the list, and the
      playhead, the list, the cards and the clip timeline stay where the
      hand left them, the user's reports of 14 and 30 November. A video with no clip chosen then stays so until a clip is
      picked or a later search chooses one. The model names its
      clips strongest first, so the first to land is often not the first
      in the list. A clip that has landed can be played,
      trimmed and corrected while the rest are still coming. Stopping a
      search keeps the clips it had found.
    - **A clip on its way is a card in its place.** A clip the model has
      named is in the list, among the clips of the episode where it lies,
      from the moment it is named until it is written: the card of a clip
      with the beam round it, its title and what is being done to it,
      "Placing the crop" or "Fitting to the length". It hands
      over to the clip itself in one step, holding its place until the
      list has read the clip, so there is never a gap and never two cards.
      Chosen, it stays the clip on screen as it hands over: the playhead
      stays where it is and the clip timeline where the hand has it,
      because it is the same clip under the name it is written as.
      A clip made with I or O comes in the same way, see below, because
      every job says which clips it has on the way the same way, see
      [JOBS.md](JOBS.md).
    - **The search's fill goes on to the end.** The row still to come
      wears how far the search has come and how long it has left. Once
      every clip is named, no row is left to wear it, so one of the
      search's cards takes it on, with the fill and the time left, until
      the search is done. The fill went with the row before, at sixty per
      cent, and the search went on with nothing to say how far it was.
      Then every card of the search wore it, the same fill and time left
      three times over.
    - **A search is one fill, and it moves down its cards.** Every card
      on its way wears the beam, because each is still being worked on,
      but a search is one piece of work, so only one of its cards wears
      the fill: the first of its cards in the list. It keeps it until its
      own clip is written, even when a card is named above it, and then
      the first card left takes it on, so the fill starts at the first
      card of the batch and ends at the last. While no card of the search
      is on its way, the row still to come wears it, and once one is, that
      row wears the beam alone. The last card in the list wore it before,
      so the fill stood at the foot of the batch while the cards above it
      landed.
    - **The rows still to come stand where the window is.** Everything a
      search finds lies in its window, so its rows stand in the list where
      the window ends: after the clips before the window and before the
      clips after it. A window drawn between the second clip and the third
      opens its rows between the two, and each card that comes takes a
      row's place, so the clips after the window move down once, when the
      search starts, and not again.
    - **A card stays where it came in.** A search stands as many rows as
      it was asked for, from the start: the first says what it is doing,
      the others breathe. Each clip it names comes into the row that says
      so, with the fill it was wearing, and that row's words move on into
      the next row waiting. A card once there stays in its row until the
      search is over, the list keeps its height the whole time, and no row
      slides. Then the clips go to the order they are spoken in, the order
      of the range picker and the clip timeline, in one step. Each card
      used to come in at its moment in the episode, above the rows waiting
      or between cards already there, so every row under it slid down one
      and the last row waiting closed, each time a clip was named. The user saw
      cards being replaced rather than filled in, and a stack that never
      stood still.
    - **A search starts in sight.** The rows still to come are often after
      the clips there are, so in a long list a search began out of sight and
      all anyone saw was Search turning into Cancel. The row the next clip
      will appear in, the one wearing the work, is brought to the top of
      the column the moment it is there, and back into view every time a
      clip lands. It comes back with a third of the row after it
      showing, so it is plain there is more to come, and the clip that
      just landed stays in view above it. Only when a clip lands:
      following every report would fight a hand that is scrolling. And
      only until a hand scrolls the list or takes hold of it: from then
      on the list stays where the hand put it, because that is where the
      person wants to be, the user's report of 30 November. It follows
      again when new work starts, a search or a clip made by hand. The last clip a search finds leaves no row
      after it, so that clip itself is brought into view, to the foot of
      the list when it lands below. The model writes its clips in an order
      of its own, and the list is in the order they were spoken, so the
      last clip found is not always the last in the list: it is the one
      that comes into view, wherever it lands, and the rows still to come
      stay after the last of them. Once the search is over the list is in
      the order the clips were spoken, which is the order of the range
      picker and the clip timeline.
    - **What a search was asked for is held while it runs.** Target,
      Shortest and Longest go to the model with the prompt, so they are
      locked from Search until the search has run, and dimmed. Changing Target
      used to change the rows still to come while the model looked for the
      number it had been given.
    - **An empty list says why.** With nothing in the list and no
      search on its way, the list is one row that says why it is empty.
      A video with no clips says **No clips yet**, **Click Search to find
      them**, with how to search in its title, because adding a
      video only transcribes it. Blank rows there, one for each clip
      Target asks for, read as something broken. When every clip there
      was has been removed, it says **All clips removed**, **Search looks
      for others**, so the list reads as something that happened. It gives no
      number, because the plan keeps every clip ever removed, and a count
      of them was more than the list had just shown. The row opens
      only once the last removed row has closed, so it never pushes it
      down the column as it goes. An episode whose first search was stopped, by
      quitting among other things, had a bare column there before.
    - **A search that found nothing new says so.** A search that ends
      with no clip beyond the ones in the list, a window searched again
      or a video shorter than Shortest with its clip in the list, leaves
      one row after the clips, **Nothing new found**, with its window or
      **All clips already found** under it and why in its title. It is
      news, not a state, so it runs down in grey for as long as a removed
      clip's row can be put back, stands still under the pointer, and
      closes. Its time runs on while another video is open. Each search
      that finds nothing says so once, so Search pressed again and again
      says Finding and then this, every time. Its row used to close
      again with nothing said. It is not kept across a restart, since
      there is nothing to carry on. A window nobody speaks in, the
      whole of a video with no speech among them, is what the video is,
      not a failure: its search is done, and its row says **No speech
      found** the same way, with no toast and no Report. A
      video with no sound at all is heard as silence. Once the whole video
      is transcribed with no word, `EpisodeStatus.Speechless`, the row
      says **No speech in this video** instead and stays for as long as
      that is true, since an empty list with no reason looked broken.
      Its clip timeline draws silence the way editors do, a flat line, and
      once all of it is measured and none of it is loud enough to draw,
      `EpisodeStatus.Silent`, it says **No sound** over the line, since the
      line alone read as an empty clip timeline.
    - **A search that stopped before it was done says so** in the row its
      next clip would have appeared in, in the colour of a warning, or in
      the red of an error when it failed, and **Search** becomes
      **Continue**. *Interrupted. Click Continue* is a
      search the app was closed or fell over in, with the window it was
      about under it, or with how far the transcript came when it still
      waited for the transcript, which is the first half of every search on
      an episode read only part way. *Failed. Click Continue* has the
      window under it and why in a toast. A search the app would not start, while it closes
      or while the episode is being removed, is a search that failed
      too, with the window it was asked for. The whole of it is in the
      row's title. **Continue**
      takes the window back to the one the search was about and asks for
      it again: a search cut off while it heard hears on from where it
      stopped and then finds. Nothing starts by itself. It stays until it
      is acted on, after a restart too, because the search keeps its record
      in `jobs/search.json` in the work folder, see [JOBS.md](JOBS.md), and
      the app reads the records as it starts: one in a running step is a
      search that was cut off, a failed one says why. **Cancel** says
      *Stopping* in that row the moment it is pressed, standing still, and
      then leaves the same row, *Stopped. Click Continue*, with how far the episode was
      transcribed, because what it did stays and can be carried on.
      Continue goes on saying how much of the window is transcribed, in
      the same words, *16:45 of 30:00 transcribed*, growing as it hears,
      until it can say how long it has left.
      It once said *Window 0:00 to 30:00* under Transcribing, as if
      nothing were heard yet, the user's report of 25 October. The
      frame over the window stands still and fades out from the press, the
      way the whole video's frame does on Stop transcribing, the user's report
      of 24 October. **Search**
      takes its place. Clips it wrote before it stopped stay, with the row
      after them. The window's mark stays on the window the search was
      about and can be dragged as at rest: moved anywhere else, the
      search is set aside, its row closes, **Continue** becomes **Search**,
      and Search starts a fresh search where the window is. Moved back, by
      hand or with Undo, Continue carries the search on as before. The Go
      side says whether a search is set aside, from the video's one
      window, see below, so it is the same after a restart. The user cancelled a search to look somewhere else and
      could not, because the window stood locked until it was carried on. The episode's dot in the sidebar says it too: the colour
      of a warning for a search stopped or cut off, of an error for one
      that failed, the red of its row and of its toast. A search set
      aside has no row, so the dot says nothing of it either.
      How a video stands, its dot and the line under its name, is the Go
      side's to say, `EpisodeStatus.stands` from `standing` in
      `cmd/framefairy-app/videostate.go`, and `transcript` from
      `engine/transcribed.go`, sent in the library and in every state of
      the video. The sidebar draws the newest of them, picks only the
      colour and the words, and pulses the dot from the frame work is
      pressed for. Clips made fill the dot green, and a video transcribed
      whole with no clips yet wears a green ring, ready to search. A video
      with nothing worth a mark has its dot off, in `--faint`: the grey
      it wore before was the colour of a lit row and vanished on it. **Its trash can**,
      there while the pointer is on the row, removes the search when it
      is no longer wanted: the row says Removed with Put it back for ten
      seconds, the way a removed clip's row does, and the search's cards
      say it with it. Then the search and its record are forgotten, so the
      row, the cards and the dot go, also after a restart, and **Search**
      is back. The clips it wrote stay.
    - **Search**, above the list, finds clips in the window, as long as the
      episode's windows are, and says so while it looks. The clips it
      finds join the ones already there. After a search the window walks
      on from where the search ended, as long as it was left, so a window
      made a minute long stays a minute long, and at the end of the
      episode it starts over at the start. The last window may be cut
      short by the end of the episode, and the one after it, at the
      start, is as long as the window was made again.
      **A video has one window**. The engine places it and fits it, see
      `engine.Episode.Window`, which the command line asks too, and the
      Go side keeps it, see
      `cmd/framefairy-app/window.go`. It is kept beside the clip last
      worked on in `chosen.json`, so the workspace opens on it again,
      after a restart too. A video that has none gets the window where
      the fewest searches have been, earliest first, as long as the
      video's windows are, placed by the Go side, and a double-click on
      the window's marks puts it back there. Every search starts on the
      video's window, and a search that found its clips moves it on before it says it is done.
      The workspace draws it, and writes it only when a hand moves it or
      when it no longer fits what a search can read. The first search
      once placed its window here and the workspace placed another on the
      range picker's step, two seconds apart, so a search cancelled while
      it heard said Search with no Continue, the user's report of 24 October. A short
      episode is one window and is searched whole each time. A window searched again keeps every
      clip there is: the model is told which lines are clips already and
      asked for other moments, and a search that brings none ends with
      nothing added. Nothing on the range picker is taken or given back:
      the window goes anywhere and Search reads it, as often as anyone
      likes. Search is never off for want of room, and its title says
      whether it looks somewhere new or again.
    - The trash can on a row removes that clip. Its mark leaves the track at
      once, and its row stays in place for ten seconds, in red with a trash
      can, saying **Removed** and offering **Put it back**. The time left is
      the app's one fill, in red, running down to nothing over those ten
      seconds, with the light over it running the same way, right to
      left, see `Busy.svelte`, and it stands still while the pointer or
      the keyboard is on the row, so the time to change your mind is seen
      and nobody is rushed. It runs on the moment the pointer is seen
      anywhere else, also when the row moved away from under a pointer
      that stood still, which WebKit never reports. A row that appears
      under the pointer, as it does under the trash can just pressed,
      starts held and full, and its time starts once the pointer leaves:
      WebKit does not count it as under the pointer until the pointer
      moves, so the time ran for a moment and stopped a little short of
      full, the user found. Where the pointer was last seen says it. Nor does
      the time start on the events a browser makes up while the node under
      a still pointer is replaced: the pointer is let go of only where the
      page finds nothing of the row under it, and taken to have left the
      app only once nothing has said otherwise for two frames. An over on
      the tile round the row says otherwise when the row is under the
      pointer, since WebKit may send no over on the row itself. The
      pictures of a report wear the same row and the same time, see
      Report a Problem. Nothing above or
      below it moves while it is there, and when it goes the list closes
      over it. Every clip removed has its own row and its own ten seconds:
      removing another, or putting one back, leaves the others as they
      are. There was one for the whole list, and a second clip removed took
      the first one's way back with it. The ten seconds are the episode's,
      not the screen's: they run on while another episode or page is open,
      and coming back within them finds the row again with the time it has
      left. Time the pointer held it still is kept too. How long a
      removed clip's row stays is the window's, like a toast's, because
      Undo puts the clip back at any time. Removed work, a search or a
      clip made by hand that stopped, is forgotten by the Go side once its
      time is up, so its row runs down over the time the Go side keeps,
      `VideoState.putBack` before it has answered and the job's
      `away.whole` after. A list read again,
      after a search, a render or an undo, leaves the rows as they are, and
      an undo that puts the clip back makes it a clip again. Leaving the
      episode, or any of those, used to take every way back with it.
      A clip stays chosen while there is one, and the one exception is
      a search a hand worked during, see Clips arrive one at a time:
      removing the chosen clip chooses the next in the list, or the one before it when it
      was the last, the way Finder and Mail move on from what was
      deleted. It used to leave nothing chosen, the user found. A play of
      the clip removed goes on from the start of the clip chosen in its
      place. A play of the video goes on where it is, because the hand
      that removed the clip it watched before is still watching. It
      jumped to the next clip's start, the user found.
      Putting a clip back takes back the remove and nothing more: the
      clip chosen stays chosen and a play goes on where it is. Only the
      clip that was itself the one chosen when it was removed is chosen
      again, while the clip chosen in its place is still chosen, and the
      playhead goes back to where it was, if the remove moved it. Putting back used to choose the clip put back
      and play it from its start, away from the clip being watched, the user
      found. The clip stays in the plan with everything done to it, and
      a render of the whole plan leaves it out.
- **Range picker:** one slim strip for the whole episode, under the video
  preview and exactly as wide as it. It shows where the clips are and
  where the playhead stands, and while clips are being found, the part
  being searched.
    - **At rest the window is marked at its corners, not drawn.** A bar
      lies on the top border and one on the bottom border, over them,
      across the window's width, and a triangle hangs from each end
      of them with its tip reaching into the track. Nothing else of it
      lies over the track, so it hides no clip and does not read as a
      window. It says where Search looks next, which the app decides, see
      Search above. The four triangles are the handles: the left two drag
      where the window starts and the right two where it ends. A bar
      drags the whole window and keeps its length, and a double-click on
      any of it puts it back where the app would have it. An edge lands
      on a round step, the smallest one still about eight pixels wide
      that the ruler's step is a whole number of, so every line on the
      range picker is a place an edge can land: five minutes on a four
      hour episode and five seconds on a six minute one, and the ends of
      the episode win over the step. The round steps come from the app's
      Go side with the window, `WindowLimits.Rounds`, and the range picker
      only picks the one that fits how wide it is drawn. Every
      window the app places itself lands on one of the same steps,
      chosen from the length of the video alone and never from how wide
      the app is, about a 180th of the video, two minutes for four hours,
      its start and its length, so the app's own half hour of a four hour
      episode is 30:00 rather than an even eighth of it, 30:02, which
      drifted a few seconds off the ruler's lines with every search, and
      the window is the same whoever places it. The last window of
      the episode takes in a scrap shorter than a step rather than leaving
      it behind. A handle
      stops where the window would hold too few clips, room for the
      clips typed into Target at the Shortest length or for one, or more
      than the model reads at once, and the marks flash twice in the
      colour of a warning as it runs in, so a hand that keeps pulling
      knows it is the limit and not the app that stopped. The triangles'
      titles say both limits in words. Under the pointer the whole mark lights up, a bar shows
      the hand that grabs and a triangle the arrows left and right. The
      triangles lie over the playhead, which a search leaves on the
      window's start, and the bars under it. The title of Search and the
      suggested Target follow the hand. While its clips are found the
      mark turns into the window, drawn over the track, and back into
      the mark when the search is done, on the window after it, or when
      it is stopped, on the window Continue carries on. Only one of the two is ever
      drawn. The user found a window at rest a leftover that got in the way:
      after a search of the whole of a short episode it lay over all of
      it and hid every clip just found, and an outline with handles read
      as the same window. A clip is removed from its row in the list.
    - While clips are being found for it, the window breathes and the
      motes of work in hand, the ones every control sheds, rise through
      it, which is the track saying work is in hand. Nothing else on the
      range picker moves: how far the search has come, the transcribing
      and the finding, is on its cards in the clip list. A press on the
      window is a press on the track.
    - A mark for every clip runs across the middle of the track, green once
      rendered, and the chosen clip is a frame round the wash, the way the
      clip timeline draws it. It keeps its mark's colour, green once
      rendered, where the frame on the clip timeline stays the app's
      colour. Click a mark to select that clip.
    - A press anywhere else takes hold of the playhead, see above.
- **Nothing sits under the range picker.** The line that parts the workspace
  from the clip up close runs right below it, and the workspace is exactly as
  tall as the video preview and the range picker need. If the transcript has
  not heard all of the window yet, a search has what is missing heard first
  and then finds its clips by itself.
- **One mark explains one thing, where that thing is.** The video preview,
  the range picker and the clip timeline each carry their own info mark in
  their top right corner, and a mark only appears while the pointer is on
  the area it belongs to. The same goes for the marks beside **New clips**,
  **Captions** and the head of the clip list. No mark explains two areas,
  and nothing floats at the end of a row of its own.
- **One row under the clip up close**, so the range picker and the waveform
  stand together with nothing between them: play, loop and the crosshair
  that goes to the playhead, with **L** for loop the way **T** is the
  thumbnail's, as the three marks anyone knows. Like play, which shows
  pause while it plays, the loop shows itself crossed out while it is on,
  which is what a click does then. Loop switched on or off
  while the clip plays changes nothing that plays: the loop only says
  where the play ends. The play works out the next time through before
  the clip's end, and when the loop goes off it keeps it but stops at
  the end, the picture there and every stretch of sound on the sound
  card there, in the silence the clip fades out to. When the loop comes
  back on, the same stretches play on. Started again from the playhead
  for each press, the picture and the sound stopped for a moment and the
  sound clicked, and kept going without a new end, the play stood at the
  clip's end while the sound of its start played on for seconds. The user
  heard both. Then the
  playhead's time, in a field as tall as the buttons with a field's border:
  where the frame the playhead stands in starts, to the millisecond, so it
  steps a frame at a time and follows the hand as the playhead is dragged
  and the picture as it plays, `playheadClock` in `lib/playhead.ts`. With
  hours for a video of an hour or more, `1:05:30.417`, and without for a
  shorter one, `05:30.417`, so the field is as wide at the start of the
  video as at its end. The selected clip's title and numbers stood there
  before, and they were what its card in the clip list already says, so
  the card says them alone: where the clip starts, how long it comes out
  and in how many pieces, `1:05:30, 28 s, 1 piece`, following the hand
  while an edge or a cut is dragged. On the
  right **Render** and, once rendered, **Show in folder**. Rendered means the
  clip was rendered, as its clip set noted when the short was written, so
  the green dot, the green mark and Render again stay after the short is
  uploaded and removed from its folder. Show in folder shows
  the short where it went, in the folder **Shorts** named at the time,
  and only while it is still there: a short removed or written over by
  hand is no longer the clip's short, and a file of the same name that
  another episode put there is not this clip's. A short there is the one file outside the episode's work folder
  the app shows or opens, because a clip of the episode made it.
  Above that row, the clip up close:
    - The arrow keys step the playhead one frame of the episode, and one
      word with shift, wherever the keyboard is as long as it is not in a
      field or on an edge of the clip. **A word, because a word is what the
      picture is showing:** the caption lights up the word being spoken, so
      shift and an arrow walk that light one word on. A second was what
      they took before, and a second is nothing in particular. It lands in
      the middle of a word as often as not, it walks four words at a time
      where someone speaks quickly and none at all across a pause.
      While the episode plays on the video, they skip 5 seconds and stay
      on the video, cuts and all, see the place of the playhead above. Found by the user, who skipped ahead through a dimmed clip and
      had it light up.
      - **It walks the words the caption lights up, not the words the
        transcript holds.** They are not the same list. A correction that
        reads as two words is two words in the caption and one in the
        transcript, so a word added by hand stood in no list the timeline
        had and the keys stepped straight past it. A word a cut takes out
        is the other way round, in the transcript and never in the caption,
        and landing on one lit nothing. And a plan keeps the moments it was
        made with, so a transcript read again since can put the same word a
        quarter of a second elsewhere. Reading the caption makes all three
        right at once, and keeps them right, because whatever lights up is
        what these keys walk.
      - **From a cut they go to the caption's next word, or its last**,
        never onto a word the cut took out. A cut takes words out of the
        short on purpose, so they are not in the video preview and there
        is nothing to step to, as the user put it.
      - **Which word to go to is decided by the word the playhead is in,
        never by how far it is from one.** The playhead is not where it was
        put: the picture answers with the frame it is showing, which can be
        later than where the playhead was sent. Measuring a distance then
        found the word the playhead was already on and sent it to the same
        place again, so the key did nothing at all and nothing but the
        mouse got out of it.
      - The playhead lands a frame inside a word, never on its edge. A
        boundary is exactly where the question "is this word being spoken"
        has no steady answer: the caption runs on the clip's clock and the
        playhead on the episode's, and the frame the picture settles on is
        a third answer again. On the edge, two words in every five lit
        nothing at all.
      - **Past the last word of a clip they carry on into the one beside
        it**, the left arrow from the first word of a clip landing on the
        last word of the one before it and the right arrow the other way
        round. A clip's words arrive with its captions, so the clip is
        chosen first and the landing waits for them. **With loop on, the
        clip comes round instead**, the way a play of it does: past its
        last word is its first word, and before its first its last, and the
        clip stays chosen.
      - **Outside a clip, Shift and an arrow skip 5 seconds**, the way
        the arrows do in a video on YouTube, over what was heard and what
        was not alike. There is no caption there, so nothing on screen to
        step through, and what a hand wants there is to get on. They
        walked the words heard, and stopped dead where the transcript
        ended, in the middle of the video, found by the user. The same while the
        episode plays on the video.
      - **Which list is walked is decided a whole frame either side of the
        clip**, for the same reason the crop frame is. Read exactly, a
        playhead just put at a clip's start is outside it, so the keys
        walked the transcript instead and the first press after picking a
        clip landed wherever the word before the clip happened to be.
    - **Each number key puts the playhead that many tenths into the
      clip**, the way the number keys do in a video on YouTube: 0 at the
      clip's start, 5 half way and 9 at 90 %, playing or paused, and the
      play goes on from there.
      There is no key for the end, which is one click on the end edge. The
      share is of the clip as it plays, its cuts taken out, so it is the
      share of the short and never lands in a cut. The jump is about the
      clip, so a playhead on the video comes onto it, the way picking the
      clip does. With no clip chosen, or a field being typed in, the keys
      do nothing here, so a 5 typed in a word stays a 5. Top row and number
      pad alike, read from the key's own name, and with shift too, which a
      French or Belgian keyboard needs for its digits, `percentKey` in
      `Episode.svelte`, which asks the engine where the share lands,
      `engine.ShareTime`, the way every rule about a video is the engine's.
    - Drag an edge to trim. The edge lands on the frame, the same as the
      edge of a cut, and shift puts it on the nearest word instead, the way
      the render cuts a clip the engine proposes, and then on the frame
      nearest that, where the render cuts it. Shift and not alt,
      because it is the key the user reached for first. It used to snap to words
      always, which left no way to take a breath off the end of a clip or
      keep the first frame of a gesture before the first word.
      A clip is as long as the hand makes it, only the video's own end
      stops it. It stopped at ten minutes, and the user could not make a clip
      any longer.
    - **A double-click on an edge puts it back where the clip was found**,
      the way a double-click on a caption's edge puts that back where its
      words put it. The user asked for the two to be the same. The clip keeps
      where its edges were in the plan, `found`, written by `editPieces` in
      `engine/edit.go` the first time anything changes its pieces and never
      after, so a clip never changed needs none and is where it was found.
      A clip changed before this was written keeps the edges it had at its
      first change after it. The edge's title says when it was moved by
      hand, and the double-click is a trim to the edge it was found with, so
      Undo takes it back like any other trim. It lands there exactly: a
      search puts every edge on a frame as the clip enters the plan, so
      where the clip was found is a frame's start, and the frame nearest
      the hand is that one. A search used to leave its edges between
      frames, and the end went back to 24.80 where the clip had ended at
      24.72. What the trim had taken away comes back with the clip's crop,
      the same as a cut put back, see [ENGINE.md](ENGINE.md).
    - **The playhead goes with the edge.** While either edge of a clip or
      of a cut is dragged, the playhead stands on it and the video preview
      shows that frame, the clip as it is being dragged, with its captions.
      On frames it is the clip's first frame, or its last, a frame before
      the end. A cut's left edge ends the piece before it, the way the
      clip's end ends the clip, so the playhead stands in that piece's last
      frame, and a cut's right edge starts the piece after it, the way the
      clip's start does, so it stands on that piece's first frame. One rule
      in the engine answers for all four, `edgePlayhead` in
      `engine/shape.go`. A cut's edges used to leave the playhead where it
      was, found by the user, so the frame beside a cut could not be seen while
      it was placed.
      With shift it is the same frame, in line with the edge wherever the
      edge lands on the words. It used to stand inside the word the edge
      snapped to, a pause away from the edge, so that word was the one lit,
      and the user saw it leave the edge: a cut's left edge dragged on past the
      last word took the playhead over the cut into the caption before it.
      The edge is put on its frame first, the way the pieces are when the
      gesture lands, so the playhead is never half a frame off the edge
      drawn. After letting go the playhead stays where it was.
      While the clip plays the playhead does not go with the edge, it
      plays on, see the playhead above.
    - **One press for the whole clip timeline.** Every press on it, on
      the track, the playhead, an edge of the clip or of a cut, a
      thumbnail, a keyframe, a caption or a caption's edge, goes through
      one handler, `press` in `ClipTimeline.svelte`, and is handled the
      same way: the playhead goes where the thing pressed says at once, a
      double-click is told from the two presses, a drag starts after two
      pixels and is measured from the press, so a press beside a line does
      not make it jump, and letting go saves. What is pressed only says
      where the playhead goes, what its drag and its double-click do. Each
      kind of thing used to have a handler of its own, and they drifted:
      the track moved the playhead on the press, an edge only once the
      engine answered, a caption's edge only when the hand let go, and
      the user asked why a click did something different on every kind of
      thing. An edge's playhead is the frame it opens or the last frame
      before it closes, the same rule `edgePlayhead` in `engine/shape.go`
      has for the drag, worked out where it is pressed rather than asked
      for.
    - **What a press takes is the nearest thing of the first kind under
      it**, in a fixed order: a thumbnail or a keyframe, a clip edge, a
      cut's edge, a caption's edge, a caption, and only then the playhead
      and the track. What is drawn on top only decides what is seen. The
      playhead stands on an edge it was dragged with, and a press there
      took hold of the playhead instead, found by the user. A mark comes first
      because it is small and sits on the clip's rules, often on its first
      frame, where an edge reaches over it and would leave it with no way
      to be taken hold of.
    - **An edge can be taken again at once.** The edges stay while the
      last drag is saved. The same edge taken again goes with the hand
      from where it was let go before that save is back, and the two are
      saved in the order they were let go. Another edge waits for the
      save and goes on from the clip as saved, because the engine answers
      a gesture against the clip as saved. The edges used to go for as
      long as the save took, so pressing an edge again straight after
      letting go moved the playhead instead, found by the user. And the same
      edge used to wait too, standing still under the hand on a busy
      machine (2.259).
    - **The last press owns the playhead.** Every press takes it, and an
      answer the engine gives for an earlier one no longer moves it, so a
      click on an edge followed at once by a click on the track leaves the
      playhead where the track was clicked.
    - **Shift goes the way of the hand.** An edge dragged with shift goes
      to a word only in the direction the hand goes, and stays where it
      is until the stop nearest the hand lies ahead of where the edge
      stood, `toward` in `engine/shape.go`. The nearest word could be behind it,
      and the user saw a cut's left edge dragged right jump left first.
    - **Shift stops at the words that light up.** An edge dragged with
      shift lands on the words the way the clip's captions split them, so
      the halves of a hyphenated word, or a correction that reads as two
      words, are two stops, the same words the arrow keys walk.
    - **Shift stops where a caption goes, too.** A caption stays up a
      little after its last word, and its block on the clip timeline is
      that long. The end of a clip and the left edge of a cut dragged with
      shift stop at the end of the block before they go on to the word,
      when it lies in the pause after it. They used to know only the word,
      so the edge went past the end of the block into it and the block
      shrank under it, and the block looked longer than the words it
      stood for.
    - **The engine answers for every drag.** The timeline sends what the
      hand is doing, `Shape`, and draws what comes back: the pieces, the
      captions and where the playhead goes. Letting go saves the same
      gesture, `Reshape`, so what was drawn is what is saved. The timeline
      keeps no rules about where an edge lands, see
      [WORDS.md](WORDS.md).
    - **The clip edge is over the caption handles.** The first caption is
      on screen from the clip's first frame, so its handle stood on the
      clip's start edge, and a hand that reached for the clip in the band
      of the captions moved the caption instead.
    - **The captions follow the drag.** While an edge of the clip or of a
      cut is dragged, the caption blocks are drawn for the clip as the hand
      has it: a word the edge reaches gets its caption under the hand, and
      a word it leaves loses it. The engine makes them with the answer to
      the gesture, and saves nothing until the hand lets go. They used to wait for the hand to let go, so a drag showed
      the old captions over the new clip. After letting go they stay until
      the saved clip's captions come back, which are the same, so nothing
      jumps. For one frame they did not: the answer let go as soon as the
      clip came back, and the captions as they were stood past the clip
      frame by the length of the drag. Letting go first waits for the engine's answer to where the
      hand let go, so on a busy machine, where the answers come late, the
      playhead still ends on the edge and not where an earlier answer put
      it, see plan row 2.237.
    - Click an edge to put the playhead exactly on it, which is how a clip
      is started over. While it plays, a click on an edge does nothing to
      the play.
    - **Nothing on the playhead but the playhead.** It carried a magnifier
      that opened a pill of the words around it, which was where a word was
      corrected. Words are corrected in the caption box over the picture
      now, where a short will show them, and a magnifier that could only
      read was a second place to look at the same words. So it came out,
      and the track is the waveform and the playhead and nothing else.
    - **The clip is one thing, holes and all.** One frame in the accent,
      with its corners just rounded, runs round it from its first piece to
      its last, whatever is cut out in between, so a clip with a cut in it
      reads as one clip and not as two standing in a row. It is drawn over
      the time lines, the cuts and the captions, so nothing crosses it. An
      edge of it widens under the pointer and while it is dragged. The accent wash inside the rules says
      which parts are kept. A part the clip leaves out, usually dead
      air the engine found, is the track's own background with an accent
      line at each end, the way an editor marks the place two shots were
      joined: what is not in the clip looks like everything else that is
      not in the clip. Playing jumps it, and the render does too.
    - **The cuts can be changed.** Each one carries a handle on either edge,
      in the accent's lighter shade so it is not taken for the clip's own
      edge. Dragging a handle moves that edge of the cut, and a double-click
      on the block or on either handle removes the cut, so the part plays
      again.
    - **A double-click in the clip cuts a part out** where it lands, forty
      pixels wide, which is wide enough to see and to take hold of by either
      edge and drag to size. Outside the clip a double-click does nothing,
      and nothing else on the track makes a cut. Shift and a drag used to
      draw one, and a double-click in the place a cut had just been removed
      took it out again: the user found neither, and the second made a double-
      click in the clip cut something only sometimes. Shift means words and
      clips everywhere else in the app, so a drag with it held moves the
      playhead like any other drag.
      Forty pixels and not a quarter of a second, because what has to stay
      the same is what the hand sees: the timeline goes from a whole four
      hour episode down to a second across, and a width in seconds is
      wrong at both ends of a range that wide. Measured at the zoom the
      timeline opens at and again with a second across the track, a quarter
      of a second came out as 9 pixels and then as 187, narrower than one
      of the two 12 pixel edge handles and then a quarter of the track.
      Forty pixels comes out as 40 and 47, the 47 being the frame rounding:
      a cut is a whole number of frames wide, rounded up, so it is never
      too short for the engine to take. The view never moves: a gesture
      that cuts and zooms at the same time is a gesture nobody can aim.
    - **Moving one edge never moves the other**, of a cut or of the clip.
      A drag of a cut's edge says which edge it moves, `Edge` "from" or
      "to" in a `move` gesture, and the engine puts only that edge on a
      word with shift, and stops it at the other rather than pushing the
      other along. Shift on the right edge of a cut used to put the left
      one on a word as well. A click on an edge of a cut that does not
      drag puts the playhead on it, the way a click on an edge of the clip
      does.
    - **A caption that a cut takes the first word of** appears where the
      cut ends, when that word ran straight on into the rest of it. It
      used to wait for its next word, so a cut's right edge moved a frame
      further into a short first word made the caption jump past the
      pause after it, though it had been on screen there a moment before.
    - **A caption is drawn only where the clip is.** Its block lies over
      the parts the clip keeps and never over a cut, in as many pieces as
      it takes. Where a caption goes at a cut, its end is the end of the
      piece before, `EpisodeEnd` in `engine/lines.go`, which places each
      caption in the episode, `CaptionView.From` and `To`: a moment
      at a cut is both the end of the piece before and the start of the
      one after, and an end taken as the start of the next piece drew the
      caption across the whole cut. The user saw it moving the left edge of a
      cut into a caption, and with shift on a cut's edge, where the next
      caption begins right where the cut ends. A block has no padding, so
      one a few pixels long is a few pixels long and does not reach into
      a cut.
    - **A double-click is told from the two presses**, not from the
      browser's dblclick. The first press moves the playhead under the
      pointer, so the second lands on the playhead's line or on a cut's
      handle, and a dblclick goes to whatever the second landed on. Over
      the line it went nowhere, which is why a double-click in the clip did
      nothing while one on a cut's handle did. Two presses within half a
      second and six pixels of each other are a double-click wherever the
      second lands.
    - **A cut lands on the frame.** The edges stay where the hand put them,
      rounded to a whole frame of the episode and no further, because a
      double-click and a drag both say where exactly and moving the edges
      somewhere else is not what was asked. A cut made this way may stop
      inside a word, which is the point of it.
    - **Shift lands on whole words instead.** Holding shift while dragging a
      handle of a cut puts the edges where the render would cut them, so a
      cut dragged over a pause takes the whole pause and a cut dragged over
      speech takes whole words, and it can never stop half way through a
      word. That is the right thing when a whole phrase is to go and the
      wrong thing when a breath is: a drag of a few pixels in a silence came
      out as the whole silence, which is why this is the modifier and not
      the default. The key is read while the hand moves rather than when it
      goes down, so letting go of it part way through goes back to frames
      and the block says so before the drag ends.
    - Nothing is written over the waveform. The captions are in the video
      preview as they are spoken, and that is the one place they are
      written out, so the waveform has the whole track to itself.
    - The waveform is drawn the way an editor draws one: one column of the
      screen per column of the picture, each a whole pixel wide. Nothing is
      ever drawn between two pixels, so it keeps the same weight at every
      zoom instead of brightening and dimming as it is pinched.
    - **Zoomed out a column is the loudest reading in it**, because a peak
      that was averaged away is a peak nobody can see. **Zoomed in past the
      measurement the outline runs between the readings.** Loudness is
      read every hundredth of a second and no finer, so a second of it on
      a retina screen is a hundred readings across eight hundred pixels:
      squared off, that is eight pixels of one height, a cliff, and eight
      more. The clip timeline holds every reading, and joins them rather
      than squaring them off. It invents no detail, it stops
      pretending each hundredth of a second was flat.
    - The times sit at the top of both tracks, in the same quiet grey, a
      step above the lines around them and below the waveform inside them.
    - Drag the playhead anywhere on the track and the video preview follows.
      A press on a clip's mark takes hold of it too, once the hand moves,
      and a click on the mark chooses its clip. On the clip timeline the
      playhead stops at the edges of the view, which stays where it is
      under the hand. Dragged on the range picker, the playhead stands in
      the middle of the clip timeline, which goes along with it over the
      whole video. The view centres the line, on the start of the frame the
      playhead is in, so it stays in the middle as the hand moves inside a
      frame.
    - Time labels along the top say where in the episode the timeline is,
      which is what a swipe needs in order to mean anything. They are at the
      top and in the same colour as the ones on the range picker: two tracks
      that both say where you are say it in the same place. A ruler is two
      layers and has to be: the line goes behind what is drawn on the
      track, so a minute falling on the edge of the window on the range
      picker never paints over its border, and the time goes in front of
      everything, because a time nothing can read is worse than no time at
      all. The time is not written inside its line, because an element with
      a z-index makes a stacking context and would hold its own time down
      there with it.
    - The range picker puts a time at every step there is room for, from
      how wide the widest time really is: a time stands 4 pixels right of
      its line and 4 pixels clear of the next, and one that would run into
      the end of the range picker is left out, see `lib/ruler.ts`. It was a
      guess, 72 pixels a time, and a range picker 370 pixels wide drew one
      time every five minutes on a six minute episode, where a time every
      minute fits. Its finest step was a minute, so an episode shorter
      than that had no line on it at all. Steps of seconds join in where
      they draw no more than eight lines, so a fifteen second episode has
      a line every two seconds and one of a few minutes keeps its line a
      minute. The clip timeline keeps its sparser ruler, a time for
      every 96 pixels: the same rule there drew a line over the waveform
      every second, and the user preferred it as it was.
    - Everything on the range picker, the marks, the window, the playhead
      and the lines, and the captions over the video preview are placed
      by the stylesheet, in shares of the track's width and the picture's
      height, `round(share * 100cqw, 1px)` and `calc(share * 100cqh)`, so
      they move in the same layout pass as what they stand on while the
      app is resized. They were placed from a width a ResizeObserver read.
    - **Two fingers move along the episode**, the way an editing timeline
      works: a swipe left or right travels through the episode, and a pinch
      zooms around the pointer, down to two seconds across the track and out
      to the whole episode. Both are heard anywhere over the clip timeline,
      the playhead included: a click puts the playhead under
      the hand, and a swipe from there goes on, 2.230. **Both ends are walls.** A pinch that can go no
      closer does nothing at all, rather than carrying on and sliding the
      view sideways. A view moved by hand stays where it was put,
      wherever the paused playhead goes. **While it plays, the view keeps
      the playhead in sight**, the way Premiere and Resolve do by default:
      when the playhead reaches the last twentieth of the view, the view
      turns a page and the playhead stands a twentieth in, the same
      distance from the other side, so nearly the whole view is ahead of
      it. A quarter in, tried first, left the user too little to look ahead to. It turns rather than slides, so
      the waveform holds still to be read between turns, and the view
      turned is held, like a move by hand, until the crosshair or the clip
      takes it back. **Once the hand takes hold of an edge, a cut or a
      caption while it plays, that play turns no page**, even after the
      hand lets go, so a page never turns under a drag and moves the edge
      with it. A new play turns pages again. **A swipe or a pinch while
      it plays that leaves the playhead out of the view leaves the view
      where the hand put it**: the play turns pages again once its
      playhead is in the view, when it walks into a view swiped ahead of
      it, after the crosshair, or in a new play. A swipe was turned
      straight back to the playhead. **The keys keep it in sight the same way:** an arrow,
      or Shift and an arrow, that lands in the last twentieth of the view
      the way it goes, or out of the view, turns the page there, to the
      left as to the right. A skip of 5 s left the view behind.
      **Only the hand zooms the clip timeline**, once a clip chosen or
      made is fitted. An edge that moves past the side of the view, by a
      drag or an undo, scrolls the view so the edge stands a tenth in, at
      the zoom it has, the way an editor's timeline scrolls with a trim.
      It zoomed out to the whole clip instead, and a clip dragged long
      then stood at a zoom where its caption blocks were too narrow to be
      drawn, and they all went, the user's report of 10 November. A clip made
      with I or O is fitted once, at the press, and keeps that zoom as
      it comes and once it is written: its edges slide to where they
      belong, and an edge that lands outside the view scrolls it the same
      way. Fitted again as it came, the view zoomed twice and the frame
      jumped. The crosshair in the row under the track
      goes to the playhead and puts it in the middle. Clicking a clip in
      the list, the one that is already selected included, puts that clip
      back in view. A double-click on the track never did: one was meant
      to, and it went nowhere for the reason above. Its info bubble says
      only what the track itself does, a line each, and leaves the row
      under it to its own titles. The words of the whole episode are
      read once and kept, so swiping does not wait for a file to be
      read again.
    - **The waveform is there in the frame the hand moves it.** The
      clip timeline holds the whole loudness of the video, every reading
      and the loudest of every two, four, eight and so on for zooming
      out, a byte each, and draws every view from it, so a swipe or a
      pinch asks the Go side for nothing, however fast it goes,
      `/frames/levels` in `cmd/framefairy-app/media.go` and
      `frontend/src/lib/loudness.ts`. It reads the loudness again, whole,
      when the stamp `loudness` in the video's state changes.
      It asked the Go side for each view and drew empty track until the
      answer came, the user's report of 17 November. See
      [the decision record](decisions/2026-11-18-the-window-holds-the-loudness.md).
    - **A click on a part not measured yet is measured at once.** Every
      move of the view is a look, `/frames/levels/look`, the way the video
      preview looks for a frame. Go answers it from memory with the
      readings of the view the clip timeline does not hold, or the moment
      the measuring brings them, while several ffmpeg measure the rest of
      the video side by side. The waveform of a click on a part not
      measured waited 300 to 430 ms for the disk, a notice and a read of
      the whole loudness, the user's report of 21 November. See
      [the decision record](decisions/2026-11-21-the-waveform-keeps-up-with-the-hand.md).
    - **Every clip is on it, not only the chosen one.** The other clips
      are the same marks the range picker draws, across the middle of the
      track where the captions run, in the app's colour and green once
      rendered, one style in `app.css` for both tracks. Each is the same
      share of its track's height, 16%, so the mark on the range picker is
      half as tall, as the range picker is, in solid colour with a soft
      shadow on all four sides. The waveform's grey and the app's colour are
      about as bright as each other, and such an edge seems to shimmer. The
      shadow gives it a step in brightness. A click on one chooses it. The
      chosen clip has no mark, because its frame already shows it. Clips
      may lie over each other, and on the clip timeline another clip's
      mark gives way inside the chosen clip's frame, where its captions
      are worked on. Drawn over them it hid them, and the caption being
      shown, in the app's colour, could not be told from a mark in the
      same colour. On the
      range picker the chosen clip is drawn the way it is up close, a
      frame round the wash, nearly three times as tall as the rest. Zoomed out, the
      track is the episode with all its clips, the way an editor's
      timeline shows every clip on it.
    - **A frame lies on the border of its track.** The chosen clip's frame
      on the clip timeline, and the window on the range picker, at rest
      and while it is searched, lie over the track's top and bottom border
      rather than just inside or just outside it, so no grey line runs
      beside them. Found by the user.
    - **Captions too narrow to see join their neighbour.** A caption
      block keeps its height and its line at every zoom, and only its
      width follows the zoom. A block narrower than it is tall, 16 pixels,
      has no room for its line and would vanish, so it joins the block
      nearest to it, on whichever side the gap is smaller, until every
      block is wide enough. Zoomed out, the lane shows phrases, and zoomed
      in, every caption is a block again. A click on a joined block puts
      the playhead where its first caption appears and picks nothing, so
      delete removes a caption only where it is a block of its own. A
      joined block has the edges of its first and last caption, and the
      caption whose edge is being dragged joins nothing while it is. The
      lane was hidden whole once the middle caption was narrower, and a
      clip zoomed out to stood bare, the user's report of 10 November. They
      picked joined blocks from five mockups.
- **The waveform comes first.** The moment an episode is added, the app
  measures its loudness on its own, without the speech model: the audio
  decoded and a reading every 10 ms, the same readings the transcription
  takes. Audio decodes at a few hundred times real time, so an hour is
  measured in seconds, and the waveform fills in as it goes, first where
  the clip timeline looks. Every time the clip timeline's view moves,
  a swipe's every step too, it says what it shows, `Look`, and the
  measuring goes there next. Once a video is measured a look reads
  nothing from the disk, so it costs Go a map write: a
  playhead put near the end of a four hour episode has its waveform
  within a second rather than after everything before it. The clip
  timeline reads the loudness again, whole, each time the video's state
  says it changed. An episode added before this was there is measured the first time
  it is opened. It is not a job: nobody starts it or waits for it. At most two episodes are measured at a time.
- **Before the first transcription** there are no words. That is where
  every episode starts, so the captions band simply waits. The words
  appear as the transcript grows past them, without anything being
  clicked. Nothing about this is an error, and nothing about it is logged
  as one.
- **The timeline is always there.** With no clip selected it shows the
  minute around the playhead and follows it as the episode plays, so there
  is always something saying where you are. It never shows more than the
  episode, so a shorter episode fills it, all of it. Trimming needs a clip, so it
  appears once one is selected, and so does the caption box a word is
  corrected in.

Every change is saved at once. There is no save button. A changed clip gets
new captions on its next render.

Two files that would share a work folder cannot both be in the library.
Everything about an episode lives in a folder named after it without its
extension, so `ep.mp4` and `ep.mov` side by side would share a transcript,
clip sets and rendered names. The second one is left out and the reason
says which two.

A file whose picture ffmpeg cannot decode is taken out again, with
ffmpeg's reason. A video dropped or picked goes into the list and opens
at once, and its picture is checked behind that, `checkAdded` in
`library.go`: the episode's decoder is asked for its first frame, and the
decoder that answers is the one the video preview reads from, so asking
costs no start later. Asked first, the probe and the first frame kept
the workspace from opening for 0.3 to 1.4 s on a Mac. A file
with no picture leaves the list and the workspace again, the folder its
add made goes with it, and a toast says why. A new video's transcription
starts once its picture is known to be there.
A file with no picture,
and one that is no video at all, said nothing at Add before and failed in
the video preview after.

### Searching what was said

The transcript button in the head of the clip column, left of
**Search**, a speech bubble with quotes in it, the mark Apple Podcasts
puts on the button that opens an episode's transcript, searches
everything the video says, as far as it has been heard.
Search finds clips with the model. This finds a moment yourself: a line
found is a place in the video, and I and O make a clip there.

- **The field takes the head's place.** A click on the transcript button
  swaps the whole head, Clips, the count, the info mark and Search, for a
  search field at the same height, with the keyboard in it. It says
  Search transcript in a grey darker than a label, because the browser's
  lighter grey read like something already typed, found by the user. The cross in
  the field gives the head and the clip cards back. There is no
  shortcut to open it, because the app has no ⌘ shortcuts.
- **A card for every caption, and for every sentence between.** While
  the field is open, the column shows what was said as cards, each with
  its time at the head and its words under it, `engine.SaidCards`. A
  clip's cards are its captions, one card a caption, so a block in the
  video preview, a block on the clip timeline and a card here are one
  thing in three places, found by the user. A card reads what its caption
  shows, a word corrected in the caption box among it. Two clips over
  each other each have their cards of the same words. What no clip keeps
  is in sentences, the engine's, `engine.Sentences`, the lines the model
  reads grouped the way the stories recipe groups them. A long sentence
  is more than one card: a card ends at a line once it runs 8 seconds,
  and never runs more than 12. Cards of twenty seconds and more were too
  much to read as one place, found by the user. A sentence card is also cut at
  every edge of what a clip keeps, so it never holds a word a clip shows.
  The cards are asked for again whenever Go's stamp of them in the video's
  state changes, `VideoState.Cards` from `Episode.SaidStamp`: the
  transcript heard more, a clip set was written, by a hand or from outside
  the app, or the look of its captions changed. While the field is closed
  nothing is read. The window once decided this itself from the clips it
  held, and missed a word corrected in a clip set outside the app.
  The engine lays out again only the captions of a clip set that changed,
  see `PlanSummary.Said`.
- **The clips stand out.** A card of a clip wears the chosen clip's
  accent edge, the clip's name next to its time and its words a step
  below white. The edge is one and the same in both lists, `.clip-edge`
  in `app.css`: a bar 4 px wide down the card's left side, which the
  card's rounded corners cut off straight. In the transcript it curved
  round the corners and was a pixel narrower, found by the user. Every other card is in the grey of a label, and the words
  that answer what is typed are white in every card, so they stand out.
- **Word for word first, then with a slip.** With nothing typed, every
  card is there. Typing keeps the cards that hold what was typed. Only
  where no card holds it, the cards where every word typed is a word of
  the card typed with a slip, a letter too many, too few, wrong or two
  swapped. A word of up to seven letters may
  have one slip and a longer one two, two letters none, and from five
  letters on it may be the start of a longer word. So arrm finds Arm and
  genomen finds genommen. The font list's way of finding a name, by its
  letters in order with gaps, found Verteidigungsministers for ernste in
  a transcript, found by the user. The words that answer are bold. Go answers
  what is typed, `engine.SaidSearch` through `SearchSaid`, over the cards
  the video's Episode keeps ready until they change, and the window shows
  the cards it is told. Each answer stays until the next, so the list never
  empties between two letters. What is typed
  is read from the top of the list, wherever the hand had scrolled it.
  The field says in grey, before its cross, how many cards match, the
  number fading in anew as it changes. Where nothing matches, the list
  says No matches.
- **A card is a place.** A click puts the playhead on its words, and a
  card of a clip makes that clip the one worked on, with the list left
  where it is. The other way round, the playhead put anywhere else, on
  the clip timeline, the range picker or a caption block, brings the card
  it is in into view, or the next card where nothing is said. A part not
  transcribed yet is a place too, so the playhead in one brings its
  dashed card, not the next words heard after it. The card of the
  playhead is marked in the grey the chosen clip wears in the clip list.
  The list follows a video that plays the way the clip timeline does, by
  turning the page: while the card of the playhead is in view the list
  stands still, and once the card is out of view, or going out of it at
  the foot, it comes to the top, found by the user. In a pause between two
  captions of a clip the caption before stays the card until the next
  begins. Only the playhead moving moves the list, so the hand can
  scroll it while the video stands. The playhead put again in the card
  it stands in, and playing, bring the card back into view, wherever the
  hand had scrolled. Cards that come in above the ones in view, as the
  transcript grows, leave the ones in view where they stand: WebKit
  keeps no anchor of its own, so the card of the playhead was pushed out
  at the foot and nothing brought it back.
  A search let go of, by Escape or by taking the words away, goes back to
  the card of the playhead, the one it stood at before or the one clicked
  in the search, never to the top of the whole transcript. The search
  opens at the playhead, and the clip list comes back where it was when
  the search closes, the chosen clip in view: the two take turns in one
  scrolled column, and each came back where the other had been.
- **The space bar still plays.** With nothing typed in the field, the
  space bar plays and stops and the field lets go of the keyboard,
  because a space at the start of nothing is no search, found by the user.
  Stopping gives the field the keyboard back, so what is typed next is a
  search again, unless the keyboard or the hand went somewhere else
  while it played.
- **Shift and the arrows up and down walk the cards.** While the
  transcript is in the column, they walk its cards the way they walk the
  clip list when that is shown, from the field too. The playhead goes
  onto each card. A card walked to out of view turns the page, the way
  playing does: walked down, it comes to the top, and walked up, to the
  foot, so the page before is shown. A clip walked to in the clip list
  turns the page the same way. Both were brought just into view, and
  then went on standing at the foot as the walk went down, found by
  the user. The answers to what is
  typed are walked from the first, down, or the last, up, and go round.
  The whole transcript is walked from the card of the playhead, a
  "Not transcribed yet" card among them, one card at a step either way.
  Where a card runs on a little into the part after it, the playhead put
  at the start of that part is in the part, not in the card, so a step
  down no longer stands still at the card before it and a step up no
  longer goes past it, found by the user. A card clicked or walked to is the
  card of the playhead for as long as the playhead is in it, so a card
  that begins just before a part, a word heard at its edge, lights
  itself when it is clicked and not the part, found by the user. A search
  walked and then let go of, by Escape, by taking the words away or by
  its cross, puts the playhead and the chosen clip back where they stood
  before the first step, the way a search through a document goes back
  to where it began, found by the user. Enter at a card walked to stays there,
  and so does a card clicked or the playhead moved off the card walked
  to, because then the person went where they meant to go. A card
  clicked puts the playhead in the middle of the clip timeline, the way
  the crosshair does, at the zoom the clip timeline has, so the place
  clicked is seen with the same room either side. It stood wherever the
  clip timeline happened to show it, found by the user.
- **Shift and a click pick cards, and Copy copies their words.** The
  way files are picked in Finder, Shift and a click pick every card
  from the card of the playhead to the one clicked, in the grey the card
  of the playhead wears, and the playhead stays. Among the answers
  to a search, where no card need be current, the first Shift and click
  picks the card clicked and the next picks on from it. Another Shift
  and click moves the far end. A click without Shift, or another search,
  picks none again. Copy in the Edit menu, ⌘C, puts the words of the
  cards picked on the clipboard as one running text, card by card as
  they stand, or the words of the card of the playhead when none is
  picked, without times or clip names. Copy is the system's own, and the
  list answers the web view's copy event with the words, and its
  beforecopy, which is how WebKit asks whether to offer Copy at all,
  `lib/copy.ts`. Words chosen in a field or on the page are left to the
  web view, so Copy copies them as everywhere. The app never reads the
  clipboard by itself, see What is never signed in
  [UPDATES.md](UPDATES.md).
- **A press elsewhere closes a list.** A list open, the font list among
  them, closes the moment anything else in the app is pressed, and the
  keyboard goes to what was pressed, the way a menu on the Mac goes. The
  font list open and the transcript button pressed left both open, with
  the keyboard in the font list's field, found by the user. See `Pick.svelte`.
- **A failed read is said.** Cards that could not be read leave a line in
  the list, The transcript could not be read, with the reason under the
  pointer, until the next read works.
- **One light.** Whatever is lit is lit one way, whether the hand is on
  it or the keys brought it there. A card under the hand takes the grey
  of the card the keys are on, in the transcript and in the clip list,
  and the clip chosen is lit on the range picker and the clip timeline
  the way the hand on its card lights it. The hand lit a card a step
  less than the keys did, and the keys lit a clip's mark and frame a
  step less than the hand did, found by the user.
- **One clip in every place.** The hand on a card a clip keeps lights
  that clip on the range picker and the clip timeline, the way the hand
  on its clip card does. In the list only the card under the hand is
  lit, never every card of its clip with it. The space between two cards
  belongs to them, half to the card above and half to the card below, so
  the hand going from one card of a clip to the next never leaves the
  clip dark for a moment, a flicker found by the user. A clip chosen on the range picker or the clip timeline leaves
  its first card where it is when it is in view, and otherwise puts it at
  the top of the list, where the first card stands, and choosing it
  again does it again. The cards in view and a column either side are
  built at once, and some twenty columns either side while the app is
  idle and the list is not being scrolled, so opening the list and typing build only what is seen, and a
  scroll moves through cards already built, as through a list built
  whole. The room of the rest is their heights, guessed at the mean,
  to the whole pixel, until a card has been built once, see
  `lib/stack.svelte.ts`. A
  guess that is off never moves the card in view or a card turned to:
  the list keeps that card where it stands as the cards around it are
  laid out, since WebKit keeps no anchor that would. The accent
  edge is the card's button's, so the grey a card takes under the hand
  never covers it.
- **What was not transcribed is said.** With nothing typed, a part of the
  video the transcript has not reached yet is a dashed card in its place,
  "Not transcribed yet", because the search cannot look there. With
  something typed the list holds only what matches. The range picker
  draws the same part under the minutes and the window, always, not only
  while the field is open, so where a search has to transcribe first is
  seen without opening the cards. The part is lit from its
  card, and its card from it, only while the cards are open. A part is dots on nothing, a halftone grid, `--halftone`
  in `app.css`, that rises from the foot and thins out upwards, with none
  in the top third, so the minutes and their lines show through. A grey
  wash under the dots hid them, found by the user, who picked this one from a
  sheet of seven. The dots are the grey of a card's edge at a share of
  its strength, so they are quieter than the dashes and the minute
  lines, because at full strength the user found them too strong. A row and
  a column left clear round them looked cut off, found by the user. In a card
  they are whole columns and rows, centred, with at least 2 px of room
  inside the dashes on every side, because dots right on to the edge sat
  too close to the dashes, found by the user. The grid is worked out from the
  card's own size, and the card's dashes run at the same pitch over
  exactly the span of the dots, so every dash stands over a column of
  dots or beside a row. The dashes the browser
  drew went their own way round the dots, found by the user. On the range
  picker a part's left and right edges are dashed, a dash beside each row
  of its dots, so where a part not transcribed begins and ends is seen
  even where its dots thin out, the user's report of 26 October, 12.27. The
  dashes are in the dots' colour, `--halftone-ink`, with their fade, so
  each is as strong as the row beside it: in the grey of a card's edge
  they were too bright, their report of 14.22. The range picker's own border is the edge
  of a part at the start or the end of the video, and its top and foot.
  Its dots cover the whole part, to its foot and its sides, and the
  foot row stands a pixel up from the range picker's foot, where it
  looked clutched to it, found by the user. Every part shows the one grid of
  dots laid from the start of the range picker, never a grid of its own,
  so a part that is split, shrunk, stopped or carried on only has dots
  peeled away at its edges, and no dot ever moves. An edge cuts through a
  dot as it passes. Each part once laid a grid of its own, centred in it
  or laid from a moment its work picked, and each new state of a part
  laid it again, so the dots walked sideways, the user's reports of 24 and 25
  October and of 9 November. Lit, the part goes up
  a step with the grey of every lit card, which the card's dashes
  go into, the way every card's edge does, and its dots go up a step
  too, `--halftone-lit`, keeping their fade. On the range picker the
  part takes half that grey, because the whole of it was far too strong
  there, the user's report of 24 October, and the range picker's own border
  stays over the lit part. The hand on a part lights its card and the
  hand on a card lights its part, both ways round, and the keys on its
  card light the part as well, the same way. With the cards closed, the
  hand on a part on the range picker still lights it. Walked to with the keys it lit nothing on the range picker,
  found by the user. The parts give way as the work hears, from what is heard, not
  from the transcript, which is saved in pieces: a search hearing half an
  hour took the parts away in thirds, found by the user. What is heard, and
  what of the window, comes from Go in the state of the video,
  `VideoState.heard` and `WindowView.heard`, see `engine/reached.go`. While the work hears
  into a part, its dots stand still on the range picker's grid and its
  left edge wipes over them as it goes.
- **Escape steps back wherever the keyboard is**, unless the keyboard is
  in another field. The first takes back what was typed, so the whole of
  what was said is there again, and the next closes the search. The user
  scrolled the sentences, pressed Escape and nothing happened, because
  the field no longer had the keyboard.
- **The sentences are there when it opens.** They are read once the video
  opens and kept, and read again when the transcript hears more, so the
  column never stands empty for a moment after the transcript button.

### Toasts

What goes wrong with no place of its own on screen is said in a toast,
`Toasts.svelte`, with the list in `lib/toast.svelte.ts`. A file dropped
on the app that is not a video, a call to the Go side that failed for a
video with no row or card to say it in, a file Report a Problem leaves
out. Each used to be red text put wherever there was room: a banner over
the workspace that pushed it down, a line over the video preview, three
wrapped lines beside Report. The user found the workspace moved about by a
dropped screenshot.

A toast lies over the app in the top right corner, under the bar, where
macOS brings its own notes in, and moves nothing under it. Each time
something goes wrong is a toast of its own, the way macOS stacks its
notes: the newest comes in on top and pushes the others down, and each
runs its own time. One toast for each place, which a newer reason
replaced, showed the user only the last of the pictures they dropped one after
another. The same words from the same place while they show come in on
top again with their time started again, rather than twice. It is
300 px wide, one width for every toast so a stack reads as one column,
which the user found 340 px a little too wide for. A toast about a video shows while that video is on
screen and waits while another is. Its time, ten seconds, the window's
own, `newsShows` in `lib/removed.ts`, runs down from the moment it comes, in the
same fill, and stands still while the pointer is on it. Its cross takes it away at
once. It wears the red of a removed row over the dark of the app, with
no line round it. The first one waited for the pointer before its time
began and had a thin red line round a grey note, and the user found both
wrong: a toast counts down by itself, and a look the app has nowhere
else reads as a mistake. Every toast and how it went is in the log,
`toast:` when it came and `toast closed:` or `toast ran out:` when it
went.

What has a place of its own keeps it: a clip that failed says so on its
card, a search that stopped in its row, and what dictation did not hear
beside the microphone. Why is said in a toast, whole. A
search that failed says Failed with Continue in its row and why in a
toast, which offers Report. Which failures are told, and in what words,
is the Go side's: the queue tells each once, as the job goes from
waiting or running to failed, or is refused as it is asked for, a search,
a clip made by hand, a transcription or a render, see
`cmd/framefairy-app/notice.go`. One found failed only as the app opens
said why the time it failed. Report opens Report a Problem as a report
of its own, with only the toast's words in its field. A draft written
before waits aside and comes back when the window closes, and the
toast's report is let go then, sent or not, so the next toast's Report
starts from nothing again. The user found two toasts in one report after
closing the window between them. There is one report at a time: while
Report a Problem is open, every Report button is greyed out, and the
window is only brought forward, with nothing written into it, see
`ReportAbout` in `bugs.go`. Cut to one line in the row, the reason lost the part that
said what to do, and the user read "Anthropic is busy and did not a…".

A video whose file is gone says so in a toast as the workspace finds it
gone, and its video preview shows nothing of what it showed. A gone file
was once a red line over the workspace, which pushed everything down,
and a toast said it again because the clip list asked for the file. The
clip list of such a video stays as it was. The workspace reads the video
again whenever the library, read as the app comes to the front, says
otherwise than it does about the file, so a file put back in Finder
shows again in the video preview as the sidebar sees it.

### The colour picker

The colours of the captions, **Text**, **Box** and **Highlight** in the
settings column, and the accent's colour wheel in the settings open one
colour picker, `Colour.svelte`. It is the app's own, drawn on bits-ui the
way `Pick.svelte` is, because the colour field it replaces handed the click
to macOS: the pop-up was the system's, looked like another program, could
not be styled, and never said which of its colours was the one in use.

In it, from the quickest pick to the most exact:

- **The colours a caption is most often made in**, round, the way the Mac
  shows a row of colours: white, black, yellow, orange, red, pink, the
  app's purple, blue and green, from `captionColours` in
  `frontend/src/lib/colour.ts`. The one in use wears a ring.
- **A square for the shade and a strip for the hue**, for any other colour.
  The video preview and the clip timeline follow the hand as it drags, and
  the colour is saved when it lets go. The arrows move them too, Shift in
  bigger steps.
- **The pipette**, beside the hex. It closes the pop-up and makes the video
  preview a place to point at: a loupe sits on the pointer the way the
  Mac's own colour sampler does, the pixels under it drawn ten times over
  and the one in its middle marked, with its hex under it. The captions are
  drawn in that colour as the pointer moves, a click takes it, and Escape
  or a click anywhere else leaves the colour as it was. What is read is the
  episode's own frame, not the screen, so the crop, its shade and the
  captions lying over the picture never colour what is taken. The colour
  being picked keeps its ring in the meantime, so it is clear which one
  the picture is giving. See `sampleColour` in `Player.svelte`. WebKit has
  no eyedropper of its own for a page, and it is not needed: the picture
  is the app's to read.
- **The hex**, for a colour known by its number, a brand colour above all,
  with or without the #. It is drawn as it is typed and saved with Enter or
  when it is left.

Return closes the pop-up and keeps the colour it holds. Escape closes it
and puts back the colour it opened on, the way Return and Escape answer a
pop-up everywhere on the Mac. The user found Escape keeping the shade they had
just dragged to, and Return doing nothing, the wrong way round.

The opacity stays the number beside each colour, so the row keeps its
width.

While a colour was drawn on the way and the last one was still being
saved, the next colour drawn was thrown away the moment it was drawn: the
drawing was held against the captions from before the save, and nothing
watched the save end. The colour field drew again with every movement and
hid it. The pipette draws once per colour, and showed nothing until the
saving was watched.

### Thumbnails

A clip can have any number of thumbnails, or none. A thumbnail is a frame
of the short exactly as the short shows it, captions included, and
**Render** writes each one beside the short as `<name>-1.jpg`, `<name>-2.jpg`
and on. There is no way to render the pictures alone: a change to them is a
change to the clip, and the next render writes the whole of it again. The
reasoning is in [THUMBNAILS.md](THUMBNAILS.md).

- **I and O make a clip at the playhead**, the way In and Out mark a clip in
  every video editor, for a moment the model did not pick. **I** starts
  the clip with the sentence the playhead stands in, from where that
  sentence begins, and grows it forward. **O** ends it with that sentence,
  for a moment noticed only once it has passed, and grows it back. Either
  grows a line at a time until it is as long as **Shortest**, never past
  **Longest**, and then its far edge goes onto a sentence the way every
  clip's does. Mark In and Mark Out are buttons in the row under the clip
  timeline too, with the square brackets editors draw on them, and the
  key is named in each one's title. No model is asked: the pauses are cut and the crop placed
  exactly as for a clip a search found, and after that it is an ordinary
  clip.
  - **Only where no clip is.** With the playhead anywhere from a clip's
    start to its end, cuts included, a clip in the list or one on its way,
    chosen or not, playing or not, the two buttons are off and say why in
    their title, and the keys do nothing. The clip is already there, and
    its edges are dragged to where it should be. It also means a play is
    never started over by I or O: a clip plays only with the playhead
    inside it, and outside every clip the episode plays straight on,
    which a new clip there does not change. Where the clips are, the Go
    side says in the video's state, `marking.taken` from `engine.Taken`,
    where a clip whose search or press stopped is taken where its card
    says it lies, the way its frame is drawn, and again in its
    answer to every edit and to every press of I or O, so the keys follow
    an edge just let go or a clip just asked for at once rather than with
    the next state, which comes up to a quarter second later.
  - **Only where something is said.** I after the last word of the
    video and O before the first make no clip, since no sentence starts
    after the playhead or ends before it. Where the part after the
    playhead, or before it, is heard, and at the very end or the very
    start of the video whatever is heard, the button is off and says so
    in its title, and the key does nothing. The user found I at the end of the
    video making a card that could only fail. A part not heard
    yet is heard first, so they are offered there, and a clip that then
    finds nothing said fails with Continue and why in a toast. Where
    each key makes a clip, the Go side says in the video's state,
    `marking`, from `engine.MarkingOf`, and the workspace keeps no rule
    of its own for it.
  - **The playhead is on the clip it makes.** The clip is made around
    the playhead, so from the frame it is there, on its way and once it
    is written, it is not dimmed, and its crop frame and its captions
    show. While the video plays, the play goes on as it began, through
    the clip's cuts and past its end, and the next press of the space
    bar plays the clip.
  - **Everything shows in the frame the key is pressed in.** The **I** or
    **O** button wears the beam for as long as its clip is on its way.
    The clip's card is in the list at once, in its place in the episode,
    wearing the beam, and it is the chosen card, so it is brought into
    view wherever the list was scrolled to. Where the transcript does not
    reach far enough yet it says Transcribing and fills as the part
    around the playhead is heard, then Placing the crop, and fills again
    as the crop is placed, with the time left. It wore the beam alone
    while its crop was placed, which is most of its wait. Any number can
    be on their way at once, beside a search too, and none waits for a
    search to finish finding.
  - **Its frame is on the clip timeline at once**, **Longest** on from
    the playhead for **I** and up to it for **O**, and the clip timeline
    is fitted to it then, once. The words around the playhead may not be
    transcribed yet, so this is a guess, made by the Go side. As the
    clip's sentences are known both edges slide to them, at the zoom it
    has, the edge at the playhead too, since a clip starts and ends on a
    sentence. An edge that slides out of the view scrolls it. The person
    sees what became of the frame rather than see it jump, and what it
    keeps fades in once it is known. With its title
    over it, its caption blocks come in one after another, laid out as
    the render will draw them. It cannot be edited until it is written.
  - **It is followed while it is made.** Its card is brought all the way
    into view once it has slid open and again whenever it moves in the
    list, and with the video paused the playhead goes to where its frame
    starts, once its own edges are known.
  - **The card becomes the clip** when it lands, still chosen, unless
    another clip has been chosen since. While the video plays it stays
    where it is playing.
  - **Search stays Search.** It is the search's button, so a clip made by hand
    does not turn it into Cancel. Cancel while a search runs stops all
    the work on the clips, the search and every clip on its way, and
    Continue carries all of it on.
  - **It searched nothing**: it counts as no search of any part. It goes
    the way every clip goes, with its trash can.
  - **Cut off by the app closing, stopped or failed**, its card stays
    where the clip would have appeared, still, and a click carries it on.
    Its trash can, there while the pointer is on the card, removes it:
    the card says Removed with Put it back for ten seconds, the way a
    removed clip's row does, and only then is the work called off and its
    record forgotten, so the clip is never made. Its mark leaves the
    range picker at once. The ten seconds are the video's, as a removed
    clip's are: they run on while another video is open, and work whose
    time ran out while it was away is called off on coming back. If the
    work cannot be called off, the card says Stopped again and why is
    said in a toast, with Report.
    A search's cards have a trash can too, which removes the
    search they came from, its row and every card of it at once, see
    above.
- **The thumbnail button**, in the row under the clip timeline, makes the
  frame under the playhead a thumbnail. **T** does the same. It is not a
  mode, so it never looks pressed. Its icon says what a click does: a
  camera adds one, and the camera crossed out, shown while the playhead
  stands on a thumbnail, removes it. It can only be pressed
  with the playhead inside the clip, because a frame that was cut is not in
  the short.
- **Each thumbnail is a mark** centred on the clip's bottom rule on the
  clip timeline, a pixel higher because the camera's body sits below the
  middle of its icon, the same camera filled in the app's light colour, with
  nothing behind it but its shape, so a click on the button is seen
  leaving its picture on the timeline. It turns white while the playhead
  is on its frame and stands centred on the playhead's line. A keyframe
  looks the same way, see Keyframes.
- **The playhead and every mark stand on the start of their frame**, the
  way editors draw them, so a mark the playhead is on is centred on its
  line however far the clip timeline is pinched in. Paused, the playhead
  stands on the start of the frame the video preview shows. Playing, its
  line on the clip timeline and on the range picker moves with the sound
  on every refresh, so a mark lights as the line
  reaches it and stays lit until the line is a frame past it, the way
  editors draw a play. Plan row 2.234.
- **With the playhead on a thumbnail**, the button or **T** removes it.
  What one click adds, one click takes away.
- **A click on a mark** puts the playhead on it, so the video preview shows
  the picture.
- **A mark is dragged** to another frame. The playhead goes with it, so the
  video preview shows the frame under the hand, and the mark stays inside
  the pieces the clip keeps. It is saved when the hand lets go.
- **A double-click on a mark** removes it, the way it removes a cut.
- **Undo** takes back adding, moving and removing one.
- A trim or a cut that leaves a thumbnail outside the clip hides it. It
  comes back with the part it was in.

### Keyframes

A crop that changes while a clip plays, for a camera switch or a person
who moves across the picture. Plan row 3.26, the design is in
[ROTATE-AND-FOLLOW.md](ROTATE-AND-FOLLOW.md).

- **Two keyframe buttons**, beside the thumbnail button under the clip
  timeline, each put a keyframe on the frame under the playhead, with the
  crop where it stands there now. **S** puts a switch keyframe, a diamond,
  where the crop switches, and **G** a glide keyframe, a circle, between
  which the crop glides. S was K while there was one kind, and the user asked
  for S, since K says neither kind. Like the
  thumbnail button neither is a mode: the icon is a diamond or a circle
  with a plus, and with a minus while the playhead stands on a keyframe
  of its kind, where a click removes it. On a keyframe of the other kind
  the button turns it into its own. The user chose the two buttons from
  mockups.
- **A keyframe is a turning point.** From its frame on, the crop is the
  keyframe's until the next keyframe. Before the first keyframe it is the
  clip's own crop. Into a diamond the crop switches on its frame, so a
  camera switch takes one keyframe, put where the camera switches. From a
  circle the crop glides into the next circle, over the whole time between
  them, easing out and in. A glide runs only between circles, the user's rule:
  a diamond is an instant switch with nothing before or after it.
  A circle that starts a glide, after a diamond or the first, has no crop
  of its own: the glide starts from the crop before it, so a circle never
  makes the crop jump, as the user put it. A jump is a switch keyframe's.
  So a person who walks across takes a circle where the walk starts and a
  circle where it ends. A keyframe holds across a cut by the time the
  short plays. A part turned with Rotate has a crop of its own, so its
  crop still starts at its cut.
- **The crop frame is dragged only with the playhead on a keyframe**, and
  moves that keyframe's crop, the user's rule, so what moves is the
  diamond or the circle lit under the playhead. On a circle that starts a
  glide the crop frame stays put too, and its title says the glide starts
  from the crop before it. Anywhere else the crop
  frame shows the crop as the short has it, and a drag moves nothing,
  and its title says to press S or G to put a keyframe there. That is
  also how the crop before the first keyframe is placed. A clip with no
  keyframes has one crop, dragged anywhere in it.
- **An edge works like a snow shovel**, the user's word. The start or
  the end of the clip dragged over keyframes carries the one it reached
  last on the clip's first or last frame, with its own crop, and the
  others it covers wait out of sight. A cut carries the latest keyframe
  it covers on the first frame after it. A glide keyframe is pushed the
  same way when no second one is left beside it: it rides on the edge as
  an empty ring until the edge reaches another keyframe, which then
  rides in its place, the user's report of 12 November. Every keyframe keeps its own place, so the edge dragged back out
  leaves each where it was. Placing the crop on a carried keyframe,
  pressing S or G on it or dragging it makes it a keyframe of its own
  where it stands. Removing it removes only it, and the others it
  covered stay out of sight until the edge is dragged back out past them,
  so no keyframe comes up in its place. Removing a cut with a
  double-click moves no keyframe, the user's report of 13 November: the one
  it carried becomes a keyframe of its own where it stands, and the
  others it covered come back on their own moments with the part they
  are in. The keyframes, the glide line and
  the crop in the video preview follow the edge while the hand is still
  on it.
- **The video preview switches and glides the crop on the keyframes'
  own frames** while the clip plays, so what plays is what renders.
- **Each keyframe is a diamond or a circle** centred on the clip's top rule on the
  clip timeline, drawn and lit the way a thumbnail is: filled in the
  app's light colour, and white while the playhead is on its frame, the
  clip's first and last frame included. It is 18 px, larger than it was
  at first, after the user found it too small. A thumbnail and a keyframe on
  one frame stand at either end of the playhead's line, which runs 12 px
  on past the clip timeline's top and bottom border, past both marks. It is the thumbnail's kind of mark: a click puts the
  playhead on it, a drag moves it to another frame with its crop, and a
  double-click removes it. While it is dragged it stands on the start of
  the frame under the hand, where it stays once let go, so dragged past
  the clip's edge it stops on the first or last frame and does not jump.
  Two circles in a row are joined by a line on the top rule, as thick as
  the rule, from the well's black brightening into the light colour at
  the second, so the two read as one glide. Three circles in a row have
  two lines, and a diamond has none. The user picked the look from a sheet of
  nine. The engine says where each glide runs, `Glides`, so the line
  starts where the short's glide does, at a circle a cut hides too. The
  line comes with the second circle, before its crop is dragged. A circle
  with no circle beside it does nothing yet, so it is drawn as an empty
  ring of the same size and colour, which fills in once a second circle
  is put, and its title says it needs a second glide keyframe to glide.
  The user picked the ring from a sheet of eight, over a dimmed circle.
- **Automatic crop**, the arrow in the crop frame's corner, moves the
  crop on the frame shown to where the engine places it, on a keyframe
  or after one that keyframe's crop, and keeps every keyframe, see
  Moving the crop.
  Removing a keyframe gives its part the crop of the part before it,
  the keyframe before or the clip's own. Rotating a part keeps its
  keyframes. Each
  was placed on the picture turned one way, and steers the part only while
  it is turned that way: turned another way, it waits, and four turns
  bring it back. A crop placed on the frame of a keyframe that
  waits takes it to the picture as it stands. The user found the diamonds gone
  after a turn.
- **Undo** takes back adding, moving and removing one.

### Rotate

For a phone that was turned while it recorded, so a part of the video
lies on its side. Plan row 3.25, the design is in
[ROTATE-AND-FOLLOW.md](ROTATE-AND-FOLLOW.md).

- **The Rotate button**, beside the thumbnail button under the clip
  timeline, rotates the part of the clip the playhead stands in a quarter
  turn to the left, the way Rotate Left in Preview and Photos does. **R**
  does the same. A part is what plays straight on between two cuts, or
  between a cut and an edge of the clip, so the spin of the phone is cut
  out with a double-click first, and the part after it is rotated. Four
  presses bring a part back.
- **The video preview rotates the picture at once**, in the frame the key
  is pressed in. A part rotated a quarter shows the picture the other way
  up, as big as it fits in the video preview, and the crop frame and the
  captions stand on it rotated. The picture turns with the frame on the
  video preview, not with the playhead, which runs ahead of its frames
  when it is dragged: over a cut, the picture turns when the first frame
  from the other side is there. The turn shown at once is the one the
  engine saves: the state of the video carries how each part of the
  chosen clip turns, `VideoState.turns`, worked out by `engine.TurnClip`,
  the rule `RotatePart` writes with, so the answer changes nothing on
  screen.
- **A rotation belongs to the video, not to the cuts.** Rotate turns the
  stretch of the video the part shows, from the middle of the cut before
  it to the middle of the cut after, where the phone was turned. A part at
  the edge of the clip turns to that end of the video, so dragging the
  clip's edge out keeps showing the footage turned. Putting a cut back or
  making a new one never changes how a frame is turned, and a crop placed
  on a rotated part stays with its frames.
- **The crop of a rotated part starts in the middle** of the picture
  rotated, and is dragged like any other. It moves the pieces of the clip
  rotated alike and no other. Rotated back all the way, the part has the
  crop it had before, which rotating never touched.
- **A rotated part has the Rotate icon in its middle** on the clip
  timeline, large, in the accent at half strength so the waveform shows
  through it, with a dark glow round it that parts it from the waveform
  and the empty track alike. It is as tall as the track leaves between the
  keyframes and the thumbnails, shrinks with the part as the clip timeline
  is zoomed out, and stays sharp at every size. The user's idea,
  after a small mark in the part's corner ran into the keyframes and an
  icon really cut out of the wash showed black in one place and grey in
  the next, the wash drawn over it a second time was too faint, and a
  solid dark was too strong. The user chose it from a sheet of sixteen. It
  takes no click.
- **Undo** takes a rotation back like any other edit.
- **A phone's video stands up by itself.** A phone that records upright
  stores the picture lying down and says in the file how to stand it up.
  The app, the video preview and the short all stand it up, so Rotate is
  only for a turn the phone did not notice.

### Upload

A rendered clip goes on YouTube and Instagram from the workspace. How it
gets there is in [UPLOADS.md](UPLOADS.md), and connecting the accounts is
in the settings, under **Uploads**.

- **Upload…**, at the end of the row under the clip timeline, opens the
  Upload panel. The picture slides to the left until only the short
  shows, `beside` in `Player.svelte`, and the panel has the room next to
  it, `UploadPanel.svelte`. The clip still plays there with its
  captions. The crop is not dragged there. Close, or Escape, slides the
  picture back.
- **The title and the description are written already.** The model that
  finds clips writes them as the panel opens, or when a clip is put on
  a day. Typed over, they are the person's, and the arrow in the
  panel's corner puts the suggested words back. The title is YouTube's.
  Instagram has none, so there it is the first line of the text, over
  the description.
- **Dictate**, the microphone in the corner of the description, writes
  what is said into it, where the cursor is, with the same rules as in
  Report a Problem, `frontend/src/lib/dictate.svelte.ts`. Enter or Escape
  ends it and leaves the panel open. The video is paused as it starts,
  so the microphone does not pick it up. Another clip chosen, the panel
  closed, the settings or another video opened, or **Upload now** pressed
  while somebody talks ends it and keeps everything that was said. What
  is said is kept as it is said, so the app closing loses none of it. One
  field records at a time: while Report a Problem does, Dictate says so
  in a toast, and closing that window ends only its own recording.
- **Polish**, over the description, has the model that finds clips
  rewrite the whole of it so that it reads well and still says the same.
  Dictate a thought after what is there, press Polish, and it is one
  text. Hashtags, names with an @ and links stay. Cmd+Z brings the words
  from before back, and so does the arrow in the panel's corner, and
  pressed once more it goes back to the suggested ones. Typing on while
  it runs stops it, so nothing typed is lost. **Upload now** pressed
  while it runs waits for it, and is taken back when the polish is
  stopped or fails.
- **Where and when.** A switch for each account, the day and the time,
  and who sees it on YouTube. With **Now** the button in the row says
  **Upload now**, with a day it says **Schedule**. Nothing goes online
  before it is pressed, or before the clip is put on a day by hand.
- **The links** stand beside the service once the short is there. **Open**
  opens it in the browser, and the button next to it copies the link. The
  button in the row then says **Uploaded** and opens the panel, and the
  clip's card says so too.
- **The days** take the place of the clip timeline while the panel is
  open, `Days.svelte`, or with the calendar button in the row: two weeks,
  with the shorts of every video on their days, those of other videos
  dimmed. Drag a clip's card onto a day and it is scheduled, rendered
  first when it was not, or when it was changed since. Drag it to another day to move it. **One a day**
  gives every rendered short of the video that has no day one of its own,
  from tomorrow on, and becomes **Put them back** until another short is
  rendered or one is moved. The clip timeline
  stays as it was underneath.
- **Cancel** stops an upload on its way, and **Remove from schedule**
  takes the short off its day, at YouTube too. **Try again** stands
  there when an upload failed, and why is said in the panel. Switching a
  service on again puts a short online once more, for one that was
  changed.

### Caption timing

A caption appears when its first word is said and goes when the next one
appears, or a moment after its last word when a pause follows. Where the
timing of the words is a little off from what is heard, a caption can be
moved by hand, on the clip timeline.

- **The captions run across the middle of the clip timeline**, each a
  block from where it appears to where it goes, on the same clock as
  everything else on it. A click on a block puts the playhead on that
  caption's first word, and a double-click cuts a part out there, the way
  it does anywhere in the clip. The block used to keep the press to
  itself, so a double-click on it, across the middle of the clip, did
  nothing.
- **Either edge is dragged, and moves its own caption only.** Where two
  captions meet, the line between them has two sides: the left side is
  where the one before goes, the right side where the one after appears.
  An edge dragged in leaves a gap, and dragged out it stops at the caption
  beside it. No other caption ever moves, with one exception: where two
  captions meet because the speech runs on, a start may be dragged back
  into the last word the caption before shows, as far as its middle, and
  the caption before then goes where it appears, see `startFloor` in
  `engine/edit.go`. A word in running speech is heard up to about one of
  the speech model's 80 ms steps off, and the user heard a word start earlier
  than its block, which they could not move there. The words keep their own
  time, so the first word still lights where it is heard. Dragging the right side used to
  take the caption before along, so pulling a left edge in over a word
  drew the caption before into the room the user had just cleared. Nothing
  overlaps, because the picture shows one caption at a time. An edge
  lands on a whole frame.
- **With shift an edge lands on a word**, the way an edge of the clip and
  of a cut does: a start where the nearest word starts, an end where the
  nearest word ends, and only in the direction the hand goes, see
  `captionStop` in `engine/edit.go`. Shift is read on every move, so
  letting go of it part way goes back to frames. A word the edge took out
  is a word to land on going back. The edge stands where the word does,
  as a caption laid out from its words does, not on a frame. The playhead
  goes with it, for an end onto the last frame the caption is up on, and
  for a start into its first word, the way a click on the caption goes,
  because the frame that holds a word's start begins before it, where the
  caption is not up yet. The user saw nothing to snap to there. A click on the
  start edge puts the playhead there too. The edges of a caption used to move a frame
  at a time with shift or without, found by the user.
- **An edge sets when a caption is shown, and nothing else.** Dragged
  in, an edge leaves out of its caption every word whose middle it
  stands past, so pulling the left edge of "one two three" past "one"
  reads "two three", and the right edge past "three" reads "one two".
  The word is still said there and still in the clip, so dragged back
  out the edge shows it again, see `moveCaptions` in `engine/lines.go`.
  The middle is of the part of the word the clip shows, so a word the
  start of the clip cuts into is passed in that part. An edge stops just
  before the middle of the last word its caption shows, because delete
  removes a caption whole, and a caption whose words in its time are all
  cleared is gone, the way one whose every word is removed is. Which
  words an edge leaves out and where it stops is the engine's to say,
  `ShapeCaptionTime`: the clip timeline asks it while the hand moves and
  draws its answer, and the caption box in the video preview shows the
  words it leaves. When the edge is let go it is saved where it was
  drawn, `SetCaptionTime`, and Cmd+Z takes the edge back. The edge is
  kept by its word, and that word stays at the edge of a caption when
  words typed before it lay the captions out again, and the words it
  hides take no room on the line meanwhile, so the words it shows stay
  together. Typed words used to move the word into the middle of a
  caption, the edge was lost, and the words it hid came back. An end
  dragged back out over them, or put back, shows them again, and when
  they no longer fit beside the words typed in, the captions from it on
  are laid out the way the words put them. The interface
  once kept a copy of the rule, which drifted from the engine's: an edge
  was drawn in one place and saved in another, and a word the start of
  the clip cut into left the caption box during the drag and came back
  when let go.
- **No edge brings back a word removed in the caption box.** Removing a
  word fixes what the caption reads, like a typo, and only undo or the
  word typed in again brings it back. A drag used to remove the words it
  passed, and dragging back out brought back every removed word it
  passed, however it had been removed: the user removed a word, dragged the
  start of the caption after it out to where they heard its next word
  begin, and the word came back. Words a drag took out before this
  was changed were kept as removed words, the same as the caption box
  keeps them, so on a clip edited then they stay removed too, and undo
  or typing them in again brings them back.
- **Removing a word at an edge draws the caption in, as dragging over it
  does.** A caption whose first or last word is removed in the caption box
  draws in to the words it shows: it appears with its first word shown and
  goes a moment after its last. An edge moved by hand stays where it was
  put, in or out, since removing a word changes what the caption reads
  and not when it is shown. Where a pause comes
  after the word, the room it took stays empty. Where the speech runs on
  into the next caption, the time of the word is no pause, so the caption
  before stays up until the next appears, whichever of the two the word
  was in, and nothing goes blank while someone is still talking. The user saw
  the blocks on the clip timeline come apart where they had removed a word,
  with the sound running on under the gap. Before, the
  caption kept the time the word had, and the two ways of taking a word
  off its edge ended differently, which the user found.
- **A double-click puts an edge moved by hand back where all its words
  put it**, which shows the words it left out again. A word removed in
  the caption box stays removed. It undoes any number of drags. It used to
  leave the words a drag had taken out still out, which put a dragged
  edge only where the words left put it, about where it already stood:
  The user dragged a right edge in and double-clicked twice, and the second
  time nothing moved.
- **The captions in the video preview follow the drag**, so what is
  seen while dragging is what is saved.
- **A block is its caption in the short's colours**: the box colour, as
  see-through as the box is set to be, over the waveform the way the box
  lies over the picture, with a bar in the colour of the words, so every
  colour and every opacity picked in the captions column is seen here too,
  while it is picked. The blocks lie over everything else on the clip
  timeline, the clip frame, the time lines and the playhead included. The
  colours never change with the state, because a dimmed colour is another
  colour. At rest the bar is a hairline and under the pointer it is
  thicker. The caption the video preview is showing wears the highlight
  colour over its box, with its own opacity, the pill the spoken word
  wears, and pops as that pill
  bounces, on every word as the pill does, so walking the words with shift
  and the arrow keys pops the pill and the block together. It pops when
  the playhead comes to a new word and never because an edge is dragged:
  while one is, the block is lit as the caption is saved, and a word is
  known by when it starts, so taking out a word before it is no new word.
  The block popped as a dragged left edge passed the playhead, which a
  click on the block puts at its first word, and a dragged right edge
  never came near it, so the two edges looked different, found by the user. A
  block on the clip frame's edge pops from that edge, so it never reaches
  past the frame and never leaves the edge behind: popping from its middle,
  it did both for a moment each time a dragged clip edge passed a word,
  which the user saw as the blocks trailing the edge. A block takes no focus, so no focus ring is left
  round one when the keys walk the words on. A click puts the
  playhead a frame into the caption's first word, so the video preview
  shows that word lit, the first caption of a clip included, which is on
  screen from the clip's first frame, before its first word.
- **A word is lit from its start until the next word starts**, and the
  last word of a caption until the caption goes, in the video preview, on
  the clip timeline and in the render alike: the clip timeline and the
  video preview light the word libass draws lit on the frame on screen,
  `showing` in the frame's dress, and the short burns in the highlight of
  `engine/highlight.go`. The video preview used to light a
  word only until its own end, so the highlight went out while a word was
  still being said and between every two words, where the short and the
  clip timeline went on showing it. The edge
  under the pointer, or the one being dragged, is a white line with a dark
  edge that goes again when the hand lets go. Two captions that meet have
  a gap of two pixels between them.
- **A press on an edge puts the playhead on it**, the way a clip edge does,
  which is how a caption is heard from where it appears: on the frame it
  appears on, or the last frame it is up on. While the edge is dragged
  the playhead goes with it, so the video preview shows the frame the
  caption now starts or ends on. It used to go there only when the hand
  let go, and not at all in a drag, the one thing on the clip timeline
  left that way after the user's report, see One press for the whole clip
  timeline.

A moved caption is kept in the clip's plan against the word it begins or
ends on, by when that word starts in the episode, so it survives the
clip's pieces moving, and a size or face that breaks the captions in other
places simply leaves it unused. The engine side is `SetCaptionTime` in
`engine/edit.go` and `moveCaptions` in `engine/lines.go`.

### Undo and redo

**Everything done to an episode's clips can be taken back**, with **Undo**
and **Redo** in the Edit menu, Cmd-Z and Cmd-Y, Ctrl-Z and Ctrl-Y on Windows and Linux. That is a trim, a
cut made, moved or put back, the crop frame, the caption box moved, a word
corrected, added or removed, the caption face, size and colours, a clip removed,
a search removed, and the window on the range picker moved, made longer or
shorter, or put back with a double-click. Each is one step. The window a
search moves on by itself is no step, and undoing a step of the window
puts it back where the hand had it whatever a search did with it since. Taking one back chooses the clip it
changed, so nothing changes where nobody is looking. A new edit after an
undo starts again from there, and what was undone is gone, as in every
editor.

- **What is in it.** What a person does to the clips, and nothing the app
  does by itself. Transcribing, searching and rendering make things rather
  than change them. Where a render put a short is written in the clip set,
  but it is no edit: an undo neither takes it back nor stops at it. Moving the playhead, choosing a clip and zooming are
  not edits. The settings are not in it, apart from the caption height,
  which is moved in the workspace like everything else here. The height
  is one for every video, and an undo puts back the height this video's
  step moved from, even when another video has moved it since.
- **The playhead goes back with the edge it moved.** Dragging an edge or a
  cut on the clip timeline takes the playhead along, so the hand moved
  both, and taking the edge back puts the playhead back where it stood
  when the hand took hold. Redo puts it where the drag left it. Moving the
  playhead alone is still no step. A drag made while the clip played moved
  no playhead, so its step has none to put back, and an undo while the
  clip plays leaves the playhead playing.
- **A field keeps its own undo.** While a word in the caption box or a
  number beside the clip is being typed in, Cmd-Z takes back the typing,
  the way it does in any text field. Once it is saved, the key goes to the
  episode.
- **One history per episode, while the app is open.** Everything saves the
  moment it is done, so closing loses nothing, and there is no history to
  come back to. It goes 200 steps back.
- **What landed since stays.** A search writes clips into a plan while its
  earlier clips are edited, so an undo puts back only what the edit
  changed, clip by clip, and never the whole plan. A clip that lands at
  the very moment an edit is saved is not part of that edit either, since
  an edit never makes a clip. A clip that has been
  changed again since by something the history does not know about, a
  search over the same part above all, is not written over: the undo
  says it cannot be taken back, and the undos behind it are given up,
  since they may rest on it. The redo stays, because each step checks its
  own clips when it is taken, and a redo that cannot be taken gives up
  only the redos behind it the same way.

The engine side is `engine/undo.go`, the app side
`cmd/framefairy-app/history.go`, and the menu `cmd/framefairy-app/menu.go`.
The menu has to be the app's own: on macOS the stock Undo takes Cmd-Z
before the page sees it and hands it to the web view, whose undo only
knows about text being typed.

### Work in hand

Everything that runs says so the same way, wherever it runs. There are four
things and no others, and each one means one thing.

- **The beam.** Light runs clockwise round the edge of the control the work
  was started from, for as long as the work runs. It runs on the line round
  the control, not a pixel inside it: on a button's border, and on a row
  of a card on the card's own lines, the line over the row, the card's
  sides and the line under it, going round the card's corner where the row
  meets one. The fill and the motes stay inside that line, with corners
  that follow the inside of its corners. A clip card draws its line inside
  itself, so its fill lies over that line, as it always has. A round is five turns and
  no two of them alike: the comet gets away, eases right off through one
  long side, comes back hard through the next, sits down again and finishes
  quickly, so the slow part falls somewhere else on the edge each turn, and
  a broad faint wash goes round three times in the same time, so the two
  are never in the same place twice. It never stands still and it never
  goes back, because a light that hesitates on a border reads as broken and
  one that backs up reads as a stutter. Sampled out of the browser over a
  round: five turns, no step backwards, and between 0.59 and 1.63 of the
  even pace.
- **The motes.** Specks of that light drift up through the control, behind
  its own words. They are the beam's, not a thing of their own, and they
  are why a control with nothing to report is still alive to look at.
- **The fill.** How far the work has come, when that is known. Inside the
  control it is a wash of the app's colour, 30 percent at the start and 50
  at the head, with a bright line at the front, so what is done can be told
  from what is left with daylight on the screen, and a light passes over
  what is done, so a fill is never a flat wash. The fill slides by a transform rather than growing, so it
  moves with whatever moves beside it. It only ever goes forward. It
  stands on a whole pixel of the screen, so a report that moves the work
  on by less than a pixel moves nothing, and it is drawn on a surface of
  its own all the time, so it looks the same gliding and standing. A
  share that falls is work starting over, which gets a fill of its own
  where the share is, never the old one sliding back. The range picker draws the reading
  of the episode with `Busy.svelte` itself, fill, head, glow and motes,
  without the rim, and the row of the clip list that waits for the
  transcript fills by the same line, so the two never say different
  things.
- **Paused work is still, not gone.** How far it got stays true, so the
  fill stays where it is, and everything that says the work is running
  stops: no beam, no motes, no light over the fill, and the head keeps its
  line without the glow ahead of it. Running and paused are told apart by
  movement. The range picker shows a transcription stopped at a window,
  or waiting while a search has the machine, this way.
- **The shimmer.** A place that is not filled yet: the rows the clip list
  will have, which are already rows of the list and brighten under the
  pointer the way a clip's row does while they go on breathing, the part of the clip timeline the transcript has not reached,
  the window on the range picker while clips are being found for it. The
  place itself dims and comes back, two seconds, in and out. It is
  `animate-pulse`, which is what
  [shadcn/ui](https://www.shadcn-svelte.com/docs/components/skeleton) and
  Tailwind ship and what most of the web wears, and it is the whole of it:
  no band, no sweep, no light crossing anything. In a list each row starts
  a step after the row above it, so the breath runs down the column rather
  than every row rising and falling together. Four brighter ways of doing
  this were tried and looked at side by side, and this is the one that was
  chosen. They all stay in `make motion` to be compared again, where they
  cost the app nothing.
- **The pulse.** Work running somewhere else. The dot beside an episode in
  the sidebar keeps its size and its place, and a ring widens out of them and fades.

The colours are the app's own throughout, mixed from the accent, so
changing it in the settings moves the beam, the fill and the shimmer with
everything else. On a control that is already the app's colour the light is
white instead, because the app's colour cannot be seen on itself. With
**Reduce motion** on in the system nothing moves: the beam is a steady rim,
the motes are not drawn, and the shimmer and the fill stand still.

All five on one page, without starting five jobs in the app and catching
each at the right moment:

```
make motion
```

It opens a page in the browser with every one of them running, at every
share and in every kind of control, and a colour picker at the top so the
whole set can be seen in another accent. The shimmer stands there five
ways: react-loading-skeleton's sweep, MUI's wave, the breath that
shadcn/ui and Tailwind ship and that the app wears, the breath and the
wave together, and a foil of our own. It is preview material in
`frontend/preview/motion/` and never goes into the app: the product only
serves making shorts.

All of it is the stylesheet's. Nothing here runs JavaScript, nothing asks
for a frame and nothing measures anything: every moving part animates a
transform or an opacity, which the compositor carries without painting
again, and the one curve that is not a plain ease is a CSS `linear()`.
Measured in headless Chromium: 60 frames a second with 114 of them running
at once on the bench, 60 with a search running in the workspace, and no
animation at all at rest.

The one exception is time running out, the fill of a removed clip. Its
animation is still the compositor's, but it is started, held and let go
from `Busy.svelte`, and a clock there decides when the time is over. The
clock is the time. Held, the fill stands where the clock says, a plain
transform with no animation. Let go, it is a new animation from there to
nothing over the time left. An animation is never paused and played
again: WebKit, which draws the app on a Mac, plays a paused animation on
from its timeline's last frame rather than from now, so the fill jumped
ahead as the pointer left the row and back as it came in, and read as
time given back. A play state flipped by `:hover` in the stylesheet did
the same and really gave the time back.

`frontend/src/components/Busy.svelte` is the whole of the beam, the motes
and the fill, in a control and in the track. The track itself, the shimmer
and the pulse are in `frontend/src/app.css`, because they are worn by
things that are not controls. The track is `.progress` there and not
`.bar`, because the bar is the one across the top of the app, and while
the two shared a name the bar was picking up the track's rounded corners.
A way of showing work that looks like one of these is one of these, given
what differs as a prop or a colour its host sets, never a copy.

### What the interface may ask for

Every call that names a file is checked against the library before anything
is read, written or started, and a path is judged by where it really leads.
The interface only ever names files it was given, so this is the last line
rather than the first, but it is the line that holds when something else
asks.

A video that is a link, or a work folder beside it that is a link or no
folder, is no episode. It is refused when it is added, with the reason,
and an episode whose folder becomes one later drops out of the library
until it is put right. A link inside a work folder was always judged by
where it leads, but the folder itself was taken as found, and a zip with
`episode.mp4` and an `episode.framefairy` leading to the home folder made
every file there the episode's.

A plan is checked against its episode too, not only against the library.
It has to be in that episode's own logs folder, so a plan of one episode
given with the path of another is refused, rather than edited against the
wrong video, the wrong words and the wrong history.

### Work in the background

Every piece of work shows where it was started and nowhere else: a
transcription on the episode's lamp and the range picker, a search in the
clip list with **Cancel** and **Continue**, a render on its button, a
model being fetched on its row in the settings. Transcription runs in its
own lane, so finding and rendering clips never wait for it. The other way
round, a search finding clips with the model on this machine holds
transcription up while it finds, since the two models share the machine.
A model in the cloud, or llama-server on another machine given as its
address, shares nothing with it and holds nothing up.

There used to be an **Activity** page that listed every job again, with
its progress, **Cancel**, **Clear finished** and the job's log. Nobody
used it, because everything on it was already on screen where the work
was, so it was removed. What only it had, the log, is a file now: every
job of an episode writes what it says, detail lines too, to
`jobs/<time>-<kind>.log` in the episode's work folder, beside the records of its jobs, and the newest
twenty are kept, see `engine.OpenJobLog`. That file is where a failure is
looked into. Work that belongs to no episode, a model being fetched,
keeps none.

The list of jobs is kept current by the states of the videos the Go side
sends, each with every job of its video there is to say anything about,
and by the news of a model being downloaded, which has no video. Each job
carries a number that grows with every change, so a state that arrives
late never puts a job back to where it was. A job a newer state of its
video no longer holds is one the Go side forgot, and it goes. Nothing is
read again on a timer: a state that was lost is put right by the next.
Quitting the app stops the model, every job and the time of removed work
before the app goes, all in `closeDown` in `quit.go`.

**Quitting.** Cmd+Q dims the app at once and says what happens next.
The first press only asks, Press ⌘Q again to quit, for three seconds, the
way Chrome does. It does so on every page and whether work runs or not:
it asked only while work ran, so the workspace, where something nearly
always runs, took two presses and the settings page quit on the first. A
click or Escape takes the question away, and the next press asks again:
the press behind a question taken away still counted once, so ⌘Q,
Escape and ⌘Q on the next page quit at once. The second press says Quitting
while the app stops everything it started, and then it goes. Closing the
app's window quits without asking, and so does **Relaunch** on the
Updates page, which was asked for with a click. The stopping happens away
from the main thread, see `cmd/framefairy-app/quit.go`: done on it, it
froze the app under the spinning wheel for five seconds.

### Settings

The settings are made the way the **Updates** page is: a column of cards,
each card one subject, each row a mark, what it is in a few words with a
line under them, and at its end the one thing to do about it. The card and
its rows are `.card` in `app.css`, shared by both pages. Everything saves
as it is changed, the way System Settings does on the Mac, so there is no
**Save** button and nothing to forget to press. A field saves a moment
after the typing stops, or at once when the page is left or the app
closes before that moment, see `saveNow` in `Settings.svelte`.

**The search over the cards shows only the settings it finds.** Type
"accent" and the page is the accent colour and nothing else, with the word
marked in yellow. It stays at the top while the page scrolls, says how
many settings it found, and "/" puts the keyboard in it. Escape or its
cross brings the whole page back. It looks in three places, one after
the other, and stops at the first that finds something: first what is
written on the page, the names, the lines under them and what a list
offers, then what the info marks say, and last names spelled almost
right, so "color" finds "colour". A match that would stay out of sight is
pointed at: a list says under its name which of its entries matched, and
an info mark lights up. What is under **Advanced** is found while
Advanced is closed. Some settings are found by words that are not on the
page, "license", "export" or "local". The list `areas` in
`Settings.svelte` is what can be found, so a new setting gets its line
there, and an area without one does not show at all. How it is searched
is `settingsearch.ts`, on `match.ts`, which the font list searches with
too.
A setting found stays on the page while it is changed, even when its line
then says something else. A page that has to show something, like the
model that is missing when the settings are left, empties the search
first.

**What is in the way is said where it is put right**, not in a list of
its own. A missing API key is said on the row where the key goes, a
missing llama-server under the choice of model, a missing ffmpeg under
**Clips**, a missing speech model on its row, which offers **Download**.
A problem the page has no row for, which none of today's checks is, is
said at the top so nothing goes unsaid. The first version had one card at
the top listing every problem, and a person had to go from the top of the
page to the bottom to find where to fix what it said.

**The two models are two cards of one shape**, **Speech model** and
**Clip model**, the names the setup uses too. Each is a choice with the
line under it, and under that **Downloaded models**, folded, the models
of its kind on this machine with the room they take and a trash can
each. The user found the two drawn two ways, 2026-10-27, and found **Finding
clips** a poor name for the second. Where the models are kept is said
once, in the info mark of each section, in full and with the slash at
its end that says it is a folder. It was said under Advanced and What the
app found until then, and the user missed it once it was gone, 2026-10-28. A
line under every model saying where it is, tried next, was clutter, and
they asked for the info mark alone.

**The clip model is one choice**, **Find clips with**, in one list: under
**In the cloud** a model from each company the app knows, Claude Sonnet 5
from Anthropic and GPT-6 Sol from OpenAI, with the company beside each,
and under **On this machine** every model that runs here, the way apps that
offer models list them by where they run. The rows that depend on the
choice are under it in the same card, the way a pop-up in the Mac's own
settings changes the rows beneath it: the key of the company whose model it
is, and with a local model what it needs and, when it is missing,
llama-server. The first version had a card of two ways and a second card of
models under it, one deciding the other, and the two read as things that
had nothing to do with each other. It also had room for one company only.
Nobody should need an account with a particular company to use the app,
so every company is a row of the same list, and a third is an entry in
`engine/provider.go` and nothing more.

**Each company's key is its own.** The key row names the company of the
model chosen, **OpenAI API key** or **Anthropic API key**, and where to get
one. Keys are kept apart in the keychain, so trying one company never costs
the other's key, and going back finds it still there. Without its key the
choice wears the warning like a model not downloaded: the triangle, the
frame round the list and the line under the key's name. A model written in
by hand under **Advanced**, **Model in the cloud**, belongs to the company
its name says, `claude-` or `gpt-`, and is in the list too, so the list
never names nothing.

How each choice stands at rest, whether a key, a download or a model
that does not work is in the way, is the Go side's to judge, for every
model in the list at once, `Standing` in `cmd/framefairy-app/standing.go`,
sent with the models by `Setup`, so a click on any of them shows how it
stands in the frame of the click. The speech model in use is judged the
same way. `standing_test.go` holds each case. The settings only word it,
and lay the work in hand over it, a download on its way, one that stopped
and a search that uses the model, the way every place shows work, from
its job. The wording and which company a model belongs to are in
`frontend/src/lib/finding.ts`, and `finding.test.ts` walks every state
somebody can click their way into, run by `make interface` and CI.

The line under the choice says what it costs: a few cents a video and
which company, or who made the model and the memory it needs, and that it
is tight or too big where it is. Every model that runs here stands under
**On this machine**, the biggest first, by the size beside it, which is
the order a person reads. By the memory a model needs, tried first, put
Qwen3 14B at 9.0 GB over Gemma 4 26B A4B at 14.4 GB. One that is downloaded has the tick in front of it, and
one still to fetch a download arrow in grey, so what is chosen is said by
the accent alone, the way the chosen row of any list in the app is. A
chosen model in the cloud has no tick either, so the tick means one
thing in that list. The
speech model's list is the same. A group of its own, **To download**, for
the models still to fetch, parted a list that is one kind of thing, and
the user asked for the one group with a mark, 2026-10-28. A cloud mark on them
before that, the way Finder marks a file still in iCloud, read as a model
that runs in the cloud, under a group of that name. A model this machine
is short of memory for says so beside its size. Nothing says best: the biggest model
that fits is the one a new machine starts on, and a word for it on one row
of the list read as a riddle. The list holds any number of models in the
room of one control.

**Choosing a model chooses it**, whether it is on this machine or not.
The settings name it, and the list ticks it. One that is not here yet
cannot find clips until it is downloaded, and everything about the row
says so in the colour of a warning: the triangle with the exclamation mark
before it, the frame round the list, and the line under it, **Not
downloaded yet** and its size. **Download** beside the list fetches it: a
download of gigabytes starts when it is pressed, never as a side effect of
looking through a list. While it runs the line says how far it has come and
how long is left, **Cancel** carries the beam and the fill, and the list
waits. When it is there the row turns to the check, with nothing more to
do, because the model was already the one chosen. A download cancelled
leaves the choice as it was, and **Download** carries on from what arrived.
Keeping the model before it in use until the download was done was tried
first, and the list then ticked one model while the line said the clips
came from another.

**The line under a name is one line.** It is short enough to fit beside
the list and a button, and anything longer is cut short with the whole of
it in the line's title, because a line that wraps when a button arrives
beside it moves the whole card. What the choice costs, who made a model
and how much it asks of the machine, is on the line. Everything else is
for the info mark. After a model is chosen the page reads the models again,
because the list says which one is in use from them: reading only the
settings once left the list on the model before, so a choice looked as if
it had done nothing.

Its info mark, at the right end of the heading, says what
each way costs and, with a local model chosen, how much memory this
machine has and what that decides. The key goes in the keychain the
moment **Save key** is pressed, not with the rest of the settings, because
it never lands in the settings file. An app opened from Finder has no shell
environment, so this is the only way to give it a key. Before it is kept,
the key is shown to its company, which asks for the list of models and
costs nothing, and while that runs the button says Checking. A key the
company refuses is said in the key's own row, in red, and not kept, so a
wrong key is found where it was typed rather than when the first search
fails. A company that cannot be reached says nothing about the key, so it
is kept. A refusal is one short line: **Anthropic did not accept this
key**, or, for something else copied from the same page, like the key's ID,
**Not an Anthropic key. Those start with sk-ant-**. The field takes it the
way the Mac's password fields take a wrong password: it shakes, keeps what
was typed, selected, with the keyboard in it, so the next paste replaces
it, and Save waits until the field holds something else, since the same
text would be refused again. Without a key the row says **None yet. Get one
at platform.claude.com**, or platform.openai.com, and the address is a link
that opens the page where keys are made in the browser. The app only ever
opens the two addresses written in `engine/provider.go`. A saved key is shown in
short, the way the companies list keys, `sk-ant-api03...MwAA`, its first
twelve characters and its last four. The short form is kept as the
keychain item's comment, which macOS lets the app read without the key,
so showing it never asks for anything. The field is narrow, since what is
typed shows as dots. The trash can beside it removes the saved key, and
asks first, because the app keeps no other copy. Without a saved key it
keeps its room, so the field does not move. A key in `ANTHROPIC_API_KEY`
or `OPENAI_API_KEY`, which an app started from a terminal has, is shown in
short too, with where it comes from in the title, until a key is saved,
and a saved key is the one used. It cannot be removed here.

A key refused in the middle of a search says so in words on the search's
row, and says where the key came from: the saved key, to be replaced in
the settings, or the variable it was read from. The company's own answer
is kept in the episode's `logs` folder, as every refused request is.

**The settings are not left while clips cannot be found.** A model
chosen and not downloaded, a model in the cloud without its key, nothing
chosen, or llama-server missing: going on from any of them is going on to
an app whose every search fails, far from the one place it can be put
right. So a move to another page, from the sidebar or the menu, is refused,
and the card comes into view and shakes, the way the Mac's own password
field does when it will not let somebody in, with the keyboard on the
list, where choosing a model that is here or the one with a key puts it
right. A download on its way holds the app too, because a model is no use
until the last of it has arrived. Only a page still reading what it has
to show does not. The
settings hold the app through `nav.hold` in `lib/state.svelte.ts`, which
every move between pages asks first, and when they hold it is decided in
`lib/finding.ts`, with its tests.

**Downloaded models** is the last row of the card, folded, with how many
there are and the room they take. It is only about that room: opened, it
lists them with their size on disk and a trash can each, quiet until the
pointer reaches it. Removing one asks first in the box over the app,
because fetching it again is gigabytes: **Cancel**, where the keyboard
starts, and **Remove**. While a model is being installed the trash cans
wait, dimmed. A model is not removed while it is being installed. Removing
the model in use lets go of it in the settings too, and the page reads the
settings again rather than saving over that.

**What a search uses stays as it is until it is done**, from the moment it
starts, while it still hears the episode too. Choosing another model in
**Find clips with**, removing a model, or saving or removing the key is
refused while a search runs, and a speech model is not removed while a
search or a clip made by hand hears with it. The list does not open and no
box asks: the card the choice belongs to shakes, the way it does when the
settings may not be left, and the control's title says why. The line under
**Find clips with** says a search is finding clips with it, and its dot
pulses, the way work running somewhere else shows. The settings are read
again when the finding begins, so a model chosen in between would have been
the one the search found with, and a model removed was a file gone from
under it. The Go side refuses the same changes, whatever asks for them,
see `languageLocked` in `setup.go`.

Two other ways of choosing a model were tried before this one and left: a
card of rows with a round mark each, which took a row per model and grew
with every model added, and a row of tiles by size, which does not hold
four models and put names like Largest on models that are only larger than
each other.

A second model arriving by itself never takes the first one's place. When
the settings name none, the one model on the machine is in use by being the
only one, and a download that finishes names it in the settings. A machine
that already has two and none named, from before this was so, says so
under the choice, and choosing one settles it.

**The speech model is the same choice**, **Transcribe with**, though
there is one speech model today, so its list holds one: its size, in the
group that says whether it is here, and the line under it, who made it and
what it hears, or the folder named for it by hand before, or what the
check found wrong with it. Choosing it in the list lets go of a folder
named by hand. Both cards are `ModelCard.svelte`, each with its download
in an `Install` from `lib/install.svelte.ts`, one card used twice. **Download** beside the list fetches one that is not here,
with the same line, beam and fill as the clip model's. Removing the speech
model, from its **Downloaded models**, means the app asks for one again
the next time it starts, because nothing can be transcribed without it.

**Clips** says where rendered clips go, **Save clips to**, next to each
video unless a folder is chosen with **Choose…**, which
opens the system's own folder dialog. **Next to video** goes back to the
default. In a folder chosen here, each video's clips go into a folder
of their own, named after the video's file, so `Folge 12.mp4` renders
into `Clips/Folge 12/`. A rendered clip is named after its words, without
the clip's id, `ich-merke-dass-das-immer-schwer-ist.mp4`. Wherever a clip
goes, a name taken by a file the clip did not write gets a number, the way
Finder gives one, `ich-merke-dass-das-immer-schwer-ist 2.mp4`. A clip already rendered stays where it
went when the folder changes, and its clip still knows it is rendered and
where, see **Where a short went** in
[ENGINE.md](ENGINE.md#where-a-short-went).

**Appearance** holds the **accent colour**, what the app picks things out
in: the chosen clip, the window on the range picker, a button that matters.
It is the Mac's own row of round colours, with the app's purple, `#942192`,
first, and a colour wheel at the end for any other, which opens the app's
colour picker, see **The colour picker** under the workspace, without
presets of its own, because the row before it is its presets. The app's colour is the
only one the interface has: the lighter shade under the pointer and the
wash behind a chosen clip are mixed from it, so changing it moves all
three, and it moves as the colour is picked. The colours burned into a
short, the words, their box and the pill behind the word being spoken, are
set together in the captions column of the workspace, where the video
preview and the clip timeline show them as they are picked. A taste in one
is not a taste in the other. A highlight colour chosen here before is still
the one a search gets until its own is picked in the captions column.

**The tools are the app's own.** The app runs the ffmpeg, ffprobe and
llama-server beside it and no others: not one on the search path, and not
one named in the settings, which it used to run whatever they named. Each
is checked before it runs to be the file the app was built with: `make`
takes the SHA-256 of each tool it puts beside the programs and builds it
into them, and a tool that does not match, or one no sum was built in
for, is not run. A tool that is missing or does not match is said in the
check under **Advanced**, in words, rather than replaced by another.

**The check says which tools these are.** Each of ffmpeg, ffprobe and
llama-server has its row, with the version it says it is beside its name,
the file, its SHA-256, and whether that is the sum built into the app.
**Check again** reads every file again rather than trusting what it read
before, so a tool changed since it last ran is caught by looking, not
only by the next run that refuses it. llama-server says its build, b and
the number, because the build passes the pinned build number to
llama.cpp: a clone of one commit had every server saying it was build 1.

**The tools come with the app.** They are inside it, so an update brings
the ones its build was made with, and there is nothing of them to update
on their own: a version raised in a build script is a new app, and the
next update is the new tools. A customer never runs older tools than the
app they have. The tests and the command line can name others in the
environment, `FRAMEFAIRY_FFMPEG`, `FRAMEFAIRY_FFPROBE`,
`FRAMEFAIRY_LLAMA_SERVER` and `FRAMEFAIRY_ASR_MODEL` for the speech model,
and the app as it ships takes none of them, see `Named` in
`engine/tool/find.go`. On a Mac any program of the same user can set a
variable the next launch of the app reads, and what it named would run
unchecked with the app's access to the person's folders.

**Training data** says how many records there are and has the one trash
can that throws them away, which asks first.

**Advanced** is closed until it is opened, like a disclosure in Finder, and
holds the machinery: the training data folder, and with a model in the
cloud the name of the model the API is asked, for one newer than the list,
each a name on the left and a field on the right. There is no field for
ffmpeg or llama-server any more, see **The tools are the app's own**, and
none for the models: a model is chosen in its own section and spoken of
there and nowhere else, where the user once found the models in six places,
the sections, their info marks, two fields here and two rows of the check.
Empty paths use the same defaults as the command line, which keeps every
flag. Under the paths is what the check looked at, found or not, with the
check's own words and **Check again**, though the check runs again by
itself whenever a setting changes: which ffmpeg, ffprobe and llama-server,
and how many caption faces there are, the
ones the app carries inside itself and the machine's own, `6 built in,
412 from this machine`. The names are the font list's beside the captions,
each in its own face, and were once a wall of a few hundred here. The
models and the keys are said in their own sections, so the check leaves
them out here.

**A path is written one way everywhere**, in full, from the top of the
disk: `/Users/tim/.framefairy/models`, `/Applications/Frame
Fairy.app/Contents/MacOS/ffmpeg`, whatever form the settings file, the
check or the folder dialog handed it over in, see `shownPath` in
`frontend/src/lib/paths.ts`. A path from `~` is written out from the home
folder. Inside the home folder from `~` and the rest in full was tried
first, and the user still saw two kinds of path on one page, 2026-10-28. Only
what is shown changes, what is saved stays as it came.

**Logs** is the app's log, an area of its own between Training data and
Advanced, always open, see [LOGGING.md](LOGGING.md). It says how many
files the log has with the older ones, their size and their lines, and
where the file in use is, and keeps up while Settings is open: the app
sends it again as lines are written, about once a second at most, so a
toast that comes while Settings is open is listed without a reload.
The user asked for the name, for no fold, and for it to keep up, 13 November
2026. The folder button shows it in Finder, the
way Show in folder does for a video in the sidebar, and the trash can
removes every file of the log, the older ones too and nothing else in
their folder, after asking. The app starts a new log with its next line,
which says what went. Under it are the last five toasts the app showed,
newest first, in their own words, with when each came and the video it
was about, read back from the log. A toast runs out after ten seconds,
and this is where one that went unread is read again. Report on a row,
shown while the pointer is on it, opens Report a Problem with the
toast's words written in it, the way the toast's own Report does, the
user's ask of 20 October 2026.

What belongs to the episode being worked on is not here: the caption face,
the size and the height, and how many clips a search looks for and how
long they may be, all sit in the workspace next to the clip, and what is
set there is kept for the next episode.

### Acknowledgements

In the Help menu, which is where apps keep them, rather than on the rail
beside the things making shorts needs. Every piece of other people's work
the app is made of or brings with it,
grouped by where it is: the app, its interface, speech recognition, ffmpeg,
llama-server, the caption fonts, and the models the app fetches from their
makers. A row is the name, the version and the licence, and it opens to what
the licence asks to be said and to the licence's own text. The list is built into the app from
`notices/`, and how it is made and kept complete is in
[THIRD_PARTY.md](THIRD_PARTY.md).

### Report a Problem

**Bugs**, with a bug, at the foot of the sidebar between Settings and
Updates, opens Report a Problem in a window of its own, plan row 2.244.
A window and not a page, so a person can talk about a problem while
they go through it in the app. It opens beside the app's window where
the screen has room, and there is one at a time: Bugs while it is open
brings it forward, and two quick clicks make one window. Bugs wears the
look of the page on screen while the window is open, behind the app's
window too, and not only while it is in front: lit, it says there is a
report waiting, and a click brings it back. Closing the app's window
closes it too. The report window has a title bar of its own, measured
on its own, so with the app's window fullscreen its name still stays
clear of its own buttons. It was in the
Help menu before, where Mac apps keep it, and the user wanted it where a
person looks while working.

One field for what happened, and one row under it: **Dictate**, a
square with the microphone alone, **Attach**, a square with the
paperclip, and **Report**, which saves one zip file on the Desktop,
shows it in Finder and closes the window: what was written, the
pictures, the app's log, the build and the Mac, and the settings, with
the home folder written as ~ and nothing of a video but its file name.
Beside the buttons there is only what went wrong, and why a recording
stopped by itself. What the buttons do shows on them, and the info mark
beside **Report** says how the page works and what goes in a report.
The user found standing lines there, Listening and Saved on the Desktop,
read as news that was not true yet.

**Clear**, then **Report**, the buttons of words on the right as the
buttons of icons are on the left. Clear empties the report,
what was written and every picture and recording. It asks first in the
box over the page, "Everything you wrote and attached will be deleted.
You can undo it with Cmd+Z." Cmd+Z then brings it all back and Cmd+Y
clears it again, as the user asked, until something else is typed, attached
or removed, or the window is closed. The words go as one step of the field's own undo and the
pictures follow it, removed on the Go side the way the bin removes one,
so the app's copies go at the next start or the next report. Report and
Clear are off while there is nothing to report, no words and no
pictures.

Tab goes from the field to Report, then through the pictures and back
to the field, and Shift+Tab the other way, so Enter, Tab and
Enter end a dictation and make the report. The page moves the focus
itself: macOS tabs past buttons unless full keyboard access is on, so
Tab went from the field to the first picture, or with none to nothing
the user could see. Each move asks for the focus ring, because WebKit draws
none on a focus the page moved after a click into the field. Tab pressed
while the last words of a dictation are still written down leaves the
focus on Report once they are in. Report pressed while the last words of a dictation are
still written down says Making at once and waits for them, so they are
in the report. While dictating Tab does nothing: only Enter, Escape and
the microphone end a dictation, as the user asked.

The pictures are for screenshots and screen recordings. They come from
the paperclip's open box, from a drop anywhere on the window, or from a
paste into the field. Ten at most and 10 MB each. A picture is PNG or
JPEG, decoded and written again as PNG, so nothing the file held besides
the picture travels, a place or a camera among it. A recording is what
the usual screen recorders make: a video the app takes,
see [Which files are videos](#which-files-are-videos), which is what the
Mac's own recorder, QuickTime, Windows, phones and OBS make, or WebM,
which the GNOME and KDE recorders and browsers make. It is judged by its
first bytes and then by the ffmpeg the app ships, made to read it as
that kind and nothing else, and copied stream by stream, its picture and
its sound untouched, without what the file said about itself, the
place, the date or the device. Its tile shows a still of its first frame
with its length in the corner, the way Photos and Finder show a video,
and the report holds the recording itself, under `recordings/`, see
`cmd/framefairy-app/recording.go`. The user's first recording was turned
away as not a PNG or JPEG picture. A file that is not a
picture or a recording, or is too big, or would make an eleventh, is not attached and a
toast in the window's top right corner says which and why, "notes.txt
cannot be attached because it is not a picture or a screen recording", see
[Toasts](#toasts). It used to be red text in the row of the buttons,
which wrapped over three lines beside Report, the user found. They show under the card in a
grid of three, four once the window is wide, every tile the same size
on whole pixels and 16 by 10, the picture fitted in. A bin shows on a
tile under the pointer, or on Delete with the tile focused, and the
tile then says Removed with **Put it back** for a moment before the
grid closes over it, the look the clip list uses, `Removed.svelte`.
The bin is the quiet trash can of every list, with no box of its own,
and a shade falls from its corner so it reads on any picture, while the
tile's edge lifts. On a solid grey square it looked pasted on, the user
found.

What is written and attached is a draft, kept in the app's folder
under `report/` as it is written, so closing the window, or the app,
loses nothing. Report lets go of it, and the next report starts empty.
A report a toast's Report started is the one exception: it is let go as
its window closes, and the draft from before comes back, see the toasts
above.
A recording goes with the window: closing it while somebody talks drops
the recording, and what was written down by then stays in the draft as
text. This is on purpose and not the way Stop ends one, which the first
design had. Left running, the next window took it up again, and every
word already said came back grey into the text the draft had kept, the user
found. While a report is being made the field takes no typing, and a
picture dropped or pasted then goes into the next report.
See [LOGGING.md](LOGGING.md), `cmd/framefairy-app/report.go` and
`cmd/framefairy-app/bugs.go`.

**Dictate**, at the left of the same row, is for saying what happened
rather than typing it. It is one piece with the microphone in the
description of a short: `lib/dictate.svelte.ts` is what it does and
`Dictate.svelte` its button. Pressed, it says **Stop** and
wears the beam while the app listens, and the words appear where the
cursor was while they are said. Nothing is written down until the
microphone has been as loud as a voice, 10 dB over a quiet room, since
the speech model hears words in a room where nobody speaks: the user pressed
Dictate and Stop a few times without a word and was given "yeah yeah".
The microphone in the button grows and shrinks with the voice it
hears, so the person sees they are heard. The Go side tells its
loudness ten times a second, and the microphone hangs on a spring that
each reading pulls, worked out every frame, the way the Mac moves what
bounces: it swells with a word, goes a little past it and settles, and
falls back between words with a small bounce under its rest. It grows
from 16 px to 24 px for a raised voice, quickly, in about a tenth of
a second, see `frontend/src/lib/spring.ts`.
Following like a meter's needle, with no bounce and up to 28 px, the user
found it stiff. It grows by a scale from a drawing at its largest
size, so it stays sharp and in its place, and it stays white. The
beam stays the sign that it listens, because running work shows the beam
on the control it was started from.

The field is a textarea. The browser draws its cursor and moves it with
the arrow keys, the way every text field does, and the page writes the
words in where they changed, with `setRangeText`. What
a dictation does to the text is worked out in
`frontend/src/lib/dictating.ts`, in letters and numbers, with unit tests
beside it. The field was a `contenteditable` of the page's own making,
so that the words being heard could be grey. It was rebuilt under the
cursor ten times a second, and on the user's Mac the cursor bounced at the
last line, jumped several lines at a time, went to the top of the
report, and was left drawn on every line it passed (29 October).
Dictated words look like typed ones now, the way macOS Dictation shows
them.

The words after the last pause are still being heard, and change as
more is. A click in them, or a key that moves the cursor into them,
settles them as they stand when the next words come, so the cursor
stays where it was put and a word can be corrected while the person
talks on. Typing in them settles them at once. The Go side is told with
`SettleListening`. Typing right after them, a letter, a paste or
Shift+Enter, cuts the recording there, with `BreakListening`: everything
said before it is written down as a piece of its own and goes in front
of it, however far behind the voice the speech model is, and what is
said next goes after it. What was heard
there stands in until the piece comes, and once the person types in it,
it is theirs and the piece does not replace it. A word typed right
after a word that was said gets a space in front of it. The asks to
settle and to cut go to the Go side one at a time, in the order they
were made, and a cut over silence runs no pass of the speech model.
Typing anywhere else is plain typing, and what is said next still goes
where the last words went. A letter put together from more than one
key, like ü, holds back the words that come meanwhile until it is
done.

The page scrolls the field, by one rule, `frontend/src/lib/reveal.ts`:
the least scroll that shows the cursor's whole line with the padding
round it, and at the last line the padding under it too. An arrow key,
or Ctrl+N, Ctrl+P, Ctrl+F and Ctrl+B, which move the same way in every
Mac text field, puts the line it goes to in view as it is pressed, and an edit puts the
cursor's line in view from where the field was before it, so the browser
finds the cursor in view and never scrolls the field itself. WebKit on a
Mac puts a cursor that went out of view in the middle of the field, so
the field jumped several lines at a time on the user's Mac and then shifted
again as the next words came, and other engines put it at the very edge,
with the padding hidden (30 October). Where the cursor is drawn is
measured in a copy of the text laid out like the field's,
`frontend/src/lib/caret.ts`. Whenever the page scrolls the field, it
has WebKit draw the cursor again, by giving it the same colour said
another way. WebKit draws the cursor again only where its place on the
screen changed (`recomputeCaretRect` in its `FrameSelection.cpp`), and
a cursor that moves a line while the field scrolls that same line keeps
its place: the old one stayed drawn on the line it left, and the user saw
cursors on every line the field scrolled past (30 October).

The field follows the words the way a terminal follows its output:
while its end is in view, it stays at its end as words come at the end
of the report, wherever the cursor is. Scrolled away, by the wheel or by
a key that takes the cursor up past the top, it stays where it was put,
as the user asked (30 October). Words said in the middle of the report keep
the cursor that goes with them in view, while it was in view, as they
push it down. Pressing Dictate, Stop or Attach with the
mouse leaves the focus in the field: in WebKit the press took it to
nothing and the page gave it back, so the field's ring flashed. When a
dictation ends or the pictures from Attach are in, and the focus is on
nothing all the same, it goes back to the field, the way a Mac app
gives it back when a panel closes. Attach once left it on nothing, and
Tab and the arrow keys did nothing after.

The page keeps the field's undo, see `frontend/src/lib/undo.ts`. The
browser's own took out the wrong letters once text came in that was not
typed, and Redo put letters in twice, in Chromium and in WebKit alike.
Words that come in move the steps after them, so Cmd+Z and Cmd+Y while
talking undo and redo only what was typed, and go no further back than
the start of the dictation. A run of typing is one step, and a new line
is one of its own. **Stop** or Enter keeps all of it, the last piece a
moment later, and everything from the start of the dictation is then
one step that Cmd+Z takes back and Cmd+Shift+Z brings back again. The
cursor stays where the person has it while the last piece is written
in, and what is typed right after the words meanwhile still goes after
them: the user pressed Enter at once after ending a dictation, for a new
line, and the cursor was put back in front of it.
Escape keeps it too, the way it ends
Dictation on a Mac. It removed everything said once, as on claude.ai,
and the user lost a long report to an Escape meant for the app, with nothing
Cmd+Z could bring back. It also
stops by itself, keeping what was said, after 2 minutes without a word
or once a recording is 10 minutes long, and says why under the field
where the problem would be. Stop pressed while it does that gets every
word all the same. Two short notes going up sound once the microphone
picks up sound, and the same two going down when it stops, however it stops, so a
person talking while they look at the workspace hears that they are
heard and that it is over. macOS Dictation, Siri and the Google
Assistant do the same, so the pair needs no learning. They are two soft
sine notes a fifth apart, E5 and B5, made by the app rather than played
from a file, see `cmd/framefairy-app/chime.go`. The app plays them, not
the window, on the speakers the system chose, opened once the microphone
hands over sound that is not silence, and the stop sound before the microphone is let go of.
Bluetooth headphones that record carry sound another way while their
microphone is open, and a start sound played before it opened, as the
window did, was lost in the change, while the stop sound was heard.
While they change over, the microphone hands over silence, so a sound
played at its first silence was lost too.

The app records, not the window, through malgo, see
`cmd/framefairy-app/listen.go`: WKWebView on macOS would ask for the
microphone in a box of its own on every launch, naming the page as
wails://wails. The app gets the one prompt from macOS, with the words of
`NSMicrophoneUsageDescription`, and macOS remembers the answer. A Mac
that said no hands the app nothing but zeros, and after 2 s of them the
page says where to allow it, while it goes on recording, since the
prompt may still be open. It hears with the speech model the app keeps
loaded, see engine/speechhost.go, so the first words come with no load
and no second copy is held beside it. While a transcription runs, the
two share its copies, a piece at a time each.
About every 0.4 s while somebody speaks it writes down again what
followed the last pause,
`engine.Settled` says where that is, and a stretch with no pause is
settled before it is 12 s long, so words do not change far behind the
person. It hears what was said and one pause after it, never the
silence beyond, and is asked only when something new was said and once
more when a whole pause follows, which settles it. While nobody speaks,
nothing changes: it heard words in the silence and changed the words
before them while the user said nothing. It is given the 5 s before that pause
too, and everything after it, and the words are told apart by when they
start, so a pause in the middle of a sentence gives it no full stop and
the words after it no capital. Each `dictation` event carries every
settled piece, so one the window misses costs nothing. The log says how
long the recording was, how many words came of it and how long the
speech model took, never what they were, see [LOGGING.md](LOGGING.md).

## Where things are kept

- **Models:** in `~/.framefairy/models`. A speech model is a folder, a
  language model is one `.gguf` file. Neither is part of the app, so the
  app fetches them: the speech model by itself on the first run, a language
  model when somebody picks one. See [PACKAGING.md](PACKAGING.md).
- **The API keys:** in the macOS keychain, one item for each company,
  **Frame Fairy: Anthropic API key** and **Frame Fairy: OpenAI API key**,
  under the account `framefairy`. Never in a file. They are kept through
  the Security framework, so a key never passes through a command line,
  where any other program could see it while the command ran, and the
  item's access list names Frame Fairy: another program asking for the key
  gets a box from macOS first. Whether a key is there is asked without
  reading it, so opening the settings never asks for anything, and saving
  one never asks either, because an app may always write an item of its
  own. Until the app is signed with a Developer ID, every new build is a
  new app to the keychain, so a key saved by one build and read by a later
  one asks once whether the later one may use it, which **Always Allow**
  answers for that build. A key saved and used by the same build never
  asks. The first keys were kept with the `security` command, under
  `anthropic-api-key` and `openai-api-key`, where anything could read them.
  A key found there is moved into the app's own item the first time it is
  used, and the old item removed. `ANTHROPIC_API_KEY` or `OPENAI_API_KEY`
  in the environment stands in when no key is saved. The command line
  reads the environment first, which is how it is given a key, and the app
  reads the saved key first: an app started from a terminal has the
  terminal's environment, and an old key in it would otherwise win over
  the one just saved, without a word.
- **Settings and the episode list:** plain JSON files in
  `~/Library/Application Support/FrameFairy` on macOS, `%AppData%\FrameFairy` on
  Windows and `~/.config/FrameFairy` on Linux.
- **Everything about an episode:** next to it in `<episode>.framefairy/`, the
  same folder the command line uses. See [CLI.md](CLI.md#run).
- **Word corrections and removed words:** in each clip's plan entry,
  `corrections` and `removed_words`. They change what that clip's
  captions show, never the stored transcript or another clip.
- **A copy of each video's transcript and clip sets:** in
  `~/.framefairy/kept/`, by a fingerprint of the video's content, see
  **What comes back** above.
- **Training records:** in `~/.framefairy/training/`, one folder for the
  records of all episodes together. The app writes them and shows nothing about them. See [TRAINING.md](TRAINING.md).
- **The app's own log:** `~/Library/Logs/Frame Fairy/app.log` on macOS,
  where the Console app shows it, and `Frame Fairy/logs/app.log` in the
  user's cache folder elsewhere. It says enough that a fault is found by
  reading it, not by trying again. Each line is one JSON object with its
  moment, to the millisecond, its level, the run of the app, the video
  it is about where there is one, and where it came from, see
  [LOGGING.md](LOGGING.md):
  - `app`: each start, with its build.
  - `wails`: what Wails, which runs the app's window, says from info up.
  - `jobs`: each search, render and install starting and ending, with
    how it ended and how long it took.
  - `window`: the window's warnings and errors and anything thrown and
    not caught, the window going hidden and shown, the space bar with
    where the keyboard was and which workspace could hear it, where a swipe or a pinch on the clip
    timeline took the view, calls to the Go side that failed, took
    longer than half a second or came more than 60 in a second, which
    workspace is asked for and in front, each step of a workspace
    opening and what it still waits for when it is slow, and each step
    of the video preview: the canvas, what it plays, the sound card,
    the first frame, every play and pause with how it went, and what a
    play that does not start waits for.
  - `files`: every read of the video's file, every stream of frames or
    sound opened and closed, the first pull of each, a slow one and one
    that ended it, and the episode's decoder held, let go and closed.
    Every other pull is a trace line.
  - `decoder`: the episode's decoder starting and stopping, what it
    found in the file, whether it decodes on the graphics chip, every
    place it was moved to and how long its first frame took, the chain
    a frame goes through and ffmpeg's errors.

  Every click and every key that is not typing is an act, a line of its
  own with an id that every line it sets off carries, see
  [LOGGING.md](LOGGING.md#acts).
  The window sends its lines a quarter of a second after it says them,
  so they can stand a little after the Go side's lines of the same
  moment. Every line from debug up is always written. Trace lines, one
  for every pull of frames, are kept in memory, the last 8000, and a
  report of a problem carries them. The log is at most 10 MB, with
  three older files compressed beside it. It is the log plan row R.8 asks
  for, and a report of a problem will carry it. See
  `cmd/framefairy-app/applog.go` and `frontend/src/lib/said.ts`.

The app only shows files that belong to an episode in its list. It finds
Homebrew's ffmpeg and llama-server even when it is started from Finder.

## How the app is built

| Part | Where | What |
| --- | --- | --- |
| Go side | `cmd/framefairy-app/` | the app's window, the calls the interface makes, the job queue, settings |
| Interface | `frontend/` | Svelte 5 and TypeScript, no Go |
| Built interface | `cmd/framefairy-app/dist/app/` | made by make from `frontend/`, embedded into the program, not in git |

The Go side uses Wails v3, pinned to the version `go.mod` names. The interface calls the
methods of the `FrameFairy` type by name, through the typed wrappers in
`frontend/src/lib/api.ts`. The type is declared in
`cmd/framefairy-app/main.go`, and its methods sit in files by what they
are for, named like their tests: `library.go`, `media.go`, `views.go`,
`words.go`, `edits.go`, `chosen.go`, `training.go`, `settings.go`,
`setup.go`, `jobs.go`, `search.go` and `updates.go`.

The built interface lives next to the Go code because Go can only embed files
from its own folder. It is generated, so never edit it by hand.

### Changing the interface

```
make run
```

make notices the change, installs the interface's packages if they are
missing and builds the interface before the app. `make test` also checks the
interface's types.

| Folder | What |
| --- | --- |
| `frontend/src/screens/` | the workspace, settings, updates and acknowledgements |
| `frontend/src/components/` | player, timelines, clip list, work in hand |
| `frontend/src/lib/` | calls into Go and the shared state |
| `frontend/src/app.css` | colours, sizes and the base styles |

## Tests

```
make test
```

They cover the job queue, waiting for the transcript and the frames route.
The one that transcribes is skipped when ffmpeg is missing.
