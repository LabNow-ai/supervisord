package process

import (
	"time"

	log "github.com/sirupsen/logrus"
)

// CronSchedule returns the cron expression of the program, "" if not scheduled
func (p *Process) CronSchedule() string {
	return p.config.GetString("cron", "")
}

func (p *Process) isCronProgram() bool {
	return p.config.IsProgram() && p.CronSchedule() != ""
}

// RunScheduled starts one run of a cron program. It returns false if the run
// was skipped because the previous one is still active or the program was removed.
//
// If "cron_timeout" (seconds, counted from the trigger) is set, a run that
// exceeds it is stopped.
func (p *Process) RunScheduled() bool {
	p.scheduleLock.Lock()
	defer p.scheduleLock.Unlock()

	logger := log.WithFields(log.Fields{"program": p.GetName()})
	if p.retired.Load() {
		return false
	}

	// a cron run must start even if a "oneshot" program already has an exit code
	runID, ok := p.start(false, true)
	if !ok {
		logger.Warn("skip scheduled run: previous run is still active")
		return false
	}
	p.lastTrigger.Store(time.Now().UnixNano())

	if timeout := p.config.GetInt("cron_timeout", 0); timeout > 0 {
		time.AfterFunc(time.Duration(timeout)*time.Second, func() {
			p.stopIfStillRunning(runID)
		})
	}
	return true
}

// stopIfStillRunning stops the program only if the run identified by runID is still active
func (p *Process) stopIfStillRunning(runID int64) {
	p.scheduleLock.Lock()
	defer p.scheduleLock.Unlock()

	if p.runID.Load() != runID || !(p.isStarting() || p.IsRunning()) {
		return
	}
	log.WithFields(log.Fields{"program": p.GetName()}).Warn("cron_timeout exceeded, stopping the program")
	p.Stop(false)
}

func (p *Process) isStarting() bool {
	p.lock.RLock()
	defer p.lock.RUnlock()
	return p.inStart
}

// LastTrigger returns the time of the last scheduled or manually triggered run
func (p *Process) LastTrigger() (time.Time, bool) {
	n := p.lastTrigger.Load()
	if n == 0 {
		return time.Time{}, false
	}
	return time.Unix(0, n), true
}

// retire prevents any further scheduled run of a removed program
func (p *Process) retire() {
	p.scheduleLock.Lock()
	defer p.scheduleLock.Unlock()
	p.retired.Store(true)
}
