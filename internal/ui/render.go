package ui

import (
	"fmt"
	"strings"
	"unicode"
)

// Scroll within the input area, leaving the prompt untouched.
func (e *lineEditor) render(width int) string {
	// Keep the character under the cursor visible, including wide characters.
	limit := width
	if e.pos < len(e.text) {
		limit -= editorWidth(e.text[e.pos])
	}
	e.start = min(e.start, e.pos)
	cursor := 0
	for i := e.pos - 1; i >= e.start; i-- {
		w := editorWidth(e.text[i])
		if cursor+w > limit {
			e.start = i + 1
			break
		}
		cursor += w
	}
	// Reclaim space after deleting text or widening the window.
	right := 0
	for _, r := range e.text[e.pos:] {
		right += editorWidth(r)
		if cursor+right >= width {
			break
		}
	}
	for e.start > 0 {
		w := editorWidth(e.text[e.start-1])
		if cursor+right+w > width {
			break
		}
		e.start--
		cursor += w
	}
	var out strings.Builder
	out.WriteString("\x1b[K")
	used := 0
	for _, r := range e.text[e.start:] {
		w := editorWidth(r)
		if used+w > width {
			break
		}
		for _, char := range r {
			if unicode.IsPrint(char) {
				out.WriteRune(char)
			} else {
				out.WriteByte(' ')
			}
		}
		used += w
	}
	if used > cursor {
		fmt.Fprintf(&out, "\x1b[%dD", used-cursor)
	}
	e.column = cursor
	return out.String()
}

// Refresh serializes a live screen repaint with the current input line.
// Fetch live data before calling it, so a slow command never blocks editing.
func (u *UI) Refresh(draw func()) {
	u.screen.Lock()
	defer u.screen.Unlock()
	draw()
	if u.redraw != "" {
		fmt.Print(u.redraw)
	}
}

func (u *UI) drawEditor(e *lineEditor, width int, reset bool) {
	u.screen.Lock()
	defer u.screen.Unlock()
	if reset {
		fmt.Print("\r\x1b[K")
	} else if e.column > 0 {
		fmt.Printf("\x1b[%dD", e.column)
	}
	u.redraw = e.render(width)
	fmt.Print(u.redraw)
}
