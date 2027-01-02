package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"supervisord/process"
	"supervisord/types"
)

func TestReloadKeepsChangedProgram(t *testing.T) {
	file := filepath.Join(t.TempDir(), "supervisord.conf")
	write := func(command string) {
		content := "[program:web]\ncommand=" + command + "\nautostart=false\n"
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("sleep 1")
	s := NewSupervisor(file)
	if err := s.Reload(RestartChanged); err != nil {
		t.Fatal(err)
	}
	write("sleep 2")
	if err := s.Reload(RestartChanged); err != nil {
		t.Fatal(err)
	}
	p := s.procMgr.Find("web")
	if p == nil {
		t.Fatal("changed program disappeared after reload")
	}
	if got := p.Config().GetString("command", ""); got != "sleep 2" {
		t.Fatalf("command not updated: %q", got)
	}
}

func TestBulkStartSkipsCronPrograms(t *testing.T) {
	s, _ := newCronTestSupervisor(t)
	api := NewCronAPI(s, true).CreateHandler()
	if w := call(api, "PUT", "/cron/job", `{"schedule":"@yearly","command":"sleep 5"}`); w.Code != http.StatusOK {
		t.Fatal(w.Body)
	}
	var all struct{ ProcessStatuses []types.ProcessStatus }
	if err := s.StartAllProcesses(nil, &struct {
		Wait bool `default:"true"`
	}{}, &all); err != nil {
		t.Fatal(err)
	}
	var one struct{ Success bool }
	if err := s.StartProcess(nil, &StartProcessArgs{Name: "job:*"}, &one); err != nil {
		t.Fatal(err)
	}
	if _, triggered := s.procMgr.Find("job").LastTrigger(); triggered || s.procMgr.Find("job").GetState() != process.Stopped {
		t.Fatal("bulk start ran the cron job")
	}
}

func TestUpdateDoesNotInterruptRun(t *testing.T) {
	s, _ := newCronTestSupervisor(t)
	api := NewCronAPI(s, true).CreateHandler()
	put := func(body string) {
		t.Helper()
		if w := call(api, "PUT", "/cron/job", body); w.Code != http.StatusOK {
			t.Fatal(w.Body)
		}
	}
	put(`{"schedule":"@yearly","command":"sleep 30"}`)
	p := s.procMgr.Find("job")
	defer p.Stop(true)
	p.RunScheduled()
	for deadline := time.Now().Add(5 * time.Second); !p.IsRunning(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("not running")
		}
	}
	pid := p.GetPid()

	put(`{"schedule":"@monthly","command":"sleep 31"}`)
	if s.procMgr.Find("job") != p || !p.IsRunning() || p.GetPid() != pid {
		t.Fatal("update interrupted the running job")
	}
	entry, _ := s.activeConfig.GetEntry("job")
	if p.CronSchedule() != "@monthly" || entry.GetString("command", "") != "sleep 31" {
		t.Fatal("new settings not applied")
	}
}

func TestLogFileSystem(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"app.log", "app.log.1", "app.err", "secret.txt", "app.log.bak"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	logs, ok := newLogFileSystem(filepath.Join(dir, "app.log")+",/dev/stdout", filepath.Join(dir, "app.err"))
	if !ok {
		t.Fatal("no log file system")
	}
	server := httptest.NewServer(http.FileServer(logs))
	defer server.Close()
	get := func(path string) (int, string) {
		resp, err := http.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	for _, path := range []string{"/app.log", "/app.log.1", "/app.err"} {
		if code, _ := get(path); code != http.StatusOK {
			t.Errorf("%s: %d", path, code)
		}
	}
	for _, path := range []string{"/secret.txt", "/app.log.bak", "/../secret.txt"} {
		if code, _ := get(path); code != http.StatusNotFound {
			t.Errorf("%s: %d", path, code)
		}
	}
	if _, listing := get("/"); strings.Contains(listing, "secret") || !strings.Contains(listing, "app.log.1") {
		t.Errorf("listing: %s", listing)
	}
	if _, ok := newLogFileSystem("/dev/stdout", "AUTO"); ok {
		t.Error("devices must not be served")
	}
}
