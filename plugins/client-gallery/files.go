package main

import (
	"encoding/json"
	"sort"
	"strings"
)

// filesChunk is the rows per db.exec: about 200 KB, under the 1 MiB request cap.
const filesChunk = 2000

// sqlFilesInsert puts one chunk of a set's files. $1 gallery id, $2 folder_key,
// $3 files as JSON text [{pos,id,name}].
const sqlFilesInsert = `INSERT INTO cg_files (gallery_id, set_id, pos, media_id, filename)
SELECT s.gallery_id, s.id, f.pos, f.id, left(f.name, 255) FROM cg_sets s,
  jsonb_to_recordset($3::jsonb) AS f(pos int, id text, name text)
WHERE s.gallery_id = $1 AND s.folder_key = $2`

// shownFile reports whether a file can be a tile: image/* except SVG
// (media.sign refuses sizes for other types).
func shownFile(it mediaItem) bool {
	t := strings.ToLower(strings.TrimSpace(it.MimeType))
	return strings.HasPrefix(t, "image/") && t != "image/svg+xml"
}

// orderFiles keeps the shown files and sorts them by lower-case file name, then id.
func orderFiles(items []mediaItem) []mediaItem {
	out := make([]mediaItem, 0, len(items))
	for _, it := range items {
		if shownFile(it) {
			out = append(out, it)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].Filename), strings.ToLower(out[j].Filename)
		if a != b {
			return a < b
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// fileRow is one file as sqlFilesInsert reads it.
type fileRow struct {
	Pos  int    `json:"pos"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

// syncFiles writes the files of every set of gallery id, keyed by folder key,
// in chunks. Sets were just (re)inserted, so cg_files rows of old set ids are
// gone by cascade.
func syncFiles(id int64, items map[string][]mediaItem) error {
	for key, list := range items {
		files := orderFiles(list)
		for start := 0; start < len(files); start += filesChunk {
			end := min(start+filesChunk, len(files))
			rows := make([]fileRow, 0, end-start)
			for i, f := range files[start:end] {
				rows = append(rows, fileRow{Pos: start + i, ID: f.ID, Name: f.Filename})
			}
			b, _ := json.Marshal(rows)
			if err := dbExec(sqlFilesInsert, id, key, string(b)); err != nil {
				return err
			}
		}
	}
	return nil
}
