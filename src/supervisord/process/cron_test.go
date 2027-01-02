package process

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"supervisord/config"
)

func loadProgram(t *testing.T, body string) *config.Entry {
	t.Helper()
	file := filepath.Join(t.TempDir(), "supervisord.conf")
	if err := os.WriteFile(file, []byte("[program:job]\n"+body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.NewConfig(file)
	if _, err := cfg.Load(); err != nil {
		t.Fatal(err)
	}
	entry, ok := cfg.GetEntry("job")
	if !ok {
		t.Fatal("program not loaded")
	}
	return entry
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(8 * time.Second); !cond(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
	}
}

func lines(path string) int {
	b, _ := os.ReadFile(path)
	return strings.Count(string(b), "\n")
}

func idle(p *Process) func() bool {
	return func() bool { return !p.isStarting() && !p.IsRunning() }
}

func TestParseSchedule(t *testing.T) {
	for _, spec := range []string{"*/5 * * * *", "0 */5 * * * *", "@daily", "@every 2s"} {
		if _, err := ParseSchedule(spec); err != nil {
			t.Errorf("%q: %v", spec, err)
		}
	}
	for _, spec := range []string{"", "* * *", "61 * * * *"} {
		if _, err := ParseSchedule(spec); err == nil {
			t.Errorf("%q should be rejected", spec)
		}
	}
}

func TestCronFollowsProgramLifecycle(t *testing.T) {
	pm := NewManager()
	proc := pm.CreateProcess("supervisord", loadProgram(t, "command=true\ncron=0 3 * * *\n"))
	if _, ok := pm.NextRun("job"); !ok {
		t.Fatal("program should be scheduled")
	}
	pm.Remove("job")
	if _, ok := pm.NextRun("job"); ok {
		t.Fatal("removed program is still scheduled")
	}
	if proc.RunScheduled() {
		t.Fatal("removed program must not run")
	}
	if n := len(pm.cron.cron.Entries()); n != 0 {
		t.Fatalf("%d cron entries left", n)
	}
}

func TestShutdownStopsScheduling(t *testing.T) {
	pm := NewManager()
	proc := pm.CreateProcess("supervisord", loadProgram(t, "command=true\ncron=@every 1s\n"))
	pm.StopAllProcesses()
	if _, ok := pm.NextRun("job"); ok {
		t.Fatal("still scheduled after shutdown")
	}
	if proc.RunScheduled() {
		t.Fatal("must not run after shutdown")
	}
}

// short jobs run again on every tick, also with oneshot=true
func TestScheduledRunRepeats(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out")
	pm := NewManager()
	proc := pm.CreateProcess("supervisord", loadProgram(t,
		"command=sh -c 'echo x >> "+out+"'\ncron=@every 1s\noneshot=true\n"))
	defer pm.Remove("job")
	waitFor(t, func() bool { return lines(out) >= 3 })
	if _, ok := proc.LastTrigger(); !ok {
		t.Fatal("last trigger not recorded")
	}
}

func TestFailedRunIsNotRestarted(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out")
	proc := NewProcess("supervisord", loadProgram(t,
		"command=sh -c 'echo x >> "+out+"; exit 1'\ncron=@yearly\n"), nil)
	proc.RunScheduled()
	waitFor(t, idle(proc))
	if n := lines(out); n != 1 {
		t.Fatalf("expected 1 run, got %d", n)
	}
}

func TestOverlapSkippedAndTimeout(t *testing.T) {
	proc := NewProcess("supervisord", loadProgram(t, "command=sleep 30\ncron=@yearly\ncron_timeout=1\n"), nil)
	if !proc.RunScheduled() {
		t.Fatal("first run not started")
	}
	if proc.RunScheduled() {
		t.Fatal("overlapping run must be skipped")
	}
	waitFor(t, proc.IsRunning)
	waitFor(t, idle(proc))
}

func TestAutoStartDefaults(t *testing.T) {
	for body, want := range map[string]bool{
		"command=true\n":                               true,
		"command=true\ncron=@yearly\n":                 false,
		"command=true\ncron=@yearly\nautostart=true\n": true,
	} {
		if got := NewProcess("supervisord", loadProgram(t, body), nil).isAutoStart(); got != want {
			t.Errorf("%q: autostart=%v, want %v", body, got, want)
		}
	}
}

// autostart=true means once at startup, not again on every reload
func TestAutoStartRunsCronProgramOnce(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out")
	pm := NewManager()
	proc := pm.CreateProcess("supervisord", loadProgram(t,
		"command=sh -c 'echo x >> "+out+"'\ncron=@yearly\nautostart=true\n"))
	defer pm.Remove("job")
	pm.StartAutoStartPrograms()
	waitFor(t, func() bool { return lines(out) == 1 && idle(proc)() })
	pm.StartAutoStartPrograms()
	time.Sleep(500 * time.Millisecond)
	if n := lines(out); n != 1 {
		t.Fatalf("expected 1 run, got %d", n)
	}
}

// a child ignoring TERM must not keep a timed-out run active
func TestTimeoutKillsChildren(t *testing.T) {
	proc := NewProcess("supervisord", loadProgram(t,
		"command=sh -c 'sh -c \"trap \\\"\\\" TERM; sleep 30\"; true'\ncron=@yearly\ncron_timeout=1\nstopwaitsecs=1\n"), nil)
	proc.RunScheduled()
	waitFor(t, proc.IsRunning)
	waitFor(t, idle(proc))
	if !proc.RunScheduled() {
		t.Fatal("next run is blocked")
	}
	proc.Stop(true)
}
