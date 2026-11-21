// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/bcn

package main

import (
	. "github.com/mmcloughlin/avo/build"   //nolint:revive // Avo DSL requires dot imports for instruction calls.
	. "github.com/mmcloughlin/avo/operand" //nolint:revive // Avo DSL requires dot imports for instruction calls.
	. "github.com/mmcloughlin/avo/reg"     //nolint:revive // Avo DSL requires dot imports for instruction calls.
)

// grayMulConst is the BC4 gray replication constant global.
var grayMulConst Mem

// decodeConsts holds shared read-only vectors for the decode kernels.
type decodeConsts struct {
	shiftsLo Mem // dword shifts 0,2,..,14 for color index extraction (pixels 0-7)
	shiftsHi Mem // dword shifts 16,18,..,30 (pixels 8-15)
	rgbThird Mem // Q15 reciprocal of three for four-color interpolation
	rgb565   Mem // word vectors for unpacking two RGB565 endpoints
}

// genDecodeConsts emits the shared constant globals.
func genDecodeConsts() decodeConsts {
	lo := GLOBL("decodeIdxShiftsLo", RODATA|NOPTR)

	for i := range 8 {
		DATA(i*4, U32(uint32(i*2))) // #nosec G115 // small loop constants.
	}

	hi := GLOBL("decodeIdxShiftsHi", RODATA|NOPTR)

	for i := range 8 {
		DATA(i*4, U32(uint32(16+i*2))) // #nosec G115 // small loop constants.
	}

	rgbThird := GLOBL("decodeRGBThird", RODATA|NOPTR)

	DATA(0, U16(10923))

	rgb565 := GLOBL("decodeRGB565", RODATA|NOPTR)
	vectors := [][8]uint16{
		{0x0100, 0x0100, 0x0100, 0x8080, 0x0302, 0x0302, 0x0302, 0x8080}, // shuffle
		{1, 32, 2048, 0, 1, 32, 2048, 0},                                 // align
		{0xf800, 0xfc00, 0xf800, 0, 0xf800, 0xfc00, 0xf800, 0},           // mask
		{4212, 4145, 4212, 0, 4212, 4145, 4212, 0},                       // scale
		{0, 0, 0, 255, 0, 0, 0, 255},                                     // opaque alpha
	}

	for vector, words := range vectors {
		for lane, word := range words {
			DATA(vector*16+lane*2, U16(word))
		}
	}

	return decodeConsts{shiftsLo: lo, shiftsHi: hi, rgbThird: rgbThird, rgb565: rgb565}
}

// genMiscConsts emits small shared scalar constants.
func genMiscConsts() {
	grayMulConst = GLOBL("decodeGrayMul", RODATA|NOPTR)

	DATA(0, U32(0x00010101))
}

// expand565RGB emits scalar code expanding a packed RGB565 word
// (zero-extended in c) to separate 8-bit channels using exact multiply-shift identities:
// 5-bit: (v*527+23)>>6, 6-bit: (v*259+33)>>6 (byte-identical to (v*255+k)/d).
func expand565RGB(c GPVirtual) (r8, g8, b8 GPVirtual) {
	// avo v0.6 lacks imm32 forms of IMUL3L,
	// so multiplies use the Q form on zero-extended values (identical low 32 bits).
	r8 = GP32()
	MOVL(c.As32(), r8)
	SHRL(Imm(11), r8)
	IMUL3Q(U32(527), r8.As64(), r8.As64())
	ADDL(Imm(23), r8)
	SHRL(Imm(6), r8)

	g8 = GP32()
	MOVL(c.As32(), g8)
	SHRL(Imm(5), g8)
	ANDL(Imm(63), g8)
	IMUL3Q(U32(259), g8.As64(), g8.As64())
	ADDL(Imm(33), g8)
	SHRL(Imm(6), g8)

	b8 = GP32()
	MOVL(c.As32(), b8)
	ANDL(Imm(31), b8)
	IMUL3Q(U32(527), b8.As64(), b8.As64())
	ADDL(Imm(23), b8)
	SHRL(Imm(6), b8)

	return r8, g8, b8
}

