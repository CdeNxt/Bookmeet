package handler

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Words for the owner and words for the model travel apart (G4). A tool's text content and
// structuredContent are read by the model, so they may be worded for it ("pass place");
// BookMeet's card shows the owner only fields written for them: owner_note on an offer, and,
// when a tool refuses, the owner's sentence under _meta (ownerTextMeta), which apps keep for
// the card. The card never shows a tool's text content. TestMCPCards_noCardShowsModelWords
// holds both sides to that.

// ownerTextMeta is the _meta key for a refusal's sentence to the owner.
const ownerTextMeta = "bookmeet/ownerText"

// toolMeta is the _meta key naming the tool a result came from. The card picks what to draw
// by it: an app may not tell the card which tool ran (Claude and ChatGPT did not, 1.55.0),
// and both keep a result's _meta for the card.
const toolMeta = "bookmeet/tool"

type ownerTextKey struct{}

type ownerTextSlot struct{ text string }

// ownerRefusal returns err, the refusal as the model reads it, and records owner, the same
// refusal as the owner reads it, for the card.
func ownerRefusal(ctx context.Context, owner string, err error) error {
	if slot, ok := ctx.Value(ownerTextKey{}).(*ownerTextSlot); ok {
		slot.text = owner
	}
	return err
}

// mcpOwnerText puts the tool's name, and a refusal's owner sentence if the tool gave one, in
// the result's _meta.
func mcpOwnerText(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		if method != "tools/call" {
			return next(ctx, method, req)
		}
		slot := &ownerTextSlot{}
		res, err := next(context.WithValue(ctx, ownerTextKey{}, slot), method, req)
		if r, ok := res.(*mcp.CallToolResult); ok {
			if r.Meta == nil {
				r.Meta = mcp.Meta{}
			}
			if p, ok := req.GetParams().(*mcp.CallToolParamsRaw); ok {
				r.Meta[toolMeta] = p.Name
			}
			if r.IsError && slot.text != "" {
				r.Meta[ownerTextMeta] = slot.text
			}
		}
		return res, err
	}
}

// ownerVerdictWords is a window's verdict as the owner reads it, the same words as the card's
// badges.
func ownerVerdictWords(verdict string) string {
	switch verdict {
	case "busy_throughout":
		return "busy the whole time"
	case "outside_hours":
		return "outside your hours"
	case "beyond_booking_horizon":
		return "further ahead than you take bookings"
	case "short_notice":
		return "sooner than your minimum notice"
	case "partly_outside_hours":
		return "partly outside your hours"
	}
	return "nothing to offer"
}
