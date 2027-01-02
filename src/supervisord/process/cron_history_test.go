package process

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func finished(p *Process, runs int) func() bool {
	return func() bool {
		h := p.History()
		return len(h) == runs && h[0].Status != RunRunning && idle(p)()
	}
}

func TestCronHistoryStatus(t *testing.T) {
	for name, tc := range map[string]struct {
		body   string
		status string
		exit   int
	}{
		"success":            {"command=true\n", RunSuccess, 0},
		"failure":            {"command=sh -c 'exit 3'\n", RunFailed, 3},
		"2 is a failure":     {"command=sh -c 'exit 2'\n", RunFailed, 2},
		"accepted exit code": {"command=sh -c 'exit 2'\nexitcodes=0,2\n", RunSuccess, 2},
		"cannot spawn":       {"command=/no/such/program\nstartretries=0\n", RunFailed, -1},
		"timeout":            {"command=sleep 30\ncron_timeout=1\n", RunTimeout, -1},
	} {
		t.Run(name, func(t *testing.T) {
			p := NewProcess("supervisord", loadProgram(t, tc.body+"cron=@yearly\n"), nil)
			if !p.RunManual() {
				t.Fatal("not started")
			}
			waitFor(t, finished(p, 1))
			run := p.History()[0]
			if run.Status != tc.status || run.ExitCode != tc.exit || run.Trigger != TriggerManual || run.End == nil {
				t.Fatalf("unexpected run: %+v", run)
			}
		})
	}
}

func TestCronHistoryIsBounded(t *testing.T) {
	p := NewProcess("supervisord", loadProgram(t, "command=true\ncron=@yearly\n"), nil)
	for range maxCronRuns + 3 {
		if !p.RunScheduled() {
			t.Fatal("not started")
		}
		waitFor(t, idle(p))
	}
	h := p.History()
	if len(h) != maxCronRuns || h[0].ID <= h[len(h)-1].ID || h[0].Trigger != TriggerSchedule {
		t.Fatalf("want %d runs newest first, got %d", maxCronRuns, len(h))
	}
}

func TestCronFailureAction(t *testing.T) {
	out := filepath.Join(t.TempDir(), "alert")
	p := NewProcess("supervisord", loadProgram(t, "command=sh -c 'exit 7'\ncron=@yearly\n"+
		"cron_failure_action=sh -c 'echo $SUPERVISOR_PROCESS_NAME $CRON_STATUS $CRON_EXIT_CODE > "+out+"'\n"), nil)
	p.RunScheduled()
	waitFor(t, func() bool {
		b, _ := os.ReadFile(out)
		return strings.TrimSpace(string(b)) == "job failed 7"
	})
}
