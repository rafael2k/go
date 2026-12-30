# Checking Go parallelism on 9front ARM64

The [MNT Reform report](https://github.com/golang/go/issues/76272#issuecomment-8224167104)
mentions a problem with `GOMAXPROCS > 1`. To narrow it down, first run
one executable at different settings. If the problem occurs during a
build, vary package parallelism separately.

## Fixed executable

Copy `probe.go` and `probe.rc` into a directory on the target machine.
Run these commands there with the ARM64 Go port installed.
Choose a fresh output name if the directory already contains a probe.
Save the kernel build date and exact Go revision with the transcript.

```rc
grep 'bootfs:|^cpu[0-9]+:' /dev/kmesg
go version
GOMAXPROCS=1 go build -p 1 -o probe probe.go
rc probe.rc ./probe
```

The script leaves the kernel CPU count unchanged. It runs one binary
three times and prints the actual CPU and Go processor counts. Each
process starts eight goroutines, locks four to separate OS threads,
grows the stacks, allocates 32 MiB in total and checks live data after
eight forced collections. The expected output has one PASS and END per
setting. A hang before "threads ready" is different from a heap or stack
mismatch in a later round. Capture the last line and the first unexpected
output. If a separate shell still responds, capture /dev/swap and ps.

## Build and test concurrency

The Go command takes its default package parallelism from GOMAXPROCS.
The compiler also uses it for backend concurrency. The dist test driver
can overlap test processes, and some runtime tests change GOMAXPROCS.
Start by repeating the original failing command at the same revision,
with the same filesystem and cache state. If it was a Go build, use
these controls, replacing the package list with the failing packages.

```rc
for(n in 1 2) {
    for(p in 1 2) {
        echo GOMAXPROCS $n build-p $p
        cat /dev/swap
        GOMAXPROCS=$n go build -a -p $p time go/parser
        echo result $status
    }
}
```

A failure at -p 2 with GOMAXPROCS=1 points toward simultaneous processes,
file server load or memory pressure. A failure at GOMAXPROCS=2 with
-p 1 warrants checking concurrency inside a process. For a compile
failure repeat with -gcflags=all=-c=1 to serialize compiler backend work.
The fixed executable removes the compiler and most filesystem traffic.
A single-CPU kernel is a separate control because GOMAXPROCS=1 still
allows the kernel to schedule multiple processes on different cores.
While the command runs, sample /dev/swap in a second shell. A sample
after a process exits can miss the peak.

If the Reform uses the i.MX8 kernel, check the kernel revision against
the [September page-out change](https://github.com/9space-os/9front/commit/ea52006f2ba6341b14c411df60546b5de71ff5b2)
for stalls under pressure. It reduced the page-out limit per cycle
from 256 MiB to 10 MiB on 64 KiB pages. For unexplained memory faults
or data mismatches, check for the [August TLB flush fix](https://github.com/9space-os/9front/commit/004e884245a426463d353c9585dfbde358dd2ac3).
Neither change has been linked to the reported issue.

## Selected runtime tests

```rc
GOMAXPROCS=1 go test -c -p 1 -o rtest runtime
for(n in 1 2 4) {
    GOMAXPROCS=$n ./rtest -test.short -test.timeout 3m -test.v -test.run '^Test(Scavenger|MemStats|GetgThreadSwitch|StackGrowth|TinyAlloc|ShrinkStackDuringBlockedSend|NoShrinkStackWhileParking|SelectStackAdjust)$' -test.count 3
    GOMAXPROCS=$n ./rtest -test.short -test.timeout 2m -test.run '^TestScavenger$' -test.count 50
}
```

## Local results on 30 December 2026

QEMU used four Cortex-A53 vCPUs, multithreaded TCG and 3072 MiB of RAM
with 9front 11952. The second kernel was a rebuild of 9qemu with only
PGSHIFT and EVASHIFT changed to match the
[i.MX8 layout](https://github.com/9space-os/9front/blob/dea566aeb58b4daeb7d9318420c5125893056386/sys/src/9/imx8/mem.h#L15-L21).
These runs reused the Go binaries from the validation of
[patch set 25](https://go-review.googlesource.com/c/go/+/719643/25).
They contain the `newosproc1` fix and report `go1.28-devel_1654a13776`.
The runtime test binary had SHA-256
d9b0f2af8c3afbbb792cb6771c376e738f7c2f3349cd2355beaf2bbf92f8740f.

| Guest kernel | Initial GOMAXPROCS | Eight runtime tests × 3 | Extra TestScavenger × 50 | Probe |
| --- | --- | --- | --- | --- |
| 4 KiB pages, EVASHIFT 36 | 1, 2, 4 | 72 passed | 150 passed | 6 passed |
| 64 KiB pages, EVASHIFT 34 | 1, 2, 4 | 72 passed | 150 passed | 6 passed |

On each kernel we ran the guest compiler and linker directly at each
setting and ran the resulting program. Objects and executables compared
byte for byte equal across settings. We then ran the first executable
again at all three settings using probe.rc.

On the 64 KiB guest we also compared one compiler with two concurrent
compilers writing separate files on HJFS at GOMAXPROCS=1 and 2. All six
objects matched. The highest one-second sample was 3038 of 32768 user
pages (about 190 MiB) and all samples showed zero swap in use.

This was a small workload. Full bootstrap, all.rc, high memory pressure
and physical Reform hardware remain untested in this comparison.
