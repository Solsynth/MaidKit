package app

import (
	"time"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	"src.solsynth.dev/islandui/iuf/ui"
)

// Motion tokens for the workspace: short Material-style ease-out curves for
// controls and cards, a slightly longer page entry, and a width track for
// memory bars. All are passive attributes, so tests stay deterministic.
var (
	controlMotion = ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: iui.DurationBase, Ease: iui.EaseOut},
		Colors:    true, Radius: true, Shadow: true, Pose: true, Opacity: true,
	})
	cardMotion = ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: iui.DurationBase, Ease: iui.EaseOut},
		Colors:    true, Radius: true, Shadow: true, Pose: true, Opacity: true,
	})
	pageMotion = ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: 220 * time.Millisecond, Ease: iui.EaseOut},
		Colors:    true, Opacity: true, Position: true,
		ExitDuration: 140 * time.Millisecond, ExitEase: iui.EaseIn,
	})
	cardEnterMotion = ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: iui.EaseOut},
		Opacity:   true, Position: true,
		ExitDuration: 120 * time.Millisecond, ExitEase: iui.EaseIn,
	})
	barMotion = ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: 280 * time.Millisecond, Ease: iui.EaseOut},
		Width:     true, Colors: true,
	})
)
