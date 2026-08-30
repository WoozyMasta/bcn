// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

//go:build amd64 && !purego

// The assembly kernels (kernels_amd64.s, kernels_stubs_amd64.go) are generated
// by the build-time-only module in ./asmgen; regenerate with `make generate`.

package simd

import (
	"os"
	"strings"
)

// CPUID leaf identifiers used to query the maximum basic leaf and x86 features.
const (
	cpuidLeafMaxBasic      = 0
	cpuidLeafBasicFeatures = 1
	cpuidLeafStructured    = 7
)

// CPUID feature bits needed to safely dispatch the amd64 SIMD kernels.
const (
	cpuidFeatureXSAVE   = 1 << 26
	cpuidFeatureOSXSAVE = 1 << 27
	cpuidFeatureAVX     = 1 << 28
	cpuidFeatureAVX2    = 1 << 5
	cpuidFeatureBMI2    = 1 << 8
	xcr0AVXState        = 1<<1 | 1<<2
)

var (
	// Enabled gates all assembly kernels. SSE2 is part of the amd64 baseline;
	// any non-empty BCN_PUREGO value disables the assembly path.
	Enabled = os.Getenv("BCN_PUREGO") == ""

	// HasAVX2 enables AVX2 kernels when both CPU and OS vector state allow them.
	HasAVX2 = Enabled && detectedCPUFeatures.avx2

	// HasAVX2BMI2 additionally requires BMI2 for PDEP-based decode kernels.
	HasAVX2BMI2 = HasAVX2 && detectedCPUFeatures.bmi2

	// detectedCPUFeatures contains hardware capabilities after GODEBUG filtering.
	detectedCPUFeatures = applyGODEBUGCPUFeatures(
		detectX86Features(cpuid, xgetbv),
		os.Getenv("GODEBUG"),
	)
)

// x86Features records the x86 instruction and OS state needed by this package.
type x86Features struct {
	avx     bool // CPU and OS state permit AVX execution.
	avx2    bool // AVX execution state and the AVX2 CPUID bit are present.
	bmi2    bool // The BMI2 CPUID bit is present.
	osxsave bool // The OSXSAVE CPUID bit is present.
}

// cpuid reads the requested CPUID leaf and subleaf.
func cpuid(leaf, subleaf uint32) (eax, ebx, ecx, edx uint32)

// xgetbv reads the requested extended control register.
func xgetbv(index uint32) (eax, edx uint32)

// detectX86Features detects only the x86 features required by the SIMD kernels.
// XGETBV is called only after XSAVE, OSXSAVE, and AVX are all reported.
func detectX86Features(
	queryCPUID func(leaf, subleaf uint32) (eax, ebx, ecx, edx uint32),
	queryXGETBV func(index uint32) (eax, edx uint32),
) x86Features {
	maxBasicLeaf, _, _, _ := queryCPUID(cpuidLeafMaxBasic, 0)
	if maxBasicLeaf < cpuidLeafStructured {
		return x86Features{}
	}

	_, _, featureECX, _ := queryCPUID(cpuidLeafBasicFeatures, 0)
	hasXSAVE := featureECX&cpuidFeatureXSAVE != 0
	hasOSXSAVE := featureECX&cpuidFeatureOSXSAVE != 0
	hasAVX := featureECX&cpuidFeatureAVX != 0

	hasAVXState := false

	if hasXSAVE && hasOSXSAVE && hasAVX {
		xcr0, _ := queryXGETBV(0)
		hasAVXState = xcr0&xcr0AVXState == xcr0AVXState
	}

	_, structuredEBX, _, _ := queryCPUID(cpuidLeafStructured, 0)

	return x86Features{
		avx:     hasAVXState,
		avx2:    hasAVXState && structuredEBX&cpuidFeatureAVX2 != 0,
		bmi2:    structuredEBX&cpuidFeatureBMI2 != 0,
		osxsave: hasOSXSAVE,
	}
}

// applyGODEBUGCPUFeatures applies supported cpu.*=on/off overrides left to right.
// cpu.all resets the AVX, AVX2, BMI2, and OSXSAVE requests;
// a later specific option overrides its request.
// Enabled features remain limited to CPUID and XCR0 support,
// and AVX2 also requires AVX and OSXSAVE to remain enabled.
func applyGODEBUGCPUFeatures(features x86Features, godebug string) x86Features {
	avxEnabled := true
	avx2Enabled := true
	bmi2Enabled := true
	osxsaveEnabled := true

	for _, setting := range strings.Split(godebug, ",") {
		if !strings.HasPrefix(setting, "cpu.") {
			continue
		}

		name, value, ok := strings.Cut(setting[len("cpu."):], "=")
		if !ok || (value != "on" && value != "off") {
			continue
		}

		enable := value == "on"

		switch name {
		case "all":
			avxEnabled = enable
			avx2Enabled = enable
			bmi2Enabled = enable
			osxsaveEnabled = enable

		case "avx":
			avxEnabled = enable

		case "avx2":
			avx2Enabled = enable

		case "bmi2":
			bmi2Enabled = enable

		case "osxsave":
			osxsaveEnabled = enable
		}
	}

	features.avx = features.avx && avxEnabled
	features.avx2 = features.avx2 &&
		features.avx &&
		features.osxsave &&
		avxEnabled &&
		avx2Enabled &&
		osxsaveEnabled
	features.bmi2 = features.bmi2 && bmi2Enabled
	features.osxsave = features.osxsave && osxsaveEnabled

	return features
}
