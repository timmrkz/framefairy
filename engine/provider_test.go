package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/spf13/afero"

	"framefairy/engine/runlog"
	"framefairy/internal/ffmpegtest"
)

func TestProviderFor(t *testing.T) {
	for model, want := range map[string]string{
		"claude-sonnet-5":           "anthropic",
		"claude-haiku-4-5-20251001": "anthropic",
		"gpt-6-sol":                 "openai",
		"gpt-6-luna":                "openai",
		"o3-mini":                   "openai",
		// A model nobody has heard of is Anthropic's, which is what every
		// model was before there was a choice.
		"something-else": "anthropic",
		"":               "anthropic",
	} {
		if got := ProviderFor(model).Name; got != want {
			t.Errorf("%q belongs to %s, want %s", model, got, want)
		}
	}
	// Every model the app offers by name belongs to the provider it says.
	for _, m := range CloudModels() {
		if got := ProviderFor(m.Model).Name; got != m.Provider {
			t.Errorf("%s is offered as %s's but goes to %s", m.Model, m.Provider, got)
		}
		if !FactsFor(m.Model).Priced {
			t.Errorf("%s is offered without a price, so a search could not say what it costs", m.Model)
		}
	}
}

// An answer from OpenAI as it streams, put back together the way
// Anthropic's is, so everything after reading works on one kind of answer.
func TestReadOpenAIStream(t *testing.T) {
	lines := []string{
		`data: {"choices":[{"delta":{"role":"assistant","content":""},"finish_reason":null}]}`,
		`data: {"choices":[{"delta":{"content":"{\"clips\": "},"finish_reason":null}]}`,
		`data: {"choices":[{"delta":{"content":"[]}"},"finish_reason":null}]}`,
		`data: {"choices":[{"delta":{},"finish_reason":"stop"}]}`,
		`data: {"choices":[],"usage":{"prompt_tokens":1200,"completion_tokens":40,"prompt_tokens_details":{"cached_tokens":100},"completion_tokens_details":{"reasoning_tokens":30}}}`,
		`data: [DONE]`,
	}
	stream := strings.Join(lines, "\n\n") + "\n\n"
	var heard strings.Builder
	reply, spoke, err := readOpenAIStream(strings.NewReader(stream), &Listener{
		Text: func(p string) { heard.WriteString(p) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if !spoke || heard.String() != `{"clips": []}` || replyText(reply) != `{"clips": []}` {
		t.Errorf("heard %q, reply %q", heard.String(), replyText(reply))
	}
	if reply.StopReason != "end_turn" || reply.Usage.InputTokens != 1200 ||
		reply.Usage.OutputTokens != 40 || reply.Usage.CacheReadInputTokens != 100 {
		t.Errorf("reply %+v", reply)
	}
	if len(reply.Content) != 2 || reply.Content[0].Type != "thinking" {
		t.Errorf("blocks %+v", reply.Content)
	}

	// Cut before the end, it did not finish, and says whether anything had
	// been heard by then.
	cut := strings.Join(lines[:3], "\n\n") + "\n\n"
	if _, spoke, err := readOpenAIStream(strings.NewReader(cut), nil); err == nil || !spoke {
		t.Errorf("a cut stream: spoke %v, err %v", spoke, err)
	}
	if _, spoke, err := readOpenAIStream(strings.NewReader(lines[0]+"\n\n"), nil); err == nil || spoke {
		t.Errorf("cut before a word: spoke %v, err %v", spoke, err)
	}

	// A ceiling spent thinking reads as Anthropic's does: a thinking block
	// and no text, stopped at max_tokens.
	thought := strings.Join([]string{
		`data: {"choices":[{"delta":{},"finish_reason":"length"}]}`,
		`data: {"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":500,"completion_tokens_details":{"reasoning_tokens":500}}}`,
		`data: [DONE]`,
	}, "\n\n") + "\n\n"
	reply, _, err = readOpenAIStream(strings.NewReader(thought), nil)
	if err != nil || reply.StopReason != "max_tokens" || len(reply.Content) != 1 || reply.Content[0].Type != "thinking" {
		t.Errorf("spent thinking: %+v, %v", reply, err)
	}

	// An error in the middle says whether it is worth asking again.
	for body, again := range map[string]bool{
		`data: {"error":{"type":"server_error","message":"try later"}}`:                        true,
		`data: {"error":{"type":"tokens","code":"rate_limit_exceeded","message":"slow down"}}`: true,
		`data: {"error":{"type":"invalid_request_error","code":null,"message":"bad request"}}`: false,
	} {
		_, _, err := readOpenAIStream(strings.NewReader(body+"\n\n"), nil)
		if refused, ok := asStreamError(err); !ok || refused.transient() != again {
			t.Errorf("%s: %v", body, err)
		}
	}
}

// fakeCloud stands in for both providers at once. It records what each
// request carried and answers from a queue, one answer per request.
type fakeCloud struct {
	retries  retries
	mu       sync.Mutex
	requests []seenRequest
	answers  []func(w http.ResponseWriter)
}

type seenRequest struct {
	// path is where the request was meant to go, its host and path.
	path    string
	headers http.Header
	body    map[string]any
}

func (f *fakeCloud) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	f.mu.Lock()
	f.requests = append(f.requests, seenRequest{r.Host + r.URL.Path, r.Header.Clone(), body})
	var answer func(w http.ResponseWriter)
	if len(f.answers) > 0 {
		answer, f.answers = f.answers[0], f.answers[1:]
	}
	f.mu.Unlock()
	if answer == nil {
		http.Error(w, `{"error":{"message":"no answer queued"}}`, http.StatusTeapot)
		return
	}
	answer(w)
}

func (f *fakeCloud) seen() []seenRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]seenRequest(nil), f.requests...)
}

