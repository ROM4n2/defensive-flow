package main

import (
	"context"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

func (w *runtimeWiring) checkSystemicDuplicatesAsync(card app.ConfluenceCard) {
	deliv := w.st.Delivery
	if deliv == nil || w.ctrl == nil {
		return
	}
	repo := w.activeRepo()
	deliv.SystemicDupOpen.Set(true)
	deliv.SystemicDupBusy.Set(true)
	deliv.SystemicDupRepo.Set(repo)
	deliv.SystemicDupQuery.Set(app.ExtractIssueSearchKeywords(card.Title, card.SystemicSuggestion))
	deliv.SystemicDupAvailable.Set(false)
	deliv.SystemicDupNote.Set("")
	deliv.SystemicDupError.Set("")
	deliv.SystemicDupHits.Set(nil)

	w.runAsync(func() {
		res, err := w.ctrl.CheckSystemicIssueDuplicates(context.Background(), app.CheckSystemicIssueDuplicatesRequest{
			Title:      card.Title,
			Suggestion: card.SystemicSuggestion,
			Repo:       repo,
			Limit:      8,
		})
		w.post(func() {
			deliv.SystemicDupBusy.Set(false)
			if err != nil {
				deliv.SystemicDupError.Set(err.Error())
				return
			}
			deliv.SystemicDupQuery.Set(res.Query)
			deliv.SystemicDupAvailable.Set(res.Available)
			deliv.SystemicDupNote.Set(res.Note)
			deliv.SystemicDupHits.Set(res.Hits)
		})
	})
}
