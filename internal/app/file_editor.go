package app

import (
	"fmt"
	"path"
	"strconv"
	"strings"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
	"src.solsynth.dev/islandui/iuf/ui/editor"
)

// editorDefaultFontSize is the editor's base font size in DIPs; zoom scales
// around it, as Flutter's 10–24 clamp around 13.
const (
	editorDefaultFontSize = 13.0
	editorMinFontSize     = 10.0
	editorMaxFontSize     = 24.0
)

// fileEditorMode is how the editor presents a dual-mode file: viewSegment's
// values 0 (code), 1 (split) and 2 (preview).
const (
	editorViewCode    = 0
	editorViewSplit   = 1
	editorViewPreview = 2
)

// initEditorBuffer binds ed's code editor to text, creating the buffer and
// state on first use and replacing the text (without history) on reloads.
func initEditorBuffer(ed *fileEditor, text string) {
	if ed.buf == nil {
		ed.buf = editor.NewBuffer(text)
		ed.st = &editor.State{Buffer: ed.buf}
		ed.bufText = text
		return
	}
	ed.buf.Reset(text)
	ed.bufText = text
}

// ensureEditorBuffer makes sure the buffer exists, for renders and program
// edits before the load completes.
func (ed *fileEditor) ensureEditorBuffer() {
	if ed.buf == nil {
		initEditorBuffer(ed, ed.content.Peek())
	}
	if ed.buf != nil {
		ed.buf.SetLanguage(editor.LanguageFor(path.Base(ed.name)))
	}
}

// editorSyncEffects keeps the app-facing content signal and the editor's
// buffer in step: typing in the editor updates the signal (driving the dirty
// flag and status bar), and program writes to the signal (a reload, an
// external sync, a test) replace the buffer's text.
func editorSyncEffects(ed *fileEditor) {
	// Buffer edits → content signal.
	ui.Effect(func() {
		if ed.buf == nil {
			return
		}
		_ = ed.buf.Version()
		text := ed.buf.String()
		if text == ed.bufText {
			return
		}
		ed.bufText = text
		ed.content.Set(text)
	})
	// Program writes to the content signal → buffer.
	ui.Effect(func() {
		text := ed.content.Get()
		if ed.buf == nil {
			if text == "" {
				return
			}
			initEditorBuffer(ed, text)
			return
		}
		if text == ed.bufText {
			return
		}
		ed.bufText = text
		ed.buf.Reset(text)
	})
}

// editorLanguageName names the buffer's language for the status bar.
func editorLanguageName(name string) string {
	if lang := editor.LanguageFor(path.Base(name)); lang != nil && lang.Name != "" {
		return strings.ToUpper(lang.Name)
	}
	return fileEditorLanguage(name)
}

// fileEditorCanvas renders the editing surface for one open file: the code
// editor for text kinds, the preview (or split) surfaces for Markdown, CSV,
// SVG, images and binaries.
func (a *App) fileEditorCanvas(ed *fileEditor) {
	p := a.colors
	ed.ensureEditorBuffer()
	editorSyncEffects(ed)

	kind := ed.viewKind()
	ui.Dynamic(func() {
		mode := ed.viewSegment.Get()
		if mode == editorViewPreview && kind == fileViewCode {
			mode = editorViewCode
		}
		if kind == fileViewBinary || kind == fileViewImage {
			a.filePreviewView(ed, kind)
			return
		}
		switch mode {
		case editorViewPreview:
			a.filePreviewOnly(ed, kind)
		case editorViewSplit:
			// Editor beside the live preview.
			split := ui.SplitVerticalPercent(ed.splitRatio, func() {
				a.fileEditorCodeCanvas(ed)
			}, func() {
				ui.Column().Style(s.Of(
					s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
					s.Background(p.ContainerLowest),
				)).Children(func() {
					a.filePreviewOnly(ed, kind)
				})
			})
			split.Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0)))
		default:
			a.fileEditorCodeCanvas(ed)
		}
	})
}