// cloud gives an engine on files whose machine reaches one fake server
// for both providers, with a key for each in the environment. The
// providers keep their real addresses: the machine's network carries
// every request to the fake server, which records where it was meant to
// go, so no test changes the table every other test reads.
func cloud(t *testing.T, files afero.Fs, answers ...func(w http.ResponseWriter)) (*fakeCloud, *Engine) {
	t.Helper()
	fake := &fakeCloud{answers: answers}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-test")
	t.Setenv("OPENAI_API_KEY", "sk-proj-test")
	m := NewMachine(files)
	m.network = toServer{server.Listener.Addr().String()}
	m.Clock = &fake.retries
	e := NewEngine(runlog.New(&bytes.Buffer{}, false, false), m)
	return fake, e
}

// retries is the machine's clock a test hands the engine for the wait
// before a request is asked again: up at once, so no test spends the
// seconds, and kept, so a test checks how long the engine asked to wait.
type retries struct {
	mu    sync.Mutex
	asked []time.Duration
	// asking, when set, is called in place of the wait being up.
	asking func()
}

func (r *retries) Now() time.Time { return time.Time{} }

func (r *retries) AfterFunc(d time.Duration, f func()) func() bool {
	r.mu.Lock()
	r.asked = append(r.asked, d)
	asking := r.asking
	r.mu.Unlock()
	if asking != nil {
		asking()
	} else {
		f()
	}
	return func() bool { return false }
}

func (r *retries) were() []time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.asked)
}

// dropping is a network that drops its first requests, the way a
// connection that went away does, and takes the rest on.
type dropping struct {
	drops atomic.Int32
	rest  http.RoundTripper
}

func (d *dropping) RoundTrip(r *http.Request) (*http.Response, error) {
	if d.drops.Add(-1) >= 0 {
		if r.Body != nil {
			r.Body.Close()
		}
		return nil, errors.New("connection reset by peer")
	}
	return d.rest.RoundTrip(r)
}

// A request asked again waits before it is, twice as long each time from
// 2 s, and as long as a company asks when it says how long, never over a
// minute. A company that is busy is not asked again at once, which only
// makes it busier, and a person is not kept waiting longer than a minute
// between two tries.
func TestARetryWaitsLongerEachTime(t *testing.T) {
	busyFor := func(after string) func(w http.ResponseWriter) {
		return func(w http.ResponseWriter) {
			if after != "" {
				w.Header().Set("retry-after", after)
			}
			w.WriteHeader(529)
			fmt.Fprint(w, `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`)
		}
	}
	for _, c := range []struct {
		name    string
		drops   int32
		answers []func(w http.ResponseWriter)
		want    []time.Duration
	}{
		{"the network goes away", 3, []func(w http.ResponseWriter){claudeStream("{}")},
			[]time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second}},
		{"busy, saying nothing of when", 0,
			[]func(w http.ResponseWriter){busyFor(""), busyFor(""), claudeStream("{}")},
			[]time.Duration{2 * time.Second, 4 * time.Second}},
		{"busy, saying when", 0,
			[]func(w http.ResponseWriter){busyFor("30"), busyFor("0"), busyFor("600"), claudeStream("{}")},
			[]time.Duration{30 * time.Second, 0, time.Minute}},
		{"a dropped request, then busy", 1,
			[]func(w http.ResponseWriter){busyFor(""), claudeStream("{}")},
			[]time.Duration{2 * time.Second, 4 * time.Second}},
	} {
		t.Run(c.name, func(t *testing.T) {
			fake, e := cloud(t, afero.NewMemMapFs(), c.answers...)
			network := &dropping{rest: e.network}
			network.drops.Store(c.drops)
			e.network = network
			if _, err := e.CallAPI(context.Background(), "p", "claude-opus-5-5", 100, "", "plan", "", nil); err != nil {
				t.Fatal(err)
			}
			if got := fake.retries.were(); !slices.Equal(got, c.want) {
				t.Errorf("waited %v before the tries, want %v", got, c.want)
			}
		})
	}
}

