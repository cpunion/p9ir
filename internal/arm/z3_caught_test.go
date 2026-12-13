package arm

import (
	"strings"
	"testing"

	"github.com/cpunion/p9ir/internal/asm"
)

func TestARMMulWOperandOrder(t *testing.T) {
	// Go Plan 9 MULAWT Rm, Rn, Ra, Rd encodes ARMv7 SMLAWT Rd, Rn, Rm, Ra:
	// ins.Args[0] (R0 = Rm) provides the signed 16-bit halfword, while
	// ins.Args[1] (R1 = Rn) provides the full signed 32-bit word.
	src := `TEXT ·mulawt(SB),NOSPLIT,$0-16
	MOVW	rm+0(FP), R0
	MOVW	rn+4(FP), R1
	MOVW	ra+8(FP), R2
	MULAWT	R0, R1, R2, R0
	MOVW	R0, ret+12(FP)
	RET
`
	file, err := asm.Parse(asm.ArchARM, src)
	if err != nil {
		t.Fatal(err)
	}
	sig := asm.FuncSig{
		Name: "example.mulawt",
		Args: []asm.LLVMType{asm.I32, asm.I32, asm.I32},
		Ret:  asm.I32,
		Frame: asm.FrameLayout{
			Params: []asm.FrameSlot{
				{Offset: 0, Type: asm.I32, Index: 0, Field: -1},
				{Offset: 4, Type: asm.I32, Index: 1, Field: -1},
				{Offset: 8, Type: asm.I32, Index: 2, Field: -1},
			},
			Results: []asm.FrameSlot{{Offset: 12, Type: asm.I32, Index: 0, Field: -1}},
		},
	}
	var b strings.Builder
	if err := TranslateFunc(&b, file.Funcs[0], sig, func(s string) string { return s }, nil, false); err != nil {
		t.Fatalf("TranslateFunc error = %v", err)
	}
	ir := b.String()
	// R0 (ins.Args[0], Rm) is loaded first and must be the one shifted right by 16 for top halfword.
	idxR0 := strings.Index(ir, "load i32, ptr %reg_R0")
	idxR1 := strings.Index(ir, "load i32, ptr %reg_R1")
	if idxR0 < 0 || idxR1 < 0 {
		t.Fatalf("expected loads of R0 and R1 in IR:\n%s", ir)
	}
	// Find the SSA name loaded from %reg_R0 in MULAWT.
	var r0Tmp string
	for _, ln := range strings.Split(ir, "\n") {
		ln = strings.TrimSpace(ln)
		if strings.Contains(ln, "= load i32, ptr %reg_R0") {
			r0Tmp = strings.TrimSpace(strings.Split(ln, "=")[0])
			break
		}
	}
	if r0Tmp == "" || !strings.Contains(ir, "ashr i32 "+r0Tmp+", 16") {
		t.Fatalf("expected top-half extraction (ashr 16) on ins.Args[0] (%s), got:\n%s", r0Tmp, ir)
	}
}
