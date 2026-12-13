# `p9ir` Architecture

`github.com/cpunion/p9ir` translates Go / Plan 9 assembly (`.s`) into portable LLVM IR text (`.ll`) — or direct native assembly for bounded raw register trampolines — in **100% pure Go (Go 1.20+, zero CGo, zero LLVM C/C++ bindings)**.

Its modular structure mirrors Go's own assembler toolchain — `cmd/asm` (preprocessor + parser) and `cmd/internal/obj/{x86,arm64,arm,wasm}` (per-architecture lowering backends) — targeting **textual LLVM IR** instead of raw machine code.

## Package Layout & Dependency DAG

```mermaid
flowchart TD
    root["package p9ir (public façade: Parse, Translate, Options, FuncSig)"]
    cli["cmd/p9ir (standalone CLI: .s -> .ll)"]
    pp["internal/preprocess (strict Go CPP + observation)"]
    asm["internal/asm (lexer/parser, AST, FrameLayout, OpSpec/OpTable, FormatKey, IREmitter, auto-intrinsic decls)"]
    excl["internal/exclusive (ARM/ARM64 LL/SC exclusive-region lowering)"]
    x86["internal/x86 (386 + amd64 lowering, AVX-512, SHA-NI, 80-bit x87, raw x86asm decoder)"]
    arm64["internal/arm64 (AArch64 lowering, NEON, native crypto intrinsics, SVE..SVE2.2/FP8, raw arm64asm decoder)"]
    arm["internal/arm (32-bit ARMv7 lowering)"]
    wasm["internal/wasm (WebAssembly direct & Go stack ABI + SIMD128 lowering)"]
    native["internal/native (direct native amd64/arm64 asm emission for raw callbacks/trampolines)"]

    cli --> root
    root --> pp
    root --> asm
    root --> x86
    root --> arm64
    root --> arm
    root --> wasm
    root --> native
    asm --> pp
    arm64 --> excl
    arm --> excl
    x86 --> asm
    arm64 --> asm
    arm --> asm
    wasm --> asm
    native --> asm
```

## End-to-End Translation Pipeline (`Parse` -> `Translate`)

1. **Strict Preprocessing & Parsing (`internal/preprocess`, `internal/asm`)**:
   - `Parse(arch, src)` evaluates Go `cmd/asm`-compatible `#include`/`#define`/`#undef`/`#ifdef` directives and produces a structured `*File` (`Funcs`, `Data`, `Globl`).
2. **Raw Machine-Code Decoding & Exclusive Rewriting (`golang.org/x/arch`, `internal/exclusive`)**:
   - Contiguous `BYTE`/`WORD`/`LONG`/`QUAD` raw encodings are decoded via `golang.org/x/arch/{x86/x86asm,arm64/arm64asm}` into canonical `asm.Instr` nodes and fed through the standard lowering pipeline.
   - ARM/ARM64 `LDAXR`/`STLXR` exclusive pairs are rewritten by `internal/exclusive` so LLVM optimization preserves exclusive monitor semantics.
3. **Data Layout, Symbol Resolution & ABI0 Frame Binding (`translate.go`)**:
   - Resolves `GLOBL`/`DATA` layouts (`RODATA`/`NOPTR`/`DUPOK`/`LOCAL`/`TLSBSS`, isolating file-local `<>` symbols via `fileLocalDataResolver`), emits external declarations, and binds caller-supplied `Options.Sigs` (`FuncSig` + `FrameLayout`) to `TEXT` definitions.
4. **CFG Splitting & Virtual Register Allocas (`internal/{x86,arm64,arm,wasm}`)**:
   - Splits each function into basic blocks and allocates entry-block `alloca` slots for architectural registers, flags (`CF/ZF/SF/OF/PF` or `NZCV`), `FP` slots, and addressable `%local_stack` frames; standard LLVM `mem2reg`/SROA promotes them to SSA registers.
5. **Declarative Lowering & Target-Feature Isolation (`OpSpec`/`OpTable`, `IREmitter`, `FormatKey`, `OuterFunctionFeatures`)**:
   - Regular ALU/FP/SIMD ops lower via single-source declarative `OpSpec` tables (`internal/asm/opspec.go` builders `ExpandOps`/`ExpandWidths`/`MergeOpSpecs`) and shared `asm.IREmitter` (`internal/asm/ir_emit.go`) to portable LLVM IR, while `asm.FormatKey` (`internal/asm/format.go`) provides canonical `(opcode, operand-shape)` coverage keys.
   - Hardware crypto / CRC32 / SHA-NI / SVE / AVX-512 ops lower to native LLVM intrinsics (`@llvm.aarch64.crypto.*`, `@llvm.aarch64.neon.pmull*`, `@llvm.x86.sha*`, `@llvm.x86.pclmulqdq`, `@llvm.aarch64.sve.*`, etc.).
   - `AlwaysExecutedFeatures` computes CFG-exact guaranteed features, while `OuterFunctionFeatures` safely promotes strictly intrinsic-only features (`+crc/+aes/+sha2` and Apple macOS/Darwin `+sha3` on arm64; `+aes/+sha/+pclmul/+crc32/+rdrnd/+rdseed` on amd64) so early-return length checks never degrade hot loops into per-instruction `noinline` helpers. Non-intrinsic extensions (`+sse4.1/+sse4.2/+ssse3/+avx/+avx512f/+sve`, conditional Linux `+sha3`) stay isolated in `noinline` outlined regions/helpers or `.inst` fallbacks so low-feature baseline CPUs never SIGILL.
6. **Automatic Intrinsic Declarations & Cross-Target Validation (`internal/asm/intrinsics.go`, `checkCrossTargetIR`)**:
   - `CollectMissingLLVMIntrinsicDecls` appends deterministic `declare ... @llvm.*` lines for every intrinsic emitted in function bodies.
   - `checkCrossTargetIR` rejects source-specific inline asm or foreign target intrinsics when translating across incompatible target triples.