// A search called off while it waits to ask again ends at once, with the
// wait left unfinished.
func TestARetryCalledOffEndsItsWait(t *testing.T) {
	fake, e := cloud(t, afero.NewMemMapFs())
	ctx, cancel := context.WithCancel(context.Background())
	e.network = &dropping{rest: e.network}
	e.network.(*dropping).drops.Store(1000)
	fake.retries.asking = cancel
	if _, err := e.CallAPI(ctx, "p", "claude-opus-5-5", 100, "", "plan", "", nil); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v, want the call called off", err)
	}
}

// toServer is a network that takes every request to one server, whatever
// address it names, and leaves the address in its Host header, for the
// server to record.
type toServer struct{ addr string }

func (s toServer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Host = r.URL.Host
	r.URL.Scheme, r.URL.Host = "http", s.addr
	return http.DefaultTransport.RoundTrip(r)
}

func openAIStream(pieces []string, finish string, usage string) func(w http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("content-type", "text/event-stream")
		for _, p := range pieces {
			chunk, _ := json.Marshal(map[string]any{"choices": []any{
				map[string]any{"delta": map[string]any{"content": p}, "finish_reason": nil}}})
			fmt.Fprintf(w, "data: %s\n\n", chunk)
		}
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":%q}]}\n\n", finish)
		fmt.Fprintf(w, "data: {\"choices\":[],\"usage\":%s}\n\n", usage)
		fmt.Fprint(w, "data: [DONE]\n\n")
	}
}

func claudeStream(text string) func(w http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("content-type", "text/event-stream")
		delta, _ := json.Marshal(text)
		fmt.Fprint(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":10}}}\n\n")
		fmt.Fprint(w, "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n")
		fmt.Fprintf(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":%s}}\n\n", delta)
		fmt.Fprint(w, "event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":5}}\n\n")
		fmt.Fprint(w, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	}
}

// Each provider is asked at its own address, with its own key in its own
// header and in its own shape, and the answer comes back the same either
// way, heard as it is written.
func TestCallAPIAsksEachProviderItsOwnWay(t *testing.T) {
	const answer = `{"clips": []}`
	fake, e := cloud(t, afero.NewMemMapFs(),
		openAIStream([]string{`{"clips": `, `[]}`}, "stop", `{"prompt_tokens":100,"completion_tokens":20}`),
		claudeStream(answer),
	)
	var heard strings.Builder
	listen := &Listener{Text: func(p string) { heard.WriteString(p) }}

	text, err := e.CallAPI(context.Background(), "the transcript", "gpt-6-sol", 4000, "", "plan", "", listen)
	if err != nil || text != answer || heard.String() != answer {
		t.Fatalf("openai: %q, heard %q, %v", text, heard.String(), err)
	}
	e.Prefill = true
	heard.Reset()
	text, err = e.CallAPI(context.Background(), "the transcript", "claude-sonnet-5", 4000, "", "plan", "", listen)
	// A prefilled brace is sent and not sent back, so it is put in front.
	if err != nil || text != "{"+answer || heard.String() != "{"+answer {
		t.Fatalf("anthropic: %q, heard %q, %v", text, heard.String(), err)
	}

	seen := fake.seen()
	if len(seen) != 2 {
		t.Fatalf("%d requests", len(seen))
	}
	gpt, claude := seen[0], seen[1]
	if gpt.path != "api.openai.com/v1/chat/completions" || gpt.headers.Get("authorization") != "Bearer sk-proj-test" ||
		gpt.headers.Get("x-api-key") != "" {
		t.Errorf("openai was asked at %s with %v", gpt.path, gpt.headers)
	}
	if gpt.body["model"] != "gpt-6-sol" || gpt.body["max_completion_tokens"] != float64(4000) ||
		gpt.body["max_tokens"] != nil || gpt.body["stream"] != true {
		t.Errorf("openai body %v", gpt.body)
	}
	if opts, _ := gpt.body["stream_options"].(map[string]any); opts["include_usage"] != true {
		t.Errorf("openai was not asked what the call cost: %v", gpt.body["stream_options"])
	}
	msgs, _ := gpt.body["messages"].([]any)
	if len(msgs) != 2 || msgs[0].(map[string]any)["role"] != "developer" ||
		msgs[1].(map[string]any)["content"] != "the transcript" {
		t.Errorf("openai messages %v", msgs)
	}
	if claude.path != "api.anthropic.com/v1/messages" || claude.headers.Get("x-api-key") != "sk-ant-test" ||
		claude.headers.Get("anthropic-version") == "" || claude.headers.Get("authorization") != "" {
		t.Errorf("anthropic was asked at %s with %v", claude.path, claude.headers)
	}
	if claude.body["system"] == nil || claude.body["max_tokens"] != float64(4000) {
		t.Errorf("anthropic body %v", claude.body)
	}
	// OpenAI takes no half-written answer, so a prefill never reaches it,
	// and Anthropic gets its brace.
	cmsgs, _ := claude.body["messages"].([]any)
	if len(cmsgs) != 2 || cmsgs[1].(map[string]any)["content"] != "{" {
		t.Errorf("anthropic messages %v", cmsgs)
	}
}

