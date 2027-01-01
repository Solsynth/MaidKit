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

//go:embed fonts/sans/IBMPlexSans-Italic-VariableFont_wdth,wght.ttf
var plexSansItalic []byte

//go:embed fonts/mono/IBMPlexMono-Regular.ttf
var plexMonoRegular []byte

//go:embed fonts/mono/IBMPlexMono-Medium.ttf
var plexMonoMedium []byte

//go:embed fonts/mono/IBMPlexMono-SemiBold.ttf
var plexMonoSemiBold []byte

//go:embed fonts/mono/IBMPlexMono-Bold.ttf
var plexMonoBold []byte

//go:embed fonts/mono/IBMPlexMono-Italic.ttf
var plexMonoItalic []byte

//go:embed fonts/mono/IBMPlexMono-BoldItalic.ttf
var plexMonoBoldItalic []byte

var registerOnce sync.Once

// RegisterFonts registers IBM Plex Sans and IBM Plex Mono (including bold and
// italic faces so ANSI SGR bold/italic render accurately) with the IUF UI
// toolkit under the names the app's style tokens use.
func RegisterFonts() {
	registerOnce.Do(func() {
		_ = ui.RegisterFont(plexSans, "IBM Plex Sans")
		_ = ui.RegisterFont(plexSansItalic, "IBM Plex Sans")
		_ = ui.RegisterFont(plexMonoRegular, "IBM Plex Mono")
		_ = ui.RegisterFont(plexMonoMedium, "IBM Plex Mono")
		_ = ui.RegisterFont(plexMonoSemiBold, "IBM Plex Mono")
		_ = ui.RegisterFont(plexMonoBold, "IBM Plex Mono")
		_ = ui.RegisterFont(plexMonoItalic, "IBM Plex Mono")
		_ = ui.RegisterFont(plexMonoBoldItalic, "IBM Plex Mono")
	})
}
