package crawler

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// ScheduleState records the last scheduled crawl run.
type ScheduleState struct {
	LastRun       string `json:"last_run"`
	FetchedCount  int    `json:"fetched_count"`
	ImportedCount int    `json:"imported_count"`
}

// LoadScheduleState reads schedule state from path if present.
func LoadScheduleState(path string) (ScheduleState, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return ScheduleState{}, nil
		}
		return ScheduleState{}, err
	}
	var st ScheduleState
	if err := json.Unmarshal(b, &st); err != nil {
		return ScheduleState{}, err
	}
	return st, nil
}

// SaveScheduleState writes schedule state to path.
func SaveScheduleState(path string, st ScheduleState) error {
	if st.LastRun == "" {
		st.LastRun = time.Now().UTC().Format(time.RFC3339)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	part := path + ".part"
	f, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		_ = os.Remove(part)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(part)
		return err
	}
	if err := os.Rename(part, path); err != nil {
		_ = os.Remove(part)
		return err
	}
	return nil
}
