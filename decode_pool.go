// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import "sync"

// sharedDecodePool reuses workers between byte and HDR decoders.
var sharedDecodePool decodePool

// decodeJob carries a validated decode range and its completion state.
type decodeJob struct {
	wg     *sync.WaitGroup // Completion of this operation's jobs.
	data   []byte          // Source blocks.
	out    []byte          // LDR destination pixels.
	half   []uint16        // HDR destination pixels, or nil for LDR.
	format Format          // LDR block format.
	start  int             // First block in the range.
	end    int             // One past the last block in the range.
	bx     int             // Number of blocks per row.
	width  int             // Image width in pixels.
	height int             // Image height in pixels.
	signed bool            // Use signed BC6H endpoints for HDR.
}

// decodePool keeps a fixed queue and grows to the highest worker count requested.
type decodePool struct {
	jobs    chan decodeJob // Queue sized to P on the first parallel operation.
	mu      sync.Mutex     // Protects pool initialization and worker growth.
	workers int            // Number of started workers.
}

// runDecodeJobs partitions a validated decode and waits for all its ranges.
//
//nolint:gocritic // This call owns the job template. Each send copies the range for a worker.
func runDecodeJobs(job decodeJob, total, workers, procs int) {
	workers = min(workers, procs)
	jobs := sharedDecodePool.grow(workers, procs)

	var wg sync.WaitGroup

	wg.Add(workers)

	job.wg = &wg

	for w := range workers {
		job.start, job.end = splitBlockRange(total, workers, w)
		jobs <- job
	}

	wg.Wait()
}

// grow starts only the additional workers needed and retains the same queue.
func (p *decodePool) grow(workers, procs int) chan decodeJob {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.jobs == nil {
		p.jobs = make(chan decodeJob, procs)
	}

	for p.workers < workers {
		go decodeWorker(p.jobs)

		p.workers++
	}

	return p.jobs
}

// decodeWorker runs validated ranges and clears caller references before completion.
func decodeWorker(jobs <-chan decodeJob) {
	for job := range jobs {
		if job.half != nil {
			decodeRangeBC6H(job.data, job.half, job.width, job.height, job.bx, job.start, job.end, job.signed)
		} else {
			_ = decodeBlockRange(job.format, job.data, job.out, job.width, job.height, job.bx, job.start, job.end)
		}

		wg := job.wg
		job = decodeJob{}

		wg.Done()
	}
}
