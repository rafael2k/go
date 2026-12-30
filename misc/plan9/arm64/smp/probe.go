// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Keep the workload constant as GOMAXPROCS changes. Import only runtime
// so the program can also be built by a stand-alone bootstrap compiler.
package main

import "runtime"

const workers = 8

// Each worker grows its stack, yields and verifies its live stack frames.
//
//go:noinline
func descend(depth, seed int) {
	var frame [1024]byte
	for j := 0; j < len(frame); j += 31 {
		frame[j] = byte(seed + depth + j)
	}
	if depth > 0 {
		descend(depth-1, seed)
	} else {
		runtime.Gosched()
	}
	for j := 0; j < len(frame); j += 31 {
		if frame[j] != byte(seed+depth+j) {
			panic("stack mismatch")
		}
	}
}

func work(id int, ready chan<- int, start <-chan struct{}, out chan<- []byte) {
	// Keep four different OS threads alive across the barrier even at P=1.
	if id < workers/2 {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
	}
	ready <- id
	<-start
	for round := 0; round < 8; round++ {
		descend(24, id+round)
		b := make([]byte, 512<<10)
		for j := 0; j < len(b); j += 4096 {
			b[j] = byte(id + round + j/4096)
		}
		// Transfer ownership through a channel while other workers allocate.
		out <- b
	}
}

func main() {
	println(runtime.Version(), runtime.GOOS, runtime.GOARCH, "cpus", runtime.NumCPU(), "GOMAXPROCS", runtime.GOMAXPROCS(0))
	ready := make(chan int)
	start := make(chan struct{})
	var results [workers]chan []byte
	for id := range results {
		results[id] = make(chan []byte)
		go work(id, ready, start, results[id])
	}
	for range results {
		<-ready
	}
	println("threads ready")
	close(start)
	for round := 0; round < 8; round++ {
		var live [workers][]byte
		for i, ch := range results {
			live[i] = <-ch
		}
		runtime.GC()
		for i, b := range live {
			for j := 0; j < len(b); j += 4096 {
				if b[j] != byte(i+round+j/4096) {
					println("round", round, "worker", i, "offset", j)
					panic("heap mismatch")
				}
			}
		}
	}
	println("PASS")
}