// interp3 emits (2*a + b + 1) / 3 for 8-bit channels via the exact
// multiply-shift (n*683)>>11 (exact for n <= 766).
func interp3(a, b GPVirtual) GPVirtual {
	t := GP32()
	LEAQ(Mem{Base: b.As64(), Index: a.As64(), Scale: 2, Disp: 1}, t.As64())
	IMUL3Q(U32(683), t.As64(), t.As64())
	SHRL(Imm(11), t)

	return t
}

// emitRGB565 expands the two RGB565 endpoints at src into RGBA words with zero alpha.
func emitRGB565(src, constants Mem) VecVirtual {
	endpoints := XMM()
	VMOVD(src, endpoints)
	VPSHUFB(constants, endpoints, endpoints)
	VPMULLW(constants.Offset(16), endpoints, endpoints)
	VPAND(constants.Offset(32), endpoints, endpoints)

	// After alignment and the common shift, R and B are v<<6 and G is v<<5.
	// Rounded Q15 scaling with 4212 and 4145 matches 8-bit RGB565 expansion.
	VPSRLW(Imm(5), endpoints, endpoints)
	VPMULHRSW(constants.Offset(48), endpoints, endpoints)

	return endpoints
}

// emitBC1Palette builds a BC1 palette from two RGB565 endpoints.
// When c0 <= c1, entry 2 is the truncated midpoint and entry 3 is transparent black.
func emitBC1Palette(src, constants Mem, rgbThird VecVirtual) VecVirtual {
	endpoints := emitRGB565(src, constants)
	VPOR(constants.Offset(64), endpoints, endpoints)

	c0 := GP32()
	MOVWLZX(src, c0)

	c1 := GP32()
	MOVWLZX(src.Offset(2), c1)

	CMPL(c0, c1)
	JHI(LabelRef("mode4"))

	mixed := XMM()
	// Compute the midpoint in the high half, then move it down and zero entry 3.
	VPSLLDQ(Imm(8), endpoints, mixed)
	VPADDW(endpoints, mixed, mixed)
	VPSRLW(Imm(1), mixed, mixed)
	VPSRLDQ(Imm(8), mixed, mixed)
	JMP(LabelRef("merge"))

	Label("mode4")
	emitRGBThirds(endpoints, rgbThird, mixed)

	Label("merge")

	pal := YMM()
	VPACKUSWB(mixed, endpoints, pal.AsX())

	return pal
}

// emitBC23Palette builds the four-color palette with zero alpha for BC2/BC3.
func emitBC23Palette(src, constants Mem, rgbThird VecVirtual) VecVirtual {
	endpoints := emitRGB565(src, constants)

	mixed := XMM()
	emitRGBThirds(endpoints, rgbThird, mixed)

	pal := YMM()
	VPACKUSWB(mixed, endpoints, pal.AsX())

	return pal
}

// emitRGBThirds interpolates two RGBA endpoints stored as eight words.
func emitRGBThirds(endpoints, rgbThird, mixed VecVirtual) {
	// Each half holds one endpoint as four words. Swap halves to form
	// 2*c0+c1 and 2*c1+c0 in parallel.
	swapped := XMM()
	VPSHUFD(Imm(0x4E), endpoints, swapped)

	VPADDW(endpoints, endpoints, mixed)
	VPADDW(swapped, mixed, mixed)

	// Rounded Q15 multiply by 10923 gives (n+1)/3 exactly for n in [0,765].
	VPMULHRSW(rgbThird, mixed, mixed)
}

