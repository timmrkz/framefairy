// The steps of the sequences about the clip list: cards, clips made,
// removed and put back, and the shorts rendered from them. Each is said
// above it, a list with its name first. walkSequence in ../sequences.mjs
// walks it, and hands it the walk so far, the step's argument, what the
// caption box showed before it and the step's name. A sequence of any
// folder can take it. Below them the helpers only these steps use. See
// docs/TESTING.md.
import { existsSync, mkdirSync, readdirSync, realpathSync, rmSync, writeFileSync } from "node:fs";
import { basename, dirname, extname, join } from "node:path";
import { ask, caughtUp, chosen, clickOnTrack, clipList, control, engineState, episodeOn, foldsDone, fromSidebar, handles, high, hold, holdClock, letClockGo, letHeld, middle, news, nextNews, nextPaint, overlay, pageUntil, playUntil, holdSound, pressHead, pressMark, pressPlay, realFrames, recordFrames, runClock, seenUntil, settle, reload } from "../bridge.mjs";
import { clock } from "../../../src/lib/clock.ts";
import { canLook, changesOf, clickCard, clickedFromAhead, halfOf, newCards, pieceCount, rate, restAhead, shortOf, shotClips, url } from "../common/steps.mjs";

export const steps = {
  // ["make while paused", key]
  //                    the same with the video paused, and no play
  // ["make while playing", key]
  //                    clicks the clip timeline before the clip, which
  //                    puts the playhead on the video, presses the space
  //                    bar, and a second and a half into the play presses
  //                    "i" or "o", Mark In or Mark Out, which makes a clip
  //                    there while the episode plays on. It reads what the
  //                    clip timeline and the video preview show on every
  //                    animation frame until the clip made is written and
  //                    chosen, and two seconds after, then pauses
  // ["make with its answer late", key]
  //                    the same as made while paused, with the answer to
  //                    the press held until the clip is written and the
  //                    app has heard so, the way a busy machine hands it
  //                    back, and the clip made is chosen once it comes
  async "make while playing"(walk, arg, s, what) {
    const { page, watch } = walk;
    const playing = what === "make while playing";
    const late = what === "make with its answer late";
    const held = "MakeClip";
    const g = await handles(page);
    if (g.start.x - g.track.x < 40) {
      walk.wrong = "there is no room on the clip timeline before the clip";
      return;
    }
    await clickOnTrack(page, (g.track.x + g.start.x) / 2, high(g.track));
    await settle(page);
    const path = await episodeOn(page);
    const was = (await overlay(page)).card;
    const stop = await recordFrames(page, 1 / (await rate(page)));
    await page.evaluate(() => document.body.focus());
    // The play's waits are in the episode's time, read off the
    // playhead, see playUntil, from a play that stood at its start while
    // the app settled on the space bar, see pressPlay. The play is held
    // where it is in the frame the second and a half is up, while the
    // press comes, and let go once the app has settled on it. Not held, a
    // busy runner played on into the clip in the five seconds the press
    // took to come, and O in a clip makes none, so the walk waited for
    // good on a clip that was never asked for.
    let standing = false;
    if (playing) standing = (await pressPlay(page)) && (await playUntil(page, { most: 1.5, hold: true })).playing;
    let before, seen;
    if (late) {
      before = new Set((await ask(page, "Jobs")).map((j) => j.id));
      seen = await news(page);
      await hold(page, held, true);
    }
    // I or O on a playhead inside a clip makes none, as it should, and the
    // waits below then waited for good on a clip never asked for, issue
    // #701. The walk fails at once and says where the playhead was.
    const pressed = await pressMark(page, arg);
    if (standing) {
      await settle(page);
      await holdSound(page, false);
    }
    if (!pressed.asked) {
      const clip = (await ask(page, "Clips", path)).find((c) => c.key === was);
      const from = clip ? `, the clip chosen runs ${clip.start.toFixed(2)} to ${clip.end.toFixed(2)} s` : "";
      walk.wrong = `${arg} made no clip: the press asked for none, with the playhead at ${pressed.at.toFixed(2)} s${from}`;
      if (late) await letHeld(page).catch(() => {});
      await stop();
      return;
    }
    if (late) {
      // Until the job the press set going is over and the app has heard
      // it, each look woken by the next news of a job.
      for (;;) {
        const job = (await ask(page, "Jobs")).find((j) => !before.has(j.id));
        if (job && job.state !== "queued" && job.state !== "running") {
          await caughtUp(page, url, [job]);
          break;
        }
        seen = await nextNews(page, seen);
      }
      // The frames the app draws with the clip written and the pick on
      // its way are recorded.
      await nextPaint(page, 2);
      await letHeld(page);
    }
    // Until the card chosen is a clip the engine has written, the one
    // made, which is not the one chosen before, and the clip list shows
    // it as a clip. A card has its clip's name from the start, #777, so
    // the name alone does not say it was written, nor that the list has
    // read it.
    const chosenCard = async () => {
      const card = (await overlay(page)).card;
      if (!card || card === was) return "";
      const shown = await page.evaluate(
        (key) => [...document.querySelectorAll("aside ol li[data-key]")].some((li) => li.dataset.key === key && !li.classList.contains("next")),
        card,
      );
      return shown && (await ask(page, "Clips", path)).some((c) => c.key === card) ? card : "";
    };
    let written;
    if (late) {
      // Nothing more is to come from the Go side, so once the app has
      // done what the answer set going, the clip made is chosen or it
      // never will be.
      await settle(page);
      written = await chosenCard();
      if (!written) {
        walk.wrong = "the clip made was written before the press had its answer, and it was never chosen";
        return;
      }
    } else written = await seenUntil(page, url, chosenCard, (card) => !!card);
    // And two seconds more of the play. Paused, until the app has done
    // all the clip made set going and the picture stands, and the
    // frames drawn then: a clip dimmed after it was written is dimmed
    // by then, and nothing is on its way to dim it later.
    if (playing) await playUntil(page, { most: 2 });
    else {
      await settle(page);
      await page.evaluate(() => window.__standing());
      await nextPaint(page, 2);
    }
    await page.evaluate(() => {
      if (document.querySelector('button[aria-label="Play"]')) return;
      const key = { key: " ", code: "Space", bubbles: true, cancelable: true };
      document.body.dispatchEvent(new KeyboardEvent("keydown", key));
      document.body.dispatchEvent(new KeyboardEvent("keyup", key));
    });
    await settle(page);
    // Where the clip made starts, which the playhead goes to while paused.
    const made = (await ask(page, "Clips", path)).find((c) => c.key === written);
    const start = made?.segments?.[0]?.start ?? made?.start ?? NaN;
    walk.made = { playing, was, written, start, pressedAt: pressed.at, overlays: (await stop()).overlays };
    await watch.step("play", s);
  },
  // ["render"]         presses Render and waits until the short is written
  async render(walk, arg, s) {
    const { page, watch } = walk;
    const on = await chosen(page);
    await pageUntil(
      page,
      (r) => {
        const b = document.querySelector(r);
        return b && !b.disabled && b.textContent.trim().startsWith("Render");
      },
      "button.render",
    );
    const renders = async () => (await ask(page, "Jobs")).filter((j) => j.kind === "render" && j.episode === on.path);
    const before = (await renders()).length;
    let heard = await news(page);
    await page.locator("button.render").click();
    // Until the render has ended, read each time a job has news.
    let job = null;
    for (;;) {
      job = (await renders()).slice(before).find((j) => j.state === "done" || j.state === "failed") ?? null;
      if (job) break;
      heard = await nextNews(page, heard);
    }
    if (job.state !== "done") walk.wrong = `Render failed: ${job.error}`;
    // And until the interface has heard that news too, which is where
    // the Render button reads that the render ended.
    await caughtUp(page, url, [job]);
    await watch.step("render", s);
  },
  // ["carry it onto a day"]
  //                    connects YouTube and Instagram, shows the days in
  //                    the place of the waveform and carries the chosen
  //                    clip's card onto the fourth. It is there, its card
  //                    says the day, and the Go side has it scheduled
  async "carry it onto a day"(walk) {
    const { page } = walk;
    await ask(page, "ConnectAccount", "youtube", { clientId: "1", clientSecret: "1" });
    await ask(page, "ConnectAccount", "instagram", { token: "EAA" });
    const on = await chosen(page);
    await page.getByRole("button", { name: "Days", exact: true }).click();
    const day = page.locator("[data-day]").nth(3);
    const [card, to] = [await page.locator("button.pick.current").boundingBox(), await day.boundingBox()];
    const mid = (r) => [r.x + r.width / 2, r.y + r.height / 2];
    await page.mouse.move(...mid(card));
    await page.mouse.down();
    await page.mouse.move(...mid(to), { steps: 6 });
    await page.mouse.up();
    await pageUntil(page, () => !!document.querySelector('[data-day] .due[data-key]') && !!document.querySelector("button.pick.current .upload.scheduled"));
    const put = await day.evaluate((d) => ({ on: d.querySelectorAll(".due").length, date: d.dataset.day }));
    const view = (await ask(page, "Clips", on.path)).find((c) => c.plan === on.plan && c.id === on.clip)?.upload;
    if (put.on !== 1) walk.wrong = `${put.on} shorts are on the day the card was let go over`;
    else if (view?.stand !== "scheduled" || view.day !== put.date) walk.wrong = `let go over ${put.date}, the clip is ${view?.stand} for ${view?.day}`;
    else if (view.title !== "Ein Arm in Gips") walk.wrong = `its title is ${view.title}, not the one the model wrote`;
  },
  // ["say it and polish it"]
  //                    opens the Upload panel and dictates into the
  //                    description. What is said stands after what the
  //                    model wrote, Enter ends it and leaves the panel
  //                    open. Polish rewrites the two into one, and Undo
  //                    brings them back. The settings opened while
  //                    somebody dictates end that, and they and the panel
  //                    closed keep what was said, the words no pause has
  //                    settled yet with it
  async "say it and polish it"(walk, arg, s) {
    const { page, watch } = walk;
    const on = await chosen(page);
    const kept = async () => (await ask(page, "Clips", on.path)).find((c) => c.plan === on.plan && c.id === on.clip)?.upload?.description;
    await page.getByRole("button", { name: "Scheduled", exact: true }).click();
    const text = page.getByRole("textbox", { name: "Description" });
    const proposed = "Eine Ausrede, die niemand glaubt.";
    const says = (what) => pageUntil(page, (what) => document.querySelector(".upload .tall textarea")?.value === what, what);
    await says(proposed);
    const button = () => pageUntil(page, () => document.querySelector(".upload button.dictate")?.getAttribute("aria-label") === "Dictate");
    // Dictates until the first words are settled, or while there are some
    // and none is.
    const dictate = async (until) => {
      await page.getByRole("button", { name: "Dictate" }).click();
      await caughtUp(page, url);
      await control(url, `/microphone?until=${until}`);
      await pageUntil(page, (until) => {
        const said = until === "settled" ? window.__last.dictation?.said?.[0] : window.__last.dictation?.hearing;
        return said && document.querySelector(".upload .tall textarea").value.endsWith(said);
      }, until);
    };
    await dictate("settled");
    await page.keyboard.press("Enter");
    await button();
    const both = await text.inputValue();
    if (!both.startsWith(`${proposed} `)) walk.wrong = `dictated into "${proposed}", the description reads "${both}"`;
    await seenUntil(page, url, kept, (d) => d === both);
    const polish = page.getByRole("button", { name: "Polish", exact: true });
    await polish.click();
    const polished = "Der Arm ist in Gips, und die Ausrede glaubt niemand.";
    await says(polished);
    await page.evaluate(() => window.__menu("undo"));
    await says(both);
    await polish.click();
    await says(polished);
    await page.getByRole("button", { name: "Put back the description from before Polish" }).click();
    await says(both);
    // The stand-in writes the last words down once more as it stops, and
    // may take them for others.
    const more = (than) => seenUntil(page, url, kept, (d) => d?.startsWith(`${than} `));
    await dictate("hearing");
    await fromSidebar(page, () => page.locator("aside").getByText("Settings", { exact: true }).first().click());
    await more(both);
    await fromSidebar(page, () => page.locator("aside li", { hasText: basename(on.path) }).first().click());
    await button();
    const left = await text.inputValue();
    await dictate("hearing");
    await page.getByRole("button", { name: "Close Upload" }).click();
    await more(left);
    await watch.step("say it and polish it", s);
  },
  // ["upload it now"]
  //                    opens the Upload panel, where the picture slides
  //                    until the short stands at its left edge, takes the
  //                    short off its day, types another title and uploads
  //                    it. The links to it are there, and Escape brings
  //                    the picture and the waveform back
  async "upload it now"(walk, arg, s) {
    const { page, watch } = walk;
    const on = await chosen(page);
    await page.getByRole("button", { name: "Scheduled", exact: true }).click();
    const title = page.getByRole("textbox", { name: "Title" });
    await title.waitFor();
    await settle(page);
    const seen = await page.evaluate(() => {
      const box = (what) => document.querySelector(what).getBoundingClientRect();
      const [viewer, crop, panel] = [box(".viewer"), box(".lid .frame"), box(".upload")];
      return { left: crop.left - viewer.left, right: viewer.right - crop.right, beside: panel.left - viewer.right };
    });
    if (Math.abs(seen.left) > 1 || Math.abs(seen.right) > 1 || seen.beside < 0)
      walk.wrong = `the short is ${seen.left} from the left edge and ${seen.right} from the right, the panel ${seen.beside} beside it`;
    await page.getByRole("button", { name: "Remove from schedule" }).click();
    await title.fill("Mein Arm in Gips");
    await page.getByRole("button", { name: "Upload now" }).click();
    await page.getByRole("button", { name: "Open on Instagram" }).waitFor();
    await page.getByRole("button", { name: "Open on YouTube" }).click();
    const view = (await ask(page, "Clips", on.path)).find((c) => c.plan === on.plan && c.id === on.clip)?.upload;
    if (view?.stand !== "online" || view.title !== "Mein Arm in Gips") walk.wrong = `uploaded, the clip is ${view?.stand} as ${view?.title}`;
    await page.keyboard.press("Escape");
    await settle(page);
    const back = await page.evaluate(() => [!!document.querySelector(".upload[role]"), !!document.querySelector(".days")]);
    if (back.some(Boolean)) walk.wrong = "Escape left the panel or the days";
    await watch.step("upload it now", s);
  },
  // ["render cut off", how]
  //                    the clip on screen was being rendered when the app
  //                    closed: its render's record is left in the work
  //                    folder the way a render the app closed on leaves
  //                    it, and the app is opened again. Its Render button
  //                    says Continue, with a bin beside it, issue #392.
  //                    With "continue" Continue renders the clip, and the
  //                    button says Render again. With "remove" the bin is
  //                    clicked, Removed is said in the buttons' place at
  //                    once, and once its time is up the Go side forgets
  //                    the render, its record and all, and Render is back
  async "render cut off"(walk, arg, s) {
    const { page, removeTime, watch } = walk;
    const on = await chosen(page);
    const jobs = join(dirname(on.path), `${basename(on.path, extname(on.path))}.framefairy`, "jobs");
    mkdirSync(jobs, { recursive: true });
    const id = "render-cut-off";
    const record = { id, kind: "render", plan: on.plan, clips: [on.clip], step: "rendering", asked: new Date().toISOString(), steps: [] };
    writeFileSync(join(jobs, `${id}.json`), JSON.stringify(record));
    await control(url, "/reopen");
    await reload(page);
    const row = page.locator("aside li", { hasText: on.path.split("/").pop() }).first();
    await row.waitFor();
    await fromSidebar(page, () => row.click());
    await settle(page);
    const button = page.locator("button.render");
    const bin = page.getByRole("button", { name: "Remove the render that was cut off" });
    const said = (await button.textContent())?.trim();
    if (said !== "Continue") {
      walk.wrong = `the Render button of a clip whose render the app closed on says ${said}, not Continue`;
      return;
    }
    if (!(await bin.count())) {
      walk.wrong = "the render the app closed on has no bin to remove it with";
      return;
    }
    const render = async () => (await ask(page, "Jobs")).filter((j) => j.kind === "render" && j.episode === on.path).pop();
    if (arg === "continue") {
      let heard = await news(page);
      await button.click();
      let job = await render();
      while (job && job.state !== "done" && job.state !== "failed") {
        heard = await nextNews(page, heard);
        job = await render();
      }
      await caughtUp(page, url, job ? [job] : []);
      const now = (await button.textContent())?.trim();
      if (job?.state !== "done") walk.wrong = `Continue on the render cut off ended it as ${job?.state}: ${job?.error ?? ""}`;
      else if (now !== "Render again") walk.wrong = `the render carried on, the Render button says ${now}, not Render again`;
      else if (existsSync(join(jobs, `${id}.json`))) walk.wrong = "the render carried on, its record is still there";
    } else {
      // The time a remove runs is run on by hand, on both sides, see
      // holdClock and runClock, so nothing waits on the clock.
      await holdClock(page);
      await bin.click();
      await realFrames(page);
      if (!(await page.locator(".renderaway .gone", { hasText: "Removed" }).count())) {
        walk.wrong = "the bin of the render cut off did not say Removed in the place of its buttons";
        return;
      }
      await page.mouse.move(5, 5);
      await settle(page);
      await runClock(page, (removeTime + 1) * 1000);
      await caughtUp(page, url);
      const now = (await button.textContent())?.trim();
      const job = await render();
      if (now !== "Render") walk.wrong = `the render cut off removed, the Render button says ${now}, not Render`;
      else if (job && job.state !== "settled") walk.wrong = `the render cut off removed, it is ${job.state}, not forgotten`;
      else if (existsSync(join(jobs, `${id}.json`))) walk.wrong = "the render cut off removed, its record is still in the work folder";
      await letClockGo(page);
    }
    await watch.step("render", s);
  },
  // ["head"]           presses the clip list's head button, Search, Cancel or
  //                    Continue
  async head(walk, arg, s) {
    const { page, watch } = walk;
    await pressHead(page);
    await watch.step("head", s);
  },
  // ["card says"]      the chosen clip's card says where the clip starts,
  //                    how long it comes out and in how many pieces, the
  //                    engine's numbers and as many pieces as the clip
  //                    timeline draws
  async "card says"(walk) {
    const { page, watch } = walk;
    const { segments } = await engineState(page, watch.at);
    const seconds = Math.round(segments.reduce((sum, p) => sum + p.end - p.start, 0));
    const n = await page.locator(".clip-timeline .piece").count();
    const want = `${clock(segments[0].start)}, ${seconds} s, ${n} ${n === 1 ? "piece" : "pieces"}`;
    await settle(page);
    const ok = await page.evaluate((want) => document.querySelector(".pick.current .meta")?.textContent.replace(/\s+/g, " ").trim() === want, want);
    if (!ok) {
      const got = await page.evaluate(() => document.querySelector(".pick.current .meta")?.textContent.replace(/\s+/g, " ").trim() ?? "nothing");
      walk.wrong = `the chosen clip's card says "${got}", not "${want}"`;
    }
    if (!walk.wrong && n !== segments.length) walk.wrong = `the clip timeline draws ${pieceCount(n)} and the engine keeps ${segments.length}`;
  },
  // ["card follows", px]
  //                    drags the clip's end by px with the button held,
  //                    and the chosen clip's card says the clip's new
  //                    length before the hand lets go
  async "card follows"(walk, arg, s) {
    const { page, watch } = walk;
    const card = () => page.evaluate(() => document.querySelector(".pick.current .meta")?.textContent.replace(/\s+/g, " ").trim() ?? "");
    const before = await card();
    const g = await handles(page);
    const x = middle(g.end);
    const y = high(g.track);
    await page.mouse.move(x, y);
    await page.mouse.down();
    for (let i = 1; i <= 6; i++) {
      await page.mouse.move(x + (arg * i) / 6, y);
      await nextPaint(page);
    }
    await nextPaint(page, 2);
    const held = await card();
    await page.mouse.up();
    if (held === before) walk.wrong = `with the clip's end dragged ${arg} px and the button still held, the card still says "${before}"`;
    await watch.step("trim", s);
  },
  // ["row", words]     a row of the clip list says this
  async row(walk, arg) {
    const { page } = walk;
    const list = await clipList(page);
    if (!list?.rows.some((r) => r.what === arg)) walk.wrong = `no row says "${arg}": ${JSON.stringify(list?.rows)}`;
  },
  // ["empty list"]    a video with no clips, Target above one and its
  //                    transcription running, shows one row in its clip
  //                    list, which says why it is empty. It showed as many
  //                    blank rows as Target asks for, and the user could
  //                    not tell what they were for.
  async "empty list"(walk) {
    const { page } = walk;
    const path = await episodeOn(page);
    const target = (await ask(page, "State", path))?.window?.count ?? 0;
    const transcribing = (await ask(page, "Jobs")).some((j) => j.episode === path && j.kind === "transcribe" && (j.state === "running" || j.state === "queued"));
    const rows = await page.evaluate(() => {
      const pane = [...document.querySelectorAll(".workspace.front aside")].find((a) => a.querySelector(".listhead"));
      return [...(pane?.querySelectorAll("ol > li") ?? [])].map((li) => (li.querySelector(".title")?.textContent ?? "").replace(/\s+/g, " ").trim());
    });
    if (target < 2) walk.wrong = `Target is ${target}, so the list shows one row either way`;
    else if (!transcribing) walk.wrong = "the video is not being transcribed, and this step is about the list while it is";
    else if (rows.length !== 1 || rows[0] !== "No clips yet") walk.wrong = `with Target at ${target}, the empty list shows ${JSON.stringify(rows)}, not one row that says No clips yet`;
  },
  // ["no row", words] no row of the clip list says this
  async "no row"(walk, arg) {
    const { page } = walk;
    const list = await clipList(page);
    if (list?.rows.some((r) => r.what === arg)) walk.wrong = `a row says "${arg}": ${JSON.stringify(list?.rows)}`;
  },
  // ["no put back"]    no row of the clip list offers a removed clip back.
  //                    A row on its way out is inert, so its Put it back
  //                    takes no click and offers nothing. The removed row
  //                    of a short video folds away as its clip comes
  //                    again, and the step can look before the fold ends.
  async "no put back"(walk) {
    const { page } = walk;
    const offered = await page.evaluate(
      () => [...document.querySelectorAll("aside ol li:not([inert]) button.back")].filter((b) => b.textContent.includes("Put it back")).length,
    );
    if (offered) walk.wrong = `${offered} removed clip(s) are offered back`;
  },
  // ["row closes", [words, s]]
  //                    a row of the clip list says this and runs down in s
  //                    seconds. The clock is held, and the row is still
  //                    there half a second before its time runs out and
  //                    gone half a second after, then the clock goes on
  async "row closes"(walk, arg) {
    const { page } = walk;
    const [words, after] = arg;
    // A row on its way out has gone, though it is still in the list
    // for its fold: Svelte marks it inert the moment it starts to go.
    const says = async () => !!(await clipList(page))?.rows.some((r) => r.what === words && !r.leaving);
    if (!(await says())) {
      walk.wrong = `no row says "${words}": ${JSON.stringify((await clipList(page))?.rows)}`;
      return;
    }
    const drains = await page.evaluate(() => !!document.querySelector("aside ol li.told .fill .run"));
    if (!drains) {
      walk.wrong = `the row that says "${words}" does not run down`;
      return;
    }
    if (!page.__clock) {
      walk.wrong = "the sequence did not begin with the fake clock, so the row's time runs on the real one";
      return;
    }
    // Its time started when the search ended, on the fake clock the
    // sequence began with, see fakeClock. The clock is held now, and
    // what is left of the time is read from the row's fill, which
    // started with it and runs on the browser's own clock. Then the
    // time is run on by hand, so nothing waits on it.
    await holdClock(page);
    try {
      const time = await page.evaluate(() => {
        const t = document.querySelector("aside ol li.told .fill .run")?.getAnimations()[0]?.effect.getComputedTiming();
        return t ? { whole: t.duration, left: t.duration - t.localTime } : null;
      });
      if (!time) {
        walk.wrong = `the row that says "${words}" does not run down`;
        return;
      }
      if (Math.abs(time.whole - after * 1000) > 50) {
        walk.wrong = `the row that says "${words}" runs down in ${(time.whole / 1000).toFixed(1)} s, not ${after}`;
        return;
      }
      await runClock(page, Math.max(0, time.left - 500));
      if (!(await says())) {
        walk.wrong = `the row that says "${words}" closed half a second before its ${after} s ran out`;
        return;
      }
      await runClock(page, 1000);
      if (await says()) walk.wrong = `the row that says "${words}" is still there half a second after its ${after} s`;
      else await foldsDone(page);
    } finally {
      await letClockGo(page);
    }
  },
  // ["cards", n]       the clip list holds n clips
  async cards(walk, arg) {
    const { page } = walk;
    const list = await clipList(page);
    if (list?.cards.length !== arg) walk.wrong = `the clip list holds ${list?.cards.length} clips, not ${arg}`;
  },
  // ["whole clip", s]  the episode on screen, s seconds long, has one clip
  //                    in the list, and it runs from its first second to
  //                    its last
  async "whole clip"(walk, arg) {
    const { page } = walk;
    const clips = (await ask(page, "Clips", await episodeOn(page)))?.filter((c) => !c.rejected);
    if (clips?.length !== 1) walk.wrong = `the episode has ${clips?.length} clips, not its one`;
    else if (clips[0].start > 1 || clips[0].end < arg - 1.5) {
      walk.wrong = `the clip runs ${clips[0].start} to ${clips[0].end}, not the episode of ${arg} s`;
    }
  },
  async "walk the clip list"(walk, arg, s) {
    const { page, watch } = walk;
    // Shift and the arrows walk the clip list the way they walk the
    // transcript, turning the page: a clip walked down to below the
    // foot of the list comes to the top, and one walked up to above
    // its top comes to the foot. It was brought just into view, and
    // went on standing at the foot as the walk went down, found by
    // Tim. Three clips are made by hand after the one there is, so the
    // list has pages, and the list is made two cards high.
    const path = await episodeOn(page);
    const have = (await ask(page, "Clips", path)) ?? [];
    const after = Math.max(0, ...have.map((c) => c.end));
    for (let k = 1; k <= 3; k++) await ask(page, "MakeClip", path, after + 30 * k, false);
    const cards = "aside ol li[data-key]:not(.next)";
    await pageUntil(page, ({ cards, n }) => document.querySelectorAll(cards).length >= n, { cards, n: have.length + 3 });
    await settle(page);
    const keys = await page.evaluate((cards) => [...document.querySelectorAll(cards)].map((li) => li.dataset.key), cards);
    await page.locator(`aside ol li[data-key="${keys[0]}"] button.pick`).first().click();
    await watch.step("click", s);
    await settle(page);
    // The same veil the list fades its ends with, see showChosen.
    const veil = 16;
    await page.evaluate(
      ({ cards, veil }) => {
        const list = document.querySelector(".pane .list");
        const [one, two] = document.querySelectorAll(cards);
        list.scrollTop += one.getBoundingClientRect().top - list.getBoundingClientRect().top - veil;
        const high = two.getBoundingClientRect().bottom - one.getBoundingClientRect().top;
        list.style.flex = "none";
        list.style.height = `${Math.ceil(high + 2 * veil)}px`;
        list.scrollTop += one.getBoundingClientRect().top - list.getBoundingClientRect().top - veil;
      },
      { cards, veil },
    );
    await page.evaluate(() => document.activeElement?.blur());
    // Where a card stands in the list once the list has had a frame
    // to follow the clip chosen, from its top and from its foot.
    const stood = (key) =>
      page.evaluate(
        ({ key, veil }) =>
          new Promise((done) =>
            requestAnimationFrame(() =>
              requestAnimationFrame(() => {
                const list = document.querySelector(".pane .list");
                const box = list.getBoundingClientRect();
                const r = document.querySelector(`aside ol li[data-key="${CSS.escape(key)}"]`).getBoundingClientRect();
                const chosen = document.querySelector("aside ol li .pick.current")?.closest("li")?.dataset.key ?? null;
                done({ top: r.top - (box.top + veil), foot: box.bottom - veil - r.bottom, scroll: list.scrollTop, chosen });
              }),
            ),
          ),
        { key, veil },
      );
    const press = async (key) => {
      await page.keyboard.press(key);
      await watch.step("press", s);
      await settle(page);
    };
    const before = await stood(keys[0]);
    await press("Shift+ArrowDown");
    const second = await stood(keys[1]);
    await press("Shift+ArrowDown");
    const down = await stood(keys[2]);
    await press("Shift+ArrowUp");
    const up = await stood(keys[1]);
    await page.evaluate(() => {
      const list = document.querySelector(".pane .list");
      list.style.flex = "";
      list.style.height = "";
    });
    console.log(JSON.stringify({ keys, before, second, down, up }));
    if (second.chosen !== keys[1]) walk.wrong = `Shift and the down arrow chose ${second.chosen}, not ${keys[1]}`;
    else if (Math.abs(second.scroll - before.scroll) > 0.5) walk.wrong = `the clip walked to in view moved the clip list ${(second.scroll - before.scroll).toFixed(0)} px`;
    else if (down.chosen !== keys[2]) walk.wrong = `Shift and the down arrow twice chose ${down.chosen}, not ${keys[2]}`;
    else if (Math.abs(down.top) > 1)
      walk.wrong = `the clip walked down to below the foot of the clip list stands ${down.top.toFixed(0)} px below the top, not turned to the top`;
    else if (up.chosen !== keys[1]) walk.wrong = `Shift and the up arrow chose ${up.chosen}, not ${keys[1]}`;
    else if (Math.abs(up.foot) > 1)
      walk.wrong = `the clip walked up to above the top of the clip list stands ${up.foot.toFixed(0)} px above the foot, not turned to the foot`;
  },
  async "walk two at once"(walk, arg, s) {
    const { page, watch } = walk;
    // Two clips made by hand at the same moment, past the clips there
    // are, so each has a card of the same words, beginning together.
    // Shift and the down arrow from the card before them goes onto
    // each and then past them, and Shift and the up arrow back.
    const path = await episodeOn(page);
    const have = (await ask(page, "Clips", path)) ?? [];
    const at = Math.max(0, ...have.map((c) => c.end)) + 30;
    await ask(page, "MakeClip", path, at, false);
    await ask(page, "MakeClip", path, at, false);
    await pageUntil(page, (n) => document.querySelectorAll("aside ol li[data-key]:not(.next)").length >= n, have.length + 2);
    await settle(page);
    await page.mouse.move(1, 1);
    await page.evaluate(() => document.querySelector('.listhead button[aria-label="Search the transcript"]').click());
    await watch.step("click", s);
    await page.waitForSelector("ol.said li[data-clip]");
    const pair = await page.evaluate(() => {
      const cards = [...document.querySelectorAll("ol.said li[data-row]")];
      const i = cards.findIndex(
        (li, i) => i > 0 && cards[i + 1] && li.dataset.clip && cards[i + 1].dataset.clip && li.dataset.clip !== cards[i + 1].dataset.clip && li.dataset.at === cards[i + 1].dataset.at,
      );
      return i < 0 ? null : [cards[i - 1], cards[i], cards[i + 1], cards[i + 2]].map((li) => li?.dataset.row ?? null);
    });
    if (!pair) {
      walk.wrong = "no two cards of two clips that begin at the same moment";
      return;
    }
    // A step is done once the list has had a frame to follow.
    const followed = () =>
      page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(() => done(document.querySelector("ol.said").dataset.followed)))));
    await page.locator(`ol.said li[data-row="${pair[0]}"] button.pick`).click();
    await watch.step("click", s);
    const went = [await followed()];
    await page.mouse.move(1, 1);
    for (const key of ["Shift+ArrowDown", "Shift+ArrowDown", "Shift+ArrowDown", "Shift+ArrowUp", "Shift+ArrowUp"]) {
      await page.evaluate(() => document.activeElement?.blur());
      await page.keyboard.press(key);
      await watch.step("press", s);
      await settle(page);
      went.push(await followed());
    }
    const want = [pair[0], pair[1], pair[2], pair[3], pair[2], pair[1]];
    console.log(JSON.stringify({ pair, went }));
    if (went.join(" ") !== want.join(" ")) walk.wrong = `Shift and the arrows over two cards that begin together went ${went.join(", ")}, not ${want.join(", ")}`;
  },
  async "one light"(walk, arg, s) {
    const { page, watch } = walk;
    // What is lit is lit one way, whether the hand is on it or the
    // keys brought it there, found by Tim: a card under the hand was a
    // step darker than the card the keys were on, the clip chosen was
    // a step darker on the range picker and the clip timeline than the
    // hand on its card made it, and a part not transcribed yet walked
    // to lit nothing on the range picker.
    const look = (selector, prop) =>
      page.evaluate(
        ({ selector, prop }) =>
          new Promise((done) =>
            requestAnimationFrame(() =>
              requestAnimationFrame(() => {
                const el = document.querySelector(selector);
                done(el ? getComputedStyle(el)[prop] : null);
              }),
            ),
          ),
        { selector, prop },
      );
    if (arg === "said") {
      await page.mouse.move(1, 1);
      await page.evaluate(() => document.querySelector('.listhead button[aria-label="Search the transcript"]').click());
      await watch.step("click", s);
      await page.waitForSelector("ol.said li.hole");
      const around = await page.evaluate(() => {
        const cards = [...document.querySelectorAll("ol.said li[data-row]")];
        const i = cards.findIndex((li, i) => i > 1 && li.classList.contains("hole") && !cards[i - 1].classList.contains("hole") && !cards[i - 2].classList.contains("hole"));
        return i < 0 ? null : [cards[i - 2], cards[i - 1], cards[i]].map((li) => li.dataset.row);
      });
      if (!around) {
        walk.wrong = "no part not transcribed yet with two cards before it";
        return;
      }
      const [other, before, hole] = around.map((key) => `ol.said li[data-row="${key}"]`);
      await page.locator(`${before} button.pick`).click();
      await watch.step("click", s);
      await page.mouse.move(1, 1);
      const keyed = await look(`${before} button.pick`, "backgroundColor");
      await page.locator(`${other} button.pick`).hover();
      await watch.step("hover", s);
      const handed = await look(`${other} button.pick`, "backgroundColor");
      // The keys onto the part, with the hand away.
      await page.mouse.move(1, 1);
      await page.evaluate(() => document.activeElement?.blur());
      await page.keyboard.press("Shift+ArrowDown");
      await watch.step("press", s);
      const part = await page.evaluate(
        (hole) =>
          new Promise((done) =>
            requestAnimationFrame(() =>
              requestAnimationFrame(() => {
                const li = document.querySelector(hole);
                const parts = [...document.querySelectorAll(".track .unheard")];
                const lit = parts.filter((u) => u.classList.contains("lit"));
                done({
                  current: li.classList.contains("current"),
                  card: getComputedStyle(li).backgroundColor,
                  // The part lit is the one the card stands for, the
                  // parts and their cards in the same order.
                  lit: lit.map((u) => parts.indexOf(u)),
                  mine: [...document.querySelectorAll("ol.said li.hole")].indexOf(li),
                  fill: lit.length ? getComputedStyle(lit[0]).backgroundColor : null,
                });
              }),
            ),
          ),
        hole,
      );
      console.log(JSON.stringify({ keyed, handed, part }));
      if (keyed !== handed) walk.wrong = `the card under the hand is ${handed} and the card the keys are on is ${keyed}`;
      else if (!part.current) walk.wrong = "Shift and the down arrow did not go onto the part not transcribed yet";
      else if (part.card !== keyed) walk.wrong = `the part not transcribed yet the keys are on is ${part.card} in the list, not the grey of every lit card, ${keyed}`;
      else if (part.lit.join() !== String(part.mine))
        walk.wrong = `the part not transcribed yet the keys are on lit parts ${JSON.stringify(part.lit)} on the range picker, not its own, ${part.mine}`;
      // On the range picker in half that grey: the whole of it was far
      // too strong there, Tim's report of 24 October.
      else if (!halfOf(part.fill, keyed)) walk.wrong = `the part not transcribed yet lit on the range picker is ${part.fill}, not half the grey of its card, ${keyed}`;
      return;
    }
    // A clip's card under the hand and the chosen clip's card, and the
    // chosen clip on the range picker and the clip timeline, with the
    // hand away and with the hand on its card.
    const path = await episodeOn(page);
    let have = (await ask(page, "Clips", path)) ?? [];
    if (have.length < 2) {
      await ask(page, "MakeClip", path, Math.max(0, ...have.map((c) => c.end)) + 30, false);
      await pageUntil(page, () => document.querySelectorAll("aside ol li[data-key]:not(.next)").length >= 2);
    }
    await settle(page);
    const keys = await page.evaluate(() => [...document.querySelectorAll("aside ol li[data-key]:not(.next)")].map((li) => li.dataset.key));
    const card = (key) => `aside ol li[data-key="${key}"] button.pick`;
    await page.locator(card(keys[0])).click();
    await watch.step("click", s);
    await settle(page);
    await page.mouse.move(1, 1);
    const away = {
      card: await look(card(keys[0]), "backgroundColor"),
      mark: await look(".track .clipmark.selected", "borderTopColor"),
      frame: await look(".clip-timeline .span.frame", "borderTopColor"),
    };
    await page.locator(card(keys[0])).hover();
    await watch.step("hover", s);
    const on = {
      mark: await look(".track .clipmark.selected", "borderTopColor"),
      frame: await look(".clip-timeline .span.frame", "borderTopColor"),
    };
    await page.locator(card(keys[1])).hover();
    await watch.step("hover", s);
    const other = await look(card(keys[1]), "backgroundColor");
    await page.mouse.move(1, 1);
    console.log(JSON.stringify({ away, on, other }));
    if (other !== away.card) walk.wrong = `a clip's card under the hand is ${other} and the chosen clip's card is ${away.card}`;
    else if (away.mark !== on.mark) walk.wrong = `the chosen clip's mark on the range picker is ${away.mark}, and ${on.mark} with the hand on its card`;
    else if (away.frame !== on.frame) walk.wrong = `the chosen clip's frame on the clip timeline is ${away.frame}, and ${on.frame} with the hand on its card`;
  },
  async "walk over a part"(walk, arg, s) {
    const { page, watch } = walk;
    // Shift and the arrows walk onto a part not transcribed yet and off
    // it again, one card at a step both ways. Down stopped at the card
    // before it, and up went past it, found by Tim: that card ran on a
    // little past where the hearing reached, as a word heard at the
    // edge can, since the engine keeps a word by where it starts. So
    // here the card before the part runs half a second on into it, and
    // begins just before it. The speech model is held, so the edge
    // stays where it is, and the app is opened again so it reads the
    // cards that way from the start.
    const path = await episodeOn(page);
    const call = async (route, name, args) =>
      (await route.fetch({ postData: JSON.stringify({ name: `main.FrameFairy.${name}`, args }) })).json();
    const later = async (route) => {
      const body = route.request().postDataJSON?.() ?? {};
      if (!String(body.name ?? "").endsWith("Sentences")) return route.fallback();
      const answer = await route.fetch();
      const cards = await answer.json();
      // Where the hearing has got to, saved or not, which is where the
      // part begins.
      const jobs = (await call(route, "Jobs", [])) ?? [];
      const saved = (await call(route, "Episode", [path]))?.heard ?? [];
      const edge = Math.max(
        ...jobs.filter((j) => j.episode === path && j.progress?.covered).map((j) => j.progress.covered),
        ...saved.filter(([a]) => a < 1).map(([, b]) => b),
      );
      const last = cards.filter((c) => c.start < edge).at(-1);
      if (last && Number.isFinite(edge)) {
        last.end = edge + 0.5;
        // And it starts just before the edge, the way a card of one
        // word heard at the edge does, so the playhead put on the card
        // by a click lands in the part after it as well. The part lit
        // then, not the card clicked, found by Tim.
        last.start = edge - 0.02;
      }
      return route.fulfill({ response: answer, json: cards });
    };
    await page.route("**/call", later);
    await reload(page);
    await page.locator("aside li", { hasText: path.split("/").pop() }).first().waitFor();
    await fromSidebar(page, () => page.locator("aside li", { hasText: path.split("/").pop() }).first().click());
    await settle(page);
    await page.evaluate(() => document.querySelector('.listhead button[aria-label="Search the transcript"]').click());
    await watch.step("click", s);
    await page.waitForSelector("ol.said li.hole");
    const around = await page.evaluate(() => {
      const cards = [...document.querySelectorAll("ol.said li[data-row]")];
      const i = cards.findIndex((li, i) => i && li.classList.contains("hole") && !cards[i - 1].classList.contains("hole"));
      if (i < 0) return null;
      return [cards[i - 1], cards[i], cards[(i + 1) % cards.length]].map((li) => li.dataset.row);
    });
    if (!around) {
      walk.wrong = "no part not transcribed yet with a card before it";
      return;
    }
    // A step is done once the list has had a frame to follow the
    // playhead: the key moves it at once, and the list follows in the
    // same frame.
    const stepped = async (press) => {
      await press();
      return page.evaluate(
        () => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(() => done(document.querySelector("ol.said").dataset.followed)))),
      );
    };
    const keys = async (key) => {
      await page.evaluate(() => document.activeElement?.blur());
      await page.keyboard.press(key);
      await watch.step("press", s);
    };
    const went = [
      await stepped(async () => {
        await page.locator(`ol.said li[data-row="${around[0]}"] button.pick`).click();
        await watch.step("click", s);
      }),
    ];
    for (const key of ["Shift+ArrowDown", "Shift+ArrowDown", "Shift+ArrowUp", "Shift+ArrowUp"]) went.push(await stepped(() => keys(key)));
    await page.unroute("**/call", later);
    const want = [around[0], around[1], around[2], around[1], around[0]];
    console.log(JSON.stringify({ around, went }));
    if (went.join(" ") !== want.join(" "))
      walk.wrong = `Shift and the arrows from the card before a part not transcribed yet went ${went.join(", ")}, not ${want.join(", ")}`;
  },
  // ["rendered"]       the clip says its short is in its episode's folder
  //                    inside the folder the settings name for shorts, the
  //                    file is there and the app serves it, Render says
  //                    Render again and Show in folder is there, and its
  //                    chosen mark on the range picker is framed in green
  async rendered(walk) {
    const { page } = walk;
    const on = await chosen(page);
    const short = await shortOf(page, on);
    // The episode's own folder in the folder for shorts, named after
    // its file, see EpisodeName in engine/run.go.
    const shorts = realpathSync((await ask(page, "GetSettings")).outputDir);
    const folder = join(shorts, basename(on.path, extname(on.path)));
    const render = page.locator("button.render");
    await settle(page);
    const again = (await render.textContent())?.trim() === "Render again";
    // The chosen mark's frame against the green it should be, read from
    // the token the way the page resolves it. It was the app's colour.
    const frame = await page.evaluate(() => {
      const mark = document.querySelector(".track .clipmark.selected");
      const probe = document.body.appendChild(document.createElement("i"));
      probe.style.color = "var(--ok-hi)";
      const green = getComputedStyle(probe).color;
      probe.remove();
      return { mark: mark && getComputedStyle(mark).borderTopColor, green };
    });
    if (!short) walk.wrong = "the clip says it has no short";
    else if (dirname(short) !== folder) walk.wrong = `the short is at ${short}, not in the folder for shorts, ${folder}`;
    else if (!existsSync(short)) walk.wrong = `the clip says its short is at ${short}, and nothing is there`;
    else if (!again) walk.wrong = `the Render button says ${(await render.textContent())?.trim()}, not Render again`;
    else if (!(await page.getByRole("button", { name: "Show in folder" }).count())) walk.wrong = "Show in folder is not there";
    else if (frame.mark !== frame.green) walk.wrong = `the chosen rendered clip's mark on the range picker is framed in ${frame.mark}, not the green ${frame.green}`;
  },
  // ["remove clip"]    presses the bin of the clip on screen in the clip
  //                    list, and waits until the Go side has it removed.
  //                    The video's state read after the remove is held,
  //                    the way a busy machine hands it back late, and the
  //                    row's height is read on every animation frame: it
  //                    never folds before it says Put it back, issue #878
  async "remove clip"(walk, arg, s) {
    const { page, watch } = walk;
    const on = await chosen(page);
    const entry = (await ask(page, "Clips", on.path)).find((c) => c.plan === on.plan && c.id === on.clip);
    // The bin shows while the pointer is on the card, as it does for
    // a hand.
    const bin = page.locator(`button[aria-label="Remove ${entry.title || entry.slug}"]`);
    await page.hover(`li:has(> button[aria-label="Remove ${entry.title || entry.slug}"])`);
    await page.evaluate((key) => {
      const row = () => document.querySelector(`aside ol li[data-key="${key}"]`);
      const frame = window.__real?.frame ?? ((f) => requestAnimationFrame(f));
      window.__rowHeights = [];
      const read = () => {
        if (!window.__rowHeights) return;
        const li = row();
        const back = !!li?.querySelector("button.back");
        window.__rowHeights.push([li && !li.inert ? li.getBoundingClientRect().height : 0, back]);
        frame(read);
      };
      read();
    }, entry.key);
    await hold(page, "State");
    await bin.click();
    // Everything but the read held has come back: the remove has, and
    // the row still stands.
    await settle(page);
    await realFrames(page, 2);
    await letHeld(page);
    await settle(page);
    await realFrames(page, 2);
    const heights = await page.evaluate(() => {
      const h = window.__rowHeights;
      delete window.__rowHeights;
      return h;
    });
    const gone = (await ask(page, "Clips", on.path)).some((c) => c.plan === on.plan && c.id === on.clip && c.rejected);
    const offered = heights.findIndex(([, back]) => back);
    const folded = heights.slice(0, offered < 0 ? heights.length : offered).find(([h]) => h < heights[0][0] - 0.5);
    if (!gone) walk.wrong = "the bin left the clip in the list";
    else if (!heights[0][0]) walk.wrong = `the clip list has no row for the clip ${entry.key}`;
    else if (offered < 0) walk.wrong = "the row of the clip removed never said Put it back";
    else if (folded) walk.wrong = `the row of the clip removed went from ${heights[0][0]} px to ${folded[0]} px before it said Put it back`;
    walk.removedLast = on;
    await watch.step("remove clip", s);
  },
  // ["put back"]       presses Put it back on the row of the clip removed
  //                    last, and waits until the Go side has it back
  async "put back"(walk, arg, s) {
    const { page, watch } = walk;
    const on = walk.removedLast;
    const back = page.locator("aside ol button.back", { hasText: "Put it back" }).first();
    await back.click();
    await settle(page);
    const kept = (await ask(page, "Clips", on.path)).some((c) => c.plan === on.plan && c.id === on.clip && !c.rejected);
    if (!kept) walk.wrong = "Put it back left the clip removed";
    await watch.step("put back", s);
  },
  // ["put back another while playing"]
  //                    plays the clip on screen with the space bar,
  //                    removes another clip with its bin and puts it back,
  //                    and sees the clip chosen stay chosen, the play go
  //                    on, and the playhead never go back while it plays
  async "put back another while playing"(walk, arg, s) {
    const { page, watch } = walk;
    const path = await episodeOn(page);
    const was = await page.evaluate(() => document.querySelector("aside ol li[data-key] button.pick.current")?.closest("li")?.dataset.key ?? "");
    const other = await page.evaluate(
      (was) =>
        [...document.querySelectorAll("aside ol li[data-key]")].find((li) => li.dataset.key !== was && li.querySelector("button.drop"))?.dataset.key ?? "",
      was,
    );
    if (!was || !other) {
      walk.wrong = `there is no other clip to remove beside the one chosen, ${was || "none"}`;
      return;
    }
    await page.evaluate(() => document.body.focus());
    await page.keyboard.press("Space");
    // Not settled while it plays: a busy runner in WebKit took seconds
    // to settle, and the play had ended at the clip's end by then, #380.
    await pageUntil(page, () => !!document.querySelector('button[aria-label="Pause"]'));
    // Every playhead and every clip chosen from here on, on every
    // animation frame, so a jump back is seen however short it was.
    await page.evaluate(() => {
      window.__heads = [];
      const read = () => {
        if (!window.__heads) return;
        const at = Number(document.querySelector(".screen")?.dataset.playhead);
        const on = document.querySelector("aside ol li[data-key] button.pick.current")?.closest("li")?.dataset.key ?? "";
        const playing = !!document.querySelector('button[aria-label="Pause"]');
        window.__heads.push([at, on, playing, window.__phase ?? 0]);
        requestAnimationFrame(read);
      };
      requestAnimationFrame(read);
    });
    // Half a second of the play before the hand comes, and a second
    // after the clip is put back, in the episode's time: a jump back
    // or a stop comes as the app takes the answers in, before the app
    // settles, and the play going on after shows it was not stopped.
    // The play is held from then on while the hand removes the clip and
    // puts it back, as long as the machine needs to settle, and goes on
    // once it has, see holdSound in bridge.mjs.
    if (!(await playUntil(page, { most: 0.5 })).playing) {
      walk.wrong = "the play stopped before the hand came";
      return;
    }
    // Which part of the step the watch reads in, marked on the page and
    // read by it on two animation frames, so at least one frame reads it.
    const phase = (n) =>
      page.evaluate(
        (n) =>
          new Promise((done) => {
            window.__phase = n;
            requestAnimationFrame(() => requestAnimationFrame(done));
          }),
        n,
      );
    await holdSound(page, true);
    await page.hover(`aside ol li[data-key="${other}"]`);
    await page.locator(`aside ol li[data-key="${other}"] button.drop`).click();
    await settle(page);
    await phase(1);
    const gone = (await ask(page, "Clips", path)).some((c) => c.key === other && c.rejected);
    if (!gone) {
      walk.wrong = "the bin left the other clip in the list";
      return;
    }
    await page.locator(`aside ol li[data-key="${other}"] button.back`, { hasText: "Put it back" }).click();
    await settle(page);
    const kept = (await ask(page, "Clips", path)).some((c) => c.key === other && !c.rejected);
    if (!kept) walk.wrong = "Put it back left the other clip removed";
    await phase(2);
    await holdSound(page, false);
    await playUntil(page, { most: 1 });
    const heads = await page.evaluate(() => {
      const h = window.__heads;
      delete window.__heads;
      delete window.__phase;
      return h;
    });
    await page.evaluate(() => {
      if (document.querySelector('button[aria-label="Play"]')) return;
      const key = { key: " ", code: "Space", bubbles: true, cancelable: true };
      document.body.dispatchEvent(new KeyboardEvent("keydown", key));
      document.body.dispatchEvent(new KeyboardEvent("keyup", key));
    });
    for (let i = 1; i < heads.length && !walk.wrong; i++) {
      const [at, on, playing] = heads[i];
      const [at0] = heads[i - 1];
      if (on !== was) walk.wrong = `the clip chosen went from ${was} to ${on || "none"} when the other clip, ${other}, was put back`;
      else if (!playing) walk.wrong = `the play stopped at ${at.toFixed(3)} when the other clip was removed or put back`;
      else if (at < at0 - 1e-6) walk.wrong = `the playhead went back from ${at0.toFixed(3)} to ${at.toFixed(3)} when the other clip was removed or put back`;
    }
    // The watch read the playhead before the hand came, with the clip
    // removed and once it was put back. Counted against a floor of 30
    // frames instead, a runner busy with six walks drew 27 in the time
    // the step took, and the walk failed with nothing wrong.
    const seen = [0, 1, 2].filter((n) => !heads.some((h) => h[3] === n));
    if (!walk.wrong && seen.length) walk.wrong = `no animation frame was read in phase ${seen.join(" and ")} of 0 before the hand, 1 removed, 2 put back`;
    await watch.step("put back", s);
  },
  // ["remove the chosen", end]
  //                    clicks the "first" or "last" clip in the list, which
  //                    chooses it, removes it with its bin, and sees the
  //                    clip beside it chosen: the next, or for the last
  //                    the one before it
  async "remove the chosen"(walk, arg, s) {
    const { page, watch } = walk;
    const path = await episodeOn(page);
    const order = () =>
      page.evaluate(() =>
        [...document.querySelectorAll("aside ol li[data-key]")].filter((li) => li.querySelector("button.pick")).map((li) => li.dataset.key),
      );
    const chosenKey = () =>
      page.evaluate(() => document.querySelector("aside ol li[data-key] button.pick.current")?.closest("li")?.dataset.key ?? "");
    const list = await order();
    if (list.length < 2) {
      walk.wrong = `the list has ${list.length} clips, the step needs two`;
      return;
    }
    const key = arg === "last" ? list[list.length - 1] : list[0];
    const beside = arg === "last" ? list[list.length - 2] : list[1];
    await page.locator(`aside ol li[data-key="${key}"] button.pick`).click();
    await settle(page);
    if ((await chosenKey()) !== key) {
      walk.wrong = `clicking ${key} did not choose it`;
      return;
    }
    await page.hover(`aside ol li[data-key="${key}"]`);
    await page.locator(`aside ol li[data-key="${key}"] button.drop`).click();
    await settle(page);
    const gone = (await ask(page, "Clips", path)).some((c) => c.key === key && c.rejected);
    if (!gone) {
      walk.wrong = "the bin left the clip in the list";
      return;
    }
    const on = await chosenKey();
    if (on !== beside) walk.wrong = `removing the chosen ${arg} clip, ${key}, left ${on || "nothing"} chosen, not ${beside}`;
    walk.removedChosen = key;
    const entry = (await ask(page, "Clips", path)).find((c) => c.key === key);
    walk.removedLast = { path, plan: entry.plan, clip: entry.id };
    await watch.step("remove clip", s);
  },
  // ["chosen again"]   the clip the last "remove the chosen" removed is
  //                    chosen again
  async "chosen again"(walk) {
    const { page } = walk;
    await settle(page);
    const on = await page.evaluate(() => document.querySelector("aside ol li[data-key] button.pick.current")?.closest("li")?.dataset.key ?? "");
    if (on !== walk.removedChosen) walk.wrong = `${on || "nothing"} is chosen after ${walk.removedChosen} was put back, not ${walk.removedChosen} again`;
  },
  // ["put back the chosen"]
  //                    removes the clip chosen with its bin, paused, puts
  //                    it back, and sees it chosen again with the
  //                    playhead where it was
  async "put back the chosen"(walk, arg, s) {
    const { page, watch } = walk;
    const path = await episodeOn(page);
    const read = () =>
      page.evaluate(() => [
        document.querySelector("aside ol li[data-key] button.pick.current")?.closest("li")?.dataset.key ?? "",
        Number(document.querySelector(".screen")?.dataset.playhead),
      ]);
    const [was, at] = await read();
    if (!was) {
      walk.wrong = "no clip is chosen";
      return;
    }
    await page.hover(`aside ol li[data-key="${was}"]`);
    await page.locator(`aside ol li[data-key="${was}"] button.drop`).click();
    await settle(page);
    const gone = (await ask(page, "Clips", path)).some((c) => c.key === was && c.rejected);
    if (!gone) {
      walk.wrong = "the bin left the clip in the list";
      return;
    }
    await page.locator(`aside ol li[data-key="${was}"] button.back`, { hasText: "Put it back" }).click();
    await settle(page);
    const [on, now] = await read();
    const back = on === was && (await ask(page, "Clips", path)).some((c) => c.key === was && !c.rejected);
    if (!back) walk.wrong = `the clip chosen is ${on || "none"} after ${was} was put back, not ${was} again`;
    else if (Math.abs(now - at) > 1e-3) walk.wrong = `the playhead went from ${at.toFixed(3)} to ${now.toFixed(3)} when the clip was put back`;
    await watch.step("put back", s);
  },
  // ["remove the chosen while playing", where]
  //                    clicks the clip timeline "after" the clip chosen,
  //                    which puts the playhead on the video, or "in" it,
  //                    which puts it on the clip, plays, removes the clip
  //                    chosen with its bin while it plays and puts it back.
  //                    A play of the video goes on where it is the whole
  //                    time, never started again, issue #901. A play of
  //                    the clip goes on from the start of the clip chosen
  //                    in its place, and put back, from where it was
  async "remove the chosen while playing"(walk, arg, s) {
    const { page, watch } = walk;
    const path = await episodeOn(page);
    const chosenKey = () =>
      page.evaluate(() => document.querySelector("aside ol li[data-key] button.pick.current")?.closest("li")?.dataset.key ?? "");
    const was = await chosenKey();
    const list = await page.evaluate(() =>
      [...document.querySelectorAll("aside ol li[data-key]")].filter((li) => li.querySelector("button.pick")).map((li) => li.dataset.key),
    );
    const i = list.indexOf(was);
    const beside = list[i + 1] ?? list[i - 1];
    if (i < 0 || !beside) {
      walk.wrong = `the step needs a clip chosen and one beside it, ${was || "none"} is chosen of ${list.length}`;
      return;
    }
    const g = await handles(page);
    const from = g.start.x + g.start.w;
    const right = g.track.x + g.track.w;
    const end = g.end.x + g.end.w;
    if (arg === "after" && right - end < 40) {
      walk.wrong = "there is no room on the clip timeline after the clip";
      return;
    }
    await clickOnTrack(page, arg === "after" ? (end + right) / 2 : from + 0.2 * (g.end.x - from), high(g.track));
    await settle(page);
    const dimmed = () => page.evaluate(() => !!document.querySelector(".clip-timeline .chosen.dim"));
    if ((await dimmed()) !== (arg === "after")) {
      walk.wrong = `the click ${arg} the clip left the playhead ${arg === "after" ? "on the clip" : "on the video"}`;
      return;
    }
    await page.evaluate(() => document.body.focus());
    if (!(await pressPlay(page))) {
      walk.wrong = "the space bar started no play";
      return;
    }
    // Half a second of the play, then held where it is while the hand
    // removes the clip and puts it back, see holdSound, so a jump the
    // app makes is the only way the playhead moves.
    if (!(await playUntil(page, { most: 0.5, hold: true })).playing) {
      walk.wrong = "the play stopped before the hand came";
      return;
    }
    const at = Number(await page.evaluate(() => document.querySelector(".screen")?.dataset.playhead));
    const starts = await page.evaluate(() => window.__frameQueue.stats.starts);
    const read = () =>
      page.evaluate(() => ({
        at: Number(document.querySelector(".screen")?.dataset.playhead),
        playing: !!document.querySelector('button[aria-label="Pause"]'),
        dim: !!document.querySelector(".clip-timeline .chosen.dim"),
        starts: window.__frameQueue.stats.starts,
      }));
    await page.hover(`aside ol li[data-key="${was}"]`);
    await page.locator(`aside ol li[data-key="${was}"] button.drop`).click();
    await settle(page);
    const removed = await read();
    const next = (await ask(page, "Clips", path)).find((c) => c.key === beside);
    const on = await chosenKey();
    const frame = 1 / (await rate(page));
    if (on !== beside) walk.wrong = `removing ${was} while it played left ${on || "nothing"} chosen, not ${beside}`;
    else if (!removed.playing) walk.wrong = `the play stopped at ${removed.at.toFixed(3)} when the clip chosen was removed`;
    else if (arg === "after" && (removed.starts !== starts || Math.abs(removed.at - at) > frame)) {
      walk.wrong = `the play of the video went from ${at.toFixed(3)} to ${removed.at.toFixed(3)}, started ${removed.starts - starts} times, when the clip chosen was removed, not on where it was`;
    } else if (arg === "after" && !removed.dim) walk.wrong = "the play of the video turned into a play of the clip chosen instead";
    else if (arg === "in" && (Math.abs(removed.at - next.start) > frame || removed.dim)) {
      walk.wrong = `the play of the clip removed went to ${removed.at.toFixed(3)}${removed.dim ? " on the video" : ""}, not to the start of ${beside} at ${next.start.toFixed(3)}`;
    }
    if (walk.wrong) {
      await holdSound(page, false);
      return;
    }
    await page.locator(`aside ol li[data-key="${was}"] button.back`, { hasText: "Put it back" }).click();
    await settle(page);
    const back = await read();
    const again = await chosenKey();
    if (again !== was) walk.wrong = `${again || "nothing"} is chosen after ${was} was put back, not ${was} again`;
    else if (!back.playing) walk.wrong = `the play stopped at ${back.at.toFixed(3)} when the clip was put back`;
    else if (arg === "after" && (back.starts !== starts || Math.abs(back.at - at) > frame)) {
      walk.wrong = `the play of the video went from ${at.toFixed(3)} to ${back.at.toFixed(3)}, started ${back.starts - starts} times, when the clip was put back, not on where it was`;
    } else if (arg === "in" && Math.abs(back.at - at) > frame) {
      walk.wrong = `put back, the play went to ${back.at.toFixed(3)}, not back to ${at.toFixed(3)} where it was when the clip was removed`;
    }
    await holdSound(page, false);
    await page.evaluate(() => {
      if (document.querySelector('button[aria-label="Play"]')) return;
      const key = { key: " ", code: "Space", bubbles: true, cancelable: true };
      document.body.dispatchEvent(new KeyboardEvent("keydown", key));
      document.body.dispatchEvent(new KeyboardEvent("keyup", key));
    });
    await settle(page);
    await watch.step("put back", s);
  },
  // ["pick rested cards", n]
  //                    the same clips, then clicks the cards in turn n
  //                    times, each after the hand rested, and checks each
  //                    clip is put up from the frame and the captions read
  //                    ahead, in one change, see pickRested
  async "pick rested cards"(walk, arg, s) {
    const { page, watch } = walk;
    walk.wrong = await pickRested(page, arg);
    await watch.step("press", s);
  },
  // ["pick cards", n]  makes a clip in each shot with Mark In, then clicks
  //                    the clip cards in turn n times, every other time on a
  //                    clip made just then, with the Go side's answers about
  //                    captions held back, and on
  //                    every animation frame from the click reads the crop
  //                    frame and the canvas: the picture, the crop frame and
  //                    the captions over it change once, together, issue
  //                    #383, and a clip comes without waiting for the
  //                    window to ask for its captions, #1070
  async "pick cards"(walk, arg, s) {
    const { page, watch } = walk;
    walk.wrong = await pickCards(page, arg);
    await watch.step("press", s);
  },
  // ["make here", key] presses "i" or "o", Mark In or Mark Out, with the
  //                    playhead where it is, and waits until the clip made
  //                    is written and chosen
  async "make here"(walk, arg, s) {
    const { page, watch } = walk;
    const path = await episodeOn(page);
    const was = (await ask(page, "Clips", path)).map((c) => c.key);
    await page.evaluate(() => document.body.focus());
    await page.keyboard.press(arg);
    // Until a clip the engine did not have before is chosen.
    const made = async () => {
      const on = await chosen(page);
      const key = on && (await ask(page, "Clips", path)).find((c) => c.plan === on.plan && c.id === on.clip)?.key;
      return key && !was.includes(key) ? on : null;
    };
    await seenUntil(page, url, made, (on) => !!on);
    await watch.step("wait", s);
  },
  // ["remove two, hand still"]
  //                    presses the bins of the first two clips in the clip
  //                    list, one after the other, and leaves the hand where
  //                    it pressed the second while the first one's row runs
  //                    out and closes, which moves the second row out from
  //                    under the hand. The page hears nothing of the
  //                    pointer meanwhile, the way WebKit tells it nothing
  //                    of a row moving from under a hand that stands
  //                    still, where Chromium makes up a move for it. Then
  //                    the hand goes to the clip timeline, and the second
  //                    row's time has to run down and close it
  async "remove two, hand still"(walk, arg, s) {
    const { page, removeTime, watch } = walk;
    const bins = page.locator("aside ol li button.drop");
    if ((await bins.count()) < 2) {
      walk.wrong = `the clip list has ${await bins.count()} clips to remove, not two`;
      return;
    }
    const press = async (bin) => {
      const box = await bin.boundingBox();
      await page.mouse.move(box.x - 40, box.y + box.height / 2, { steps: 4 });
      await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2, { steps: 4 });
      await page.mouse.down();
      await page.mouse.up();
    };
    // The time a removed row has is run on by hand, so nothing waits
    // ten seconds on the clock, see holdClock. Its time only starts
    // once the hand leaves the row, so the clock is held before.
    await holdClock(page);
    try {
      await press(bins.nth(0));
      await page.waitForSelector("aside ol .gone");
      // The second bin is where it was: the first clip's row stays open
      // while it can be put back.
      await press(bins.nth(0));
      const rows = () =>
        page.evaluate(() =>
          [...document.querySelectorAll("aside ol .gone")].map((g) => {
            const run = g.querySelector(".fill .run");
            return { top: Math.round(g.getBoundingClientRect().top), running: run.getAnimations().length > 0, at: getComputedStyle(run).transform };
          }),
        );
      await page.locator("aside ol .gone").nth(1).waitFor();
      let now = await rows();
      if (now.length < 2) {
        walk.wrong = `${now.length} rows can be put back after two clips were removed`;
        return;
      }
      if (now[1].running) {
        walk.wrong = "the second row's time runs down under the hand that removed it";
        return;
      }
      const second = now[1].top;
      // What WebKit says while the hand stands still: nothing.
      await page.evaluate(() => {
        const names = ["pointerover", "pointerout", "pointerenter", "pointerleave", "pointermove"];
        const still = (e) => e.stopImmediatePropagation();
        window.__stillHand = () => names.forEach((n) => window.removeEventListener(n, still, true));
        names.forEach((n) => window.addEventListener(n, still, true));
      });
      // The first row's time runs out with the hand still where it was,
      // and it closes on the browser's own frames.
      await runClock(page, (removeTime + 0.5) * 1000);
      if ((await page.locator("aside ol li:not([inert]) .gone").count()) !== 1) {
        walk.wrong = `the first row did not close after its time: ${JSON.stringify(await rows())}`;
        return;
      }
      await foldsDone(page);
      now = await rows();
      if (now.length !== 1 || now[0].top >= second) {
        walk.wrong = `the first row did not close and move the second up: ${JSON.stringify(now)}`;
        return;
      }
      await runClock(page, 400);
      await page.evaluate(() => window.__stillHand());
      const line = await page.locator(".clip-timeline").boundingBox();
      await page.mouse.move(line.x + line.width / 2, line.y + line.height / 2, { steps: 8 });
      // Its fill moves on the browser's own frames, held clock or not,
      // so two of them show it moving. It runs the whole ten seconds the
      // row has, since the hand held it full until now.
      const a = await rows();
      await realFrames(page);
      const b = await rows();
      if (!a[0]?.running || a[0].at === b[0]?.at) {
        walk.wrong = `the row left to put back stands still with the hand on the clip timeline: ${JSON.stringify(b)}`;
        return;
      }
      const whole = await page.evaluate(() => document.querySelector("aside ol .gone .fill .run").getAnimations()[0]?.effect.getComputedTiming().duration);
      if (Math.abs(whole - removeTime * 1000) > 50) {
        walk.wrong = `the row left to put back runs down in ${(whole / 1000).toFixed(1)} s, not ${removeTime}`;
        return;
      }
      await runClock(page, (removeTime - 0.5) * 1000);
      // A row that is closing has gone, though it is still in the list
      // for its fold: Svelte marks it inert the moment it starts to leave.
      if (!(await page.locator("aside ol li:not([inert]) .gone").count())) {
        walk.wrong = "the row left to put back went before its time ran out";
        return;
      }
      await runClock(page, 1000);
      if (await page.locator("aside ol li:not([inert]) .gone").count()) {
        walk.wrong = "the row left to put back is still there after its time";
        return;
      }
      await foldsDone(page);
    } finally {
      await letClockGo(page);
    }
    await watch.step("remove two, hand still", s);
  },
  // ["row folds"]      presses the bin of a clip with another clip's card
  //                    under it, takes the hand to the clip timeline, and
  //                    runs the removed row's time down. The row's fold is
  //                    held as it starts and stepped through by hand in
  //                    twenty steps, and where the card under it stands is
  //                    read at each, in the moment the row leaves and on
  //                    the ten frames after. The card has to rise by the
  //                    row and the space after it, never go back down, not
  //                    move as the row leaves, and at every step have
  //                    risen by as much of both as the row has folded. The
  //                    row has to leave the list only once its fold has
  //                    finished
  async "row folds"(walk, arg, s) {
    const { page, removeTime, watch } = walk;
    const bins = page.locator("aside ol li:has(+ li) button.drop");
    if (!(await bins.count())) {
      walk.wrong = "no clip in the clip list has a card under it";
      return;
    }
    const box = await bins.first().boundingBox();
    // The row's time is run on by hand, see holdClock, and it starts
    // once the hand leaves the row, so the clock is held before.
    await holdClock(page);
    await page.mouse.move(box.x - 40, box.y + box.height / 2, { steps: 4 });
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2, { steps: 4 });
    await page.mouse.down();
    await page.mouse.up();
    await page.waitForSelector("aside ol li:not([inert]) .gone");
    // The fold runs on the browser's own time, which the held clock
    // does not hold, and a busy machine may draw no frame of it at
    // all, #469. So the fold is held where it starts the moment it is
    // made and stepped through by hand below, each step read off the
    // page, and the row and the card under it are read again in the
    // moment the row leaves the list and on the frames after.
    await page.evaluate(() => {
      const frame = window.__real?.frame ?? ((f) => requestAnimationFrame(f));
      const row = document.querySelector("aside ol li:not([inert]) .gone").closest("li");
      const under = row.nextElementSibling;
      const gap = parseFloat(getComputedStyle(row.parentElement).rowGap);
      const seen = [];
      const folds = [];
      let found;
      let ended;
      const look = (step) => seen.push({ step, there: row.isConnected, top: under.getBoundingClientRect().top, height: row.isConnected ? row.getBoundingClientRect().height : 0 });
      window.__fold = { seen, look, height: row.getBoundingClientRect().height, gap, row, left: null, held: new Promise((r) => (found = r)), ended: new Promise((r) => (ended = r)) };
      look();
      // Svelte takes the row out when its animation says it has
      // finished, and cancels it as it does, so whether it had is
      // heard before Svelte hears it: a listener added here, as the
      // animation is made, comes before the one Svelte sets after.
      // Svelte first makes an animation of no length and makes the
      // fold when that ends, so the fold is the one with a length.
      row.animate = function (...args) {
        const fold = Element.prototype.animate.apply(this, args);
        const last = { finished: false };
        fold.addEventListener("finish", () => (last.finished = true));
        folds.push(last);
        if (fold.effect.getComputedTiming().duration > 0) {
          fold.pause();
          found(fold);
        }
        return fold;
      };
      // The moment the row leaves, read before the browser draws it,
      // then ten frames more, to see that nothing moves after.
      new MutationObserver((_, watching) => {
        if (row.isConnected) return;
        watching.disconnect();
        window.__fold.left = { folded: folds.length > 0, finished: !!folds.at(-1)?.finished };
        found(null);
        let frames = 10;
        const after = () => {
          look();
          if (--frames) frame(after);
          else ended();
        };
        after();
      }).observe(row.parentElement, { childList: true });
    });
    const line = await page.locator(".clip-timeline").boundingBox();
    await page.mouse.move(line.x + line.width / 2, line.y + line.height / 2, { steps: 8 });
    await runClock(page, (removeTime + 0.5) * 1000);
    // Its time has run out, so it is on its way out, or out already.
    const going = await page.evaluate(() => !window.__fold.row.isConnected || window.__fold.row.inert);
    if (going) {
      // Twenty steps from where the fold starts to where it ends, each
      // read as the page stands then, and then the fold is let finish.
      await page.evaluate(async () => {
        const fold = await window.__fold.held;
        if (fold) {
          const end = fold.effect.getComputedTiming().endTime;
          for (let i = 1; i <= 20; i++) {
            fold.currentTime = (end * i) / 20;
            window.__fold.look(i);
          }
          fold.finish();
        }
        await window.__fold.ended;
      });
    }
    await letClockGo(page);
    if (!going) {
      walk.wrong = "the removed row was still in the list after its time";
      return;
    }
    const { seen, height, gap, left } = await page.evaluate(() => ({ seen: window.__fold.seen, height: window.__fold.height, gap: window.__fold.gap, left: window.__fold.left }));
    const tops = seen.map((f) => f.top);
    const rose = tops[0] - tops[tops.length - 1];
    const back = tops.findIndex((t, i) => i && t > tops[i - 1] + 0.5);
    const leaving = seen.findIndex((f) => !f.there);
    const jump = leaving > 0 ? tops[leaving - 1] - tops[leaving] : 0;
    // The space goes with the row: at every step of the fold, the card
    // under it has risen by as much of the row and the space after it
    // as the row has folded.
    const steps = seen.filter((f) => f.step);
    const off = steps.map((f) => ({ i: f.step, by: tops[0] - f.top - (height + gap) * (1 - f.height / height) })).find((f) => Math.abs(f.by) > 1);
    if (!left) walk.wrong = "the removed row was never seen leaving the list";
    else if (!left.folded) walk.wrong = "the removed row left the list with no fold";
    else if (!left.finished) walk.wrong = "the removed row left the list before its fold had finished";
    else if (steps.length !== 20) walk.wrong = `the removed row's fold was stepped through ${steps.length} times, not 20`;
    else if (!steps.every((f) => f.there)) walk.wrong = `the removed row left the list at step ${steps.find((f) => !f.there).step} of its fold, not after it`;
    else if (off) walk.wrong = `the space under the removed row did not fold with it: ${Math.abs(off.by).toFixed(1)} px ${off.by < 0 ? "short of" : "past"} where the card under it stands at step ${off.i} of the fold`;
    else if (Math.abs(jump) > 0.5) walk.wrong = `the card under the removed row jumped ${jump.toFixed(1)} px in the moment the row left the list`;
    else if (Math.abs(rose - (height + gap)) > 1) walk.wrong = `the card under the removed row rose ${rose.toFixed(1)} px, not the row's ${height} and the ${gap} after it`;
    else if (back >= 0) walk.wrong = `the card under the removed row went back down ${(tops[back] - tops[back - 1]).toFixed(1)} px at step ${back}`;
    await watch.step("row folds", s);
  },
  // ["thumbnail"]      presses T, which makes the frame under the playhead
  //                    a thumbnail of the clip, and waits for the clip to
  //                    have one more
  async thumbnail(walk, arg, s) {
    const { page, watch } = walk;
    const on = await chosen(page);
    const count = async () => (await ask(page, "Clips", on.path)).find((c) => c.plan === on.plan && c.id === on.clip)?.thumbnails.length ?? 0;
    const before = await count();
    await page.keyboard.press("t");
    await settle(page);
    const now = await count();
    if (now !== before + 1) walk.wrong = `T left the clip with ${now} thumbnails, not ${before + 1}`;
    await watch.step("press", s);
  },
  // ["by its words"]   the clip's short is named after the clip's words
  //                    alone, <slug>.mp4, with nothing of its id
  async "by its words"(walk) {
    const { page } = walk;
    const on = await chosen(page);
    const entry = (await ask(page, "Clips", on.path)).find((c) => c.plan === on.plan && c.id === on.clip);
    const short = await shortOf(page, on);
    if (!short || !existsSync(short)) walk.wrong = "the clip has no short in its folder";
    else if (basename(short) !== `${entry?.slug}.mp4`) walk.wrong = `the short is called ${basename(short)}, not ${entry?.slug}.mp4`;
  },
  // ["short removed"]  the chosen clip's short and its pictures are
  //                    deleted from the disk, the way a person cleans up
  //                    after uploading them
  async "short removed"(walk) {
    const { page } = walk;
    const short = await shortOf(page, await chosen(page));
    if (!short || !existsSync(short)) {
      walk.wrong = "the clip has no short to remove";
      return;
    }
    for (const file of [short, ...picturesOf(short)]) rmSync(file);
  },
  // ["rendered, short gone"]
  //                    the clip still says it was rendered, its card's
  //                    green dot and its green mark on the range picker
  //                    among it, Render says Render again and Show in
  //                    folder is not there
  async "rendered, short gone"(walk) {
    const { page } = walk;
    const on = await chosen(page);
    const entry = (await ask(page, "Clips", on.path)).find((c) => c.plan === on.plan && c.id === on.clip);
    const seen = await page.evaluate(() => ({
      dot: !!document.querySelector("button.pick.current .dot.ok"),
      mark: !!document.querySelector(".clipmark.selected.rendered"),
      render: document.querySelector("button.render")?.textContent.trim(),
      folder: [...document.querySelectorAll("button")].some((b) => b.textContent.trim() === "Show in folder"),
    }));
    if (!entry?.rendered) walk.wrong = "the clip says it was never rendered";
    else if (entry.short) walk.wrong = `the clip says its short is at ${entry.short}, which was removed`;
    else if (!seen.dot) walk.wrong = "the clip's card has no green dot";
    else if (!seen.mark) walk.wrong = "the clip's mark on the range picker is not green";
    else if (seen.render !== "Render again") walk.wrong = `the Render button says ${seen.render}, not Render again`;
    else if (seen.folder) walk.wrong = "Show in folder is there, with no short to show";
  },
  // ["make while an edit is written", key]
  //                    clicks the chosen clip's card and presses T, whose
  //                    answer is held, so the thumbnail is still being
  //                    written, then clicks the clip timeline before the
  //                    clip and presses "i" or "o". Once the clip made is
  //                    written and the app has heard so, T's answer is let
  //                    go. From the frame the card of the clip made comes
  //                    on, every frame shows its card or the clip, and at
  //                    the end the clip is in the list and chosen
  async "make while an edit is written"(walk, arg, s) {
    const { page, watch } = walk;
    const chosenKey = () => page.evaluate(() => document.querySelector("aside ol li[data-key] button.pick.current")?.closest("li")?.dataset.key ?? "");
    await page.locator(`aside ol li[data-key="${await chosenKey()}"] button.pick`).first().click();
    await settle(page);
    await hold(page, "SetThumbnail", true);
    await page.keyboard.press("t");
    const g = await handles(page);
    if (g.start.x - g.track.x < 40) {
      await letHeld(page).catch(() => {});
      walk.wrong = "there is no room on the clip timeline before the clip";
      return;
    }
    await clickOnTrack(page, (g.track.x + g.start.x) / 2, high(g.track));
    const path = await episodeOn(page);
    const had = new Set((await ask(page, "Clips", path)).map((c) => c.key));
    const before = new Set((await ask(page, "Jobs")).map((j) => j.id));
    let seen = await news(page);
    // Every frame, the keys of the clip list's rows, a card on its way
    // marked with a star.
    await page.evaluate(() => {
      window.__rows = [];
      window.__rowsOn = true;
      const look = () => {
        if (!window.__rowsOn) return;
        window.__rows.push([...document.querySelectorAll("aside ol li[data-key]")].map((li) => (li.classList.contains("next") ? "*" : "") + li.dataset.key));
        requestAnimationFrame(look);
      };
      requestAnimationFrame(look);
    });
    await page.evaluate(() => document.body.focus());
    await page.keyboard.press(arg);
    let job;
    for (;;) {
      job = (await ask(page, "Jobs")).find((j) => !before.has(j.id) && j.kind === "clip");
      if (job && job.state !== "queued" && job.state !== "running") break;
      seen = await nextNews(page, seen);
    }
    await caughtUp(page, url, [job]);
    await nextPaint(page, 2);
    await letHeld(page);
    await settle(page);
    await nextPaint(page, 2);
    const rows = await page.evaluate(() => {
      window.__rowsOn = false;
      return window.__rows;
    });
    const key = (await ask(page, "Clips", path)).find((c) => !had.has(c.key))?.key ?? "";
    const from = rows.findIndex((r) => r.includes(`*${key}`) || r.includes(key));
    const gap = from < 0 ? -1 : rows.slice(from).findIndex((r) => !r.includes(`*${key}`) && !r.includes(key));
    const now = await chosenKey();
    if (job.state !== "done") walk.wrong = `the clip made ended ${job.state}: ${job.error ?? ""}`;
    else if (from < 0) walk.wrong = `the clip made, ${key}, never showed in the clip list`;
    else if (gap >= 0) walk.wrong = `${gap} frames after it came, the clip list showed neither the card nor the clip ${key}`;
    else if (!rows.at(-1).includes(key)) walk.wrong = `the clip made, ${key}, is not a written row of the clip list at the end`;
    else if (now !== key) walk.wrong = `the clip chosen at the end is ${now}, not the clip made, ${key}`;
    await watch.step("make", s);
  },
};

