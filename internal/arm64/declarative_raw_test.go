package arm64

import (
	"strings"
	"testing"

	"github.com/cpunion/p9ir/internal/asm"
)

func TestARM64DeclarativeOpTableAndRawWordDecode(t *testing.T) {
	if len(DeclarativeOpNames()) < 40 {
		t.Fatalf("expected >=40 declarative arm64 ops, got %d", len(DeclarativeOpNames()))
	}
	if spec, ok := OpTable.Lookup("CRC32CX"); !ok || spec.ArchFeature != "+crc" {
		t.Fatalf("OpTable.Lookup(CRC32CX) = (%#v, %v)", spec, ok)
	}

	tests := []struct {
		word   uint32
		wantOp asm.Op
	}{
		{0xea00001f, "TST"},
		{0xf1004000, "SUBS"},
		{0xd503201f, "NOP"},
		{0x4e284820, "AESE"},
	}
	for _, tc := range tests {
		ins, ok := DecodeRawWord(tc.word)
		if !ok || !ins.DecodedFromRaw || ins.Op != tc.wantOp {
			t.Fatalf("DecodeRawWord(0x%08x) = (%#v, %v), want Op=%s", tc.word, ins, ok, tc.wantOp)
		}
	}

	// Verify decoded WORD lowers through TranslateFunc cleanly:
	// 0x8b010000 = ADD R1, R0, R0
	// 0x4e284820 = AESE V1.B16, V0.B16 (also verifies scanUsedRegs pre-allocates %v0/%v1)
	// 0xd5033bbf = DMB ISH, 0xd5033fdf = ISB (must emit memory fence, not silently drop)
	// 0xaa0103e0 = MOVD R1, R0 (lowerData), 0x1e612800 = FADDD F1, F0, F0 (lowerFP),
	// 0x9ac15c00 = CRC32CX R1, R0 (lowerScalarDeclarative), 0x4ea18400 = VADD V1.S4, V0.S4, V0.S4
	file, err := asm.Parse(asm.ArchARM64, `TEXT ·raw(SB),NOSPLIT,$0-0
	WORD $0xd503201f
	WORD $0xd5033bbf
	WORD $0xd5033fdf
	WORD $0x8b010000
	WORD $0x4e284820
	WORD $0xaa0103e0
	WORD $0x1e612800
	WORD $0x9ac15c00
	WORD $0x4ea18400
	RET
`)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := TranslateFunc(&b, file.Funcs[0], asm.FuncSig{Name: "example.raw", Ret: asm.I64}, testResolveSym("example"), nil, false, "aarch64-unknown-linux-gnu"); err != nil {
		t.Fatalf("TranslateFunc(WORD ADD+AESE) error = %v", err)
	}
	ir := b.String()
	for _, want := range []string{"dmb #11", "isb #15", "add i64", "%v0 = alloca <16 x i8>", "%v1 = alloca <16 x i8>"} {
		if !strings.Contains(ir, want) {
			t.Fatalf("expected %q in IR:\n%s", want, ir)
		}
	}
}

func TestARM64NonFlag32BitALUAcceptsIdent(t *testing.T) {
	for _, op := range []string{"ADDW", "SUBW", "ANDW", "ORRW", "EORW"} {
		src := "TEXT ·f(SB),NOSPLIT,$0-0\n\t" + op + " sym, R0, R1\n\tRET\n"
		file, err := asm.Parse(asm.ArchARM64, src)
		if err != nil {
			t.Fatalf("parse %s: %v", op, err)
		}
		var b strings.Builder
		if err := TranslateFunc(&b, file.Funcs[0], asm.FuncSig{Name: "example.f", Ret: asm.Void}, testResolveSym("example"), nil, false, "aarch64-unknown-linux-gnu"); err != nil {
			t.Fatalf("TranslateFunc(%s sym, R0, R1) error = %v", op, err)
		}
		if !strings.Contains(b.String(), "trunc i64 ") {
			t.Fatalf("expected eval64+trunc i64 to i32 for %s:\n%s", op, b.String())
		}
	}
}

