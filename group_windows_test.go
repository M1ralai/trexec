//go:build windows

package trexec_test

import (
	"context"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/M1ralai/trexec"
)

func TestWindowsJobObjectTreeKill(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())

	// Spawn recursive tree on Windows
	cmd := trexec.CommandContext(ctx, helperBin, []string{"-depth=2", "-sleep=60s"},
		trexec.WithGracePeriod(1*time.Second),
	)

	if err := cmd.Start(); err != nil {
		t.Fatalf("Windows cmd.Start failed: %v", err)
	}

	time.Sleep(300 * time.Millisecond)
	cancel()

	result := cmd.Wait()
	if !result.Cancelled {
		t.Errorf("expected cancelled=true on Windows, got %v", result.Cancelled)
	}
}

func TestWindowsGracefulCtrlBreak(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())

	cmd := trexec.CommandContext(ctx, helperBin, []string{"-graceful"},
		trexec.WithGracePeriod(5*time.Second),
	)

	if err := cmd.Start(); err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	time.Sleep(200 * time.Millisecond)
	cancel()

	result := cmd.Wait()
	if !result.Cancelled {
		t.Error("expected cancelled=true")
	}
}

func processAlive(pid int) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	event, err := windows.WaitForSingleObject(h, 0)
	return err == nil && event == uint32(windows.WAIT_TIMEOUT)
}
