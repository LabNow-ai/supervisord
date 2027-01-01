package process

import (
	"fmt"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
)

// cronParser accepts 5 fields, 6 fields (leading seconds) and descriptors
// such as "@daily" or "@every 1m".
var cronParser = cron.NewParser(cron.SecondOptional | cron.Minute | cron.Hour |
	cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

// ParseSchedule validates a cron expression
func ParseSchedule(spec string) (cron.Schedule, error) {
	schedule, err := cronParser.Parse(spec)
	if err != nil {
		return nil, fmt.Errorf("bad cron expression %q: %w", spec, err)
	}
	return schedule, nil
}

// cronManager is the registry of scheduled programs: one entry per program name
type cronManager struct {
	mu      sync.Mutex
	cron    *cron.Cron
	ids     map[string]cron.EntryID
	stopped bool
}

func newCronManager() *cronManager {
	return &cronManager{ids: make(map[string]cron.EntryID)}
}

// set adds or replaces the schedule of a program
func (m *cronManager) set(name, spec string, run func()) error {
	schedule, err := ParseSchedule(spec)

	m.mu.Lock()
	defer m.mu.Unlock()
	m.removeLocked(name)
	if err != nil {
		return err
	}
	if m.stopped {
		return nil
	}
	if m.cron == nil {
		m.cron = cron.New(cron.WithParser(cronParser),
			cron.WithChain(cron.Recover(cron.DefaultLogger)))
		m.cron.Start()
	}
	m.ids[name] = m.cron.Schedule(schedule, cron.FuncJob(run))
	return nil
}

func (m *cronManager) remove(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.removeLocked(name)
}

func (m *cronManager) removeLocked(name string) {
	if id, ok := m.ids[name]; ok {
		m.cron.Remove(id)
		delete(m.ids, name)
	}
}

// next returns the next activation time of a scheduled program
func (m *cronManager) next(name string) (time.Time, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.ids[name]
	if !ok {
		return time.Time{}, false
	}
	return m.cron.Entry(id).Next, true
}

// stop permanently stops the scheduler, used on shutdown
func (m *cronManager) stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopped = true
	m.ids = make(map[string]cron.EntryID)
	if m.cron != nil {
		m.cron.Stop()
	}
}