// genAlphaConsts emits weight/bias/multiplier vectors for branch-reduced
// BC3/BC4 alpha palette construction. Layout:
// two 64-byte groups (a0>a1 "mode7" at +0, else "mode5" at +64), each wa|wb|bias|mul of 8 words.
// Palette lane k = (wa[k]*a0 + wb[k]*a1 + bias[k]) * mul[k] >> 16,
// where the multiply-shift reproduces floor(n/7) (n<=1788) and floor(n/5) (n<=1277) exactly;
// mode5 lanes 6,7 use zero weights and biases 0 / 1277 to produce the constant 0 and 255 entries.
func genAlphaConsts() Mem {
	m := GLOBL("decodeAlphaPalConsts", RODATA|NOPTR)
	vecs := [][8]uint16{
		{7, 0, 6, 5, 4, 3, 2, 1},                                 // wa7
		{0, 7, 1, 2, 3, 4, 5, 6},                                 // wb7
		{3, 3, 3, 3, 3, 3, 3, 3},                                 // bias7
		{9363, 9363, 9363, 9363, 9363, 9363, 9363, 9363},         // mul7 (/7)
		{5, 0, 4, 3, 2, 1, 0, 0},                                 // wa5
		{0, 5, 1, 2, 3, 4, 0, 0},                                 // wb5
		{2, 2, 2, 2, 2, 2, 0, 1277},                              // bias5 (+ const 0, 255 lanes)
		{13108, 13108, 13108, 13108, 13108, 13108, 13108, 13108}, // mul5 (/5)
	}
	off := 0

	for _, v := range vecs {
		for _, w := range v {
			DATA(off, U16(w))

			off += 2
		}
	}

	return m
}

// genSignedAlphaConsts emits the dword coefficient vectors
// used to build the BC4S/BC5S palette in the normalized [0,254] domain.
// Each group is wa|wb|bias for a0>a1 and a0<=a1 respectively;
// lane 0/1 are overwritten with the endpoints after interpolation.
// The final vector adds 129 before shifting by eight, exactly matching u8FromSNORM.
func genSignedAlphaConsts() Mem {
	m := GLOBL("decodeSignedAlphaPalConsts", RODATA|NOPTR)
	vecs := [][8]uint32{
		{0, 0, 56173, 46812, 37450, 28086, 18724, 9363},
		{0, 0, 9363, 18724, 28086, 37450, 46812, 56173},
		{0, 0, 32768, 32768, 32768, 32768, 32768, 32768},
		{0, 0, 52429, 39321, 26215, 13107, 0, 0},
		{0, 0, 13107, 26215, 39321, 52429, 0, 0},
		{0, 0, 32768, 32768, 32768, 32768, 0, 16646144},
		{129, 129, 129, 129, 129, 129, 129, 129},
	}
	off := 0

	for _, v := range vecs {
		for _, w := range v {
			DATA(off, U32(w))

			off += 4
		}
	}

	return m
}

// emitAlphaPaletteWords builds the 8-entry BC3/BC4 alpha palette from a0, a1
// (zero-extended bytes) and returns the values as 8 words in an XMM.
// The mode (a0>a1 vs a0<=a1) is selected branchlessly
// by pointing base at the matching constant group;
// lane k = (wa[k]*a0 + wb[k]*a1 + bias[k]) * mul[k] >> 16.
func emitAlphaPaletteWords(a0, a1 GPVirtual, ac Mem) VecVirtual {
	base := GP64()
	LEAQ(ac.Offset(64), base)

	b7 := GP64()
	LEAQ(ac, b7)
	CMPL(a0, a1)
	CMOVQHI(b7, base)

	xa0 := XMM()
	VMOVD(a0, xa0)
	VPBROADCASTW(xa0, xa0)

	xa1 := XMM()
	VMOVD(a1, xa1)
	VPBROADCASTW(xa1, xa1)

	t0 := XMM()
	VPMULLW(Mem{Base: base}, xa0, t0)

	t1 := XMM()
	VPMULLW(Mem{Base: base, Disp: 16}, xa1, t1)
	VPADDW(t1, t0, t0)
	VPADDW(Mem{Base: base, Disp: 32}, t0, t0)
	VPMULHUW(Mem{Base: base, Disp: 48}, t0, t0)

	return t0
}

