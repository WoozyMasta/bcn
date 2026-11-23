// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package bcn

import "math"

const (
	// QualityLevelFast prioritizes speed over quality.
	QualityLevelFast = 1
	// QualityLevelBalanced is the default, balancing speed and quality.
	QualityLevelBalanced = 6
	// QualityLevelBest prioritizes quality and can be slower.
	QualityLevelBest = 8

	// qualityLevelMin is the lowest accepted encoder quality level.
	qualityLevelMin = 1
	// qualityLevelMax is the highest accepted encoder quality level.
	qualityLevelMax = 10
	// minRGBWeightSum keeps fixedRGBWeights' scale finite with rounding headroom.
	minRGBWeightSum = 2048.0 / math.MaxFloat64
)

// Presets for RGBWeights when encoding BC1/BC3 RGB block.
var (
	// DefaultRGBWeights is luminance-oriented (green dominant). Use for typical photos/UI.
	DefaultRGBWeights = RGBWeights{R: 0.3, G: 0.6, B: 0.1}
	// BalancedRGBWeights treats R, G, B equally. Use when all channels matter (e.g. normal maps).
	BalancedRGBWeights = RGBWeights{R: 1.0 / 3.0, G: 1.0 / 3.0, B: 1.0 / 3.0}
)

// Fixed-point forms of the weight presets.
var (
	defaultWeightsFP  = fixedRGBWeights(DefaultRGBWeights.R, DefaultRGBWeights.G, DefaultRGBWeights.B)
	balancedWeightsFP = fixedRGBWeights(BalancedRGBWeights.R, BalancedRGBWeights.G, BalancedRGBWeights.B)
)

// RGBWeights are used when choosing BC1 palette indices (and in refinement).
// R, G, B are relative weights; they are normalized when used.
// Negative and non-finite components are treated as zero.
// Used to preserve channels that matter (e.g. blue in normal maps).
type RGBWeights struct {
	R, G, B float64
}

// rgbWeightsFP holds fixed-point channel weights normalized to sum ~1024.
// The error metric is scale-invariant, so normalization keeps per-pixel
// weighted SSE below 255^2*1026 (fits int32) without changing any decision.
type rgbWeightsFP struct {
	r, g, b int32
}

// EncodeOptions configures block encoding and mipmap generation.
// An options value may be shared by concurrent calls if it and its pointed-to values
// are not modified while those calls are running.
type EncodeOptions struct {
	// RGBWeights overrides weights for BC1 palette index selection (R, G, B). Nil = default;
	// for BC3, if nil and block has constant R (e.g. nohq), Balanced is used automatically.
	RGBWeights *RGBWeights
	// Refinement overrides quality behavior when non-nil (applied on top of QualityLevel).
	Refinement *RefinementOptions
	// qualitySettings is an internal cache of quality settings derived from QualityLevel and Refinement.
	qualitySettings *qualitySettings
	// weightsFP is an internal fixed-point cache of RGBWeights.
	weightsFP *rgbWeightsFP
	// QualityLevel provides a 1..10 quality scale. 0 = default (Balanced).
	// Recommended: 1=fast, 6=balanced, 8=best, 9-10=extreme.
	//
	// Beyond level 1, endpoint selection adds a PCA seed, a grid search,
	// and a least-squares endpoint refit (see RefinementOptions.LSQIters).
	// The refit trades some encode speed for higher quality.
	QualityLevel int
	// Workers limits internal parallelism. Values <= 0 select workers automatically.
	// 1 runs synchronously. Values > 1 cap the worker count, which is also limited
	// by GOMAXPROCS and the amount of work.
	Workers int
	// GenerateMipmaps enables mipmap generation from the input image.
	GenerateMipmaps bool
	// UseSRGB enables sRGB-aware downscale for mip generation.
	UseSRGB bool
	// AlphaThreshold controls BC1 1-bit alpha cutout (1..255). Zero uses the default of 128.
	AlphaThreshold uint8
}

// DecodeOptions configures block decoding.
type DecodeOptions struct {
	// Workers limits internal parallelism. Values <= 0 select workers automatically.
	// 1 runs synchronously. Values > 1 cap the worker count, which is also limited
	// by GOMAXPROCS and the amount of work.
	Workers int
}

