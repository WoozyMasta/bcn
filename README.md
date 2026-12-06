# bcn

[bcn][] is a high-performance Go library for BCn GPU texture compression,
with native BC1–BC7 (DXT, S3TC, RGTC and BPTC) encoding and decoding,
and DDS and KTX v1 container support.

Compress Go images into GPU-ready textures, convert existing texture assets,
and generate mipmaps for 2D textures and cubemaps.
Designed for game asset pipelines, texture conversion tools,
and offline texture processing.

No external runtime dependencies or cgo.
SIMD acceleration on amd64 and adaptive parallelism deliver high throughput,
with a portable pure-Go fallback.

## Features

* BC1–BC7 block compression and decompression:
  * BC1 (DXT1), BC2 (DXT3), BC3 (DXT5): RGB and RGBA textures
  * BC4 (ATI1), BC5 (ATI2): one and two channels, UNORM and SNORM
  * BC6H (BPTC-HDR): signed and unsigned floating-point RGB
  * BC7 (BPTC): high-quality RGBA textures
* DDS (legacy and DX10) and KTX v1 container read/write,
  including 2D textures, cubemaps, mipmaps, and header-only reads
* Uncompressed texture formats in both containers:
  * RGBA8, BGRA8, RGB8, BGR8
  * A8, R8, RG8, R8S, RG8S
  * RGB10A2, RGB565, RGBA5551, RGBA4444
  * BGRX8 (DDS only)
* Mipmap generation with optional sRGB-aware downscaling
* Ten encoder quality levels,
  with configurable endpoint refinement and RGB channel weights
* Automatic parallelism for encoding and decoding, with explicit worker limits
* Reusable output buffers for image encoding, decoding, and mipmap generation

## Usage

```sh
go get github.com/woozymasta/bcn
```

See the [API documentation][bcn] for all functions, options, and examples,
including raw BCn blocks and floating-point BC6H textures.

### Encode image to DDS

Given an `image.Image` and an `io.Writer`:

```go
opts := &bcn.EncodeOptions{
  QualityLevel:    bcn.QualityLevelBalanced,
  GenerateMipmaps: true,
  UseSRGB:         true,
}

dds, err := bcn.EncodeDDSWithOptions([]image.Image{img}, bcn.FormatBC3, opts)
if err != nil {
  return err
}
return dds.Write(out)
```

### Decode DDS to image

```go
_, img, err := bcn.DecodeDDS(in)
if err != nil {
  return err
}
return png.Encode(out, img)
```

For header-only reads, use `ReadDDSHeader` and `ReadDDSHeaderDX10`
(the latter for DDS files with a DX10 header).
Use `ReadKTXHeader` for KTX v1.

### Encode to KTX

```go
ktx, err := bcn.EncodeKTXWithOptions(
  []image.Image{img},
  bcn.FormatBC5,
  &bcn.EncodeOptions{QualityLevel: bcn.QualityLevelFast},
)
if err != nil {
  return err
}
return ktx.Write(out)
```

### Use with standard image.Decode

Import the subpackages to register DDS and KTX with the standard [image]
package. Then `image.Decode` and `image.DecodeConfig` work as usual:

```go
import (
  _ "github.com/woozymasta/bcn/dds"
  _ "github.com/woozymasta/bcn/ktx"
)

// ...
img, _, err := image.Decode(f) // first face and mip level
```

Use a separate reader (or rewind the stream) for `image.DecodeConfig`
to read dimensions without decoding the texture payload.

## Notes

* Texture arrays and 3D textures are not supported.
  Legacy DDS files with a single volume slice can be read as 2D textures.
* DDS writing uses legacy pixel format headers
  where possible and DX10 headers where required.
* BC6H uses dedicated RGB float16 (`[]uint16`) and float32 (`[]float32`) APIs.
  Read or write its compressed blocks through DDS/KTX containers;
  the NRGBA image convenience APIs do not handle BC6H.
* BC4 uses the red channel; BC5 uses red and green.
  Signed variants (`FormatBC4S`, `FormatBC5S`, `FormatR8S`, `FormatRG8S`)
  map NRGBA channel values from `0..255` to `-1..1`.
* BGRA is converted to RGBA on decode; BGRX always decodes with alpha `255`.
  R8 decodes as `R,R,R,255`; RG8 as `R,G,0,255`; A8 as `0,0,0,A`.
* RGB10A2, RGB565, RGBA5551, and RGBA4444 use nearest rounding
  when converting to/from NRGBA.
* Encoder quality levels range from 1 to 10.
  Higher levels spend more time searching and refining endpoints
  where applicable; decode is unaffected.
  `Refinement` overrides individual quality settings.
  For least-squares refinement, set `Refinement.LSQIters` to `0` to disable,
  `nil` to use the quality default, or a positive iteration limit.
  Set `ColorTries: 0` with `LSQIters > 0` for an LSQ-only refinement.

