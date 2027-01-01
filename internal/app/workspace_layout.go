package app

import (
	"encoding/json"
	"math"
)

// splitAxis is the axis a workspace split lays its two children along:
// horizontal puts them side by side (left, right), vertical stacks them
// (top, bottom).
type splitAxis string

const (
	axisHorizontal splitAxis = "horizontal"
	axisVertical   splitAxis = "vertical"
)

// layoutNode is the binary tree describing how one workspace tab arranges
// its panes on screen. A leaf references one pane id; a split carries the
// axis and the fraction of the room its first child gets.
type layoutNode struct {
	leaf   bool
	paneID string

	splitID string
	axis    splitAxis
	ratio   float64
	first   *layoutNode
	second  *layoutNode
}

func layoutLeaf(paneID string) *layoutNode {
	return &layoutNode{leaf: true, paneID: paneID}
}

func layoutSplit(id string, axis splitAxis, ratio float64, first, second *layoutNode) *layoutNode {
	return &layoutNode{
		splitID: id,
		axis:    axis,
		ratio:   clampSplitRatio(ratio),
		first:   first,
		second:  second,
	}
}

func (n *layoutNode) isLeaf() bool { return n != nil && n.leaf }

func (n *layoutNode) isSplit() bool { return n != nil && !n.leaf }

// paneIDs lists the pane ids in this subtree, in layout order.
func (n *layoutNode) paneIDs() []string {
	if n == nil {
		return nil
	}
	if n.leaf {
		if n.paneID == "" {
			return nil
		}
		return []string{n.paneID}
	}
	out := n.first.paneIDs()
	out = append(out, n.second.paneIDs()...)
	return out
}

func (n *layoutNode) containsPane(paneID string) bool {
	if n == nil {
		return false
	}
	if n.leaf {
		return n.paneID == paneID
	}
	return n.first.containsPane(paneID) || n.second.containsPane(paneID)
}

// clampSplitRatio keeps neither side of a split from collapsing.
func clampSplitRatio(ratio float64) float64 {
	const minRatio, maxRatio = 0.15, 0.85
	if math.IsNaN(ratio) {
		return 0.5
	}
	if ratio < minRatio {
		return minRatio
	}
	if ratio > maxRatio {
		return maxRatio
	}
	return ratio
}

// splitPane replaces the leaf for focusedPaneID with a split of that leaf
// and a new leaf for newPaneID. The tree is returned unchanged when the
// focused leaf is not found.
func splitPane(layout *layoutNode, focusedPaneID, newPaneID string, axis splitAxis, splitID string, ratio float64) *layoutNode {
	if layout == nil {
		return nil
	}
	if layout.leaf {
		if layout.paneID != focusedPaneID {
			return layout
		}
		return &layoutNode{
			splitID: splitID,
			axis:    axis,
			ratio:   clampSplitRatio(ratio),
			first:   layoutLeaf(layout.paneID),
			second:  layoutLeaf(newPaneID),
		}
	}
	return &layoutNode{
		splitID: layout.splitID,
		axis:    layout.axis,
		ratio:   layout.ratio,
		first:   splitPane(layout.first, focusedPaneID, newPaneID, axis, splitID, ratio),
		second:  splitPane(layout.second, focusedPaneID, newPaneID, axis, splitID, ratio),
	}
}

// applySplitRatio sets the ratio of the split node with splitID, clamped.
func applySplitRatio(layout *layoutNode, splitID string, ratio float64) *layoutNode {
	if layout == nil || layout.leaf {
		return layout
	}
	clamped := clampSplitRatio(ratio)
	if layout.splitID == splitID {
		return &layoutNode{
			splitID: layout.splitID,
			axis:    layout.axis,
			ratio:   clamped,
			first:   layout.first,
			second:  layout.second,
		}
	}
	return &layoutNode{
		splitID: layout.splitID,
		axis:    layout.axis,
		ratio:   layout.ratio,
		first:   applySplitRatio(layout.first, splitID, clamped),
		second:  applySplitRatio(layout.second, splitID, clamped),
	}
}

// layoutSplitRatio finds the ratio of the split node with splitID.
func layoutSplitRatio(layout *layoutNode, splitID string) (float64, bool) {
	if layout == nil || layout.leaf {
		return 0, false
	}
	if layout.splitID == splitID {
		return layout.ratio, true
	}
	if ratio, ok := layoutSplitRatio(layout.first, splitID); ok {
		return ratio, true
	}
	return layoutSplitRatio(layout.second, splitID)
}

// removePaneFromLayout removes paneID from the tree, collapsing splits that
// lose a child. It returns nil when the tree becomes empty.
func removePaneFromLayout(layout *layoutNode, paneID string) *layoutNode {
	if layout == nil {
		return nil
	}
	if layout.leaf {
		if layout.paneID == paneID {
			return nil
		}
		return layout
	}
	first := removePaneFromLayout(layout.first, paneID)
	second := removePaneFromLayout(layout.second, paneID)
	if first == nil {
		return second
	}
	if second == nil {
		return first
	}
	return &layoutNode{
		splitID: layout.splitID,
		axis:    layout.axis,
		ratio:   layout.ratio,
		first:   first,
		second:  second,
	}
}

// swapPaneSlots exchanges where two panes sit in the tree. A pane keeps its
// id, content and state; only the leaves move. A swap naming a pane that is
// not in the tree leaves the tree as it is.
func swapPaneSlots(layout *layoutNode, firstPaneID, secondPaneID string) *layoutNode {
	if layout == nil || firstPaneID == secondPaneID {
		return layout
	}
	if !layout.containsPane(firstPaneID) || !layout.containsPane(secondPaneID) {
		return layout
	}
	return swapLayoutSlots(layout, firstPaneID, secondPaneID)
}

