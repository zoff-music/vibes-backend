package vibe

import (
	"regexp"
	"testing"
)

func TestSingleChangelogEmoji(t *testing.T) {
	pattern := regexp.MustCompile(ChangelogEmojiPattern)
	type testCase struct {
		name  string
		emoji string
		valid bool
	}
	tests := []testCase{
		{"existing vote", "👏", true},
		{"skin tone and profession", "👩🏽‍🚀", true},
		{"different skin tones", "🫱🏽‍🫲🏿", true},
		{"flag", "🇳🇴", true},
		{"subdivision flag", "🏴\U000E0067\U000E0062\U000E0073\U000E0063\U000E0074\U000E007F", true},
		{"keycap", "#️⃣", true},
		{"heart with selector", "❤️", true},
		{"heart from text keyboard", "❤", true},
		{"Unicode 18", "\U0001FAEB", true},
		{"empty", "", false},
		{"plain digit", "1", false},
		{"text", "hello", false},
		{"two emoji", "🪩👏", false},
		{"trailing newline", "👏\n", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := pattern.MatchString(tt.emoji)
			if got != tt.valid {
				t.Errorf("MatchString(%q) = %t, want %t", tt.emoji, got, tt.valid)
			}
		})
	}
}
