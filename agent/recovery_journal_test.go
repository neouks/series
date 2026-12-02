package agent

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRecoveryJournalPathWithNonASCIICharacters(t *testing.T) {
	dir := "恢复 会话"
	if runtime.GOOS != "windows" {
		dir += "?索引"
	}
	path := filepath.Join(t.TempDir(), dir, "conv-700.jsonl")
	j, err := newRecoveryJournal(path, "conv-700")
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	if err := j.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	var timeout int
	if err := j.db.QueryRow(`PRAGMA busy_timeout`).Scan(&timeout); err != nil || timeout != 1000 {
		t.Fatalf("busy_timeout=%d, err=%v", timeout, err)
	}
	if runtime.GOOS == "windows" && strings.HasPrefix(recoveryIndexDSN(path), "file:") {
		t.Fatal("Windows volume path was encoded as a file URI")
	}
}
