package app

import (
	"reflect"
	"testing"
)

func TestTmuxLayoutJSONParsesTreeAndIsStable(t *testing.T) {
	raw := `{"V":2,"L":{"t":"h","w":100,"h":30,"c":[` +
		`{"t":"p","I":"%0","w":40,"h":30},` +
		`{"t":"v","w":60,"h":30,"c":[` +
		`{"t":"p","I":"%1","w":60,"h":10},` +
		`{"t":"p","I":"%2","w":60,"h":20}]}]}}`
	layout := tmuxLayoutToLayout(raw, "@1")
	if layout == nil {
		t.Fatal("layout did not parse")
	}
	if got, want := layout.paneIDs(), []string{"%0", "%1", "%2"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("pane order = %v, want %v", got, want)
	}
	if layout.axis != axisHorizontal || layout.ratio != 0.4 {
		t.Fatalf("root = axis %s ratio %v", layout.axis, layout.ratio)
	}
	second := layout.second
	if second == nil || second.axis != axisVertical || second.ratio != 10.0/30.0 {
		t.Fatalf("second = %+v", second)
	}
	again := tmuxLayoutToLayout(raw, "@1")
	if !layoutTreesEqual(layout, again) {
		t.Fatalf("reparse changed layout:\n%+v\n%+v", layout, again)
	}
	if layout.splitID == "" || second.splitID == "" || layout.splitID == second.splitID {
		t.Fatalf("split ids = %q / %q", layout.splitID, second.splitID)
	}
}

func layoutTreesEqual(a, b *layoutNode) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.leaf != b.leaf || a.paneID != b.paneID || a.splitID != b.splitID ||
		a.axis != b.axis || a.ratio != b.ratio {
		return false
	}
	return layoutTreesEqual(a.first, b.first) && layoutTreesEqual(a.second, b.second)
}

func TestTmuxLegacyLayoutParsesCellsAndContainers(t *testing.T) {
	leaf := tmuxLayoutToLayout("b25d,80x24,0,0,0", "@1")
	if leaf == nil || !leaf.leaf || leaf.paneID != "%0" {
		t.Fatalf("legacy leaf = %+v", leaf)
	}
	row := tmuxLayoutToLayout("1234,80x24,0,0{40x24,0,0,0,40x24,40,0,1}", "@1")
	if row == nil || row.leaf || row.axis != axisHorizontal || row.ratio != 0.5 {
		t.Fatalf("legacy row = %+v", row)
	}
	if got, want := row.paneIDs(), []string{"%0", "%1"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("legacy row panes = %v, want %v", got, want)
	}
	stack := tmuxLayoutToLayout("9999,80x24,0,0[80x10,0,0,0,80x13,0,11,1]", "@1")
	if stack == nil || stack.axis != axisVertical || len(stack.paneIDs()) != 2 {
		t.Fatalf("legacy stack = %+v", stack)
	}
	if stack.ratio != 10.0/23.0 {
		t.Fatalf("legacy stack ratio = %v", stack.ratio)
	}
	// A three-pane row folds into nested binary splits preserving ratios.
	wide := tmuxLayoutToLayout("abcd,120x24,0,0{40x24,0,0,0,40x24,41,0,1,40x24,82,0,2}", "@2")
	if wide == nil || len(wide.paneIDs()) != 3 || wide.ratio != 1.0/3.0 {
		t.Fatalf("legacy three-pane = %+v", wide)
	}
	if wide.second == nil || wide.second.leaf || wide.second.ratio != 0.5 {
		t.Fatalf("legacy three-pane second = %+v", wide.second)
	}
	if again := tmuxLayoutToLayout("abcd,120x24,0,0{40x24,0,0,0,40x24,41,0,1,40x24,82,0,2}", "@2"); !layoutTreesEqual(wide, again) {
		t.Fatalf("legacy reparse changed layout")
	}
	if tmuxLayoutToLayout("not-a-layout", "@1") != nil {
		t.Fatal("malformed legacy layout parsed")
	}
	if tmuxLayoutToLayout(`{"V":2,"L":{"t":"p"}}`, "@1") != nil {
		t.Fatal("leaf without pane id parsed")
	}
}

func TestTmuxSplitRegionTracksNestedExtents(t *testing.T) {
	raw := `{"V":2,"L":{"t":"h","w":100,"h":30,"c":[` +
		`{"t":"p","I":"%0","w":40,"h":30},` +
		`{"t":"v","w":60,"h":30,"c":[` +
		`{"t":"p","I":"%1","w":60,"h":10},` +
		`{"t":"p","I":"%2","w":60,"h":20}]}]}}`
	layout := tmuxLayoutToLayout(raw, "@1")
	if layout == nil || layout.second == nil {
		t.Fatal("layout missing nested split")
	}
	// Root horizontal split has width 100: divider at 40, second side 59.
	start, extent, ok := tmuxSplitRegion(layout, layout.second.splitID, 0, 100, true)
	if !ok || start != 41 || extent != 59 {
		t.Fatalf("nested horizontal region = (%d,%d,%v), want (41,59,true)", start, extent, ok)
	}
	// Querying along the nested split's own axis sees the full parent width
	// because the root horizontal split does not constrain rows.
	start, extent, ok = tmuxSplitRegion(layout, layout.second.splitID, 0, 100, false)
	if !ok || start != 0 || extent != 100 {
		t.Fatalf("nested vertical region = (%d,%d,%v), want (0,100,true)", start, extent, ok)
	}
	// The outer split owns the complete client extent.
	start, extent, ok = tmuxSplitRegion(layout, layout.splitID, 0, 100, true)
	if !ok || start != 0 || extent != 100 {
		t.Fatalf("root region = (%d,%d,%v), want (0,100,true)", start, extent, ok)
	}
}
