package main

import (
	"net/http"
	"supervisord/logger"

	"github.com/gorilla/mux"
)

// Logtail tails the process log through http interface
type Logtail struct {
	router     *mux.Router
	supervisor *Supervisor
}

// NewLogtail creates a Logtail object
func NewLogtail(supervisor *Supervisor) *Logtail {
	return &Logtail{router: mux.NewRouter(), supervisor: supervisor}
}

// CreateHandler creates http handlers to process the program stdout and stderr through http interface
func (lt *Logtail) CreateHandler() http.Handler {
	lt.router.HandleFunc("/logtail/{program}/stdout", lt.getStdoutLog).Methods("GET")
	lt.router.HandleFunc("/logtail/{program}/stderr", lt.getStderrLog).Methods("GET")
	return lt.router
}

func (lt *Logtail) getStdoutLog(w http.ResponseWriter, req *http.Request) {
	lt.getLog("stdout", w, req)
}

func (lt *Logtail) getStderrLog(w http.ResponseWriter, req *http.Request) {
	lt.getLog("stderr", w, req)
}

func (lt *Logtail) getLog(logType string, w http.ResponseWriter, req *http.Request) {
	vars := mux.Vars(req)
	program := vars["program"]
	procMgr := lt.supervisor.GetManager()
	proc := procMgr.Find(program)

	if proc == nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	compositeLogger, ok := proc.LogStream(logType).(*logger.CompositeLogger)
	flusher, canFlush := w.(http.Flusher)
	if !ok || !canFlush {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	// subscribe before reading the tail, so that nothing is lost in between
	ch := make(chan []byte, 100)
	chanLogger := logger.NewChanLogger(ch)
	compositeLogger.AddLogger(chanLogger)
	defer func() {
		compositeLogger.RemoveLogger(chanLogger)
		_ = chanLogger.Close()
	}()

	// not every logger can be read back (e.g. /dev/stdout)
	tail, err := compositeLogger.ReadLog(-1600, 0)
	if err != nil {
		tail = ""
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(tail))
	flusher.Flush()

	// an idle program produces nothing more, and its logger is already closed
	if !proc.IsRunning() {
		return
	}
	for {
		select {
		case <-req.Context().Done():
			return
		case text, open := <-ch:
			if !open {
				return
			}
			if _, err := w.Write(text); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
