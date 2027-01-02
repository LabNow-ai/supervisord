package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// what "ctl update" does after editing a changed group
func TestRestartGroupLeavesCronPrograms(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "supervisord.conf")
	content := "[program:web]\ncommand=sleep 30\nstartsecs=0\n[program:job]\ncommand=sleep 30\ncron=@yearly\n" +
		"[group:app]\nprograms=web,job\n"
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	s := NewSupervisor(file)
	if err := s.Reload(RestartChanged); err != nil {
		t.Fatal(err)
	}
	web, job := s.procMgr.Find("web"), s.procMgr.Find("job")
	defer web.Stop(true)
	var reply struct{ Success bool }
	if err := s.RestartProcessGroupServices(nil, &struct{ Name string }{"app"}, &reply); err != nil {
		t.Fatal(err)
	}
	if !web.IsRunning() {
		t.Fatal("service not restarted")
	}
	if _, triggered := job.LastTrigger(); triggered || job.IsRunning() || len(job.History()) != 0 {
		t.Fatal("cron program was started")
	}
}

func TestRoutesRequireAuth(t *testing.T) {
	file := filepath.Join(t.TempDir(), "supervisord.conf")
	if err := os.WriteFile(file, []byte("[supervisord]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := NewSupervisor(file)
	if _, err := s.activeConfig.Load(); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	addr := "127.0.0.1:19877"
	go s.xmlRPC.StartInetHTTPServer("u", "p", addr, s, nil, func() { close(started) })
	<-started
	defer s.xmlRPC.Stop()

	for _, path := range []string{"/metrics", "/log", "/confFile", "/program/list", "/cron/list"} {
		resp, err := http.Get("http://" + addr + path)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: %d", path, resp.StatusCode)
		}
	}
}

// following a log returns the new output and ends with the program
func TestLogtailStreams(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "supervisord.conf")
	content := "[program:talk]\ncommand=sh -c 'echo first; sleep 1; echo second'\nautostart=false\nautorestart=false\n" +
		"startsecs=0\nstdout_logfile=" + filepath.Join(dir, "talk.log") + "\n"
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	s := NewSupervisor(file)
	if err := s.Reload(RestartChanged); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(NewLogtail(s).CreateHandler())
	defer server.Close()
	s.procMgr.Find("talk").Start(true)

	resp, err := http.Get(server.URL + "/logtail/talk/stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || !strings.Contains(string(body), "first") || !strings.Contains(string(body), "second") {
		t.Fatalf("body=%q err=%v", body, err)
	}
}
