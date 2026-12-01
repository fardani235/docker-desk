package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// A fast typist's runes reach the desk as one key message when it is slow to
// read them. They are keys in the order typed: the first may open the filter
// and the rest are its text, not a single unknown key.
func TestBatchedRunesAreTypedInOrder(t *testing.T) {
	b := newBench(t, benchOpts{})
	b.m.focus = PaneList
	b.step(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/redis")})
	if !b.m.filtering {
		t.Fatalf("a batched /redis did not open the filter (filter %q)", b.m.filter[KindContainers])
	}
	if got := b.m.filter[KindContainers]; got != "redis" {
		t.Fatalf("filter is %q, want %q", got, "redis")
	}
}

// A paste is one insertion of text, not a run of key presses: the q in a
// pasted word must not quit, and the / must not open anything.
func TestPastedRunesAreNotKeys(t *testing.T) {
	b := newBench(t, benchOpts{})
	b.m.focus = PaneList
	b.step(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("qs"), Paste: true})
	if b.quit {
		t.Fatal("a pasted word was read as keys and quit the desk")
	}
	if b.m.filtering {
		t.Fatal("a pasted word opened the filter")
	}
}