// emitAlphaBytes emits BC3/BC4 alpha block decoding for the 8-byte alpha payload
// at src+disp and returns 16 alpha samples as XMM bytes.
func emitAlphaBytes(src Register, disp int, ac Mem) VecVirtual {
	return emitAlphaBytesWithLoad(src, disp, ac, false)
}

// emitAlphaBytesWithLoad emits alpha decoding with the selected index load.
// PDEP spreads the 3-bit indices into bytes for VPSHUFB.
func emitAlphaBytesWithLoad(src Register, disp int, ac Mem, loadWholeBlock bool) VecVirtual {
	a0 := GP32()
	MOVBLZX(Mem{Base: src, Disp: disp}, a0)

	a1 := GP32()
	MOVBLZX(Mem{Base: src, Disp: disp + 1}, a1)

	palWords := emitAlphaPaletteWords(a0, a1, ac)
	apal := XMM()
	VPACKUSWB(palWords, palWords, apal)

	vlo := GP64()
	if loadWholeBlock {
		// Read exactly the alpha block and discard its two endpoint bytes.
		MOVQ(Mem{Base: src, Disp: disp}, vlo)
		SHRQ(Imm(16), vlo)
	} else {
		MOVL(Mem{Base: src, Disp: disp + 2}, vlo.As32())

		vhi := GP64()
		MOVWLZX(Mem{Base: src, Disp: disp + 6}, vhi.As32())
		SHLQ(Imm(32), vhi)
		ORQ(vhi, vlo)
	}

	pdepMask := GP64()
	MOVQ(Imm(0x0707070707070707), pdepMask)

	loIdx := GP64()
	PDEPQ(pdepMask, vlo, loIdx)
	SHRQ(Imm(24), vlo)

	hiIdx := GP64()
	PDEPQ(pdepMask, vlo, hiIdx)

	idx := XMM()
	VMOVQ(loIdx, idx)
	VPINSRQ(Imm(1), hiIdx, idx, idx)

	out := XMM()
	VPSHUFB(idx, apal, out)

	return out
}

// emitSignedEndpointNorm maps a BC4S/BC5S endpoint byte to [0,254],
// where zero represents -127 and 254 represents 127.
// The raw -128 representation clamps to -127,
// matching the scalar decoder and the BC SNORM definition.
func emitSignedEndpointNorm(src Register, disp int) GPVirtual {
	v := GP32()
	MOVBLZX(Mem{Base: src, Disp: disp}, v)
	XORL(Imm(0x80), v)
	SUBL(Imm(0x80), v)
	ADDL(Imm(127), v)

	mask := GP32()
	MOVL(v, mask)
	SARL(Imm(31), mask)
	NOTL(mask)
	ANDL(mask, v)

	return v
}

// emitSignedAlphaBytes emits BC4S/BC5S alpha decoding at src+disp.
// Palette interpolation runs in AVX2 dwords
// so its fixed-point rounding is byte-exact with signedAlphaPalette;
// BMI2 expands packed 3-bit indices for VPSHUFB.
func emitSignedAlphaBytes(src Register, disp int, sac Mem) VecVirtual {
	a0 := emitSignedEndpointNorm(src, disp)
	a1 := emitSignedEndpointNorm(src, disp+1)

	base := GP64()
	LEAQ(sac.Offset(96), base)

	b7 := GP64()
	LEAQ(sac, b7)
	CMPL(a0, a1)
	CMOVQHI(b7, base)

	x0 := XMM()
	VMOVD(a0, x0)

	v0 := YMM()
	VPBROADCASTD(x0, v0)

	x1 := XMM()
	VMOVD(a1, x1)

	v1 := YMM()
	VPBROADCASTD(x1, v1)

	pal := YMM()
	VPMULLD(Mem{Base: base}, v0, pal)

	t := YMM()
	VPMULLD(Mem{Base: base, Disp: 32}, v1, t)
	VPADDD(t, pal, pal)
	VPADDD(Mem{Base: base, Disp: 64}, pal, pal)
	VPSRLD(Imm(16), pal, pal)
	VPBLENDD(Imm(0x01), v0, pal, pal)
	VPBLENDD(Imm(0x02), v1, pal, pal)

	// u8FromSNORM(n-127) = n + (n+129)>>8 for n in [0,254].
	VPADDD(sac.Offset(192), pal, t)
	VPSRLD(Imm(8), t, t)
	VPADDD(t, pal, pal)

	hi := XMM()
	VEXTRACTI128(Imm(1), pal, hi)

	words := XMM()
	VPACKUSDW(hi, pal.AsX(), words)

	alpha := XMM()
	VPACKUSWB(words, words, alpha)

	vlo := GP64()
	MOVL(Mem{Base: src, Disp: disp + 2}, vlo.As32())

	vhi := GP64()
	MOVWLZX(Mem{Base: src, Disp: disp + 6}, vhi.As32())
	SHLQ(Imm(32), vhi)
	ORQ(vhi, vlo)

	pdepMask := GP64()
	MOVQ(Imm(0x0707070707070707), pdepMask)

	loIdx := GP64()
	PDEPQ(pdepMask, vlo, loIdx)
	SHRQ(Imm(24), vlo)

	hiIdx := GP64()
	PDEPQ(pdepMask, vlo, hiIdx)

	idx := XMM()
	VMOVQ(loIdx, idx)
	VPINSRQ(Imm(1), hiIdx, idx, idx)

	out := XMM()
	VPSHUFB(idx, alpha, out)

	return out
}

