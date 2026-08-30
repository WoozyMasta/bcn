// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

//go:build amd64 && !purego

package simd

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// TestDetectX86Features verifies CPUID leaf handling and XGETBV gating.
func TestDetectX86Features(t *testing.T) {
	const (
		requiredLeaf1Bits uint32 = cpuidFeatureXSAVE | cpuidFeatureOSXSAVE | cpuidFeatureAVX
		leaf7Bits         uint32 = cpuidFeatureAVX2 | cpuidFeatureBMI2
	)

	tests := []struct {
		name            string
		maxLeaf         uint32
		leaf1ECX        uint32
		leaf7EBX        uint32
		xcr0            uint32
		want            x86Features
		wantXGETBVCalls int
	}{
		{
			name:    "structured leaf unavailable",
			maxLeaf: cpuidLeafStructured - 1,
		},
		{
			name:            "XSAVE unavailable",
			maxLeaf:         cpuidLeafStructured,
			leaf1ECX:        cpuidFeatureOSXSAVE | cpuidFeatureAVX,
			leaf7EBX:        leaf7Bits,
			want:            x86Features{bmi2: true, osxsave: true},
			wantXGETBVCalls: 0,
		},
		{
			name:            "OSXSAVE unavailable",
			maxLeaf:         cpuidLeafStructured,
			leaf1ECX:        cpuidFeatureXSAVE | cpuidFeatureAVX,
			leaf7EBX:        leaf7Bits,
			want:            x86Features{bmi2: true},
			wantXGETBVCalls: 0,
		},
		{
			name:            "AVX unavailable",
			maxLeaf:         cpuidLeafStructured,
			leaf1ECX:        cpuidFeatureXSAVE | cpuidFeatureOSXSAVE,
			leaf7EBX:        leaf7Bits,
			want:            x86Features{bmi2: true, osxsave: true},
			wantXGETBVCalls: 0,
		},
		{
			name:            "XMM state unavailable",
			maxLeaf:         cpuidLeafStructured,
			leaf1ECX:        requiredLeaf1Bits,
			leaf7EBX:        leaf7Bits,
			xcr0:            1 << 2,
			want:            x86Features{bmi2: true, osxsave: true},
			wantXGETBVCalls: 1,
		},
		{
			name:            "YMM state unavailable",
			maxLeaf:         cpuidLeafStructured,
			leaf1ECX:        requiredLeaf1Bits,
			leaf7EBX:        leaf7Bits,
			xcr0:            1 << 1,
			want:            x86Features{bmi2: true, osxsave: true},
			wantXGETBVCalls: 1,
		},
		{
			name:            "BMI2 without AVX2",
			maxLeaf:         cpuidLeafStructured,
			leaf1ECX:        requiredLeaf1Bits,
			leaf7EBX:        cpuidFeatureBMI2,
			xcr0:            xcr0AVXState,
			want:            x86Features{avx: true, bmi2: true, osxsave: true},
			wantXGETBVCalls: 1,
		},
		{
			name:            "AVX2 and BMI2",
			maxLeaf:         cpuidLeafStructured,
			leaf1ECX:        requiredLeaf1Bits,
			leaf7EBX:        leaf7Bits,
			xcr0:            xcr0AVXState,
			want:            x86Features{avx: true, avx2: true, bmi2: true, osxsave: true},
			wantXGETBVCalls: 1,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			xgetbvCalls := 0
			queryCPUID := func(leaf, subleaf uint32) (eax, ebx, ecx, edx uint32) {
				if subleaf != 0 {
					t.Errorf("CPUID subleaf = %d, want 0", subleaf)
				}

				switch leaf {
				case cpuidLeafMaxBasic:
					return test.maxLeaf, 0, 0, 0

				case cpuidLeafBasicFeatures:
					return 0, 0, test.leaf1ECX, 0

				case cpuidLeafStructured:
					return 0, test.leaf7EBX, 0, 0

				default:
					return 0, 0, 0, 0
				}
			}
			queryXGETBV := func(index uint32) (eax, edx uint32) {
				xgetbvCalls++

				if index != 0 {
					t.Errorf("XGETBV index = %d, want 0", index)
				}

				return test.xcr0, 0
			}

			got := detectX86Features(queryCPUID, queryXGETBV)
			if got != test.want {
				t.Fatalf("detectX86Features() = %+v, want %+v", got, test.want)
			}

			if xgetbvCalls != test.wantXGETBVCalls {
				t.Fatalf("XGETBV calls = %d, want %d", xgetbvCalls, test.wantXGETBVCalls)
			}
		})
	}
}

