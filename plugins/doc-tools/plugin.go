// Command doc-tools is a Hatamoto plugin. Reader tools for documentation:
// instant search, page feedback and a Markdown copy of every doc page.
package main

import "hatamoto.dev/sdk/guest"

func init() {
	guest.OnHTTP(serve)
	guest.OnCron("gc", runGC)
}
