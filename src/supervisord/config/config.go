package config

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/hashicorp/go-envparse"
	"github.com/ochinchina/go-ini"
	log "github.com/sirupsen/logrus"
)

type ConfigSubResult struct {
	AddedGroups     []string
	AddedPrograms   []string
	RemovedGroups   []string
	RemovedPrograms []string
	ChangedGroups   []string
	ChangedPrograms []string
}

// Entry standards for a configuration section in supervisor configuration file
type Entry struct {
	ConfigDir string
	Group     string
	Name      string
	keyValues map[string]string
	mu        sync.RWMutex // guards the keyValues reference, see Update
}

// values returns the current key-values. The map is replaced, never modified,
// once the entry is loaded, so the caller may read it without a lock.
func (c *Entry) values() map[string]string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.keyValues
}

func (c *Entry) value(key string) (string, bool) {
	v, ok := c.values()[key]
	return v, ok
}

// Update atomically replaces the settings of a loaded entry with those of other,
// so that holders of this entry see the new values without being recreated.
func (c *Entry) Update(other *Entry) {
	values := other.values()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.keyValues = values
}

// IsProgram returns true if this is a program section
func (c *Entry) IsProgram() bool {
	return strings.HasPrefix(c.Name, "program:")
}

// GetProgramName returns program name
func (c *Entry) GetProgramName() string {
	if strings.HasPrefix(c.Name, "program:") {
		return c.Name[len("program:"):]
	}
	return ""
}

// IsEventListener returns true if this section is for event listener
func (c *Entry) IsEventListener() bool {
	return strings.HasPrefix(c.Name, "eventlistener:")
}

// GetEventListenerName returns event listener name
func (c *Entry) GetEventListenerName() string {
	if strings.HasPrefix(c.Name, "eventlistener:") {
		return c.Name[len("eventlistener:"):]
	}
	return ""
}

// IsGroup returns true if it is group section
func (c *Entry) IsGroup() bool {
	return strings.HasPrefix(c.Name, "group:")
}

// GetGroupName returns group name if entry is a group
func (c *Entry) GetGroupName() string {
	if strings.HasPrefix(c.Name, "group:") {
		return c.Name[len("group:"):]
	}
	return ""
}

// GetPrograms returns slice with programs from the group
func (c *Entry) GetPrograms() []string {
	if c.IsGroup() {
		r := c.GetStringArray("programs", ",")
		for i, p := range r {
			r[i] = strings.TrimSpace(p)
		}
		sort.Strings(r)
		return r
	}
	return make([]string, 0)
}

func (c *Entry) ContainProgram(program string) bool {
	return slices.Contains(c.GetPrograms(), program)
}

// String dumps configuration as a string
func (c *Entry) String() string {
	buf := bytes.NewBuffer(make([]byte, 0))
	for k, v := range c.values() {
		fmt.Fprintf(buf, "%s=%s\n", k, v)
	}

	return buf.String()
}

// Determine if this entry is exactly same as the other entry. The name, group and all the key-values must be the same.
func (c *Entry) IsSame(other *Entry) bool {
	if c.Name != other.Name {
		return false
	}
	if c.Group != other.Group {
		return false
	}
	if c.IsGroup() {
		return other.IsGroup() && reflect.DeepEqual(c.GetPrograms(), other.GetPrograms())
	}
	values, otherValues := c.values(), other.values()
	if len(values) != len(otherValues) {
		return false
	}

	for k, v := range values {
		if otherV, ok := otherValues[k]; !ok || v != otherV {
			return false
		}
	}
	return true
}

// Clone creates a copy of this entry
func (c *Entry) Clone() *Entry {
	clone := &Entry{
		ConfigDir: c.ConfigDir,
		Group:     c.Group,
		Name:      c.Name,
		keyValues: make(map[string]string),
	}
	for k, v := range c.values() {
		clone.keyValues[k] = v
	}
	return clone
}

// Config memory representation of supervisor configuration file
type Config struct {
	configFile string
	// mapping between the section name and configuration entry
	entries map[string]*Entry

	//ProgramGroup *ProcessGroup

	// guards entries, which can be changed at runtime while requests read it
	mu sync.RWMutex
}

// NewEntry creates configuration entry
func NewEntry(configDir string) *Entry {
	return &Entry{ConfigDir: configDir, keyValues: make(map[string]string)}
}

// NewConfig creates Config object
func NewConfig(configFile string) *Config {
	return &Config{configFile: configFile, entries: make(map[string]*Entry)}
}

