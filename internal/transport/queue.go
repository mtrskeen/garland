package transport

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/mtrskeen/garland/internal/model"
)

// DefaultMinWriteInterval enforces the >= 50 ms BLE/WLED controller pace.
const DefaultMinWriteInterval = 50 * time.Millisecond

type orderedItem struct {
	ctx  context.Context
	fn   func(context.Context) error
	done chan error
}

type coalescedSlot struct {
	key    string
	fn     func(context.Context) error
	commit bool
	waiter chan error
}

// DeviceQueue serializes writes for one device with two lanes:
//   - Ordered FIFO: control commands (power, scene, mic, config, probe) never drop.
//   - Coalesced keyed slots: slider streams keep only the latest value per key,
//     throttled to >= minInterval, and flush immediately when commit == true.
type DeviceQueue struct {
	minInterval time.Duration

	mu        sync.Mutex
	closed    bool
	ordered   []orderedItem
	slots     map[string]*coalescedSlot
	slotOrder []string
	lastWrite time.Time
	wake      chan struct{}
	done      chan struct{}
}

// NewDeviceQueue starts a per-device worker goroutine enforcing minInterval.
func NewDeviceQueue(minInterval time.Duration) *DeviceQueue {
	if minInterval <= 0 {
		minInterval = DefaultMinWriteInterval
	}
	q := &DeviceQueue{
		minInterval: minInterval,
		slots:       make(map[string]*coalescedSlot),
		wake:        make(chan struct{}, 1),
		done:        make(chan struct{}),
	}
	go q.loop()
	return q
}

func (q *DeviceQueue) signal() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// EnqueueOrdered appends a non-droppable command and waits for execution or ctx cancellation.
func (q *DeviceQueue) EnqueueOrdered(ctx context.Context, fn func(context.Context) error) error {
	ch := make(chan error, 1)
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return model.NewError(model.ErrDeviceDisconnected, "device queue closed")
	}
	q.ordered = append(q.ordered, orderedItem{ctx: ctx, fn: fn, done: ch})
	q.mu.Unlock()
	q.signal()

	select {
	case err := <-ch:
		return err
	case <-ctx.Done():
		return model.NewError(model.ErrGATTTimeout, ctx.Err().Error())
	}
}

// EnqueueCoalesced updates the latest value for key. Intermediate non-commit
// updates return nil immediately and are superseded by newer values until the
// throttle window elapses. When commit is true, the latest value is flushed
// immediately and the call waits for completion.
func (q *DeviceQueue) EnqueueCoalesced(ctx context.Context, key string, commit bool, fn func(context.Context) error) error {
	var waiter chan error
	if commit {
		waiter = make(chan error, 1)
	}
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return model.NewError(model.ErrDeviceDisconnected, "device queue closed")
	}
	if prev, ok := q.slots[key]; ok {
		if prev.waiter != nil {
			// Supersede earlier commit waiter cleanly.
			select {
			case prev.waiter <- nil:
			default:
			}
		}
		prev.fn = fn
		prev.commit = commit
		prev.waiter = waiter
	} else {
		q.slots[key] = &coalescedSlot{key: key, fn: fn, commit: commit, waiter: waiter}
		q.slotOrder = append(q.slotOrder, key)
	}
	q.mu.Unlock()
	q.signal()

	if !commit {
		return nil
	}
	select {
	case err := <-waiter:
		return err
	case <-ctx.Done():
		return model.NewError(model.ErrGATTTimeout, ctx.Err().Error())
	}
}

// Close stops the worker goroutine and fails any pending callers cleanly.
func (q *DeviceQueue) Close() {
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return
	}
	q.closed = true
	pendingOrd := q.ordered
	q.ordered = nil
	pendingSlots := q.slots
	q.slots = nil
	q.slotOrder = nil
	q.mu.Unlock()

	errClosed := model.NewError(model.ErrDeviceDisconnected, "device disconnected")
	for _, it := range pendingOrd {
		it.done <- errClosed
	}
	for _, sl := range pendingSlots {
		if sl.waiter != nil {
			sl.waiter <- errClosed
		}
	}
	q.signal()
	<-q.done
}

