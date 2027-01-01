package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"maidkit/internal/maidcafe"
	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// --- Runtime tab state ---

type runtimeTabState struct {
	loading      *ui.Signal[bool]
	error        *ui.Signal[string]
	snapshot     *ui.Signal[*maidcafe.RuntimeSnapshot]
	source       *ui.Signal[string]
	enabledKinds *ui.Signal[[]string]
	detectedOnly *ui.Signal[bool]
	pinnedNames  *ui.Signal[[]string]
	pinnedPIDs   *ui.Signal[[]int]

	addOpen  *ui.Signal[bool]
	addName  *ui.Signal[string]
	addError *ui.Signal[string]
	addBusy  *ui.Signal[bool]

	historyName    *ui.Signal[string]
	historyLoading *ui.Signal[bool]
	historyError   *ui.Signal[string]
	historySamples *ui.Signal[[]maidcafe.ProcessHistorySample]
}

func newRuntimeTabState() *runtimeTabState {
	enabled := append([]string(nil), maidcafe.RuntimeKinds...)
	return &runtimeTabState{
		loading:        ui.NewSignal(false),
		error:          ui.NewSignal(""),
		snapshot:       ui.NewSignal[*maidcafe.RuntimeSnapshot](nil),
		source:         ui.NewSignal(""),
		enabledKinds:   ui.NewSignalFunc(enabled, slices.Equal),
		detectedOnly:   ui.NewSignal(false),
		pinnedNames:    ui.NewSignalFunc([]string(nil), slices.Equal),
		pinnedPIDs:     ui.NewSignalFunc([]int(nil), slices.Equal),
		addOpen:        ui.NewSignal(false),
		addName:        ui.NewSignal(""),
		addError:       ui.NewSignal(""),
		addBusy:        ui.NewSignal(false),
		historyName:    ui.NewSignal(""),
		historyLoading: ui.NewSignal(false),
		historyError:   ui.NewSignal(""),
		historySamples: ui.NewSignalFunc[[]maidcafe.ProcessHistorySample](nil, nil),
	}
}

func runtimeStateFor(st *serverDetailState) *runtimeTabState {
	return st.extraFor("runtime", func() any { return newRuntimeTabState() }).(*runtimeTabState)
}

func runtimeKindLabel(kind string) string {
	switch kind {
	case "java":
		return "Java"
	case "dotnet":
		return ".NET"
	case "python":
		return "Python"
	case "node":
		return "Node.js"
	case "deno":
		return "Deno"
	case "go":
		return "Go"
	case "ruby":
		return "Ruby"
	case "php":
		return "PHP"
	default:
		return kind
	}
}

func runtimeKindEnabled(rs *runtimeTabState, kind string) bool {
	for _, allowed := range rs.enabledKinds.Peek() {
		if allowed == kind {
			return true
		}
	}
	return false
}

func toggleRuntimeKind(rs *runtimeTabState, kind string, enabled bool) {
	next := append([]string(nil), rs.enabledKinds.Peek()...)
	if enabled {
		if !slices.Contains(next, kind) {
			next = append(next, kind)
		}
	} else {
		next = slices.DeleteFunc(next, func(v string) bool { return v == kind })
	}
	rs.enabledKinds.Set(next)
}

func runtimePinnedName(rs *runtimeTabState, name string) bool {
	return slices.Contains(rs.pinnedNames.Peek(), name)
}

func toggleRuntimePinnedName(rs *runtimeTabState, name string, pinned bool) {
	next := append([]string(nil), rs.pinnedNames.Peek()...)
	if pinned {
		if !slices.Contains(next, name) {
			next = append(next, name)
		}
	} else {
		next = slices.DeleteFunc(next, func(v string) bool { return v == name })
	}
	rs.pinnedNames.Set(next)
}

func runtimePinnedPID(rs *runtimeTabState, pid int) bool {
	return slices.Contains(rs.pinnedPIDs.Peek(), pid)
}

func toggleRuntimePinnedPID(rs *runtimeTabState, pid int, pinned bool) {
	next := append([]int(nil), rs.pinnedPIDs.Peek()...)
	if pinned {
		if !slices.Contains(next, pid) {
			next = append(next, pid)
		}
	} else {
		next = slices.DeleteFunc(next, func(v int) bool { return v == pid })
	}
	rs.pinnedPIDs.Set(next)
}

// --- Runtime SSH collection ---

