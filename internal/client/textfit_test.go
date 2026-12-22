package client

import (
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
)

// Narrow "i" and wide "W" make proportional measurement observable.
func measure(s string) int {
	w := 0
	for _, r := range s {
		switch r {
		case 'i', 'l', '.':
			w += 2
		case 'W', 'M':
			w += 8
		case '…':
			w += 6
		default:
			w += 5
		}
	}
	return w
}

func TestWrapTextUsesMeasuredWidths(t *testing.T) {
	assert.Equal(t, []string{"ill ill ill", "Wade"}, wrapText("ill ill ill Wade", 30, measure))
	assert.Equal(t, []string{"WWW", "WWW"}, wrapText("WWW WWW", 30, measure))
	for _, line := range wrapText("Pogo used Tide Slap on the wild Mossle. It's super effective!", 60, measure) {
		assert.LessOrEqual(t, measure(line), 60, line)
	}
	assert.Empty(t, wrapText("   ", 30, measure))
	assert.Equal(t, []string{"Heal", "Lv 8"}, wrapText("Heal\nLv 8", 60, measure))
}

func TestFitTextShortensWithEllipsis(t *testing.T) {
	assert.Equal(t, "Key Largo", fitText("Key Largo", 45, measure))
	got := fitText("Mesa Vista Fire Gym", 40, measure)
	assert.Equal(t, "Mesa V…", got)
	assert.LessOrEqual(t, measure(got), 40)
	assert.Equal(t, []string{"WWW…"}, wrapText("WWWWWWWW", 30, measure))
	assert.Equal(t, "", fitText("WWW", 4, measure))
	assert.True(t, utf8.ValidString(fitText("Café au lait", 30, measure)))
}
