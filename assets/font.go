// Package assets embeds the font files the native UI ships with. The same
// files are declared to Flutter in pubspec.yaml, so both frontends share one
// copy.
package assets

import (
	_ "embed"
	"sync"

	"src.solsynth.dev/islandui/iuf/ui"
)

//go:embed fonts/sans/IBMPlexSans-VariableFont_wdth,wght.ttf
var plexSans []byte

//go:embed fonts/mono/IBMPlexMono-Regular.ttf
var plexMono []byte

var registerOnce sync.Once

// RegisterFonts registers IBM Plex Sans and IBM Plex Mono with the IUF UI
// toolkit under the names the app's style tokens use.
func RegisterFonts() {
	registerOnce.Do(func() {
		_ = ui.RegisterFont(plexSans, "IBM Plex Sans")
		_ = ui.RegisterFont(plexMono, "IBM Plex Mono")
	})
}
