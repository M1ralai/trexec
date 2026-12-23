# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

---

## [0.4.1] - 2026-12-23

### Fixed
- Windows: processes started by the command were not in its Job Object, so they could survive a kill.
- A process that ignored the signal survived if the command itself exited in the grace period. trexec now waits for the whole group and kills what is left.
- Windows: `WithResourceLimits` switched off the cleanup of the Job Object.
- Windows: if the command cannot be put in a job, its children are now stopped with `taskkill`.

### Changed
- `WithResourceLimits` did nothing on Linux and macOS. `Start` now returns `ErrLimitsNotSupported` there.
- On cancellation, `Wait` returns when the whole group has stopped, not only the command.

---

## [0.4.0] - 2026-12-23

### Changed
- The module is now `github.com/M1ralai/trexec`. Versions up to 0.3.0 stay available as `github.com/Chokqu/trexec`.
- Shorter README, with a list of the known limits.

---

## Before 0.4.0


### Added
- **Core Process Tree Engine (`trexec`)**:
  - Full cross-platform process tree lifecycle management across Linux, macOS, and Windows.
  - Zero third-party runtime dependencies in core (`x/sys` on Windows).
  - 6-state formal lifecycle engine (`Created`, `Starting`, `Running`, `Stopping`, `Killing`, `Done`).
  - Two-phase graceful shutdown: configurable grace period with force-kill escalation.
  - Deadlock-free pipe manager (`pipeManager`) with configurable I/O timeouts preventing orphaned grandchild hangs.
  - Output buffering helpers: `Output()` and `CombinedOutput()` with mutex-synchronized buffers.
  - Interactive stdin streaming: `StdinPipe()` returning `io.WriteCloser` with clean EOF propagation.
  - Process tree introspection: `Result.DescendantPIDs []int` and `Result.ProcessesCleaned int` using Win32 `QueryInformationJobObject` and Linux `/proc`.
  - Unified cross-platform signals: `trexec.WithGracefulSignal(trexec.SIGINT)` compiling anywhere without OS build tags.
  - Resource sandboxing: `WithResourceLimits` supporting memory (`MaxMemoryBytes`) and process count limits (`MaxProcesses`).
  - Periodic real-time metric polling: `WithMetricsPollInterval` emitting `TreeMetrics`.

- **Multi-Worker Process Supervisor (`trexec/supervisor`)**:
  - Embedded in-binary worker pool supervision.
  - Configurable restart policies: `RestartAlways`, `RestartOnFailure`, `RestartNever`.
  - Exponential backoff with random jitter (`supervisor.Backoff`).
  - Real-time status reporting: `Supervisor.Status()` and graceful pool drain `Supervisor.Stop()`.

- **Live-Reload DevTools Engine (`trexec/watcher`)**:
  - Pure Go debounced filesystem watcher (`watcher.Watcher`) with modtime tracking and zero external dependencies.
  - Extension filtering (`.go`, `.html`, `.json`) and directory ignore patterns (`.git`, `node_modules`, `vendor`).
  - Process tree hot-reloader (`watcher.Reloader`) with guaranteed previous process tree termination and socket/port release before respawning.

- **Real-Time Telemetry & Observability (`trexec/telemetry`)**:
  - Structured lifecycle events: `telemetry.Event`.
  - Extensible sinks: `MemorySink`, `LoggerSink`, `CallbackSink`.
  - `HookOptions` bridging metric pollers directly into OpenTelemetry and Prometheus collectors.

- **Cobra CLI Middleware (`trexec/cobraexec`)**:
  - `cobraexec.Run`, `cobraexec.Output`, `cobraexec.CombinedOutput`, and `cobraexec.WrapRunE` integrating seamlessly with `github.com/spf13/cobra` commands without creating a hard dependency.

- **Nanosecond Benchmark Suite (`benchmarks_test.go`)**:
  - Baseline comparison against `os/exec.Command`.
  - Tree kill latency measurement (~699 µs to kill multi-level trees).
  - Heap allocation footprint tracking (`b.ReportAllocs()`).

- **Chaos & Fuzz Testing (`fuzz_test.go`)**:
  - Random context cancellation timing and command fuzzing under extreme scheduler interleaving.
