package engine

import "github.com/cloudwego/eino/schema"

// Only digests of effective arguments and returned text survive the round.
type searchObservation struct {
	tool, input, result string
}

type searchHistory struct {
	recent [6]searchObservation
	warned bool
}

// Match three alternating Grep/Glob pairs. Both tools must keep returning
// the same evidence and at least one must repeat its exact query. Different
// searches can legitimately find the same files, so never deny a call here.
func (h *searchHistory) repeating() bool {
	a := h.recent
	if a[0].tool == "" || a[0].tool == a[1].tool {
		return false
	}
	for i := 2; i < len(a); i++ {
		if a[i].tool != a[i-2].tool || a[i].result != a[i-2].result {
			return false
		}
	}
	return (a[0].input == a[2].input && a[2].input == a[4].input) ||
		(a[1].input == a[3].input && a[3].input == a[5].input)
}

func (g *repeatedToolCallGuard) observeSearch(next searchObservation, last bool) *schema.Message {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	h := &g.searches
	if next.tool == "" {
		*h = searchHistory{}
		return nil
	}
	copy(h.recent[:], h.recent[1:])
	h.recent[len(h.recent)-1] = next
	if !h.repeating() {
		h.warned = false
		return nil
	}
	if !last || h.warned {
		return nil
	}
	h.warned = true
	return &schema.Message{
		Role:    schema.User,
		Content: "The last three Grep/Glob search pairs returned the same results. Use the evidence already available, or identify what is missing and try a different approach.",
		Extra:   map[string]any{"is_meta": true, "attachment_kind": "repeated_search"},
	}
}
