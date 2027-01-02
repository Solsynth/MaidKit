package app

import (
	"errors"
	"strconv"
	"sync"
	"time"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// fileTaskStatus is one background task's lifecycle, mirroring Flutter's
// TaskProgressStatus.
type fileTaskStatus int

const (
	fileTaskQueued fileTaskStatus = iota
	fileTaskRunning
	fileTaskPaused
	fileTaskDone
	fileTaskFailed
	fileTaskCanceled
)

func (t fileTaskStatus) active() bool {
	return t == fileTaskQueued || t == fileTaskRunning || t == fileTaskPaused
}

func (t fileTaskStatus) label() string {
	switch t {
	case fileTaskQueued:
		return "Queued"
	case fileTaskRunning:
		return "Running"
	case fileTaskPaused:
		return "Paused"
	case fileTaskDone:
		return "Completed"
	case fileTaskFailed:
		return "Failed"
	default:
		return "Canceled"
	}
}

// fileTaskControl is the cooperative pause/cancel handle handed to a running
// task, mirroring Flutter's TaskControl.
type fileTaskControl struct {
	mu       sync.Mutex
	paused   bool
	canceled bool
	wait     chan struct{}
	done     chan struct{} // closed on cancel, for racing blocked I/O
}

func newFileTaskControl() *fileTaskControl {
	return &fileTaskControl{wait: make(chan struct{}), done: make(chan struct{})}
}

func (c *fileTaskControl) Pause() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.canceled || c.paused {
		return
	}
	c.paused = true
}

func (c *fileTaskControl) Resume() {
	c.mu.Lock()
	was := c.paused
	c.paused = false
	c.mu.Unlock()
	if was {
		select {
		case <-c.wait:
		default:
			close(c.wait)
		}
	}
}

func (c *fileTaskControl) Cancel() {
	c.mu.Lock()
	canceled := c.canceled
	c.canceled = true
	was := c.paused
	c.paused = false
	c.mu.Unlock()
	if !canceled {
		close(c.done)
	}
	if was {
		select {
		case <-c.wait:
		default:
			close(c.wait)
		}
	}
}

func (c *fileTaskControl) Canceled() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.canceled
}

func (c *fileTaskControl) Done() <-chan struct{} { return c.done }

// WaitIfPaused suspends until resumed or cancelled, then reports cancellation.
func (c *fileTaskControl) WaitIfPaused() error {
	for {
		c.mu.Lock()
		if c.canceled {
			c.mu.Unlock()
			return errFileTaskCanceled
		}
		if !c.paused {
			c.mu.Unlock()
			return nil
		}
		c.mu.Unlock()
		select {
		case <-c.wait:
		case <-c.done:
		}
	}
}

// errFileTaskCanceled reports a task the user cancelled.
var errFileTaskCanceled = errors.New("file task canceled")

// fileTask is one queued background file operation.
type fileTask struct {
	id    string
	Title string
	// TotalBytes is the work's size in bytes, or < 0 when unknown.
	TotalBytes int64
	Pauseable  bool
	Status     *ui.Signal[fileTaskStatus]
	// Transferred, Error and Speed follow the running task's progress.
	Transferred *ui.Signal[int64]
	Error       *ui.Signal[string]
	Speed       *ui.Signal[float64]
	control     *fileTaskControl
	// Action runs the work off the main thread, reporting progress through
	// the control and the task's Transferred field is advanced by report.
	Action func(t *fileTask, report func(int64)) error
	// OnDone runs on the main thread when the task settles, with the final
	// status; it may refresh listings.
	OnDone func(status fileTaskStatus)
}

// fileTaskQueue is MaidKit's background task queue: work runs one task at a
// time, queued tasks can be cancelled before they start, running ones pause
// and resume at their own checkpoints, and settled tasks stay listed briefly.
type fileTaskQueue struct {
	seq     int
	tasks   []*fileTask
	running bool
	mu      sync.Mutex
}

// NewTask makes a task for Run: a queued file operation of title, total size
// (negative when unknown) and action; pauseable tasks gain Pause/Resume
// controls while running.
func newFileTask(title string, totalBytes int64, pauseable bool, action func(t *fileTask, report func(int64)) error) *fileTask {
	return &fileTask{
		Title:       title,
		TotalBytes:  totalBytes,
		Pauseable:   pauseable,
		Status:      ui.NewSignal(fileTaskQueued),
		Transferred: ui.NewSignal(int64(0)),
		Error:       ui.NewSignal(""),
		Speed:       ui.NewSignal(float64(0)),
		Action:      action,
	}
}

