//go:build !windows
// +build !windows

package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/ochinchina/go-daemon"
	log "github.com/sirupsen/logrus"
)

// Daemonize run this process in daemon mode
func Daemonize(logfile string, pidfile string, proc func()) {
	context := daemon.Context{LogFileName: logfile, PidFileName: pidfile}

	child, err := context.Reborn()
	if errors.Is(err, daemon.ErrWouldBlock) {
		// retrying without the pid file would start a second instance
		// logging is not set up in the parent process
		fmt.Fprintf(os.Stderr, "supervisord is already running, pid file %s is locked\n", pidfile)
		os.Exit(1)
	}
	if err != nil {
		context := daemon.Context{}
		child, err = context.Reborn()
		if err != nil {
			log.WithFields(log.Fields{"err": err}).Fatal("Unable to run")
		}
	}
	if child != nil {
		return
	}
	defer func() { _ = context.Release() }()
	proc()
}
