# bcn

`bcn` is a native Go codec for BCn GPU texture compression (S3TC and BPTC).
It encodes and decodes texture blocks, works directly with Go images,
and reads and writes DDS and KTX v1 containers.

Use it to turn `image.Image` values into GPU-ready textures,
inspect or decode existing DDS/KTX assets,
and build 2D or cubemap textures with mipmaps.
The hot paths use AVX2/SSE2 kernels on amd64 when available;
`-tags purego` builds the same API without assembly or cgo.

## Features

* BC1 / DXT1, BC2 / DXT3, BC3 / DXT5, BC4 / BC5 (UNORM and SNORM),
  BC6H / BPTC-HDR, BC7 / BPTC encode/decode
* DDS read/write (2D + cubemap, mipmaps, uncompressed
  RGBA8 / BGRA8 / BGRX8 / A8 / R8 / RG8/ R8S / RG8S / RGB10A2 /
  RGB565 / RGBA5551 / RGBA4444 / RGB8 / BGR8)
* KTX v1 read/write (2D + cubemap, mipmaps, uncompressed
  RGBA8 / BGRA8 / A8 / R8 / RG8 / R8S / RG8S / RGB10A2 /
  RGB565 / RGBA5551 / RGBA4444 / RGB8 / BGR8)
* Mipmap generation with optional sRGB-aware downscale
* Quality levels (1..10) with least-squares endpoint refit
  and refinement overrides (`Refinement`)
* Parallel encoding control via `EncodeOptions.Workers` (0=auto, 1=off)
* Parallel decoding control via `DecodeOptions.Workers` (0=auto, 1=off)

BC4/BC5 signed normalized variants use `FormatBC4S` / `FormatBC5S`.
Their NRGBA input and output map `0..255` to `-1..1`.

> [!NOTE]  
> For large images or one‑by‑one encoding, use internal parallelism (default).  
> For batch/many small files, parallelize across images in your own code
> and keep `Workers=1` here.  
> `Workers=0` selects the worker count based on the workload,
> up to `GOMAXPROCS`.

## Usage

### Encode image to DDS

```go
img, _, _ := image.Decode(in)
opts := &bcn.EncodeOptions{
  QualityLevel: bcn.QualityLevelBalanced,
  GenerateMipmaps: true,
  UseSRGB: true,
}

dds, err := bcn.EncodeDDSWithOptions([]image.Image{img}, bcn.FormatBC3, opts)
if err != nil {
  /* handle */
}
_ = dds.Write(out)
```

### Decode DDS to image

```go
dds, err := bcn.ReadDDS(in)
if err != nil {
  /* handle */
}
img, err := bcn.DecodeImage(dds.Faces[0].Mipmaps[0], dds.Width, dds.Height, dds.Format)
if err != nil {
  /* handle */
}
_ = png.Encode(out, img)
```

### Read DDS header only

```go
hdr, dx10, err := bcn.ReadDDSHeader(in)
if err != nil {
  /* handle */
}
_ = hdr
_ = dx10
```

### Encode to KTX

```go
ktx, err := bcn.EncodeKTXWithOptions(
  []image.Image{img},
  bcn.FormatBC5,
  &bcn.EncodeOptions{QualityLevel: bcn.QualityLevelFast},
)
if err != nil {
  /* handle */
}
_ = ktx.Write(out)
```

### Use with standard image.Decode

Import the subpackages to register DDS and KTX with the `image` package;
then `image.Decode` and `image.DecodeConfig` work as usual:

```go
import (
  _ "github.com/woozymasta/bcn/dds"
  _ "github.com/woozymasta/bcn/ktx"
)

// ...
img, _, _ := image.Decode(f)       // decodes first face/mip to NRGBA
cfg, _, _ := image.DecodeConfig(f) // width, height only
```

## Notes

* KTX v1 arrays and 3D textures are not supported.
* DDS DX10 supports BC1–BC7, RGBA/BGRA/BGRX, A8,
  R8/RG8 (UNORM and SNORM), RGB10A2, RGB565, RGBA5551, RGBA4444, RGB8, and BGR8;
  writing uses legacy FourCC where available.
* BC4 uses red channel; BC5 uses red/green.
* DDS BGRA is converted to RGBA on decode; BGRX always decodes with alpha `255`.
  R8 decodes as `R,R,R,255`; RG8 as `R,G,0,255`.
  Signed R8S/RG8S use the same `0..255` to `-1..1` mapping as BC4S/BC5S.
  A8 decodes as `0,0,0,A`.
* RGB10A2 is packed `R:10,G:10,B:10,A:2` UNORM;
  conversion to/from NRGBA uses nearest rounding.
