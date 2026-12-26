package engine

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"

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

const (
	// uploadThink is how much a local model may think about them: enough to
	// weigh a few titles, a few seconds of it.
	uploadThink = 256
	// uploadAnswer is the most a model may write, thinking of a model in
	// the cloud included.
	uploadAnswer = 4000
)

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
	request := uploadRecipe.Request([]Line{{Cues: []timed.Cue{{Text: said}}}}, nil, PlanOptions{Context: opts.Context})
	var reply string
	err := e.Log.Step("writing the title and the description", func() error {
		if opts.Planner == "api" {
			var err error
			reply, err = e.CallAPIWithHeadroom(ctx, request, opts.Model, uploadAnswer, logDir, "upload", noSystem, nil)
			return err
		}
		local, err := e.resolveLocal(opts)
		if err != nil {
			return err
		}
		local.Think = uploadThink
		answer, err := e.askLocal(ctx, *local, uploadRecipe, withSystem("", chatMessage{"user", request}), 1, 1, uploadAnswer, logDir, "upload-prompt.txt", nil)
		if err == nil {
			reply = answer.Content
		}
		return err
	})
	if err != nil {
		return UploadWords{}, e.fail(ctx, err)
	}
	return readUploadWords(reply)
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