// OpenAI asking to be asked again later is asked again, a key it refuses is
// said to be refused, with where to get another, and a model that spent
// the whole ceiling thinking is given more room, the same as Anthropic's.
func TestCallAPIOpenAIRetriesRefusalsAndHeadroom(t *testing.T) {
	busy := func(w http.ResponseWriter) {
		w.Header().Set("retry-after", "0")
		w.WriteHeader(http.StatusTooManyRequests)
		fmt.Fprint(w, `{"error":{"message":"slow down","type":"requests"}}`)
	}
	fake, e := cloud(t, afero.NewMemMapFs(), busy, openAIStream([]string{`{"clips": []}`}, "stop", `{"prompt_tokens":1,"completion_tokens":1}`))
	if text, err := e.CallAPI(context.Background(), "p", "gpt-6-sol", 100, "", "plan", "", nil); err != nil || text != `{"clips": []}` {
		t.Errorf("after a 429: %q, %v", text, err)
	}
	if n := len(fake.seen()); n != 2 {
		t.Errorf("%d requests for one 429 and an answer", n)
	}

	refused := func(w http.ResponseWriter) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"error":{"message":"Incorrect API key provided","type":"invalid_request_error"}}`)
	}
	_, e = cloud(t, afero.NewMemMapFs(), refused)
	_, err := e.CallAPI(context.Background(), "p", "gpt-6-sol", 100, "", "plan", "", nil)
	if err == nil || !strings.Contains(err.Error(), "platform.openai.com") {
		t.Errorf("a refused key: %v", err)
	}

	spent := openAIStream(nil, "length", `{"prompt_tokens":1,"completion_tokens":100,"completion_tokens_details":{"reasoning_tokens":100}}`)
	fake, e = cloud(t, afero.NewMemMapFs(), spent, openAIStream([]string{`{"clips": []}`}, "stop", `{"prompt_tokens":1,"completion_tokens":150}`))
	text, err := e.CallAPIWithHeadroom(context.Background(), "p", "gpt-6-sol", 100, "", "plan", "", nil)
	if err != nil || text != `{"clips": []}` {
		t.Fatalf("after thinking the ceiling away: %q, %v", text, err)
	}
	seen := fake.seen()
	if len(seen) != 2 || seen[1].body["max_completion_tokens"] != float64(200) {
		t.Errorf("the second ask had %v", seen[len(seen)-1].body["max_completion_tokens"])
	}
}

// A repair is asked without streaming, and OpenAI's plain answer is read
// the same way as its streamed one.
func TestRepairJSONAsksOpenAIPlainly(t *testing.T) {
	plain := func(w http.ResponseWriter) {
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"{\"clips\": []}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":3}}`)
	}
	fake, e := cloud(t, afero.NewMemMapFs(), plain)
	text, err := e.RepairJSON(context.Background(), `{"clips": [`, "gpt-6-sol", "")
	if err != nil || text != `{"clips": []}` {
		t.Fatalf("repair: %q, %v", text, err)
	}
	if body := fake.seen()[0].body; body["stream"] != nil || body["model"] != "gpt-6-sol" {
		t.Errorf("repair body %v", body)
	}
}

// A search on a model in the cloud reports that model's company's key as
// missing, in that company's words, before anything is sent.
func TestReadAPIKeyNamesTheProvider(t *testing.T) {
	t.Setenv("PATH", "/no/tools/here")
	t.Setenv("OPENAI_API_KEY", "")
	p, _ := ProviderNamed("openai")
	m := NewMachine(afero.NewMemMapFs())
	_, err := m.ReadAPIKey(context.Background(), p)
	if err == nil || !strings.Contains(err.Error(), "OPENAI_API_KEY") || !strings.Contains(err.Error(), "OpenAI") {
		t.Errorf("no key: %v", err)
	}
	t.Setenv("OPENAI_API_KEY", "sk-proj-a\nb")
	if _, err := m.ReadAPIKey(context.Background(), p); err == nil {
		t.Error("a key with a newline in it was taken")
	}
}

