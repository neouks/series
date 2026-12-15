package runtimebudget

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestTaskProcessLimitIsSharedByTask(t *testing.T) {
	gate, err := New(Limits{Concurrency: 32, Queue: 32})
	if err != nil {
		t.Fatal(err)
	}
	var releases []func()
	defer func() {
		for _, release := range releases {
			release()
		}
	}()
	for i := 0; i < MaxTaskProcesses; i++ {
		release, queued, err := acquireProcess(t.Context(), gate, "task:1")
		if err != nil || queued {
			t.Fatalf("task permit %d: queued=%t err=%v", i+1, queued, err)
		}
		releases = append(releases, release)
	}

	waitCtx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	_, queued, err := acquireProcess(waitCtx, gate, "task:1")
	if !queued || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("16th task permit should wait: queued=%t err=%v", queued, err)
	}
	if got := gate.Snapshot().Active; got != MaxTaskProcesses {
		t.Fatalf("active permits after wait = %d, want %d", got, MaxTaskProcesses)
	}

	otherRelease, otherQueued, err := acquireProcess(t.Context(), gate, "task:2")
	if err != nil || otherQueued {
		t.Fatalf("other task should still run: queued=%t err=%v", otherQueued, err)
	}
	defer otherRelease()

	releases[0]()
	release, queued, err := acquireProcess(t.Context(), gate, "task:1")
	if err != nil || queued {
		t.Fatalf("released task permit should be reusable: queued=%t err=%v", queued, err)
	}
	releases[0] = release
}
