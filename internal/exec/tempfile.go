package exec

import (
	"os"
	"sync"
)

// tempHolds counts the readers of each streamed response temp file. It is
// keyed by path because copies of an ExecuteResult share one file.
var tempHolds = struct {
	sync.Mutex
	readers map[string]int
	expired map[string]bool // cleaned up while held; removed on last release
}{readers: map[string]int{}, expired: map[string]bool{}}

// HoldTempFile keeps the result's temp file on disk until release is called,
// even if Cleanup runs first. release may be called more than once. For a
// result without a temp file it does nothing.
func (r *ExecuteResult) HoldTempFile() (release func()) {
	path := r.TempPath
	if path == "" {
		return func() {}
	}
	tempHolds.Lock()
	tempHolds.readers[path]++
	tempHolds.Unlock()
	return sync.OnceFunc(func() {
		tempHolds.Lock()
		defer tempHolds.Unlock()
		tempHolds.readers[path]--
		if tempHolds.readers[path] > 0 {
			return
		}
		delete(tempHolds.readers, path)
		if tempHolds.expired[path] {
			delete(tempHolds.expired, path)
			_ = os.Remove(path)
		}
	})
}

// removeTempFile deletes path now, or when its last reader is done.
func removeTempFile(path string) error {
	tempHolds.Lock()
	defer tempHolds.Unlock()
	if tempHolds.readers[path] > 0 {
		tempHolds.expired[path] = true
		return nil
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
