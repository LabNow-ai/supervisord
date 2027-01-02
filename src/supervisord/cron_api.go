package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/gorilla/mux"
	log "github.com/sirupsen/logrus"
	"supervisord/config"
	"supervisord/process"
)

// CronAPI is the REST interface of scheduled programs.
//
// Jobs created through it are stored as "<cron_conf_dir>/cron-<name>.conf", so the
// configuration files stay the single source of truth. Creating and deleting
// jobs executes arbitrary commands, therefore it is only enabled if
// "cron_conf_dir" is set in [supervisord] AND the HTTP server requires a password.
type CronAPI struct {
	supervisor  *Supervisor
	authEnabled bool
}

// NewCronAPI creates the cron REST API
func NewCronAPI(supervisor *Supervisor, authEnabled bool) *CronAPI {
	return &CronAPI{supervisor: supervisor, authEnabled: authEnabled}
}

// CreateHandler creates the http handler of /cron/
func (ca *CronAPI) CreateHandler() http.Handler {
	router := mux.NewRouter()
	router.HandleFunc("/cron/list", ca.list).Methods("GET")
	router.HandleFunc("/cron/{name}/run", ca.run).Methods("POST")
	router.HandleFunc("/cron/{name}/history", ca.history).Methods("GET")
	router.HandleFunc("/cron/{name}", ca.put).Methods("PUT")
	router.HandleFunc("/cron/{name}", ca.delete).Methods("DELETE")
	return router
}

type cronJobInfo struct {
	Name        string           `json:"name"`
	Group       string           `json:"group"`
	Schedule    string           `json:"schedule"`
	State       string           `json:"state"`
	ExitStatus  int              `json:"exit_status"`
	NextRun     *time.Time       `json:"next_run,omitempty"`
	LastTrigger *time.Time       `json:"last_trigger,omitempty"`
	LastRun     *process.CronRun `json:"last_run,omitempty"`
}

func (ca *CronAPI) history(w http.ResponseWriter, r *http.Request) {
	name := mux.Vars(r)["name"]
	p := ca.supervisor.procMgr.Find(name)
	if p == nil || p.CronSchedule() == "" {
		writeError(w, http.StatusNotFound, fmt.Errorf("no cron program %q", name))
		return
	}
	runs := p.History()
	if runs == nil {
		runs = []process.CronRun{}
	}
	writeJSON(w, http.StatusOK, runs)
}

type cronJobSpec struct {
	Schedule  string `json:"schedule"`
	Command   string `json:"command"`
	Directory string `json:"directory,omitempty"`
	Timeout   int    `json:"timeout,omitempty"` // seconds, 0 = unlimited
}

var cronJobName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

func writeJSON(w http.ResponseWriter, status int, body interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func (ca *CronAPI) list(w http.ResponseWriter, _ *http.Request) {
	jobs := make([]cronJobInfo, 0)
	ca.supervisor.procMgr.ForEachProcess(func(p *process.Process) {
		if p.CronSchedule() == "" {
			return
		}
		job := cronJobInfo{
			Name:       p.GetName(),
			Group:      p.GetGroup(),
			Schedule:   p.CronSchedule(),
			State:      p.GetState().String(),
			ExitStatus: p.GetExitstatus(),
		}
		if next, ok := ca.supervisor.procMgr.NextRun(p.GetName()); ok {
			job.NextRun = &next
		}
		if last, ok := p.LastTrigger(); ok {
			job.LastTrigger = &last
		}
		if runs := p.History(); len(runs) > 0 {
			job.LastRun = &runs[0]
		}
		jobs = append(jobs, job)
	})
	writeJSON(w, http.StatusOK, jobs)
}

func (ca *CronAPI) run(w http.ResponseWriter, r *http.Request) {
	name := mux.Vars(r)["name"]
	p := ca.supervisor.procMgr.Find(name)
	if p == nil || p.CronSchedule() == "" {
		writeError(w, http.StatusNotFound, fmt.Errorf("no cron program %q", name))
		return
	}
	if !p.RunManual() {
		writeError(w, http.StatusConflict, fmt.Errorf("program %q is still running", name))
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"success": true})
}

// jobFile checks that job management is enabled and returns the file of a job.
// The caller must hold supervisor.lock.
func (ca *CronAPI) jobFile(name string) (string, int, error) {
	if !ca.authEnabled {
		return "", http.StatusForbidden, errors.New("job management requires username and password on the HTTP server")
	}
	dir := ""
	if entry, ok := ca.supervisor.activeConfig.GetSupervisord(); ok {
		dir = entry.GetString("cron_conf_dir", "")
	}
	if dir == "" {
		return "", http.StatusForbidden, errors.New("job management requires cron_conf_dir in [supervisord]")
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(ca.supervisor.activeConfig.GetConfigFileDir(), dir)
	}
	if !cronJobName.MatchString(name) {
		return "", http.StatusBadRequest, fmt.Errorf("invalid job name %q", name)
	}
	return filepath.Join(dir, "cron-"+name+".conf"), 0, nil
}