// The whole of a search on a model in the cloud from OpenAI: the episode is
// transcribed, the transcript goes to OpenAI with OpenAI's key, the answer
// arrives as it is written, and the plan it makes is written like any other.
// This is the journey somebody with an OpenAI key takes, end to end, with
// the only thing that is not real being the far end of the call.
//
// On the real disk: a search runs ffmpeg on the episode.
func TestProjectPlansWithOpenAI(t *testing.T) {
	// Not side by side with the others: cloud sets the API keys in the
	// environment the whole test binary shares.
	source := testEpisode(t, "40")
	// One story, the first line, as middle answers, in two pieces.
	fake, e := cloud(t, disk, openAIStream([]string{"1 1", " 1\n"}, "stop",
		`{"prompt_tokens":900,"completion_tokens":60}`))
	var heard int32
	e.OpenRecognizer = func(string) (Recognizer, error) { return fakeRecognizer{&heard}, nil }
	ownRecords(e)

	base := DefaultOptions()
	base.Planner = "api"
	base.Model = "gpt-6-sol"
	base.ASRModel = t.TempDir()
	base.Width, base.Height = 360, 640
	base.Preset = "ultrafast"
	p := addedProject(t, e, source, base)
	ctx := context.Background()
	if err := p.Transcribe(ctx); err != nil {
		t.Fatalf("transcribe: %v %s", err, p.LastError())
	}
	path, err := p.Plan(ctx, PlanRequest{From: 10, To: 30, Count: 1})
	if err != nil {
		t.Fatalf("plan: %v %s", err, p.LastError())
	}
	_, clips, err := LoadClips(disk, path)
	if err != nil || len(clips) != 1 || !strings.HasPrefix(clips[0].Title, "wort") {
		t.Fatalf("the plan from OpenAI's answer: %+v, %v", clips, err)
	}
	seen := fake.seen()
	if len(seen) != 1 || seen[0].path != "api.openai.com/v1/chat/completions" || seen[0].body["model"] != "gpt-6-sol" {
		t.Fatalf("asked %d times, first at %v", len(seen), seen)
	}
	// middle is one message, with nothing before it.
	msgs, _ := seen[0].body["messages"].([]any)
	if len(msgs) != 1 || !strings.Contains(fmt.Sprint(msgs[0]), "wort") {
		t.Errorf("the transcript did not go with the request: %v", msgs)
	}
}

// A search on Claude with --prefill still gets middle's answer whole. A
// prefilled brace starts a JSON answer, and middle answers without one.
//
// On the real disk: a search runs ffmpeg on the episode.
func TestAPlainAnswerIsNotPrefilled(t *testing.T) {
	// Not side by side with the others: cloud sets the API keys in the
	// environment the whole test binary shares.
	source := testEpisode(t, "40")
	fake, e := cloud(t, disk, claudeStream("1 1 1\n"))
	var heard int32
	e.OpenRecognizer = func(string) (Recognizer, error) { return fakeRecognizer{&heard}, nil }
	ownRecords(e)
	base := DefaultOptions()
	base.Planner = "api"
	base.Model = "claude-sonnet-5"
	base.Prefill = true
	base.ASRModel = t.TempDir()
	base.Width, base.Height = 360, 640
	p := addedProject(t, e, source, base)
	path, err := p.Plan(context.Background(), PlanRequest{From: 10, To: 30, Count: 1})
	if err != nil {
		t.Fatalf("plan: %v %s", err, p.LastError())
	}
	if _, clips, err := LoadClips(disk, path); err != nil || len(clips) != 1 {
		t.Fatalf("the plan from Claude's answer: %+v, %v", clips, err)
	}
	seen := fake.seen()
	if len(seen) != 1 {
		t.Fatalf("asked %d times", len(seen))
	}
	msgs, _ := seen[0].body["messages"].([]any)
	if len(msgs) != 1 {
		t.Errorf("the request was prefilled: %v", msgs)
	}
}

