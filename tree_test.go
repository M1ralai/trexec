package trexec_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/M1ralai/trexec"
)

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// startWithStubbornChild starts the helper with a child that ignores signals
// and returns the PID of that child once it is ready.
func startWithStubbornChild(t *testing.T, ctx context.Context, args []string, opts ...trexec.Option) (*trexec.Runner, int) {
	t.Helper()
	out := &lockedBuffer{}
	cmd := trexec.CommandContext(ctx, helperBin, append([]string{"-stubborn-child"}, args...),
		append(opts, trexec.WithStdout(out))...)
	if err := cmd.Start(); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		var pid int
		if s := out.String(); strings.HasSuffix(s, "\n") {
			if _, err := fmt.Sscanf(s, "PID=%d", &pid); err == nil {
				t.Cleanup(func() {
					if processAlive(pid) {
						if p, err := os.FindProcess(pid); err == nil {
							p.Kill()
						}
					}
				})
				if !processAlive(pid) {
					t.Fatalf("child %d is not running before the test", pid)
				}
				return cmd, pid
			}
		}
	}
	t.Fatal("the child did not print its PID")
	return nil, 0
}

func expectDead(t *testing.T, pid int) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); processAlive(pid); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("child %d is still running after Wait", pid)
		}
	}
}

// The command stops when it is asked to, its child does not.
func TestChildIsKilledAfterCommandExits(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd, pid := startWithStubbornChild(t, ctx, []string{"-graceful"}, trexec.WithGracePeriod(time.Second))
	cancel()
	result := cmd.Wait()
	expectDead(t, pid)
	if !result.ForceKilled || result.GracefullyTerminated {
		t.Errorf("a process was killed, but the result is %+v", *result)
	}
}

func TestChildIsKilledWithCommand(t *testing.T) {
	for _, grace := range []time.Duration{0, 500 * time.Millisecond} {
		t.Run(grace.String(), func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			cmd, pid := startWithStubbornChild(t, ctx, []string{"-ignore-sig", "-sleep=60s"}, trexec.WithGracePeriod(grace))
			cancel()
			result := cmd.Wait()
			expectDead(t, pid)
			if !result.ForceKilled {
				t.Errorf("ForceKilled is false: %+v", *result)
			}
		})
	}
}

// The limits must not switch off the cleanup.
func TestChildIsKilledWithLimits(t *testing.T) {
	if !limitsSupported {
		t.Skip("no resource limits on this system")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd, pid := startWithStubbornChild(t, ctx, []string{"-ignore-sig", "-sleep=60s"},
		trexec.WithGracePeriod(0), trexec.WithResourceLimits(trexec.ResourceLimits{MaxProcesses: 10}))
	cancel()
	cmd.Wait()
	expectDead(t, pid)
}

// Without a cancellation, processes left in the background are not touched.
func TestBackgroundChildSurvivesNormalExit(t *testing.T) {
	cmd, pid := startWithStubbornChild(t, context.Background(), []string{"-sleep=300ms"}, trexec.WithIOTimeout(100*time.Millisecond))
	result := cmd.Wait()
	if !result.Success() {
		t.Errorf("unexpected result: %+v", *result)
	}
	time.Sleep(200 * time.Millisecond)
	if !processAlive(pid) {
		t.Errorf("child %d was killed after a normal exit", pid)
	}
}

func TestWholeTreeExitsGracefully(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := trexec.CommandContext(ctx, helperBin, []string{"-depth=2", "-sleep=60s"}, trexec.WithGracePeriod(10*time.Second))
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	start := time.Now()
	cancel()
	result := cmd.Wait()
	if !result.GracefullyTerminated || result.ForceKilled {
		t.Errorf("unexpected result: %+v", *result)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("Wait took %s although every process had stopped", d)
	}
}
