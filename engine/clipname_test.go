package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"framefairy/engine/fileio"
	"framefairy/engine/timed"

	"golang.org/x/text/unicode/norm"
)

// namingTranscript is a few words heard from 10 s, the first of them
// heard wrong.
func namingTranscript() *Transcript {
	var words []timed.Cue
	for i, text := range []string{"Ick", "hab", "mich", "gestern", "im", "Wald", "verlaufen."} {
		at := 10 + float64(i)*0.5
		words = append(words, timed.Cue{Start: at, End: at + 0.4, Text: text})
	}
	return fromStored(words, nil, 0, 0, nil)
}

// A clip is called by the words it shows now, on its card and in the names
// of its files, so a typo corrected, a start moved or a first word removed
// renames it. It kept the name it was made with, the user's report on
// issue #1015.
func TestAClipIsCalledByTheWordsItShowsNow(t *testing.T) {
	t.Parallel()
	said := namingTranscript()
	found := Clip{ID: "01", Slug: "ick-hab", Title: "Ick hab", Segments: []Segment{{Start: 9.9, End: 14}}}
	corrected := found
	corrected.Corrections = map[string]string{wordKey(10): "Ich"}
	// The same clip corrected another way, named after the first was,
	// so a name kept for its first correction is not the one it gets.
	again := found
	again.Corrections = map[string]string{wordKey(10): "Du"}
	moved := found
	moved.Segments = []Segment{{Start: 10.45, End: 14}}
	removed := found
	removed.RemovedWords = RemovedWords{wordKey(10): true}
	elsewhere := found
	elsewhere.Segments = []Segment{{Start: 40, End: 50}}
	for _, c := range []struct {
		name        string
		clip        Clip
		said        *Transcript
		title, slug string
	}{
		{"as it was found", found, said, "Ick hab mich gestern im Wald verlaufen.", "ick-hab-mich-gestern-im-wald-verlaufen"},
		{"its first word corrected", corrected, said, "Ich hab mich gestern im Wald verlaufen.", "ich-hab-mich-gestern-im-wald-verlaufen"},
		{"its first word corrected again", again, said, "Du hab mich gestern im Wald verlaufen.", "du-hab-mich-gestern-im-wald-verlaufen"},
		{"its first word corrected back", corrected, said, "Ich hab mich gestern im Wald verlaufen.", "ich-hab-mich-gestern-im-wald-verlaufen"},
		{"its start moved past its first word", moved, said, "hab mich gestern im Wald verlaufen.", "hab-mich-gestern-im-wald-verlaufen"},
		{"its first word removed", removed, said, "hab mich gestern im Wald verlaufen.", "hab-mich-gestern-im-wald-verlaufen"},
		{"where no word is heard", elsewhere, said, "Ick hab", "ick-hab"},
		{"with no transcript", found, nil, "Ick hab", "ick-hab"},
	} {
		if title, slug := c.said.Named(c.clip); title != c.title || slug != c.slug {
			t.Errorf("%s, the clip is called %q, %q, not %q, %q", c.name, title, slug, c.title, c.slug)
		}
	}
}

// A clip whose first forty words are removed is called by the words after
// them, with their corrections. Only the corrections of the first twenty
// words said were looked at, removed or not, so a correction of the first
// word left was lost, and the card showed it as heard.
func TestAClipWhoseFirstWordsAreRemovedIsCalledByItsCorrectedWords(t *testing.T) {
	t.Parallel()
	said := fromStored(longHeard(90), nil, 0, 0, nil)
	clip := Clip{ID: "01", Slug: "wort0", Title: "wort0", Segments: []Segment{{Start: 0, End: 29}},
		RemovedWords: RemovedWords{}, Corrections: map[string]string{wordKey(said.HeardWords[2*titleWords].Start): "Erstes"}}
	const removed = 2 * titleWords
	for _, w := range said.HeardWords[:removed] {
		clip.RemovedWords[wordKey(w.Start)] = true
	}
	if title, _ := said.Named(clip); !strings.HasPrefix(title, "Erstes wort41 ") {
		t.Errorf("the clip is called %q, want it to start with its corrected first word", title)
	}
}

// A clip whose first word was corrected after its short was rendered gets
// a short of its new words the next time it is rendered, with its pictures,
// and that short is the clip's own. The short of its old words stays where
// it was, because a short the person has may be posted already, and the
// app never removes one. Rendered again with the same words, it writes
// over its own short.
//
// On the real disk: a short is a file on the disk, see IsShort.
func TestAShortIsNamedByTheWordsItsClipShowsNow(t *testing.T) {
	t.Parallel()
	source, plan := episodeWithPlan(t, "folge")
	dir := fileio.ResolvePath(t.TempDir())
	before := placeShort(t, plan, dir, "01")
	if want := filepath.Join(dir, "wort.mp4"); before != want {
		t.Fatalf("the short was written to %s, not %s", before, want)
	}

	said := fromStored([]timed.Cue{{Start: 2, End: 2.4, Text: "Hallo"}, {Start: 2.5, End: 3, Text: "Welt"}}, nil, 0, 0, nil)
	after := placeShortSaying(t, plan, dir, "01", said)
	if want := filepath.Join(dir, "hallo-welt.mp4"); after != want {
		t.Errorf("rendered with the words Hallo Welt, the short was written to %s, not %s", after, want)
	}
	if _, err := os.Stat(filepath.Join(dir, thumbnailName("hallo-welt", 1))); err != nil {
		t.Errorf("the short's picture is not named by its words: %v", err)
	}
	if c := shortOfClip(t, plan, "01"); c.Short != after || !c.Rendered {
		t.Errorf("the clip says its short is %q, not %q", c.Short, after)
	}
	if !NewMachine(disk).Episode(source).IsShort(after) {
		t.Error("the short of the clip's new words is not taken for its short")
	}
	if _, err := os.Stat(before); err != nil {
		t.Errorf("the short of the old words is gone: %v", err)
	}
	if again := placeShortSaying(t, plan, dir, "01", said); again != after {
		t.Errorf("rendered again with the same words, the short went to %s, not over its own at %s", again, after)
	}
}

