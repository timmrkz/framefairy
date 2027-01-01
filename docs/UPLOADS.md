# Uploading shorts

The app puts a rendered clip on YouTube as a Short and on Instagram as a
reel, with a title and a description it wrote, at once or on a day. Why
it is built the way it is, is in
[the decision record](decisions/2026-12-26-a-short-goes-online-from-its-video.md).

## How a short goes online

`uploads.json` in the logs folder of the video says what is wanted for
each clip: the title and the description, the services, the day, and
whether it was asked for at all. `Upload.Next` in `engine/uploads.go`
works out what each service still needs for that: nothing, wait for the
day, upload, change what is there, or take it off. `Project.SyncUpload`
does it, one service after the other, and writes down each link as it
gets it. A press only changes what is wanted. So an upload cut off by
the app closing is carried on when it opens again, and nothing is
uploaded twice.

In the app, `followUploads` in `cmd/framefairy-app/uploads.go` starts the
next job for a clip, and is called after a press, after a job, when a
file changed, when the app opens and when a day comes:

1. A clip with no short yet is rendered. So is one that was changed
   since, so what goes online is the clip as it is now. The plan notes
   what each short was made of, `made` beside its name, see `madeOf` in
   `engine/episode.go`. When the render fails, the short from before the
   change does not go in its place, and the clip has to be uploaded again
   by hand. A short YouTube already has for its day is not sent again:
   take it off its day and put it back to replace it.
2. A clip with no title gets one, by the model that finds clips, in the
   lane of finding. The prompt is `engine/prompts/upload.txt`. The words
   are written when the Upload panel is opened, or when a clip is put on
   a day, and never before, so a search does not wait for them. Words a
   person typed are never replaced.
   When the model cannot write any, the clip's name in the clip list is
   the title, so the short can go out all the same.
3. The short is uploaded, in a lane of its own, one at a time.

YouTube takes a short right away and shows it on its day by itself. The
short goes there as private, and only once its id is written down it is
made public or given its day. When the app closes or the connection
breaks in between, the next try finds that private short by the title and
the time the upload began, and goes on with it instead of sending a
second one. An upload called off takes it off again.

Instagram has no such thing, so its reel is uploaded on the day, by the
app, which has to be open. If it was not, the reel goes out as soon as
the app opens.

What a service refuses is kept with the clip and said in the panel and
in a toast. What happens then depends on what was asked for:

- **Upload now** is not tried again until the person presses it again. A
  short that goes public an hour later, when nobody waits for it, would be
  a surprise.
- **A short with a day** is tried again every ten minutes when a line was
  down, a service was busy or its account was not connected. Connecting
  the account tries it at once.
- **Taking a short off** is tried every ten minutes until it worked,
  because otherwise it would go public on its day all the same.

When a clip is removed, its short comes off its day. Put back before that
day, it has it again. Put back later, nothing goes online by itself. The
same holds for a video that is removed and added again. A second copy of
a video whose first one is in the app has the words and the links and no
day, so its shorts do not go out twice.

Removing a whole video from the app does not reach YouTube: a short that
is there for its day still shows on it, and Instagram gets nothing. The
box that asks before removing says so and how many there are.

A short that is online stays there: neither removing the clip nor
Cancel takes it off. Switching its service on again uploads it once
more, for a short that was changed and rendered again.

## The title and the description

YouTube has two fields, a title of up to 100 characters and a
description. A reel has one text, its caption, of up to 2200, and no
title. So Instagram gets the title as the first line, an empty line, and
the description under it, `caption` in `engine/upload/instagram.go`. The
description goes online with at most 2000 characters,
`DescriptionLength`, so the two always fit and nothing is cut off at
Instagram. A longer one, after a long dictation, is kept whole in the
panel to be polished or shortened. The count over it turns red, and
Upload says it is too long rather than cut it. One made too long on its
way to a day is cut as it is sent, `Upload.Goes`.

What is typed and dictated is kept a moment after each change as `draft`
in `uploads.json`, beside the description and not as it, so nothing goes
online half said. Leaving the field makes it the description. When the
app closed first, the panel takes the draft up as it is opened again,
`Upload.TakeDraft`.

**Polish** has the model rewrite a description a person typed or
dictated, `Project.PolishUpload` in `engine/uploadwords.go`, with the
prompt `engine/prompts/polish.txt`. It is asked to keep every fact, the
opinion, the feeling and the language, and to add nothing. A hashtag, a
name with an @ or a link the model leaves out all the same is put back
at the end, `keepMarks`. The description from before is kept as
`unpolished` in `uploads.json` until a person goes back to it, and one
that was changed while the model wrote is never replaced. An upload that
waits for a polish is taken back when the polish is stopped or fails,
`Upload.NotNow`, so the words from before never go online in its place.

## Connecting the accounts

Under **Uploads** in the settings, once for each service. Everything
typed there goes into the keychain, `engine/accounts.go`, and only after
the service took it. The names of the buttons are as Google and Meta had
them in December 2026.

### YouTube

An API key can only read from YouTube. An upload needs a client of your
own Google project and one sign-in in the browser.

1. Make a project at [console.cloud.google.com](https://console.cloud.google.com)
   and enable **YouTube Data API v3** in it.
2. Set up **Google Auth Platform** for **External** users.
3. Under **Audience** press **Publish app**. Without it, Google signs the
   app out every seven days.
4. Under **Clients** create a client of the kind **Desktop app**. It has
   the client ID and the client secret.
5. Paste both into the settings and press **Connect**. The browser opens.
   Google warns that it has not verified the app, which is your own
   project, so choose **Advanced** and carry on.

An own project has an own allowance, about a hundred uploads a day.

For years YouTube kept every short private that came from a project
Google had not checked. Reports from November 2026 say that has ended for
new uploads. The app does not rely on it: it reads back who sees the
short, and when YouTube kept it private it says so, with the link, so it
can be made public there by hand.

### Instagram

The account has to be public and a **Business** or **Creator** account.

1. Make an app at [developers.facebook.com](https://developers.facebook.com/apps)
   with the use case **Manage messaging & content on Instagram**.
2. In the use case open **API setup with Unified login** and create a
   configuration with a **system user token** that never expires, your
   Instagram account, and the permissions `instagram_basic` and
   `instagram_content_publish`.
3. Generate the token, which starts with `EAA`, and paste it into the
   settings.

A token that starts with `IG` comes from Meta's other login. It can only
have Instagram fetch a video from the web, and a short is on this
machine, so the settings refuse it and say why.