// TestApplyGODEBUGCPUFeatures verifies supported CPU feature overrides.
func TestApplyGODEBUGCPUFeatures(t *testing.T) {
	hardware := x86Features{
		avx:     true,
		avx2:    true,
		bmi2:    true,
		osxsave: true,
	}

	tests := []struct {
		name     string
		features x86Features
		godebug  string
		want     x86Features
	}{
		{
			name:     "defaults preserve hardware",
			features: hardware,
			want:     hardware,
		},
		{
			name:     "all off",
			features: hardware,
			godebug:  "cpu.all=off",
		},
		{
			name:     "AVX off disables AVX2",
			features: hardware,
			godebug:  "cpu.avx=off",
			want:     x86Features{bmi2: true, osxsave: true},
		},
		{
			name:     "AVX2 off",
			features: hardware,
			godebug:  "cpu.avx2=off",
			want:     x86Features{avx: true, bmi2: true, osxsave: true},
		},
		{
			name:     "BMI2 off",
			features: hardware,
			godebug:  "cpu.bmi2=off",
			want:     x86Features{avx: true, avx2: true, osxsave: true},
		},
		{
			name:     "OSXSAVE off disables AVX2",
			features: hardware,
			godebug:  "cpu.osxsave=off",
			want:     x86Features{avx: true, bmi2: true},
		},
		{
			name:     "all resets earlier option",
			features: hardware,
			godebug:  "cpu.avx2=off,cpu.all=on",
			want:     hardware,
		},
		{
			name:     "specific option follows all",
			features: hardware,
			godebug:  "cpu.all=on,cpu.avx2=off",
			want:     x86Features{avx: true, bmi2: true, osxsave: true},
		},
		{
			name:     "specific options enable supported features after all off",
			features: hardware,
			godebug:  "cpu.all=off,cpu.avx=on,cpu.avx2=on,cpu.bmi2=on,cpu.osxsave=on",
			want:     hardware,
		},
		{
			name:    "unsupported features stay disabled",
			godebug: "cpu.all=on,cpu.avx=on,cpu.avx2=on,cpu.bmi2=on,cpu.osxsave=on",
		},
		{
			name:     "AVX2 cannot outlive AVX support",
			features: x86Features{avx2: true, bmi2: true, osxsave: true},
			godebug:  "cpu.avx2=on",
			want:     x86Features{bmi2: true, osxsave: true},
		},
		{
			name:     "unrelated and invalid settings are ignored",
			features: hardware,
			godebug:  "memprofilerate=1,cpu.avx=maybe,cpu.unknown=off",
			want:     hardware,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := applyGODEBUGCPUFeatures(test.features, test.godebug)
			if got != test.want {
				t.Fatalf("applyGODEBUGCPUFeatures() = %+v, want %+v", got, test.want)
			}
		})
	}
}

