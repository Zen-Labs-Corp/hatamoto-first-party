package main

import (
	"strconv"
	"time"
)

// feedMailSQL reads what the owner's feed emails say ($1 feed id): the channel,
// the room type's name and the state of the feed. The address of the feed is
// never selected.
const feedMailSQL = `SELECT COALESCE((SELECT jsonb_build_object('channel', f.channel, 'room', rt.name, 'room_type_id', f.room_type_id,
  'last_ok_at', f.last_ok_at, 'last_error', f.last_error, 'fail_count', f.fail_count, 'alerted', f.alerted_at IS NOT NULL)
  FROM stay_ical_feeds f JOIN stay_room_types rt ON rt.id = f.room_type_id WHERE f.id = $1), 'null'::jsonb)`

// feedMailInfo is the row of feedMailSQL.
type feedMailInfo struct {
	Channel    string  `json:"channel"`
	Room       string  `json:"room"`
	LastOKAt   *string `json:"last_ok_at"`
	LastError  *string `json:"last_error"`
	FailCount  int     `json:"fail_count"`
	Alerted    bool    `json:"alerted"`
	RoomTypeID string  `json:"room_type_id"`
}

// composeFeedMail builds the owner's "feed broken" or "feed working again"
// email of a queue entry whose ref is a feed id. ok is false when there is
// nothing to send: the feed is gone, its state moved on since the entry was
// queued, or there is no contact email (logged once, fixed words). It never
// writes the feed address anywhere.
func composeFeedMail(kind string, ref int64) (outMail, bool, error) {
	var info *feedMailInfo
	if err := dbJSON(feedMailSQL, &info, ref); err != nil {
		return outMail{}, false, err
	}
	if info == nil || (kind == mailOwnerFeedBroken) != info.Alerted {
		return outMail{}, false, nil
	}
	s := loadFlowSettings()
	if s.ContactEmail == "" {
		logLine("stay-booking mail " + kind + " skipped: no contact email")
		return outMail{}, false, nil
	}
	channel, room := channelLabel(info.Channel), plainText(info.Room, false)
	if info.Channel == "other" {
		channel = "Other" // reads better in a sentence than "Channel"
	}
	doc := mailDoc{To: s.ContactEmail}
	if kind == mailOwnerFeedBroken {
		lastOK, lastErr := "never", ""
		if info.LastOKAt != nil {
			if t, err := time.Parse(time.RFC3339, *info.LastOKAt); err == nil {
				lastOK = t.In(s.Loc).Format("2 Jan 2006 15:04")
			}
		}
		if info.LastError != nil {
			lastErr = plainText(*info.LastError, false)
		}
		doc.Subject = "Calendar feed failing: " + channel + " for " + room
		doc.Lead = []string{"The " + channel + " calendar for " + room + " could not be read " + strconv.Itoa(feedBrokenAfter) +
			" times in a row (" + lastErr + "). We keep the last good data. Check the address on the Channels tab."}
		doc.Rows = [][2]string{{"Channel", channel}, {"Room", room}, {"Last good read", lastOK}}
	} else {
		doc.Subject = "Calendar feed working again: " + channel + " for " + room
		doc.Lead = []string{"The " + channel + " calendar for " + room + " is read again."}
		doc.Rows = [][2]string{{"Channel", channel}, {"Room", room}}
	}
	return withFeedText(kind, doc, room).out()
}

// withFeedText applies the owner's text of a feed mail: the subject and the
// paragraphs, with {room} the only placeholder (the others read empty). The
// rows stay.
func withFeedText(kind string, doc mailDoc, room string) mailDoc {
	subject, body, custom := emailText(mailKindText[kind], func() map[string]string { return map[string]string{"room": room} })
	if !custom {
		return doc
	}
	doc.Subject = subject
	doc.Lead = bodyParagraphs(body)
	return doc
}
