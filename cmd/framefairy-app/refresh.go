package main

import (
	"github.com/rs/zerolog"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// What came of asking the web view to update at the screen's own rate.
const (
	refreshNoWebView = iota
	refreshNoSetting
	refreshFreed
	refreshNotHeld
)

// refreshRaw is what the system answered: what came of it, and the most
// frames a second the screen can show, 0 where it does not say.
type refreshRaw struct {
	done int
	most int
}

// freeRefresh lets the video preview change its picture as often as the
// screen refreshes. WebKit on the Mac holds a page to about 60 updates a
// second, to save power on websites, and a Mac's own screen refreshes 120
// times a second. A video of 25 frames a second on 60 updates stands 2 and
// 3 updates by turns, 33 and 50 ms, which Tim saw as playback not quite
// even, issue #251. At 120 they stand 4 and 5, 33 and 42 ms, as in
// QuickTime on the same screen. The page asks for an update only while
// something moves, so a still app costs nothing more.
//
// It is done once the page is up, and again whenever it is loaded anew.
func freeRefresh(window *application.WebviewWindow) {
	if window == nil {
		return
	}
	window.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
		raw := application.InvokeSyncWithResult(func() refreshRaw {
			return refreshFree(window.NativeWindow())
		})
		level, msg := refreshSaid(raw)
		theLog.line(level, "window").Int("screen_most_fps", raw.most).Msg(msg)
	})
}

// refreshSaid is how the answer reads in the log.
func refreshSaid(raw refreshRaw) (zerolog.Level, string) {
	switch raw.done {
	case refreshFreed:
		return zerolog.InfoLevel, "the page updates at the screen's own rate"
	case refreshNotHeld:
		return zerolog.DebugLevel, "the page updates at the screen's own rate, as this system's web view does by itself"
	case refreshNoSetting:
		return zerolog.WarnLevel, "the page stays held to about 60 updates a second: this WebKit has no setting to lift it"
	default:
		return zerolog.WarnLevel, "the page stays held to about 60 updates a second: the app's window has no web view to set"
	}
}

// What came of taking the web view's own background from behind the page.
const (
	backgroundNoWebView = iota
	backgroundNoKey
	backgroundOffNow
	backgroundLeft
)

// darkBehind lets the window's own colour show where WebKit has not drawn
// the page yet, rather than the web view's white, see backgroundOff. The
// page is drawn a frame or more after the window changes size, so a
// resize showed a white strip under the app. It is done once the page is
// up, and again whenever it is loaded anew. name is "app" or "report",
// for the log.
func darkBehind(window *application.WebviewWindow, name string) {
	if window == nil {
		return
	}
	window.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
		done := application.InvokeSyncWithResult(func() int {
			return backgroundOff(window.NativeWindow())
		})
		level, msg := backgroundSaid(done)
		theLog.line(level, "window").Str("window", name).Msg(msg)
	})
}

// backgroundSaid is how the answer reads in the log.
func backgroundSaid(done int) (zerolog.Level, string) {
	switch done {
	case backgroundOffNow:
		return zerolog.DebugLevel, "the web view paints no white behind the page"
	case backgroundLeft:
		return zerolog.DebugLevel, "the web view's background is left as this system draws it"
	case backgroundNoKey:
		return zerolog.WarnLevel, "the web view paints white behind the page, and a resize shows it: this WebKit has no setting to stop it"
	default:
		return zerolog.WarnLevel, "the web view paints white behind the page: the window has no web view to set"
	}
}