// Whatever OpenAI sends is read without a panic, and an answer read whole
// is exactly what was heard of it on the way, because the clips taken as it
// arrived and the answer read at the end have to be the same answer. The
// plain reply of a repair is read the same way.
func FuzzReadOpenAIStream(f *testing.F) {
	f.Add("data: {\"choices\":[{\"delta\":{\"content\":\"{\\\"clips\\\": []}\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	f.Add("data: {\"choices\":[],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":2,\"completion_tokens_details\":{\"reasoning_tokens\":2}}}\n\ndata: [DONE]\n\n")
	f.Add("data: {\"error\":{\"type\":\"server_error\",\"code\":7,\"message\":\"x\"}}\n\n")
	f.Add("data: {\"choices\":[{\"delta\":{\"content\":null},\"finish_reason\":null}]}\n\n")
	f.Add(`{"choices":[{"message":{"content":"{}"},"finish_reason":"length"}]}`)
	f.Fuzz(func(t *testing.T, stream string) {
		var heard strings.Builder
		reply, _, err := readOpenAIStream(strings.NewReader(stream), &Listener{
			Text: func(p string) { heard.WriteString(p) },
		})
		if err == nil && replyText(reply) != heard.String() {
			t.Errorf("heard %q, the reply says %q", heard.String(), replyText(reply))
		}
		// A whole reply, not streamed, says what its choices say, read
		// here on its own, and nothing when it fails.
		whole, err := readOpenAIReply([]byte(stream))
		if err != nil {
			if whole != nil {
				t.Errorf("a reply that failed with %v came back as %+v", err, whole)
			}
			return
		}
		var body struct {
			Choices []struct {
				Delta, Message struct {
					Content *string `json:"content"`
				}
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(stream), &body); err != nil {
			t.Fatalf("read %q, which is not JSON: %v", stream, err)
		}
		var said strings.Builder
		for _, c := range body.Choices {
			for _, text := range []*string{c.Delta.Content, c.Message.Content} {
				if text != nil {
					said.WriteString(*text)
				}
			}
		}
		if replyText(whole) != said.String() {
			t.Errorf("the reply says %q, its choices %q", replyText(whole), said.String())
		}
	})
}

// A model that thinks by itself is asked to send a summary of its thought
// as it goes, so a search on it is not a minute of silence. Nobody else is
// sent a setting it may refuse.
func TestAThinkingModelIsAskedToSayItThinks(t *testing.T) {
	anthropic, _ := ProviderNamed("anthropic")
	openai, _ := ProviderNamed("openai")
	thought := func(p Provider, model string, prefill bool) any {
		raw, err := bodyFor(p, model, 4000, "system", "prompt", prefill, true)
		if err != nil {
			t.Fatal(err)
		}
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatal(err)
		}
		return body["thinking"]
	}
	want := map[string]any{"type": "adaptive", "display": "summarized"}
	for _, model := range []string{"claude-sonnet-5", "claude-opus-5", "claude-fable-5-1"} {
		if got := thought(anthropic, model, false); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v", model, got)
		}
	}
	for _, model := range []string{"claude-haiku-4-5-20251001", "claude-somebody-9"} {
		if got := thought(anthropic, model, false); got != nil {
			t.Errorf("%s was sent %v", model, got)
		}
	}
	if got := thought(anthropic, "claude-sonnet-5", true); got != nil {
		t.Errorf("with a prefill: %v", got)
	}
	if got := thought(openai, "gpt-6-sol", false); got != nil {
		t.Errorf("openai was sent %v", got)
	}
}

// claudeThinkingOnly is a reply that spent the whole ceiling thinking and
// never answered, in blocks of the kinds given.
func claudeThinkingOnly(kinds ...string) func(w http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("content-type", "text/event-stream")
		fmt.Fprint(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":10}}}\n\n")
		for i, kind := range kinds {
			fmt.Fprintf(w, "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":%d,\"content_block\":{\"type\":%q}}\n\n", i, kind)
		}
		fmt.Fprint(w, "event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"max_tokens\"},\"usage\":{\"output_tokens\":100}}\n\n")
		fmt.Fprint(w, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	}
}

// A reply that is thinking and nothing else is asked again with more room,
// whatever kinds of thinking it holds. The check once read the wording of
// the error, which named the kinds, so thinking the provider hides from
// view beside thinking it shows was not asked again.
func TestAReplyOfThinkingAloneIsAskedAgain(t *testing.T) {
	for _, kinds := range [][]string{{"thinking"}, {"redacted_thinking", "thinking"}, {"redacted_thinking"}} {
		fake, e := cloud(t, afero.NewMemMapFs(), claudeThinkingOnly(kinds...), claudeStream(`{"clips": []}`))
		text, err := e.CallAPIWithHeadroom(context.Background(), "p", "claude-sonnet-5", 100, "", "plan", "", nil)
		if err != nil || text != `{"clips": []}` {
			t.Errorf("%v: %q, %v", kinds, text, err)
			continue
		}
		if n := len(fake.seen()); n != 2 {
			t.Errorf("%v: %d requests", kinds, n)
		}
	}
	// A reply with no text for another reason is not asked again.
	fake, e := cloud(t, afero.NewMemMapFs(), claudeThinkingOnly("tool_use"), claudeStream(`{"clips": []}`))
	if _, err := e.CallAPIWithHeadroom(context.Background(), "p", "claude-sonnet-5", 100, "", "plan", "", nil); err == nil {
		t.Error("a reply of a tool call alone was taken for an answer")
	}
	if n := len(fake.seen()); n != 1 {
		t.Errorf("a reply of a tool call alone was asked %d times", n)
	}
}

// An answer read whole is read to a limit. One past it is no answer, and
// reading it all would only fill memory.
func TestAnAnswerPastTheLimitIsRefused(t *testing.T) {
	huge := func(w http.ResponseWriter) {
		w.Write(bytes.Repeat([]byte(" "), maxReplyBytes+1024))
	}
	_, e := cloud(t, afero.NewMemMapFs(), huge)
	_, err := e.RepairJSON(context.Background(), `{"clips": [`, "gpt-6-sol", "")
	if err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("an answer past the limit: %v", err)
	}
}

