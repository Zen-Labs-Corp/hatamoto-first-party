package main

// directoryField is one detail a listing can carry (plugin.json directory_fields).
type directoryField struct {
	Key        string   `json:"key"`
	Label      string   `json:"label"`
	Kind       string   `json:"kind"`
	Options    []string `json:"options"`
	Visibility string   `json:"visibility"`
	Filter     bool     `json:"filter"`
}
