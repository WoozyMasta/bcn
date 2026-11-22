// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import "sync"

// sharedEncodePool reuses workers between byte and HDR encoders.
var sharedEncodePool encodePool

// encodeJob carries a validated encode range and its completion state.
type encodeJob struct {
	wg      *sync.WaitGroup // Completion of this operation's jobs.
	rgba    []byte          // LDR source pixels.
	out     []byte          // Destination blocks.
	half    []uint16        // HDR source pixels, or nil for LDR.
	options EncodeOptions   // Resolved LDR options or HDR encode quality.
	format  Format          // LDR block format.
	start   int             // First block in the range.
	end     int             // One past the last block in the range.
	bx      int             // Number of blocks per row.
	width   int             // Image width in pixels.
	height  int             // Image height in pixels.
	signed  bool            // Use signed BC6H endpoints for HDR.
}

// encodePool keeps a fixed queue and grows to the highest worker count requested.
type encodePool struct {
	jobs    chan encodeJob // Queue sized to P on the first parallel operation.
	mu      sync.Mutex     // Protects pool initialization and worker growth.
	workers int            // Number of started workers.
}

// runEncodeJobs partitions a validated encode and waits for all its ranges.
//
//nolint:gocritic // This call owns the job template. Each send copies the range for a worker.
func runEncodeJobs(job encodeJob, total, workers, procs int) {
	workers = min(workers, procs)
	jobs := sharedEncodePool.grow(workers, procs)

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
func (p *encodePool) grow(workers, procs int) chan encodeJob {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.jobs == nil {
		p.jobs = make(chan encodeJob, procs)
	}

	for p.workers < workers {
		go encodeWorker(p.jobs)

		p.workers++
	}

	return p.jobs
}

// encodeWorker runs validated ranges and clears caller references before completion.
func encodeWorker(jobs <-chan encodeJob) {
	for job := range jobs {
		if job.half != nil {
			encodeRangeBC6H(job.half, job.out, job.width, job.height, job.bx,
				job.start, job.end, job.signed, job.options.QualityLevel)
		} else {
			_ = encodeBlockRange(job.format, job.rgba, job.out, job.width, job.height,
				job.bx, job.start, job.end, job.options)
		}

		wg := job.wg
		job = encodeJob{}

		wg.Done()
	}
}