// Run queues t and starts the drain. It returns the task.
func (q *fileTaskQueue) Run(t *fileTask) *fileTask {
	q.mu.Lock()
	q.seq++
	t.id = "file-task-" + strconv.FormatInt(int64(q.seq), 10)
	t.Status.Set(fileTaskQueued)
	t.control = newFileTaskControl()
	q.tasks = append(q.tasks, t)
	q.mu.Unlock()
	go q.drain()
	return t
}

func (q *fileTaskQueue) snapshot() []*fileTask {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]*fileTask, len(q.tasks))
	copy(out, q.tasks)
	return out
}

func (q *fileTaskQueue) countActive() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	n := 0
	for _, t := range q.tasks {
		if t.Status.Peek().active() {
			n++
		}
	}
	return n
}

func (q *fileTaskQueue) busy() bool { return q.countActive() > 0 }

// Pause suspends a running pauseable task at its next checkpoint.
func (q *fileTaskQueue) Pause(t *fileTask) {
	if t == nil || !t.Pauseable || t.Status.Peek() != fileTaskRunning {
		return
	}
	t.control.Pause()
	q.mu.Lock()
	t.Status.Set(fileTaskPaused)
	q.mu.Unlock()
}

// Resume continues a paused task.
func (q *fileTaskQueue) Resume(t *fileTask) {
	if t == nil || t.Status.Peek() != fileTaskPaused {
		return
	}
	q.mu.Lock()
	t.Status.Set(fileTaskRunning)
	q.mu.Unlock()
	t.control.Resume()
}

// Retry re-queues a settled task's action as a fresh one.
func (q *fileTaskQueue) Retry(t *fileTask) {
	if t == nil || t.Status.Peek().active() {
		return
	}
	retry := newFileTask(t.Title, t.TotalBytes, t.Pauseable, t.Action)
	retry.OnDone = t.OnDone
	q.Run(retry)
}

// Cancel cancels a queued task before it starts, or a running one at its next
// checkpoint.
func (q *fileTaskQueue) Cancel(t *fileTask) {
	if t == nil || !t.Status.Peek().active() {
		return
	}
	q.mu.Lock()
	if t.Status.Peek() == fileTaskQueued {
		t.Status.Set(fileTaskCanceled)
		q.mu.Unlock()
		q.pruneSoon(t)
		return
	}
	q.mu.Unlock()
	t.control.Cancel()
}

// pruneSoon drops a settled task from the list after a short delay so its
// outcome stays visible, like Flutter's 3 s removal timer.
func (q *fileTaskQueue) pruneSoon(t *fileTask) {
	time.AfterFunc(3*time.Second, func() {
		q.mu.Lock()
		for i, other := range q.tasks {
			if other == t {
				q.tasks = append(q.tasks[:i], q.tasks[i+1:]...)
				break
			}
		}
		q.mu.Unlock()
	})
}

// drain runs queued tasks one at a time. The App posts the bookkeeping back
// to the main thread.
func (q *fileTaskQueue) drain() {
	q.mu.Lock()
	if q.running {
		q.mu.Unlock()
		return
	}
	q.running = true
	next := q.nextQueued()
	q.mu.Unlock()
	for next != nil {
		q.execute(next)
		q.mu.Lock()
		next = q.nextQueued()
		q.mu.Unlock()
	}
	q.mu.Lock()
	q.running = false
	q.mu.Unlock()
}

// nextQueued returns the oldest queued task without removing it, so the
// running task stays in the queue's snapshot for the task list and active
// count.
func (q *fileTaskQueue) nextQueued() *fileTask {
	for _, t := range q.tasks {
		if t.Status.Peek() == fileTaskQueued {
			return t
		}
	}
	return nil
}

