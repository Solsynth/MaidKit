package app

import (
	"math"

	s "src.solsynth.dev/islandui/iuf/style"
)

// appColors is one appearance's Material 3 colour roles, derived from the
// user's seed colour the way Flutter's createMaidKitTheme derives its
// ColorScheme. The names follow ColorScheme.
type appColors struct {
	Primary              s.Color
	OnPrimary            s.Color
	PrimaryContainer     s.Color
	OnPrimaryContainer   s.Color
	Secondary            s.Color
	OnSecondary          s.Color
	SecondaryContainer   s.Color
	OnSecondaryContainer s.Color
	Tertiary             s.Color
	OnTertiary           s.Color
	TertiaryContainer    s.Color
	OnTertiaryContainer  s.Color
	Error                s.Color
	OnError              s.Color
	ErrorContainer       s.Color
	OnErrorContainer     s.Color

	Outline          s.Color
	OutlineVariant   s.Color
	Surface          s.Color
	SurfaceDim       s.Color
	SurfaceBright    s.Color
	ContainerLowest  s.Color
	ContainerLow     s.Color
	Container        s.Color
	ContainerHigh    s.Color
	ContainerHighest s.Color
	OnSurface        s.Color
	OnSurfaceVariant s.Color
	InverseSurface   s.Color
	OnInverseSurface s.Color
	Shadow           s.Color
	Scrim            s.Color
	Success          s.Color
	OnSuccess        s.Color
	Warning          s.Color
	OnWarning        s.Color
	SuccessContainer s.Color
	WarningContainer s.Color
}

// Material 3's tonal spot scheme keeps fixed chromas for the accent palettes
// and a neutral tint scaled from the seed's chroma. These are the Lab
// equivalents of those HCT chromas.
const (
	primaryChroma   = 28
	secondaryChroma = 10
	tertiaryChroma  = 17
)

func colorRGB(hex uint32) s.Color {
	return s.RGB(uint8(hex>>16), uint8(hex>>8), uint8(hex))
}

// makeColors derives the light or dark ColorScheme for seed (ARGB32).
func makeColors(seed uint32, dark bool) appColors {
	sr, sg, sb := uint8(seed>>16), uint8(seed>>8), uint8(seed)
	_, sa, sbf := rgbToLab(sr, sg, sb)
	hue := math.Atan2(sbf, sa) * 180 / math.Pi
	if hue < 0 {
		hue += 360
	}
	seedChroma := math.Hypot(sa, sbf)
	tint := math.Max(0.75, math.Min(1.6, seedChroma/24*0.8))
	if seedChroma < 4 {
		tint = 0.6
	}
	lch := func(L, C, H float64) s.Color {
		r, g, b := labToRGB(L, C, H)
		return s.RGB(r, g, b)
	}
	neutral := func(L, scale float64) s.Color { return lch(L, tint*scale, hue) }
	prim := func(L float64) s.Color { return lch(L, primaryChroma, hue) }
	sec := func(L float64) s.Color { return lch(L, secondaryChroma, hue) }
	tert := func(L float64) s.Color { return lch(L, tertiaryChroma, hue+72) }

	c := appColors{}
	if !dark {
		c.Primary = prim(40)
		c.OnPrimary = lch(100, 0, hue)
		c.PrimaryContainer = prim(90)
		c.OnPrimaryContainer = prim(10)
		c.Secondary = sec(40)
		c.OnSecondary = lch(100, 0, hue)
		c.SecondaryContainer = sec(90)
		c.OnSecondaryContainer = sec(10)
		c.Tertiary = tert(40)
		c.OnTertiary = lch(100, 0, hue)
		c.TertiaryContainer = tert(90)
		c.OnTertiaryContainer = tert(10)
		c.Error = colorRGB(0xba1a1a)
		c.OnError = colorRGB(0xffffff)
		c.ErrorContainer = colorRGB(0xffdad6)
		c.OnErrorContainer = colorRGB(0x410002)
		c.Surface = neutral(97.5, 0.9)
		c.SurfaceDim = neutral(85, 1.0)
		c.SurfaceBright = neutral(99, 0.75)
		c.ContainerLowest = lch(100, 0, hue)
		c.ContainerLow = neutral(96, 1)
		c.Container = neutral(92, 1.25)
		c.ContainerHigh = neutral(88, 1.45)
		c.ContainerHighest = neutral(83, 1.55)
		c.OnSurface = neutral(12, 1.2)
		c.OnSurfaceVariant = neutral(32, 1.3)
		c.Outline = neutral(52, 1.4)
		c.OutlineVariant = neutral(84, 1.3)
		c.InverseSurface = neutral(22, 1)
		c.OnInverseSurface = neutral(96, 0.9)
		c.Shadow = neutral(14, 1.4)
		c.Scrim = neutral(8, 1.4)
	} else {
		c.Primary = prim(80)
		c.OnPrimary = prim(20)
		c.PrimaryContainer = prim(30)
		c.OnPrimaryContainer = prim(90)
		c.Secondary = sec(80)
		c.OnSecondary = sec(20)
		c.SecondaryContainer = sec(30)
		c.OnSecondaryContainer = sec(90)
		c.Tertiary = tert(80)
		c.OnTertiary = tert(20)
		c.TertiaryContainer = tert(30)
		c.OnTertiaryContainer = tert(90)
		c.Error = colorRGB(0xffb4ab)
		c.OnError = colorRGB(0x690005)
		c.ErrorContainer = colorRGB(0x93000a)
		c.OnErrorContainer = colorRGB(0xffdad6)
		c.Surface = neutral(7.5, 0.9)
		c.SurfaceDim = neutral(5, 1)
		c.SurfaceBright = neutral(26, 1.2)
		c.ContainerLowest = neutral(4, 0.9)
		c.ContainerLow = neutral(10, 1)
		c.Container = neutral(15, 1.15)
		c.ContainerHigh = neutral(21, 1.3)
		c.ContainerHighest = neutral(27, 1.4)
		c.OnSurface = neutral(93, 1.2)
		c.OnSurfaceVariant = neutral(80, 1.3)
		c.Outline = neutral(62, 1.4)
		c.OutlineVariant = neutral(32, 1.3)
		c.InverseSurface = neutral(92, 1)
		c.OnInverseSurface = neutral(18, 0.9)
		c.Shadow = neutral(2, 1.4)
		c.Scrim = neutral(2, 1.4)
	}
	if !dark {
		c.Success = colorRGB(0x2e6b34)
		c.OnSuccess = colorRGB(0xffffff)
		c.Warning = colorRGB(0x8a5100)
		c.OnWarning = colorRGB(0xffffff)
		c.SuccessContainer = colorRGB(0xcdeecb)
		c.WarningContainer = colorRGB(0xffdcc2)
	} else {
		c.Success = colorRGB(0x9bd49a)
		c.OnSuccess = colorRGB(0x08390f)
		c.Warning = colorRGB(0xffb95c)
		c.OnWarning = colorRGB(0x482300)
		c.SuccessContainer = colorRGB(0x1a4f22)
		c.WarningContainer = colorRGB(0x663d00)
	}
	return c
}

