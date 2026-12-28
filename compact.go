package main

// Compaction: when a conversation outgrows the context window, the agent
// replaces it with a summary. It's shown as one line that unfolds to the summary.

import (
	"encoding/json"
	"strings"

	"gioui.org/font"
	"gioui.org/io/pointer"
	"gioui.org/layout"
)

// applyCompaction adds or updates a compaction's line. The end may be reported
// twice, the second time without the summary.
func (s *Session) applyCompaction(u *sessionUpdate) {
	var it *Item
	for i := len(s.Items) - 1; i >= 0 && it == nil; i-- {
		if o := s.Items[i]; o.Kind == KCompact && o.MsgID == u.CompactionID {
			it = o
		}
	}
	if it == nil {
		it = s.add(&Item{Kind: KCompact, MsgID: u.CompactionID})
	}
	it.Status = u.Status
	var blocks []contentBlock
	json.Unmarshal(u.Summary, &blocks)
	var text []string
	for _, b := range blocks {
		if b.Type == "text" {
			text = append(text, b.Text)
		}
	}
	if t := strings.TrimSpace(strings.Join(text, "\n\n")); t != "" {
		it.Text = t
	}
	var msg string
	if json.Unmarshal(u.Error, &msg) == nil && msg != "" {
		it.Text = msg
	}
}

func compactTitle(status string) string {
	switch status {
	case "in_progress":
		return "Compacting conversation…"
	case "failed":
		return "Compacting the conversation failed"
	case "cancelled":
		return "Compacting the conversation was stopped"
	}
	return "Conversation compacted"
}

func (u *UI) layoutCompact(gtx C, it *Item) D {
	faded := mix(u.p.Bg, u.p.Bright, 0.65) // like thinking
	title := compactTitle(it.Status)
	if it.Text == "" {
		l := u.label("✻ "+title, u.size*0.8, faded, false)
		l.Font.Style = font.Italic
		return l.Layout(gtx)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return it.toggle.Layout(gtx, func(gtx C) D {
				pointer.CursorPointer.Add(gtx.Ops)
				arrow := "▸ "
				if it.expanded {
					arrow = "▾ "
				}
				l := u.label(arrow+title, u.size*0.8, faded, false)
				l.Font.Style = font.Italic
				return l.Layout(gtx)
			})
		}),
		layout.Rigid(func(gtx C) D {
			if !it.expanded {
				return D{}
			}
			return layout.Inset{Left: 16, Top: 6}.Layout(gtx, func(gtx C) D {
				it.mt.setSource(it.Text, false)
				return u.layoutMsgText(gtx, &it.mt)
			})
		}),
	)
}
