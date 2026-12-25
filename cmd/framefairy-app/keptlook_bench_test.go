package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"framefairy/internal/ffmpegtest"
	"framefairy/internal/fixtures"
)

// A picture of the video preview the app has kept, asked for as a click
// and a step ask for it: everything between the request and its answer
// but the decoder, which is what each look costs at the least.
//
//	go test -run '^$' -bench AKeptPicture -count 8 ./cmd/framefairy-app
//
// On the real disk: the first look is the decoder's, a program that reads
// the file.
func BenchmarkAKeptPicture(b *testing.B) {
	ffmpegtest.Need(b)
	needDecoder(b)
	svc, mine, _ := library(b)
	fixtures.Copy(b, "small-10s.mp4", mine)
	handler := mediaMiddleware(svc)(http.NotFoundHandler())
	ask := "/frames/look?" + url.Values{"path": {mine}, "w": {"1280"}, "h": {"720"}, "grid": {gridOf(b, mine)},
		"frame": {"12"}, "shown": {"-1"}}.Encode()
	look := func() {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", ask, nil))
		if rec.Code != http.StatusOK || rec.Body.Len() < 1280*720*4 {
			b.Fatalf("a look answered %d with %d bytes", rec.Code, rec.Body.Len())
		}
	}
	look()
	for b.Loop() {
		look()
	}
}