// create a new entry or return the already-exist entry
func (c *Config) createEntry(name string, configDir string) *Entry {
	entry, ok := c.entries[name]

	if !ok {
		entry = NewEntry(configDir)
		c.entries[name] = entry
	}
	return entry
}

// Load the configuration and return loaded programs
func (c *Config) Load() ([]string, error) {
	myini := ini.NewIni()
	//c.ProgramGroup = NewProcessGroup()
	log.WithFields(log.Fields{"file": c.configFile}).Info("load configuration from file")
	myini.LoadFile(c.configFile)

	includeFiles := c.getIncludeFiles(myini)
	for _, f := range includeFiles {
		log.WithFields(log.Fields{"file": f}).Info("load configuration from file")
		myini.LoadFile(f)
	}
	return c.parse(myini), nil
}

// snapshot returns a copy of the entry map
func (c *Config) snapshot() map[string]*Entry {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return maps.Clone(c.entries)
}

func (c *Config) GetGroups() []string {
	programGroups := make(map[string]string)
	groups := make(map[string]bool)
	for _, entry := range c.snapshot() {
		if entry.IsGroup() {
			for _, program := range entry.GetPrograms() {
				programGroups[program] = entry.GetGroupName()
			}
		}
	}
	for _, entry := range c.snapshot() {
		if entry.IsProgram() {
			if _, ok := programGroups[entry.GetProgramName()]; !ok {
				programGroups[entry.GetProgramName()] = entry.GetProgramName()
			}
		}
	}

	for _, group := range programGroups {
		groups[group] = true
	}
	result := make([]string, 0)
	for group := range groups {
		result = append(result, group)
	}
	return result
}

func (c *Config) GetGroupProgram(group string) []string {
	for _, entry := range c.snapshot() {
		if entry.IsGroup() && entry.GetGroupName() == group {
			return entry.GetPrograms()
		}
	}

	for _, entry := range c.snapshot() {
		if entry.IsProgram() && entry.GetProgramName() == group {
			return []string{group}
		}
	}
	return make([]string, 0)
}

func (c *Config) GetProgramGroup(program string) string {
	for _, entry := range c.snapshot() {
		if entry.IsGroup() && entry.ContainProgram(program) {
			return entry.GetGroupName()
		}
	}
	return program
}

func (c *Config) getIncludeFiles(cfg *ini.Ini) []string {
	result := make([]string, 0)
	if includeSection, err := cfg.GetSection("include"); err == nil {
		key, err := includeSection.GetValue("files")
		if err == nil {
			env := NewStringExpression("here", c.GetConfigFileDir())
			files := strings.Fields(key)
			for _, fRaw := range files {
				dir := c.GetConfigFileDir()
				f, err := env.Eval(fRaw)
				if err != nil {
					continue
				}
				if filepath.IsAbs(f) {
					dir = filepath.Dir(f)
				} else {
					dir = filepath.Join(c.GetConfigFileDir(), filepath.Dir(f))
				}
				fileInfos, err := os.ReadDir(dir)
				if err == nil {
					goPattern := toRegexp(filepath.Base(f))
					for _, fileInfo := range fileInfos {
						if matched, err := regexp.MatchString(goPattern, fileInfo.Name()); matched && err == nil {
							result = append(result, filepath.Join(dir, fileInfo.Name()))
						}
					}
				}

			}
		}
	}
	return result
}

func (c *Config) parse(cfg *ini.Ini) []string {
	c.setProgramDefaultParams(cfg)
	c.parseGroup(cfg)
	loadedPrograms := c.parseProgram(cfg)

	// parse non-group, non-program and non-eventlistener sections
	for _, section := range cfg.Sections() {
		if !strings.HasPrefix(section.Name, "group:") && !strings.HasPrefix(section.Name, "program:") && !strings.HasPrefix(section.Name, "eventlistener:") {
			entry := c.createEntry(section.Name, c.GetConfigFileDir())
			c.entries[section.Name] = entry
			entry.parse(section)
		}
	}
	return loadedPrograms
}

// set the default parameters of programs
func (c *Config) setProgramDefaultParams(cfg *ini.Ini) {
	programDefaultSection, err := cfg.GetSection("program-default")
	if err == nil {
		for _, section := range cfg.Sections() {
			if section.Name == "program-default" || !strings.HasPrefix(section.Name, "program:") {
				continue
			}
			for _, key := range programDefaultSection.Keys() {
				if !section.HasKey(key.Name()) {
					section.Add(key.Name(), key.ValueWithDefault(""))
				}
			}

		}
	}
}