func (q *DeviceQueue) loop() {
	defer close(q.done)
	var timer *time.Timer
	stopTimer := func() {
		if timer != nil {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		}
	}
	defer stopTimer()

	for {
		q.mu.Lock()
		if q.closed {
			q.mu.Unlock()
			return
		}

		// 1. Ordered FIFO items always have priority and run in strict submission order.
		if len(q.ordered) > 0 {
			it := q.ordered[0]
			q.ordered = q.ordered[1:]
			wait := q.waitRemaining(time.Now())
			q.mu.Unlock()

			if wait > 0 {
				t := time.NewTimer(wait)
				select {
				case <-t.C:
				case <-it.ctx.Done():
					t.Stop()
					it.done <- model.NewError(model.ErrGATTTimeout, it.ctx.Err().Error())
					continue
				}
			}
			err := runItem(it.ctx, it.fn)
			q.mu.Lock()
			q.lastWrite = time.Now()
			q.mu.Unlock()
			it.done <- err
			continue
		}

		// 2. Coalesced slots: commit items flush immediately; non-commit items wait for minInterval.
		if len(q.slotOrder) > 0 {
			now := time.Now()
			// Prefer any slot with commit=true first.
			commitIdx := -1
			for i, k := range q.slotOrder {
				if sl := q.slots[k]; sl != nil && sl.commit {
					commitIdx = i
					break
				}
			}
			if commitIdx >= 0 {
				k := q.slotOrder[commitIdx]
				q.slotOrder = append(q.slotOrder[:commitIdx], q.slotOrder[commitIdx+1:]...)
				sl := q.slots[k]
				delete(q.slots, k)
				q.mu.Unlock()

				err := runItem(context.Background(), sl.fn)
				q.mu.Lock()
				q.lastWrite = time.Now()
				q.mu.Unlock()
				if sl.waiter != nil {
					sl.waiter <- err
				}
				continue
			}

			wait := q.waitRemaining(now)
			if wait <= 0 {
				k := q.slotOrder[0]
				q.slotOrder = q.slotOrder[1:]
				sl := q.slots[k]
				delete(q.slots, k)
				q.mu.Unlock()

				_ = runItem(context.Background(), sl.fn)
				q.mu.Lock()
				q.lastWrite = time.Now()
				q.mu.Unlock()
				continue
			}

			q.mu.Unlock()
			if timer == nil {
				timer = time.NewTimer(wait)
			} else {
				stopTimer()
				timer.Reset(wait)
			}
			select {
			case <-timer.C:
			case <-q.wake:
			}
			continue
		}

		q.mu.Unlock()
		<-q.wake
	}
}

func (q *DeviceQueue) waitRemaining(now time.Time) time.Duration {
	if q.lastWrite.IsZero() {
		return 0
	}
	elapsed := now.Sub(q.lastWrite)
	if elapsed >= q.minInterval {
		return 0
	}
	return q.minInterval - elapsed
}

func runItem(ctx context.Context, fn func(context.Context) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return model.NewError(model.ErrGATTTimeout, err.Error())
		}
		return err
	}
	return fn(ctx)
}

// FrameLog is a bounded thread-safe diagnostic ring buffer for TX/RX traffic.
type FrameLog struct {
	mu       sync.RWMutex
	capacity int
	frames   []model.DiagFrame
	onFrame  func(model.DiagFrame)
}

// NewFrameLog creates a ring buffer keeping up to capacity most recent frames.
func NewFrameLog(capacity int, onFrame func(model.DiagFrame)) *FrameLog {
	if capacity <= 0 {
		capacity = 50
	}
	return &FrameLog{
		capacity: capacity,
		frames:   make([]model.DiagFrame, 0, capacity),
		onFrame:  onFrame,
	}
}

// Record stores a diagnostic frame (newest first) and forwards it to onFrame.
func (l *FrameLog) Record(deviceID, dir, char string, payload []byte, isJSON bool, note string) {
	hexOrJSON := FormatHex(payload)
	if isJSON {
		hexOrJSON = string(payload)
	}
	fr := model.DiagFrame{
		TS:       time.Now().UnixMilli(),
		DeviceID: deviceID,
		Dir:      dir,
		Char:     char,
		Hex:      hexOrJSON,
		JSON:     isJSON,
		Note:     note,
	}
	l.mu.Lock()
	l.frames = append([]model.DiagFrame{fr}, l.frames...)
	if len(l.frames) > l.capacity {
		l.frames = l.frames[:l.capacity]
	}
	cb := l.onFrame
	l.mu.Unlock()
	if cb != nil {
		cb(fr)
	}
}

// ForDevice returns up to limit frames for a specific device (newest first).
func (l *FrameLog) ForDevice(deviceID string, limit int) []model.DiagFrame {
	l.mu.RLock()
	defer l.mu.RUnlock()
	if limit <= 0 {
		limit = l.capacity
	}
	out := make([]model.DiagFrame, 0, min(limit, len(l.frames)))
	for _, f := range l.frames {
		if f.DeviceID == deviceID {
			out = append(out, f)
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}
