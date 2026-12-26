package controller

import (
	"slices"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

func (c *WorkbenchController) applyLaneDelta(ev app.SessionDeltaEvent) {
	laneID := strings.TrimSpace(ev.LaneID)
	if laneID == "" {
		laneID = "main"
	}
	laneKey := strings.TrimSpace(ev.SessionID) + ":" + laneID

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	if ev.Kind == "done" || ev.Kind == "error" {
		errText := ""
		if ev.Kind == "error" {
			errText = firstNonEmpty(ev.Delta, ev.Summary)
		}
		msgID := ev.MessageID
		if prev := c.streams[laneKey]; prev != nil && msgID == "" {
			msgID = prev.MessageID
		}
		delete(c.streams, laneKey)
		c.mu.Unlock()
		c.post(func() {
			if c.cb.OnLaneStream != nil {
				c.cb.OnLaneStream(laneKey, LaneStreamState{
					SessionID: ev.SessionID,
					LaneID:    laneID,
					MessageID: msgID,
					Done:      true,
					Error:     errText,
				})
			}
		})
		return
	}

	cur := c.streams[laneKey]
	if cur == nil || cur.MessageID != ev.MessageID {
		cur = &LaneStreamState{
			SessionID: ev.SessionID,
			LaneID:    laneID,
			MessageID: ev.MessageID,
			ProfileID: ev.ProfileID,
		}
		c.streams[laneKey] = cur
	} else if cur.ProfileID == "" && ev.ProfileID != "" {
		cur.ProfileID = ev.ProfileID
	}
	switch ev.Kind {
	case "thinking":
		cur.Thinking += ev.Delta
	case "text_delta":
		cur.Text += ev.Delta
	default:
		cur.Tools = append(cur.Tools, app.SessionToolEvent{
			Kind: ev.Kind, Title: ev.Title, Summary: ev.Summary,
			Detail: ev.Detail, Path: ev.Path, Status: ev.Status,
		})
	}
	cp := *cur
	cp.Tools = slices.Clone(cur.Tools)
	c.mu.Unlock()

	c.post(func() {
		if c.cb.OnLaneStream != nil {
			c.cb.OnLaneStream(laneKey, cp)
		}
	})
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
