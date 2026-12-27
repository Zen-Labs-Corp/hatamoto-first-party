package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnAction(sdk.ImportCompleted, podcastImported) }

// podcastImported starts a fresh walk of the show's type after an import:
// imported entries fire no entry events and may carry their original creation
// date, so they can sit anywhere in the newest-first list. The walk continues
// on later feed requests and the hourly run. It never returns an error.
func podcastImported(ev sdk.ImportEvent) error {
	if ev.Created == 0 && ev.Updated == 0 {
		return nil
	}
	if err := dbExec(sqlPodcastWalkFinished); err != nil {
		logWarn("podcast: import " + hostCode(err))
		return nil
	}
	if err := reconcile(podcastCronSpan); err != nil {
		logWarn("podcast: import " + hostCode(err))
	}
	return nil
}