// --- CIE Lab colour conversion for deriving tonal palettes ---

func srgbToLinear(v uint8) float64 {
	x := float64(v) / 255
	if x <= 0.04045 {
		return x / 12.92
	}
	return math.Pow((x+0.055)/1.055, 2.4)
}

func linearToSRGB(x float64) uint8 {
	if x <= 0.0031308 {
		x = 12.92 * x
	} else {
		x = 1.055*math.Pow(x, 1/2.4) - 0.055
	}
	if x < 0 {
		x = 0
	}
	if x > 1 {
		x = 1
	}
	return uint8(math.Round(x * 255))
}

func rgbToLab(r, g, b uint8) (L, a, bb float64) {
	rl, gl, bl := srgbToLinear(r), srgbToLinear(g), srgbToLinear(b)
	X := rl*0.4124564 + gl*0.3575761 + bl*0.1804375
	Y := rl*0.2126729 + gl*0.7151522 + bl*0.0721750
	Z := rl*0.0193339 + gl*0.1191920 + bl*0.9503041
	f := func(t float64) float64 {
		if t > 0.008856 {
			return math.Cbrt(t)
		}
		return 7.787*t + 16.0/116.0
	}
	fx, fy, fz := f(X/0.95047), f(Y/1.0), f(Z/1.08883)
	L = 116*fy - 16
	a = 500 * (fx - fy)
	bb = 200 * (fy - fz)
	return
}

func labInGamut(L, a, b float64) (uint8, uint8, uint8, bool) {
	fy := (L + 16) / 116
	fx := fy + a/500
	fz := fy - b/200
	finv := func(t float64) float64 {
		if t > 0.206893 {
			return t * t * t
		}
		return (t - 16.0/116.0) / 7.787
	}
	X := 0.95047 * finv(fx)
	Y := finv(fy)
	Z := 1.08883 * finv(fz)
	if Y < 0 {
		return 0, 0, 0, false
	}
	rl := 3.2404542*X - 1.5371385*Y - 0.4985314*Z
	gl := -0.9692660*X + 1.8760108*Y + 0.0415560*Z
	bl := 0.0556434*X - 0.2040259*Y + 1.0572252*Z
	if rl < -0.0005 || rl > 1.0005 || gl < -0.0005 || gl > 1.0005 || bl < -0.0005 || bl > 1.0005 {
		return 0, 0, 0, false
	}
	return linearToSRGB(math.Min(1, math.Max(0, rl))),
		linearToSRGB(math.Min(1, math.Max(0, gl))),
		linearToSRGB(math.Min(1, math.Max(0, bl))), true
}

// labToRGB maps CIE Lab into sRGB, reducing chroma when the requested colour
// is outside the gamut (as HCT does).
func labToRGB(L, C, H float64) (uint8, uint8, uint8) {
	rad := H * math.Pi / 180
	dirA, dirB := math.Cos(rad), math.Sin(rad)
	lo, hi := 0.0, C
	// Find the largest chroma that fits. If the requested one fits, use it.
	if r, g, b, ok := labInGamut(L, dirA*C, dirB*C); ok {
		return r, g, b
	}
	for i := 0; i < 20; i++ {
		mid := (lo + hi) / 2
		if _, _, _, ok := labInGamut(L, dirA*mid, dirB*mid); ok {
			lo = mid
		} else {
			hi = mid
		}
	}
	r, g, b, _ := labInGamut(L, dirA*lo, dirB*lo)
	return r, g, b
}