// A short is named by its words in their own letters, whatever the
// language, and a name is never more than a file may be called. Every
// letter outside ASCII became a hyphen, so "Über meine Großmutter" was
// ber-meine-gro-mutter.mp4, and a title in Chinese was clip.mp4.
func TestAShortIsNamedInTheLettersOfItsWords(t *testing.T) {
	t.Parallel()
	for title, want := range map[string]string{
		"Über meine Großmutter":      "über-meine-großmutter",
		"Mädchen im Schulhof":        "mädchen-im-schulhof",
		"Café in São Paulo":          "café-in-são-paulo",
		"Smørrebrød":                 "smørrebrød",
		"Мой первый день":            "мой-первый-день",
		"我的第一个记忆":                    "我的第一个记忆",
		"नमस्ते दुनिया":              "नमस्ते-दुनिया",
		"Wir waren sechs Jahre alt.": "wir-waren-sechs-jahre-alt",
		"../../etc/passwd":           "etc-passwd",
		"name.mp4‮gpj.exe":           "name-mp4-gpj-exe",
		"…":                          "clip",
		// What shows nothing is left out, so no name starts with nothing
		// or looks the same as another: the selector after the heart,
		// a Hangul filler, a joiner of marks.
		"❤️ Liebe":    "liebe",
		"\u3164Liebe": "liebe",
		"Lie\u034fbe": "liebe",
		// What is left once they are gone is one letter with its marks,
		// not a letter and marks that were kept apart.
		"Scho\u034f\u0308n":  "schön",
		"Scho\ufe0f\u0308n":  "schön",
		"\u1112\u034f\u1161": "하",
		"- \u0301Liebe":      "liebe",
		// A title too long for a file is cut after its last whole word.
		strings.Repeat("Größe ", 15): strings.TrimSuffix(strings.Repeat("größe-", 10), "-"),
		strings.Repeat("记忆", 40):     strings.Repeat("记忆", 32),
		// Letters of four bytes reach 200 bytes before 64 letters.
		strings.Repeat("𐐨𐐨𐐨𐐨𐐨 ", 10): strings.TrimSuffix(strings.Repeat("𐐨𐐨𐐨𐐨𐐨-", 9), "-"),
	} {
		got := clipSlug(title)
		if got != want {
			t.Errorf("a clip titled %q is named %q, not %q", title, got, want)
		}
		if utf8.RuneCountInString(got) > slugMost || len(got) > slugBytes {
			t.Errorf("the name %q is %d letters and %d bytes long", got, utf8.RuneCountInString(got), len(got))
		}
		// The name a render wrote is checked by making it again, see
		// recordOf, so a name made once stays the same when made again.
		if again := clipSlug(got); again != got {
			t.Errorf("the name %q made again is %q", got, again)
		}
	}
	// The same letters typed on a Mac, where ü can come as u and its
	// mark, make the same name.
	if a, b := clipSlug("Gr\u00fc\u00dfe"), clipSlug("Gru\u0308\u00dfe"); a != b {
		t.Errorf("ü as one letter is named %q, as u and its mark %q", a, b)
	}
}

// A short's name comes from a model's title, from words typed in the
// caption box and from a plan's record, so whatever it is made from, it
// is a name every system takes for a file in the folder it is put in.
func FuzzClipSlug(f *testing.F) {
	for _, seed := range []string{"Über meine Großmutter", "../../etc/passwd", "name.mp4\u202egpj.exe", "❤️ Liebe", "Gru\u0308\u00dfe", "", "记忆"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, title string) {
		got := clipSlug(title)
		if got == "" || !utf8.ValidString(got) || !norm.NFC.IsNormalString(got) {
			t.Fatalf("%q is named %q", title, got)
		}
		if utf8.RuneCountInString(got) > slugMost || len(got) > slugBytes {
			t.Fatalf("%q is named %q, %d letters and %d bytes", title, got, utf8.RuneCountInString(got), len(got))
		}
		if strings.Trim(got, "-_") != got {
			t.Fatalf("%q is named %q, with a hyphen at an end", title, got)
		}
		for _, r := range got {
			if !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.Is(unicode.M, r) && r != '-' && r != '_' || unseen(r) {
				t.Fatalf("%q is named %q, with %U in it", title, got, r)
			}
		}
		if again := clipSlug(got); again != got {
			t.Fatalf("the name %q made again is %q", got, again)
		}
	})
}

// A clip whose words are not known, from a plan without a transcript, is
// named by its title by the same rule, not by the plan's own slug, which
// keeps to ASCII.
func TestAClipWithoutWordsIsNamedByItsTitleInItsOwnLetters(t *testing.T) {
	t.Parallel()
	c := Clip{Title: "Über meine Großmutter", Slug: "ber-meine-gro-mutter"}
	var none *Transcript
	if _, slug := none.Named(c); slug != "über-meine-großmutter" {
		t.Errorf("without a transcript the clip is named %q", slug)
	}
	if _, slug := none.Named(Clip{Slug: "eins"}); slug != "eins" {
		t.Errorf("a clip with no title is named %q, not by its plan's slug", slug)
	}
}
