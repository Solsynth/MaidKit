package assets

import (
	_ "embed"
	"sync"

	"src.solsynth.dev/islandui/iuf/ui"
)

//go:embed icons/app-icon-default.png
var appIconPNG []byte

var (
	appIconOnce   sync.Once
	appIconSource ui.ImageSource
)

// AppIcon returns the decoded MaidKit app icon used on the vault gate.
func AppIcon() ui.ImageSource {
	appIconOnce.Do(func() {
		src, err := ui.DecodeImage(appIconPNG)
		if err == nil {
			appIconSource = src
		}
	})
	return appIconSource
}