func (a *App) collectRuntimeMetricsOverSSH(ctx context.Context, srv model.Server, st *serverDetailState) (*maidcafe.RuntimeSnapshot, error) {
	const gnuCmd = `sh -c 'ps -eo pid=,user=,%cpu=,%mem=,rss=,nlwp=,comm=,args= --sort=-%cpu | head -n 300'`
	const bsdCmd = `sh -c 'ps -Ao pid=,user=,%cpu=,%mem=,rss=,comm=,args= -r | head -n 300'`
	tryRun := func(cmd string) (string, bool) {
		out, rc, err := a.detailRunCaptured(ctx, srv, st, cmd)
		if err != nil || rc != 0 {
			return "", false
		}
		return out, true
	}
	hasThreads := true
	out, ok := tryRun(gnuCmd)
	if !ok || strings.TrimSpace(out) == "" {
		hasThreads = false
		out, ok = tryRun(bsdCmd)
		if !ok {
			return nil, errors.New("could not collect runtime processes over SSH")
		}
	}
	processes := maidcafe.ParseRuntimeProcessesOutput(out, hasThreads)
	groups := maidcafe.GroupRuntimeProcesses(processes)
	if len(groups) > 0 && len(groups[0].Processes) > 0 {
		groups[0].Java = a.collectJavaDetail(ctx, srv, st)
	}
	return &maidcafe.RuntimeSnapshot{Groups: groups, CollectedAt: time.Now()}, nil
}

func (a *App) collectJavaDetail(ctx context.Context, srv model.Server, st *serverDetailState) *maidcafe.JavaRuntimeInfo {
	which := `sh -c 'command -v jps && command -v jstat'`
	out, rc, err := a.detailRunCaptured(ctx, srv, st, which)
	if err != nil || rc != 0 || strings.TrimSpace(out) == "" {
		return &maidcafe.JavaRuntimeInfo{
			JDKAvailable: false,
			JDKError:     "jps/jstat were not found on this host (no JDK)",
		}
	}
	jpsOut, rc, err := a.detailRunCaptured(ctx, srv, st, "jps -l")
	if err != nil || rc != 0 {
		return &maidcafe.JavaRuntimeInfo{
			JDKAvailable: false,
			JDKError:     "jps -l failed",
		}
	}
	jvms := maidcafe.ParseJpsOutput(jpsOut)
	if len(jvms) > 8 {
		jvms = jvms[:8]
	}
	java := &maidcafe.JavaRuntimeInfo{JDKAvailable: true}
	for _, jvm := range jvms {
		entry := maidcafe.JavaJvmInfo{PID: jvm.PID, MainClass: jvm.MainClass}
		statOut, statRC, statErr := a.detailRunCaptured(ctx, srv, st, "jstat -gcutil "+strconv.Itoa(jvm.PID))
		if statErr != nil || statRC != 0 {
			entry.Error = "jstat -gcutil failed"
			java.JVMs = append(java.JVMs, entry)
			continue
		}
		parsed := maidcafe.ParseJstatGcutilOutput(statOut)
		if parsed == nil {
			entry.Error = "parse jstat output failed"
			java.JVMs = append(java.JVMs, entry)
			continue
		}
		old := parsed.OldPercent
		ygc := parsed.YGC
		fgc := parsed.FGC
		gct := parsed.GCTSeconds
		entry.OldPercent = &old
		entry.YGC = &ygc
		entry.FGC = &fgc
		entry.GCTSeconds = &gct
		java.JVMs = append(java.JVMs, entry)
	}
	return java
}

// --- Runtime load and watched-process actions ---

func (a *App) loadServerRuntimes(srv model.Server, m *serverMetric, st *serverDetailState) {
	rs := runtimeStateFor(st)
	if rs.loading.Peek() {
		return
	}
	rs.loading.Set(true)
	rs.error.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		var snap *maidcafe.RuntimeSnapshot
		source := ""
		var daemonErr error
		if m != nil {
			if mc := m.getDaemon(); mc != nil {
				if s, err := mc.Runtimes(ctx); err == nil {
					snap = s
					source = "MaidCafe daemon"
				} else {
					daemonErr = err
				}
			}
		}
		if snap == nil {
			sshSnap, err := a.collectRuntimeMetricsOverSSH(ctx, srv, st)
			if err != nil {
				if daemonErr != nil {
					err = fmt.Errorf("MaidCafe: %v; SSH: %v", daemonErr, err)
				}
				a.post(func() {
					rs.loading.Set(false)
					rs.error.Set(err.Error())
				})
				return
			}
			snap = sshSnap
			source = "SSH"
		}
		a.post(func() {
			rs.loading.Set(false)
			rs.snapshot.Set(snap)
			rs.source.Set(source)
		})
	}()
}

func (a *App) requestAddWatchedProcess(srv model.Server, m *serverMetric, st *serverDetailState) {
	rs := runtimeStateFor(st)
	rs.addName.Set("")
	rs.addError.Set("")
	rs.addOpen.Set(true)
}

func (a *App) submitAddWatchedProcess(srv model.Server, m *serverMetric, st *serverDetailState) {
	rs := runtimeStateFor(st)
	name := strings.TrimSpace(rs.addName.Peek())
	if name == "" {
		rs.addError.Set("Enter a process name.")
		return
	}
	if rs.addBusy.Peek() {
		return
	}
	mc := (*maidcafe.Client)(nil)
	if m != nil {
		mc = m.getDaemon()
	}
	if mc == nil {
		rs.addOpen.Set(false)
		a.notify(iui.ToneDanger, "Watched processes require the MaidCafe daemon.")
		return
	}
	rs.addBusy.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		err := mc.AddWatchedProcess(ctx, name)
		a.post(func() {
			rs.addBusy.Set(false)
			if err != nil {
				rs.addError.Set(err.Error())
				return
			}
			rs.addOpen.Set(false)
			a.notify(iui.ToneSuccess, "Watching "+name)
			a.loadServerRuntimes(srv, m, st)
		})
	}()
}