## Acceleration

On amd64, AVX2 and SSE2 assembly kernels generated with [avo]
are selected at runtime when supported by the CPU and operating system.
Portable Go implementations cover other architectures and workloads
not handled by SIMD.
SIMD and scalar results are checked by equivalence tests.

* BC1 and BC2 SIMD decoding requires AVX2.
  BC3, BC4, and BC5 (including signed variants) also require BMI2.
* Row-based SIMD decoding requires dimensions divisible by 4;
  other dimensions use the scalar path.
* Set `BCN_PUREGO=1` before starting the process to disable assembly at runtime,
  or build with `-tags purego` to exclude it entirely.
* `GOAMD64` controls the compiler's minimum x86-64 instruction set;
  it does not change the library's runtime SIMD dispatch policy.
* The assembly generator lives in its own build-time-only module
  (`internal/simd/asmgen`). Use `make generate` to regenerate the kernels;
  `make generate-check` verifies that the generated files are up to date.

### Parallelism

`EncodeOptions.Workers` and `DecodeOptions.Workers` control parallelism
within an operation:

* `Workers <= 0`: automatic selection based on workload and `GOMAXPROCS`.
* `Workers = 1`: synchronous processing without worker-pool dispatch.
* `Workers > 1`: explicit upper limit, subject to available work and processors.

Automatic workers are a good starting point for individual textures.
For batches of small textures, limit concurrent images at the application
level and tune `Workers` as needed. `Workers=1` is useful
when the application already provides sufficient parallelism across images.

## Performance

The tables show median throughput in **MPix/s** (millions of pixels per second)
on an AMD Ryzen 9 5950X (amd64).
Throughput counts width x height pixels per image,
base-level pixels for mipmaps, and the sum of image pixels for a batch.
A dash marks an unmeasured case, not an unsupported format.
Numbers use a comma as the thousands separator and a decimal point.

### Single-threaded, 256×256 (`GOMAXPROCS=1`)

Format         |  Fast | Balanced |  Best |  Decode
-------------- | ----: | -------: | ----: | ------:
**BC1**        | 174.0 |     8.02 |  2.56 | 3,040.0
**BC2**        | 127.0 |     6.50 |  2.13 | 2,600.0
**BC3**        |  86.8 |     7.50 |  2.61 | 2,280.0
**BC4**        | 101.0 |     36.6 |  33.4 | 2,730.0
**BC5**        |  54.8 |     21.2 |  19.7 | 2,180.0
**BC4S**       |  78.8 |     11.7 |  14.5 | 2,010.0
**BC5S**       |  55.9 |     7.48 |  6.68 | 1,570.0
**BC6H UF16**  |  23.9 |     1.09 | 0.321 |   101.0
**BC6H SF16**  |  20.4 |    0.995 | 0.306 |       -
**BC7 opaque** |  13.9 |    0.229 | 0.122 |       -
**BC7 alpha**  |  13.2 |    0.355 | 0.269 |    71.1

### Automatic workers (`GOMAXPROCS=32`)

#### 2048×2048

Format         |    Fast | Balanced |  Decode
-------------- | ------: | -------: | ------:
**BC1**        | 1,660.0 |    108.0 | 1,990.0
**BC2**        | 1,730.0 |    108.0 | 3,430.0
**BC3**        | 1,060.0 |     95.2 | 1,810.0
**BC4**        | 1,530.0 |    539.0 | 3,560.0
**BC5**        |   805.0 |    313.0 | 3,030.0
**BC4S**       |       - |    173.0 | 2,380.0
**BC5S**       |       - |     94.1 | 2,500.0
**BC6H UF16**  |   174.0 |     8.59 |   577.0
**BC6H SF16**  |       - |     10.6 |       -
**BC7 opaque** |   134.0 |     2.21 |       -
**BC7 alpha**  |       - |     3.38 |   589.0

#### 256×256

Format         | Balanced |  Decode
-------------- | -------: | ------:
**BC1**        |     59.6 | 1,010.0
**BC5**        |    184.0 |       -
**BC6H UF16**  |     8.69 |       -
**BC6H SF16**  |     8.33 |       -
**BC7 opaque** |     1.90 |       -
**BC7 alpha**  |     3.27 |   260.0

Fast, Balanced, and Best correspond to `QualityLevelFast` (1),
`QualityLevelBalanced` (6), and `QualityLevelBest` (8).

[bcn]: https://pkg.go.dev/github.com/woozymasta/bcn
[image]: https://pkg.go.dev/image
[avo]: https://github.com/mmcloughlin/avo
