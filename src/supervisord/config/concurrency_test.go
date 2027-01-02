package config

import (
	"fmt"
	"sync"
	"testing"
)

// run with -race: entries are changed while requests read them
func TestConcurrentEntryChanges(t *testing.T) {
	cfg := NewConfig("unused.conf")
	shared := NewEntry(".")
	shared.Name = "program:shared"
	cfg.AddEntry(shared)

	var wg sync.WaitGroup
	for i := range 4 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := range 200 {
				e := NewEntry(".")
				e.Name = fmt.Sprintf("program:p%d-%d", i, j)
				cfg.AddEntry(e)
				shared.Update(e)
				cfg.RemoveProgram(e.GetProgramName())
			}
		}()
		go func() {
			defer wg.Done()
			for range 200 {
				cfg.GetProgram("shared")
				cfg.GetPrograms()
				shared.GetString("command", "")
				shared.GetInt("priority", 1)
			}
		}()
	}
	wg.Wait()
}
