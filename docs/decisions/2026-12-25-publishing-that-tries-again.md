# Publishing that tries again

In 29 words: every run of the publishing looks at every channel and
publishes what is not up yet. So a build GitHub or Apple let down goes up
with the next run, by itself.

## The problem

The user, 24 December 2026: "implement all of the changes that make the
update mechanism better and faster and more reliable". This is the part of
it that runs on GitHub. Read in the code as it was:

- **A run published one build, the one whose end started it.** GitHub drops
  such a start now and then, gives a job no machine, or answers a request
  with an error. That build was then never published, and nothing looked
  for it again until somebody pushed.
- **One failed request was final.** Nothing asked GitHub twice, and the
  commit was marked as if the build itself had been refused.
- **A file was replaced by removing the old one first.** An upload that
  failed then left neither, and a channel had no entry at all.
- **A build waited for its patches.** They went up before the entry, tens
  of files, though an app that finds a patch missing takes the whole file
  instead.
- **While a build was being signed the page said it was being built**, and
  an open pull request with no build yet was not on the list.

## Five simulations

### 1. Who may know about whom: a retry around every step

Each step of `publish.yml` runs its command again when it fails.

- Layers: unchanged. Names that cross: none.
- What moves: loops of shell, which this repository keeps out of its
  workflows, or a third-party action beside the keys.
- Cost: small. But a run GitHub never started has no step to run again,
  and nobody can tell a refusal from a failure of GitHub's.

### 2. What changes together: a run looks at everything

The run asks for each channel what its newest finished build is and what is
up, and publishes the difference, one job a channel at the same time.
Whatever started it does not matter.

- Layers: unchanged. Names that cross: the interface to GitHub gains "the
  newest finished build of a branch" and "the publishes under way".
- What moves: `publish-plan` becomes `publish-waiting` and `publish-next`.
- Next changes: a new reason to run, by hand say, needs no new code.
- Cost: about twenty requests to GitHub for each end of a build.

### 3. Where state lives: a list of work left, in the release

A run writes what it could not publish into a file, the next one reads it.

- Layers: unchanged. Names that cross: the file, read and written by every
  run at once, so it needs a lock GitHub does not have.
- Cost: a second record of what the release and the commits already say,
  which can be wrong about both.

### 4. What runs together: a clock

As 2, and also every half hour.

- Layers: as 2.
- Cost: 48 runs a day that find nothing, and this repository runs no
  workflow by the clock to make up for a missing event. What it adds is
  the case where nothing at all is built after an outage.

### 5. What a test has to build: a service that watches

A small server hears GitHub's events and starts what is missing.

- Layers: a new part outside the repository. Names that cross: a token that
  can start workflows.
- Cost: something to run, pay and keep safe, to watch something that is up
  nearly always.

## What converges

- What is up and what is built is asked of GitHub each time, never kept: 1,
  2 and 4.
- A refusal is told apart from a failure, or a refused build is tried for
  ever: 2, 3, 4 and 5.
- Requests that fail are asked again inside the tool, not in the workflow:
  2, 3 and 4.
- Something has to start the next run: 2, 4 and 5.

## The decision

Number 2. In place of the clock, a run in which a job failed starts one
more run, once.

```
publish.yml   plan       which channels wait            publish-waiting   next.go
              publish    one job a channel              publish-next      next.go
                         check, sign, upload, mark
              signing    the list, beside publish       channels          channels.go
              rebuild    a build that lost its machine  build-again       again.go
              list       the list, whenever a build ends
              again      one more run after a failure   publish-again     next.go
GitHub        every request, asked again                                  github.go
```

- **Every request is asked again** after 2, 10 and 30 seconds when GitHub
  does not answer or answers with an error of its own. A request that would
  make a second issue or comment is not.
- **A file is replaced once the new one is there.** It goes up under
  another name first. The piece of an update is named by what it holds, so
  one that is there already is never sent again.
- **A refusal stands, a failure does not.** The commit's status says which:
  `Not signed` for a build that was refused, which only a push or a run by
  hand with retry tries again, and `Not published` for a step that broke,
  which the next runs try again, three times and then once an hour at most.
- **No Mac is asked for twice.** A channel whose publish waits for a Mac is
  left out, because that job asks what is newest once it has one.
- **A publish that got no Mac is a failure too.** GitHub calls it
  cancelled, so the job `again` looks for that word as well.
- **A pull request takes only builds made after it opened.** An earlier one
  from the same branch left builds that say its own number.
- **A build that lost its machine is made once more**, while its commit is
  still the newest of its branch.
- **The patches go up last**, and one that does not is a warning.
- **main is taken from a push alone.** A pull request opened from main into
  another branch gives a run GitHub says is of main, with that branch's
  code in it. Looking for the newest build of main would have taken it.

## What follows

- After an outage longer than the tries of two runs, a build waits for the
  next build of any channel to end. With one build a day that could be a
  day. Starting `publish.yml` by hand does it at once, and a build made on
  the Mac needs none of this.
- Two more short jobs on Linux for each build that is published, `signing`
  and, only after a failure, `again` or `rebuild`. None is waited for.
- It was wrong if a finished build is ever found that no later run
  published, or if runs start each other in a chain.
