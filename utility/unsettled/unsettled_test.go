package unsettled

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestAppend(t *testing.T) {

	dir := filepath.Join(t.TempDir(), "log")

	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() {
			if err := Append(dir, map[string]any{"i": i}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()

	data, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}

	lines := bytes.Split(bytes.TrimSpace(data), []byte("\n"))
	if len(lines) != 50 {
		t.Fatalf("应有50行: %d", len(lines))
	}

	for _, line := range lines {
		if !json.Valid(line) {
			t.Errorf("%s", line)
		}
	}
}
