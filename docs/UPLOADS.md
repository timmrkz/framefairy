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

1. A clip with no short yet is rendered.
2. A clip with no title gets one, by the model that finds clips, in the
   lane of finding. The prompt is `engine/prompts/upload.txt`. The words
   are written after each render once an account is connected, and when
   the Upload panel is opened. Words a person typed are never replaced.
   When the model cannot write any, the clip's name in the clip list is
   the title, so the short can go out all the same.
3. The short is uploaded, in a lane of its own, one at a time.

YouTube takes a short right away and shows it on its day by itself.
Instagram has no such thing, so its reel is uploaded on the day, by the
app, which has to be open. If it was not, the reel goes out as soon as
the app opens.

What a service refuses is kept with the clip and said in the panel and
in a toast. It is not tried again until the person presses Upload again.

A short that is online stays there: neither removing the clip nor
Cancel takes it off. Switching its service on again uploads it once
more, for a short that was changed and rendered again.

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
