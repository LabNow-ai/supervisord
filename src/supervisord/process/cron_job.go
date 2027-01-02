package process

import (
	"time"

	log "github.com/sirupsen/logrus"
	"supervisord/config"
)

// CronSchedule returns the cron expression of the program, "" if not scheduled
func (p *Process) CronSchedule() string {
	return p.config.GetString("cron", "")
}

func (p *Process) isCronProgram() bool {
	return p.config.IsProgram() && p.CronSchedule() != ""
}

// restartOnChange restarts the program after its files changed. An idle cron
// program is left alone, the next tick picks up the new files.
func (p *Process) restartOnChange() {
	if p.isCronProgram() && !p.isStarting() && !p.IsRunning() {
		return
	}
	p.Restart()
}

// Restart stops the program and starts it again. Stop returns before the
// goroutine of the old run is done, and Start is ignored until then.
func (p *Process) Restart() {
	p.Stop(true)
	for deadline := time.Now().Add(10 * time.Second); p.isStarting() && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	p.Start(true)
}

// UpdateConfig replaces the settings of the program in place. A run in progress
// continues, the new settings apply from the next start.
func (p *Process) UpdateConfig(entry *config.Entry) {
	p.config.Update(entry)
}

// Config returns the configuration entry the program was created with
func (p *Process) Config() *config.Entry {
	return p.config
}

// RunScheduled starts one run of a cron program. It returns false if the run
// was skipped because the previous one is still active or the program was removed.
//
// If "cron_timeout" (seconds, counted from the trigger) is set, a run that
// exceeds it is stopped.
func (p *Process) RunScheduled() bool {
	return p.runCronJob(TriggerSchedule)
}

// RunManual is RunScheduled for a run requested by a user
func (p *Process) RunManual() bool {
	return p.runCronJob(TriggerManual)
}

func (p *Process) runCronJob(trigger string) bool {
	p.scheduleLock.Lock()
	defer p.scheduleLock.Unlock()

	logger := log.WithFields(log.Fields{"program": p.GetName()})
	if p.retired.Load() {
		return false
	}

	// a cron run must start even if a "oneshot" program already has an exit code
	startedAt := time.Now()
	previous := p.command()
	runID, ok := p.start(false, true, func(runID int64) {
		p.finishCronRun(runID, trigger, startedAt, previous)
	})
	if !ok {
		logger.Warn("skip scheduled run: previous run is still active")
		return false
	}
	p.lastTrigger.Store(startedAt.UnixNano())
	p.recordRunStart(CronRun{ID: runID, Trigger: trigger, Start: startedAt, Status: RunRunning})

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
	p.timedOutRun.Store(runID)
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