// emitStore4Rows stores two YMM pixel groups (rows 0-1 and 2-3) into dst.
// The row-2 base is derived locally to avoid a persistent 3*stride register.
func emitStore4Rows(px0, px1 VecVirtual, dst, stride Register) {
	VMOVDQU(px0.AsX(), Mem{Base: dst})
	VEXTRACTI128(Imm(1), px0, Mem{Base: dst, Index: stride, Scale: 1})

	row2 := GP64()
	LEAQ(Mem{Base: dst, Index: stride, Scale: 2}, row2)
	VMOVDQU(px1.AsX(), Mem{Base: row2})
	VEXTRACTI128(Imm(1), px1, Mem{Base: row2, Index: stride, Scale: 1})
}

// genDecodeBC3Row emits the AVX2+BMI2 kernel decoding n interior BC3 blocks.
func genDecodeBC3Row(c *decodeConsts, ac Mem) {
	alphaShuffle := GLOBL("decodeBC3AlphaShuffle", RODATA|NOPTR)

	for pixel := range 16 {
		// Zero RGB bytes and select alpha from the duplicated 16-byte vector.
		DATA(pixel*4, U32(uint32(pixel)<<24|0x00808080)) // #nosec G115 // pixel is 0..15.
	}

	TEXT("DecodeBC3RowAVX2", NOSPLIT, "func(dst *byte, src *byte, n int, stride int)")
	Pragma("noescape")
	Doc(
		"DecodeBC3RowAVX2 decodes n consecutive interior BC3 blocks (16 bytes each)",
		"into dst as 4 NRGBA rows of 16 bytes spaced stride bytes apart. Requires BMI2.",
	)

	dst := Load(Param("dst"), GP64())
	src := Load(Param("src"), GP64())
	n := Load(Param("n"), GP64())
	stride := Load(Param("stride"), GP64())

	shiftsLo := YMM()
	shiftsHi := YMM()

	VMOVDQU(c.shiftsLo, shiftsLo)
	VMOVDQU(c.shiftsHi, shiftsHi)

	mask3 := YMM()
	VPCMPEQD(mask3, mask3, mask3)
	VPSRLD(Imm(30), mask3, mask3)

	rgbThird := XMM()
	VPBROADCASTW(c.rgbThird, rgbThird)

	alphaLo := YMM()
	VMOVDQU(alphaShuffle, alphaLo)

	alphaHi := YMM()
	VMOVDQU(alphaShuffle.Offset(32), alphaHi)

	Label("loop")

	alpha16 := emitAlphaBytesWithLoad(src, 0, ac, true)

	pal := emitBC23Palette(Mem{Base: src, Disp: 8}, c.rgb565, rgbThird)

	yIdx := YMM()
	VPBROADCASTD(Mem{Base: src, Disp: 12}, yIdx)

	i0 := YMM()
	VPSRLVD(shiftsLo, yIdx, i0)
	VPAND(mask3, i0, i0)

	i1 := YMM()
	VPSRLVD(shiftsHi, yIdx, i1)
	VPAND(mask3, i1, i1)

	px0 := YMM()
	VPERMD(pal, i0, px0)

	px1 := YMM()
	VPERMD(pal, i1, px1)

	alpha := YMM()
	VINSERTI128(Imm(1), alpha16, alpha16.AsY(), alpha)

	ad := YMM()
	VPSHUFB(alphaLo, alpha, ad)
	VPOR(ad, px0, px0)

	VPSHUFB(alphaHi, alpha, ad)
	VPOR(ad, px1, px1)

	emitStore4Rows(px0, px1, dst, stride)

	ADDQ(Imm(16), src)
	ADDQ(Imm(16), dst)
	DECQ(n)
	JNZ(LabelRef("loop"))

	VZEROUPPER()
	RET()
}

