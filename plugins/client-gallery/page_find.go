package main

import "hatamoto.dev/sdk"

// findPage fills the find section of /galleries: the form action and, after
// the redirect from POST /find, the one reply. The kit's heading and intro
// stay (the manifest asks for full blocks). No host call.
func findPage(p sdk.PageContext) sdk.PageContext {
	sent := p.Query["view"] == "sent"
	blocks := append([]sdk.Block(nil), p.Blocks...)
	for i, b := range blocks {
		if b.Type != sectionFind {
			continue
		}
		c := make(map[string]any, len(b.Content)+2)
		for k, v := range b.Content {
			c[k] = v
		}
		c["action"], c["sent"] = findAction, sent
		blocks[i].Content = c
		p.Blocks = blocks
		return p
	}
	return appendBlock(p, sectionFind, map[string]any{"heading": "Client galleries", "action": findAction, "sent": sent})
}
