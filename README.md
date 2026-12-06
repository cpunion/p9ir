# p9ir

Pure-Go translator from **Go / Plan 9 assembly (`.s`)** to **portable LLVM IR text (`.ll`)** with **zero LLVM C/C++ bindings and zero CGo**.

Derived from [`xgo-dev/plan9asm`](https://github.com/xgo-dev/plan9asm) (including full PR #61 ISA coverage across `amd64`, `386`, `arm64`, `arm`, and `wasm`), detached from `github.com/xgo-dev/llvm` so any Go 1.20+ compiler or toolchain (such as [`llgo2`](https://github.com/cpunion/llgo2)) can import it as a pure-Go library.

## Features

- **Pure Go 1.20, zero CGo, zero LLVM C++ dependency**: single external dependency `golang.org/x/arch` (pure Go) for raw `WORD`/`BYTE` instruction decoding.
- **Full Multi-Architecture Coverage**:
  - **`amd64` / `386`**: scalar/BMI/BMI2/CRC32/SSE/AVX/AVX2/AVX-512 (ZMM + opmask + `.Z`/`.BCST`), AES-NI, PCLMULQDQ, hardware SHA-NI (`@llvm.x86.sha*`), 80-bit x87 (`X87Auto`/`X87Hardware`/`X87Software`), and raw `BYTE`/`WORD` decoding.
  - **`arm64`**: scalar, LSE atomics, LL/SC exclusive-region lowering, NEON/ASIMD full geometry matrix, hardware crypto intrinsics (`@llvm.aarch64.crypto.aese/aesmc/sha1*/sha256*/sha512*/eor3u/bcaxu/rax1/xar`, `@llvm.aarch64.neon.pmull*`), SVE/SVE2/SVE2.1/SVE2.2/FP8/BF16, and raw `WORD` decoding.
  - **`arm` (32-bit ARMv7)**: full scalar, carry/CPSR, exclusive-region atomics, and syscalls.
  - **`wasm`**: WebAssembly direct & Go stack ABI lowering plus SIMD128.
  - **Direct native emission (`TranslateNativeSource`)** for bounded amd64/arm64 raw trampolines.
- **Strict Go Assembly Preprocessor**: `#include` / `#define` / `#undef` / `#ifdef` compatible with `cmd/asm`.
- **High-Throughput Hardware Intrinsics**:
  - Native LLVM crypto intrinsics on ARM64 (full 32-register allocation and Apple Silicon `AESE`+`AESMC` macro-op fusion — zero fixed-register `.inst` shuffles).
  - Native LLVM SHA-NI intrinsics on x86/amd64 (with portable software IR fallback on non-x86 targets).
  - Intrinsic-only target-feature propagation (`+aes`, `+sha`, `+sha2`, `+crc`, `+crc32`, `+pclmul`, `+rdrnd`, `+rdseed`, plus `+sha3` on Apple Silicon `arm64-apple-darwin*`/`macos*`), eliminating per-instruction stack-spilling `noinline` helper calls inside hot loops while keeping non-intrinsic extensions (`+sse4.1`, `+sse4.2`, `+ssse3`, `+avx`, `+avx512f`, `+sve`, conditional Linux `+sha3`) strictly guarded.

## Usage

### Library

```go
package main

import (
	"fmt"
	"github.com/cpunion/p9ir"
)

func main() {
	file, err := p9ir.Parse(p9ir.ArchARM64, `
TEXT ·add(SB),NOSPLIT,$0-24
	MOVD a+0(FP), R0
	MOVD b+8(FP), R1
	ADD  R1, R0, R0
	MOVD R0, ret+16(FP)
	RET
`)
	if err != nil {
		panic(err)
	}
	ir, err := p9ir.Translate(file, p9ir.Options{
		TargetTriple: "arm64-apple-macosx14.0.0",
		Goarch:       "arm64",
		Sigs: map[string]p9ir.FuncSig{
			"·add": {
				Name: "example.add",
				Args: []p9ir.LLVMType{p9ir.I64, p9ir.I64},
				Ret:  p9ir.I64,
				Frame: p9ir.FrameLayout{
					Params: []p9ir.FrameSlot{
						{Offset: 0, Type: p9ir.I64, Index: 0, Field: -1},
						{Offset: 8, Type: p9ir.I64, Index: 1, Field: -1},
					},
					Results: []p9ir.FrameSlot{
						{Offset: 16, Type: p9ir.I64, Index: 0, Field: -1},
					},
				},
			},
		},
	})
	if err != nil {
		panic(err)
	}
	fmt.Println(ir)
}
```

### CLI

```bash
go run ./cmd/p9ir -arch arm64 -triple arm64-apple-macosx14.0.0 path/to/file.s
```

## License

Apache License 2.0 — see [LICENSE](LICENSE). Based on `xgo-dev/plan9asm`.