// emitBC2Alpha expands the 16 explicit alpha nibbles into bytes in pixel order.
func emitBC2Alpha(src Register, mask VecVirtual) VecVirtual {
	packed := XMM()
	VMOVQ(Mem{Base: src}, packed)

	high := XMM()
	VPSRLW(Imm(4), packed, high)

	alpha := XMM()
	VPUNPCKLBW(high, packed, alpha)
	VPAND(mask, alpha, alpha)

	// Replicate the low nibble to multiply each byte by 17 without crossing byte lanes.
	shifted := XMM()
	VPSLLW(Imm(4), alpha, shifted)
	VPOR(shifted, alpha, alpha)

	return alpha
}

// emitBC2AlphaInto places eight expanded alpha bytes in the color pixels.
func emitBC2AlphaInto(alpha, px VecVirtual) {
	ad := YMM()
	VPMOVZXBD(alpha, ad)
	VPSLLD(Imm(24), ad, ad)
	VPOR(ad, px, px)
}

// genDecodeBC2Row emits the AVX2 kernel decoding n interior BC2 blocks.
// The palette always has four colors. The explicit 4-bit alpha is multiplied by 17.
func genDecodeBC2Row(c *decodeConsts) {
	nibbleMask := GLOBL("decodeBC2NibbleMask", RODATA|NOPTR)

	DATA(0, U8(0x0f))

	TEXT("DecodeBC2RowAVX2", NOSPLIT, "func(dst *byte, src *byte, n int, stride int)")
	Pragma("noescape")
	Doc(
		"DecodeBC2RowAVX2 decodes n consecutive interior BC2 blocks (16 bytes each)",
		"into dst as 4 NRGBA rows of 16 bytes spaced stride bytes apart.",
	)

	dst := Load(Param("dst"), GP64())
	src := Load(Param("src"), GP64())
	n := Load(Param("n"), GP64())
	stride := Load(Param("stride"), GP64())

	shiftsLo := YMM()
	shiftsHi := YMM()

	VMOVDQU(c.shiftsLo, shiftsLo)
	VMOVDQU(c.shiftsHi, shiftsHi)

	mask3 := YMM()
	VPCMPEQD(mask3, mask3, mask3)
	VPSRLD(Imm(30), mask3, mask3)

	rgbThird := XMM()
	VPBROADCASTW(c.rgbThird, rgbThird)

	mask := XMM()
	VPBROADCASTB(nibbleMask, mask)

	Label("loop")

	alpha := emitBC2Alpha(src, mask)

	pal := emitBC23Palette(Mem{Base: src, Disp: 8}, c.rgb565, rgbThird)

	yIdx := YMM()
	VPBROADCASTD(Mem{Base: src, Disp: 12}, yIdx)

	i0 := YMM()
	VPSRLVD(shiftsLo, yIdx, i0)
	VPAND(mask3, i0, i0)

	i1 := YMM()
	VPSRLVD(shiftsHi, yIdx, i1)
	VPAND(mask3, i1, i1)

	px0 := YMM()
	VPERMD(pal, i0, px0)

	px1 := YMM()
	VPERMD(pal, i1, px1)

	emitBC2AlphaInto(alpha, px0)

	alphaHi := XMM()
	VPSRLDQ(Imm(8), alpha, alphaHi)
	emitBC2AlphaInto(alphaHi, px1)

	emitStore4Rows(px0, px1, dst, stride)

	ADDQ(Imm(16), src)
	ADDQ(Imm(16), dst)
	DECQ(n)
	JNZ(LabelRef("loop"))

	VZEROUPPER()
	RET()
}

