package ssl

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"time"

	"snail_tool/internal/storage"
)

type RenewalRun struct {
	Time  int64  `json:"time"`
	Error string `json:"error,omitempty"`
}

func BriefError(err error) string {
	if err == nil {
		return ""
	}
	message := []rune(strings.Join(strings.Fields(err.Error()), " "))
	if len(message) > 300 {
		return string(message[:300]) + "…"
	}
	return string(message)
}

func RenewalHistory() ([]RenewalRun, error) {
	data, exists, err := storage.ReadRegularFile(filepath.Join(Root, "renewals.json"))
	if err != nil || !exists {
		return nil, err
	}
	var runs []RenewalRun
	err = json.Unmarshal(data, &runs)
	return runs, err
}

// LogRenewal is called while holding the certificate lock.
func LogRenewal(result error) error {
	runs, err := RenewalHistory()
	if err != nil {
		return err
	}
	runs = append([]RenewalRun{{Time: time.Now().Unix(), Error: BriefError(result)}}, runs...)
	data, err := json.Marshal(runs[:min(len(runs), 30)])
	if err != nil {
		return err
	}
	return storage.AtomicWriteFile(filepath.Join(Root, "renewals.json"), data, storage.AtomicWriteOptions{Mode: 0600, ForceMode: true})
}
