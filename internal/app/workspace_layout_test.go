package app

import (
	"reflect"
	"testing"
)

func TestSplitPaneLayout(t *testing.T) {
	result := splitPane(layoutLeaf("a"), "a", "b", axisHorizontal, "s1", 0.5)
	if !result.isSplit() || result.axis != axisHorizontal || result.ratio != 0.5 {
		t.Fatalf("split = %+v", result)
	}
	if result.first.paneID != "a" || result.second.paneID != "b" {
		t.Fatalf("children = %+v %+v", result.first, result.second)
	}
	if got := result.paneIDs(); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("paneIds = %v", got)
	}

	root := layoutSplit("s1", axisHorizontal, 0.5, layoutLeaf("a"), layoutLeaf("b"))
	nested := splitPane(root, "b", "c", axisVertical, "s2", 0.5)
	if nested.first.paneID != "a" {
		t.Fatalf("first = %+v", nested.first)
	}
	n := nested.second
	if !n.isSplit() || n.axis != axisVertical || n.first.paneID != "b" || n.second.paneID != "c" {
		t.Fatalf("nested = %+v", n)
	}

	unchanged := splitPane(layoutLeaf("a"), "x", "b", axisHorizontal, "s1", 0.5)
	if !unchanged.isLeaf() || unchanged.paneID != "a" {
		t.Fatalf("unmatched changed tree = %+v", unchanged)
	}
}

func TestApplySplitRatioLayout(t *testing.T) {
	root := layoutSplit("s1", axisHorizontal, 0.5, layoutLeaf("a"), layoutLeaf("b"))
	high := applySplitRatio(root, "s1", 0.9)
	if high.ratio != 0.85 {
		t.Fatalf("clamped high = %v", high.ratio)
	}
	low := applySplitRatio(root, "s1", 0.05)
	if low.ratio != 0.15 {
		t.Fatalf("clamped low = %v", low.ratio)
	}

	nested := layoutSplit("s1", axisHorizontal, 0.5,
		layoutLeaf("a"),
		layoutSplit("s2", axisVertical, 0.5, layoutLeaf("b"), layoutLeaf("c")))
	updated := applySplitRatio(nested, "s2", 0.3)
	if updated.second.ratio != 0.3 || updated.ratio != 0.5 {
		t.Fatalf("nested ratio = %v outer = %v", updated.second.ratio, updated.ratio)
	}
}

func TestRemovePaneFromLayout(t *testing.T) {
	root := layoutSplit("s1", axisHorizontal, 0.5, layoutLeaf("a"), layoutLeaf("b"))
	if got := removePaneFromLayout(root, "a"); !got.isLeaf() || got.paneID != "b" {
		t.Fatalf("remove a = %+v", got)
	}
	if got := removePaneFromLayout(root, "b"); !got.isLeaf() || got.paneID != "a" {
		t.Fatalf("remove b = %+v", got)
	}
	if got := removePaneFromLayout(layoutLeaf("a"), "a"); got != nil {
		t.Fatalf("last leaf = %+v", got)
	}
	nested := layoutSplit("s1", axisHorizontal, 0.5,
		layoutLeaf("a"),
		layoutSplit("s2", axisVertical, 0.5, layoutLeaf("b"), layoutLeaf("c")))
	afterB := removePaneFromLayout(nested, "b")
	if !afterB.isSplit() || afterB.first.paneID != "a" || afterB.second.paneID != "c" {
		t.Fatalf("collapsed nested = %+v", afterB)
	}
}

func TestSwapPaneSlotsLayout(t *testing.T) {
	root := layoutSplit("s1", axisHorizontal, 0.5, layoutLeaf("a"), layoutLeaf("b"))
	swapped := swapPaneSlots(root, "a", "b")
	if swapped.first.paneID != "b" || swapped.second.paneID != "a" {
		t.Fatalf("swapped = %+v", swapped)
	}
	if swapped.axis != axisHorizontal || swapped.ratio != 0.5 || swapped.splitID != "s1" {
		t.Fatalf("split changed = %+v", swapped)
	}
	if same := swapPaneSlots(root, "a", "a"); same != root {
		t.Fatalf("same pane should not change tree: %+v", same)
	}
	if missing := swapPaneSlots(root, "a", "z"); missing != root {
		t.Fatalf("missing pane should not change tree: %+v", missing)
	}
}

func TestFallbackPaneAfterRemoveLayout(t *testing.T) {
	root := layoutSplit("s1", axisHorizontal, 0.5, layoutLeaf("a"), layoutLeaf("b"))
	if got := fallbackPaneAfterRemove(root, "a", []string{"b", "c"}); got != "b" {
		t.Fatalf("sibling fallback = %q", got)
	}
	if got := fallbackPaneAfterRemove(nil, "a", []string{"b"}); got != "b" {
		t.Fatalf("empty layout fallback = %q", got)
	}
	if got := fallbackPaneAfterRemove(nil, "a", nil); got != "" {
		t.Fatalf("no remaining fallback = %q", got)
	}
}

func TestDetachAndAttachBesideLayout(t *testing.T) {
	root := layoutSplit("s1", axisHorizontal, 0.5,
		layoutLeaf("a"),
		layoutSplit("s2", axisVertical, 0.5, layoutLeaf("b"), layoutLeaf("c")))
	rest := detachPanes(root, map[string]bool{"b": true, "c": true})
	if rest == nil || !rest.isLeaf() || rest.paneID != "a" {
		t.Fatalf("rest = %+v", rest)
	}
	detached := detachPanes(root, map[string]bool{"a": true})
	if detached == nil || !detached.isSplit() || !reflect.DeepEqual(detached.paneIDs(), []string{"b", "c"}) {
		t.Fatalf("detached = %+v", detached)
	}
	attached := attachBeside(rest, detached, "s3", 0.65)
	if attached.axis != axisHorizontal || attached.ratio != 0.65 || len(attached.paneIDs()) != 3 {
		t.Fatalf("attached = %+v", attached)
	}
}