// Steps that take the same body as the step they are walked by.
steps["make while paused"] = steps["make while playing"];
steps["make with its answer late"] = steps["make while playing"];

// The pictures beside a short, <name>-1.jpg and on, in their order.
function picturesOf(short) {
  const stem = basename(short, ".mp4");
  const mine = new RegExp(`^${stem.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}-(\\d+)\\.jpg$`);
  return readdirSync(dirname(short))
    .map((n) => [n, mine.exec(n)])
    .filter(([, m]) => m)
    .sort((a, b) => Number(a[1][1]) - Number(b[1][1]))
    .map(([n]) => join(dirname(short), n));
}

// The key of the card chosen, and of the cards in the clip list.
async function cardsNow(page) {
  const cards = (await clipList(page)).cards;
  const current = await page.evaluate(
    () => document.querySelector("aside ol li[data-key].current, aside ol li[data-key] button.pick.current")?.closest("li")?.dataset.key ?? "",
  );
  return { cards, current };
}

// Clicks the clip cards in turn, n times, and reads on every animation
// frame from the click what the video preview shows: the crop frame's place
// and the canvas whole, the picture with the captions libass drew over it.
// What is shown before the click and what is shown once it has settled are
// two moments, and every animation frame in between is one or the other.
// Tim saw the crop frame jump first, then the picture, then the captions,
// issue #383. Every other click is on a clip made just then, with the Go
// side's answers about captions held back, the way a video of hours
// answers: its frame comes dressed with its captions all the same, since
// the clip names them, ClipEntry.track, and nothing waits for the window
// to ask for them, #1070. The others are on the clips read ahead.
async function pickCards(page, n) {
  const clips = await shotClips(page);
  if (typeof clips === "string") return clips;
  const path = await episodeOn(page);
  await canLook(page);
  // Where the new clips are made.
  // Each gives a clip with a caption at its start, so its captions can be
  // seen to come, and one that starts where no other clip does, which
  // could put up the very picture on screen, so nothing would change
  // until its captions came. Checked against the bridge's speech stand-in
  // on 22 October 2026: 16, 28, 40, 56, 64, 76, 84, 88, 92 and 108 give a
  // clip where one of these or of shotClips does, and 44, 68, 72, 80, 96
  // and 104 one whose first word comes more than a tenth of a second
  // after its start, with no caption there yet, issue #438.
  const fresh = [20, 60, 100, 24, 32, 112, 36, 48, 52];
  const problems = [];
  // The new clip at the next place, or a problem when the place gives a
  // clip where another starts.
  const freshClip = async () => {
    const at = fresh.shift();
    const [key] = await newCards(page, 1, () => ask(page, "MakeClip", path, at, false));
    const all = await ask(page, "Clips", path);
    const clip = all.find((c) => c.key === key);
    if (all.some((c) => c.key !== key && Math.abs(c.start - clip.start) < 0.05))
      return { problem: `the new clip at ${at} s starts at ${clip.start.toFixed(2)} s, where another clip does, so pick another place for it` };
    return { key };
  };
  // What went to and from the Go side about captions, and what the video
  // preview said in the log, each by the clock of this machine: told with
  // a click that changed more than once, to say which of them came late.
  const heard = [];
  const callOf = (r) => {
    try {
      return JSON.parse(r.postData() ?? "");
    } catch {
      return null;
    }
  };
  const asked = (r) => {
    const u = r.url();
    if (u.includes("/frames/dress?")) heard.push({ at: Date.now(), what: `layer at ${new URL(u).searchParams.get("at")} asked` });
    const call = u.endsWith("/call") ? callOf(r) : null;
    if (call?.name?.endsWith("Captions")) heard.push({ at: Date.now(), what: "Captions asked" });
    if (call?.name?.endsWith("Said"))
      for (const l of call.args?.[0] ?? []) if (String(l.text).startsWith("video preview")) heard.push({ at: l.at, what: l.text });
  };
  const answered = (r) => {
    const u = r.url();
    if (u.includes("/frames/dress?"))
      heard.push({ at: Date.now(), what: `layer at ${new URL(u).searchParams.get("at")} answered ${r.response() ? "" : "nothing"}` });
    if (u.endsWith("/call") && callOf(r)?.name?.endsWith("Captions")) heard.push({ at: Date.now(), what: "Captions answered" });
  };
  const failed = (r) => {
    if (r.url().includes("/frames/dress?")) heard.push({ at: Date.now(), what: `layer failed, ${r.failure()?.errorText}` });
  };
  page.on("request", asked);
  page.on("requestfinished", answered);
  page.on("requestfailed", failed);
  const late = [];
  const clicks = [];
  // When the card was clicked, or the clip asked for.
  let clicked;
  const mark = () => {
    clicked = Date.now();
    clicks.push(clicked);
  };
  for (let i = 0; i < n; i++) {
    const held = i % 2 === 1;
    let clicking;
    if (held) {
      // Held behind a gate until the clip has changed the video preview,
      // and only then let through, so the clip is seen to come without
      // them on any machine. A frame once waited for them, and on a busy
      // machine they were read ahead before the click, issue #438.
      await control(url, "/hold?call=Captions&gate=shut");
      // All before the clip is made, so what the card before left in
      // them cannot open the gate early, whatever order the page runs the
      // walk's evaluations in.
      await page.evaluate(() => {
        window.__captionsOpen = false;
        window.__clickChanged = false;
        window.__ownUp = false;
      });
      // A clip made is the clip chosen, see MakeClip, so it is watched
      // from before it is asked for: on a busy machine its picture came
      // before a click on its card could, and the click changed nothing.
      mark();
      clicking = clickCard(page, null, null);
      const made = await freshClip();
      if (made.problem) {
        problems.push(`card ${i + 1}: ${made.problem}`);
        await control(url, "/hold?call=Captions&gate=open");
        clicking.catch(() => {});
        break;
      }
      // A person makes a clip with I or O around the playhead, which stays
      // on it, see claim in Player.svelte. Made here away from the
      // playhead, the app puts the playhead on it only when the first
      // state that chose it held it written already, see chose in
      // Episode.svelte, and otherwise leaves the playhead where a hand
      // may have put it, so its picture never came and the walk waited
      // until its time ran out, in CI's nightly walks. So once it is
      // written and chosen, and its picture has not come by itself, the
      // walk picks its card, the way a person goes to the clip just made.
      // A second pick of a clip on its way to the screen puts up the
      // same frame, so either order shows one picture.
      await page.evaluate(
        (key) =>
          new Promise((done) => {
            const chosen = () => !!document.querySelector(`aside ol li[data-key="${CSS.escape(key)}"]:not(.next) button.pick.current`);
            if (chosen()) return done();
            const o = new MutationObserver(() => chosen() && (o.disconnect(), done()));
            o.observe(document.body, { subtree: true, childList: true, attributes: true, attributeFilter: ["class"] });
          }),
        made.key,
      );
      if (!(await page.evaluate(() => window.__ownUp)))
        await page.evaluate((key) => document.querySelector(`aside ol li[data-key="${CSS.escape(key)}"] button.pick`).click(), made.key);
      // The clip's own frame comes with its captions while the window's
      // call for them is held, and then the gate opens. Open at once when
      // that has happened already, else from the watch's own frame loop.
      await page.evaluate(() => new Promise((done) => (window.__ownUp ? done() : (window.__gate = { done, own: true }))));
      await page.evaluate(() => (window.__captionsOpen = true));
      await control(url, "/hold?call=Captions&gate=open");
    } else {
      await restAhead(page);
      const { cards, current } = await cardsNow(page);
      const others = cards.filter((k) => k !== current);
      mark();
      clicking = clickCard(page, others[i % others.length], null);
    }
    const { looks } = await clicking;
    const first = looks[0];
    const last = looks[looks.length - 1];
    const changes = changesOf(looks);
    const say = (l) => `${Math.round(l.t)} ms, crop ${l.crop}`;
    const card = `card ${i + 1}${held ? ", a new clip made with its captions held" : ""}`;
    // A clip made shows the card on its way first, with no crop frame,
    // then its own frame, which must not wait for its captions. Not the
    // picture before it, which shows its own crop frame again once the
    // clip is chosen, until the clip's frame comes, see clickCard.
    const own = changes.find((l) => l.crop !== "none" && l.canvas !== first.canvas);
    if (!last.captions) problems.push(`${card}: no caption showed at the start of the clip`);
    else if (held && !own) problems.push(`${card}: the clip made never showed its own frame`);
    else if (held && own.open) problems.push(`${card}: the clip came ${Math.round(own.t)} ms after it was asked for, only once the window's call for its captions was let through`);
    else if (held && changes.some((l) => l.t > own.t))
      problems.push(`${card}: its own frame came at ${say(own)} and changed again at ${changes.filter((l) => l.t > own.t).map(say).join(", ")}, so its captions came after its picture`);
    else if (held) console.log(`        ${card}: its own frame ${say(own)}, before its captions were let through`);
    else if (changes.length !== 1) {
      problems.push(
        `${card}: the video preview changed ${changes.length} times, not once: ${changes
          .map((l) => {
            const was = looks[looks.indexOf(l) - 1];
            const what = [l.crop !== was.crop ? "crop frame" : "", l.canvas !== was.canvas ? "canvas" : ""];
            return `${say(l)} (${what.filter(Boolean).join(" and ")})`;
          })
          .join(", ")}`,
      );
      late.push({ card: i + 1, clicked });
    } else if (first.canvas === last.canvas && first.crop === last.crop) problems.push(`${card}: the video preview shows what it showed before`);
    else console.log(`        ${card}: one change, ${say(changes[0])}`);
  }
  // The log is written a quarter of a second after it is said, said.ts,
  // so what is told of the last click may be short of its last lines.
  page.off("request", asked);
  page.off("requestfinished", answered);
  page.off("requestfailed", failed);
  for (const { card, clicked } of late) {
    const next = clicks.find((t) => t > clicked) ?? Infinity;
    const near = heard.filter((h) => h.at >= clicked - 50 && h.at < next - 50).sort((a, b) => a.at - b.at);
    problems.push(`card ${card}, from its click: ${near.map((h) => `${h.at - clicked} ms ${h.what}`).join(", ")}`);
  }
  return problems.length ? problems.join("\n") : null;
}

