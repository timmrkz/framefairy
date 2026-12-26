module framefairy

go 1.27

require (
	github.com/abadojack/whatlanggo v1.0.1
	github.com/asticode/go-astiav v0.43.0
	github.com/fsnotify/fsnotify v1.10.1
	github.com/gen2brain/malgo v0.11.28
	github.com/k2-fsa/sherpa-onnx-go/v2 v2.0.4
	github.com/klauspost/compress v1.21.0
	github.com/rs/zerolog v1.35.1
	github.com/speedata/hyphenation v1.0.5
	github.com/spf13/afero v1.16.1
	github.com/wailsapp/wails/v3 v3.1.0
	golang.org/x/oauth2 v0.38.0
	golang.org/x/sys v0.51.0
	golang.org/x/text v0.45.0
	gopkg.in/natefinch/lumberjack.v2 v2.2.1
	gopkg.in/yaml.v3 v3.0.1
)

require (
	github.com/asticode/go-astikit v0.59.0 // indirect
	github.com/coder/websocket v1.8.17 // indirect
	github.com/ebitengine/purego v0.11.3 // indirect
	github.com/go-ole/go-ole v1.3.0 // indirect
	github.com/godbus/dbus/v5 v5.2.4 // indirect
	github.com/k2-fsa/sherpa-onnx-go-linux/v2 v2.0.4 // indirect
	github.com/k2-fsa/sherpa-onnx-go-macos/v2 v2.0.4 // indirect
	github.com/k2-fsa/sherpa-onnx-go-windows/v2 v2.0.4 // indirect
	github.com/mattn/go-colorable v0.1.16 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	golang.org/x/term v0.49.0 // indirect
)

// The interface's packages are not ours, but one of them, flatted, ships
// a Go port, and ./... would build, vet and test it, #471.
ignore ./frontend/node_modules
