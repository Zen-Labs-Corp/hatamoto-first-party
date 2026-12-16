package main

// handItem is one stored suggestion or submission ready for the owner.
type handItem struct {
	Kind     string // "edit" | "new"
	ID       int64
	EntityID string // the entry of an edit
}

// handOff gives a stored item to core. It is the one function to change when
// core gains a call usable from a public route: call it here and return true
// (the caller then marks the row sent). Today no such call exists, so the
// owner stages the item from the Listings admin page and this returns false.
func handOff(it handItem) bool { return false }
