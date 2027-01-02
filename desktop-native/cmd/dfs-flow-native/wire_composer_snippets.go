package main

import (
	"fmt"
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
)

func (w *runtimeWiring) removeLaneSnippet(laneKey, snippetID string) {
	cur := w.st.Media.SnippetsForLanePeek(laneKey)
	if len(cur) == 0 {
		return
	}
	next := make([]controller.PastedSnippet, 0, len(cur))
	for _, sn := range cur {
		if sn.ID != snippetID {
			next = append(next, sn)
		}
	}
	w.st.Media.SetSnippetsForLane(laneKey, next)
	if w.st.Media.ExpandedSnippetID.Peek() == snippetID {
		w.st.Media.ExpandedSnippetID.Set("")
	}
}

func (w *runtimeWiring) expandLaneSnippetToDraft(laneKey, snippetID string) {
	cur := w.st.Media.SnippetsForLanePeek(laneKey)
	var found *controller.PastedSnippet
	next := make([]controller.PastedSnippet, 0, len(cur))
	for _, sn := range cur {
		if sn.ID == snippetID && found == nil {
			cp := sn
			found = &cp
			continue
		}
		next = append(next, sn)
	}
	if found == nil {
		return
	}
	w.st.Media.SetSnippetsForLane(laneKey, next)
	if w.st.Media.ExpandedSnippetID.Peek() == snippetID {
		w.st.Media.ExpandedSnippetID.Set("")
	}
	_, laneID := splitLaneKey(laneKey)
	draftSig := w.st.DraftMain
	if laneID != "main" {
		draftSig = w.st.DraftTrib
	}
	draftSig.Set(controller.ComposePromptWithSnippets(draftSig.Peek(), []controller.PastedSnippet{*found}))
}

func (w *runtimeWiring) tryCollapseClipboardTextPaste(laneKey, pastedText string) (collapsed, isText bool) {
	if strings.TrimSpace(pastedText) == "" {
		return false, false
	}
	if !controller.ShouldCollapsePastedText(pastedText) {
		return false, true
	}
	cur := w.st.Media.SnippetsForLanePeek(laneKey)
	if len(cur) >= controller.MaxPastedSnippetsPerLane {
		w.st.StatusNotice.Set(fmt.Sprintf("已达粘贴片段上限（最多 %d 个）", controller.MaxPastedSnippetsPerLane))
		return false, true
	}
	sn := controller.NewPastedSnippet(fmt.Sprintf("sn-%d", w.attSeq.Add(1)), pastedText)
	w.st.Media.SetSnippetsForLane(laneKey, append(cur, sn))
	w.st.StatusNotice.Set(fmt.Sprintf("已折叠粘贴片段（%s），发送时自动拼入", sn.Label))
	return true, true
}
