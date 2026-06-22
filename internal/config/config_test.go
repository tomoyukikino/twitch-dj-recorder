package config

import "testing"

func TestNormalizeChannel(t *testing.T) {
	tests := map[string]string{
		"MOGRA":                        "mogra",
		"https://www.twitch.tv/MOGRA/": "mogra",
		"https://twitch.tv/synthchan":  "synthchan",
		" synthesizerchan2 ":           "synthesizerchan2",
	}

	for input, want := range tests {
		if got := NormalizeChannel(input); got != want {
			t.Fatalf("NormalizeChannel(%q)=%q, want %q", input, got, want)
		}
	}
}