// GetConfigFileDir returns directory of supervisord configuration file
func (c *Config) GetConfigFileDir() string {
	return filepath.Dir(c.configFile)
}

func (c *Config) GetConfigFile() string {
	return c.configFile
}

// convert supervisor file pattern to the go regrexp
func toRegexp(pattern string) string {
	tmp := strings.Split(pattern, ".")
	for i, t := range tmp {
		s := strings.Replace(t, "*", ".*", -1)
		tmp[i] = strings.Replace(s, "?", ".", -1)
	}
	return strings.Join(tmp, "\\.")
}

// GetUnixHTTPServer returns unix_http_server configuration section
func (c *Config) GetUnixHTTPServer() (*Entry, bool) {
	entry, ok := c.GetEntry("unix_http_server")

	return entry, ok
}

// GetSupervisord returns "supervisord" configuration section
func (c *Config) GetSupervisord() (*Entry, bool) {
	entry, ok := c.GetEntry("supervisord")
	return entry, ok
}

// GetInetHTTPServer returns inet_http_server configuration section
func (c *Config) GetInetHTTPServer() (*Entry, bool) {
	entry, ok := c.GetEntry("inet_http_server")
	return entry, ok
}

// GetSupervisorctl returns "supervisorctl" configuration section
func (c *Config) GetSupervisorctl() (*Entry, bool) {
	entry, ok := c.GetEntry("supervisorctl")
	return entry, ok
}

// GetEntries returns configuration entries by filter
func (c *Config) GetEntries(filterFunc func(entry *Entry) bool) []*Entry {
	result := make([]*Entry, 0)
	for _, entry := range c.snapshot() {
		if filterFunc(entry) {
			result = append(result, entry)
		}
	}
	return result
}

// GetAllEntries returns all configuration entries
func (c *Config) GetAllEntries() []*Entry {
	result := make([]*Entry, 0)
	for _, entry := range c.snapshot() {
		result = append(result, entry)
	}
	return result

}

