package client

import (
	"embed"
	"image"
	"math"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"lowtide/internal/client/fonts"
)

//go:embed fonts/Galmuri11.ttf fonts/Galmuri9.ttf fonts/Silkscreen-Regular.ttf
var fontFiles embed.FS

// The game's pixel fonts, by file and native size.
var (
	logoSpec  = fontSpec{"Silkscreen-Regular.ttf", 16}
	titleSpec = fontSpec{"Galmuri11-Bold.ttf", 12}
	bodySpec  = fontSpec{"Galmuri11.ttf", 12}
	smallSpec = fontSpec{"Galmuri9.ttf", 10}
)

type fontSpec struct {
	file string
	size float64
}

// face opens a new face for the font. Faces aren't safe for concurrent use, so the
// renderer and the measurer each open their own.
func (s fontSpec) face() font.Face {
	raw := fonts.Bold
	if s != titleSpec {
		var err error
		raw, err = fontFiles.ReadFile("fonts/" + s.file)
		if err != nil {
			panic(err)
		}
	}
	parsed, err := opentype.Parse(raw)
	if err != nil {
		panic(err)
	}
	// Full hinting rounds advances and kerning to whole pixels, so glyphs never land between pixels.
	f, err := opentype.NewFace(parsed, &opentype.FaceOptions{Size: s.size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic(err)
	}
	return f
}

// fontMetrics measures text in a pixel font with integer metrics. Ebitengine's GoXFace
// advances text by the same glyph advances and kerning, so measured widths match drawn text.
type fontMetrics struct {
	measure                   font.Face
	ascent, descent, cap, gap int
	shift                     float64
}

func (s fontSpec) metrics() fontMetrics {
	f := s.face()
	m := f.Metrics()
	ascent := math.Round(fixed(m.Ascent))
	return fontMetrics{
		measure: f,
		ascent:  int(ascent),
		descent: int(math.Round(fixed(m.Descent))),
		cap:     int(math.Round(fixed(m.CapHeight))),
		gap:     int(math.Round(fixed(m.Height - m.Ascent - m.Descent))),
		// Keep the baseline on a whole pixel when a font's ascent is fractional.
		shift: ascent - fixed(m.Ascent),
	}
}

func fixed[T ~int32](v T) float64 { return float64(v) / 64 }

// line is the distance between baselines in compact game text boxes.
func (m *fontMetrics) line() int { return m.ascent + m.descent }

// capTop is the line-box top that optically centers capital letters vertically in r.
func (m *fontMetrics) capTop(r image.Rectangle) int {
	return r.Min.Y + (r.Dy()-m.cap+1)/2 - (m.ascent - m.cap)
}

func (m *fontMetrics) width(s string) int { return font.MeasureString(m.measure, s).Ceil() }

func (m *fontMetrics) fit(s string, width int) string { return fitText(s, width, m.width) }

func (m *fontMetrics) wrap(s string, width int) []string { return wrapText(s, width, m.width) }

// lines reports how many paragraph lines fit in a box of the given height.
func (m *fontMetrics) lines(height int) int { return max(1, height/m.line()) }
