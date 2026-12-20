package jd

// ============================================================================
// CORE EVENT-DRIVEN DIFF SYSTEM
// ============================================================================

// diffEvent represents an operation needed to transform one structure into another
type diffEvent interface{}

// matchEvent represents elements that are identical between A and B
type matchEvent struct {
	AIndex, BIndex int
	Element        JsonNode
}

// containerDiffEvent represents containers that are compatible and need recursive diffing
type containerDiffEvent struct {
	AIndex, BIndex     int
	AElement, BElement JsonNode
}

// removeEvent represents an element that exists only in A (needs to be removed)
type removeEvent struct {
	AIndex  int
	Element JsonNode
}

// addEvent represents an element that exists only in B (needs to be added)
type addEvent struct {
	BIndex  int
	Element JsonNode
}

// replaceEvent represents elements at the same position that are different
type replaceEvent struct {
	AIndex, BIndex     int
	AElement, BElement JsonNode
}

// simpleReplaceEvent represents a simple replacement between two different values
type simpleReplaceEvent struct {
	OldValue, NewValue JsonNode
}

// ============================================================================
// CORE DIFF PROCESSOR
// ============================================================================

// baseDiffProcessor provides common functionality for all diff processors
type baseDiffProcessor struct {
	currentDiff DiffElement
	finalDiff   Diff
	opts        *options
	strategy    patchStrategy
	path        Path
}

func newBaseDiffProcessor(path Path, opts *options, strategy patchStrategy) *baseDiffProcessor {
	return &baseDiffProcessor{
		finalDiff: Diff{}, // Initialize to empty slice, not nil
		opts:      opts,
		strategy:  strategy,
		path:      path,
	}
}

// ============================================================================
// SIMPLE DIFF PROCESSOR (for primitive types)
// ============================================================================

// simpleDiffProcessor handles diff processing for simple types (bool, string, number, null, void)
type simpleDiffProcessor struct {
	*baseDiffProcessor
}

func newSimpleDiffProcessor(path Path, opts *options, strategy patchStrategy) *simpleDiffProcessor {
	return &simpleDiffProcessor{
		baseDiffProcessor: newBaseDiffProcessor(path, opts, strategy),
	}
}

func (p *simpleDiffProcessor) ProcessEvents(events []diffEvent) Diff {
	for _, event := range events {
		p.processEvent(event)
	}

	return p.finalDiff
}

func (p *simpleDiffProcessor) processEvent(event diffEvent) {
	switch e := event.(type) {
	case simpleReplaceEvent:
		p.processSimpleReplaceEvent(e)
	}
}

func (p *simpleDiffProcessor) processSimpleReplaceEvent(event simpleReplaceEvent) {
	var e DiffElement
	switch p.strategy {
	case mergePatchStrategy:
		e = DiffElement{
			Metadata: Metadata{
				Merge: true,
			},
			Path: p.path.clone(),
			Add:  []JsonNode{event.NewValue},
		}
	default:
		e = DiffElement{
			Path:   p.path.clone(),
			Remove: []JsonNode{event.OldValue},
			Add:    []JsonNode{event.NewValue},
		}
	}

	p.finalDiff = append(p.finalDiff, e)
}

// generateSimpleEvents creates events for simple type differences
func generateSimpleEvents(a, b JsonNode, opts *options) []diffEvent {
	if !opts.diffingOn {
		return []diffEvent{} // No events when diffing is off
	}
	if a.equals(b, opts) {
		return []diffEvent{}
	}
	return []diffEvent{simpleReplaceEvent{OldValue: a, NewValue: b}}
}
