package logger

import "testing"

func TestChanLoggerCopiesAndNeverBlocks(t *testing.T) {
	ch := make(chan []byte, 1)
	l := NewChanLogger(ch)
	buf := []byte("first")
	_, _ = l.Write(buf)
	copy(buf, "XXXXX")  // the caller reuses its buffer
	_, _ = l.Write(buf) // channel full: dropped, not blocked
	if got := string(<-ch); got != "first" {
		t.Fatalf("got %q", got)
	}
	_ = l.Close()
	_, _ = l.Write(buf) // write after close must not panic
}
