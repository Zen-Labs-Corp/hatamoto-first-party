package main

import (
	"encoding/json"
	"encoding/json/jsontext"

	"hatamoto.dev/sdk/guest"
)

func init() {
	guest.OnFunc("session_when", sessionWhenFunc)
	guest.OnFunc("session_speakers", sessionSpeakersFunc)
	guest.OnFunc("speaker_sessions", speakerSessionsFunc)
	guest.OnFunc("session_info", sessionInfoFunc)
}

const speakerSessionsLimit = 20

// funcID reads the single entry id argument of a func; ok is false for a bad
// argument.
func funcID(args []jsontext.Value) (string, bool) {
	if len(args) != 1 {
		return "", false
	}
	var id string
	if json.Unmarshal(args[0], &id) != nil || !entryIDRe.MatchString(id) {
		return "", false
	}
	return id, true
}

// runFunc runs a func body: a bad argument, a missing entry or a panic gives
// "" and no error. A host failure is returned with "", so the host does not
// cache the page with an empty answer.
func runFunc(args []jsontext.Value, body func(id string) (string, error)) (out string, err error) {
	defer func() {
		if recover() != nil {
			out, err = "", nil
		}
	}()
	id, ok := funcID(args)
	if !ok {
		return "", nil
	}
	out, err = body(id)
	if err != nil {
		return "", err
	}
	return out, nil
}

func encodeJSON(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}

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

// sessionSpeakersFunc is `plugin_agenda_session_speakers <session id>`: a JSON
// list of {name, url}, "[]" when there are none.
func sessionSpeakersFunc(args []jsontext.Value) (string, error) {
	return runFunc(args, func(id string) (string, error) {
		r, found, err := loadSession(id)
		if err != nil {
			return "", err
		}
		sp := r.Speakers
		if !found || sp == nil {
			sp = []speakerRef{}
		}
		return encodeJSON(sp)
	})
}

// speakerSessionsFunc is `plugin_agenda_speaker_sessions <speaker id>`: a JSON
// list of {title, url, when, room}.
func speakerSessionsFunc(args []jsontext.Value) (string, error) {
	return runFunc(args, func(id string) (string, error) {
		rows, err := loadSpeakerSessions(id, speakerSessionsLimit)
		if err != nil {
			return "", err
		}
		type item struct {
			Title string `json:"title"`
			URL   string `json:"url"`
			When  string `json:"when"`
			Room  string `json:"room"`
		}
		out := make([]item, 0, len(rows))
		for _, r := range rows {
			if r.Kind == "break" {
				continue
			}
			out = append(out, item{r.Title, r.URL, whenText(r), r.Room})
		}
		return encodeJSON(out)
	})
}

// sessionInfoFunc is `plugin_agenda_session_info <session id>`: JSON
// {room, track, format, ics}; ics is the session's calendar file or "".
func sessionInfoFunc(args []jsontext.Value) (string, error) {
	return runFunc(args, func(id string) (string, error) {
		r, found, err := loadSession(id)
		if err != nil || !found {
			return "", err
		}
		room, track, ics := r.Room, r.Track, ""
		s := loadSettings()
		room, _ = s.roomIndex(room)
		track, _, _ = s.trackIndex(track)
		if slugRe.MatchString(r.Slug) {
			ics = "/p/agenda/session/" + r.Slug + ".ics"
		}
		return encodeJSON(map[string]string{"room": room, "track": track, "format": r.Format, "ics": ics})
	})
}