// TestCPUInitializationEnvironment verifies initialization from process variables.
func TestCPUInitializationEnvironment(t *testing.T) {
	if os.Getenv("BCN_SIMD_INIT_HELPER") == "1" {
		checkCPUInitializationEnvironment(t)

		return
	}

	hardware := detectX86Features(cpuid, xgetbv)

	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("locate test executable: %v", err)
	}

	tests := []struct {
		name    string
		pureGo  string
		godebug string
	}{
		{name: "default"},
		{name: "any non-empty BCN_PUREGO value disables", pureGo: "0"},
		{name: "all off", godebug: "cpu.all=off"},
		{name: "AVX off", godebug: "cpu.avx=off"},
		{name: "AVX2 off", godebug: "cpu.avx2=off"},
		{name: "BMI2 off", godebug: "cpu.bmi2=off"},
		{name: "OSXSAVE off", godebug: "cpu.osxsave=off"},
		{name: "all resets earlier option", godebug: "cpu.avx2=off,cpu.all=on"},
		{name: "specific option follows all", godebug: "cpu.all=on,cpu.avx2=off"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			features := applyGODEBUGCPUFeatures(hardware, test.godebug)
			wantEnabled := test.pureGo == ""
			wantAVX2 := wantEnabled && features.avx2
			wantAVX2BMI2 := wantAVX2 && features.bmi2

			command := exec.Command(executable, "-test.run=^TestCPUInitializationEnvironment$")
			command.Env = cpuInitTestEnvironment(
				test.pureGo,
				test.godebug,
				wantEnabled,
				wantAVX2,
				wantAVX2BMI2,
			)

			output, err := command.CombinedOutput()
			if err != nil {
				t.Fatalf("helper process: %v\n%s", err, output)
			}
		})
	}
}

// checkCPUInitializationEnvironment checks feature globals against helper inputs.
func checkCPUInitializationEnvironment(t *testing.T) {
	t.Helper()

	wantEnabled, err := strconv.ParseBool(os.Getenv("BCN_SIMD_WANT_ENABLED"))
	if err != nil {
		t.Fatalf("parse expected Enabled: %v", err)
	}

	wantAVX2, err := strconv.ParseBool(os.Getenv("BCN_SIMD_WANT_AVX2"))
	if err != nil {
		t.Fatalf("parse expected HasAVX2: %v", err)
	}

	wantAVX2BMI2, err := strconv.ParseBool(os.Getenv("BCN_SIMD_WANT_AVX2_BMI2"))
	if err != nil {
		t.Fatalf("parse expected HasAVX2BMI2: %v", err)
	}

	if Enabled != wantEnabled {
		t.Errorf("Enabled = %t, want %t", Enabled, wantEnabled)
	}

	if HasAVX2 != wantAVX2 {
		t.Errorf("HasAVX2 = %t, want %t", HasAVX2, wantAVX2)
	}

	if HasAVX2BMI2 != wantAVX2BMI2 {
		t.Errorf("HasAVX2BMI2 = %t, want %t", HasAVX2BMI2, wantAVX2BMI2)
	}
}

// cpuInitTestEnvironment builds a subprocess environment without inherited CPU overrides.
func cpuInitTestEnvironment(
	pureGo string,
	godebug string,
	wantEnabled bool,
	wantAVX2 bool,
	wantAVX2BMI2 bool,
) []string {
	env := make([]string, 0, len(os.Environ())+6)
	for _, entry := range os.Environ() {
		key, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}

		switch {
		case strings.EqualFold(key, "BCN_PUREGO"),
			strings.EqualFold(key, "GODEBUG"),
			strings.EqualFold(key, "BCN_SIMD_INIT_HELPER"),
			strings.EqualFold(key, "BCN_SIMD_WANT_ENABLED"),
			strings.EqualFold(key, "BCN_SIMD_WANT_AVX2"),
			strings.EqualFold(key, "BCN_SIMD_WANT_AVX2_BMI2"):
			continue
		}

		env = append(env, entry)
	}

	env = append(
		env,
		"BCN_SIMD_INIT_HELPER=1",
		"BCN_SIMD_WANT_ENABLED="+strconv.FormatBool(wantEnabled),
		"BCN_SIMD_WANT_AVX2="+strconv.FormatBool(wantAVX2),
		"BCN_SIMD_WANT_AVX2_BMI2="+strconv.FormatBool(wantAVX2BMI2),
	)
	if pureGo != "" {
		env = append(env, "BCN_PUREGO="+pureGo)
	}

	if godebug != "" {
		env = append(env, "GODEBUG="+godebug)
	}

	return env
}
