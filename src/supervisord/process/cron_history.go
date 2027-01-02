package process

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"time"

	log "github.com/sirupsen/logrus"
)

// Status and trigger of a cron run
const (
	RunRunning = "running"
	RunSuccess = "success"
	RunFailed  = "failed"
	RunTimeout = "timeout"
	RunStopped = "stopped"

	TriggerSchedule = "schedule"
	TriggerManual   = "manual"

	// runs kept per program, in memory only
	maxCronRuns = 20
	// a failure action running longer than this is killed
	failureActionTimeout = time.Minute
)

// CronRun is one run of a cron program
type CronRun struct {
	ID       int64      `json:"id"`
	Trigger  string     `json:"trigger"`
	Start    time.Time  `json:"start"`
	End      *time.Time `json:"end,omitempty"`
	Status   string     `json:"status"`
	ExitCode int        `json:"exit_code"` // -1 if the program never ran or was killed
}

// History returns the latest runs of a cron program, newest first
func (p *Process) History() []CronRun {
	p.historyLock.Lock()
	defer p.historyLock.Unlock()
	runs := slices.Clone(p.history)
	slices.Reverse(runs)
	return runs
}

// recordRunStart adds a run, unless it already finished and was recorded
func (p *Process) recordRunStart(run CronRun) {
	p.historyLock.Lock()
	defer p.historyLock.Unlock()
	if p.runIndexLocked(run.ID) < 0 {
		p.appendRunLocked(run)
	}
}

func (p *Process) runIndexLocked(id int64) int {
	return slices.IndexFunc(p.history, func(r CronRun) bool { return r.ID == id })
}

func (p *Process) appendRunLocked(run CronRun) {
	p.history = append(p.history, run)
	if n := len(p.history) - maxCronRuns; n > 0 {
		p.history = slices.Delete(p.history, 0, n)
	}
}

func (p *Process) command() *exec.Cmd {
	p.lock.RLock()
	defer p.lock.RUnlock()
	return p.cmd
}

// successCodes of a cron run: only 0, unless "exitcodes" says otherwise
// (the default of long running programs, "0,2", would hide failures)
func (p *Process) successCodes() []int {
	if p.config.HasParameter("exitcodes") {
		return p.getExitCodes()
	}
	return []int{0}
}

func (p *Process) finishCronRun(runID int64, trigger string, startedAt time.Time, previous *exec.Cmd) {
	end := time.Now()
	status, exitCode := RunFailed, -1

	cmd := p.command()
	ran := cmd != nil && cmd != previous && cmd.ProcessState != nil
	if ran {
		exitCode = cmd.ProcessState.ExitCode()
	}
	switch {
	case p.timedOutRun.Load() == runID:
		status = RunTimeout
	case p.stopByUser.Load():
		status = RunStopped
	case ran && slices.Contains(p.successCodes(), exitCode):
		status = RunSuccess
	}

	run := CronRun{ID: runID, Trigger: trigger, Start: startedAt, End: &end, Status: status, ExitCode: exitCode}
	p.historyLock.Lock()
	if i := p.runIndexLocked(runID); i >= 0 {
		p.history[i] = run
	} else {
		p.appendRunLocked(run)
	}
	p.historyLock.Unlock()

	if status != RunFailed && status != RunTimeout {
		return
	}
	logger := log.WithFields(log.Fields{"program": p.GetName(), "status": status, "exit_code": exitCode})
	logger.Warn("cron run failed")
	if action := p.config.GetStringExpression("cron_failure_action", ""); action != "" {
		go p.runFailureAction(action, status, exitCode)
	}
}

// runFailureAction runs the alerting command of a failed run. The run is
// described by environment variables.
func (p *Process) runFailureAction(action, status string, exitCode int) {
	logger := log.WithFields(log.Fields{"program": p.GetName(), "action": action})
	cmd, err := createCommand(action)
	if err == nil {
		cmd.Env = append(os.Environ(),
			"SUPERVISOR_PROCESS_NAME="+p.GetName(),
			"SUPERVISOR_GROUP_NAME="+p.GetGroup(),
			"CRON_STATUS="+status,
			"CRON_EXIT_CODE="+strconv.Itoa(exitCode))
		err = cmd.Start()
	}
	if err == nil {
		timer := time.AfterFunc(failureActionTimeout, func() { _ = cmd.Process.Kill() })
		defer timer.Stop()
		err = cmd.Wait()
	}
	if err != nil {
		logger.Error(fmt.Sprintf("cron_failure_action failed: %v", err))
	}
}
