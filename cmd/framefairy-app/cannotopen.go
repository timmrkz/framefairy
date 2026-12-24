package main

import (
	"github.com/rs/zerolog"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// cannotOpen says in an alert of the Mac's own, under title, why the app
// could not open its folder, and ends once it is read. It comes before any
// window, so there is no window of the app to say it in, and a Mac says a
// start that failed this way. Without it the app only vanished, with the
// reason on stderr, where nobody who opens it from the Dock looks. Nothing
// in the folder is written, so what a newer build kept stays as it was.
func cannotOpen(title string, err error) {
	app := application.New(application.Options{
		Name:   "Frame Fairy",
		Logger: theLog.slog("wails", zerolog.InfoLevel),
	})
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		app.Dialog.Error().
			SetTitle(title).
			SetMessage(err.Error()).
			Show()
		app.Quit()
	})
	_ = app.Run()
}
