package game

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Guests without a custom name are named from the pool by ID, so editing a released pool
// would rename them. Add guestNamesV2 and select it with guestNamesVersion instead.
func TestGuestNamesV1AreFrozen(t *testing.T) {
	sum := sha256.Sum256([]byte(strings.Join(guestNamesV1, "\n")))
	require.Len(t, guestNamesV1, 2500, "guestNamesV1 is frozen: add guestNamesV2 instead")
	assert.Equal(t, "0eb16f86c2f62c993f70c8959b10b6c963e034628ab57e2ce9fd950ac56703c8", hex.EncodeToString(sum[:]), "guestNamesV1 is frozen: add guestNamesV2 instead")
	assert.Equal(t, guestNamesV1, guestNamePool(guestNamesVersion))
}

func TestGuestNamePoolQuality(t *testing.T) {
	// Whole words, and fragments that are never acceptable inside a name.
	blockedWords := []string{"black", "white", "brown", "yellow", "red", "gay", "fat", "dumb", "lazy", "crazy", "hot", "wet",
		"sexy", "moist", "hard", "stiff", "nude", "booby", "shag", "beaver", "cow", "pig", "rat", "dog", "snake", "silver fox"}
	blockedFragments := []string{"ass", "cock", "dick", "tit", "cum", "sex", "porn", "fuck", "shit", "piss", "nig", "fag",
		"nazi", "rape", "anal", "slut", "whore", "butt", "boob", "poo", "pee", "kill", "dead", "gun"}
	seen := map[string]bool{}
	for _, name := range guestNamesV1 {
		assert.False(t, seen[name], "%q is listed twice", name)
		seen[name] = true
		assert.LessOrEqual(t, utf8.RuneCountInString(name), 14, "%q", name)
		assert.NoError(t, ValidateNickname(name), "%q", name)
		words := strings.Split(name, " ")
		if assert.Len(t, words, 2, "%q is two words", name) {
			for _, w := range words {
				assert.True(t, w != "" && unicode.IsUpper(rune(w[0])), "%q is Title Case", name)
				for _, r := range w[1:] {
					assert.True(t, r >= 'a' && r <= 'z', "%q is letters only", name)
				}
			}
		}
		lower := strings.ToLower(name)
		for _, b := range blockedWords {
			assert.False(t, lower == b || strings.HasPrefix(lower, b+" ") || strings.HasSuffix(lower, " "+b), "%q contains %q", name, b)
		}
		for _, w := range strings.Fields(lower) {
			for _, b := range blockedFragments {
				assert.NotContains(t, w, b, "%q", name)
			}
		}
	}
}

func TestGuestNames(t *testing.T) {
	assert.Equal(t, GuestName(42), GuestName(42), "a guest's name is stable")
	assert.Equal(t, GuestName(42), DisplayName(42, true, ""))
	assert.Equal(t, "Ana", DisplayName(42, true, "Ana"), "a custom name wins")
	assert.Equal(t, "Ana", DisplayName(42, false, "Ana"))
	assert.Equal(t, "Rider 42", DisplayName(42, false, ""), "Discord accounts keep their fallback")
	assert.Equal(t, "Rider 7", guestNameFrom(nil, 7), "no pool falls back to the ID")

	counts := map[string]int{}
	for id := int64(1); id <= 10000; id++ {
		counts[GuestName(id)]++
	}
	// 10,000 IDs over 2,500 names: about 4 each, and none far above that.
	assert.Greater(t, len(counts), 2300, "IDs spread over the pool")
	for name, n := range counts {
		assert.LessOrEqual(t, n, 16, "%q is overloaded", name)
	}
}