func (spec *cronJobSpec) validate() error {
	if strings.TrimSpace(spec.Command) == "" {
		return errors.New("command is required")
	}
	if spec.Timeout < 0 {
		return errors.New("timeout must not be negative")
	}
	for _, v := range []string{spec.Schedule, spec.Command, spec.Directory} {
		// a line break would inject extra keys or sections into the file
		if strings.IndexFunc(v, unicode.IsControl) >= 0 || strings.Contains(v, "%(") {
			return errors.New("control characters and %( expressions are not allowed")
		}
	}
	_, err := process.ParseSchedule(spec.Schedule)
	return err
}

func (spec *cronJobSpec) render(name string) string {
	content := fmt.Sprintf("[program:%s]\ncommand=%s\ncron=%s\nautostart=false\nautorestart=false\nstartsecs=0\ncron_timeout=%d\n",
		name, spec.Command, spec.Schedule, spec.Timeout)
	if spec.Directory != "" {
		content += fmt.Sprintf("directory=%s\n", spec.Directory)
	}
	return content
}

// writeFileAtomic never leaves a partly written file behind. The temporary name
// must not contain ".conf", which the [include] pattern would match.
func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".cron-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op once renamed
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// loadEntry reads the configuration back and checks the job survived unchanged,
// which also proves the file is covered by [include] and will survive a restart.
func (ca *CronAPI) loadEntry(name string, spec *cronJobSpec) (*config.Entry, error) {
	loaded := config.NewConfig(ca.supervisor.activeConfig.GetConfigFile())
	if _, err := loaded.Load(); err != nil {
		return nil, err
	}
	entry, ok := loaded.GetEntry(name)
	if !ok || !entry.IsProgram() {
		return nil, errors.New("job not loaded: is cron_conf_dir covered by [include] files?")
	}
	if entry.GetString("command", "") != spec.Command || entry.GetString("cron", "") != spec.Schedule ||
		entry.GetString("directory", "") != spec.Directory {
		return nil, errors.New("value cannot be stored unchanged in the configuration file")
	}
	return entry, nil
}

// applyJob creates a job, or updates it in place so that a run in progress is not
// interrupted. No other program is touched. The caller must hold supervisor.lock.
func (ca *CronAPI) applyJob(name string, entry *config.Entry) {
	s := ca.supervisor
	if proc := s.procMgr.Find(name); proc != nil {
		proc.UpdateConfig(entry)
		// after a reload the active configuration may hold another object
		s.activeConfig.AddEntry(proc.Config())
		s.procMgr.Reschedule(name)
		return
	}
	s.activeConfig.AddEntry(entry)
	s.procMgr.CreateProcess(s.GetSupervisorID(), entry)
}

// removeJob stops and forgets a job. The caller must hold supervisor.lock.
func (ca *CronAPI) removeJob(name string) {
	s := ca.supervisor
	if old := s.procMgr.Remove(name); old != nil {
		old.Stop(true)
	}
	s.activeConfig.RemoveProgram(name)
}

func (ca *CronAPI) put(w http.ResponseWriter, r *http.Request) {
	name := mux.Vars(r)["name"]
	var spec cronJobSpec
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&spec); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	ca.supervisor.lock.Lock()
	defer ca.supervisor.lock.Unlock()

	path, status, err := ca.jobFile(name)
	if err != nil {
		writeError(w, status, err)
		return
	}
	if err := spec.validate(); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	previous, err := os.ReadFile(path)
	existed := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if _, taken := ca.supervisor.activeConfig.GetEntry(name); taken && !existed {
		writeError(w, http.StatusConflict, fmt.Errorf("%q is defined elsewhere and not managed by this API", name))
		return
	}
	if err := writeFileAtomic(path, []byte(spec.render(name))); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	entry, err := ca.loadEntry(name, &spec)
	if err != nil {
		// roll back
		if existed {
			_ = writeFileAtomic(path, previous)
		} else {
			_ = os.Remove(path)
		}
		writeError(w, http.StatusBadRequest, err)
		return
	}
	ca.applyJob(name, entry)
	log.WithFields(log.Fields{"program": name, "cron": spec.Schedule}).Info("cron job saved through API")
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

func (ca *CronAPI) delete(w http.ResponseWriter, r *http.Request) {
	name := mux.Vars(r)["name"]

	ca.supervisor.lock.Lock()
	defer ca.supervisor.lock.Unlock()

	path, status, err := ca.jobFile(name)
	if err != nil {
		writeError(w, status, err)
		return
	}
	if err := os.Remove(path); err != nil {
		status = http.StatusInternalServerError
		if errors.Is(err, fs.ErrNotExist) {
			status = http.StatusNotFound
		}
		writeError(w, status, fmt.Errorf("cannot delete job %q: %w", name, err))
		return
	}
	ca.removeJob(name)
	log.WithFields(log.Fields{"program": name}).Info("cron job deleted through API")
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}