// RefinementOptions allows overriding quality behavior derived from QualityLevel.
// Nil fields mean "use defaults".
type RefinementOptions struct {
	UsePCA     *bool // UsePCA overrides quality behavior derived from QualityLevel.
	ColorTries *int  // ColorTries overrides quality behavior derived from QualityLevel.
	AlphaTries *int  // AlphaTries overrides quality behavior derived from QualityLevel.

	// ColorStep overrides the RGB565 search radius, clamped to 1..2; nil uses the quality preset.
	ColorStep *int

	// LSQIters overrides the least-squares endpoint polish iterations applied after the grid search.
	// 0 disables LSQ (grid search still runs); nil uses the quality-derived default.
	LSQIters *int
}

// qualitySettings stores resolved low-level encoder tuning knobs.
type qualitySettings struct {
	colorTries    int
	colorStep     int
	alphaTries    int
	lsqIters      int
	bc7Partitions int
	usePCA        bool
}

// fixedRGBWeights converts relative float weights to the fixed-point scale.
// Negative and non-finite weights are treated as zero; an all-zero set stays all-zero.
func fixedRGBWeights(rw, gw, bw float64) rgbWeightsFP {
	rw = math.Max(rw, 0)
	gw = math.Max(gw, 0)
	bw = math.Max(bw, 0)

	sum := rw + gw + bw
	if sum == 0 {
		return rgbWeightsFP{}
	}

	if !(sum > 0) || sum > math.MaxFloat64 || sum < minRGBWeightSum {
		return fixedRGBWeightsByMaximum(rw, gw, bw)
	}

	s := 1024.0 / sum

	return rgbWeightsFP{
		r: int32(math.Round(rw * s)),
		g: int32(math.Round(gw * s)),
		b: int32(math.Round(bw * s)),
	}
}

// fixedRGBWeightsByMaximum scales exceptional magnitudes without overflowing.
func fixedRGBWeightsByMaximum(rw, gw, bw float64) rgbWeightsFP {
	if !(rw >= 0) || math.IsInf(rw, 1) {
		rw = 0
	}

	if !(gw >= 0) || math.IsInf(gw, 1) {
		gw = 0
	}

	if !(bw >= 0) || math.IsInf(bw, 1) {
		bw = 0
	}

	maxWeight := max(rw, gw, bw)
	if maxWeight == 0 {
		return rgbWeightsFP{}
	}

	rw /= maxWeight
	gw /= maxWeight
	bw /= maxWeight
	sum := rw + gw + bw
	scale := 1024.0 / sum

	return rgbWeightsFP{
		r: int32(math.Round(rw * scale)),
		g: int32(math.Round(gw * scale)),
		b: int32(math.Round(bw * scale)),
	}
}

// normalizeEncodeOptions applies defaults, bounds and cached derived settings.
func normalizeEncodeOptions(opts *EncodeOptions) EncodeOptions {
	if opts == nil {
		out := EncodeOptions{QualityLevel: QualityLevelBalanced, AlphaThreshold: 128}
		qs := resolveQualitySettings(out)
		out.qualitySettings = &qs

		return out
	}

	out := *opts
	if out.AlphaThreshold == 0 {
		out.AlphaThreshold = 128
	}

	if out.QualityLevel == 0 {
		out.QualityLevel = QualityLevelBalanced
	}

	if out.QualityLevel < qualityLevelMin {
		out.QualityLevel = qualityLevelMin
	}

	if out.QualityLevel > qualityLevelMax {
		out.QualityLevel = qualityLevelMax
	}

	if out.RGBWeights != nil {
		fp := fixedRGBWeights(out.RGBWeights.R, out.RGBWeights.G, out.RGBWeights.B)
		out.weightsFP = &fp
	}

	qs := resolveQualitySettings(out)
	out.qualitySettings = &qs

	return out
}

// qualitySettingsForOpts returns cached settings when available, otherwise resolves them.
func qualitySettingsForOpts(opts EncodeOptions) qualitySettings {
	if opts.qualitySettings != nil {
		return *opts.qualitySettings
	}

	return resolveQualitySettings(opts)
}