func (c *Config) AddEntry(entry *Entry) (*Entry, bool) {
	name := entry.Name
	if entry.IsProgram() {
		name = entry.GetProgramName()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if existingEntry, ok := c.entries[name]; !ok || !existingEntry.IsSame(entry) {
		c.entries[name] = entry
		return entry, true
	}
	return nil, false
}

func (c *Config) RemoveEntry(name string) (*Entry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if existingEntry, ok := c.entries[name]; ok {
		delete(c.entries, name)
		return existingEntry, true
	}
	return nil, false
}

func (c *Config) GetEntry(name string) (*Entry, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	entry, ok := c.entries[name]
	return entry, ok
}

// GetProgramEntriesInGroup returns the programs which are members of the group.
// A program outside any [group:x] section forms a group of its own name.
func (c *Config) GetProgramEntriesInGroup(group string) []*Entry {
	return sortProgram(c.GetEntries(func(entry *Entry) bool {
		return entry.IsProgram() && entry.Group == group
	}))
}

// SyncGroupSection copies (or removes) the [group:x] section from another configuration
func (c *Config) SyncGroupSection(group string, from *Config) {
	key := "group:" + group
	entry, ok := from.GetEntry(key)
	c.mu.Lock()
	defer c.mu.Unlock()
	if ok {
		c.entries[key] = entry
	} else {
		delete(c.entries, key)
	}
}

// groupMembers maps each group to its programs and its [group:x] section, if any
func (c *Config) groupMembers() map[string]map[string]*Entry {
	entries := c.snapshot()
	groups := make(map[string]map[string]*Entry)
	for key, entry := range entries {
		if !entry.IsProgram() {
			continue
		}
		if groups[entry.Group] == nil {
			groups[entry.Group] = make(map[string]*Entry)
		}
		groups[entry.Group][key] = entry
	}
	for group, members := range groups {
		if section, ok := entries["group:"+group]; ok {
			members["group:"+group] = section
		}
	}
	return groups
}

// GetPrograms returns configuration entries of all programs
func (c *Config) GetPrograms() []*Entry {
	programs := c.GetEntries(func(entry *Entry) bool {
		return entry.IsProgram()
	})

	return sortProgram(programs)
}

// GetEventListeners returns configuration entries of event listeners
func (c *Config) GetEventListeners() []*Entry {
	eventListeners := c.GetEntries(func(entry *Entry) bool {
		return entry.IsEventListener()
	})

	return eventListeners
}

// GetProgramNames returns slice with all program names
func (c *Config) GetProgramNames() []string {
	result := make([]string, 0)
	programs := c.GetPrograms()

	programs = sortProgram(programs)
	for _, entry := range programs {
		result = append(result, entry.GetProgramName())
	}
	return result
}

// GetProgram returns the program configuration entry or nil
func (c *Config) GetProgram(name string) *Entry {
	for _, entry := range c.snapshot() {
		if entry.IsProgram() && entry.GetProgramName() == name {
			return entry
		}
	}
	return nil
}

// GetBool gets value of key as bool
func (c *Entry) GetBool(key string, defValue bool) bool {
	value, ok := c.value(key)

	if ok {
		b, err := strconv.ParseBool(value)
		if err == nil {
			return b
		}
	}
	return defValue
}

// HasParameter checks if key (parameter) has value
func (c *Entry) HasParameter(key string) bool {
	_, ok := c.value(key)
	return ok
}

func toInt(s string, factor int, defValue int) int {
	i, err := strconv.Atoi(s)
	if err == nil {
		return i * factor
	}
	return defValue
}

// GetInt gets value of the key as int
func (c *Entry) GetInt(key string, defValue int) int {
	value, ok := c.value(key)

	if ok {
		return toInt(value, 1, defValue)
	}
	return defValue
}

func parseEnv(s string) *map[string]string {
	result := make(map[string]string)
	start := 0
	n := len(s)
	var i int
	for {
		// find the '='
		for i = start; i < n && s[i] != '='; {
			i++
		}

		if start >= n || i+1 >= n {
			break
		}

		key := s[start:i]
		start = i + 1
		if s[start] == '"' {
			for i = start + 1; i < n && s[i] != '"'; {
				i++
			}
			if i < n {
				result[strings.TrimSpace(key)] = strings.TrimSpace(s[start+1 : i])
			}
			if i+1 < n && s[i+1] == ',' {
				start = i + 2
			} else {
				break
			}
		} else {
			for i = start; i < n && s[i] != ','; {
				i++
			}
			if i < n {
				result[strings.TrimSpace(key)] = strings.TrimSpace(s[start:i])
				start = i + 1
			} else {
				result[strings.TrimSpace(key)] = strings.TrimSpace(s[start:])
				break
			}
		}
	}

	return &result
}

func parseEnvFiles(s string) *map[string]string {
	result := make(map[string]string)
	for _, envFilePath := range strings.Split(s, ",") {
		envFilePath = strings.TrimSpace(envFilePath)
		f, err := os.Open(envFilePath)
		if err != nil {
			log.WithFields(log.Fields{
				log.ErrorKey: err,
				"file":       envFilePath,
			}).Error("Read file failed: " + envFilePath)
			continue
		}
		r, err := envparse.Parse(f)
		if err != nil {
			log.WithFields(log.Fields{
				log.ErrorKey: err,
				"file":       envFilePath,
			}).Error("Parse env file failed: " + envFilePath)
			continue
		}
		maps.Copy(result, r)
	}
	return &result
}

// GetEnv returns slice of strings with keys separated from values by single "=". An environment string example:
//
//	environment = A="env 1",B="this is a test"
func (c *Entry) GetEnv(key string) []string {
	value, ok := c.value(key)
	result := make([]string, 0)

	if ok {
		for k, v := range *parseEnv(value) {
			tmp, err := NewStringExpression("program_name", c.GetProgramName(),
				"process_num", c.GetString("process_num", "0"),
				"group_name", c.GetGroupName(),
				"here", c.ConfigDir).Eval(fmt.Sprintf("%s=%s", k, v))
			if err == nil {
				result = append(result, tmp)
			}
		}
	}

	return result
}

// GetEnvFromFiles returns slice of strings with keys separated from values by single "=". An envFile example:
//
//	envFiles = global.env,prod.env
//
// cat global.env
// varA=valueA
func (c *Entry) GetEnvFromFiles(key string) []string {
	value, ok := c.value(key)
	result := make([]string, 0)

	if ok {
		for k, v := range *parseEnvFiles(value) {
			tmp, err := NewStringExpression("program_name", c.GetProgramName(),
				"process_num", c.GetString("process_num", "0"),
				"group_name", c.GetGroupName(),
				"here", c.ConfigDir).Eval(fmt.Sprintf("%s=%s", k, v))
			if err == nil {
				result = append(result, tmp)
			}
		}
	}

	return result
}

// GetString returns value of the key as a string
func (c *Entry) GetString(key string, defValue string) string {
	s, ok := c.value(key)

	if ok {
		env := NewStringExpression("here", c.ConfigDir)
		repS, err := env.Eval(s)
		if err == nil {
			return repS
		}
		log.WithFields(log.Fields{
			log.ErrorKey: err,
			"program":    c.GetProgramName(),
			"key":        key,
		}).Warn("Unable to parse expression")
	}
	return defValue
}

// GetStringExpression returns value of key as a string and attempts to parse it with StringExpression
func (c *Entry) GetStringExpression(key string, defValue string) string {
	s, ok := c.value(key)
	if !ok || s == "" {
		return defValue
	}

	hostName, err := os.Hostname()
	if err != nil {
		hostName = "Unknown"
	}
	result, err := NewStringExpression("program_name", c.GetProgramName(),
		"process_num", c.GetString("process_num", "0"),
		"group_name", c.GetGroupName(),
		"here", c.ConfigDir,
		"host_node_name", hostName).Eval(s)

	if err != nil {
		log.WithFields(log.Fields{
			log.ErrorKey: err,
			"program":    c.GetProgramName(),
			"key":        key,
		}).Warn("unable to parse expression")
		return s
	}

	return result
}

// GetStringArray gets string value and split it with "sep" to slice
func (c *Entry) GetStringArray(key string, sep string) []string {
	s, ok := c.value(key)

	if ok {
		result := make([]string, 0)

		for s := range strings.SplitSeq(s, sep) {
			result = append(result, strings.TrimSpace(s))
		}
		return result
	}
	return make([]string, 0)
}

// GetBytes returns value of the key as bytes setting.
//
//	logSize=1MB
//	logSize=1GB
//	logSize=1KB
//	logSize=1024
func (c *Entry) GetBytes(key string, defValue int) int {
	v, ok := c.value(key)

	if ok {
		if len(v) > 2 {
			lastTwoBytes := v[len(v)-2:]
			switch lastTwoBytes {
			case "MB":
				return toInt(v[:len(v)-2], 1024*1024, defValue)
			case "GB":
				return toInt(v[:len(v)-2], 1024*1024*1024, defValue)
			case "KB":
				return toInt(v[:len(v)-2], 1024, defValue)
			}
		}
		return toInt(v, 1, defValue)
	}
	return defValue
}

func (c *Entry) parse(section *ini.Section) {
	c.Name = section.Name
	for _, key := range section.Keys() {
		c.keyValues[key.Name()] = strings.TrimSpace(key.ValueWithDefault(""))
	}
}

func (c *Config) parseGroup(cfg *ini.Ini) {

	// parse the group at first
	for _, section := range cfg.Sections() {
		if strings.HasPrefix(section.Name, "group:") {
			entry := c.createEntry(section.Name, c.GetConfigFileDir())
			entry.parse(section)
		}
	}
}

func (c *Config) isProgramOrEventListener(section *ini.Section) (bool, string) {
	// check if it is a program or event listener section
	isProgram := strings.HasPrefix(section.Name, "program:")
	isEventListener := strings.HasPrefix(section.Name, "eventlistener:")
	prefix := ""
	if isProgram {
		prefix = "program:"
	} else if isEventListener {
		prefix = "eventlistener:"
	}
	return isProgram || isEventListener, prefix
}

// parse the sections starts with "program:" prefix.
//
// Return all the parsed program names in the ini
func (c *Config) parseProgram(cfg *ini.Ini) []string {
	loadedPrograms := make([]string, 0)
	for _, section := range cfg.Sections() {
		programOrEventListener, prefix := c.isProgramOrEventListener(section)

		// if it is program or event listener
		if programOrEventListener {
			// get the number of processes
			numProcs, err := section.GetInt("numprocs")
			programName := section.Name[len(prefix):]
			if err != nil {
				numProcs = 1
			}
			procName, err := section.GetValue("process_name")
			if numProcs > 1 {
				if err != nil || !strings.Contains(procName, "%(process_num)") {
					log.WithFields(log.Fields{
						"numprocs":     numProcs,
						"process_name": procName,
					}).Error("no process_num in process name")
				}
			}
			originalProcName := programName
			if err == nil {
				originalProcName = procName
			}

			originalCmd := section.GetValueWithDefault("command", "")

			for i := 1; i <= numProcs; i++ {
				envs := NewStringExpression("program_name", programName,
					"process_num", fmt.Sprintf("%d", i),
					"group_name", c.GetProgramGroup(programName),
					"here", c.GetConfigFileDir())
				envValue, err := section.GetValue("environment")
				if err == nil {
					for k, v := range *parseEnv(envValue) {
						envs.Add(fmt.Sprintf("ENV_%s", k), v)
					}
				}
				cmd, err := envs.Eval(originalCmd)
				if err != nil {
					log.WithFields(log.Fields{
						log.ErrorKey: err,
						"program":    programName,
					}).Error("get envs failed")
					continue
				}
				section.Add("command", cmd)

				procName, err := envs.Eval(originalProcName)
				if err != nil {
					log.WithFields(log.Fields{
						log.ErrorKey: err,
						"program":    programName,
					}).Error("get envs failed")
					continue
				}

				section.Add("process_name", procName)
				section.Add("numprocs_start", fmt.Sprintf("%d", i-1))
				section.Add("process_num", fmt.Sprintf("%d", i))
				entry := c.createEntry(procName, c.GetConfigFileDir())
				entry.parse(section)
				entry.Name = prefix + procName
				group := c.GetProgramGroup(programName)
				entry.Group = group
				loadedPrograms = append(loadedPrograms, procName)
			}
		}
	}
	return loadedPrograms
}

// String converts configuration to the string
func (c *Config) String() string {
	buf := bytes.NewBuffer(make([]byte, 0))
	for _, v := range c.snapshot() {
		fmt.Fprintf(buf, "[%s]\n", v.Name)
		fmt.Fprintf(buf, "%s\n", v.String())
	}
	return buf.String()
}

// RemoveProgram removes program entry by its name
func (c *Config) RemoveProgram(programName string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, programName)
}

