package main

import "hatamoto.dev/sdk"

const (
	courseSchema      = "course"
	lessonSchema      = "lesson"
	enrolledTier      = "enrolled"
	coursesCheckedKey = "courses_checked" // kv: set once the admin page has run its first course sync
	coursesOnKey      = "courses_on"      // kv: "1" while course_map holds a published course, written only by courseSync
)

// courseOn reports whether course features run: off is false, on is true,
// auto follows the kv flag. A kv error answers false with the error, so the
// caller decides between failing open and closed. It makes no database call.
func courseOn(cfg settings) (bool, error) {
	switch cfg.coursesMode() {
	case "off":
		return false, nil
	case "on":
		return true, nil
	}
	var kv struct {
		Found bool   `json:"found"`
		Value string `json:"value"`
	}
	if err := callHost(sdk.FnKVGet, map[string]any{"key": coursesOnKey}, &kv); err != nil {
		return false, err
	}
	return kv.Found && kv.Value == "1", nil
}

// setCoursesFlag stores or clears the flag courseOn reads in auto mode.
func setCoursesFlag(on bool) error {
	if on {
		return callHost(sdk.FnKVSet, map[string]any{"key": coursesOnKey, "value": "1"}, nil)
	}
	return callHost(sdk.FnKVDelete, map[string]any{"key": coursesOnKey}, nil)
}
