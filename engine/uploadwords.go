package engine

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"framefairy/engine/timed"
	"framefairy/engine/upload"
)

// ---------------------------------------------------------------------------
// The title and the description of a clip, written by the model that finds
// clips
//
// A small question of its own: what the clip says, and the model answers
// with the two. It asks nothing about lines or times, so it has nothing to
// do with PromptVersion or the training records.
// ---------------------------------------------------------------------------

// uploadRecipe asks for them. It finds no clips, so it is in no table of
// recipes and --recipe does not know it.
var uploadRecipe = Recipe{
	Name: "upload",
	Request: func(lines []Line, _ [][2]int, opts PlanOptions) string {
		said := make([]string, len(lines))
		for i, l := range lines {
			said[i] = l.Text()
		}
		return prompt("upload", nil, strings.Join(said, " "), opts)
	},
	Schema: func(int, int) string {
		return `{"type":"object","properties":{"title":{"type":"string"},"description":{"type":"string"}},` +
			`"required":["title","description"],"additionalProperties":false}`
	},
}

// polishRecipe asks for a description rewritten so that it reads well.
var polishRecipe = Recipe{
	Name: "polish",
	// Its text keeps its line breaks, which Line.Text takes out.
	Request: func(lines []Line, _ [][2]int, opts PlanOptions) string {
		var said []string
		for _, l := range lines {
			for _, c := range l.Cues {
				said = append(said, c.Text)
			}
		}
		return prompt("polish", nil, strings.Join(said, " "), opts)
	},
	Schema: func(int, int) string {
		return `{"type":"object","properties":{"description":{"type":"string"}},"required":["description"],"additionalProperties":false}`
	},
}

const (
	// uploadThink is how much a local model may think about them: enough to
	// weigh a few titles, a few seconds of it.
	uploadThink = 256
	// polishThink is the same for a description it rewrites: what belongs
	// together in it has to be read out of it first.
	polishThink = 384
	// uploadAnswer is the most a model may write, thinking of a model in
	// the cloud included.
	uploadAnswer = 4000
)

// asLines is a text the way a recipe takes it.
func asLines(text string) []Line { return []Line{{Cues: []timed.Cue{{Text: text}}}} }

// saidIn is what a clip says, as its captions show it, and that in short.
func (t *Transcript) saidIn(c Clip) (said, short string) {
	own := t.Of(c)
	said = strings.Join(own.shownWords(c, 0), " ")
	sum := sha256.Sum256([]byte(said))
	return said, hex.EncodeToString(sum[:8])
}

// UploadWritten says whether the title and the description of a clip were
// written from what it says now.
func (ep *Episode) UploadWritten(ref ClipRef, t *Transcript) bool {
	u := ep.Uploads()[ref.Key()]
	if u.Proposed == nil || t == nil {
		return u.Proposed != nil
	}
	read, err := ep.Plan(ref.Plan)
	if err != nil {
		return true
	}
	for _, c := range read.clips {
		if c.ID == ref.ID {
			_, from := t.saidIn(c)
			return u.From == from
		}
	}
	return true
}

// WriteUpload has the model write the title and the description of a clip
// from what it says, and keeps them as the ones proposed for it. Words a
// person typed stay, and Upload.Proposed is then what they can go back to.
// It asks nothing when the ones there were written from what the clip says
// now. When the model cannot, a clip with no title gets the one it has in
// the clip list, so it can be uploaded all the same.
func (p *Project) WriteUpload(ctx context.Context, ref ClipRef) error {
	return p.step(ctx, func() (err error) {
		clip, err := p.clipOf(ref)
		if err != nil {
			return err
		}
		var said *Transcript
		defer func() {
			if err == nil || ctx.Err() != nil {
				return
			}
			title, slug := said.Named(clip)
			if _, kept := EditUpload(p.Files, p.Source, ref.Key(), func(u *Upload) error {
				if u.Title == "" {
					u.Title = cmp.Or(title, slug)
				}
				return nil
			}); kept != nil {
				p.engine.Log.Warn("could not keep the title: %s", kept)
			}
		}()
		read, err := p.heldTranscript()
		if err != nil {
			return err
		}
		said = read.Transcript
		text, from := said.saidIn(clip)
		title, slug := said.Named(clip)
		var words UploadWords
		if u := p.engine.Episode(p.Source).Uploads()[ref.Key()]; u.Proposed != nil && u.From == from {
			words = *u.Proposed
		} else if text == "" {
			// Nothing to ask about, so it is called what the list calls it.
			words.Title = title
		} else if words, err = p.engine.askUpload(ctx, p.Base, p.LogsDir(), text); err != nil {
			return err
		}
		_, err = EditUpload(p.Files, p.Source, ref.Key(), func(u *Upload) error {
			// Typed by hand, or what is online already says it.
			keep := u.Edited() || len(u.Sent) > 0 || u.Asked && u.Title != ""
			u.Proposed, u.From = &words, from
			if !keep {
				u.UploadWords = words
			}
			// With no title it cannot go online, and would be written again
			// and again.
			u.Title = cmp.Or(u.Title, words.Title, title, slug)
			return nil
		})
		return err
	})
}