// fileEditorCodeCanvas mounts the code editor itself, plus the outline
// sidebar while open.
func (a *App) fileEditorCodeCanvas(ed *fileEditor) {
	p := a.colors
	ui.Dynamic(func() {
		showOutline := ed.showOutline.Get() && len(extractDocumentOutline(ed.content.Peek(), ed.name)) > 0
		if !showOutline {
			a.fileEditorSurface(ed)
			return
		}
		ui.Row().Style(s.Of(
			s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
		)).Children(func() {
			ui.Column().Style(s.Of(
				s.Width(220), s.NoShrink(true), s.Height(s.Fill),
				s.Background(p.ContainerLow), s.Padding(8, 0),
				s.BorderWidth(0, 1, 0, 0), s.BorderColor(p.OutlineVariant.Alpha(0.25)),
			)).Children(func() {
				ui.Text("Outline").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(11.5), s.FontWeight(s.Semibold),
					s.TextColor(p.OnSurfaceVariant), s.Padding(8, 12, 4, 12),
				))
				iui.ScrollView(iui.ScrollOptions{Color: p.ContainerLow}, func() {
					for _, item := range extractDocumentOutline(ed.content.Peek(), ed.name) {
						it := item
						indent := float32(12 + 14*it.Depth)
						btn := ui.ButtonBase().Label(it.Label).Tooltip(it.Label).Style(s.Of(
							s.Width(s.Fill), s.Height(26), s.Padding(0, 0, 0, indent),
							s.Gap(6), s.Align(s.Center), s.Justify(s.Start),
							s.Background(s.Transparent),
							s.Hover(s.Background(p.ContainerHigh)),
						))
						btn.OnClick(func() {
							if ed.st != nil {
								ed.st.GoTo(editor.Pos{Line: it.Line, Col: 0})
							}
						})
						btn.Children(func() {
							if it.Detail != "" {
								ui.Text(it.Detail).Style(s.Of(
									s.Font(uiFontMono), s.FontSize(10),
									s.TextColor(p.Outline), s.NoWrap(true),
								))
							}
							ui.Text(it.Label).Style(s.Of(
								s.Font(uiFontSans), s.FontSize(12),
								s.TextColor(p.OnSurface), s.NoWrap(true), s.Overflow(s.Clip),
							))
						})
					}
				})
			})
			ui.Box().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Height(s.Fill))).Children(func() {
				a.fileEditorSurface(ed)
			})
		})
	})
}

// fileEditorSurface mounts the code editor state with the editor's zoomed
// font, wrap and line-number options applied.
func (a *App) fileEditorSurface(ed *fileEditor) {
	ed.ensureEditorBuffer()
	st := ed.st
	ui.Effect(func() {
		fontSize := ed.fontSize.Get()
		wrap := ed.wordWrap.Get()
		numbers := ed.lineNumbers.Get()
		ui.Untrack(func() struct{} {
			st.Font.Size = fontSize
			st.SoftWrap = wrap
			if numbers {
				st.LineNumbers = editor.LineNumbersOn
			} else {
				st.LineNumbers = editor.LineNumbersOff
			}
			st.Refresh()
			return struct{}{}
		})
	})
	editor.View(st).Style(s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
	)).Focus()
}

// filePreviewOnly renders the document preview (Markdown, CSV, SVG) for the
// buffer's current text.
func (a *App) filePreviewOnly(ed *fileEditor, kind fileViewKind) {
	p := a.colors
	iui.ScrollView(iui.ScrollOptions{Color: p.ContainerLowest}, func() {
		ui.Dynamic(func() {
			text := ed.content.Get()
			switch kind {
			case fileViewMarkdown:
				ui.Box().Style(s.Of(s.Width(s.Fill), s.Padding(16, 20))).Children(func() {
					iui.MarkdownContent(text)
				})
			case fileViewSVG:
				a.fileSVGPreview(ed, text)
			case fileViewCSV:
				a.fileCSVPreview(ed.name, text)
			default:
				ui.Box().Style(s.Of(s.Width(s.Fill), s.Padding(16, 20))).Children(func() {
					ui.Text(text).Style(s.Of(
						s.Font(uiFontMono), s.FontSize(ed.fontSize.Get()),
						s.TextColor(p.OnSurface),
					))
				})
			}
		})
	})
}