func (a *App) requestRemoveWatchedProcess(srv model.Server, m *serverMetric, st *serverDetailState, name string) {
	a.openConfirm("Remove watched process?", "Stop recording usage history for \""+name+"\" on the MaidCafe daemon.", "Remove", iui.ToneDanger, func() {
		a.confirmOpen.Set(false)
		a.removeWatchedProcess(srv, m, st, name)
	})
}

func (a *App) removeWatchedProcess(srv model.Server, m *serverMetric, st *serverDetailState, name string) {
	mc := (*maidcafe.Client)(nil)
	if m != nil {
		mc = m.getDaemon()
	}
	if mc == nil {
		a.notify(iui.ToneDanger, "Watched processes require the MaidCafe daemon.")
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		err := mc.RemoveWatchedProcess(ctx, name)
		a.post(func() {
			if err != nil {
				a.notify(iui.ToneDanger, "Remove watched process failed: "+err.Error())
				return
			}
			rs := runtimeStateFor(st)
			if rs.historyName.Peek() == name {
				rs.historyName.Set("")
			}
			a.notify(iui.ToneSuccess, "Stopped watching "+name)
			a.loadServerRuntimes(srv, m, st)
		})
	}()
}

func (a *App) toggleWatchedHistory(srv model.Server, m *serverMetric, st *serverDetailState, name string) {
	rs := runtimeStateFor(st)
	if rs.historyName.Peek() == name {
		rs.historyName.Set("")
		return
	}
	rs.historyName.Set(name)
	rs.historyError.Set("")
	rs.historySamples.Set(nil)
	mc := (*maidcafe.Client)(nil)
	if m != nil {
		mc = m.getDaemon()
	}
	if mc == nil {
		rs.historyLoading.Set(false)
		rs.historyError.Set("Watched process history requires the MaidCafe daemon.")
		return
	}
	rs.historyLoading.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		hist, err := mc.ProcessHistory(ctx, name, 500)
		a.post(func() {
			if rs.historyName.Peek() != name {
				return
			}
			rs.historyLoading.Set(false)
			if err != nil {
				rs.historyError.Set(err.Error())
				return
			}
			rs.historySamples.Set(hist.Samples)
		})
	}()
}

// --- Runtime UI ---

func (a *App) runtimeToggleChip(label string, selected bool, onClick func()) ui.Element {
	p := a.colors
	bg := p.ContainerHigh
	fg := p.OnSurfaceVariant
	if selected {
		bg = p.SecondaryContainer
		fg = p.OnSecondaryContainer
	}
	btn := ui.ButtonBase().Label(label).Style(s.Of(
		controlMotion,
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(5),
		s.Padding(4, 10), s.Radius(iui.RadiusCapsule), s.NoShrink(true),
		s.Background(bg), s.TextColor(fg),
		s.Hover(s.Background(p.ContainerHighest)),
		s.Font(uiFontSans), s.FontSize(12), s.FontWeight(s.Medium),
	))
	btn.OnClick(onClick)
	btn.Children(func() { ui.Text(label) })
	return btn
}

func (a *App) runtimeStatTile(label, value string, compact bool, progress *float64) ui.Element {
	p := a.colors
	padX, padY := float32(10), float32(9)
	if compact {
		padX, padY = 8, 7
	}
	tile := ui.Column().Style(s.Of(
		s.Grow(1), s.MinWidth(0), s.Padding(padY, padX), s.Gap(3),
		s.Radius(iui.RadiusMark), s.Background(p.Container),
	))
	tile.Children(func() {
		ui.Text(label).Style(s.Of(
			s.Font(uiFontSans), s.FontSize(10.5), s.TextColor(p.OnSurfaceVariant),
			s.NoWrap(true), s.Overflow(s.Clip),
		))
		fontSize := float32(14)
		if compact {
			fontSize = 12.5
		}
		ui.Text(value).Style(s.Of(
			s.Font(uiFontSans), s.FontSize(fontSize), s.FontWeight(s.Semibold),
			s.TextColor(p.OnSurface), s.NoWrap(true), s.Overflow(s.Clip),
		))
		if progress != nil {
			ratio := *progress
			if ratio < 0 {
				ratio = 0
			}
			if ratio > 1 {
				ratio = 1
			}
			bar := ui.Box().Style(s.Of(
				s.Width(s.Fill), s.Height(4), s.Radius(iui.RadiusCapsule),
				s.Background(p.ContainerHighest), s.MarginTop(3),
			))
			bar.Children(func() {
				ui.Box().Style(s.Of(
					s.Width(s.Percent(float32(ratio*100))), s.Height(4),
					s.Radius(iui.RadiusCapsule), s.Background(p.Primary),
				))
			})
		}
	})
	return tile
}

