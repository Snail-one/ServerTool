package ui

import "github.com/mattn/go-runewidth"

// Use narrow ambiguous characters consistently, independent of the server locale.
var cellWidths = runewidth.Condition{EastAsianWidth: false, StrictEmojiNeutral: true}

func displayWidth(text string) int {
	return cellWidths.StringWidth(terminalStyle.ReplaceAllString(text, ""))
}

func editorWidth(r string) int {
	if r == "\t" {
		return 1
	}
	return cellWidths.StringWidth(r)
}

// TerminalWidth falls back to a standard terminal for redirected output.
func TerminalWidth() int {
	if n := columns(); n > 0 {
		return n
	}
	return 80
}
