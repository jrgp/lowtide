package game

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
	"lowtide/internal/client/fonts"
)

const (
	MaxNicknameRunes = 16
	MaxNicknameBytes = 2 * MaxNicknameRunes
	maxNicknameWidth = 120
)

var nicknameFont = func() *sfnt.Font {
	f, err := sfnt.Parse(fonts.Bold)
	if err != nil {
		panic(err)
	}
	return f
}()

func nameRune(r rune) bool {
	return r >= ' ' && r <= '~' || r >= '¡' && r <= 'ÿ' && r != '\u00ad'
}

func ValidateNickname(name string) error {
	if !utf8.ValidString(name) || len(name) > MaxNicknameBytes || utf8.RuneCountInString(name) > MaxNicknameRunes {
		return errors.New("Use at most 16 supported characters.")
	}
	if name == "" || strings.HasPrefix(name, " ") || strings.HasSuffix(name, " ") || strings.Contains(name, "  ") {
		return errors.New("Enter a name with single spaces between words.")
	}
	var b sfnt.Buffer
	var width fixed.Int26_6
	for _, r := range name {
		if !nameRune(r) {
			return errors.New("Use basic Latin letters, accents, numbers or punctuation.")
		}
		g, err := nicknameFont.GlyphIndex(&b, r)
		if err != nil || g == 0 {
			return errors.New("That nickname contains an unsupported character.")
		}
		advance, err := nicknameFont.GlyphAdvance(&b, g, fixed.I(12), font.HintingFull)
		if err != nil {
			return errors.New("That nickname contains an unsupported character.")
		}
		width += advance
	}
	if width > fixed.I(maxNicknameWidth) {
		return errors.New("That nickname is too wide. Try a shorter name.")
	}
	return nil
}

// DiscordTrainerName projects Discord names into the game's display alphabet.
func DiscordTrainerName(display, username string) string {
	for _, raw := range []string{display, username} {
		name, gap := "", false
		for _, r := range raw {
			if unicode.IsSpace(r) {
				gap = name != ""
				continue
			}
			if !nameRune(r) {
				continue
			}
			next := name
			if gap {
				next += " "
			}
			next += string(r)
			if ValidateNickname(next) != nil {
				break
			}
			name, gap = next, false
		}
		if name != "" {
			return name
		}
	}
	return ""
}
