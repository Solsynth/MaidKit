// MaidKit is a native Go port of the MaidKit SSH workspace, built on IUF
// (Island UI Framework) and its IslandUI design blueprints (IUI).
package main

import (
	"log"
	"os"
	"path/filepath"

	"maidkit/internal/app"

	"src.solsynth.dev/islandui/iuf"
	"src.solsynth.dev/islandui/iuf/ui"
)

func main() {
	var (
		application *app.App
		pendingURLs []string
	)
	// Register before Run so a maidkit://oauth/callback URL that launched the
	// app reaches the waiting sign-in too.
	iuf.App.OnOpenURL(func(raw string) {
		if application != nil {
			application.HandleOpenURL(raw)
			return
		}
		pendingURLs = append(pendingURLs, raw)
	})
	iuf.App.WhenReady(func() {
		dataDir := os.Getenv("MAIDKIT_DATA_DIR")
		if dataDir == "" {
			if dir, err := iuf.App.Path(iuf.PathUserData); err == nil && dir != "" {
				dataDir = filepath.Join(dir, "maidkit")
			} else {
				config, _ := os.UserConfigDir()
				dataDir = filepath.Join(config, "MaidKit")
			}
		}
		application = app.New(app.Options{DataDir: dataDir})
		for _, raw := range pendingURLs {
			application.HandleOpenURL(raw)
		}
		pendingURLs = nil
		iuf.NewWindow(iuf.WindowOptions{
			Title:          "MaidKit",
			Width:          1240,
			Height:         800,
			MinWidth:       860,
			MinHeight:      560,
			TitleBarStyle:  iuf.TitleBarHiddenInset,
			TitleBarHeight: 40,
			StateKey:       "maidkit-next-main",
			Content:        ui.View(application.View),
		})
	})
	if err := iuf.App.Run(); err != nil {
		log.Fatal(err)
	}
}