// askUpload asks the model the options name for the title and the
// description of a clip that says said.
func (e *Engine) askUpload(ctx context.Context, opts Options, logDir, said string) (UploadWords, error) {
	request := uploadRecipe.Request(asLines(said), nil, PlanOptions{Context: opts.Context})
	reply, err := e.askWords(ctx, opts, logDir, uploadRecipe, "writing the title and the description", request, uploadThink)
	if err != nil {
		return UploadWords{}, err
	}
	return readUploadWords(reply)
}

// askWords asks the model the options name for the answer of a recipe to
// request, and gives it as it came.
func (e *Engine) askWords(ctx context.Context, opts Options, logDir string, recipe Recipe, step, request string, think int) (string, error) {
	var reply string
	err := e.Log.Step(step, func() error {
		if opts.Planner == "api" {
			var err error
			reply, err = e.CallAPIWithHeadroom(ctx, request, opts.Model, uploadAnswer, logDir, recipe.Name, noSystem, nil)
			return err
		}
		local, err := e.resolveLocal(opts)
		if err != nil {
			return err
		}
		local.Think = think
		answer, err := e.askLocal(ctx, *local, recipe, withSystem("", chatMessage{"user", request}), 1, 1, uploadAnswer, logDir, recipe.Name+"-prompt.txt", nil)
		if err == nil {
			reply = answer.Content
		}
		return err
	})
	if err != nil {
		return "", e.fail(ctx, err)
	}
	return reply, nil
}

// PolishUpload has the model rewrite the description of a clip, which says
// said as a person typed and dictated it, so that it reads well and says
// the same. The one from before stays as Upload.Unpolished. A description
// changed meanwhile is kept, and the polish is not.
func (p *Project) PolishUpload(ctx context.Context, ref ClipRef, said string) error {
	return p.step(ctx, func() error {
		reply, err := p.engine.askWords(ctx, p.Base, p.LogsDir(), polishRecipe, "polishing the description",
			polishRecipe.Request(asLines(said), nil, PlanOptions{}), polishThink)
		if err != nil {
			return err
		}
		polished, err := readPolish(reply, said)
		if err != nil {
			return err
		}
		_, err = EditUpload(p.Files, p.Source, ref.Key(), func(u *Upload) error {
			if u.Description != said {
				return saidErr("The description was changed while it was polished, so it stays as it is. Press Polish again.")
			}
			u.Description, u.Unpolished = polished, said
			return nil
		})
		return err
	})
}

// readPolish reads the answer to a polish of said.
func readPolish(reply, said string) (string, error) {
	data, _, err := ExtractJSONObject(reply, "description")
	if err != nil {
		return "", errNoPolish
	}
	description, _ := data["description"].(string)
	_, description = upload.Kept("", keepMarks(said, description))
	if strings.TrimSpace(description) == "" || description == keepMarks(said, "") {
		return "", errNoPolish
	}
	return description, nil
}

var errNoPolish = saidErr("The model answered without a description, so yours stays as it is. Try again.")

// mark is what a description is found by and leads to: a hashtag, a name
// with an @, an address. Not one in the middle of a word, like the @ of
// an email address.
var mark = regexp.MustCompile(`(?:^|[^\p{L}\p{N}_])([#@][\p{L}\p{N}_.]*[\p{L}\p{N}_]|https?://\S+)`)

// marksIn is the marks of a text. An address goes without what the
// sentence around it put after it, and a # with nothing but digits is a
// number.
func marksIn(text string) (all []string) {
	for _, m := range mark.FindAllStringSubmatch(text, -1) {
		found := strings.TrimRight(m[1], `.,:!?)]}>"'“”‘’«»…;`)
		if strings.ContainsFunc(found, unicode.IsLetter) {
			all = append(all, found)
		}
	}
	return all
}

// keepMarks is now with the marks of was that it lost, at its end, because
// a model told to keep them all does not always.
func keepMarks(was, now string) string {
	has := marksIn(now)
	var lost []string
	for _, m := range marksIn(was) {
		if same := func(other string) bool { return strings.EqualFold(m, other) }; !slices.ContainsFunc(has, same) && !slices.ContainsFunc(lost, same) {
			lost = append(lost, m)
		}
	}
	if len(lost) == 0 {
		return now
	}
	now = strings.TrimSpace(now)
	between := "\n\n"
	if last := now[strings.LastIndex(now, "\n")+1:]; strings.HasPrefix(last, "#") {
		between = " "
	}
	return strings.TrimSpace(now + between + strings.Join(lost, " "))
}

// readUploadWords reads the answer: the first object in it with a title.
func readUploadWords(reply string) (UploadWords, error) {
	data, _, err := ExtractJSONObject(reply, "title")
	if err != nil {
		return UploadWords{}, saidErr("The model answered without a title. Write one, or try again.")
	}
	title, _ := data["title"].(string)
	description, _ := data["description"].(string)
	title, description = upload.Fit(strings.Trim(strings.TrimSpace(title), `"“”„«»`), description)
	if title == "" {
		return UploadWords{}, saidErr("The model answered without a title. Write one, or try again.")
	}
	return UploadWords{Title: title, Description: description}, nil
}