// genDecodeBC4Row emits the AVX2+BMI2 kernel decoding n interior BC4 blocks
// into gray RGBA pixels.
func genDecodeBC4Row(ac Mem) {
	genDecodeBC4RowWithAlpha(
		"DecodeBC4RowAVX2",
		"DecodeBC4RowAVX2 decodes n consecutive interior BC4 blocks (8 bytes each)",
		ac,
		emitAlphaBytes,
	)
}

// genDecodeBC5Row emits the AVX2+BMI2 kernel decoding n interior BC5 blocks
// (R and G channels from two alpha payloads, B=0, A=255).
func genDecodeBC5Row(ac Mem) {
	genDecodeBC5RowWithAlpha(
		"DecodeBC5RowAVX2",
		"DecodeBC5RowAVX2 decodes n consecutive interior BC5 blocks (16 bytes each)",
		ac,
		emitAlphaBytes,
	)
}

// genDecodeBC4SRow emits the AVX2+BMI2 kernel decoding signed BC4 blocks.
func genDecodeBC4SRow(sac Mem) {
	genDecodeBC4RowWithAlpha(
		"DecodeBC4SRowAVX2",
		"DecodeBC4SRowAVX2 decodes n consecutive interior signed BC4 blocks (8 bytes each)",
		sac,
		emitSignedAlphaBytes,
	)
}

// genDecodeBC4RowWithAlpha emits a BC4 row kernel using the selected alpha expander.
func genDecodeBC4RowWithAlpha(
	name string,
	description string,
	ac Mem,
	expandAlpha func(Register, int, Mem) VecVirtual,
) {
	TEXT(name, NOSPLIT, "func(dst *byte, src *byte, n int, stride int)")
	Pragma("noescape")
	Doc(description, "into dst as 4 gray NRGBA rows spaced stride bytes apart. Requires BMI2.")

	dst := Load(Param("dst"), GP64())
	src := Load(Param("src"), GP64())
	n := Load(Param("n"), GP64())
	stride := Load(Param("stride"), GP64())

	// 0x00010101 replicates a byte over the low three dword bytes.
	gray := YMM()
	VPBROADCASTD(grayMulConst, gray)

	alphaFF := YMM()
	VPCMPEQD(alphaFF, alphaFF, alphaFF)
	VPSLLD(Imm(24), alphaFF, alphaFF)

	Label("loop")

	alpha16 := expandAlpha(src, 0, ac)

	px0 := YMM()
	VPMOVZXBD(alpha16, px0)
	VPMULLD(gray, px0, px0)
	VPOR(alphaFF, px0, px0)

	ahi := XMM()
	VPSRLDQ(Imm(8), alpha16, ahi)

	px1 := YMM()
	VPMOVZXBD(ahi, px1)
	VPMULLD(gray, px1, px1)
	VPOR(alphaFF, px1, px1)

	emitStore4Rows(px0, px1, dst, stride)

	ADDQ(Imm(8), src)
	ADDQ(Imm(16), dst)
	DECQ(n)
	JNZ(LabelRef("loop"))

	VZEROUPPER()
	RET()
}

// genDecodeBC5SRow emits the AVX2+BMI2 kernel decoding signed BC5 blocks.
func genDecodeBC5SRow(sac Mem) {
	genDecodeBC5RowWithAlpha(
		"DecodeBC5SRowAVX2",
		"DecodeBC5SRowAVX2 decodes n consecutive interior signed BC5 blocks (16 bytes each)",
		sac,
		emitSignedAlphaBytes,
	)
}

