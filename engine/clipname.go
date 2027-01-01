package engine

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"framefairy/engine/runes"
)

// A clip is called by its first words: its title on its card, and the
// name of its short and of the pictures taken of it, see Clip.ShortName.
// They are made by one rule, here, from the words the clip shows now, so a
// typo corrected in the caption box or a start moved renames the clip.
// They were written into the plan once, when the clip was made, and a clip
// whose first words changed kept the old ones, the user's report on issue
// #1015.
//
// The plan still keeps a title and a slug. The slug names the clip's own
// files in the work folder, see Clip.Basename, and the short a render
// wrote, see recordShort, which writes the name the clip had then.

// titleMost is how long a clip's title may be, in letters, said whole
// words at a time.
const titleMost = 60

// clipTitle is what a clip of these words is called: as many of its first
// words as fit in titleMost letters, and always the first. The words of a
// clip can be typed in the caption box, so they are made safe to print and
// to store, the way the model's titles are.
func clipTitle(words []string) string {
	return runes.Scrub(firstWords(strings.Join(words, " "), titleMost), 200)
}

// clipSlug is the name of a clip's short and of its pictures, from its
// title: its letters and digits in lower case, in whatever language they
// are, with a hyphen for each run of anything else, so "Über meine
// Großmutter" is über-meine-großmutter. Every system takes such a name for
// a file. Punctuation, dots, slashes and the marks that are not seen, like
// the one that turns text right to left, are left out, so a name never
// leaves its folder or hides its extension. Letters outside ASCII became
// hyphens, and nearly every short of a German video was named
// ber-meine-gro-mutter, issue #875.
//
// The plan's own slug, which names the clip's files in the work folder
// and reaches ffmpeg's filter graph, keeps to ASCII, see planSlug.
func clipSlug(title string) string {
	var b strings.Builder
	apart, word := false, false
	// What shows nothing goes first and leaves nothing apart. Taken out
	// afterwards, one that stood between a letter and its mark left the two
	// as they were typed, and the name came out another when made again.
	seen := strings.Map(func(r rune) rune {
		if unseen(r) {
			return -1
		}
		return r
	}, strings.ToLower(title))
	for _, r := range norm.NFC.String(seen) {
		switch {
		case unicode.Is(unicode.M, r):
			// A mark belongs to the letter before it, and one with no
			// letter is left out, like the one after the heart in ❤️.
			if word && !apart {
				b.WriteRune(r)
			}
		case unicode.IsLetter(r) || unicode.IsNumber(r) || r == '-' || r == '_':
			if apart && b.Len() > 0 {
				b.WriteByte('-')
			}
			apart = false
			word = r != '-' && r != '_'
			b.WriteRune(r)
		default:
			apart = true
		}
	}
	name := strings.Trim(b.String(), "-_")
	if utf8.RuneCountInString(name) > slugMost || len(name) > slugBytes {
		name = cutName(name)
	}
	if name == "" {
		return "clip"
	}
	return name
}

// unseen is a character that shows nothing where it stands, as Unicode
// says: a variation selector, a filler. Inside a name it would
// make two names that look the same, or one that starts with nothing.
func unseen(r rune) bool {
	return unicode.In(r, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point)
}

// planSlug is the plan's own slug for a clip, from its title or a slug a
// model gave: ASCII, in lower case, because it names the clip's files in
// the work folder and reaches ffmpeg's filter graph, see Clip.Basename.
// The short's name, which a person reads, is clipSlug.
func planSlug(text, fallback string) string {
	return strings.ToLower(SanitiseName(text, fallback))
}

// slugMost is how many letters the name of a short may have, and
// slugBytes how many bytes, which leaves room in the 255 every system
// gives a file name for a number and the extension after it.
const (
	slugMost  = 64
	slugBytes = 200
)

// cutName is a name too long for a file, cut after its last whole word
// that fits, or at the last letter that fits when its first word does not.
func cutName(name string) string {
	end, n := 0, 0
	for i, r := range name {
		size := utf8.RuneLen(r)
		if n == slugMost || i+size > slugBytes {
			break
		}
		end, n = i+size, n+1
	}
	if end < len(name) && name[end] != '-' {
		if i := strings.LastIndexByte(name[:end], '-'); i > 0 {
			end = i
		}
	}
	return strings.Trim(name[:end], "-_")
}

// titleWords is how many words a title is looked for in. A title of 60
// letters holds fewer.
const titleWords = 20

