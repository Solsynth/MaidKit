package app

import (
	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

const (
	uiFontSans = "IBM Plex Sans"
	uiFontMono = "IBM Plex Mono"

	// MaidKit desktop corner-radius scale, matching Flutter's MaidKitRadius
	// (4/8/12/16/24) rather than Island's phone-sized 20/28.
	radiusXS   float32 = 4
	radiusSm   float32 = 8
	radiusMd   float32 = 12
	radiusLg   float32 = 16
	radiusXl   float32 = 24
	radiusPill float32 = 999
)

// applyLook derives the Material 3 colours for the current seed colour and
// appearance and copies them into IUI's token variables, then rebuilds the
// package-level styles that read them.
func (a *App) applyLook() {
	c := makeColors(a.prefs.Snapshot().SeedColor, a.dark.Peek())
	a.colors = c

	iui.FontSans = uiFontSans
	iui.FontMono = uiFontMono

	iui.Base100 = c.ContainerLow
	iui.Base200 = c.Container
	iui.Base300 = c.ContainerHigh
	iui.BaseContent = c.OnSurface
	iui.Dim = c.OnSurfaceVariant
	iui.Faint = c.Outline
	iui.Line = c.OutlineVariant
	iui.LineSoft = c.ContainerHigh

	iui.Primary = c.Primary
	iui.PrimaryContent = c.OnPrimary
	iui.Secondary = c.Secondary
	iui.SecondaryContent = c.OnSecondary
	iui.Accent = c.Tertiary
	iui.AccentContent = c.OnTertiary
	iui.Neutral = c.ContainerHigh
	iui.NeutralContent = c.OnSurface
	iui.Info = c.Primary
	iui.InfoContent = c.OnPrimary
	iui.Success = c.Success
	iui.SuccessContent = c.OnSuccess
	iui.Warning = c.Warning
	iui.WarningContent = c.OnWarning
	iui.Error = c.Error
	iui.ErrorContent = c.OnError

	iui.FieldFill = c.ContainerHigh
	iui.FieldFillHover = c.ContainerHighest
	iui.FieldFillFocus = c.ContainerHigh
	iui.FieldLine = c.OutlineVariant
	iui.Raised = c.Container
	iui.RaisedHover = c.ContainerHigh
	iui.Tint = c.SecondaryContainer

	iui.FrameBg = c.ContainerLowest
	iui.ChatCanvasBg = c.ContainerLowest
	iui.ChatBubbleBg = c.ContainerHigh
	iui.ChatBubbleOwnBg = c.SecondaryContainer
	iui.CardBg = c.Container
	iui.CardBgHover = c.ContainerHigh
	iui.PillBg = c.ContainerHigh
	iui.RailActiveBg = c.SecondaryContainer
	iui.RailActiveInk = c.OnSecondaryContainer
	iui.RailActiveGlyph = c.OnSecondaryContainer
	iui.RailInk = c.OnSurfaceVariant
	iui.FabBg = c.Primary
	iui.FabInk = c.OnPrimary
	iui.EventBg = c.TertiaryContainer
	iui.EventInk = c.OnTertiaryContainer
	iui.Online = c.Success

	iui.Rebuild()
}

// makeUITheme builds the built-in control theme (focus rings, selections,
// scrollbars, caret) from the same Material 3 scheme.
func (a *App) makeUITheme(dark bool) *ui.Theme {
	c := makeColors(a.prefs.Snapshot().SeedColor, dark)
	t := ui.LightTheme()
	if dark {
		t = ui.DarkTheme()
	}
	t.Background = c.ContainerLow
	t.Surface = c.Container
	t.SurfaceHover = c.ContainerHigh
	t.SurfacePressed = c.ContainerHighest
	t.Border = c.OutlineVariant
	t.BorderStrong = c.Outline
	t.Text = c.OnSurface
	t.TextMuted = c.OnSurfaceVariant
	t.Accent = c.Primary
	t.AccentHover = c.Primary
	t.AccentPressed = c.Primary
	t.AccentText = c.OnPrimary
	t.Danger = c.Error
	t.Warning = c.Warning
	t.Success = c.Success
	t.Selection = c.Primary.Alpha(0.30)
	t.Focus = c.Primary
	t.FocusRingWidth = 2
	t.FocusRingOffset = 2
	t.Scrollbar = c.OnSurfaceVariant.Alpha(0.35)
	t.ScrollbarWidth = 6
	t.Radius = radiusMd
	t.Font = uiFontSans
	t.FontSize = iui.FontBodySize
	t.Spacing = 4
	t.Inverse = c.InverseSurface
	t.InverseText = c.OnInverseSurface
	t.MenuHighlight = c.ContainerHigh
	t.MenuHighlightText = c.OnSurface
	return t
}

func blend(over, base s.Color, alpha float32) s.Color {
	return s.RGBA(over.R, over.G, over.B, alpha).Over(base)
}
