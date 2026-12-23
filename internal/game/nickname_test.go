package game

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValidateNickname(t *testing.T) {
	for _, name := range []string{"Zoë Tide!", "A", strings.Repeat("i", 16), "Café Del Mar"} {
		assert.NoError(t, ValidateNickname(name), "%q", name)
	}
	for _, name := range []string{"", " ", " Ana", "Ana ", "A  B", "A\tB", "A\nB", "A\u00a0B",
		"A\u00adB", "A\u202eB", "A\x00B", "A\xffB", "海", "Tide 🌊", strings.Repeat("i", 17)} {
		assert.Error(t, ValidateNickname(name), "%q", name)
	}
	assert.ErrorContains(t, ValidateNickname(strings.Repeat("@", 16)), "too wide")
	assert.Equal(t, "Zoë Tide", DiscordTrainerName("  Zoë   🌊 Tide ", "handle"))
	assert.Equal(t, "handle", DiscordTrainerName("🌊", "handle"))
	assert.Empty(t, DiscordTrainerName("🌊", ""))
}