// Clicks the cards in turn n times, each once the workspace has read
// ahead the first frame of every clip on the cards and its captions, the
// second time after the clip chosen played a hundred frames, more than the
// video preview keeps besides the cards'.
// Each card clicked must put up its clip from what was read, its frame
// from the frames kept and its captions from the layers kept, so nothing
// is decoded or drawn for it after the click, and in one change. Issue
// #383. And nothing is read ahead while the clip plays, found by the
// review of #385.
async function pickRested(page, n) {
  const clips = await shotClips(page);
  if (typeof clips === "string") return clips;
  await canLook(page);
  const problems = [];
  for (let i = 0; i < n; i++) {
    if (i === 1) {
      // Counted from before the press, and ended by the play's end too:
      // on the walk's clock a play draws a frame a refresh, and counted
      // from after the press, the clip's 103 frames ended with fewer than
      // a hundred counted, and the walk waited for good.
      const { ahead, drawn } = await page.evaluate(() => ({ ahead: window.__appFrames.stats.ahead, drawn: window.__frameQueue.stats.drawn }));
      await page.keyboard.press("Space");
      const playing = await page.evaluate(
        (from) =>
          new Promise((done) => {
            const q = window.__frameQueue;
            const look = (s) => {
              if (q.stats.drawn - from < 100 && !s?.ended) return false;
              done(!s?.ended);
              return true;
            };
            if (look(null)) return;
            const off = q.listen((s) => look(s) && off());
          }),
        drawn,
      );
      const read = (await page.evaluate(() => window.__appFrames.stats.ahead)) - ahead;
      if (playing) await page.keyboard.press("Space");
      if (read) problems.push(`${read} frames were read ahead while the clip played`);
    }
    await restAhead(page);
    const { cards, current } = await cardsNow(page);
    const others = cards.filter((k) => k !== current);
    const key = others[i % others.length];
    const start = clips.find((c) => c.key === key)?.start;
    if (start === undefined) return `card ${i + 1}: the clip of card ${key} is not one the engine has`;
    const card = `card ${i + 1}${i === 1 ? ", after a play" : ""}, the clip at ${start.toFixed(2)} s`;
    const problem = await clickedFromAhead(page, key, start, card);
    if (problem) problems.push(problem);
  }
  return problems.length ? problems.join("\n") : null;
}
