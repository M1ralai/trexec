package trexec_test

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/M1ralai/trexec"
)

const limitsSupported = runtime.GOOS == "windows"

func TestWithResourceLimits(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cmd := trexec.CommandContext(ctx, helperBin, []string{"-stdout=limits test"},
		trexec.WithResourceLimits(trexec.ResourceLimits{
			MaxMemoryBytes: 256 * 1024 * 1024,
			MaxProcesses:   10,
		}),
	)
	out, result, err := cmd.Output()

	if !limitsSupported {
		if !errors.Is(err, trexec.ErrLimitsNotSupported) {
			t.Fatalf("err = %v, want ErrLimitsNotSupported", err)
		}
		return
	}
	if err != nil {
		t.Fatalf("command with resource limits failed: %v", err)
	}
	if !result.Success() || string(out) != "limits test\n" {
		t.Errorf("result = %s, output = %q", result, out)
	}
}

func TestProcessLimitIsEnforced(t *testing.T) {
	if !limitsSupported {
		t.Skip("no resource limits on this system")
	}
	result, err := trexec.RunWithResult(context.Background(), helperBin, []string{"-depth=1"},
		trexec.WithResourceLimits(trexec.ResourceLimits{MaxProcesses: 1}))
	if err != nil {
		t.Fatal(err)
	}
	if result.Success() {
		t.Error("the command started a second process although the limit is 1")
	}
}

func TestEmptyResourceLimits(t *testing.T) {
	result, err := trexec.RunWithResult(context.Background(), helperBin, []string{"-exit=0"},
		trexec.WithResourceLimits(trexec.ResourceLimits{}))
	if err != nil || !result.Success() {
		t.Errorf("result = %v, err = %v", result, err)
	}
}
