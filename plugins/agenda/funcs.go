package main

import (
	"encoding/json"
	"encoding/json/jsontext"
	"strings"

	"hatamoto.dev/sdk/guest"
)

func init() {
	guest.OnFunc("session_when", sessionWhenFunc)
	guest.OnFunc("session_speakers", sessionSpeakersFunc)
	guest.OnFunc("speaker_sessions", speakerSessionsFunc)
	guest.OnFunc("session_info", sessionInfoFunc)
	guest.OnFunc("session_ics", sessionICSFunc)
	guest.OnFunc("speaker_session_url", speakerSessionURLFunc)
	guest.OnFunc("cfp_open", cfpOpenFunc)
}

const speakerSessionsLimit = 20

// funcID reads the single entry id argument of a func; ok is false for a bad
// argument.
func funcID(args []jsontext.Value) (string, bool) {
	if len(args) != 1 {
		return "", false
	}
	return entryIDArg(args[0])
}

func entryIDArg(arg jsontext.Value) (string, bool) {
	var id string
	if json.Unmarshal(arg, &id) != nil || !entryIDRe.MatchString(id) {
		return "", false
	}
	return id, true
}

// funcIDIndex reads an entry id and a list position (0 to speakerSessionsLimit-1).
func funcIDIndex(args []jsontext.Value) (string, int, bool) {
	if len(args) != 2 {
		return "", 0, false
	}
	id, ok := entryIDArg(args[0])
	var n int
	if !ok || json.Unmarshal(args[1], &n) != nil || n < 0 || n >= speakerSessionsLimit {
		return "", 0, false
	}
	return id, n, true
}

// cfpOpenFunc answers open, soon or closed for the call. It fails open: an
// unreadable setting or a bad argument gives "" and never an error.
func cfpOpenFunc(args []jsontext.Value) (out string, err error) {
	defer guard(&out, &err)
	if len(args) != 0 {
		return "", nil
	}
	s := loadSettings()
	if s.unread {
		return "", nil
	}
	return s.cfpPhase(clock()), nil
}

// guard turns a panic into "" and no error.
func guard(out *string, err *error) {
	if recover() != nil {
		*out, *err = "", nil
	}
}

// runFunc runs a func body: a bad argument, a missing entry or a panic gives
// "" and no error. A host failure is returned with "", so the host does not
// cache the page with an empty answer.
func runFunc(args []jsontext.Value, body func(id string) (string, error)) (out string, err error) {
	defer guard(&out, &err)
	id, ok := funcID(args)
	if !ok {
		return "", nil
	}
	if out, err = body(id); err != nil {
		return "", err
	}
	return out, nil
}

// runIndexFunc is runFunc for a func with an id and a position.
func runIndexFunc(args []jsontext.Value, body func(id string, n int) (string, error)) (out string, err error) {
	defer guard(&out, &err)
	id, n, ok := funcIDIndex(args)
	if !ok {
		return "", nil
	}
	if out, err = body(id, n); err != nil {
		return "", err
	}
	return out, nil
}

// Plugin templates may call only the plugin's own funcs, so every func
// answers finished plain text (one value per func) and partials print it.

// sessionWhenFunc is `plugin_agenda_session_when <session id>`: "Thu 3 June, 10:30-11:00".
func sessionWhenFunc(args []jsontext.Value) (string, error) {
	return runFunc(args, func(id string) (string, error) {
		r, found, err := loadSession(id)
		if err != nil || !found {
			return "", err
		}
		return whenText(r), nil
	})
}

// sessionSpeakersFunc is `plugin_agenda_session_speakers <session id>`: the
// speaker names, "Ada Okafor, Lee Brandt"; "" when there are none.
func sessionSpeakersFunc(args []jsontext.Value) (string, error) {
	return runFunc(args, func(id string) (string, error) {
		r, found, err := loadSession(id)
		if err != nil || !found {
			return "", err
		}
		names := make([]string, 0, len(r.Speakers))
		for _, s := range r.Speakers {
			names = append(names, s.Name)
		}
		return strings.Join(names, ", "), nil
	})
}

// speakerSessionRow is the index-th session of a speaker that is not a break.
func speakerSessionRow(id string, n int) (publicRow, bool, error) {
	rows, err := loadSpeakerSessions(id, speakerSessionsLimit)
	if err != nil {
		return publicRow{}, false, err
	}
	for _, r := range rows {
		if r.Kind == "break" {
			continue
		}
		if n == 0 {
			return r, true, nil
		}
		n--
	}
	return publicRow{}, false, nil
}

// speakerSessionsFunc is `plugin_agenda_speaker_sessions <speaker id> <n>`: the
// n-th session (from 0) as one text line, "Title, Thu 3 June, 10:30-11:00, Room 2";
// "" past the last one (at most speakerSessionsLimit).
func speakerSessionsFunc(args []jsontext.Value) (string, error) {
	return runIndexFunc(args, func(id string, n int) (string, error) {
		r, found, err := speakerSessionRow(id, n)
		if err != nil || !found {
			return "", err
		}
		line := r.Title + ", " + whenText(r)
		if r.Room != "" {
			line += ", " + r.Room
		}
		return line, nil
	})
}

// speakerSessionURLFunc is `plugin_agenda_speaker_session_url <speaker id> <n>`:
// the link of the session speakerSessionsFunc gives at the same position.
func speakerSessionURLFunc(args []jsontext.Value) (string, error) {
	return runIndexFunc(args, func(id string, n int) (string, error) {
		r, found, err := speakerSessionRow(id, n)
		if err != nil || !found {
			return "", err
		}
		return r.URL, nil
	})
}

// sessionInfoFunc is `plugin_agenda_session_info <session id>`: "Studio · Web"
// (room, then track; either may be missing).
func sessionInfoFunc(args []jsontext.Value) (string, error) {
	return runFunc(args, func(id string) (string, error) {
		r, found, err := loadSession(id)
		if err != nil || !found {
			return "", err
		}
		s := loadSettings()
		room, _ := s.roomIndex(r.Room)
		track, _, _ := s.trackIndex(r.Track)
		parts := make([]string, 0, 2)
		for _, p := range []string{room, track} {
			if p != "" {
				parts = append(parts, p)
			}
		}
		return strings.Join(parts, " · "), nil
	})
}

// sessionICSFunc is `plugin_agenda_session_ics <session id>`: the session's
// calendar file, `/p/agenda/session/<slug>.ics`, or "".
func sessionICSFunc(args []jsontext.Value) (string, error) {
	return runFunc(args, func(id string) (string, error) {
		r, found, err := loadSession(id)
		if err != nil || !found || !slugRe.MatchString(r.Slug) {
			return "", err
		}
		return "/p/agenda/session/" + r.Slug + ".ics", nil
	})
}
