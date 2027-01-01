package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"supervisord/config"
	"supervisord/process"
)

func newCronTestSupervisor(t *testing.T) (*Supervisor, string) {
	t.Helper()
	dir := t.TempDir()
	jobs := filepath.Join(dir, "cron.d")
	if err := os.Mkdir(jobs, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "supervisord.conf")
	content := "[supervisord]\ncron_conf_dir=cron.d\n[include]\nfiles=cron.d/*.conf\n[program:web]\ncommand=sleep 1\n"
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.NewConfig(file)
	if _, err := cfg.Load(); err != nil {
		t.Fatal(err)
	}
	return &Supervisor{activeConfig: cfg, procMgr: process.NewManager()}, jobs
}

func call(h http.Handler, method, url, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, url, strings.NewReader(body)))
	return w
}

func TestCronAPI(t *testing.T) {
	s, jobs := newCronTestSupervisor(t)
	file := filepath.Join(jobs, "cron-backup.conf")
	const job = `{"schedule":"0 2 * * *","command":"sh -c 'true'","timeout":60}`

	open := NewCronAPI(s, false).CreateHandler()
	if w := call(open, "PUT", "/cron/backup", job); w.Code != http.StatusForbidden {
		t.Fatalf("without auth: %d %s", w.Code, w.Body)
	}

	api := NewCronAPI(s, true).CreateHandler()
	expect := func(method, url, body string, status int) string {
		t.Helper()
		w := call(api, method, url, body)
		if w.Code != status {
			t.Fatalf("%s %s: got %d want %d: %s", method, url, w.Code, status, w.Body)
		}
		return w.Body.String()
	}

	expect("PUT", "/cron/backup", job, http.StatusOK)
	if list := expect("GET", "/cron/list", "", http.StatusOK); !strings.Contains(list, `"name":"backup"`) || !strings.Contains(list, "next_run") {
		t.Fatalf("unexpected list: %s", list)
	}
	expect("PUT", "/cron/backup", `{"schedule":"@hourly","command":"true"}`, http.StatusOK)
	if b, _ := os.ReadFile(file); !strings.Contains(string(b), "cron=@hourly") {
		t.Fatalf("not updated: %s", b)
	}

	// protected and invalid input
	expect("PUT", "/cron/web", job, http.StatusConflict)
	expect("PUT", "/cron/a.b", job, http.StatusBadRequest)
	expect("PUT", "/cron/x", `{"schedule":"bad","command":"true"}`, http.StatusBadRequest)
	expect("PUT", "/cron/x", `{"schedule":"@daily","command":"true\nuser=root"}`, http.StatusBadRequest)
	expect("PUT", "/cron/x", `{"schedule":"@daily","command":"echo a ; echo b"}`, http.StatusBadRequest)
	if _, err := os.Stat(filepath.Join(jobs, "cron-x.conf")); !os.IsNotExist(err) {
		t.Fatal("rejected job left a file behind")
	}

	expect("DELETE", "/cron/web", "", http.StatusNotFound)
	expect("DELETE", "/cron/backup", "", http.StatusOK)
	if s.procMgr.Find("backup") != nil {
		t.Fatal("job still registered")
	}
}