// Named is the title and the slug of a clip by the words it shows now:
// what the clip says, with its own corrections, and without the words it
// removed. A clip that shows no words, or a transcript with none, is
// named by the title its plan has.
func (t *Transcript) Named(c Clip) (title, slug string) {
	if t == nil || len(t.Words) == 0 {
		return c.Title, plansName(c)
	}
	c.Corrections = t.correctionsOfFirst(c)
	// The clip list names every clip on every read of a video's state. A
	// correction makes the words of the whole episode again, see
	// Transcript.Of, about half a millisecond and a megabyte for four
	// hours of words, and a clip without one still takes a few
	// microseconds. So a name is kept with the transcript read, by
	// everything the clip's first words depend on.
	key := namedKey(c)
	l := t.lookups
	if l == nil {
		return t.namedNow(c)
	}
	l.namedMu.Lock()
	got, ok := l.named[key]
	l.namedMu.Unlock()
	if ok {
		return got[0], got[1]
	}
	title, slug = t.namedNow(c)
	l.namedMu.Lock()
	if l.named == nil || len(l.named) >= namedKept {
		l.named = map[string][2]string{}
	}
	l.named[key] = [2]string{title, slug}
	l.namedMu.Unlock()
	return title, slug
}

// namedKept is how many names of clips with corrections a transcript read
// keeps, a few for every clip a person edits, and then starts again.
const namedKept = 1024

// namedKey is everything a clip's name depends on besides the transcript:
// its pieces, the corrections of its first words, the words it removed
// and the name its plan gives it.
func namedKey(c Clip) string {
	b := make([]byte, 0, 64)
	for _, s := range c.Segments {
		b = strconv.AppendFloat(b, s.Start, 'g', -1, 64)
		b = append(b, '-')
		b = strconv.AppendFloat(b, s.End, 'g', -1, 64)
		b = append(b, ',')
	}
	for _, k := range slices.Sorted(maps.Keys(c.Corrections)) {
		b = append(b, '|')
		b = strconv.AppendQuote(b, k)
		b = strconv.AppendQuote(b, c.Corrections[k])
	}
	for _, k := range slices.Sorted(maps.Keys(c.RemovedWords)) {
		b = append(b, '|', '-')
		b = strconv.AppendQuote(b, k)
	}
	b = append(b, '|')
	b = strconv.AppendQuote(b, c.Title)
	b = strconv.AppendQuote(b, c.Slug)
	return string(b)
}

// namedNow is Named worked out.
func (t *Transcript) namedNow(c Clip) (title, slug string) {
	words := t.shownWords(c, titleWords)
	if len(words) == 0 {
		return c.Title, plansName(c)
	}
	title = clipTitle(words)
	return title, clipSlug(title)
}

// shownWords is the words a clip shows, with its own corrections and
// without the ones it removed, all of them, or at least the first most
// when it is not 0.
func (t *Transcript) shownWords(c Clip, most int) []string {
	var words []string
	for _, w := range Said(c, t.clipCaptionWords(c)) {
		if strings.HasPrefix(w.Text, removedMark) {
			continue
		}
		words = append(words, strings.Fields(w.Text)...)
		if most > 0 && len(words) >= most {
			break
		}
	}
	return words
}

// plansName is the name of a clip's short by the title its plan gives it,
// for a clip whose words are not known, by the same rule as one whose
// words are. The plan's slug is ASCII, see planSlug.
func plansName(c Clip) string {
	if c.Title == "" {
		return c.ShortName()
	}
	return clipSlug(c.Title)
}

// correctionsOfFirst is the corrections of a clip that can change its
// name: those of its first words. A correction makes the words of the
// whole episode again, see Transcript.Of, which the clip list cannot do for
// every clip it lists, and a correction further on changes no title.
func (t *Transcript) correctionsOfFirst(c Clip) map[string]string {
	if len(c.Corrections) == 0 {
		return nil
	}
	said := Said(c, t.Words)
	if len(said) == 0 {
		return nil
	}
	// The words the clip removed are among these and not in its title, so
	// as many more are looked through. The heard word is where the
	// recogniser heard it, which moving it onto the sound shifts by a
	// little, so a second is left either way.
	last := said[min(len(said), titleWords+len(c.RemovedWords))-1].End + 1
	var out map[string]string
	for key, text := range c.Corrections {
		if i, ok := t.heardIndex(key); ok && i < len(t.HeardWords) && t.HeardWords[i].Start <= last {
			if out == nil {
				out = map[string]string{}
			}
			out[key] = text
		}
	}
	return out
}