* RGB565, RGBA5551, and RGBA4444 use nearest rounding
  when converting to/from NRGBA.
* `Refinement` overrides `QualityLevel` when set.
* Quality levels above 1 polish endpoints
  with an iterated least-squares refit on top of the grid search
  (higher quality, some extra encode cost; decode is unaffected).  
  Disable or tune it via `Refinement.LSQIters`
  (`0` = off, `nil` = quality default, `N` = iterations);
  set `ColorTries: 0` with `LSQIters > 0` for a cheap LSQ-only refine.

## Acceleration

On `amd64` the hot encode/decode paths use AVX2/SSE2 assembly kernels
(in `internal/simd`, generated with [avo][])
selected automatically when supported;
a portable pure-Go fallback handles every other platform
and any block the kernels do not cover
(e.g. edge blocks when width or height is not a multiple of 4).
The two paths are byte-exact -
validated by exhaustive, randomized and fuzz equivalence tests.

* BC1 and BC2 SIMD decoding requires AVX2.
  BC3, BC4, and BC5 SIMD decoding also requires BMI2.
* Any non-empty `BCN_PUREGO` value forces the pure-Go path at runtime;
  building with `-tags purego` excludes the assembly entirely.
* The avo generator lives in its own build-time-only module
  (`internal/simd/asmgen`); the root module has no runtime dependencies.
* Regenerate kernels after editing `internal/simd/asmgen` with `make generate`;
  `make generate-check` (part of CI) verifies the committed `.s` is up to date.
* Set `GOAMD64=v2`/`v3` to let the Go compiler also vectorize the fallback
  and container helpers;
  it does not affect the hand-written kernels.

## Performance

The tables show median throughput in **MPix/s** (millions of pixels per second)
on amd64 Ryzen 9 5950X.
Throughput counts width x height pixels per image,
base-level pixels for mipmaps, and the sum of image pixels for a batch.
A dash marks an unmeasured case.

### Single-thread, 256×256 (`GOMAXPROCS=1`)

Format         | Fast | Balanced |   Best | Decode
-------------- | ---: | -------: | -----: | -----:
**BC1**        |  174 |     8.02 |   2.56 |  3,040
**BC2**        |  127 |     6.50 |   2.13 |  2,600
**BC3**        | 86.8 |     7.50 |   2.61 |  2,280
**BC4**        |  101 |     36.6 |   33.4 |  2,730
**BC5**        | 54.8 |     21.2 |   19.7 |  2,180
**BC4S**       | 78.8 |     11.7 |   14.5 |  2,010
**BC5S**       | 55.9 |     7.48 |   6.68 |  1,570
**BC6H UF16**  | 23.9 |     1.09 |  0.321 |    101
**BC6H SF16**  | 20.4 |    0.995 |  0.306 |      -
**BC7 opaque** | 13.9 |    0.229 |  0.122 |      -
**BC7 alpha**  | 13.2 |    0.355 |  0.269 |   71.1

### Automatic workers (`GOMAXPROCS=32`)

#### 2048×2048

Format         |  Fast | Balanced | Decode
-------------- | ----: | -------: | -----:
**BC1**        | 1,660 |      108 |  1,990
**BC2**        | 1,730 |      108 |  3,430
**BC3**        | 1,060 |     95.2 |  1,810
**BC4**        | 1,530 |      539 |  3,560
**BC5**        |   805 |      313 |  3,030
**BC4S**       |     - |      173 |  2,380
**BC5S**       |     - |     94.1 |  2,500
**BC6H UF16**  |   174 |     8.59 |    577
**BC6H SF16**  |     - |     10.6 |      -
**BC7 opaque** |   134 |     2.21 |      -
**BC7 alpha**  |     - |     3.38 |    589

#### 256×256

Format         | Balanced | Decode
-------------- | -------: | -----:
**BC1**        |     59.6 |  1,010
**BC5**        |      184 |      -
**BC6H UF16**  |     8.69 |      -
**BC6H SF16**  |     8.33 |      -
**BC7 opaque** |     1.90 |      -
**BC7 alpha**  |     3.27 |    260

Fast/Balanced/Best correspond to
`QualityLevelFast`, `QualityLevelBalanced`, `QualityLevelBest`.

`Workers` is an upper bound on parallelism within one encode or decode.
Values at or below zero select workers automatically.
`Workers=1` runs synchronously.
The library limits the count by `GOMAXPROCS` and the amount of work.
For batches of small textures, use `Workers=1`
and limit how many files the application processes concurrently.

[avo]: https://github.com/mmcloughlin/avo