func swapLayoutSlots(layout *layoutNode, firstPaneID, secondPaneID string) *layoutNode {
	if layout == nil {
		return nil
	}
	if layout.leaf {
		switch layout.paneID {
		case firstPaneID:
			return layoutLeaf(secondPaneID)
		case secondPaneID:
			return layoutLeaf(firstPaneID)
		default:
			return layout
		}
	}
	first := swapLayoutSlots(layout.first, firstPaneID, secondPaneID)
	second := swapLayoutSlots(layout.second, firstPaneID, secondPaneID)
	if first == layout.first && second == layout.second {
		return layout
	}
	return &layoutNode{
		splitID: layout.splitID,
		axis:    layout.axis,
		ratio:   layout.ratio,
		first:   first,
		second:  second,
	}
}

// fallbackPaneAfterRemove chooses the pane to focus after removedPaneID is
// closed: its sibling when the tree has one, else the next remaining pane.
// An empty result means nothing is left to focus.
func fallbackPaneAfterRemove(before *layoutNode, removedPaneID string, remainingPaneIDs []string) string {
	if len(remainingPaneIDs) == 0 {
		return ""
	}
	if before == nil {
		return remainingPaneIDs[0]
	}
	if sibling := siblingPaneOf(before, removedPaneID); sibling != "" {
		for _, id := range remainingPaneIDs {
			if id == sibling {
				return sibling
			}
		}
	}
	for _, id := range before.paneIDs() {
		if id == removedPaneID {
			continue
		}
		for _, rem := range remainingPaneIDs {
			if rem == id {
				return id
			}
		}
	}
	return remainingPaneIDs[0]
}

func siblingPaneOf(layout *layoutNode, paneID string) string {
	if layout == nil || layout.leaf {
		return ""
	}
	if layout.first != nil && layout.first.leaf && layout.first.paneID == paneID {
		if ids := layout.second.paneIDs(); len(ids) > 0 {
			return ids[0]
		}
	}
	if layout.second != nil && layout.second.leaf && layout.second.paneID == paneID {
		if ids := layout.first.paneIDs(); len(ids) > 0 {
			return ids[0]
		}
	}
	if sibling := siblingPaneOf(layout.first, paneID); sibling != "" {
		return sibling
	}
	return siblingPaneOf(layout.second, paneID)
}

// detachPanes cuts the named panes out of layout, collapsing splits that
// lose a child. It returns nil when only cut panes were left.
func detachPanes(layout *layoutNode, paneIDs map[string]bool) *layoutNode {
	if layout == nil {
		return nil
	}
	if layout.leaf {
		if paneIDs[layout.paneID] {
			return nil
		}
		return layout
	}
	first := detachPanes(layout.first, paneIDs)
	second := detachPanes(layout.second, paneIDs)
	if first == nil {
		return second
	}
	if second == nil {
		return first
	}
	return &layoutNode{
		splitID: layout.splitID,
		axis:    layout.axis,
		ratio:   layout.ratio,
		first:   first,
		second:  second,
	}
}

// attachBeside puts detached beside base on the right at ratio.
func attachBeside(base, detached *layoutNode, splitID string, ratio float64) *layoutNode {
	return &layoutNode{
		splitID: splitID,
		axis:    axisHorizontal,
		ratio:   clampSplitRatio(ratio),
		first:   base,
		second:  detached,
	}
}

// layoutJSON is the serialized shape of a layout tree. Leaf nodes carry a
// pane id; split nodes carry an axis, ratio, id and both children.
type layoutJSON struct {
	Type   string      `json:"type"`
	PaneID string      `json:"paneId,omitempty"`
	ID     string      `json:"id,omitempty"`
	Axis   string      `json:"axis,omitempty"`
	Ratio  float64     `json:"ratio,omitempty"`
	First  *layoutJSON `json:"first,omitempty"`
	Second *layoutJSON `json:"second,omitempty"`
}

func layoutToJSON(layout *layoutNode) *layoutJSON {
	if layout == nil {
		return nil
	}
	if layout.leaf {
		return &layoutJSON{Type: "leaf", PaneID: layout.paneID}
	}
	return &layoutJSON{
		Type:   "split",
		ID:     layout.splitID,
		Axis:   string(layout.axis),
		Ratio:  layout.ratio,
		First:  layoutToJSON(layout.first),
		Second: layoutToJSON(layout.second),
	}
}

func layoutFromJSON(raw *layoutJSON) *layoutNode {
	if raw == nil {
		return nil
	}
	switch raw.Type {
	case "leaf":
		if raw.PaneID == "" {
			return nil
		}
		return layoutLeaf(raw.PaneID)
	case "split":
		if raw.ID == "" || raw.First == nil || raw.Second == nil {
			return nil
		}
		axis := splitAxis(raw.Axis)
		if axis != axisHorizontal && axis != axisVertical {
			return nil
		}
		first := layoutFromJSON(raw.First)
		second := layoutFromJSON(raw.Second)
		if first == nil || second == nil {
			return nil
		}
		ratio := raw.Ratio
		if ratio == 0 {
			ratio = 0.5
		}
		return layoutSplit(raw.ID, axis, ratio, first, second)
	default:
		return nil
	}
}

// layoutRawJSON unmarshals a raw layout object into the tree; a malformed
// payload returns nil.
func layoutRawJSON(raw json.RawMessage) *layoutNode {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var parsed layoutJSON
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil
	}
	return layoutFromJSON(&parsed)
}