func (a *App) runtimeSummaryTiles(processes []maidcafe.RuntimeProcessInfo) {
	var cpuTotal float64
	var rssTotal int64
	threadTotal, threadCount := 0, 0
	for _, proc := range processes {
		cpuTotal += proc.CPUPct
		rssTotal += proc.RSSKB
		if proc.Threads != nil {
			threadTotal += *proc.Threads
			threadCount++
		}
	}
	threads := "—"
	if threadCount > 0 {
		threads = strconv.Itoa(threadTotal)
	}
	row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Stretch)))
	row.Children(func() {
		a.runtimeStatTile("Processes", strconv.Itoa(len(processes)), false, nil)
		a.runtimeStatTile("CPU total", fmt.Sprintf("%.1f%%", cpuTotal), false, nil)
		a.runtimeStatTile("RSS total", formatBytes(rssTotal), false, nil)
		a.runtimeStatTile("Threads", threads, false, nil)
	})
}

func (a *App) runtimeProcessHeader() {
	p := a.colors
	style := s.Of(
		s.Font(uiFontSans), s.FontSize(10.5), s.FontWeight(s.Medium), s.TextColor(p.OnSurfaceVariant),
		s.NoWrap(true),
	)
	row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Padding(0, 2), s.Gap(8), s.Align(s.Center)))
	row.Children(func() {
		ui.Text("PID").Style(s.Of(style, s.Width(52), s.NoShrink(true)))
		ui.Text("Command").Style(s.Of(style, s.Grow(1), s.MinWidth(0)))
		ui.Text("CPU").Style(s.Of(style, s.Width(52), s.NoShrink(true), s.TextAlign(s.End)))
		ui.Text("RSS").Style(s.Of(style, s.Width(68), s.NoShrink(true), s.TextAlign(s.End)))
		ui.Text("Threads").Style(s.Of(style, s.Width(44), s.NoShrink(true), s.TextAlign(s.End)))
		ui.Box().Style(s.Width(26), s.NoShrink(true))
	})
}

func (a *App) runtimeProcessRows(processes []maidcafe.RuntimeProcessInfo, pinnedPIDs []int, rs *runtimeTabState) {
	p := a.colors
	for _, process := range processes {
		process := process
		pinned := slices.Contains(pinnedPIDs, process.PID)
		row := ui.Row().Style(s.Of(
			s.Width(s.Fill), s.Padding(3, 2), s.Gap(8), s.Align(s.Center),
			s.Radius(iui.RadiusMark),
			s.Hover(s.Background(p.ContainerHigh.Alpha(0.6))),
		))
		row.Children(func() {
			ui.Text(strconv.Itoa(process.PID)).Style(s.Of(
				s.Width(52), s.NoShrink(true), s.Font(uiFontMono), s.FontSize(11.5), s.TextColor(p.OnSurface),
			))
			ui.Text(process.Command).Style(s.Of(
				s.Grow(1), s.MinWidth(0), s.Font(uiFontMono), s.FontSize(11.5),
				s.TextColor(p.OnSurface), s.NoWrap(true), s.Overflow(s.Clip),
			))
			ui.Text(fmt.Sprintf("%.1f%%", process.CPUPct)).Style(s.Of(
				s.Width(52), s.NoShrink(true), s.Font(uiFontMono), s.FontSize(11.5),
				s.TextColor(p.OnSurface), s.TextAlign(s.End),
			))
			ui.Text(formatBytes(process.RSSKB)).Style(s.Of(
				s.Width(68), s.NoShrink(true), s.Font(uiFontMono), s.FontSize(11.5),
				s.TextColor(p.OnSurface), s.TextAlign(s.End),
			))
			threads := "—"
			if process.Threads != nil {
				threads = strconv.Itoa(*process.Threads)
			}
			ui.Text(threads).Style(s.Of(
				s.Width(44), s.NoShrink(true), s.Font(uiFontMono), s.FontSize(11.5),
				s.TextColor(p.OnSurface), s.TextAlign(s.End),
			))
			label := "Pin process " + strconv.Itoa(process.PID)
			if pinned {
				label = "Unpin process " + strconv.Itoa(process.PID)
			}
			btn := iui.IconButton(label, iui.PushPinIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeXSmall,
				OnClick: func() { toggleRuntimePinnedPID(rs, process.PID, !pinned) },
			})
			if pinned {
				btn.Style(s.TextColor(p.Primary))
			}
		})
	}
}