// Sub compares the current configuration with the other configuration and returns the difference between them. It identifies added, removed, and changed groups and programs, providing a comprehensive overview of the changes between the two configurations.
// The result is encapsulated in a ConfigSubResult struct, which contains slices of added, removed, and changed groups and programs.
func (c *Config) Sub(other *Config) (*ConfigSubResult, error) {
	result := &ConfigSubResult{
		AddedGroups:     make([]string, 0),
		AddedPrograms:   make([]string, 0),
		RemovedGroups:   make([]string, 0),
		RemovedPrograms: make([]string, 0),
		ChangedGroups:   make([]string, 0),
		ChangedPrograms: make([]string, 0),
	}

	mine, others := c.snapshot(), other.snapshot()
	for key, entry := range mine {
		if !entry.IsProgram() {
			continue
		}
		if old, ok := others[key]; !ok {
			result.AddedPrograms = append(result.AddedPrograms, entry.GetProgramName())
		} else if !entry.IsSame(old) {
			result.ChangedPrograms = append(result.ChangedPrograms, entry.GetProgramName())
		}
	}
	for key, entry := range others {
		if _, ok := mine[key]; !ok && entry.IsProgram() {
			result.RemovedPrograms = append(result.RemovedPrograms, entry.GetProgramName())
		}
	}

	// a group changes if its members, their settings or its section change
	groups, oldGroups := c.groupMembers(), other.groupMembers()
	for name, members := range groups {
		old, ok := oldGroups[name]
		if !ok {
			result.AddedGroups = append(result.AddedGroups, name)
		} else if !maps.EqualFunc(members, old, (*Entry).IsSame) {
			result.ChangedGroups = append(result.ChangedGroups, name)
		}
	}
	for name := range oldGroups {
		if _, ok := groups[name]; !ok {
			result.RemovedGroups = append(result.RemovedGroups, name)
		}
	}
	for _, list := range [][]string{result.AddedGroups, result.ChangedGroups, result.RemovedGroups} {
		slices.Sort(list)
	}

	return result, nil
}

// Clone creates a deep copy of the current configuration, including all entries and their associated key-values. The cloned configuration is independent of the original, allowing modifications without affecting the original configuration.
func (c *Config) Clone(other *Config) *Config {
	clone := &Config{
		configFile: c.configFile,
		entries:    make(map[string]*Entry),
	}
	for k, v := range c.snapshot() {
		clone.entries[k] = v.Clone()
	}
	return clone
}