// A call that fails says why in words a person reads, with the company's
// own message and not the JSON around it, and what to do. A search says
// it as it is, without "planning failed" in front, since its first
// sentence is what the row of the search shows. Issue #311.
func TestAFailedCallSaysWhyInWords(t *testing.T) {
	busy := func(w http.ResponseWriter) {
		w.Header().Set("retry-after", "0")
		w.WriteHeader(529)
		fmt.Fprint(w, `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`)
	}
	credit := func(w http.ResponseWriter) {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"type":"error","error":{"type":"invalid_request_error","message":"Your credit balance is too low to access the Anthropic API. Please go to Plans & Billing to upgrade or purchase credits."}}`)
	}
	refused := func(w http.ResponseWriter) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`)
	}
	for _, c := range []struct {
		name    string
		answers []func(w http.ResponseWriter)
		says    string
	}{
		{"busy", []func(w http.ResponseWriter){busy, busy, busy, busy},
			"Anthropic is busy and did not answer after 4 tries. Try again in a few minutes. Anthropic said: Overloaded."},
		{"out of credit", []func(w http.ResponseWriter){credit},
			"Anthropic refused the request: Your credit balance is too low to access the Anthropic API. Please go to Plans & Billing to upgrade or purchase credits. Asking again will not change that."},
		{"key refused", []func(w http.ResponseWriter){refused},
			"Anthropic did not accept the API key in ANTHROPIC_API_KEY. Check it at platform.claude.com."},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, e := cloud(t, afero.NewMemMapFs(), c.answers...)
			_, err := e.CallAPI(context.Background(), "p", "claude-opus-5-5", 100, "", "plan", "", nil)
			if err == nil {
				t.Fatal("the call did not fail")
			}
			if got := e.planFailed(context.Background(), err).Error(); got != c.says {
				t.Errorf("the search says\n%q\nnot\n%q", got, c.says)
			}
		})
	}
}

// What a company said is its message, from the JSON either company sends,
// and nothing when the body is not that.
func TestProviderMessage(t *testing.T) {
	for body, want := range map[string]string{
		`{"type":"error","error":{"type":"rate_limit_error","message":"Number of requests has exceeded your rate limit"}}`: "Number of requests has exceeded your rate limit.",
		`{"error":{"message":"You exceeded your current quota.","type":"insufficient_quota"}}`:                             "You exceeded your current quota.",
		`<html><body>Bad gateway</body></html>`: "",
		`{"error":{"message":""}}`:              "",
		``:                                      "",
	} {
		if got := providerMessage(body); got != want {
			t.Errorf("%s: %q, not %q", body, got, want)
		}
	}
}

// A company that cannot be reached is named, with what to check.
func TestUnreachableSaysWhatToCheck(t *testing.T) {
	anthropic, _ := ProviderNamed("anthropic")
	err := unreachable(anthropic, errors.New(`Post "https://api.anthropic.com/v1/messages": dial tcp: lookup api.anthropic.com: no such host`))
	want := `Could not reach Anthropic. Check the internet connection, then try again. The system said: Post "https://api.anthropic.com/v1/messages": dial tcp: lookup api.anthropic.com: no such host`
	if got := (&Engine{}).planFailed(context.Background(), err).Error(); got != want {
		t.Errorf("%q", got)
	}
}

// A video whose file has gone says where it was and what to do, whether
// it is found gone before the work starts or by ffprobe while it runs,
// and a search says it as it is. Issue #311.
func TestAVideoThatIsGoneSaysWhere(t *testing.T) {
	ffmpegtest.Need(t)
	const path = "/Users/tim/Movies/My First Memory 12.mp4"
	want := "The video file is no longer at " + path + ". Put it back there, then try again."
	e := NewEngine(runlog.New(&bytes.Buffer{}, false, false), NewMachine(afero.NewMemMapFs()))
	_, err := e.Probe(context.Background(), path)
	if err == nil || e.planFailed(context.Background(), err).Error() != want {
		t.Errorf("ffprobe on a gone video: %v", err)
	}
	opts := DefaultOptions()
	opts.Source = path
	if _, err := e.prepare(context.Background(), opts, nil); err == nil || err.Error() != want {
		t.Errorf("a run of a gone video: %v", err)
	}
}

// askCounted counts the requests it passes on.
type askCounted struct {
	asked atomic.Int32
	rest  http.RoundTripper
}

func (c *askCounted) RoundTrip(r *http.Request) (*http.Response, error) {
	c.asked.Add(1)
	return c.rest.RoundTrip(r)
}

// thinksThenQuiet is a Claude answer that starts, thinks a little and
// then sends nothing more, the way one does whose Wi-Fi went away.
const thinksThenQuiet = "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":10}}}\n\n" +
	"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"thinking\"}}\n\n" +
	"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"hmm\"}}\n\n"

