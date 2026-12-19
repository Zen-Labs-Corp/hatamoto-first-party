package main

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const (
	// fileLinkTTL is the longest life core allows: 7 days, for links in mails.
	fileLinkTTL = sdk.MaxFormFileLinkTTL
	// dashFileLinkTTL is the life of a link made by a click in the signed-in
	// dashboard: it is opened at once, so 10 minutes.
	dashFileLinkTTL = 600
	// maxLinksPerMail caps the links minted for one mail (forms.file_link is
	// limited to 60 a minute).
	maxLinksPerMail = 3
	// fileLinkPrefix starts the path of every link core mints.
	fileLinkPrefix = "/-/ff/"
)

// fileAnswer is one answer with core's file shape. Only the field key, the
// kind and the size are kept for display; the link comes from core.
type fileAnswer struct {
	Field, Name, Type string
	Size              int64
}

// fileAnswers lists the answers that hold one file ({id, name, size, type}
// with a non-empty string id), sorted by field key, at most max.
func fileAnswers(fields map[string]any, max int) []fileAnswer {
	var out []fileAnswer
	for _, k := range slices.Sorted(maps.Keys(fields)) {
		if len(out) >= max {
			break
		}
		m, ok := fields[k].(map[string]any)
		if !ok || !fieldKeyRe.MatchString(k) {
			continue
		}
		if id, _ := m["id"].(string); id == "" {
			continue
		}
		a := fileAnswer{Field: k}
		a.Name, _ = m["name"].(string)
		a.Type, _ = m["type"].(string)
		if n, ok := m["size"].(float64); ok && n > 0 {
			a.Size = int64(n)
		}
		out = append(out, a)
	}
	return out
}

// fileLink is a minted link and when it stops working.
type fileLink struct {
	URL     string
	Expires time.Time
}

// mintFileLink asks core for a 7-day link (mails) to the file answer field of
// a submission.
func mintFileLink(submissionID, field, origin string) (fileLink, error) {
	return mintFileLinkTTL(submissionID, field, origin, fileLinkTTL)
}

// mintFileLinkTTL is mintFileLink with a life of ttl seconds (60 to 604800). A
// relative URL is made absolute with origin ("" keeps it relative). Errors
// carry the host code only.
func mintFileLinkTTL(submissionID, field, origin string, ttl int) (fileLink, error) {
	var out sdk.FormsFileLink
	err := callHost(sdk.FnFormsFileLink, sdk.FormsFileLinkArgs{SubmissionID: submissionID, Field: field, TTLSeconds: ttl}, &out)
	if err != nil {
		return fileLink{}, err
	}
	path := linkPath(out.URL)
	if path == "" {
		return fileLink{}, errors.New("file link has an unexpected url")
	}
	exp, err := time.Parse(time.RFC3339, out.ExpiresAt)
	if err != nil {
		return fileLink{}, errors.New("file link has an unexpected expiry")
	}
	link := out.URL
	if strings.HasPrefix(link, "/") {
		if origin == "" {
			link = path
		} else {
			link = origin + path
		}
	}
	return fileLink{URL: link, Expires: exp.UTC()}, nil
}

// linkPath is the same-site path of a minted URL (a relative path or an
// absolute http(s) URL), "" when it is not under /-/ff/.
func linkPath(raw string) string {
	if strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") {
		if strings.HasPrefix(raw, fileLinkPrefix) && len(raw) > len(fileLinkPrefix) && !strings.ContainsAny(raw, " \r\n\\") {
			return raw
		}
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return ""
	}
	if p := u.RequestURI(); strings.HasPrefix(p, fileLinkPrefix) && len(p) > len(fileLinkPrefix) {
		return p
	}
	return ""
}

// fileSizeText is a size as "412 KB" or "1.2 MB", "" when unknown.
func fileSizeText(n int64) string {
	switch {
	case n <= 0:
		return ""
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%d KB", (n+512)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
}

// fileKind names the kind of a file by its media type.
func fileKind(mime string) string {
	switch strings.ToLower(strings.TrimSpace(mime)) {
	case "application/pdf":
		return "PDF"
	case "application/msword", "application/vnd.openxmlformats-officedocument.wordprocessingml.document":
		return "Word"
	}
	return "file"
}