func (a *App) runtimeUnavailableLine(group maidcafe.RuntimeGroup) {
	p := a.colors
	col := ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(2)))
	col.Children(func() {
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Align(s.Center))).Children(func() {
			iui.InfoIcon.Element(14).Style(s.TextColor(p.OnSurfaceVariant), s.NoShrink(true))
			label := "Not detected"
			if !group.Available {
				label = "Not detected"
			}
			ui.Text(label).Style(s.Of(
				s.Font(uiFontSans), s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(p.OnSurfaceVariant),
			))
		})
		if group.Error != "" {
			ui.Text(group.Error).Style(s.Of(
				s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.35),
			))
		}
	})
}

func (a *App) runtimeJavaSection(java *maidcafe.JavaRuntimeInfo) {
	p := a.colors
	sec := ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.MarginTop(2)))
	sec.Children(func() {
		row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)))
		row.Children(func() {
			if java.JDKAvailable {
				iui.VerifiedIcon.Element(15).Style(s.TextColor(p.Primary), s.NoShrink(true))
				ui.Text("JDK available").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(p.OnSurfaceVariant),
				))
			} else {
				iui.InfoIcon.Element(15).Style(s.TextColor(p.OnSurfaceVariant), s.NoShrink(true))
				ui.Text("JDK unavailable").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(p.OnSurfaceVariant),
				))
			}
		})
		if !java.JDKAvailable && java.JDKError != "" {
			ui.Text(java.JDKError).Style(s.Of(
				s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
			))
		}
		if len(java.JVMs) > 0 {
			hdr := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Padding(0, 2)))
			hdr.Children(func() {
				ui.Text("PID").Style(s.Of(s.Font(uiFontSans), s.FontSize(10.5), s.TextColor(p.OnSurfaceVariant), s.Width(52), s.NoShrink(true)))
				ui.Text("Main class").Style(s.Of(s.Font(uiFontSans), s.FontSize(10.5), s.TextColor(p.OnSurfaceVariant), s.Grow(1), s.MinWidth(0)))
			})
			for _, jvm := range java.JVMs {
				jvm := jvm
				box := ui.Column().Style(s.Of(
					s.Width(s.Fill), s.Padding(8), s.Gap(6),
					s.Radius(iui.RadiusMark), s.Background(p.Container),
				))
				box.Children(func() {
					top := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)))
					top.Children(func() {
						ui.Text(strconv.Itoa(jvm.PID)).Style(s.Of(
							s.Width(52), s.NoShrink(true), s.Font(uiFontMono), s.FontSize(11.5), s.TextColor(p.OnSurface),
						))
						mainClass := jvm.MainClass
						if mainClass == "" {
							mainClass = "—"
						}
						ui.Text(mainClass).Style(s.Of(
							s.Grow(1), s.MinWidth(0), s.Font(uiFontMono), s.FontSize(11.5),
							s.TextColor(p.OnSurface), s.NoWrap(true), s.Overflow(s.Clip),
						))
						if jvm.Error != "" {
							iui.ErrorIcon.Element(14).Style(s.TextColor(p.Error), s.NoShrink(true))
						}
					})
					if jvm.Error != "" {
						ui.Text(jvm.Error).Style(s.Of(
							s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.Error),
						))
					} else if jvm.OldPercent != nil {
						old := *jvm.OldPercent
						ygc, fgc := 0, 0
						if jvm.YGC != nil {
							ygc = *jvm.YGC
						}
						if jvm.FGC != nil {
							fgc = *jvm.FGC
						}
						gct := "—"
						if jvm.GCTSeconds != nil {
							gct = fmt.Sprintf("%.2fs", *jvm.GCTSeconds)
						}
						row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Stretch)))
						row.Children(func() {
							progress := old / 100
							a.runtimeStatTile("Old gen", fmt.Sprintf("%.1f%%", old), true, &progress)
							a.runtimeStatTile("GC count", fmt.Sprintf("%d / %d", ygc, fgc), true, nil)
							a.runtimeStatTile("GC time", gct, true, nil)
						})
					}
				})
			}
		}
	})
}

func (a *App) runtimeCard(group maidcafe.RuntimeGroup, pinned bool, pinnedPIDs []int, rs *runtimeTabState) {
	p := a.colors
	card := ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Padding(12), s.Gap(9),
		s.Radius(iui.RadiusControl), s.Background(p.ContainerHigh),
	))
	card.Children(func() {
		hdr := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)))
		hdr.Children(func() {
			iui.CodeIcon.Element(18).Style(s.TextColor(p.Primary), s.NoShrink(true))
			ui.Text(runtimeKindLabel(group.Kind)).Style(s.Of(
				s.Grow(1), s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
			))
			pinLabel := "Pin " + group.Kind
			if pinned {
				pinLabel = "Unpin " + group.Kind
			}
			iui.IconButton(pinLabel, iui.PushPinIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeXSmall,
				OnClick: func() { toggleRuntimePinnedName(rs, group.Kind, !pinned) },
			})
			if group.Available {
				iui.CheckCircleIcon.Element(16).Style(s.TextColor(p.Primary), s.NoShrink(true))
			} else {
				iui.CancelIcon.Element(16).Style(s.TextColor(p.OnSurfaceVariant), s.NoShrink(true))
			}
		})
		a.runtimeSummaryTiles(group.Processes)
		if !group.Available {
			a.runtimeUnavailableLine(group)
		} else {
			a.runtimeProcessHeader()
			a.runtimeProcessRows(group.Processes, pinnedPIDs, rs)
		}
		if group.Java != nil {
			a.runtimeJavaSection(group.Java)
		}
	})
}