// A cloud answer that goes quiet is given up on once nothing has come for
// cloudQuiet, and asked for again like any answer that broke off before
// a word of it was heard. Before, each try waited for the whole answer's
// 10 minutes, 40 minutes and 14 seconds in all.
//
// It runs in a bubble, with cloudQuiet as the app has it, on the bubble's
// clock.
func TestACloudAnswerThatGoesQuietIsGivenUpOn(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-test")
	synctest.Test(t, func(t *testing.T) {
		network := &askCounted{rest: stopsAfter(thinksThenQuiet)}
		m := NewMachine(afero.NewMemMapFs())
		m.network = network
		e := NewEngine(runlog.New(&bytes.Buffer{}, false, false), m)
		began := time.Now() //nolint:forbidigo // synctest bubble
		_, err := e.CallAPI(context.Background(), "the transcript", "claude-opus-5-5", 48000, "", "plan", "", nil)
		took := time.Since(began) //nolint:forbidigo // synctest bubble
		if err == nil || !strings.Contains(err.Error(), "nothing came for 120 seconds") {
			t.Fatalf("err = %v, want it to say the answer went quiet", err)
		}
		if got := network.asked.Load(); got != maxAttempts {
			t.Errorf("asked %d times, want %d", got, maxAttempts)
		}
		// Four quiet answers, and the waits of 2, 4 and 8 s between them.
		if want := maxAttempts*cloudQuiet + 14*time.Second; took != want {
			t.Errorf("gave up after %s on the bubble's clock, want %s", took, want)
		}
	})
}

// slowCloud is a Claude answer that sends a piece of its text every
// cloudQuiet/2, ten pieces in all, so it takes five times cloudQuiet.
type slowCloud struct{}

func (slowCloud) RoundTrip(r *http.Request) (*http.Response, error) {
	read, write := io.Pipe()
	go func() {
		fmt.Fprint(write, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":10}}}\n\n")
		fmt.Fprint(write, "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n")
		for i := range 10 {
			time.Sleep(cloudQuiet / 2) //nolint:forbidigo // synctest bubble
			fmt.Fprintf(write, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"%d\"}}\n\n", i)
		}
		fmt.Fprint(write, "event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":5}}\n\n")
		fmt.Fprint(write, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
		write.Close()
	}()
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}},
		Body: read, Request: r}, nil
}

// A cloud answer that takes longer than cloudQuiet, but keeps sending, is
// waited for to its end.
//
// It runs in a bubble, on the bubble's clock.
func TestACloudAnswerThatKeepsSendingIsWaitedFor(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-test")
	synctest.Test(t, func(t *testing.T) {
		m := NewMachine(afero.NewMemMapFs())
		m.network = slowCloud{}
		e := NewEngine(runlog.New(&bytes.Buffer{}, false, false), m)
		began := time.Now() //nolint:forbidigo // synctest bubble
		if _, err := e.CallAPI(context.Background(), "the transcript", "claude-opus-5-5", 48000, "", "plan", "", nil); err != nil {
			t.Fatal(err)
		}
		if took := time.Since(began); took != 5*cloudQuiet { //nolint:forbidigo // synctest bubble
			t.Errorf("the answer took %s on the bubble's clock, want %s", took, 5*cloudQuiet)
		}
	})
}

// thinksSilently is an OpenAI answer that says at once who speaks, then
// thinks for five times cloudQuiet without streaming any of it, and then
// writes its text, the way a reasoning model may.
type thinksSilently struct{}

func (thinksSilently) RoundTrip(r *http.Request) (*http.Response, error) {
	read, write := io.Pipe()
	go func() {
		fmt.Fprint(write, "data: {\"choices\":[{\"delta\":{\"role\":\"assistant\",\"content\":\"\"}}]}\n\n")
		// Called off, the connection closes, the way a real one does.
		select {
		case <-time.After(5 * cloudQuiet): //nolint:forbidigo // synctest bubble
		case <-r.Context().Done():
			write.CloseWithError(r.Context().Err())
			return
		}
		fmt.Fprint(write, "data: {\"choices\":[{\"delta\":{\"content\":\"{}\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(write, "data: [DONE]\n\n")
		write.Close()
	}()
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}},
		Body: read, Request: r}, nil
}

// An answer that thinks without a word for longer than cloudQuiet, after
// a first chunk that holds no thinking and no text, is waited for: the
// quiet is only watched from the first piece heard, so an answer that
// works is not cut and paid for four times.
//
// It runs in a bubble, on the bubble's clock.
func TestACloudAnswerThatThinksBeforeItsFirstPieceIsWaitedFor(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	synctest.Test(t, func(t *testing.T) {
		network := &askCounted{rest: thinksSilently{}}
		m := NewMachine(afero.NewMemMapFs())
		m.network = network
		e := NewEngine(runlog.New(&bytes.Buffer{}, false, false), m)
		began := time.Now() //nolint:forbidigo // synctest bubble
		if _, err := e.CallAPI(context.Background(), "the transcript", "gpt-6-sol", 48000, "", "plan", "", nil); err != nil {
			t.Fatal(err)
		}
		if took := time.Since(began); took != 5*cloudQuiet { //nolint:forbidigo // synctest bubble
			t.Errorf("the answer took %s on the bubble's clock, want %s", took, 5*cloudQuiet)
		}
		if got := network.asked.Load(); got != 1 {
			t.Errorf("asked %d times, want once", got)
		}
	})
}
