# Performance

## `cos statusline` run time

Claude Code starts the status line command after every assistant message, so its run time matters. Measured with `just bench-statusline`, which runs the binary as Claude Code does (a new process, the recorded status line JSON on stdin) and times each run until the process exits. Each case is 200 runs.

### MacBook Pro, Apple M2 Pro, 16 GB, macOS 26.6, 2026-12-22

The stack ran in Colima (4 CPUs, 4 GB). Go 1.27.2, `go build -trimpath`.

| Case | Runs | p50 | p95 | max |
| --- | --- | --- | --- | --- |
| collector up, sending every run | 200 | 7.9 ms | 9.3 ms | 677.8 ms |
| collector up, default 15 s throttle | 200 | 5.9 ms | 6.5 ms | 8.5 ms |
| collector down (connection refused) | 200 | 6.0 ms | 6.9 ms | 8.6 ms |

The single 678 ms run was most likely macOS checking the freshly built binary on its first launch; the p95 of that case was 9.3 ms.

### GitHub Actions, `ubuntu-24.04` runner

The CI job runs the same benchmark after the end-to-end tests, with the stack running in Docker on the same runner, and writes the table to the job summary. Recorded from [run 51088133774](https://github.com/syedshariq-a/claude-observability-stack/actions/runs/51088133774) on 2026-12-22, Go 1.27.x:

| Case | Runs | p50 | p95 | max |
| --- | --- | --- | --- | --- |
| collector up, sending every run | 200 | 5.8 ms | 7.7 ms | 15.4 ms |
| collector up, default 15 s throttle | 200 | 4.4 ms | 5.1 ms | 7.9 ms |
| collector down (connection refused) | 200 | 4.6 ms | 5.3 ms | 8.0 ms |

### What bounds it

A collector that accepts the connection and never answers costs at most the 150 ms deadline: a unit test checks that the whole run stays within the deadline plus 20 ms, with both the collector and Alertmanager hanging.
