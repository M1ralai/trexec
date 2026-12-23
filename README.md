# trexec

[![CI](https://github.com/M1ralai/trexec/actions/workflows/ci.yml/badge.svg)](https://github.com/M1ralai/trexec/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/M1ralai/trexec.svg)](https://pkg.go.dev/github.com/M1ralai/trexec)

A Go package that runs a command and stops everything the command started, not only the first process.

When a context is cancelled, `os/exec` kills one process. If that process was `npm`, the `vite` and `esbuild` below it keep running and keep the port. trexec puts the command in its own process group (Unix) or Job Object (Windows), asks it to stop, waits, and then kills what is left.

This package was built with substantial AI assistance.

## Install

```bash
go get github.com/M1ralai/trexec
```

It needs Go 1.26.4 or newer. The only dependency is `golang.org/x/sys`, used on Windows.

Up to `v0.3.0` the module was called `github.com/Chokqu/trexec`. To upgrade, change the import path.

## Use

```go
ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
defer stop()

result, err := trexec.RunWithResult(ctx, "npm", []string{"run", "dev"},
	trexec.WithGracePeriod(5*time.Second),
	trexec.WithStdout(os.Stdout),
	trexec.WithStderr(os.Stderr),
)
if err != nil {
	log.Fatal(err) // the command did not start
}
fmt.Println(result.ExitCode, result.Cancelled, result.ForceKilled)
```

To get the output of a command:

```go
out, result, err := trexec.Output(ctx, "git", []string{"status", "--porcelain"})
```

All functions and options are on [pkg.go.dev](https://pkg.go.dev/github.com/M1ralai/trexec), and there are programs to run in [examples](examples).

## Packages

| Package | What it does |
|---|---|
| `trexec` | Runs a command and stops its process tree |
| `trexec/supervisor` | Keeps several commands running, restarts them with a growing delay |
| `trexec/watcher` | Restarts a command when files change |
| `trexec/telemetry` | Sends state changes and process counts to a log or a callback |
| `trexec/cobraexec` | Helpers for commands started from a cobra CLI |

## How it stops a tree

1. The context is cancelled.
2. The whole group gets a signal: `SIGTERM` by default, `CTRL_BREAK_EVENT` on Windows.
3. trexec waits for the grace period, 5 seconds by default.
4. If the command is still running, the group is killed with `SIGKILL` or `TerminateJobObject`.

On Linux the command is also killed when the program that started it dies (`PR_SET_PDEATHSIG`).

## Limits

- **Windows:** the Job Object is created with `SILENT_BREAKAWAY_OK`, so processes started by the command are not in the job. A process that ignores `CTRL_BREAK_EVENT` can survive the kill.
- **Unix:** a process that moves to another group or session is not stopped. If the command itself exits in the grace period, processes in its group that ignored the signal are not killed.
- **`WithResourceLimits`** only works on Windows. On Linux and macOS it does nothing.
- **`DescendantPIDs` and `ProcessesCleaned`** include the command itself. On macOS they contain only the command.

## License

MIT, see [LICENSE](LICENSE).
