package main

import (
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"supervisord/process"
)

// freeAddr avoids reusing a port: a kept-alive connection would reach the old server
func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

// updateEnv runs the real "ctl update" client against a supervisor over XML-RPC
type updateEnv struct {
	t    *testing.T
	s    *Supervisor
	file string
}

func newUpdateEnv(t *testing.T, content string) *updateEnv {
	t.Helper()
	e := &updateEnv{t: t, file: filepath.Join(t.TempDir(), "supervisord.conf")}
	e.write(content)
	e.s = NewSupervisor(e.file)
	if err := e.s.Reload(RestartChanged); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	addr := freeAddr(t)
	go e.s.xmlRPC.StartInetHTTPServer("", "", addr, e.s, nil, func() { close(started) })
	<-started

	url, configuration := ctlCommand.ServerURL, options.Configuration
	ctlCommand.ServerURL = "http://" + addr
	t.Cleanup(func() {
		ctlCommand.ServerURL, options.Configuration = url, configuration
		e.s.procMgr.StopAllProcesses()
		e.s.xmlRPC.Stop()
	})
	return e
}

func (e *updateEnv) write(content string) {
	e.t.Helper()
	if err := os.WriteFile(e.file, []byte(content), 0o600); err != nil {
		e.t.Fatal(err)
	}
}

func (e *updateEnv) update(content string, groups ...string) {
	e.t.Helper()
	e.write(content)
	cmd := &UpdateCommand{}
	cmd.Args.Groups = groups
	if err := cmd.Execute(nil); err != nil {
		e.t.Fatal(err)
	}
}

// programs lists "group:name" of all managed programs
func (e *updateEnv) programs() string {
	var names []string
	e.s.procMgr.ForEachProcess(func(p *process.Process) { names = append(names, p.GetGroup()+":"+p.GetName()) })
	slices.Sort(names)
	return strings.Join(names, " ")
}

func (e *updateEnv) pid(name string) int {
	e.t.Helper()
	p := e.s.procMgr.Find(name)
	if p == nil {
		e.t.Fatalf("no program %s, have %s", name, e.programs())
	}
	for deadline := time.Now().Add(5 * time.Second); !p.IsRunning(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			e.t.Fatalf("%s is not running", name)
		}
	}
	return p.GetPid()
}

func section(name, seconds string, extra ...string) string {
	return "[program:" + name + "]\ncommand=sleep " + seconds + "\nstartsecs=0\n" + strings.Join(extra, "") + "\n"
}

func TestCtlUpdateGroups(t *testing.T) {
	group := "[group:g]\nprograms=a,b\n"
	e := newUpdateEnv(t, section("a", "30")+section("b", "30")+section("solo", "30")+group)
	a, b, solo := e.pid("a"), e.pid("b"), e.pid("solo")

	// nothing changed: nothing is restarted
	e.update(section("a", "30") + section("b", "30") + section("solo", "30") + group)
	if e.pid("a") != a || e.pid("b") != b || e.pid("solo") != solo {
		t.Fatal("update without changes restarted programs")
	}

	// a setting of a program inside a group changes: the group is restarted, others are not
	changed := section("a", "31") + section("b", "30") + section("solo", "30") + group
	e.update(changed)
	if e.pid("a") == a || e.pid("b") == b || e.pid("solo") != solo {
		t.Fatal("the changed group, and only it, must be restarted")
	}
	if got := e.s.procMgr.Find("a").Config().GetString("command", ""); got != "sleep 31" {
		t.Fatalf("command not applied: %s", got)
	}
	a = e.pid("a")
	e.update(changed)
	if e.pid("a") != a {
		t.Fatal("the same change was applied twice")
	}

	// a standalone program moves into the group
	e.update(section("a", "31") + section("b", "30") + section("solo", "30") + "[group:g]\nprograms=a,b,solo\n")
	if got := e.programs(); got != "g:a g:b g:solo" {
		t.Fatal(got)
	}
	e.pid("solo")

	// one program is deleted, one moves out again
	e.update(section("a", "31") + section("solo", "30") + "[group:g]\nprograms=a\n")
	if got := e.programs(); got != "g:a solo:solo" {
		t.Fatal(got)
	}
	e.pid("solo")

	// the group is dissolved
	e.update(section("a", "31") + section("solo", "30"))
	if got := e.programs(); got != "a:a solo:solo" {
		t.Fatal(got)
	}
	e.pid("a")
}

func TestCtlUpdateAddedAndSelectedGroups(t *testing.T) {
	e := newUpdateEnv(t, section("a", "30")+section("c", "30"))
	c := e.pid("c")

	// a new group starts what would start on boot, cron programs and autostart=false stay idle
	added := section("web", "30") + section("manual", "30", "autostart=false\n") +
		section("job", "30", "cron=@yearly\n") + "[group:app]\nprograms=web,manual,job\n" +
		section("n", "30", "numprocs=2\nprocess_name=%(program_name)s_%(process_num)d\n")
	e.update(section("a", "30") + section("c", "30") + added)
	e.pid("web")
	e.pid("n_1")
	e.pid("n_2")
	for _, name := range []string{"manual", "job"} {
		if p := e.s.procMgr.Find(name); p == nil || p.GetState() != process.Stopped {
			t.Fatalf("%s must exist and stay stopped", name)
		}
	}

	// only the named group is applied
	a := e.pid("a")
	e.update(section("a", "31")+section("c", "31")+added, "a")
	if e.pid("a") == a || e.pid("c") != c {
		t.Fatal("only group a should be updated")
	}

	// a cron program inside a group is edited: applied, not executed
	e.update(section("a", "31") + section("c", "31") + strings.Replace(added, "@yearly", "@monthly", 1))
	job := e.s.procMgr.Find("job")
	if job.CronSchedule() != "@monthly" || len(job.History()) != 0 || job.GetState() != process.Stopped {
		t.Fatal("cron program must be updated without running")
	}

	// numprocs group removed
	e.update(section("a", "31") + section("c", "31"))
	if got := e.programs(); got != "a:a c:c" {
		t.Fatal(got)
	}
}