func runtimeSparkline(values []float64, color s.Color) ui.Element {
	box := ui.Box().Style(s.Of(s.Width(s.Fill), s.Height(30)))
	box.Draw(func(painter *ui.Painter, r ui.Rect) {
		if len(values) < 2 || r.W <= 2 || r.H <= 2 {
			return
		}
		minV, maxV := values[0], values[0]
		for _, v := range values[1:] {
			if v < minV {
				minV = v
			}
			if v > maxV {
				maxV = v
			}
		}
		span := maxV - minV
		var path ui.Path
		for i, v := range values {
			x := r.X + float32(i)/float32(len(values)-1)*r.W
			frac := float32(0.5)
			if span > 0 {
				frac = float32((v - minV) / span)
			}
			y := r.Y + 2 + (1-frac)*(r.H-4)
			if i == 0 {
				path.MoveTo(x, y)
			} else {
				path.LineTo(x, y)
			}
		}
		path.Join(ui.RoundJoin).Cap(ui.RoundCap)
		painter.StrokePath(&path, 1.5, color)
	})
	return box
}

func (a *App) runtimeHistoryLine(label, value string, values []float64, color s.Color) {
	p := a.colors
	col := ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(2)))
	col.Children(func() {
		row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)))
		row.Children(func() {
			ui.Text(label).Style(s.Of(
				s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant), s.Grow(1),
			))
			ui.Text(value).Style(s.Of(
				s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurface),
			))
		})
		runtimeSparkline(values, color)
	})
}

func (a *App) runtimeHistoryView(loading bool, errMsg string, samples []maidcafe.ProcessHistorySample) {
	p := a.colors
	box := ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Padding(8), s.Radius(iui.RadiusMark), s.Background(p.Container)))
	box.Children(func() {
		if loading {
			ui.Row().Style(s.Of(s.Gap(8), s.Align(s.Center))).Children(func() {
				ui.Spinner().Style(s.Width(14), s.Height(14), s.TextColor(p.Primary))
				ui.Text("Loading history…").Style(s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant))
			})
			return
		}
		if errMsg != "" {
			ui.Text(errMsg).Style(s.Of(s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.Error)))
			return
		}
		if len(samples) == 0 {
			ui.Text("No history samples yet.").Style(s.Of(
				s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
			))
			return
		}
		cpuValues := make([]float64, 0, len(samples))
		rssValues := make([]float64, 0, len(samples))
		for _, sample := range samples {
			cpuValues = append(cpuValues, sample.CPUPct)
			rssValues = append(rssValues, float64(sample.RSSKB))
		}
		last := samples[len(samples)-1]
		a.runtimeHistoryLine("CPU total", fmt.Sprintf("%.1f%%", last.CPUPct), cpuValues, p.Primary)
		a.runtimeHistoryLine("RSS total", formatBytes(last.RSSKB), rssValues, p.Tertiary)
		ui.Text(fmt.Sprintf("%d samples · last %s", len(samples), last.Timestamp.Local().Format("15:04:05"))).Style(s.Of(
			s.Font(uiFontSans), s.FontSize(10.5), s.TextColor(p.OnSurfaceVariant),
		))
	})
}

