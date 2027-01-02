package main

import (
	"io/fs"
	"net/http"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// rotated files are "<name>.<n>" or "<name>.<timestamp>"
var logRotationSuffix = regexp.MustCompile(`^(\.\d+|\.\d{4}-\d{2}-\d{2}T\d{2}-\d{2}-\d{2})?$`)

// logFileSystem exposes the log files of one program and nothing else of the
// directory they live in.
type logFileSystem struct {
	dir   string
	names []string
}

// newLogFileSystem builds it from stdout_logfile and stderr_logfile values, each
// of which may be a comma separated list. The directory of the first real file
// is served. Devices such as /dev/stdout are never exposed.
func newLogFileSystem(logFiles ...string) (*logFileSystem, bool) {
	var result *logFileSystem
	for _, list := range logFiles {
		for file := range strings.SplitSeq(list, ",") {
			file = strings.TrimSpace(file)
			if file == "" || file == "AUTO" || file == "NONE" || file == "syslog" || strings.HasPrefix(file, "syslog ") {
				continue
			}
			file = filepath.Clean(file)
			if strings.HasPrefix(file, "/dev/") {
				continue
			}
			if result == nil {
				result = &logFileSystem{dir: filepath.Dir(file)}
			}
			if filepath.Dir(file) == result.dir {
				result.names = append(result.names, filepath.Base(file))
			}
		}
	}
	return result, result != nil
}

func (l *logFileSystem) allowed(name string) bool {
	for _, base := range l.names {
		if rest, ok := strings.CutPrefix(name, base); ok && logRotationSuffix.MatchString(rest) {
			return true
		}
	}
	return false
}

// Open implements http.FileSystem
func (l *logFileSystem) Open(name string) (http.File, error) {
	name = strings.TrimPrefix(path.Clean("/"+name), "/")
	if name != "" && !l.allowed(name) {
		return nil, fs.ErrNotExist
	}
	file, err := http.Dir(l.dir).Open("/" + name)
	if err != nil {
		return nil, err
	}
	if name == "" {
		return &logDirectory{File: file, logs: l}, nil
	}
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() {
		file.Close()
		return nil, fs.ErrNotExist
	}
	return file, nil
}

// logDirectory lists the log files only
type logDirectory struct {
	http.File
	logs *logFileSystem
}

// Readdir implements http.File
func (d *logDirectory) Readdir(count int) ([]fs.FileInfo, error) {
	infos, err := d.File.Readdir(count)
	result := make([]fs.FileInfo, 0, len(infos))
	for _, info := range infos {
		if info.Mode().IsRegular() && d.logs.allowed(info.Name()) {
			result = append(result, info)
		}
	}
	return result, err
}
