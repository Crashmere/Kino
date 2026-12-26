package media

import (
	"context"
	"sync"
	"time"
)

// GPUManager coordinates RTX 3070 concurrency slots across live transcoding (max 2)
// and background encoding/sprites (max 1, yielding to live playback).
type GPUManager struct {
	mu          sync.Mutex
	liveMax     int
	bgMax       int
	liveSlots   map[string]liveSlot
	bgUsed      int
	yieldNotify chan struct{}
}

type liveSlot struct {
	id       string
	lastSeen time.Time
	cancelFn func()
}

func NewGPUManager(liveMax int) *GPUManager {
	if liveMax <= 0 {
		liveMax = 2
	}
	return &GPUManager{
		liveMax:     liveMax,
		bgMax:       1,
		liveSlots:   map[string]liveSlot{},
		yieldNotify: make(chan struct{}, 1),
	}
}

func (g *GPUManager) SetLiveMax(n int) {
	if n < 1 {
		n = 1
	}
	if n > 8 {
		n = 8
	}
	g.mu.Lock()
	g.liveMax = n
	g.mu.Unlock()
}

func (g *GPUManager) AcquireLive(sessionID string, onEvict func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, exists := g.liveSlots[sessionID]; exists {
		s := g.liveSlots[sessionID]
		s.lastSeen = time.Now()
		s.cancelFn = onEvict
		g.liveSlots[sessionID] = s
		return
	}
	for len(g.liveSlots) >= g.liveMax {
		var oldestID string
		var oldestTime time.Time
		for id, sl := range g.liveSlots {
			if oldestID == "" || sl.lastSeen.Before(oldestTime) {
				oldestID = id
				oldestTime = sl.lastSeen
			}
		}
		if oldestID == "" {
			break
		}
		evicted := g.liveSlots[oldestID]
		delete(g.liveSlots, oldestID)
		if evicted.cancelFn != nil {
			go evicted.cancelFn()
		}
	}
	g.liveSlots[sessionID] = liveSlot{id: sessionID, lastSeen: time.Now(), cancelFn: onEvict}
}

func (g *GPUManager) TouchLive(sessionID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if sl, ok := g.liveSlots[sessionID]; ok {
		sl.lastSeen = time.Now()
		g.liveSlots[sessionID] = sl
	}
}

func (g *GPUManager) ReleaseLive(sessionID string) {
	g.mu.Lock()
	delete(g.liveSlots, sessionID)
	g.mu.Unlock()
	select {
	case g.yieldNotify <- struct{}{}:
	default:
	}
}

func (g *GPUManager) HasActiveLive() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.liveSlots) > 0
}

// AcquireBackground waits until background slot is free and no live transcoding is active.
func (g *GPUManager) AcquireBackground(ctx context.Context) error {
	for {
		g.mu.Lock()
		if g.bgUsed < g.bgMax && len(g.liveSlots) == 0 {
			g.bgUsed++
			g.mu.Unlock()
			return nil
		}
		g.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-g.yieldNotify:
		case <-time.After(2 * time.Second):
		}
	}
}

func (g *GPUManager) ReleaseBackground() {
	g.mu.Lock()
	if g.bgUsed > 0 {
		g.bgUsed--
	}
	g.mu.Unlock()
	select {
	case g.yieldNotify <- struct{}{}:
	default:
	}
}

func (g *GPUManager) Telemetry() (liveUsed, liveMax, bgUsed, bgMax int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.liveSlots), g.liveMax, g.bgUsed, g.bgMax
}
