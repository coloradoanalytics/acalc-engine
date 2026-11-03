// Package engine is the engine-agnostic Acalc local calculation service.
package engine

import (
	"context"
	"sync"
)

type App struct {
	Config               Config
	Settings             *Store
	Jobs                 *Jobs
	History              *History
	StartedAt, FormToken string
	mu                   sync.Mutex
	uiSecret             string
	engines              map[string]*Engine
	order                []string
	ctx                  context.Context
	cancel               context.CancelFunc
	drivers              sync.WaitGroup
	inventoryMu          sync.Mutex
	inventory            EngineInventory
}

func NewApp(c Config, s *Store, h *History) *App {
	ctx, cancel := context.WithCancel(context.Background())
	a := &App{Config: c, Settings: s, Jobs: NewJobs(), History: h, StartedAt: now(), FormToken: secret(""), uiSecret: secret(""), engines: map[string]*Engine{}, ctx: ctx, cancel: cancel}
	a.SyncEngines()
	return a
}
func (a *App) SyncEngines() {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.Settings.Get()
	for name, e := range a.engines {
		if s.engine(name) == nil {
			e.Stop("removed from settings")
			delete(a.engines, name)
		}
	}
	a.order = nil
	for _, spec := range s.Engines {
		if e := a.engines[spec.Name]; e != nil {
			e.Update(spec)
		} else {
			a.engines[spec.Name] = NewEngine(spec)
		}
		a.order = append(a.order, spec.Name)
	}
}
func (a *App) Engine(name string) *Engine { a.mu.Lock(); defer a.mu.Unlock(); return a.engines[name] }
func (a *App) Engines() []*Engine {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]*Engine, 0, len(a.order))
	for _, name := range a.order {
		out = append(out, a.engines[name])
	}
	return out
}

// FoundEngines omits configured engines whose program is not installed. Absence
// is not a fault: such entries are kept in settings but are not reported.
func (a *App) FoundEngines() []*Engine {
	found := []*Engine{}
	for _, e := range a.Engines() {
		if e.found() {
			found = append(found, e)
		}
	}
	return found
}

// Shutdown refuses new jobs and propagates cancellation; Close also stops engines.
func (a *App) Shutdown() { a.Jobs.Shutdown(); a.cancel() }
func (a *App) Close() {
	a.Shutdown()
	for _, e := range a.Engines() {
		e.Stop("acalc-engine is stopping")
	}
	a.drivers.Wait()
}
