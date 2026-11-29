# Benchmark (PRD 32.16)

`go run ./bench` measures a running server: it sends a generated dataset through the real capture
endpoint, waits until everything is stored, times the dashboard questions, and samples the server's
memory throughout. The dataset is fixed by `-seed`, so runs compare.

```sh
# a server to measure (PLATFORM_DEBUG_ADDR adds Go memory profiles on that address)
./platform serve --addr=127.0.0.1:8310 --data-dir=./bench-data --geo-header=X-Country
# make the owner with the setup link, then:
go run ./bench -url http://127.0.0.1:8310 -key pk_live_… -session <pp_session cookie> -pid <server pid> \
  -events 1000000                        # a burst, as fast as it goes
go run ./bench … -rate 100 -for 3m -workers 1 -batch 20   # steady load, the PRD's memory test
go run ./bench … -skip-load              # only the questions, on what is stored
```

Every number in the PRD is a target. Results go in `results/` as raw JSON with a note per run.

## 2026-11-21, first run (not the reference machine)

Apple M5, 16 GB, macOS 26.2, Go 1.27.4, `--duck-memory 256 --duck-threads 2` (defaults).
The reference runs (Oracle ARM VM, an amd64 VM, D10 and D100, three repeats each) are still to do.
macOS counts memory differently from Linux, so read the RSS figures as indicative.

Dataset: 1,000,058 events over 13 months (seed 32016), then 18,006 more at a steady rate.

| Test | Target | Measured | |
| --- | --- | --- | --- |
| Idle RSS | 50 MB | 57 to 60 MB | miss, small |
| RSS at 100 events/s, no queries | 100 MB | 87 MB | pass |
| RSS at 100 events/s with dashboard questions | 100 MB | 212 to 240 MB | **miss** (DuckDB working memory) |
| Ingest, burst | 400/s sustained | 43,000/s stored end to end (217,000/s accepted) | pass |
| Web overview p95, 30 days | 1.5 s | 0.03 to 0.05 s | pass |
| Trend by browser p95, 90 days | 2 s | 0.1 s | pass |
| Funnel p95, 5 steps, 30 days | 5 s | 0.09 s | pass |
| Retention p95, 8 weeks | 5 s | 0.13 s | pass |
| People list p95 | 2 s | 0.28 s | pass |
| Disk per event | 150 bytes | 87 bytes | pass |
| Binary size, DuckDB build | 100 MB | 76 MB (macOS), 100.5 MB (linux/amd64) | Linux just over |

With `--duck-memory 128 --duck-threads 1` every question still passes (people list p95 0.65 s) and
peak RSS with questions drops to 215 MB. At 64 MB the people list cannot run, so 128 is the floor.

What this run changed in the code:

- Ingest memory: a fresh zstd encoder window per core cost 80 MB; one small encoder now. The 24 h
  dedup kept every event id as a string (it would pass 800 MB a day at 100 events/s); it now keeps
  exact hashes for the current hour and a 0.1% Bloom filter per older hour, confirming filter hits
  against the store. Go heap after 1M events: 210 MB → 68 MB. Peak RSS: 674 MB → 425 MB.
- Go has a soft memory limit (`--go-memory`, 96 MB) so it collects before doubling its heap.
- DuckDB spills to `events/spill` instead of failing a question that needs more than its budget.

Open after this run: the questions' memory (DuckDB, not Go) is the remaining gap to the 100 MB
target with dashboards open; the reference-machine runs; D100; T300; restart time; event visibility.

## 2026-11-21, Linux (GitHub Actions ubuntu-24.04, 4 vCPU, amd64)

`bench/run.sh` via the bench workflow. RSS counts the binary's code pages (file-backed, shared,
droppable: about 60 MB of a 100 MB binary that is mostly DuckDB), so the table also shows owned
memory (RssAnon): what the process itself allocated. The PRD's targets are read against owned memory.

| Test | Target | Owned | RSS |
| --- | --- | --- | --- |
| Idle, after restart, 1M events stored | 50 MB | 16 MB | 76 MB |
| Steady 100 events/s for 3 min | 100 MB | 53 MB | 116 MB |
| Steady load, then dashboard questions (`--duck-memory 128`) | 100 MB | 147 MB | 214 MB |
| Same, `--duck-memory 256` | 100 MB | 175 MB | 244 MB |
| 1M burst, until stored | n/a | 345 MB | 412 MB |

Stored 25,000 events/s end to end in the burst; every question within target (people list p95
0.4 s, retention 0.2 s); 70 bytes per event on disk.

Remaining miss: owned memory while answering questions (DuckDB's working memory), 147 MB against 100.

## 2026-11-21, Linux, after the lighter questions

The people list pages before it reads accounts and properties; device ownership is a table kept at
ingest instead of a regrouping of every event; retention and the people overview find first-seen per
person. Results were checked identical to the previous version on 1M events.

| `--duck-memory` | Owned, steady load | Owned, with questions | Slowest question p95 |
| --- | --- | --- | --- |
| 48 MB | 63 MB | 80 MB | retention ran out of memory once in 10 |
| **64 MB (now the default and the floor)** | 61 MB | **96 MB** (target 100) | people list 0.20 s |
| 128 MB | 63 MB | 119 MB (was 147) | people list 0.20 s (was 0.40) |

Every question is now within its target at 64 MB. Untested: D100 (100M events), where a 64 MB
budget will spill to disk more; raise `--duck-memory` for big projects.