func TestARM64OpDiffFixesUnit(t *testing.T) {
	sig3 := asm.FuncSig{
		Name: "example.f",
		Args: []asm.LLVMType{asm.I64, asm.I64, asm.I64},
		Ret:  asm.I64,
		Frame: asm.FrameLayout{
			Params: []asm.FrameSlot{
				{Offset: 0, Type: asm.I64, Index: 0, Field: -1},
				{Offset: 8, Type: asm.I64, Index: 1, Field: -1},
				{Offset: 16, Type: asm.I64, Index: 2, Field: -1},
			},
			Results: []asm.FrameSlot{{Offset: 24, Type: asm.I64, Index: 0, Field: -1}},
		},
	}
	translate := func(src string) string {
		t.Helper()
		file, err := asm.Parse(asm.ArchARM64, src)
		if err != nil {
			t.Fatalf("parse failed: %v", err)
		}
		var b strings.Builder
		if err := TranslateFunc(&b, file.Funcs[0], sig3, testResolveSym("example"), nil, false, "aarch64-unknown-linux-gnu"); err != nil {
			t.Fatalf("TranslateFunc failed: %v", err)
		}
		return b.String()
	}

	// 1. MSUB Rm, Ra, Rn, Rd => Ra - Rn*Rm (exact operand order: sub i64 <ra>, <prod>, NOT prod - ra!)
	t.Run("MSUB_exact_operand_order", func(t *testing.T) {
		ir := translate(`TEXT ·f(SB),NOSPLIT,$0-32
	MOVD	a+0(FP), R0
	MOVD	b+8(FP), R1
	MOVD	c+16(FP), R2
	MSUB	R0, R1, R2, R3
	MOVD	R3, ret+24(FP)
	RET
`)
		var r1Tmp, prod string
		for _, ln := range strings.Split(ir, "\n") {
			ln = strings.TrimSpace(ln)
			if strings.Contains(ln, "= load i64, ptr %reg_R1") {
				r1Tmp = strings.TrimSpace(strings.Split(ln, "=")[0])
			} else if strings.Contains(ln, "= mul i64 ") {
				prod = strings.TrimSpace(strings.Split(ln, "=")[0])
			}
		}
		if r1Tmp == "" || prod == "" || !strings.Contains(ir, "= sub i64 "+r1Tmp+", "+prod) {
			t.Fatalf("expected MSUB to emit `sub i64 %s, %s` (Ra - Rn*Rm), got:\n%s", r1Tmp, prod, ir)
		}
	})

	// 2. EXTR $13, Rm(R0), Rn(R1), Rd(R3) => fshr(Rn, Rm, 13), NOT fshr(Rm, Rn, 13)!
	t.Run("EXTR_exact_operand_order", func(t *testing.T) {
		ir := translate(`TEXT ·f(SB),NOSPLIT,$0-32
	MOVD	a+0(FP), R0
	MOVD	b+8(FP), R1
	EXTR	$13, R0, R1, R3
	MOVD	R3, ret+24(FP)
	RET
`)
		var r0Tmp, r1Tmp string
		for _, ln := range strings.Split(ir, "\n") {
			ln = strings.TrimSpace(ln)
			if strings.Contains(ln, "= load i64, ptr %reg_R0") {
				r0Tmp = strings.TrimSpace(strings.Split(ln, "=")[0])
			} else if strings.Contains(ln, "= load i64, ptr %reg_R1") {
				r1Tmp = strings.TrimSpace(strings.Split(ln, "=")[0])
			}
		}
		want := "@llvm.fshr.i64(i64 " + r1Tmp + ", i64 " + r0Tmp + ", i64 13)"
		if r0Tmp == "" || r1Tmp == "" || !strings.Contains(ir, want) {
			t.Fatalf("expected EXTR to emit %q, got:\n%s", want, ir)
		}
	})

	// 3. FMAXD / FMIND use IEEE-754 NaN-propagating @llvm.maximum / @llvm.minimum!
	t.Run("FMAXD_FMIND_nan_propagating", func(t *testing.T) {
		ir := translate(`TEXT ·f(SB),NOSPLIT,$0-32
	FMOVD	a+0(FP), F0
	FMOVD	b+8(FP), F1
	FMAXD	F1, F0, F2
	FMIND	F1, F2, F3
	FMOVD	F3, ret+24(FP)
	RET
`)
		for _, want := range []string{"@llvm.maximum.f64(", "@llvm.minimum.f64("} {
			if !strings.Contains(ir, want) {
				t.Fatalf("expected %q in FMAXD/FMIND IR, got:\n%s", want, ir)
			}
		}
	})
}
