// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import "runtime"

const (
	blockGrain            = 256  // Blocks per worker for typical encode and HDR decode.
	cheapDecodeBlockGrain = 4096 // Keep small BC1–BC5 decodes on the direct path.
	searchBlockGrain      = 128  // BC6H/BC7 search pays for dispatch at smaller ranges.
	searchAutoLimit       = 16   // Preserve the measured search scaling point at high P.
)

// blockWorkers snapshots GOMAXPROCS when the operation can use multiple workers.
func blockWorkers(total, requested, grain, autoLimit int) (workers, procs int) {
	if requested == 1 || total/grain < 2 {
		return 1, 1
	}

	procs = runtime.GOMAXPROCS(0)

	return selectBlockWorkers(total, requested, procs, grain, autoLimit), procs
}

// selectBlockWorkers caps requested concurrency by available processors and work.
// An auto limit of zero lets automatic selection use all available processors.
func selectBlockWorkers(total, requested, procs, grain, autoLimit int) int {
	if requested <= 0 {
		requested = procs
		if autoLimit > 0 {
			requested = autoLimit
		}
	}

	return max(1, min(requested, procs, total/grain))
}