func (q *fileTaskQueue) execute(t *fileTask) {
	q.mu.Lock()
	t.Status.Set(fileTaskRunning)
	q.mu.Unlock()

	// Progress throttles to roughly two updates a second, as Flutter's queue
	// throttles to 250 ms; the transfer goroutine posts to the signals
	// directly, which the UI reads from any thread.
	sampleBytes, sampleAt := int64(0), time.Now()
	report := func(bytes int64) {
		now := time.Now()
		if d := now.Sub(sampleAt).Seconds(); d > 0.4 && bytes >= sampleBytes {
			speed := float64(bytes-sampleBytes) / d
			t.Transferred.Set(bytes)
			t.Speed.Set(speed)
			sampleBytes, sampleAt = bytes, now
			return
		}
		t.Transferred.Set(bytes)
	}

	err := t.Action(t, report)

	q.mu.Lock()
	switch {
	case err == nil:
		t.Status.Set(fileTaskDone)
		if t.TotalBytes > 0 {
			t.Transferred.Set(t.TotalBytes)
		}
	case err == errFileTaskCanceled:
		t.Status.Set(fileTaskCanceled)
	default:
		t.Status.Set(fileTaskFailed)
		t.Error.Set(err.Error())
	}
	q.mu.Unlock()
	t.Speed.Set(0)
	q.pruneSoon(t)
	if t.OnDone != nil {
		t.OnDone(t.Status.Peek())
	}
}

// filesTasksButtonState reports the queue activity for the workspace rail.
func (a *App) filesTasksActive() int {
	st := a.fileManager
	if st == nil {
		return 0
	}
	return st.tasks.countActive()
}

// filesTaskQueueDialog renders the queue's task list inside the running
// tasks dialog.
func (a *App) filesTaskQueueList() {
	p := a.colors
	st := a.fileManager
	if st == nil {
		return
	}
	tasks := st.tasks.snapshot()
	shown := 0
	for _, t := range tasks {
		if status := t.Status.Peek(); !status.active() && status != fileTaskFailed && status != fileTaskCanceled {
			continue
		}
		shown++
		task := t
		ui.Dynamic(func() {
			_ = task.Status.Get()
			row := ui.Row().Style(s.Of(
				s.Width(s.Fill), s.Padding(10, 12), s.Gap(10), s.Align(s.Center),
				s.Radius(iui.RadiusControl), s.Background(p.Container),
			))
			row.Children(func() {
				if task.Status.Get() == fileTaskRunning || task.Status.Get() == fileTaskQueued {
					a.appSpinner(14)
				}
				ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2))).Children(func() {
					ui.Text(task.Title).Style(s.Of(
						s.Font(uiFontSans), s.FontSize(12.5), s.FontWeight(s.Semibold),
						s.TextColor(p.OnSurface), s.NoWrap(true), s.Overflow(s.Clip),
					))
					status := task.Status.Get()
					detail := status.label()
					transferred := task.Transferred.Get()
					if task.TotalBytes >= 0 {
						detail += " · " + formatFileSize(transferred) + " / " + formatFileSize(task.TotalBytes)
					} else if transferred > 0 {
						detail += " · " + formatFileSize(transferred)
					}
					if speed := task.Speed.Get(); speed > 1 {
						detail += " · " + formatFileSize(int64(speed)) + "/s"
					}
					if msg := task.Error.Get(); msg != "" {
						detail += " · " + msg
					}
					ui.Text(detail).Style(s.Of(
						s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
						s.NoWrap(true), s.Overflow(s.Clip),
					))
					if total := task.TotalBytes; total > 0 && status.active() {
						ratio := float32(float64(task.Transferred.Get()) / float64(total))
						if ratio > 1 {
							ratio = 1
						}
						bar := ui.Box().Style(s.Of(
							s.Width(s.Fill), s.Height(4), s.Radius(iui.RadiusCapsule),
							s.Background(piOSFill()),
						))
						bar.Children(func() {
							if ratio > 0 {
								ui.Box().Style(s.Of(
									s.Width(s.Percent(ratio*100)), s.Height(4),
									s.Radius(iui.RadiusCapsule), s.Background(iui.Primary),
								))
							}
						})
					}
				})
				ui.Row().Style(s.Gap(4), s.NoShrink(true)).Children(func() {
					switch task.Status.Get() {
					case fileTaskRunning:
						if task.Pauseable {
							a.filesIconBtn("Pause "+task.Title, iui.PauseIcon, true, func() { st.tasks.Pause(task) })
						}
					case fileTaskPaused:
						a.filesIconBtn("Resume "+task.Title, iui.PlayArrowIcon, true, func() { st.tasks.Resume(task) })
					case fileTaskFailed:
						a.filesIconBtn("Retry "+task.Title, iui.RefreshIcon, true, func() { st.tasks.Retry(task) })
					}
					if task.Status.Get().active() {
						a.filesIconBtn("Cancel "+task.Title, iui.CloseIcon, true, func() { st.tasks.Cancel(task) })
					}
				})
			})
		})
	}
	if shown == 0 {
		ui.Text("No queued file operations.").Style(s.Of(
			s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
		))
	}
}
