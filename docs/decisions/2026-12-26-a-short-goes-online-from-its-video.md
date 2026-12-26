# A short goes online from its video

26 December 2026, for the issue of uploading shorts to YouTube and Instagram.

## The problem

A person renders a short, finds it in Finder, opens YouTube in the browser, drags it in, thinks of a title and a description, and does all of it again for Instagram. They asked for this inside the app, with these words:

> The preview frame slides to the side, opens up the space for title and description, scheduling, etc. And then the clip timeline turns into the calendar schedule. The important part here, though, is that title and description are automatically generated at first. We can just make it so that we upload on demand. As a result, the links to the reels and shorts online should be shown somewhere. And the settings need to take the API keys for YouTube and Instagram.

What the two services allow decides much of it:

- **YouTube** takes no plain key for an upload. It wants a client ID and a client secret from the person's own Google project, and a sign-in in the browser. It keeps a private short and makes it public on a day it was given.
- **Instagram** takes a token of the person's own Meta app and a file from this machine. It keeps nothing: what it is given is posted at once, so the app has to be open on the day. When its answer is lost, the reel may be out all the same.

So three new things need a home: what opens an account, what a clip says online and where it is there, and the work that brings the two in step.

## Five simulations

### 1. Where state lives

What a clip says online is part of the clip, so it goes into the plan, written by `editPlan` like a title or a crop.

- Moves: four fields in the clip, and one more kind of edit.
- Undo works on the plan as it was before and after an edit. A press of Undo after an upload would take the link of a short that is online out of the app, and a second upload would put it there twice.
- A plan is read again and checked on each edit, and the whole of it on each step of an upload.

### 2. What changes together

The words, the day and the links change together and with nothing else of the clip. They get a file of their own in the video's work folder, the engine reads and writes it, and an upload is a job in the queue the app has.

- Moves: one file, `uploads.json`, held by the video's `Episode` like its plans, and one more job.
- It is found where everything else of the video is, it is kept when a video is removed and comes back with it, and Undo never sees it.
- The days of all videos together are read from as many files as there are videos. Each is small and is kept in memory by its stamp.

### 3. Who may know about whom

The calendar shows the shorts of every video, so it owns them: one list for the library in the app's config folder.

- Moves: a store of its own in the app's Go side, and the rules of an upload with it, where the command line cannot reach them.
- A video removed, renamed or opened on another Mac takes its folder with it and leaves its links behind. The list has to be told of each, which is the second copy the architecture warns of.

### 4. What runs together

The day has to be kept when the app is closed, so a small program of its own waits for it and posts.

- Moves: a program that starts with the Mac, is signed, updated and stopped with the app, reads the keychain and the work folders, and needs a lock against the app doing the same.
- It is only for Instagram, YouTube keeps the day itself. On a Mac that sleeps or is off it helps nobody.

### 5. What a test has to build

A test should need no account and no network. A server of ours would hold the sign-ins and the days, and the app would send it a short and be done.

- Moves: a server that holds the tokens of every customer and their shorts. That is a different product, and it needs the review of both companies.
- What stays of it is the idea at its edge: the app speaks to a service through one small interface, and a test hands it one of its own.

## What converges

- **2 is the home of the state.** Undo decides it against the plan, and a removed video decides it against a list for the library.
- **From 5, one interface, `upload.Service`**, that both services answer to, and one, `engine.Accounts`, that says which are connected and opens them. A machine a test makes has none, so no test reaches a person's channel.
- **From 4, only the question**: what happens on a day the app is closed. The answer is said where the day is picked: YouTube keeps the short, Instagram gets it as soon as the app is open again.

Dropped: the plan, the list for the library, the program of its own and the server.

## The decision

| Layer | What | Holds |
| --- | --- | --- |
| `engine/upload/` | what YouTube and Instagram are asked, and what they answer | their addresses, their steps, a file sent in one go and carried on after a break. Nothing about a video, a clip or a keychain |
| `engine/accounts.go` | `Accounts` on the `Machine` | which account is connected, and what opens it, one keychain item for each service. Its name is read without the secret |
| `engine/uploads.go` | `uploads.json` in the `logs` folder of the work folder | for each clip its title and description, what was proposed for them, the day, and for each service the id, the link or why it did not work. It decides what still has to be done, for the app to do |
| the app's Go side | a job that brings one clip in step, and a look at what is due | nothing of its own. What is due is worked out from the files each time |
| the interface | the panel beside the short, the days in the clip timeline, the accounts in the settings | what a hand is typing |

Five rules carry it:

- **Asked, then brought in step.** Pressing Upload writes down what is wanted. One job compares that with what is online and does what is missing: upload, move, take off. A job cut off by the app closing is no special case: the same comparison finds what is left.
- **Never twice.** The id is written down the moment a service gives it. Instagram's answer can be lost after the reel is out, so what it calls the reel is written down before it is posted, and the next try asks what became of it first. YouTube's can be lost the same way, so a short goes there as private, with its title and the time noted before, is looked for there by the next try, and is made public once its id is written down.
- **Nothing goes out that nobody pressed.** The title and the description are proposed by themselves. The upload is always a press, and on a day the press was the one that set it.
- **Taking off never gives up.** A short that waits at YouTube goes public on its day by itself. So a failed try to take it off is made again until it worked, while a failed **Upload now** waits for a press.
- **Nothing is asked of a service while nobody uses it.** Whether an account is connected is read from the keychain without its secret. No service is reached before a person connects one.

## What follows

- A title and a description are written by the model that finds the clips, in one small question of its own, so the prompt that finds clips and its version stay as they are.
- What a person uploads was published, the strongest signal there is for a clip, and it is recorded as such.
- The app holds no client of its own at Google or Meta. A customer makes theirs, which is a dozen steps. A sign-in with one press needs an app of ours that both companies have reviewed, and changes only `engine/accounts.go`.
- A third service is a row in the table of `engine/accounts.go` and a file in `engine/upload/`.