// filePreviewView renders bytes-backed previews: images at a zoom, binaries
// as a read-only hex dump.
func (a *App) filePreviewView(ed *fileEditor, kind fileViewKind) {
	p := a.colors
	ui.Dynamic(func() {
		if ed.previewBytesCache == nil && ed.loading.Peek() {
			ui.Row().Style(s.Of(
				s.Width(s.Fill), s.Padding(32, 16),
				s.Gap(8), s.Align(s.Center), s.Justify(s.Center),
			)).Children(func() {
				a.filesSpinner(16)
				ui.Text("Loading file…").Style(s.FontSize(12.5), s.TextColor(p.OnSurfaceVariant))
			})
			return
		}
		bytes, err := ed.previewBytes()
		if err != nil {
			ui.Box().Style(s.Of(s.Width(s.Fill), s.Padding(24, 16))).Children(func() {
				iui.Note(iui.ToneDanger, filesError(err))
			})
			return
		}
		if kind == fileViewImage {
			bitmap, decErr := ui.DecodeBitmap(bytes)
			if decErr != nil {
				ui.Box().Style(s.Of(s.Width(s.Fill), s.Padding(24, 16))).Children(func() {
					iui.Note(iui.ToneDanger, "This image could not be decoded: "+decErr.Error())
				})
				return
			}
			zoom := ed.previewZoom.Get()
			w, h := bitmap.Size()
			ui.Column().Style(s.Of(
				s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(12),
			)).Children(func() {
				ui.Image(bitmap).Style(s.Of(
					s.Width(float32(w)*zoom), s.Height(float32(h)*zoom),
					s.MaxWidth(s.Fill), s.MaxHeight(s.Fill),
				))
				ui.Text(fmt.Sprintf("%d × %d · %.1f×", w, h, zoom)).Style(s.Of(
					s.Font(uiFontMono), s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant),
				))
			})
			return
		}
		// Binary hex inspector over the first fileMaxHexBytes bytes.
		lines := formatHexDump(bytes, fileMaxHexBytes)
		iui.ScrollView(iui.ScrollOptions{Color: p.ContainerLowest}, func() {
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(12, 16), s.Gap(0))).Children(func() {
				ui.Text(fmt.Sprintf("Showing the first %s of %s.", formatFileSize(int64(min(len(lines)*16, len(bytes)))), formatFileSize(int64(len(bytes))))).Style(s.Of(
					s.Font(uiFontSans), s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant),
					s.Padding(0, 0, 8, 0),
				))
				var b strings.Builder
				for _, line := range lines {
					b.WriteString(line.Offset)
					b.WriteString("  ")
					b.WriteString(line.Hex)
					b.WriteString("  ")
					b.WriteString(line.ASCII)
					b.WriteByte('\n')
				}
				ui.Text(b.String()).Style(s.Of(
					s.Font(uiFontMono), s.FontSize(12), s.TextColor(p.OnSurface),
					s.NoWrap(true),
				))
			})
		})
	})
}

// fileSVGPreview renders an SVG document in its own colors.
func (a *App) fileSVGPreview(ed *fileEditor, text string) {
	svg, err := ui.ParseSVG([]byte(text))
	if err != nil {
		ui.Box().Style(s.Of(s.Width(s.Fill), s.Padding(24, 16))).Children(func() {
			iui.Note(iui.ToneDanger, "This SVG could not be parsed: "+err.Error())
		})
		return
	}
	w, h := svg.Size()
	zoom := ed.previewZoom.Get()
	ui.Image(svg).Style(s.Of(
		s.Width(w*zoom), s.Height(h*zoom),
		s.MaxWidth(s.Fill), s.MaxHeight(s.Fill),
	))
}

// fileCSVPreview renders a delimited table over the first rows of the text.
func (a *App) fileCSVPreview(name, text string) {
	p := a.colors
	delimiter := ','
	if strings.HasSuffix(strings.ToLower(name), ".tsv") {
		delimiter = '\t'
	}
	rows := parseDelimitedTable(text, delimiter, 500)
	if len(rows) == 0 {
		ui.Box().Style(s.Of(s.Width(s.Fill), s.Padding(24, 16))).Children(func() {
			ui.Text("This table is empty.").Style(
				s.FontSize(12.5), s.TextColor(p.OnSurfaceVariant),
			)
		})
		return
	}
	columns := len(rows[0])
	iui.ScrollView(iui.ScrollOptions{Color: p.ContainerLowest}, func() {
		ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(8, 16))).Children(func() {
			for ri, row := range rows {
				r := row
				first := ri == 0
				ui.Row().Style(s.Of(
					s.Width(s.Fill), s.Height(30), s.Gap(12), s.Align(s.Center),
					s.Padding(0, 8),
					s.Dynamic(func() s.Attr {
						if first {
							return s.Background(p.ContainerHigh.Alpha(0.6))
						}
						return s.Attr{}
					}),
				)).Children(func() {
					for ci := range columns {
						cell := ""
						if ci < len(r) {
							cell = r[ci]
						}
						ui.Box().Style(s.Of(s.Width(160), s.NoShrink(true))).Children(func() {
							ui.Text(cell).Style(s.Of(
								s.Font(uiFontSans), s.FontSize(12),
								s.TextColor(p.OnSurface),
								s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
							))
						})
					}
				})
			}
			if len(rows) >= 500 {
				ui.Text("Showing the first 500 rows.").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(11.5),
					s.TextColor(p.OnSurfaceVariant), s.Padding(8, 8, 0, 8),
				))
			}
		})
	})
}

