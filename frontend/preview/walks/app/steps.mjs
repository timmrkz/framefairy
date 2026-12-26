// The steps of the sequences about the app as a whole: its size, its menus,
// the settings and the Updates page. Each is said above it, a list with its
// name first. walkSequence in ../sequences.mjs walks it, and hands it the
// walk so far, the step's argument, what the caption box showed before it
// and the step's name. A sequence of any folder can take it. Below them the
// helpers only these steps use. See docs/TESTING.md.
import { ask, chosen, control, engineState, fromSidebar, handles, high, holdClock, letClockGo, nextPaint, pageUntil, seekTo, seenUntil, settle, sidebarStill, reload, xOf } from "../bridge.mjs";
import { beamsOff, rate, url } from "../common/steps.mjs";

export const steps = {
  // ["asked once", name...]
  //                    since the page opened, the interface asked the Go
  //                    side for each call named exactly once
  async "asked once"(walk, names) {
    const calls = await walk.page.evaluate(() => window.__calls.map((c) => c.name));
    const twice = names.map((n) => [n, calls.filter((c) => c === n).length]).filter(([, k]) => k !== 1);
    if (twice.length) walk.wrong = `opening the video asked for ${twice.map(([n, k]) => `${n} ${k} times`).join(", ")}, not once each`;
  },
  // ["first run"]      makes the bridge's machine one the app never ran
  //                    on and opens the app again: a card for each model,
  //                    nothing downloading until Download is pressed,
  //                    both downloading at once, their rows the same
  //                    shape as the rows waiting, and once both have arrived the app
  //                    on its first page, with one big button to add a
  //                    video and nothing pressed in between
  async "first run"(walk) {
    const { page } = walk;
    await control(url, "/fresh");
    await reload(page);
    const card = (name) => page.locator(".setup .area", { has: page.locator("h2", { hasText: name }) });
    const [speech, clip] = [card("Speech model"), card("Clip model")];
    await clip.locator("li").first().waitFor();
    await settle(page);
    // Where each cell of every row starts, and how high the rows are
    // inside the line between two rows, which app.css adds to a row. The
    // fill of a row on its way is no cell.
    const rows = () =>
      page.evaluate(() =>
        [...document.querySelectorAll(".setup ul.models > li")].map((li) => ({
          height: li.clientHeight,
          busy: !!li.querySelector(":scope > .beam"),
          cells: [...li.children].filter((c) => !c.matches(".beam")).map((c) => c.getBoundingClientRect().left),
          said: [...li.children].filter((c) => !c.matches(".beam")).map((c) => c.textContent.trim()),
          // A cell whose words are wider than it is, cut short.
          cut: [...li.children].filter((c) => c.scrollWidth > c.clientWidth).map((c) => `${c.textContent.trim()} ${c.scrollWidth} in ${c.clientWidth}`),
        })),
      );
    const buttons = () => page.evaluate(() => [...document.querySelectorAll(".setup button.act")].map((b) => b.textContent.trim()));
    const first = await rows();
    const pressed = await buttons();
    const astray = first.find((r) => r.height !== first[0].height || r.cells.join() !== first[0].cells.join());
    const cut = first.flatMap((r) => r.cut);
    if (pressed.some((b) => b !== "Download")) walk.wrong = `before anything is pressed the setup shows ${JSON.stringify(pressed)}, only Download`;
    else if (first.length < 2) walk.wrong = `the setup offers ${first.length} models, a speech model and a clip model at least`;
    else if (astray) walk.wrong = `a row stands out of the table: ${JSON.stringify(astray)} beside ${JSON.stringify(first[0])}`;
    else if (cut.length) walk.wrong = `the setup cuts words short: ${JSON.stringify(cut)}`;
    else if (await page.locator(".setup button.act.primary").count()) walk.wrong = "the setup lights a Download over the others, where every Download is the same plain button";
    if (walk.wrong) return;
    // The space under the title is the space between the two cards.
    const space = await page.evaluate(() => {
      const [head, first, second] = [".setup header", ".setup .area", ".setup .area + .area"].map((s) => document.querySelector(s).getBoundingClientRect());
      return { title: Math.round(first.top - head.bottom), cards: Math.round(second.top - first.bottom) };
    });
    if (space.title !== space.cards) walk.wrong = `the title stands ${space.title} px over the speech model and the two models ${space.cards} px apart, not the same`;
    if (walk.wrong) return;

    await speech.locator("button.act", { hasText: "Download" }).click();
    await clip.locator("button.act", { hasText: "Download" }).first().click();
    await speech.locator("li .cell", { hasText: /B of [\d.]+ [KMG]B/ }).waitFor();
    await clip.locator("li .cell", { hasText: /B of [\d.]+ [KMG]B/ }).waitFor();
    await settle(page);
    // A row on its way keeps the shape of the rows around it: its maker
    // where it was, how far it has come where the memory it needs stood,
    // the time left where its size stood, every cell starting where that
    // column starts in every other row.
    const during = await rows();
    const both = during.filter((r) => r.busy).map((r) => ({ maker: r.said[1], far: r.said[2], left: r.said[3], button: r.said[4] }));
    const shaped = during.find((r) => r.height !== first[0].height || r.cells.join() !== first[0].cells.join());
    if (both.length !== 2 || both.some((r) => r.button !== "Cancel")) walk.wrong = `with both pressed, the setup downloads ${JSON.stringify(both)}, not both at once`;
    else if (both.some((r) => !/B of [\d.]+ [KMG]B/.test(r.far) || !r.maker)) walk.wrong = `a download says ${JSON.stringify(both)}, with its maker gone or how far it came out of its column`;
    else if (both.some((r) => !/^\d+:\d\d left$/.test(r.left))) walk.wrong = `a download says ${JSON.stringify(both.map((r) => r.left))} where its time left goes`;
    else if (shaped) walk.wrong = `a row on its way stands out of the table: ${JSON.stringify(shaped)} beside ${JSON.stringify(first[0])}`;
    if (walk.wrong) return;
    // The light of a row on its way runs on the card's own lines round
    // it, and round the card's corner at the foot, as Tim asked.
    const off = await beamsOff(page);
    if (off.length) walk.wrong = `while both download, ${off.join(", and ")}`;
    if (walk.wrong) return;

    await control(url, "/fresh?arrive=speech");
    await speech.locator(".ready").waitFor();
    await settle(page);
    const half = {
      ready: await page.locator(".setup .ready").count(),
      setup: await page.locator(".setup").count(),
      buttons: await buttons(),
      lead: (await page.locator(".setup .lead").textContent()).trim(),
    };
    // The speech model here has no button left, the clip model on its
    // way its Cancel, and the other clip models wait their turn.
    if (half.setup !== 1 || half.ready !== 1 || half.buttons.filter((b) => b === "Cancel").length !== 1 || half.buttons.some((b) => b !== "Cancel" && b !== "Download") || !half.lead.endsWith("A model to download first.")) {
      walk.wrong = `with the speech model here and the clip model on its way, the app shows ${JSON.stringify(half)}`;
      return;
    }

    await control(url, "/fresh?arrive=clip");
    const add = page.locator(".welcome button.add-video");
    await add.waitFor();
    await settle(page);
    const end = { setup: await page.locator(".setup").count(), videos: await page.locator("aside li", { hasText: ".mp4" }).count(), add: (await add.textContent()).trim() };
    if (end.setup || end.videos || !end.add.startsWith("Add a video")) walk.wrong = `once both models are here, the app shows ${JSON.stringify(end)}`;
  },
  // ["first run small"] makes the bridge's machine one the app never ran
  //                    on, with 8 GB of memory, which holds no clip
  //                    model: the clip card offers a model in the cloud
  //                    and its key in place of the list, and once the
  //                    speech model is here and a key is saved the app
  //                    is on its first page, finding clips in the cloud
  async "first run small"(walk) {
    const { page } = walk;
    await control(url, "/fresh?memory=8");
    await reload(page);
    const card = (name) => page.locator(".setup .area", { has: page.locator("h2", { hasText: name }) });
    const [speech, clip] = [card("Speech model"), card("Clip model")];
    await speech.locator("li").first().waitFor();
    await settle(page);
    const seen = { lists: await clip.locator("ul.models").count(), cloud: await clip.locator("button.pick").count(), key: await clip.locator("input.key").count() };
    // The two rows have their names in one column, each name whole, and
    // their last controls end in one column too, at the card's edge.
    const shape = await clip.locator(".card > .item").evaluateAll((items) =>
      items.map((i) => {
        const head = i.querySelector(".head");
        const last = [...i.querySelectorAll("button, input")].at(-1).getBoundingClientRect().right;
        return { name: head.getBoundingClientRect().left, high: head.getBoundingClientRect().height, wide: head.scrollWidth > head.clientWidth, end: Math.round(last) };
      }),
    );
    if (seen.lists || seen.cloud !== 1 || seen.key !== 1) walk.wrong = `on a machine no clip model fits, the clip card shows ${JSON.stringify(seen)}, not a model in the cloud and its key`;
    else if (shape.length !== 2 || shape[0].name !== shape[1].name || shape.some((r) => r.wide || r.high !== shape[0].high || r.end !== shape[0].end)) walk.wrong = `the rows of the model in the cloud and its key stand apart: ${JSON.stringify(shape)}`;
    if (walk.wrong) return;
    await speech.locator("button.act", { hasText: "Download" }).click();
    await speech.locator("li .cell", { hasText: /B of [\d.]+ [KMG]B/ }).waitFor();
    await control(url, "/fresh?arrive=speech");
    await speech.locator(".ready").waitFor();
    // One mark for the clip model, at its head, and only once it is ready.
    const marks = await clip.locator(".ready, .card > .item > .mark svg").count();
    const lead = (await page.locator(".setup .lead").textContent()).trim();
    if (await page.locator(".welcome").count()) walk.wrong = "the app left the setup with the speech model here and no key to find clips with";
    else if (marks !== 1) walk.wrong = `with no key yet, the clip card shows ${marks} marks, the key's warning alone`;
    else if (!lead.endsWith("A key to save first.")) walk.wrong = `with the speech model here, the setup says "${lead}"`;
    if (walk.wrong) return;
    await clip.locator("input.key").fill("sk-ant-walk");
    await clip.locator("button.act", { hasText: "Save key" }).click();
    const add = page.locator(".welcome button.add-video");
    await add.waitFor();
    const now = await ask(page, "Setup");
    if (!now.chosen || now.planner !== "api") walk.wrong = `once the key is saved, the app finds clips with ${JSON.stringify(now.planner)}, chosen ${now.chosen}, not in the cloud`;
  },
  // ["title bar"]      lays the app's window out the way macOS does on
  //                    Tim's Mac, a title bar 30 points high with its
  //                    buttons from 12 to 72 points in. macOS draws the
  //                    window's edge over the top 2 points and the line
  //                    at the foot takes the last, so the name of the
  //                    video and its label have to be centred between
  //                    the two, and start one space after the buttons
  async "title bar"(walk, arg, s) {
    const { page, watch } = walk;
    // What macOS answered on Tim's Mac, read off his screenshot, and
    // the Go side tells the page the way it does after a resize.
    // The page is watched before the Go side speaks, so the step goes
    // on the moment the shell carries the new bar, and not a moment
    // the clock picked.
    await page.evaluate(() => {
      const shell = document.querySelector(".shell");
      const told = () => shell.getAttribute("style")?.includes("--bar-h: 30px");
      window.__barTold = new Promise((done) => {
        const seen = new MutationObserver(() => told() && (seen.disconnect(), done()));
        seen.observe(shell, { attributes: true, attributeFilter: ["style"] });
      });
    });
    await control(url, "/chrome?bar=30&left=12&right=72");
    await page.evaluate(() => window.__barTold);
    const seen = await page.evaluate(() => {
      const box = (el) => el?.getBoundingClientRect();
      const gap = parseFloat(getComputedStyle(document.documentElement).getPropertyValue("--gap"));
      const bar = box(document.querySelector("header.bar"));
      const name = box(document.querySelector("header.bar .what"));
      const pill = box(document.querySelector("header.bar .tag"));
      return { gap, bar: [bar.top, bar.height], name: name && [name.left, name.top, name.height], pill: pill && [pill.top, pill.height] };
    });
    // The middle of the bar Tim sees, read off his pictures: under
    // the window's edge over its top 2 points and over the line on
    // its last. A quarter of a point is the most the letters may be
    // off, because half a point is what Tim saw.
    const centre = seen.bar[0] + 2 + (seen.bar[1] - 3) / 2;
    const off = (top, height) => top + height / 2 - centre;
    if (seen.bar[1] !== 30) walk.wrong = `the title bar is ${seen.bar[1]} px high, macOS laid it out 30 high`;
    else if (!seen.name || !seen.pill) walk.wrong = `the title bar shows ${seen.name ? "no label" : "no name"}`;
    else if (Math.abs(off(seen.name[1], seen.name[2])) > 0.25)
      walk.wrong = `the name's capitals stand ${Math.abs(off(seen.name[1], seen.name[2])).toFixed(2)} px ${off(seen.name[1], seen.name[2]) < 0 ? "above" : "below"} the middle of the bar`;
    else if (Math.abs(off(...seen.pill)) > 0.25)
      walk.wrong = `the label stands ${Math.abs(off(...seen.pill)).toFixed(2)} px ${off(...seen.pill) < 0 ? "above" : "below"} the middle of the bar`;
    else if (Math.abs(seen.name[0] - (72 + seen.gap)) > 0.5)
      walk.wrong = `the name starts at ${seen.name[0].toFixed(1)} px, one space after the buttons is ${72 + seen.gap}`;
    await watch.step("title bar", s);
  },
  // ["two menus"]      opens the three dots of the lowest video in the
  //                    sidebar, then those of the highest while that menu
  //                    is open. The sidebar has to stay open with only the
  //                    second menu in it, and close once the menu is
  //                    closed and the pointer has left
  async "two menus"(walk) {
    const { page } = walk;
    // Tim opened one video's menu while another's was open, and the
    // sidebar closed under the new menu, which hung squeezed over the
    // rail where nothing could be done with it. The second menu heard
    // itself open before the first heard itself close.
    await page.mouse.move(20, 500);
    await sidebarStill(page);
    const rows = page.locator("aside li:has(button.more)");
    const [low, high] = [rows.last(), rows.first()];
    await low.hover();
    await low.locator("button.more").click();
    await page.locator(".video-menu").waitFor();
    await high.hover();
    await high.locator("button.more").click();
    await settle(page);
    await sidebarStill(page);
    const now = await page.evaluate(() => {
      const a = document.querySelector("aside");
      const menus = [...document.querySelectorAll(".video-menu")].map((m) => m.getBoundingClientRect());
      const r = a.getBoundingClientRect();
      return { open: a.classList.contains("open"), menus: menus.length, inside: menus.every((m) => m.left >= r.left && m.right <= r.right) };
    });
    if (!now.open) walk.wrong = `with the second menu open the sidebar is closed, and ${now.menus} menu${now.menus === 1 ? " hangs" : "s hang"} over the rail`;
    else if (now.menus !== 1) walk.wrong = `${now.menus} menus are open, not the one of the row clicked last`;
    else if (!now.inside) walk.wrong = "the second menu reaches out of the sidebar";
    await page.keyboard.press("Escape");
    await page.locator(".video-menu").waitFor({ state: "detached" });
    // And once no menu is open, the sidebar closes the usual way when
    // the pointer leaves it: no menu still counts as holding it.
    await page.mouse.move(400, 300);
    await page.mouse.move(750, 400);
    await sidebarStill(page);
    if (!walk.wrong && (await page.evaluate(() => document.querySelector("aside").classList.contains("open"))))
      walk.wrong = "the sidebar stays open with no menu and the pointer away from it";
  },
  // ["keep the sidebar"]
  //                    hovers the rail open and clicks the button at its
  //                    top, the way Tim did to keep it: the sidebar stays
  //                    open once the pointer has left it, and the button
  //                    now says it closes it, with another icon. A second
  //                    click closes it under the pointer, and the button
  //                    says it keeps it again, #615
  async "keep the sidebar"(walk) {
    const { page } = walk;
    const button = page.locator("aside .head .glyph");
    const seen = async () => ({
      open: await page.evaluate(() => document.querySelector("aside").classList.contains("open")),
      title: await button.getAttribute("title"),
      pressed: await button.getAttribute("aria-pressed"),
      icon: await button.innerHTML(),
    });
    await page.mouse.move(750, 400);
    await sidebarStill(page);
    await page.mouse.move(20, 500);
    await sidebarStill(page);
    const hovered = await seen();
    if (!hovered.open || hovered.pressed !== "false" || hovered.title !== "Keep the sidebar open") {
      walk.wrong = `the sidebar hovering opened shows ${JSON.stringify({ ...hovered, icon: undefined })}, open with a button that keeps it`;
      return;
    }
    await button.click();
    await page.mouse.move(750, 400);
    await sidebarStill(page);
    const kept = await seen();
    if (!kept.open) walk.wrong = "one click on the button of a sidebar hovering opened did not keep it open once the pointer left";
    else if (kept.pressed !== "true" || kept.title !== "Close the sidebar") walk.wrong = `the kept sidebar's button says ${JSON.stringify({ pressed: kept.pressed, title: kept.title })}, not that it closes it`;
    else if (kept.icon === hovered.icon) walk.wrong = "the button wears the same icon whether the sidebar is kept or not";
    if (walk.wrong) return;
    await page.mouse.move(20, 500);
    await sidebarStill(page);
    await button.click();
    await sidebarStill(page);
    const closed = await seen();
    if (closed.open) walk.wrong = "a click on the button of a kept sidebar did not close it under the pointer";
    else if (closed.pressed !== "false" || closed.title !== "Keep the sidebar open" || closed.icon !== hovered.icon) walk.wrong = `once closed, the button says ${JSON.stringify({ pressed: closed.pressed, title: closed.title })}, not that it keeps it`;
    await page.mouse.move(750, 400);
    await sidebarStill(page);
  },
  // ["leave at once", [selector, text]]
  //                    on the settings, puts text in the field selector
  //                    names and clicks Updates in the sidebar before the
  //                    wait for the hand to rest is over, with the app's
  //                    time held so it cannot be
  async "leave at once"(walk, [selector, text]) {
    const { page } = walk;
    await page.mouse.move(20, 500);
    await sidebarStill(page);
    await holdClock(page);
    await page.locator(selector).fill(text);
    await page.locator("aside").getByText("Updates", { exact: true }).first().click();
    await letClockGo(page);
    await page.mouse.move(750, 400);
    await sidebarStill(page);
    await page.locator(".card.finding").waitFor({ state: "detached" });
    await settle(page);
  },
  // ["settings"]       opens the settings from the sidebar, and remembers
  //                    the models they name
  async settings(walk) {
    const { page } = walk;
    walk.episodeBefore = (await chosen(page))?.path ?? walk.episodeBefore;
    await fromSidebar(page, () => page.locator("aside").getByText("Settings", { exact: true }).first().click());
    await page.locator(".card.finding").waitFor();
    await settle(page);
    walk.named = await modelsNamed(page);
    // Every card that shakes from here on, by its classes. A card that
    // only wears the class and runs no animation did not shake: the rule
    // that moves it once lived beside it and was lost in a move.
    await page.evaluate(() => {
      window.__shook = [];
      new MutationObserver((changes) => {
        for (const c of changes)
          if (c.target.classList?.contains("shaking") && getComputedStyle(c.target).animationName !== "none") window.__shook.push(c.target.className);
      }).observe(document.body, { attributes: true, attributeFilter: ["class"], subtree: true });
    });
  },
  // ["said once"]      Settings, the app's log and Advanced opened: the
  //                    section for where clips go says Clips, the models
  //                    are said in their
  //                    own sections and not again under Advanced, the
  //                    caption fonts are one line of two counts, and the
  //                    app's log, which is in the home folder, is written
  //                    in full, from /
  async "said once"(walk) {
    const { page } = walk;
    for (const disclose of await page.locator("button.disclose").all())
      if ((await disclose.getAttribute("aria-expanded")) !== "true") await disclose.click();
    await page.locator(".item.found").first().waitFor();
    await settle(page);
    const m = await page.evaluate(() => {
      const text = (el) => (el?.textContent ?? "").replace(/\s+/g, " ").trim();
      const fonts = [...document.querySelectorAll(".item.found")].find((r) => text(r).startsWith("Caption fonts"));
      const detail = fonts?.querySelector(".words > .small");
      return {
        heads: [...document.querySelectorAll("h2")].map(text),
        fields: [...document.querySelectorAll("label.item.field .head")].map(text),
        found: [...document.querySelectorAll(".item.found .words > span:first-child")].map(text),
        fonts: text(detail),
        fontLines: detail ? Math.round(detail.getBoundingClientRect().height / parseFloat(getComputedStyle(detail).lineHeight)) : 0,
        log: text([...document.querySelectorAll(".group")].find((g) => text(g.querySelector(":scope > h2")) === "Logs")?.querySelector(".path")),
      };
    });
    const problems = [];
    if (m.heads.includes("Shorts") || !m.heads.includes("Clips")) problems.push(`the heads are ${m.heads.join(", ")}, with Shorts where Clips should be`);
    for (const f of m.fields) if (/model/i.test(f) && f !== "Model in the cloud") problems.push(`Advanced has a field "${f}", a model said again`);
    for (const f of m.found) if (/^(Speech model|Language model)|API key$/.test(f)) problems.push(`What the app found says "${f}" again`);
    if (!/^\d+ built in, \d+ from this machine$/.test(m.fonts)) problems.push(`the caption fonts say "${m.fonts.slice(0, 80)}", not two counts`);
    else if (m.fontLines !== 1) problems.push(`the caption fonts stand on ${m.fontLines} lines`);
    if (!m.log.startsWith("/")) problems.push(`the app's log is at "${m.log}", not written in full`);
    if (problems.length) walk.wrong = problems.join("\n");
  },
  // ["models alike"]   Settings: the speech model and the clip model are
  //                    two cards of one shape, a list to choose from with
  //                    the line under it and the models on this machine
  //                    folded under that, and no path under any of them.
  //                    Every model either list offers says its size and
  //                    none says "best", and the models that run here
  //                    stand in one group, the biggest first, each with
  //                    the tick once it is downloaded and a download
  //                    arrow until then
  async "models alike"(walk) {
    const { page } = walk;
    const problems = [];
    const cards = { "Speech model": ".card.speech", "Clip model": ".card.finding" };
    const heads = await page.evaluate(() => [...document.querySelectorAll("h2")].map((h) => h.textContent.trim()));
    for (const head of Object.keys(cards)) if (!heads.includes(head)) problems.push(`no head says ${head}, the heads are ${heads.join(", ")}`);
    for (const [head, card] of Object.entries(cards)) {
      const shape = await page.evaluate((card) => {
        const c = document.querySelector(card);
        return {
          pick: !!c?.querySelector(":scope > .item button.pick"),
          line: !!c?.querySelector(":scope > .item .words .line"),
          fold: !!c?.querySelector(":scope > button.disclose-row"),
        };
      }, card);
      if (!shape.pick || !shape.line || !shape.fold) problems.push(`${head} is not the shape of the other: ${JSON.stringify(shape)}`);
      const fold = page.locator(`${card} > button.disclose-row`);
      if ((await fold.getAttribute("aria-expanded")) !== "true") await fold.click();
      await page.locator(`${card} ul.models > li`).first().waitFor();
      const where = await page.evaluate(
        (card) => [...document.querySelectorAll(`${card} ul.models > li`)].map((li) => li.textContent.replace(/\s+/g, " ").trim()).filter((t) => /\//.test(t)),
        card,
      );
      for (const w of where) problems.push(`a model under ${head} has a path under it: "${w}"`);
      await page.locator(`${card} > .item button.pick`).click();
      await page.locator('[role="option"]').first().waitFor();
      const rows = await page.evaluate(() =>
        [...document.querySelectorAll('[role="option"]')].map((o) => ({
          name: o.querySelector(".what")?.textContent.trim() ?? "",
          detail: o.querySelector(".detail")?.textContent.trim() ?? "",
          mark: o.querySelector(".tick.marked")?.getAttribute("title") ?? "",
          drawn: !!o.querySelector(".tick.marked svg"),
        })),
      );
      const groups = await page.evaluate(() => [...document.querySelectorAll(".pick-group")].map((g) => g.textContent.trim()));
      for (const g of groups) if (!["In the cloud", "On this machine"].includes(g)) problems.push(`${head} has a group "${g}"`);
      for (const r of rows)
        if (!["Anthropic", "OpenAI"].includes(r.detail) && (!["Downloaded", "Not downloaded yet"].includes(r.mark) || !r.drawn))
          problems.push(`${head} offers ${r.name} with no mark for whether it is downloaded`);
      // The biggest first, by the size each row says.
      const bytes = (d) => {
        const [n, unit] = d.split(" ");
        return parseFloat(n) * { KB: 1e3, MB: 1e6, GB: 1e9 }[unit.replace(/,$/, "")];
      };
      const sizes = rows.filter((r) => r.mark).map((r) => bytes(r.detail));
      if (sizes.some((b, i) => i > 0 && b > sizes[i - 1]))
        problems.push(`${head} lists ${rows.filter((r) => r.mark).map((r) => `${r.name} ${r.detail}`).join(", ")}, not the biggest first`);
      for (const r of rows) {
        if (/best/i.test(r.detail)) problems.push(`${head} offers ${r.name} as "${r.detail}"`);
        // A model in the cloud says its company, every other its size.
        else if (!/^[\d.]+ [KMG]B\b/.test(r.detail) && !["Anthropic", "OpenAI"].includes(r.detail)) problems.push(`${head} offers ${r.name} with "${r.detail}", not its size`);
      }
      if (!rows.length) problems.push(`the list of ${head} offers nothing`);
      await page.keyboard.press("Escape");
      await settle(page);
    }
    if (problems.length) walk.wrong = problems.join("\n");
  },
  // ["download in settings"]
  //                    Settings, on a machine the first run made new:
  //                    picks a clip model not downloaded yet, presses
  //                    Download and, while it downloads, sees the light of
  //                    its Cancel run on the button's line and the fill
  //                    fill the inside of it, corners and all, see
  //                    beamsOff. Tim saw the fill's corners rounder than
  //                    the line's. Then Cancel stops it.
  async "download in settings"(walk) {
    const { page } = walk;
    const card = ".card.finding";
    await page.locator(`${card} > .item button.pick`).click();
    await page.locator('[role="option"]').first().waitFor();
    const name = await page.evaluate(
      () =>
        [...document.querySelectorAll('[role="option"]')]
          .find((o) => o.querySelector(".tick.marked")?.getAttribute("title") === "Not downloaded yet")
          ?.querySelector(".what")
          ?.textContent.trim() ?? "",
    );
    if (!name) {
      walk.wrong = 'the clip model list offers no model marked "Not downloaded yet"';
      await page.keyboard.press("Escape");
      return;
    }
    await page.locator('[role="option"]').filter({ has: page.locator(".what", { hasText: name }) }).first().click();
    await settle(page);
    await page.locator(`${card} > .item button.act`, { hasText: "Download" }).click();
    await pageUntil(page, (card) => !!document.querySelector(`${card} button.act > .beam > .fill`), card);
    const off = await beamsOff(page);
    await page.locator(`${card} > .item button.act`, { hasText: "Cancel" }).click();
    await pageUntil(page, (card) => [...document.querySelectorAll(`${card} > .item button.act`)].some((b) => b.textContent.trim() === "Download" && !b.disabled), card);
    if (off.length) walk.wrong = `while a clip model downloads in the settings, ${off.join(", and ")}`;
  },
  // ["a pick shows at once"]
  //                    Settings: a model picked in the clip model list
  //                    shows everywhere in the card in the frame of the
  //                    click, before the Go side has answered: the list,
  //                    the mark, the line under it, Download and the
  //                    frame round the list. One not downloaded says so
  //                    and offers Download. Twice, there and back: the
  //                    bridge counts only the model chosen as downloaded.
  async "a pick shows at once"(walk) {
    const { page } = walk;
    const problems = [];
    const card = ".card.finding";
    const trigger = page.locator(`${card} > .item button.pick`);
    // What the list says, without the room it keeps for its longest name.
    const said = page.locator(`${card} > .item button.pick .said > span:not(.room)`);
    const isCall = (name) => (r) => {
      if (!r.url().includes("/call")) return false;
      try {
        return JSON.parse(r.request().postData() ?? "{}").name?.split(".").pop() === name;
      } catch {
        return false;
      }
    };
    const want = "Not downloaded yet";
    for (let round = 0; round < 2; round++) {
      const before = (await said.textContent()).trim();
      await trigger.click();
      await page.locator('[role="option"]').first().waitFor();
      const name = await page.evaluate(
        ({ want, before }) =>
          [...document.querySelectorAll('[role="option"]')]
            .find((o) => o.querySelector(".tick.marked")?.getAttribute("title") === want && o.querySelector(".what")?.textContent.trim() !== before)
            ?.querySelector(".what")
            ?.textContent.trim() ?? "",
        { want, before },
      );
      if (!name) {
        problems.push(`the clip model list offers no other model marked "${want}"`);
        await page.keyboard.press("Escape");
        break;
      }
      // The Go side's answer waits, so all that shows is the page's own.
      await control(url, "/hold?call=UseLanguageModel&gate=shut");
      await page.locator('[role="option"]', { hasText: name }).click();
      const now = await page.evaluate((card) => {
        const c = document.querySelector(card);
        const text = (el) => (el?.textContent ?? "").replace(/\s+/g, " ").trim();
        return {
          picked: text(c.querySelector(":scope > .item button.pick .said > span:not(.room)")),
          line: text(c.querySelector(":scope > .item .words .line")),
          download: [...c.querySelectorAll(":scope > .item button.act")].some((b) => text(b) === "Download"),
          warn: !!c.querySelector(":scope > .item .mark.warn"),
        };
      }, card);
      if (now.picked !== name) problems.push(`picking ${name}, the list said ${now.picked}`);
      if (!/^Not downloaded yet/.test(now.line) || !now.download || !now.warn)
        problems.push(
          `picking ${name}, not downloaded, the card still said "${now.line}", ${now.download ? "with" : "without"} Download, ${now.warn ? "with" : "without"} the warning mark, before the Go side answered`,
        );
      const checked = page.waitForResponse(isCall("CheckSetup"));
      await control(url, "/hold?call=UseLanguageModel&gate=open");
      await checked;
      await settle(page);
    }
    if (problems.length) walk.wrong = problems.join("\n");
  },
  // ["folders and ticks"]
  //                    Settings: the info mark of each model section says
  //                    where the models are in full, ending in a slash,
  //                    and never from ~. With a model in the cloud chosen,
  //                    the clip model list draws a tick only on the models
  //                    that are downloaded, so a tick means one thing.
  //                    The next sequence's /reset puts the settings back.
  async "folders and ticks"(walk) {
    const { page } = walk;
    const problems = [];
    for (const label of ["About the clip model", "About the speech model"]) {
      const mark = page.locator(`button.mark[aria-label="${label}"]`);
      const head = page.locator(".group.asks", { has: mark }).locator("h2");
      await head.hover();
      await mark.click();
      const said = (await page.locator(".bubble").textContent()).replace(/\s+/g, " ").trim();
      if (said.includes("~")) problems.push(`${label} says "${said}", with a path from ~`);
      else if (!/(^|\s)\/\S*\/\.?(\s|$)/.test(said)) problems.push(`${label} says "${said}", with no folder in full ending in a slash`);
      // Escape lets go of the click, and the bubble stays up for as long
      // as the pointer is on the mark, so the pointer goes back to the
      // head beside it, which the bubble under the mark does not cover.
      await page.keyboard.press("Escape");
      await head.hover();
      await page.locator(".bubble").waitFor({ state: "detached" });
    }
    const trigger = page.locator(".card.finding > .item button.pick");
    await trigger.click();
    await page.locator('[role="option"]', { hasText: "Claude Sonnet 5" }).click();
    await page.locator(".card.finding > .item button.pick", { hasText: "Claude Sonnet 5" }).waitFor();
    await settle(page);
    await trigger.click();
    await page.locator('[role="option"]').first().waitFor();
    const rows = await page.evaluate(() =>
      [...document.querySelectorAll('[role="option"]')].map((o) => ({
        name: o.querySelector(".what")?.textContent.trim() ?? "",
        chosen: o.hasAttribute("data-chosen"),
        mark: o.querySelector(".tick.marked")?.getAttribute("title") ?? "",
        tick: !!o.querySelector(".tick svg"),
      })),
    );
    for (const r of rows) {
      if (!r.mark && r.tick) problems.push(`${r.name}${r.chosen ? ", chosen," : ""} wears a tick and is no model on this machine`);
      if (r.mark && !r.tick) problems.push(`${r.name} wears no mark`);
    }
    if (!rows.some((r) => r.chosen && r.name === "Claude Sonnet 5")) problems.push("Claude Sonnet 5 is not chosen after it was picked");
    await page.keyboard.press("Escape");
    await settle(page);
    if (problems.length) walk.wrong = problems.join("\n");
  },
  // ["search the settings"]
  //                    Settings, with a model in the cloud chosen and no
  //                    key for it, as "folders and ticks" leaves it: the
  //                    slash puts the keyboard in the search, which shows
  //                    only what it found, marked, inside Advanced too.
  //                    Every name on the page finds itself. A row found
  //                    stays while what it says changes, Escape brings
  //                    everything back, and leaving the settings,
  //                    refused, brings back the card that says why. An
  //                    area whose last row goes, as a model on this
  //                    machine is picked, goes with it
  async "search the settings"(walk) {
    const { page } = walk;
    const problems = [];
    const field = page.getByRole("textbox", { name: "Search settings", exact: true });
    const heads = () => page.evaluate(() => [...document.querySelectorAll(".group h2")].filter((h) => h.checkVisibility()).map((h) => h.textContent.trim()));
    const all = await heads();
    await page.keyboard.press("/");
    if (!(await field.evaluate((f) => f === document.activeElement))) problems.push("the slash did not put the keyboard in the search");
    await field.fill("ffmpeg");
    await settle(page);
    const found = await page.evaluate(() => ({
      rows: [...document.querySelectorAll(".item.found .words > span:first-child")].map((r) => r.textContent.trim().split(" ")[0]),
      marked: [...document.querySelectorAll("mark")].filter((m) => m.checkVisibility()).map((m) => m.textContent),
    }));
    if ((await heads()).join() !== "Advanced" || found.rows.join() !== "ffmpeg" || !found.marked.includes("ffmpeg"))
      problems.push(`the search for ffmpeg shows ${(await heads()).join(", ")}, with the rows ${found.rows.join(", ")} and ${found.marked.join(", ")} marked`);
    // Every name on the page, those under Advanced too, finds itself. A
    // setting left out of the search would be one nobody finds.
    await field.fill("Advanced");
    await settle(page);
    const lost = await page.evaluate(async () => {
      const input = document.querySelector('input[aria-label="Search settings"]');
      const type = async (text) => {
        input.value = text;
        input.dispatchEvent(new Event("input", { bubbles: true }));
        // Svelte draws in a microtask of its own.
        for (let i = 0; i < 5; i++) await null;
      };
      const names = () =>
        [...document.querySelectorAll(".group h2, .item:not(.logged) .words > span:first-child")]
          .filter((n) => n.checkVisibility())
          .map((n) => [...n.childNodes].filter((c) => !c.classList?.contains("muted")).map((c) => c.textContent).join("").trim());
      const inside = names();
      await type("");
      const every = [...new Set([...names(), ...inside])];
      const missing = [];
      for (const name of every) {
        await type(name);
        if (!names().includes(name)) missing.push(name);
      }
      return { every, missing };
    });
    if (lost.every.length < all.length || lost.missing.length) problems.push(`of ${lost.every.length} names on the page the search does not find ${lost.missing.join(", ")}`);
    // The line that answered goes as the key is refused, and its row stays.
    await field.fill("none yet");
    await page.locator("input.licence-key").fill("FF1-not-a-key");
    await page.locator("input.licence-key").press("Enter");
    await page.locator(".licence-line.error").waitFor({ state: "attached" });
    await settle(page);
    if ((await heads()).join() !== "Licence") problems.push(`with its key refused, the licence found by "none yet" gave way to ${(await heads()).join(", ") || "nothing"}`);
    await field.press("Escape");
    await settle(page);
    if ((await field.inputValue()) !== "" || (await heads()).join() !== all.join()) problems.push(`Escape left "${await field.inputValue()}" in the search and ${(await heads()).join(", ")} on the page`);
    await field.fill("logs");
    await settle(page);
    if ((await heads()).join() !== "Logs") problems.push(`the search for logs shows ${(await heads()).join(", ")}`);
    await fromSidebar(page, () => page.locator("aside").getByText("Updates", { exact: true }).first().click());
    await settle(page);
    const shook = await page.evaluate(() => window.__shook.some((c) => c.includes("finding")));
    if (!shook || !(await page.locator(".card.finding").isVisible())) problems.push(`leaving with no key for the clip model, the search on logs ${shook ? "hid the card that shook" : "kept the card from shaking"}`);
    // A row that goes while the search shows it takes its area with it.
    await field.fill("model");
    await settle(page);
    const before = await heads();
    await page.locator(".card.finding > .item button.pick").click();
    await page.locator('[role="option"]', { hasText: "Gemma" }).first().click();
    await page.locator(".card.finding > .item button.pick", { hasText: "Gemma" }).waitFor();
    if (!before.includes("Advanced") || (await heads()).includes("Advanced"))
      problems.push(`with a model on this machine picked, the search for model shows ${(await heads()).join(", ")}, and ${before.join(", ")} before it`);
    if (problems.length) walk.wrong = problems.join("\n");
  },
  // ["info marks", names]
  //                    every info mark on screen, and the icon in it,
  //                    stands on a whole pixel up and down, and the marks
  //                    of names, each in the top right corner of an area
  //                    or of a group in the settings, are painted as far
  //                    from its top as from its right, read off a
  //                    screenshot
  async "info marks"(walk, names) {
    const { page } = walk;
    const marks = await page.evaluate(() =>
      [...document.querySelectorAll(".ask")].flatMap((ask, i) => {
        // Only a mark on the page in front: the workspace stays behind the
        // settings, its marks laid out where nobody sees them.
        const b = ask.getBoundingClientRect();
        if (!ask.offsetParent.contains(document.elementFromPoint(b.left + b.width / 2, b.top + b.height / 2))) return [];
        // The corner it explains: the inside of the area's border, or the
        // head of a group in the settings, which is the group's top right.
        const area = ask.classList.contains("corner") ? ask.offsetParent : ask.closest(".headrow");
        const h = area?.getBoundingClientRect();
        const cs = area && getComputedStyle(area);
        return {
          i,
          name: ask.querySelector("button").getAttribute("aria-label"),
          tops: [b.top, ask.querySelector("svg").getBoundingClientRect().top],
          inTop: area ? h.top + parseFloat(cs.borderTopWidth) : null,
          inRight: area ? h.right - parseFloat(cs.borderRightWidth) : null,
        };
      }),
    );
    const problems = [];
    // The mark and the icon in it. Either between two pixels is painted
    // from a whole one, away from where it was laid out.
    for (const m of marks) {
      const half = m.tops.find((t) => Math.abs(t - Math.round(t)) > 0.01);
      if (half !== undefined) problems.push(`the info mark "${m.name}" or its icon stands at ${half} px, between two pixels`);
    }
    // The corner, taken with the mark shown and hidden. What changed is
    // the mark's ink, whatever the area draws under it, a waveform or a
    // picture. Shown at once, without its fade, and as it was after.
    const shot = async (i, clip, opacity) => {
      await page.evaluate(
        ({ i, opacity }) => {
          const ask = document.querySelectorAll(".ask")[i];
          ask.style.transition = "none";
          ask.style.opacity = opacity;
        },
        { i, opacity },
      );
      await nextPaint(page, 2);
      return (await page.screenshot({ clip })).toString("base64");
    };
    for (const name of names) {
      const m = marks.find((m) => m.name === name);
      if (!m || m.inTop === null) {
        problems.push(`the info mark "${name}" is not in a corner on screen`);
        continue;
      }
      const { i } = m;
      const clip = { x: Math.floor(m.inRight) - 24, y: Math.floor(m.inTop), width: 24, height: 24 };
      const shown = await shot(i, clip, "1");
      const hidden = await shot(i, clip, "0");
      await page.evaluate((i) => document.querySelectorAll(".ask")[i].removeAttribute("style"), i);
      const ink = await page.evaluate(
        async ([a, b]) => {
          const read = async (data) => {
            const img = new Image();
            img.src = `data:image/png;base64,${data}`;
            await img.decode();
            const c = document.createElement("canvas");
            c.width = img.width;
            c.height = img.height;
            const g = c.getContext("2d", { willReadFrequently: true });
            g.drawImage(img, 0, 0);
            return { w: c.width, h: c.height, d: g.getImageData(0, 0, c.width, c.height).data };
          };
          const [on, off] = [await read(a), await read(b)];
          let top = null;
          let right = null;
          for (let y = 0; y < on.h; y++) {
            for (let x = 0; x < on.w; x++) {
              const k = (y * on.w + x) * 4;
              if (Math.abs(on.d[k + 1] - off.d[k + 1]) < 60) continue;
              top ??= y;
              right = Math.max(right ?? 0, x);
            }
          }
          return top === null ? null : { top, right };
        },
        [shown, hidden],
      );
      if (!ink) {
        problems.push(`the info mark "${name}" painted nothing in its corner`);
        continue;
      }
      const top = ink.top + clip.y - m.inTop;
      const right = m.inRight - (clip.x + ink.right + 1);
      if (Math.abs(top - right) > 0.5) problems.push(`the info mark "${name}" is painted ${top} px from the top of its corner and ${right} px from its right`);
    }
    if (problems.length) walk.wrong = problems.join("\n");
  },
  // ["acknowledgements"]
  //                    Help, Acknowledgements: every group is a head over a
  //                    card with a border, and the words of every row stand
  //                    in from the card's edges, never on them
  async acknowledgements(walk) {
    const { page } = walk;
    await page.evaluate(() => window.__help());
    await page.locator("h2 + ol > li").first().waitFor();
    await settle(page);
    walk.wrong = await page.evaluate(() => {
      const rows = [...document.querySelectorAll("h2 + ol > li")];
      for (const li of rows) {
        const card = li.closest("ol");
        if (getComputedStyle(card).borderTopWidth === "0px") return "a group of Acknowledgements has no card round it";
        const box = card.getBoundingClientRect();
        const words = [...li.querySelector("button").children].map((c) => c.getBoundingClientRect());
        const left = Math.round(words[0].left - box.left);
        const right = Math.round(box.right - words.at(-1).right);
        if (left < 12 || right < 12) {
          return `"${li.textContent.trim().slice(0, 40)}" stands ${left} px from its card's left edge and ${right} px from its right, not 12 or more`;
        }
      }
      return rows.length ? null : "Acknowledgements shows no row";
    });
  },
  // ["pick model"]     opens the list of what finds clips and, if it
  //                    opens, picks the last model here it does not have
  //                    picked
  async "pick model"(walk) {
    const { page } = walk;
    await page.evaluate(() => (window.__shook = []));
    await page.locator(".card.finding button.pick").first().click();
    await settle(page);
    const other = page.locator('[role="option"]:not([data-selected])');
    if (await other.count()) {
      await other.last().click();
      await settle(page);
    }
  },
  // ["remove model", which]
  //                    presses the bin of the "language" model or of the
  //                    "speech" model on this machine, each under the
  //                    Downloaded models of its card
  async "remove model"(walk, arg) {
    const { page } = walk;
    await page.evaluate(() => (window.__shook = []));
    const card = arg === "language" ? ".card.finding" : ".card.speech";
    const fold = page.locator(`${card} button.disclose-row`);
    if ((await fold.getAttribute("aria-expanded")) !== "true") await fold.click();
    await page.locator(`${card} button.bin[aria-label^="Remove "]`).first().click();
    await settle(page);
  },
  // ["model gone", which]
  //                    deletes the first "language" or "speech" model on
  //                    this machine outside the app, the way Finder does,
  //                    and the settings list one model fewer under the
  //                    Downloaded models of its card, with nothing clicked
  //                    and the app never brought to the front. Only a
  //                    machine made new by ["first run"] has its models
  //                    on the disk, the bridge's own are stand-ins
  async "model gone"(walk, arg) {
    const { page } = walk;
    const card = arg === "language" ? ".card.finding" : ".card.speech";
    const fold = page.locator(`${card} button.disclose-row`);
    if ((await fold.getAttribute("aria-expanded")) !== "true") await fold.click();
    await settle(page);
    const bins = () => page.locator(`${card} button.bin[aria-label^="Remove "]`).count();
    const before = await bins();
    if (before < 1) {
      walk.wrong = `the settings list no downloaded ${arg} model to delete`;
      return;
    }
    await control(url, `/model-gone?kind=${arg}`);
    // Hangs, as every wait of a walk does, if the settings never show it.
    await seenUntil(page, url, bins, (n) => n === before - 1);
  },
  // ["refused", card]  the gesture before it shook the "finding" or the
  //                    "speech" card and opened no list and no box, the
  //                    settings name the models they named at "settings",
  //                    and with "finding" the line under Find clips with
  //                    says a search is finding clips with it
  async refused(walk, arg) {
    const { page } = walk;
    await settle(page);
    const seen = await page.evaluate(() => ({
      shook: window.__shook ?? [],
      box: !!document.querySelector("dialog[open]"),
      list: !!document.querySelector('[role="listbox"]'),
      line: document.querySelector(".card.finding .words .line")?.textContent.trim() ?? "",
    }));
    const now = await modelsNamed(page);
    if (!seen.shook.some((c) => c.split(" ").includes(arg))) walk.wrong = `the ${arg} card did not shake, shaken: ${JSON.stringify(seen.shook)}`;
    else if (seen.box) walk.wrong = "a box opened";
    else if (seen.list) walk.wrong = "the list opened";
    else if (JSON.stringify(now) !== JSON.stringify(walk.named)) walk.wrong = `the settings name ${JSON.stringify(now)}, not ${JSON.stringify(walk.named)}`;
    else if (arg === "finding" && seen.line !== "A search is finding clips with it now.") walk.wrong = `the line under Find clips with says "${seen.line}"`;
  },
  // ["asks"]           the gesture before it opened the box asking whether
  //                    to remove, which Escape closes again
  async asks(walk) {
    const { page } = walk;
    const box = page.locator("dialog[open]");
    if (!(await box.count())) {
      walk.wrong = "no box asked whether to remove";
      return;
    }
    await page.keyboard.press("Escape");
    await settle(page);
  },
  // ["changed"]        the settings name another model than at "settings"
  async changed(walk) {
    const { page } = walk;
    const now = await modelsNamed(page);
    if (JSON.stringify(now) === JSON.stringify(walk.named)) walk.wrong = `the settings still name ${JSON.stringify(now)}`;
  },
  // ["resize"]         drags the app's height and then its width down to
  //                    the app's smallest, a pixel at a time at places
  //                    along the way, see resizeSizes, and on every step every part of the
  //                    workspace moves only one way the whole drag, stands
  //                    on a whole pixel, and meets the app's edges, and the
  //                    two sides beside the picture, measured from the
  //                    app's edges, are the same width, or a pixel apart,
  //                    and stand still while only the height changes
  async resize(walk) {
    const { page } = walk;
    walk.wrong = await resizeProblem(page);
  },
  // ["from the app", n]
  //                    the picture comes from the Go side, and n clicks
  //                    along the clip timeline each show the frame that
  //                    holds the playhead
  async "from the app"(walk, arg) {
    const { page, watch } = walk;
    const fps = await rate(page);
    const { segments } = await engineState(page, watch.at);
    const first = segments[0].start;
    const last = segments[segments.length - 1].end;
    // The whole clip on the clip timeline first, pinched out by hand the
    // way a person would: an edge dragged far keeps the zoom it had and
    // scrolls, so the clip can reach past either side.
    for (let k = 0; k < 20; k++) {
      const g = await handles(page);
      if ((await xOf(page, first)) >= g.track.x && (await xOf(page, last)) <= g.track.x + g.track.w) break;
      await page.mouse.move(g.track.x + g.track.w / 2, high(g.track));
      await page.keyboard.down("Control");
      await page.mouse.wheel(0, 100);
      await page.keyboard.up("Control");
      await settle(page);
    }
    for (let i = 1; i <= arg && !walk.wrong; i++) {
      const at = first + ((last - first) * i) / (arg + 1);
      if (!(await seekTo(page, at, fps))) walk.wrong = `the video preview never showed the frame at ${at.toFixed(2)}`;
    }
    const fromGo = await page.evaluate(() => window.__appFrames?.stats.fromGo ?? 0);
    if (!walk.wrong && !fromGo) walk.wrong = "the picture did not come from the Go side";
    const trouble = await page.evaluate(() => document.querySelector(".screen")?.textContent.trim() ?? "");
    if (!walk.wrong && /decod/i.test(trouble)) walk.wrong = `the video preview says "${trouble}"`;
  },
  // ["licence row whole"]
  //                    at several widths of the app the licence row's
  //                    field, Unlock and bin stand on whole pixels, with
  //                    "refused" a key that is none is typed and Unlock
  //                    refuses it, and the line that says why wraps to
  //                    more lines at one width than at another
  async "licence row whole"(walk, arg) {
    const { page } = walk;
    const was = page.viewportSize();
    const lines = new Set();
    const problems = [];
    if (arg === "refused") {
      await page.locator("input.licence-key").fill("FF1-not-a-key");
      await page.locator("input.licence-key").press("Enter");
      await settle(page);
      const said = await page.evaluate(() => !!document.querySelector(".licence-line.error")?.textContent.trim());
      if (!said) problems.push("the licence row's line says no key was refused");
      // The refusal is the call failing, which is what was asked for.
      await page.evaluate(() => {
        for (const c of window.__calls) if (c.name === "SaveLicence" && c.failed) c.failed = null;
      });
    }
    // Below the app's least width, 960, too: the line a link leaves
    // with its key IDs is long enough to wrap at any width, and the
    // refusal the bridge can give wraps only there.
    // The page has its new width, and two frames have been drawn
    // since, so what is measured is laid out at it.
    const resized = async (width) => {
      await page.evaluate(
        (w) =>
          new Promise((done) => {
            if (innerWidth === w) return done();
            const heard = () => {
              if (innerWidth !== w) return;
              removeEventListener("resize", heard);
              done();
            };
            addEventListener("resize", heard);
          }),
        width,
      );
      await nextPaint(page, 2);
    };
    for (const width of [1728, 1200, 960, 800, 700, 600]) {
      await page.setViewportSize({ width, height: was.height });
      await resized(width);
      const m = await page.evaluate(() => {
        const line = document.querySelector(".licence-line");
        const field = line?.closest(".item");
        const controls = [...(field?.querySelectorAll("input, button.unlock, button.bin") ?? [])];
        return {
          lines: line ? Math.round(line.getBoundingClientRect().height / parseFloat(getComputedStyle(line).lineHeight)) : 0,
          row: field?.getBoundingClientRect().top ?? 0,
          tops: controls.map((c) => [c.matches("input") ? "field" : c.matches(".unlock") ? "Unlock" : "bin", c.getBoundingClientRect().top]),
        };
      });
      lines.add(m.lines);
      if (!m.tops.length) problems.push(`at ${width} px the licence row has no field, Unlock or bin`);
      for (const [name, top] of m.tops) {
        // Narrower than the app gets, what stands above the row can
        // wrap onto half a pixel of its own on CI's fonts, so there
        // only the row's own half pixel is looked for.
        const at = width >= 960 ? top : top - m.row;
        if (at !== Math.round(at)) problems.push(`at ${width} px, with the line on ${m.lines} lines, the ${name} stands between two pixels, its top at ${top}, ${top - m.row} into its row`);
      }
    }
    await page.setViewportSize(was);
    await resized(was.width);
    if (arg === "refused" && lines.size < 2) problems.push(`the refusal stood on ${[...lines].join(", ")} lines at every width, so a wrapped line was never measured`);
    if (problems.length) walk.wrong = problems.join("\n");
  },
  // ["app size", w, h] makes the app w by h pixels
  async "app size"(walk, arg) {
    const { page } = walk;
    await page.setViewportSize({ width: arg[0], height: arg[1] });
    await settle(page);
  },
  // ["fits the app", [w, h]]
  //                    makes the app w by h pixels, and the workspace fits
  //                    it: nothing scrolls, the three columns and the clip
  //                    panel under them reach the app's edge, a gap
  //                    between each, with no strip of nothing anywhere,
  //                    the video preview grows until it runs out of width
  //                    or height, and every button and field lies whole
  //                    inside the app and inside what clips it, unless it
  //                    is in a list or a column that scrolls to it
  async "fits the app"(walk, arg) {
    const { page } = walk;
    const [width, height] = arg;
    await page.setViewportSize({ width, height });
    await settle(page);
    walk.wrong = await page.evaluate(fitProblem);
  },
  // ["square buttons"] every button in the row under the clip timeline
  //                    that wears an icon or a key's letter is as wide as
  //                    it is tall, and as tall as every control
  async "square buttons"(walk) {
    const { page } = walk;
    const got = await page.evaluate(() => {
      const h = parseFloat(getComputedStyle(document.documentElement).getPropertyValue("--control-h"));
      return { h, sizes: [...document.querySelectorAll(".detail .row .glyph")].map((b) => [b.title || b.textContent.trim(), b.getBoundingClientRect().width, b.getBoundingClientRect().height]) };
    });
    const off = got.sizes.filter(([, w, h]) => Math.abs(w - got.h) > 0.01 || Math.abs(h - got.h) > 0.01);
    if (got.sizes.length < 5) walk.wrong = `the row under the clip timeline has ${got.sizes.length} buttons with an icon, not the row`;
    else if (off.length) walk.wrong = `${off.length} of ${got.sizes.length} buttons are not ${got.h} by ${got.h}, the first, "${off[0][0].slice(0, 40)}", is ${off[0][1].toFixed(2)} by ${off[0][2].toFixed(2)}`;
  },
  // ["restart"]        closes the app and opens it again on the episode
  async restart(walk) {
    const { page } = walk;
    const path = await page.evaluate(() => [...window.__calls].reverse().find((c) => c.name === "State")?.args[0]);
    await control(url, "/reopen");
    await reload(page);
    await page.locator("aside li", { hasText: path.split("/").pop() }).first().waitFor();
    await fromSidebar(page, () => page.locator("aside li", { hasText: path.split("/").pop() }).first().click());
    await settle(page);
  },
  // ["updates", how]   opens the Updates page from the sidebar on a build
  //                    as how says: from the channel how.from, or made on
  //                    the Mac without it, with how.stored picked by a
  //                    build before it, and the channels how.list on the
  //                    list, each with a newer build, and those in
  //                    how.conflict said to no longer merge into main,
  //                    those in how.merged and how.closed said to have
  //                    been merged or closed,
  //                    or with how.offline the list read from a port
  //                    nothing listens on, and with how.builds a Mac that
  //                    can build the app itself
  async updates(walk, arg) {
    const { page } = walk;
    const q = new URLSearchParams({
      from: arg.from ?? "",
      stored: arg.stored ?? "",
      list: arg.list ?? "",
      conflict: arg.conflict ?? "",
      merged: arg.merged ?? "",
      closed: arg.closed ?? "",
      offline: arg.offline ? "1" : "",
      builds: arg.builds ? "1" : "",
    });
    await control(url, `/updates?${q}`);
    await fromSidebar(page, () => page.locator("aside").getByText("Updates", { exact: true }).first().click());
    await page.locator("#channel").waitFor();
    await settle(page);
  },
  // ["follow", name]   picks the channel of this name in the Updates
  //                    page's list, and reads the page in the next frame
  async follow(walk, arg) {
    const { page } = walk;
    await page.locator("#channel").click();
    await page.getByRole("option", { name: arg, exact: true }).click();
    const read = await page.evaluate(
      (src) => new Promise((done) => requestAnimationFrame(() => done(new Function(`return (${src})()`)()))),
      readUpdates.toString(),
    );
    walk.picked = { name: arg, ...read };
  },
  // ["channel", name]  the Updates page's list comes to say this, waited
  //                    for on the page
  async channel(walk, arg) {
    const { page } = walk;
    const now = await updatesComeTo(page, (u) => u.channel === arg);
    if (now.channel !== arg) walk.wrong = `the list says ${now.channel || "nothing"}, not ${arg}`;
  },
  // ["choices", names, picked]
  //                    the list offers these channels and nothing else, in
  //                    this order, with this one picked, or none with ""
  async choices(walk, arg) {
    const { page } = walk;
    const [names, want] = arg;
    await page.locator("#channel").click();
    await page.getByRole("option").first().waitFor();
    const rows = await page.evaluate(() =>
      [...document.querySelectorAll('[role="option"]')].map((o) => ({
        name: (o.textContent ?? "").replace(/\s+/g, " ").trim(),
        picked: o.hasAttribute("data-selected") || o.getAttribute("aria-selected") === "true",
      })),
    );
    await page.keyboard.press("Escape");
    await page.locator('[role="listbox"]').waitFor({ state: "detached" });
    const got = rows.map((r) => r.name);
    const on = rows.filter((r) => r.picked).map((r) => r.name);
    if (JSON.stringify(got) !== JSON.stringify(names)) walk.wrong = `the list offers ${JSON.stringify(got)}, not ${JSON.stringify(names)}`;
    else if (JSON.stringify(on) !== JSON.stringify(want ? [want] : [])) {
      walk.wrong = `the list has ${on.length ? on.join(", ") : "nothing"} picked, not ${want || "nothing"}`;
    }
  },
  // ["status", head, more]
  //                    the line under the build comes to say this head,
  //                    waited for on the page, and more somewhere after it
  async status(walk, arg) {
    const { page } = walk;
    const [head, more] = [arg].flat();
    const now = await updatesComeTo(page, (u) => u.head === head);
    if (now.head !== head) walk.wrong = `the line under the build says ${now.head || "nothing"}, not ${head}`;
    else if (more && !now.more.includes(more)) walk.wrong = `under ${head} it says ${JSON.stringify(now.more)}, not ${JSON.stringify(more)}`;
  },
  // ["build mark", what]
  //                    the line under the build starts with this mark,
  //                    "check", "triangle" or "dot", and ", warning" when
  //                    it wears the colour of a warning
  async "build mark"(walk, arg) {
    const { page } = walk;
    const now = await updatesComeTo(page, (u) => u.mark === arg);
    if (now.mark !== arg) walk.wrong = `the line under the build starts with ${now.mark || "no mark"}, not ${arg}`;
  },
  // ["update detail", starts]
  //                    under the line under the build, what the system
  //                    said starts with these words, on one line at the
  //                    height of a control however long it is, on one row
  //                    with Try again, starting where the words start and
  //                    Try again ending under the list of channels, and its
  //                    button puts it on the clipboard and says Copied
  async "update detail"(walk, arg) {
    const { page } = walk;
    const detail = page.locator(".card.asks .detail");
    await detail.waitFor();
    const seen = await detail.evaluate((d) => {
      const code = d.querySelector("code");
      const row = d.closest(".item");
      const box = (el) => el?.getBoundingClientRect() ?? null;
      const act = box(row?.querySelector("button.act"));
      const line = parseFloat(getComputedStyle(code).lineHeight);
      return {
        text: (code?.textContent ?? "").trim(),
        height: d.getBoundingClientRect().height,
        control: parseFloat(getComputedStyle(document.documentElement).getPropertyValue("--control-h")),
        // The field has the height of a control whatever is in it, so
        // the words are measured: one line high, wider than they are
        // shown and so scrolling, inside the field.
        code: box(code),
        lines: code ? Math.round(code.getBoundingClientRect().height / line) : 0,
        scrolls: !!code && code.scrollWidth > code.clientWidth,
        // Playwright's Chromium hides scroll bars, so one that a Mac
        // set to show them always would draw is not there to measure.
        // What keeps it away is read instead.
        bar: code ? getComputedStyle(code).scrollbarWidth : "",
        field: box(d),
        act,
        words: box(row?.querySelector(".words")),
        pick: box(d.closest(".card")?.querySelector("button.pick")),
      };
    });
    if (!seen.text.startsWith(arg)) {
      walk.wrong = `what the system said is ${JSON.stringify(seen.text)}`;
      return;
    }
    if (seen.height !== seen.control) {
      walk.wrong = `what the system said is ${seen.height} px high, not one line of ${seen.control} px`;
      return;
    }
    if (seen.lines !== 1 || !seen.scrolls) {
      walk.wrong = `what the system said is ${seen.lines} lines, ${seen.scrolls ? "scrolling" : "not scrolling"}, not one line that scrolls`;
      return;
    }
    if (seen.code.top < seen.field.top || seen.code.bottom > seen.field.bottom || seen.code.left < seen.field.left || seen.code.right > seen.field.right) {
      walk.wrong = `what the system said spills out of its field`;
      return;
    }
    if (seen.bar !== "none") {
      walk.wrong = `the field may draw a scroll bar inside its line, its scrollbar-width is ${seen.bar}`;
      return;
    }
    // Tim saw the field under the words and Try again beside them both,
    // lined up with neither (#417): the two share a row, the field
    // starting where the words start, Try again ending where the list
    // of channels above it ends.
    const { field, act, words, pick } = seen;
    if (!act) {
      walk.wrong = "there is no Try again in the row of what the system said";
      return;
    }
    if (act.top !== field.top || act.bottom !== field.bottom) {
      walk.wrong = `Try again spans ${act.top} to ${act.bottom} px, the field ${field.top} to ${field.bottom} px, not one row`;
      return;
    }
    if (act.left <= field.right) {
      walk.wrong = `Try again starts at ${act.left} px, inside the field that ends at ${field.right} px`;
      return;
    }
    if (field.left !== words.left) {
      walk.wrong = `the field starts at ${field.left} px, the words above it at ${words.left} px`;
      return;
    }
    if (pick && act.right !== pick.right) {
      walk.wrong = `Try again ends at ${act.right} px, the list of channels above it at ${pick.right} px`;
      return;
    }
    // The answer to the copy is the signal the clipboard was written.
    const copiedOnGo = page.waitForResponse((r) => {
      if (!r.url().includes("/call")) return false;
      try {
        return JSON.parse(r.request().postData() ?? "{}").name?.split(".").pop() === "Copy";
      } catch {
        return false;
      }
    });
    // The button says Copied in the frame of the click, and goes back
    // a moment later, so it is read in the same call as the click, on
    // the frame after it, never in a later call that may come too late.
    const label = await detail.locator("button.copy").evaluate(async (b) => {
      b.click();
      await new Promise((r) => requestAnimationFrame(() => r()));
      return b.getAttribute("aria-label");
    });
    await copiedOnGo;
    const onClipboard = await control(url, "/clipboard");
    if (label !== "Copied") walk.wrong = `the copy button says ${label} after the click, not Copied`;
    else if (onClipboard !== seen.text) walk.wrong = `the clipboard holds ${JSON.stringify(onClipboard)}, not what the system said`;
  },
  // ["rail mark", what]
  //                    Updates at the foot of the sidebar wears this mark
  //                    now, in the frame the line under the build is read
  //                    in, since both are drawn from the one state: "none",
  //                    or a "dot" and its colour, ", accent", ", warning"
  //                    or ", failure", read from what is painted
  async "rail mark"(walk, arg) {
    const { page } = walk;
    const now = await page.evaluate(railMark);
    if (now !== arg) walk.wrong = `Updates in the sidebar wears ${now}, not ${arg}`;
  },
  // ["warned"]         the list wears the colour of a warning
  async warned(walk) {
    const { page } = walk;
    const now = await updatesComeTo(page, (u) => u.warned);
    if (!now.warned) walk.wrong = `the list does not wear the colour of a warning`;
  },
  // ["erred"]          the list wears the colour of a failure
  async erred(walk) {
    const { page } = walk;
    const now = await updatesComeTo(page, (u) => u.erred);
    if (!now.erred) walk.wrong = `the list does not wear the colour of a failure`;
  },
  // ["fits"]           the list's trigger is as wide as the channel it
  //                    names, with no room kept for a longer one
  async fits(walk) {
    const { page } = walk;
    const now = await updatesPage(page);
    if (now.slack < 0 || now.slack > 60) walk.wrong = `the list's trigger keeps ${Math.round(now.slack)} px beside ${now.channel}, room for a longer name`;
  },
  // ["relaunch", how]  the line under the build offers Relaunch, "waits"
  //                    greyed out with its title saying it waits for the
  //                    search, and "ready" usable again once the page
  //                    says so, and the line wears the card's own
  //                    background
  async relaunch(walk, arg) {
    const { page } = walk;
    const waits = arg === "waits";
    const read = () =>
      page.evaluate(() => {
        const line = document.querySelectorAll(".card.asks > .item")[1];
        const button = line?.querySelector("button");
        const card = line?.closest(".card");
        return {
          words: (button?.textContent ?? "").trim(),
          off: !!button?.disabled,
          title: button?.title ?? "",
          // A row with nothing chosen in it lets the card show through.
          lit: !!line && getComputedStyle(line).backgroundColor !== "rgba(0, 0, 0, 0)" && getComputedStyle(line).backgroundColor !== getComputedStyle(card).backgroundColor,
        };
      });
    const now = await seenUntil(page, url, read, (now) => now.words === "Relaunch" && now.off === waits);
    if (now.words !== "Relaunch") walk.wrong = `the line under the build offers ${now.words || "nothing"}, not Relaunch`;
    else if (now.off !== waits) walk.wrong = waits ? "Relaunch can be pressed while a search runs" : "Relaunch stayed greyed out after the search ended";
    else if (waits && now.title !== "Waits until the search is done") walk.wrong = `Relaunch's title says ${JSON.stringify(now.title)}`;
    else if (now.lit) walk.wrong = "the line under the build wears a grey of its own, which reads as greyed out";
  },
  // ["no check"]       the line under the build offers no button
  async "no check"(walk) {
    const { page } = walk;
    const now = await updatesPage(page);
    if (now.button) walk.wrong = `the line under the build offers ${now.button}`;
  },
  // ["at once", words] in the frame after the pick, the list said the
  //                    channel picked and the button under it these words
  async "at once"(walk, arg) {
    if (walk.picked?.channel !== walk.picked?.name) walk.wrong = `in the frame after picking ${walk.picked?.name}, the list said ${walk.picked?.channel || "nothing"}`;
    else if (walk.picked.button !== arg) walk.wrong = `in the frame after the pick, the button said ${walk.picked.button || "nothing"}, not ${arg}`;
  },
  // ["turn", way]      a click on the icon beside Check turns the button
  //                    to this way: in the next frame, before Go answered,
  //                    the icon names it, the button says Checking and no
  //                    list opened. The icon stands where it stood before,
  //                    as high as the button beside it, the two sharing
  //                    one line, and rolls by top alone, which the page
  //                    moves itself, see Split.svelte
  async turn(walk, arg) {
    const { page } = walk;
    await control(url, "/hold?call=SetUpdateMode&gate=shut");
    const seen = await page.evaluate((src) => {
      const read = new Function(`return (${src})()`);
      const flip = () => document.querySelector(".card.asks .flip");
      const edge = () => Math.round(flip().getBoundingClientRect().right);
      const before = edge();
      flip().click();
      return new Promise((done) =>
        requestAnimationFrame(() => {
          const moves = flip().getAnimations({ subtree: true }).flatMap((a) => a.effect.getKeyframes().flatMap((k) => Object.keys(k)));
          const [icon, word] = [flip(), flip().previousElementSibling].map((e) => e.getBoundingClientRect());
          done({
            before,
            after: edge(),
            way: flip().getAttribute("aria-label"),
            button: read().button,
            list: document.querySelectorAll('[role="option"]').length,
            by: [...new Set(moves)].filter((k) => !["offset", "computedOffset", "easing", "composite"].includes(k)).join(),
            shares: icon.top === word.top && icon.height === word.height && icon.left - word.right === -1,
          });
        }),
      );
    }, readUpdates.toString());
    await control(url, "/hold?call=SetUpdateMode&gate=open");
    if (!seen.way?.startsWith(`${arg}. `)) walk.wrong = `in the frame after the click the icon says ${seen.way}, not ${arg}`;
    else if (seen.button !== "Checking") walk.wrong = `in the frame after the click the button says ${seen.button}`;
    else if (seen.list) walk.wrong = "the icon opened a list";
    else if (seen.before !== seen.after) walk.wrong = `the icon moved by ${seen.after - seen.before} px as it turned`;
    else if (seen.by !== "top") walk.wrong = `the icons roll by ${seen.by || "nothing"}, not by top alone`;
    else if (!seen.shares) walk.wrong = "the icon and the button beside it do not share one line at one height";
  },
  // ["beam round both"]
  //                    while the button under the build works, the one beam
  //                    runs round it and its icon together, on their line,
  //                    and what is done fills them from the button's left
  //                    end, see beamsOff
  async "beam round both"(walk) {
    const { page } = walk;
    await pageUntil(page, () => !!document.querySelector(".card.asks .ring"));
    const seen = await page.evaluate(() => {
      const box = (e) => e.getBoundingClientRect();
      const flip = document.querySelector(".card.asks .flip");
      const [word, icon] = [box(flip.previousElementSibling), box(flip)];
      const beams = [...document.querySelectorAll(".card.asks .ring")].map(box);
      return { beams: beams.map((b) => [b.left, b.top, b.right, b.bottom]), both: [word.left, word.top, icon.right, icon.bottom] };
    });
    const off = await beamsOff(page);
    if (JSON.stringify(seen.beams) !== JSON.stringify([seen.both])) {
      walk.wrong = `the beam runs at ${JSON.stringify(seen.beams)}, where the button and its icon lie at ${JSON.stringify(seen.both)}`;
    } else if (off.length) walk.wrong = `while the button works, ${off.join(", and ")}`;
  },
  // ["update button", words]  the button under the build comes to say these words
  async "update button"(walk, arg) {
    const now = await updatesComeTo(walk.page, (u) => u.button === arg);
    if (now.button !== arg) walk.wrong = `the button says ${now.button || "nothing"}, not ${arg}`;
  },
};

// The Updates page: what its list says, and the line under the build. It
// is read in the page, so it can be read in the frame after a pick, see
// "follow".
function readUpdates() {
  const text = (el) => (el?.textContent ?? "").replace(/\s+/g, " ").trim();
  const line = document.querySelectorAll(".card.asks > .item")[1];
  return {
    channel: text(document.querySelector("#channel .said > span:not(.room)")),
    head: text(line?.querySelector(".head")),
    more: text(line?.querySelector(".words .muted")),
    button: text(line?.querySelector("button")),
    mark: markOf(line?.querySelector(".mark")),
    warned: !!document.querySelector("#channel")?.classList.contains("warn"),
    erred: !!document.querySelector("#channel")?.classList.contains("err"),
    // What the trigger has beside the name it says: its padding, the gap
    // and the mark, about 54 pixels, and more once room is kept for a
    // longer name.
    slack: (() => {
      const trigger = document.querySelector("#channel");
      const said = trigger?.querySelector(".said > span:not(.room)");
      return trigger && said ? trigger.getBoundingClientRect().width - said.getBoundingClientRect().width : -1;
    })(),
  };

  // The mark by its shape, and whether it is drawn in the colour of a
  // warning, read from what is painted rather than from a class.
  function markOf(mark) {
    if (!mark) return "";
    const probe = document.createElement("span");
    probe.style.color = "var(--warn)";
    // In the head, so the read changes nothing a wait on the page's
    // body sees, see seenUntil in bridge.mjs.
    document.head.append(probe);
    const warn = getComputedStyle(probe).color;
    probe.remove();
    const dot = mark.querySelector(".dot");
    // The icon by its name, which Lucide puts on the svg. Its outline is
    // no guide: the triangle's path once ended in Z and no longer does.
    const shape = dot
      ? "dot"
      : mark.querySelector("svg.lucide-triangle-alert")
        ? "triangle"
        : mark.querySelector("svg.lucide-check")
          ? "check"
          : "";
    const colour = dot ? getComputedStyle(dot).backgroundColor : getComputedStyle(mark).color;
    return colour === warn ? `${shape}, warning` : shape;
  }
}

const updatesPage = (page) => page.evaluate(readUpdates);

// The mark on Updates in the sidebar, by the colour its dot is painted
// in, "none" without one. Tim followed a pull request that closed and the
// Updates page wore a warning while the sidebar wore nothing, #406.
function railMark() {
  const button = [...document.querySelectorAll("aside button.nav")].find((b) =>
    (b.textContent ?? "").includes("Updates"),
  );
  const dot = button?.querySelector(".mark .dot");
  if (!dot || getComputedStyle(dot).display === "none") return "none";
  const paint = (v) => {
    const probe = document.createElement("span");
    probe.style.color = `var(${v})`;
    document.body.append(probe);
    const c = getComputedStyle(probe).color;
    probe.remove();
    return c;
  };
  const colour = getComputedStyle(dot).backgroundColor;
  const named = { "--accent": "accent", "--warn": "warning", "--err": "failure" };
  for (const [v, name] of Object.entries(named)) if (colour === paint(v)) return `dot, ${name}`;
  return `dot, ${colour}`;
}

// What the Updates page says once it says what ok wants, see seenUntil.
const updatesComeTo = (page, ok) => seenUntil(page, url, () => updatesPage(page), ok);

// The workspace's parts, where they stand and how big they are, as the
// stylesheet lays them out for the app's size.
const workspaceParts = (page) =>
  page.evaluate(() => {
    const box = (s) => document.querySelector(s)?.getBoundingClientRect();
    const parts = {
      viewer: box(".viewer"),
      picture: box(".screen"),
      "range picker": box(".track[aria-label='The range picker']"),
      "clip timeline": box(".track[aria-label='The clip timeline']"),
      settings: box(".stage > :first-child"),
      clips: box(".stage > :last-child"),
      "a settings field": box(".settings input"),
      "a clip card": box("aside ol li"),
    };
    const out = {};
    for (const [k, b] of Object.entries(parts)) if (b) out[k] = { x: b.left, y: b.top, w: b.width, h: b.height };
    const rows = [...document.querySelectorAll(".detail .row")].map((e) => e.getBoundingClientRect().bottom);
    out.app = { w: innerWidth, h: innerHeight, foot: Math.max(...rows) };
    return out;
  });

// What is wrong with how the workspace fits the app at its size, or null,
// see ["fits the app"]. In the page.
function fitProblem() {
  const W = innerWidth;
  const H = innerHeight;
  const at = `at ${W} by ${H}`;
  const root = document.documentElement;
  if (root.scrollWidth > W || root.scrollHeight > H) return `${at} the app scrolls, it is ${root.scrollWidth} by ${root.scrollHeight}`;
  const token = (n) => parseFloat(getComputedStyle(root).getPropertyValue(n));
  const [gap, edge] = [token("--gap"), token("--edge")];
  const box = (s) => document.querySelector(s)?.getBoundingClientRect();
  const main = box("main");
  const stage = box(".stage");
  const detail = box(".detail");
  if (!main || !stage || !detail) return `${at} there is no workspace`;
  const [settings, middle, clips] = [...document.querySelector(".stage").children].map((c) => c.getBoundingClientRect());
  const viewer = box(".viewer");
  const range = box(".track[aria-label='The range picker']");
  const timeline = box(".clip-timeline");
  const row = box(".detail > .row");
  const control = box(".detail > .row > button");
  if (!settings || !middle || !clips || !viewer || !range || !timeline || !row || !control) return `${at} a part of the workspace is missing`;
  // Each pair is what it is and what it should be, a strip of nothing or
  // a part pushed off the app wherever they differ.
  const lines = {
    "the columns' left edge after the rail": [stage.left, main.left + gap],
    // The settings column reaches past its edge by its padding, see
    // .settings in Episode.svelte, so its words start at the edge.
    "the settings' left edge": [settings.left + parseFloat(getComputedStyle(document.querySelector(".stage").firstElementChild).paddingLeft), stage.left],
    "the columns' top under the bar": [stage.top, main.top + gap],
    "the columns' right edge": [stage.right, W - gap],
    "the clip panel's left edge": [detail.left, stage.left],
    "the clip panel's right edge": [detail.right, W - gap],
    "the clip panel under the columns": [detail.top, stage.bottom + gap],
    "the clip panel's foot": [detail.bottom, H - edge],
    "the video preview after the settings": [middle.left, settings.right + gap],
    "the clips after the video preview": [clips.left, middle.right + gap],
    "the clips' right edge": [clips.right, stage.right],
    "the settings' foot": [settings.bottom, stage.bottom],
    "the clips' foot": [clips.bottom, stage.bottom],
    "the video preview's top": [viewer.top, stage.top],
    "the range picker under the video preview": [range.top, viewer.bottom + gap],
    "the range picker's foot": [range.bottom, stage.bottom],
    "the clip timeline's left edge": [timeline.left, detail.left],
    "the clip timeline's right edge": [timeline.right, detail.right],
    // The controls stand one gap under the clip timeline, and the row is
    // only as tall as they are, so no room is left over above them.
    "the controls under the clip timeline": [control.top, timeline.bottom + gap],
    "the row of controls' foot": [row.bottom, control.bottom],
  };
  for (const [what, [is, want]] of Object.entries(lines)) {
    if (Math.abs(is - want) > 0.5) return `${at} ${what} is at ${is}, not ${want}`;
  }
  // The playhead on each track runs past its borders and stops short of
  // whatever stands round it: the video preview over the range picker,
  // the line under it, and the controls under the clip timeline. One
  // that ran the whole gap touched them, found by Tim.
  for (const head of document.querySelectorAll(".playhead")) {
    const h = head.getBoundingClientRect();
    if (!h.height) continue;
    const onRange = h.top < detail.top;
    const [over, under] = onRange ? [viewer.bottom, detail.top] : [detail.top + 1, control.top];
    const track = onRange ? range : timeline;
    if (h.top <= over + 0.5 || h.bottom >= under - 0.5) return `${at} the playhead on the ${onRange ? "range picker" : "clip timeline"} runs from ${h.top} to ${h.bottom}, into what stands at ${over} and ${under}`;
    if (h.top >= track.top - 8 || h.bottom <= track.bottom + 8) return `${at} the playhead on the ${onRange ? "range picker" : "clip timeline"} runs from ${h.top} to ${h.bottom}, no further past its track than a keyframe`;
  }
  // The picture grows until it runs out of width or height, whichever
  // comes first, and keeps its shape.
  if (Math.abs(viewer.width - middle.width) > 0.5 && Math.abs(viewer.height - (range.top - gap - stage.top)) > 0.5) {
    return `${at} the video preview is ${viewer.width} by ${viewer.height} in a column ${middle.width} wide with ${range.top - gap - stage.top} of height, a strip of nothing on both`;
  }
  // Whatever clips a button or a field, short of a list or a column that
  // scrolls to it, holds it whole. The grips on the tracks are not among
  // them: they stand where their moment is, and a track zoomed in shows
  // only some of them, by design.
  const scrolls = (e) => {
    const o = getComputedStyle(e);
    return /(auto|scroll)/.test(o.overflowX + o.overflowY) && (e.scrollHeight > e.clientHeight || e.scrollWidth > e.clientWidth);
  };
  const clipsIt = (e) => getComputedStyle(e).overflowX !== "visible" || getComputedStyle(e).overflowY !== "visible";
  for (const c of document.querySelectorAll("main button, main input")) {
    const b = c.getBoundingClientRect();
    if (!b.width || !b.height || getComputedStyle(c).visibility === "hidden") continue;
    const name = c.getAttribute("aria-label") || c.title || c.textContent.trim().slice(0, 30) || c.className;
    let cut = null;
    let scrolled = false;
    for (let e = c.parentElement; e && e !== document.body; e = e.parentElement) {
      if (scrolls(e)) {
        scrolled = true;
        break;
      }
      if (!clipsIt(e)) continue;
      const p = e.getBoundingClientRect();
      if (b.left < p.left - 0.5 || b.right > p.right + 0.5 || b.top < p.top - 0.5 || b.bottom > p.bottom + 0.5) cut ??= e;
    }
    if (scrolled) continue;
    if (b.left < -0.5 || b.top < -0.5 || b.right > W + 0.5 || b.bottom > H + 0.5) return `${at} "${name}" lies past the app's edge, from ${b.left},${b.top} to ${b.right},${b.bottom}`;
    if (cut) return `${at} "${name}" is cut off by the ${cut.tagName.toLowerCase()}.${cut.className.split(" ")[0]} it lies in`;
  }
  return null;
}

// The sizes from `from` down to `to` the resize steps through, largest
// first. Every one when WALKSWEEP=every, as the nightly walks do. Else
// pairs of neighbouring sizes, a pixel apart, 13 pixels from one pair to
// the next, and the smallest. The rules are about one step to the next,
// and a part that saws by a half pixel every other step does it in any
// pair. 13 is odd, so one pair starts on an odd size and the next on an
// even one. Each size in `around`, where the layout switches from one
// rule to another, is walked with the size on either side of it.
function resizeSizes(from, to, around = [], every = process.env.WALKSWEEP === "every") {
  const sizes = new Set();
  for (let s = from; s >= to; s -= every ? 1 : 13) {
    sizes.add(s);
    if (!every && s - 1 >= to) sizes.add(s - 1);
  }
  sizes.add(to);
  for (const at of around) for (const s of [at + 1, at, at - 1]) if (s <= from && s >= to) sizes.add(s);
  return [...sizes].sort((a, b) => b - a);
}

// What is wrong with the workspace as the app is dragged smaller, by its
// height and then by its width, see resizeSizes, or null.
async function resizeProblem(page) {
  // Where the layout switches from one rule to another, worked out from
  // the tokens in app.css and the workspace in Episode.svelte: the width
  // where the sides beside the picture stop standing at their smallest
  // and grow with the app, 2/5 of it, see --spans, and the height where
  // the picture stops taking the height and is as wide as the middle
  // column, at the 1500 the height sweep walks, see --pic-h.
  const [spansGrow, picWidest] = await page.evaluate((width) => {
    const token = (n, at = document.documentElement) => parseFloat(getComputedStyle(at).getPropertyValue(n));
    const least = 2 * (token("--rail") + token("--gap") + token("--settings-w"));
    const spans = Math.max(least, Math.floor((width * 2) / 5));
    const ar = token("--ar", document.querySelector("section[style*='--ar']"));
    const widest = (width - spans - 2 * token("--gap")) / ar;
    const down = 4 * token("--gap") + 1 + token("--control-h");
    const above = token("--bar-h") + token("--gap") + token("--edge");
    return [Math.round((least * 5) / 2), Math.round(widest + down + 1.5 * token("--wave-min") + above)];
  }, 1500);
  const sweeps = [
    // Down to the app's smallest, 960 by 640, see main.go.
    { by: "height", sizes: resizeSizes(1000, 640, [picWidest]).map((h) => [1500, h]) },
    { by: "width", sizes: resizeSizes(1700, 960, [spansGrow]).map((w) => [w, 1000]) },
  ];
  const sideColumns = await page.evaluate(() => {
    const s = document.querySelector(".stage");
    return s ? getComputedStyle(s).gridTemplateColumns : "";
  });
  if (!sideColumns) return "there is no workspace to resize";
  for (const { by, sizes } of sweeps) {
    const seen = [];
    for (const [width, height] of sizes) {
      await page.setViewportSize({ width, height });
      const parts = await workspaceParts(page);
      // The two sides measured from the app's own edges, the rail and a
      // space in front of the settings and a space after the clips, so
      // the picture stands in the middle of the app.
      const [left, right] = await page.evaluate(() => {
        const [l, , r] = getComputedStyle(document.querySelector(".stage")).gridTemplateColumns.split(" ").map(parseFloat);
        const token = (n) => parseFloat(getComputedStyle(document.documentElement).getPropertyValue(n));
        return [token("--rail") + token("--gap") + l, r + token("--gap")];
      });
      if (Math.abs(left - right) > 1) return `at ${width} by ${height} the sides beside the picture are ${left} and ${right} wide from the app's edges`;
      for (const [k, b] of Object.entries(parts)) {
        if (k === "app") continue;
        for (const [m, v] of Object.entries(b)) {
          if (Math.abs(v - Math.round(v)) > 0.01) return `at ${width} by ${height} the ${k}'s ${m} is ${v}, between two pixels`;
        }
      }
      const edge = parts.app.w - (parts.clips.x + parts.clips.w);
      const foot = parts.app.h - parts.app.foot;
      seen.push({ parts, left, edge, foot, width, height });
    }
    const first = seen[0];
    for (const step of seen) {
      if (step.edge !== first.edge) return `at ${step.width} by ${step.height} the clips end ${step.edge} pixels from the app's right, not ${first.edge}`;
      if (step.foot !== first.foot) return `at ${step.width} by ${step.height} the workspace ends ${step.foot} pixels from the app's foot, not ${first.foot}`;
      if (by === "height" && step.left !== first.left) return `the sides beside the picture went from ${first.left} to ${step.left} wide while only the height changed`;
    }
    for (const k of Object.keys(first.parts)) {
      if (k === "app") continue;
      for (const m of ["x", "y", "w", "h"]) {
        let up = 0;
        let down = 0;
        for (let i = 1; i < seen.length; i++) {
          const d = seen[i].parts[k][m] - seen[i - 1].parts[k][m];
          if (d > 0.01) up++;
          if (d < -0.01) down++;
        }
        if (up && down) return `dragging the app's ${by}, the ${k}'s ${m} moved ${down} times one way and ${up} times the other`;
      }
    }
  }
  await page.setViewportSize({ width: 1500, height: 1000 });
  return null;
}

// The models the settings name: what finds clips, here or in the cloud,
// and what hears.
async function modelsNamed(page) {
  const s = await ask(page, "GetSettings");
  return { planner: s.planner, llmModel: s.llmModel, apiModel: s.apiModel, asrModel: s.asrModel };
}
