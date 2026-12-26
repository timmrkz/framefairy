import { describe, expect, it } from "vitest";
import { marksOf, otherChoices, search, type SearchArea } from "./settingsearch";

// The settings in short, with the words of their info marks.
const areas: SearchArea[] = [
  {
    id: "finding",
    head: "Clip model",
    note: "A language model reads the transcript. A model in the cloud works with an API key of your own from that company.",
    rows: [
      { id: "model", name: "Find clips with", choices: ["Claude Sonnet 5", "Gemma 4 26B A4B", "Gemma 4 12B"], line: "Ready, Google", also: "cloud, local, on this machine" },
      { id: "downloaded", name: "Downloaded models" },
    ],
  },
  { id: "clips", head: "Clips", rows: [{ id: "output", name: "Save clips to", line: "/Users/me/Movies", also: "output, export, folder" }] },
  { id: "appearance", head: "Appearance", rows: [{ id: "colour", name: "Accent colour" }] },
  { id: "licence", head: "Licence", note: "The key is kept in the keychain.", rows: [{ id: "licence", name: "Licence key", line: "None yet.", also: "license" }] },
  {
    id: "advanced",
    head: "Advanced",
    rows: [
      { id: "folder", name: "Training data folder", line: "Where the records go." },
      { id: "check ffmpeg", name: "ffmpeg", group: "What the app found" },
      { id: "check fonts", name: "Caption fonts", group: "What the app found" },
    ],
  },
];

const shows = (typed: string) => {
  const f = search(areas, typed);
  return areas.flatMap((a) => {
    const rows = a.rows.filter((r) => f.row(a.id, r.id)).map((r) => r.id);
    return rows.length ? [`${a.id}: ${rows.join(", ")}`] : [];
  });
};

describe("search", () => {
  it("shows everything with nothing typed", () => {
    expect(search(areas, "  ").searching).toBe(false);
    expect(shows("")).toHaveLength(areas.length);
  });

  it("finds a row by its name, and only that row of its area", () => {
    expect(shows("FFMPEG")).toEqual(["advanced: check ffmpeg"]);
    expect(search(areas, "ffmpeg").count).toBe(1);
  });

  it("finds a row by a choice of its list, chosen or not", () => {
    expect(shows("gemma")).toEqual(["finding: model"]);
    expect(shows("claude")).toEqual(["finding: model"]);
  });

  it("finds a row by the line under its name, as typed and never by its letters", () => {
    expect(shows("movies")).toEqual(["clips: output"]);
    expect(shows("mvies")).toEqual([]);
  });

  it("shows an area whole when its head holds what was typed", () => {
    expect(shows("advanced")).toEqual(["advanced: folder, check ffmpeg, check fonts"]);
    expect(search(areas, "advanced").count).toBe(3);
  });

  it("shows every row under a head inside its area that holds it", () => {
    expect(shows("app found")).toEqual(["advanced: check ffmpeg, check fonts"]);
  });

  it("finds a row by another word for it, from the start of that word", () => {
    expect(shows("license")).toEqual(["licence: licence"]);
    expect(shows("export")).toEqual(["clips: output"]);
    expect(shows("folder")).toEqual(["clips: output", "advanced: folder"]);
    expect(shows("local")).toEqual(["finding: model"]);
    expect(shows("cloud")).toEqual(["finding: model"]);
    expect(shows("cense")).toEqual([]);
  });

  it("shows and counts every row of an area that shows whole", () => {
    const [finding, ...rest] = areas;
    const found = search([{ ...finding, whole: true }, ...rest], "claude");
    expect(found.row("finding", "downloaded")).toBe(true);
    expect(found.count).toBe(2);
  });

  it("finds by the words behind an info mark only when no name holds them", () => {
    expect(shows("api key")).toEqual(["finding: model, downloaded"]);
    expect(search(areas, "api key").mode).toBe("notes");
    // Both notes hold key, and so does a name, which comes first.
    expect(shows("key")).toEqual(["licence: licence"]);
    expect(search(areas, "key").mode).toBe("exact");
  });

  it("finds by the letters in order only when nothing holds them as typed", () => {
    expect(shows("color")).toEqual(["appearance: colour"]);
    expect(search(areas, "color").mode).toBe("fuzzy");
    expect(shows("licnce")).toEqual(["licence: licence"]);
  });

  it("finds nothing for words in no setting", () => {
    expect(shows("zebra")).toEqual([]);
    expect(search(areas, "zebra")).toMatchObject({ searching: true, count: 0 });
  });
});

describe("marksOf", () => {
  it("marks what made the row show, by the way the search answered", () => {
    expect(marksOf("Save clips to", "clips", "exact")).toEqual([5, 6, 7, 8, 9]);
    expect(marksOf("Clip model", "gem", "exact")).toBeNull();
    expect(marksOf("Colour", "color", "fuzzy")).toEqual([0, 1, 2, 3, 5]);
    expect(marksOf("Colour", "color", "fuzzy", "line")).toBeNull();
  });

  it("marks the words behind an info mark only when they made it show", () => {
    expect(marksOf("API key", "api", "notes", "note")).toEqual([0, 1, 2]);
    expect(marksOf("API key", "api", "exact", "note")).toBeNull();
    expect(marksOf("API key", "api", "notes")).toBeNull();
  });
});

describe("otherChoices", () => {
  it("names the choices that answer other than the one the list has", () => {
    const models = ["Gemma 4 26B A4B", "Gemma 4 12B", "Claude Sonnet 5"];
    expect(otherChoices(models, "Gemma 4 26B A4B", "gemma", "exact")).toEqual(["Gemma 4 12B"]);
    expect(otherChoices(models, "Claude Sonnet 5", "claude", "exact")).toEqual([]);
    expect(otherChoices(models, "Claude Sonnet 5", "", "exact")).toEqual([]);
  });
});
