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

// HoldTempFile keeps the temp file of a result on disk until release is called,
// even if Cleanup runs first. It takes the path, not the result, because
// Cleanup clears TempPath while another hold may still keep the file. release
// may be called more than once. For an empty path it does nothing.
func HoldTempFile(path string) (release func()) {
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

// RemoveExpiredTempFiles deletes the files that were cleaned up while held,
// although their readers did not finish. Call it when the program ends.
func RemoveExpiredTempFiles() {
	tempHolds.Lock()
	defer tempHolds.Unlock()
	for path := range tempHolds.expired {
		_ = os.Remove(path)
		delete(tempHolds.expired, path)
	}
}