// genDecodeBC5RowWithAlpha emits a BC5 row kernel using the selected alpha expander.
func genDecodeBC5RowWithAlpha(
	name string,
	description string,
	ac Mem,
	expandAlpha func(Register, int, Mem) VecVirtual,
) {
	TEXT(name, NOSPLIT, "func(dst *byte, src *byte, n int, stride int)")
	Pragma("noescape")
	Doc(description, "into dst as 4 NRGBA rows (R, G, 0, 255) spaced stride bytes apart. Requires BMI2.")

	dst := Load(Param("dst"), GP64())
	src := Load(Param("src"), GP64())
	n := Load(Param("n"), GP64())
	stride := Load(Param("stride"), GP64())

	alphaFF := YMM()
	VPCMPEQD(alphaFF, alphaFF, alphaFF)
	VPSLLD(Imm(24), alphaFF, alphaFF)

	Label("loop")

	r16 := expandAlpha(src, 0, ac)
	g16 := expandAlpha(src, 8, ac)

	// Interleave R and G into 16-bit r|g<<8 pairs, widen to dwords, add alpha.
	w0 := XMM()
	VPUNPCKLBW(g16, r16, w0)

	px0 := YMM()
	VPMOVZXWD(w0, px0)
	VPOR(alphaFF, px0, px0)

	w1 := XMM()
	VPUNPCKHBW(g16, r16, w1)

	px1 := YMM()
	VPMOVZXWD(w1, px1)
	VPOR(alphaFF, px1, px1)

	emitStore4Rows(px0, px1, dst, stride)

	ADDQ(Imm(16), src)
	ADDQ(Imm(16), dst)
	DECQ(n)
	JNZ(LabelRef("loop"))

	VZEROUPPER()
	RET()
}

// genDecodeBC1Row emits the AVX2 kernel decoding n consecutive interior
// BC1 blocks straight into the destination image rows.
func genDecodeBC1Row(c *decodeConsts) {
	TEXT("DecodeBC1RowAVX2", NOSPLIT, "func(dst *byte, src *byte, n int, stride int)")
	Pragma("noescape")
	Doc(
		"DecodeBC1RowAVX2 decodes n consecutive interior BC1 blocks (8 bytes each)",
		"into dst as 4 NRGBA rows of 16 bytes spaced stride bytes apart.",
	)

	dst := Load(Param("dst"), GP64())
	src := Load(Param("src"), GP64())
	n := Load(Param("n"), GP64())
	stride := Load(Param("stride"), GP64())

	shiftsLo := YMM()
	shiftsHi := YMM()

	VMOVDQU(c.shiftsLo, shiftsLo)
	VMOVDQU(c.shiftsHi, shiftsHi)

	mask3 := YMM()
	VPCMPEQD(mask3, mask3, mask3)
	VPSRLD(Imm(30), mask3, mask3)

	rgbThird := XMM()
	VPBROADCASTW(c.rgbThird, rgbThird)

	Label("loop")

	pal := emitBC1Palette(Mem{Base: src}, c.rgb565, rgbThird)

	yIdx := YMM()
	VPBROADCASTD(Mem{Base: src, Disp: 4}, yIdx)

	i0 := YMM()
	VPSRLVD(shiftsLo, yIdx, i0)
	VPAND(mask3, i0, i0)

	i1 := YMM()
	VPSRLVD(shiftsHi, yIdx, i1)
	VPAND(mask3, i1, i1)

	px0 := YMM()
	VPERMD(pal, i0, px0)

	px1 := YMM()
	VPERMD(pal, i1, px1)

	emitStore4Rows(px0, px1, dst, stride)

	ADDQ(Imm(8), src)
	ADDQ(Imm(16), dst)
	DECQ(n)
	JNZ(LabelRef("loop"))

	VZEROUPPER()
	RET()
}
