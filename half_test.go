// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import (
	"math"
	"testing"
)

// halfConversionBenchmarkSink keeps conversion results observable.
var halfConversionBenchmarkSink uint16

// TestFloat32ToFloat16BoundaryRounding checks independent IEEE rounding boundaries.
func TestFloat32ToFloat16BoundaryRounding(t *testing.T) {
	// 0x03ff and 0x0400 are 1023*2^-24 and 1024*2^-24; RNE picks even 0x0400.
	subnormalNormalMidpoint := float32(math.Ldexp(2047, -25))
	// 0x3fff and 0x4000 straddle 2.0; their exact midpoint rounds to even 0x4000.
	normalCarryMidpoint := float32(math.Ldexp(4095, -11))
	zeroSubnormalMidpoint := float32(math.Ldexp(1, -25))
	overflowMidpoint := float32(65520)

	tests := []struct {
		name  string
		value float32
		want  uint16
	}{
		{
			name:  "largest subnormal side",
			value: math.Nextafter32(subnormalNormalMidpoint, 0),
			want:  0x03ff,
		},
		{
			name:  "subnormal to normal tie",
			value: subnormalNormalMidpoint,
			want:  0x0400,
		},
		{
			name:  "smallest normal side",
			value: math.Nextafter32(subnormalNormalMidpoint, 1),
			want:  0x0400,
		},
		{
			name:  "negative largest subnormal side",
			value: math.Nextafter32(-subnormalNormalMidpoint, 0),
			want:  0x83ff,
		},
		{
			name:  "negative subnormal to normal tie",
			value: -subnormalNormalMidpoint,
			want:  0x8400,
		},
		{
			name:  "negative smallest normal side",
			value: math.Nextafter32(-subnormalNormalMidpoint, -1),
			want:  0x8400,
		},
		{
			name:  "zero to subnormal below tie",
			value: math.Nextafter32(zeroSubnormalMidpoint, 0),
			want:  0x0000,
		},
		{
			name:  "zero to subnormal tie",
			value: zeroSubnormalMidpoint,
			want:  0x0000,
		},
		{
			name:  "zero to subnormal above tie",
			value: math.Nextafter32(zeroSubnormalMidpoint, 1),
			want:  0x0001,
		},
		{
			name:  "negative zero to subnormal tie",
			value: -zeroSubnormalMidpoint,
			want:  0x8000,
		},
		{
			name:  "negative zero to subnormal below tie",
			value: math.Nextafter32(-zeroSubnormalMidpoint, -1),
			want:  0x8001,
		},
		{
			name:  "normal carry below tie",
			value: math.Nextafter32(normalCarryMidpoint, 0),
			want:  0x3fff,
		},
		{
			name:  "normal carry tie",
			value: normalCarryMidpoint,
			want:  0x4000,
		},
		{
			name:  "normal carry above tie",
			value: math.Nextafter32(normalCarryMidpoint, 3),
			want:  0x4000,
		},
		{
			name:  "negative normal carry tie",
			value: -normalCarryMidpoint,
			want:  0xc000,
		},
		{
			name:  "maximum finite half",
			value: 65504,
			want:  0x7bff,
		},
		{
			name:  "overflow threshold below",
			value: math.Nextafter32(overflowMidpoint, 0),
			want:  0x7bff,
		},
		{
			name:  "overflow threshold tie",
			value: overflowMidpoint,
			want:  0x7c00,
		},
		{
			name:  "overflow threshold above",
			value: math.Nextafter32(overflowMidpoint, float32(math.Inf(1))),
			want:  0x7c00,
		},
		{
			name:  "negative maximum finite half",
			value: -65504,
			want:  0xfbff,
		},
		{
			name:  "negative overflow threshold toward zero",
			value: math.Nextafter32(-overflowMidpoint, 0),
			want:  0xfbff,
		},
		{
			name:  "negative overflow threshold tie",
			value: -overflowMidpoint,
			want:  0xfc00,
		},
		{
			name:  "negative overflow threshold away from zero",
			value: math.Nextafter32(-overflowMidpoint, float32(math.Inf(-1))),
			want:  0xfc00,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := float32ToFloat16(test.value); got != test.want {
				t.Fatalf("float32ToFloat16(%g) = %#04x, want %#04x", test.value, got, test.want)
			}
		})
	}
}

// TestFloat32ToFloat16SpecialValues checks signed zero, infinity, and quiet NaN conversion.
func TestFloat32ToFloat16SpecialValues(t *testing.T) {
	tests := []struct {
		name string
		bits uint32
		want uint16
	}{
		{name: "positive zero", bits: 0x00000000, want: 0x0000},
		{name: "negative zero", bits: 0x80000000, want: 0x8000},
		{name: "positive infinity", bits: 0x7f800000, want: 0x7c00},
		{name: "negative infinity", bits: 0xff800000, want: 0xfc00},
		{name: "positive quiet NaN", bits: 0x7fc00001, want: 0x7e00},
		{name: "negative quiet NaN", bits: 0xffc00001, want: 0xfe00},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			value := math.Float32frombits(test.bits)
			if got := float32ToFloat16(value); got != test.want {
				t.Fatalf("float32ToFloat16(%#08x) = %#04x, want %#04x", test.bits, got, test.want)
			}
		})
	}
}

// TestFloat16RoundTripCanonicalNaN checks every half pattern with canonical quiet NaNs.
func TestFloat16RoundTripCanonicalNaN(t *testing.T) {
	for value := uint32(0); value <= 0xffff; value++ {
		half := uint16(value)
		want := half

		if half&0x7c00 == 0x7c00 && half&0x03ff != 0 {
			want = half&0x8000 | 0x7e00
		}

		converted := float16ToFloat32(half)
		if got := float32ToFloat16(converted); got != want {
			t.Fatalf("half %#04x -> float32 bits %#08x -> half %#04x, want %#04x",
				half, math.Float32bits(converted), got, want)
		}
	}
}

// BenchmarkFloat32ToFloat16 measures ordinary and boundary conversion paths.
func BenchmarkFloat32ToFloat16(b *testing.B) {
	tests := []struct {
		name  string
		value float32
	}{
		{name: "normal", value: 0.15625},
		{name: "subnormal_to_normal_boundary", value: float32(math.Ldexp(2047, -25))},
	}

	for _, test := range tests {
		b.Run(test.name, func(b *testing.B) {
			inputs := [2]float32{
				test.value,
				math.Nextafter32(test.value, float32(math.Inf(1))),
			}

			for i := 0; i < b.N; i++ {
				halfConversionBenchmarkSink = float32ToFloat16(inputs[i&1])
			}
		})
	}
}