// --- editor toolbar actions ---

// fileEditorToggleFind opens the editor's find bar (with replace when
// withReplace), as Cmd+F and Cmd+Alt+F do.
func (a *App) fileEditorToggleFind(ed *fileEditor, withReplace bool) {
	if ed == nil || ed.st == nil {
		return
	}
	cmd := editor.Find
	if withReplace {
		cmd = editor.FindReplace
	}
	ed.st.Run(cmd)
}

// fileEditorGoToLine opens the editor's go-to-line bar.
func (a *App) fileEditorGoToLine(ed *fileEditor) {
	if ed == nil || ed.st == nil {
		return
	}
	ed.st.Run(editor.GoToLine)
}

// fileEditorZoomIn, Out and Reset scale the editor font within the clamp.
func (a *App) fileEditorZoomIn(ed *fileEditor)  { a.fileEditorZoom(ed, +1) }
func (a *App) fileEditorZoomOut(ed *fileEditor) { a.fileEditorZoom(ed, -1) }

func (a *App) fileEditorZoomReset(ed *fileEditor) {
	if ed != nil {
		ed.fontSize.Set(editorDefaultFontSize)
	}
}

func (a *App) fileEditorZoom(ed *fileEditor, step int) {
	if ed == nil {
		return
	}
	next := ed.fontSize.Peek() + float32(step)
	if next < editorMinFontSize {
		next = editorMinFontSize
	}
	if next > editorMaxFontSize {
		next = editorMaxFontSize
	}
	ed.fontSize.Set(next)
}

// fileEditorFormat formats JSON/YAML/TOML documents in place, reporting the
// outcome in the editor's status message.
func (a *App) fileEditorFormat(ed *fileEditor) {
	if ed == nil || ed.loading.Peek() || ed.saving.Peek() {
		return
	}
	kind := structuredKindForFileName(ed.name)
	if kind == "" {
		ed.errorMsg.Set("Formatting supports JSON, YAML and TOML files.")
		return
	}
	formatted, err := formatStructuredDocument(ed.content.Peek(), kind)
	if err != nil {
		ed.errorMsg.Set("Formatting failed: " + err.Error())
		return
	}
	if formatted == ed.content.Peek() {
		ed.errorMsg.Set("")
		ed.saveStatus.Set("Already formatted")
		return
	}
	ed.content.Set(formatted)
	ed.syncDirty()
	ed.errorMsg.Set("")
	ed.saveStatus.Set("Formatted")
}

// fileEditorLint validates JSON/YAML/TOML documents, reporting the issues in
// the editor's error note.
func (a *App) fileEditorLint(ed *fileEditor) {
	if ed == nil {
		return
	}
	kind := structuredKindForFileName(ed.name)
	if kind == "" {
		ed.errorMsg.Set("Linting supports JSON, YAML and TOML files.")
		return
	}
	issues := lintStructuredDocument(ed.content.Peek(), kind)
	if len(issues) == 0 {
		ed.errorMsg.Set("")
		ed.saveStatus.Set("No issues found")
		return
	}
	parts := make([]string, len(issues))
	for i, issue := range issues {
		parts[i] = fmt.Sprintf("Line %d: %s", issue.Line+1, issue.Message)
	}
	ed.errorMsg.Set(strings.Join(parts, " · "))
}

// editorStatusMeta renders the editor status bar's right side: lines, bytes,
// line ending, language and cursor.
func editorStatusMeta(ed *fileEditor) string {
	text := ed.content.Peek()
	lines := strings.Count(text, "\n") + 1
	eol := "LF"
	if strings.Contains(text, "\r\n") {
		eol = "CRLF"
	}
	meta := fmt.Sprintf("%d L · %d B · %s · %s", lines, len(text), eol, editorLanguageName(ed.name))
	if ed.st != nil && ed.buf != nil {
		pos := ed.st.CursorPos()
		meta += fmt.Sprintf(" · Ln %d, Col %d", pos.Line+1, pos.Col+1)
	}
	return meta
}

// fileEditorFindStatus reports the find bar's match count for the status bar.
func fileEditorFindStatus(ed *fileEditor) string {
	if ed == nil || ed.st == nil {
		return ""
	}
	count, current := ed.st.FindMatches()
	if count == 0 {
		return ""
	}
	return " · match " + strconv.Itoa(current+1) + " of " + strconv.Itoa(count)
}

// fileEditorModeIsDual reports whether a file has a preview mode beside the
// code editor.
func fileEditorModeIsDual(kind fileViewKind) bool {
	return kind == fileViewMarkdown || kind == fileViewSVG || kind == fileViewCSV
}