func (a *App) watchedProcessCard(srv model.Server, m *serverMetric, st *serverDetailState, group maidcafe.WatchedProcessGroup, pinned bool, pinnedPIDs []int, historyName string, historyLoading bool, historyError string, historySamples []maidcafe.ProcessHistorySample, rs *runtimeTabState) {
	p := a.colors
	card := ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Padding(12), s.Gap(9),
		s.Radius(iui.RadiusControl), s.Background(p.ContainerHigh),
	))
	card.Children(func() {
		hdr := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)))
		hdr.Children(func() {
			iui.HistoryIcon.Element(18).Style(s.TextColor(p.Primary), s.NoShrink(true))
			ui.Text(group.Name).Style(s.Of(
				s.Grow(1), s.Font(uiFontMono), s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
				s.NoWrap(true), s.Overflow(s.Clip),
			))
			pinLabel := "Pin " + group.Name
			if pinned {
				pinLabel = "Unpin " + group.Name
			}
			iui.IconButton(pinLabel, iui.PushPinIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeXSmall,
				OnClick: func() { toggleRuntimePinnedName(rs, group.Name, !pinned) },
			})
			historyLabel := "History " + group.Name
			historyBtn := iui.IconButton(historyLabel, iui.HistoryIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeXSmall,
				OnClick: func() { a.toggleWatchedHistory(srv, m, st, group.Name) },
			})
			if historyName == group.Name {
				historyBtn = historyBtn.Style(s.TextColor(p.Primary))
			}
			_ = historyBtn
			iui.IconButton("Remove "+group.Name, iui.DeleteIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeXSmall,
				OnClick: func() { a.requestRemoveWatchedProcess(srv, m, st, group.Name) },
			})
			if group.Available {
				iui.CheckCircleIcon.Element(16).Style(s.TextColor(p.Primary), s.NoShrink(true))
			} else {
				iui.CancelIcon.Element(16).Style(s.TextColor(p.OnSurfaceVariant), s.NoShrink(true))
			}
		})
		a.runtimeSummaryTiles(group.Processes)
		if !group.Available {
			line := ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(2)))
			line.Children(func() {
				ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Align(s.Center))).Children(func() {
					iui.InfoIcon.Element(14).Style(s.TextColor(p.OnSurfaceVariant), s.NoShrink(true))
					ui.Text("Not detected").Style(s.Of(
						s.Font(uiFontSans), s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(p.OnSurfaceVariant),
					))
				})
				if group.Error != "" {
					ui.Text(group.Error).Style(s.Of(
						s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
					))
				}
			})
		} else {
			a.runtimeProcessHeader()
			a.runtimeProcessRows(group.Processes, pinnedPIDs, rs)
		}
		if historyName == group.Name {
			a.runtimeHistoryView(historyLoading, historyError, historySamples)
		}
	})
}

func (a *App) runtimeAddWatchedDialog(srv model.Server, m *serverMetric, st *serverDetailState, rs *runtimeTabState) {
	p := a.colors
	iui.Dialog(rs.addOpen, iui.DialogOptions{
		Title:    "Add watched process",
		MaxWidth: 440,
		OnClose:  func() { rs.addOpen.Set(false) },
	}, func() {
		ui.Dynamic(func() {
			errMsg := rs.addError.Get()
			busy := rs.addBusy.Get()
			col := ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(10)))
			col.Children(func() {
				ui.Text("Watch a process name on the MaidCafe daemon and record its CPU and RSS history. Processes match by executable prefix.").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.45),
				))
				field := iui.TextField(rs.addName, iui.FieldOptions{Label: "Process name", Placeholder: "nginx"})
				field.Input.OnSubmit(func() { a.submitAddWatchedProcess(srv, m, st) })
				if errMsg != "" {
					iui.Note(iui.ToneDanger, errMsg)
				}
				row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Align(s.Center)))
				row.Children(func() {
					iui.Button("Cancel", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: busy,
						OnClick: func() { rs.addOpen.Set(false) },
					})
					iui.Button("Add", iui.ButtonOptions{
						Kind: iui.KindPrimary, Size: iui.SizeSmall, Disabled: busy,
						OnClick: func() { a.submitAddWatchedProcess(srv, m, st) },
					})
				})
			})
		})
	})
}

func (a *App) runtimeToolbar(srv model.Server, m *serverMetric, st *serverDetailState, rs *runtimeTabState) {
	p := a.colors
	ui.Dynamic(func() {
		snapshot := rs.snapshot.Get()
		source := rs.source.Get()
		enabled := rs.enabledKinds.Get()
		detectedOnly := rs.detectedOnly.Get()
		loading := rs.loading.Get()

		hasGroups := snapshot != nil && len(snapshot.Groups) > 0
		available := map[string]bool{}
		if hasGroups {
			for _, group := range snapshot.Groups {
				if group.Available {
					available[group.Kind] = true
				}
			}
		}
		toggleKinds := append([]string(nil), maidcafe.RuntimeKinds...)
		if hasGroups {
			toggleKinds = toggleKinds[:0]
			for _, kind := range maidcafe.RuntimeKinds {
				if available[kind] {
					toggleKinds = append(toggleKinds, kind)
				}
			}
		}

		bar := ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(12, 16, 8, 16), s.Gap(8), s.NoShrink(true)))
		bar.Children(func() {
			row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center)))
			row.Children(func() {
				for _, kind := range toggleKinds {
					kind := kind
					selected := slices.Contains(enabled, kind)
					a.runtimeToggleChip(runtimeKindLabel(kind), selected, func() {
						toggleRuntimeKind(rs, kind, !selected)
					})
				}
				ui.Box().Style(s.Grow(1))
				if loading {
					ui.Spinner().Style(s.Width(14), s.Height(14), s.TextColor(p.Primary), s.NoShrink(true))
				}
				iui.IconButton("Refresh runtimes", iui.RefreshIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: loading,
					OnClick: func() { a.loadServerRuntimes(srv, m, st) },
				})
			})
			meta := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)))
			meta.Children(func() {
				if source != "" {
					icon := iui.TerminalIcon
					if strings.HasPrefix(source, "MaidCafe") {
						icon = iui.CloudIcon
					}
					icon.Element(14).Style(s.TextColor(p.OnSurfaceVariant), s.NoShrink(true))
					ui.Text(source).Style(s.Of(
						s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant), s.NoShrink(true),
					))
				}
				ui.Box().Style(s.Grow(1))
				a.runtimeToggleChip("Detected only", detectedOnly, func() {
					rs.detectedOnly.Set(!detectedOnly)
				})
			})
		})
	})
}

