package app

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// tmuxLayoutToLayout parses a tmux layout (format 2 JSON or legacy format 1)
// into the workspace binary layout tree. Window ids in split ids are stable so
// re-parsing the same tmux layout yields the same tree.
func tmuxLayoutToLayout(layout, windowID string) *layoutNode {
	trimmed := strings.TrimSpace(layout)
	if trimmed == "" {
		return nil
	}
	if !strings.HasPrefix(trimmed, "{") {
		return tmuxLegacyLayoutToLayout(trimmed, windowID)
	}
	var doc struct {
		Version int             `json:"V"`
		Layout  *tmuxLayoutCell `json:"L"`
	}
	if err := json.Unmarshal([]byte(trimmed), &doc); err != nil || doc.Layout == nil {
		return nil
	}
	counter := 0
	nextID := func() string {
		id := fmt.Sprintf("tmux-%s-%d", windowID, counter)
		counter++
		return id
	}
	return convertTmuxLayoutCell(doc.Layout, nextID)
}

type tmuxLayoutCell struct {
	Type     string           `json:"t"`
	Width    float64          `json:"w"`
	Height   float64          `json:"h"`
	PaneID   string           `json:"I"`
	Children []tmuxLayoutCell `json:"c"`
}

func convertTmuxLayoutCell(cell *tmuxLayoutCell, nextID func() string) *layoutNode {
	if cell == nil {
		return nil
	}
	if cell.Type == "p" {
		if cell.PaneID == "" {
			return nil
		}
		return layoutLeaf(cell.PaneID)
	}
	if len(cell.Children) == 0 {
		return nil
	}
	if len(cell.Children) == 1 {
		return convertTmuxLayoutCell(&cell.Children[0], nextID)
	}
	axis := axisHorizontal
	if cell.Type == "v" {
		axis = axisVertical
	}
	return foldTmuxLayoutCells(cell.Children, axis, nextID)
}

func foldTmuxLayoutCells(cells []tmuxLayoutCell, axis splitAxis, nextID func() string) *layoutNode {
	if len(cells) == 1 {
		return convertTmuxLayoutCell(&cells[0], nextID)
	}
	extents := make([]float64, len(cells))
	var total float64
	for i := range cells {
		extents[i] = tmuxCellExtent(&cells[i], axis)
		if extents[i] < 0 {
			extents[i] = 0
		}
		total += extents[i]
	}
	first := extents[0]
	ratio := 1 / float64(len(cells))
	if total > 0 {
		ratio = first / total
	}
	restExtent := total - first
	if restExtent <= 0 {
		ratio = 0.5
	}
	firstNode := convertTmuxLayoutCell(&cells[0], nextID)
	var secondNode *layoutNode
	if len(cells) == 2 {
		secondNode = convertTmuxLayoutCell(&cells[1], nextID)
	} else {
		secondNode = foldTmuxLayoutCells(cells[1:], axis, nextID)
	}
	if firstNode == nil {
		return secondNode
	}
	if secondNode == nil {
		return firstNode
	}
	return &layoutNode{
		splitID: nextID(),
		axis:    axis,
		ratio:   clampSplitRatio(ratio),
		first:   firstNode,
		second:  secondNode,
	}
}

func tmuxCellExtent(cell *tmuxLayoutCell, axis splitAxis) float64 {
	if axis == axisHorizontal {
		if cell.Width > 0 {
			return cell.Width
		}
	} else if cell.Height > 0 {
		return cell.Height
	}
	var sum float64
	for i := range cell.Children {
		sum += tmuxCellExtent(&cell.Children[i], axis)
	}
	return sum
}

var tmuxLegacyCellPattern = regexp.MustCompile(`^(\d+)x(\d+),\d+,\d+(?:,(\d+))?`)

// tmuxLegacyLayoutToLayout parses tmux's format 1 layout string:
// four hex checksum digits, a comma, then nested cells such as
// 80x24,0,0,0 for a leaf or 80x24,0,0{40x24,0,0,0,40x24,40,0,1} for a row.
func tmuxLegacyLayoutToLayout(layout, windowID string) *layoutNode {
	comma := strings.IndexByte(layout, ',')
	if comma != 4 {
		return nil
	}
	body := layout[comma+1:]
	if body == "" {
		return nil
	}
	index := 0
	counter := 0
	nextID := func() string {
		id := fmt.Sprintf("tmux-%s-%d", windowID, counter)
		counter++
		return id
	}
	var read func() (*layoutNode, int, int, bool)
	read = func() (*layoutNode, int, int, bool) {
		if index >= len(body) {
			return nil, 0, 0, false
		}
		match := tmuxLegacyCellPattern.FindStringSubmatch(body[index:])
		if match == nil {
			return nil, 0, 0, false
		}
		width, errW := strconv.Atoi(match[1])
		height, errH := strconv.Atoi(match[2])
		if errW != nil || errH != nil {
			return nil, 0, 0, false
		}
		paneIndex := -1
		if match[3] != "" {
			paneIndex, _ = strconv.Atoi(match[3])
		}
		index += len(match[0])
		var opener byte
		if index < len(body) {
			opener = body[index]
		}
		if opener != '{' && opener != '[' {
			if paneIndex < 0 {
				return nil, 0, 0, false
			}
			return layoutLeaf(fmt.Sprintf("%%%d", paneIndex)), width, height, true
		}
		closer := byte('}')
		axis := axisHorizontal
		if opener == '[' {
			closer = ']'
			axis = axisVertical
		}
		index++
		type child struct {
			node          *layoutNode
			width, height int
		}
		var children []child
		for index < len(body) && body[index] != closer {
			node, w, h, ok := read()
			if !ok {
				return nil, 0, 0, false
			}
			children = append(children, child{node: node, width: w, height: h})
			if index < len(body) && body[index] == ',' {
				index++
			}
		}
		if index >= len(body) || len(children) == 0 {
			return nil, 0, 0, false
		}
		index++ // closer
		if len(children) == 1 {
			return children[0].node, width, height, true
		}
		// Fold left to right, matching tmux's n-ary container into nested
		// binary splits with each first side's share of the remaining extent.
		var fold func(items []child) *layoutNode
		fold = func(items []child) *layoutNode {
			if len(items) == 1 {
				return items[0].node
			}
			extents := make([]float64, len(items))
			var total float64
			for i, item := range items {
				if axis == axisHorizontal {
					extents[i] = float64(item.width)
				} else {
					extents[i] = float64(item.height)
				}
				total += extents[i]
			}
			ratio := 1 / float64(len(items))
			if total > 0 {
				ratio = extents[0] / total
			}
			first := items[0].node
			second := fold(items[1:])
			return &layoutNode{
				splitID: nextID(),
				axis:    axis,
				ratio:   clampSplitRatio(ratio),
				first:   first,
				second:  second,
			}
		}
		return fold(children), width, height, true
	}
	node, _, _, _ := read()
	return node
}
