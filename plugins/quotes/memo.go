package main

import "time"

// The public filters (render.page date sections, render.site_graph and
// jsonld.enrich) read the same settings, resources and month rows for every
// visitor. They read them through this memo: one copy per wasm instance
// (single threaded, so no lock), fresh for memoFresh and served on a host
// error for up to memoStale. Admin routes and the customer quote page never
// use it.
const (
	memoFresh     = 10 * time.Second
	memoStale     = 5 * time.Minute
	memoMaxRanges = 32
)

type memoEntry[T any] struct {
	val T
	at  time.Time
	ok  bool
}

// get returns the copy while it is fresh, otherwise loads. A failed load
// falls back to a copy younger than memoStale; errors are never stored.
func (e *memoEntry[T]) get(load func() (T, error)) (T, error) {
	t := now()
	if e.ok && !t.Before(e.at) && t.Sub(e.at) < memoFresh {
		return e.val, nil
	}
	v, err := load()
	if err != nil {
		if e.ok && !t.Before(e.at) && t.Sub(e.at) < memoStale {
			return e.val, nil
		}
		var zero T
		return zero, err
	}
	*e = memoEntry[T]{val: v, at: t, ok: true}
	return v, nil
}

type monthData struct {
	Rows []dateRow
	Book priceBook
}

var (
	memoSettings  memoEntry[settings]
	memoResources memoEntry[[]resource]
	memoZone      memoEntry[string]
	memoRanges    = map[string]*memoEntry[monthData]{}
)

// resetMemo drops every copy; tests call it between cases.
func resetMemo() {
	memoSettings, memoResources, memoZone = memoEntry[settings]{}, memoEntry[[]resource]{}, memoEntry[string]{}
	memoRanges = map[string]*memoEntry[monthData]{}
}

func publicSettings() (settings, error)    { return memoSettings.get(loadSettings) }
func publicResources() ([]resource, error) { return memoResources.get(loadResources) }

func publicZone() string {
	z, _ := memoZone.get(func() (string, error) { return siteZone(), nil })
	return z
}

// publicRange reads the dates rows and the price book of from..to
// (YYYY-MM-DD). The book's day groups always come from s (the current
// settings copy), not from the cached copy.
func publicRange(s settings, from, to string) ([]dateRow, priceBook, error) {
	key := from + "|" + to
	e := memoRanges[key]
	if e == nil {
		if len(memoRanges) >= memoMaxRanges {
			memoRanges = map[string]*memoEntry[monthData]{}
		}
		e = &memoEntry[monthData]{}
		memoRanges[key] = e
	}
	d, err := e.get(func() (monthData, error) {
		rows, err := loadPublicDates(from, to)
		if err != nil {
			return monthData{}, err
		}
		b, err := loadPriceBook(s, from, to)
		if err != nil {
			return monthData{}, err
		}
		return monthData{rows, b}, nil
	})
	if err != nil {
		return nil, priceBook{}, err
	}
	b := d.Book
	b.Groups = s.Dates.DayGroups
	return d.Rows, b, nil
}
