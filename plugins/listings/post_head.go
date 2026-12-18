package main

import (
	"strings"

	"hatamoto.dev/sdk"
)

// keyPostPage is the kv key of the path of the page holding the post form.
const keyPostPage = "post_page_path"

// rememberPostPath keeps the path of a page showing the post form, so the head
// hook can load post.js there. It writes only when the path changes, and a
// failure is ignored.
func rememberPostPath(path string) {
	if !alertsPathRe.MatchString(path) || strings.Contains(path, "//") {
		return
	}
	var cur string
	if ok, _ := kvGet(keyPostPage, &cur); ok && cur == path {
		return
	}
	_ = kvSet(keyPostPage, path)
}

// isPostPage reports whether path is the remembered post page. A host error
// answers false.
func isPostPage(path string) bool {
	var cur string
	ok, err := kvGet(keyPostPage, &cur)
	return err == nil && ok && cur == path
}

// postTag loads the script that turns the long text inputs into boxes.
func postTag() sdk.HeadTag {
	return sdk.HeadTag{Kind: "script-src", Attrs: map[string]string{"src": assetBase + "post.js" + assetVer}}
}
