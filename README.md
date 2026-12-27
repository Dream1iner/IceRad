# IceRadio

[Nightride FM](https://nightride.fm) radio in the menu bar, for macOS 13 and later.

Build and run `build/IceRadio.app`:

    mkdir -p build/IceRadio.app/Contents/{MacOS,Resources}
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o build/IceRadio.app/Contents/MacOS/IceRadio .
    cp packaging/Info.plist build/IceRadio.app/Contents/
    cp packaging/icon.icns build/IceRadio.app/Contents/Resources/
    codesign --force --sign - build/IceRadio.app
    open build/IceRadio.app

Tests: `go test .`

Requires Go 1.25 or later. Xcode and cgo are not needed.

| File | Contents |
|---|---|
| `stations.go` | station list and colors |
| `player.go` | streaming, reconnecting, volume |
| `metadata.go` | track titles: from the stream itself, with nightride.fm/meta as a fallback |
| `mp3sync.go` | finding a frame start when joining a live stream |
| `resample.go` | sample rate conversion if stations differ |
| `output_darwin.go` | audio output |
| `ui_darwin.go`, `text.go` | icon, panel and texts |
| `media_darwin.go` | system Now Playing info, artwork and media keys (F7, F8, F9) |
| `cocoa_darwin.go` | AppKit wrapper |
| `config.go` | station and volume between launches |