// resolveQualitySettings combines QualityLevel and optional Refinement overrides.
func resolveQualitySettings(opts EncodeOptions) qualitySettings {
	var settings qualitySettings

	if opts.QualityLevel == 0 {
		settings = qualitySettingsFromLevel(QualityLevelBalanced)
	} else {
		settings = qualitySettingsFromLevel(opts.QualityLevel)
	}

	if settings.colorStep < 1 {
		settings.colorStep = 1
	}

	if settings.alphaTries == 0 {
		settings.alphaTries = settings.colorTries
	}

	if opts.Refinement != nil {
		ref := opts.Refinement
		if ref.UsePCA != nil {
			settings.usePCA = *ref.UsePCA
		}

		if ref.ColorTries != nil {
			settings.colorTries = clampNonNegative(*ref.ColorTries)
		}

		if ref.AlphaTries != nil {
			settings.alphaTries = clampNonNegative(*ref.AlphaTries)
		}

		if ref.ColorStep != nil {
			step := min(max(*ref.ColorStep, 1), maxRGB565Step)
			settings.colorStep = step
		}

		if ref.LSQIters != nil {
			settings.lsqIters = clampNonNegative(*ref.LSQIters)
		}
	}

	return settings
}

// qualitySettingsFromLevel maps a 1..10 quality level to concrete search settings.
//
// lsqIters caps the least-squares endpoint polish iterations applied after the grid search;
// it converges and breaks early, so the cap is a safety bound, not a fixed cost.
// Level 1 stays a pure fast path (no refinement, no LSQ).
func qualitySettingsFromLevel(level int) qualitySettings {
	switch level {
	case 1:
		return qualitySettings{
			usePCA:        false,
			colorTries:    0,
			colorStep:     1,
			alphaTries:    0,
			lsqIters:      0,
			bc7Partitions: 0,
		}

	case 2:
		return qualitySettings{
			usePCA:        false,
			colorTries:    8,
			colorStep:     1,
			alphaTries:    8,
			lsqIters:      2,
			bc7Partitions: 4,
		}

	case 3:
		return qualitySettings{
			usePCA:        false,
			colorTries:    16,
			colorStep:     1,
			alphaTries:    16,
			lsqIters:      2,
			bc7Partitions: 4,
		}

	case 4:
		return qualitySettings{
			usePCA:        false,
			colorTries:    32,
			colorStep:     1,
			alphaTries:    32,
			lsqIters:      2,
			bc7Partitions: 8,
		}

	case 5:
		return qualitySettings{
			usePCA:        true,
			colorTries:    32,
			colorStep:     1,
			alphaTries:    32,
			lsqIters:      2,
			bc7Partitions: 8,
		}

	case 6:
		return qualitySettings{
			usePCA:        true,
			colorTries:    64,
			colorStep:     1,
			alphaTries:    64,
			lsqIters:      2,
			bc7Partitions: 8,
		}

	case 7:
		return qualitySettings{
			usePCA:        true,
			colorTries:    96,
			colorStep:     1,
			alphaTries:    96,
			lsqIters:      2,
			bc7Partitions: 16,
		}

	case 8:
		return qualitySettings{
			usePCA:        true,
			colorTries:    256,
			colorStep:     2,
			alphaTries:    256,
			lsqIters:      4,
			bc7Partitions: 16,
		}

	case 9:
		return qualitySettings{
			usePCA:        true,
			colorTries:    384,
			colorStep:     1,
			alphaTries:    384,
			lsqIters:      4,
			bc7Partitions: 32,
		}

	case 10:
		return qualitySettings{
			usePCA:        true,
			colorTries:    512,
			colorStep:     1,
			alphaTries:    512,
			lsqIters:      4,
			bc7Partitions: 64,
		}

	default:
		return qualitySettingsFromLevel(QualityLevelBalanced)
	}
}

// clampNonNegative clamps integer values below zero to zero.
func clampNonNegative(v int) int {
	if v < 0 {
		return 0
	}

	return v
}

// getRGBWeightsFP returns fixed-point weights for index selection.
// If opts.RGBWeights is set, uses it;
// else when blockConstantR (e.g. BC3 nohq with R=0) returns Balanced;
// else Default.
func getRGBWeightsFP(opts *EncodeOptions, blockConstantR bool) rgbWeightsFP {
	if opts != nil {
		if opts.weightsFP != nil {
			return *opts.weightsFP
		}

		if opts.RGBWeights != nil {
			// Options that skipped normalizeEncodeOptions: convert on the spot.
			return fixedRGBWeights(opts.RGBWeights.R, opts.RGBWeights.G, opts.RGBWeights.B)
		}
	}

	if blockConstantR {
		return balancedWeightsFP
	}

	return defaultWeightsFP
}
