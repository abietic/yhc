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

// Compare each position in three search pairs. Two searches with the same
// tool can legitimately find the same files while refining their arguments.
// In that case require an exact cycle of two distinct queries.
func (h *searchHistory) repeating() bool {
	a := h.recent
	if a[0].tool == "" {
		return false
	}
	if a[0].tool == a[1].tool {
		return a[0].input != a[1].input &&
			a[0] == a[2] && a[2] == a[4] &&
			a[1] == a[3] && a[3] == a[5]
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
	content := "The last three Grep/Glob search pairs returned the same results. Use the evidence already available, or identify what is missing and try a different approach."
	if h.recent[0].tool == h.recent[1].tool {
		content = "The same two searches returned unchanged results three times. Use the matches already found. Read the relevant source or change the query if evidence is missing."
	}
	return &schema.Message{
		Role:    schema.User,
		Content: content,
		Extra:   map[string]any{"is_meta": true, "attachment_kind": "repeated_search"},
	}
}