func (a *App) detailRuntimeTab(srv model.Server, m *serverMetric, st *serverDetailState) {
	p := a.colors
	rs := runtimeStateFor(st)
	root := ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)))
	root.Children(func() {
		a.runtimeToolbar(srv, m, st, rs)
		iui.ScrollView(iui.ScrollOptions{Color: p.Container}, func() {
			ui.Dynamic(func() {
				loading := rs.loading.Get()
				errMsg := rs.error.Get()
				snapshot := rs.snapshot.Get()
				enabled := rs.enabledKinds.Get()
				detectedOnly := rs.detectedOnly.Get()
				pinnedNames := rs.pinnedNames.Get()
				pinnedPIDs := rs.pinnedPIDs.Get()
				historyName := rs.historyName.Get()
				historyLoading := rs.historyLoading.Get()
				historyError := rs.historyError.Get()
				historySamples := rs.historySamples.Get()

				wrap := ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(0, 16, 16, 16), s.Gap(12)))
				wrap.Children(func() {
					if loading && snapshot == nil {
						ui.Row().Style(s.Of(s.Padding(24), s.Justify(s.Center), s.Align(s.Center), s.Gap(8))).Children(func() {
							ui.Spinner().Style(s.Width(18), s.Height(18), s.TextColor(p.Primary))
							ui.Text("Collecting runtime metrics…").Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
						})
						return
					}
					if errMsg != "" && snapshot == nil {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon:  iui.CodeIcon,
							Title: "Runtimes unavailable",
							Body:  errMsg,
							Action: func() {
								a.tonalButton("Retry", iui.RefreshIcon, func() { a.loadServerRuntimes(srv, m, st) })
							},
						})
						return
					}
					if snapshot == nil {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon:  iui.CodeIcon,
							Title: "Runtimes not loaded",
							Body:  "Collect Java, .NET, Python, Node.js, Deno, Go, Ruby and PHP runtime processes from this host.",
							Action: func() {
								a.tonalButton("Load runtimes", iui.RefreshIcon, func() { a.loadServerRuntimes(srv, m, st) })
							},
						})
						return
					}
					if errMsg != "" {
						iui.Note(iui.ToneDanger, errMsg)
					}

					byKind := map[string]maidcafe.RuntimeGroup{}
					for _, group := range snapshot.Groups {
						byKind[group.Kind] = group
					}
					var cards []maidcafe.RuntimeGroup
					for _, kind := range maidcafe.RuntimeKinds {
						if !slices.Contains(enabled, kind) {
							continue
						}
						group, ok := byKind[kind]
						if !ok {
							continue
						}
						if detectedOnly && !group.Available {
							continue
						}
						cards = append(cards, group)
					}
					if len(cards) == 0 {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon:  iui.CodeIcon,
							Title: "No detected runtimes",
							Body:  "No enabled runtime matched this host's process table.",
							Action: func() {
								a.tonalButton("Refresh", iui.RefreshIcon, func() { a.loadServerRuntimes(srv, m, st) })
							},
						})
					} else {
						for _, group := range cards {
							group := group
							pinned := slices.Contains(pinnedNames, group.Kind)
							a.runtimeCard(group, pinned, pinnedPIDs, rs)
						}
					}

					sec := ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.MarginTop(4)))
					sec.Children(func() {
						hdr := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)))
						hdr.Children(func() {
							iui.HistoryIcon.Element(18).Style(s.TextColor(p.Primary), s.NoShrink(true))
							ui.Text("Watched processes").Style(s.Of(
								s.Grow(1), s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
							))
							iui.IconButton("Add watched process", iui.AddIcon, iui.ButtonOptions{
								Kind: iui.KindQuiet, Size: iui.SizeSmall,
								OnClick: func() { a.requestAddWatchedProcess(srv, m, st) },
							})
						})
						var watched []maidcafe.WatchedProcessGroup
						for _, group := range snapshot.Watched {
							if detectedOnly && !group.Available {
								continue
							}
							watched = append(watched, group)
						}
						if len(watched) == 0 {
							ui.Text("Add a process name to record its usage over time (requires the MaidCafe daemon).").Style(s.Of(
								s.Font(uiFontSans), s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.4),
							))
						} else {
							for _, group := range watched {
								group := group
								pinned := slices.Contains(pinnedNames, group.Name)
								a.watchedProcessCard(srv, m, st, group, pinned, pinnedPIDs, historyName, historyLoading, historyError, historySamples, rs)
							}
						}
					})
				})
			})
		})
	})
	a.runtimeAddWatchedDialog(srv, m, st, rs)
}
