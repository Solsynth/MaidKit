package app

import (
	"time"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	"src.solsynth.dev/islandui/iuf/ui"
)

// Motion tokens for the workspace: Material-style ease-out / morph curves for
// controls, tabs, cards, pages, status bars and collapsible strips. Pose is
// enabled on every transition that drives s.X / s.Y / s.Scale so enter/exit
// transforms animate smoothly instead of snapping.
var (
	controlMotion = ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: iui.DurationBase, Ease: iui.EaseOut},
		Colors:    true, Radius: true, Shadow: true, Pose: true, Opacity: true,
	})
	tabMotion = ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: iui.EaseMorph},
		Colors:    true, Radius: true, Opacity: true, Pose: true, Width: true,
		ExitDuration: 130 * time.Millisecond, ExitEase: iui.EaseIn,
	})
	cardMotion = ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: iui.DurationBase, Ease: iui.EaseOut},
		Colors:    true, Radius: true, Shadow: true, Pose: true, Opacity: true,
	})
	pageMotion = ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: 220 * time.Millisecond, Ease: iui.EaseOut},
		Colors:    true, Opacity: true, Pose: true, Position: true,
		ExitDuration: 140 * time.Millisecond, ExitEase: iui.EaseIn,
	})
	cardEnterMotion = ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: 220 * time.Millisecond, Ease: iui.EaseOut},
		Opacity:   true, Pose: true, Position: true,
		ExitDuration: 130 * time.Millisecond, ExitEase: iui.EaseIn,
	})
	panelRevealMotion = ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: iui.EaseMorph},
		Opacity:   true, Pose: true, Height: true,
		ExitDuration: 140 * time.Millisecond, ExitEase: iui.EaseIn,
	})
	statusBarMotion = ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: 180 * time.Millisecond, Ease: iui.EaseOut},
		Opacity:   true, Pose: true, Height: true,
		ExitDuration: 140 * time.Millisecond, ExitEase: iui.EaseIn,
	})
	pillMotion = ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: 180 * time.Millisecond, Ease: iui.EaseOut},
		Colors:    true, Opacity: true, Pose: true,
		ExitDuration: 120 * time.Millisecond, ExitEase: iui.EaseIn,
	})
	listRowMotion = ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: 170 * time.Millisecond, Ease: iui.EaseOut},
		Colors:    true, Radius: true, Opacity: true, Pose: true,
		ExitDuration: 120 * time.Millisecond, ExitEase: iui.EaseIn,
	})
	barMotion = ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: 280 * time.Millisecond, Ease: iui.EaseOut},
		Width:     true, Colors: true,
	})
	dimOverlayMotion = ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: 180 * time.Millisecond, Ease: iui.EaseOut},
		Colors:    true, Opacity: true,
	})
	tabBodyMotion = ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: 190 * time.Millisecond, Ease: iui.EaseOut},
		Opacity:   true, Pose: true,
		ExitDuration: 120 * time.Millisecond, ExitEase: iui.EaseIn,
	})
	sidebarMotion = ui.Animate(&ui.Transition{
		Animation:    ui.Animation{Duration: 260 * time.Millisecond, Ease: iui.EaseMorph},
		Width:        true,
		Opacity:      true,
		Pose:         true,
		Position:     true,
		ExitDuration: 190 * time.Millisecond,
		ExitEase:     iui.EaseIn,
	})
	paneFloatMotion = ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: 260 * time.Millisecond, Ease: iui.EaseMorph},
		Radius:    true,
		Colors:    true,
		Width:     true,
		Height:    true,
		Position:  true,
	})
)
