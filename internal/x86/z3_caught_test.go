package x86

import (
	"strings"
	"testing"

	"github.com/cpunion/p9ir/internal/asm"
)

func TestImplicitDXAllocatedForCQOAndCDQWithIDIV(t *testing.T) {
	tests := []struct {
		name   string
		goarch string
		src    string
	}{
		{
			name:   "amd64 CQO+IDIVQ without explicit DX",
			goarch: "amd64",
			src: `TEXT ·divNeg7(SB),NOSPLIT,$0-16
	MOVQ	a+0(FP), AX
	CQO
	MOVQ	$-7, CX
	IDIVQ	CX
	MOVQ	AX, ret+8(FP)
	RET
`,
		},
		{
			name:   "amd64 CDQ+IDIVL without explicit DX",
			goarch: "amd64",
			src: `TEXT ·div32Neg7(SB),NOSPLIT,$0-16
	MOVQ	a+0(FP), AX
	CDQ
	MOVL	$-7, CX
	IDIVL	CX
	MOVQ	AX, ret+8(FP)
	RET
`,
		},
		{
			name:   "386 CDQ+IDIVL without explicit DX",
			goarch: "386",
			src: `TEXT ·div32Neg7(SB),NOSPLIT,$0-8
	MOVL	a+0(FP), AX
	CDQ
	MOVL	$-7, CX
	IDIVL	CX
	MOVL	AX, ret+4(FP)
	RET
`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			file, err := asm.Parse(asm.ArchAMD64, tc.src)
			if err != nil {
				t.Fatal(err)
			}
			slotTy, off := asm.I64, int64(8)
			if tc.goarch == "386" {
				slotTy, off = asm.I32, 4
			}
			sig := asm.FuncSig{
				Name: "example.fn",
				Args: []asm.LLVMType{slotTy},
				Ret:  slotTy,
				Frame: asm.FrameLayout{
					Params:  []asm.FrameSlot{{Offset: 0, Type: slotTy, Index: 0, Field: -1}},
					Results: []asm.FrameSlot{{Offset: off, Type: slotTy, Index: 0, Field: -1}},
				},
			}
			var b strings.Builder
			if err := TranslateFunc(&b, file.Funcs[0], sig, testResolveSym("example"), nil, tc.goarch, "", asm.X87Auto, false); err != nil {
				t.Fatalf("TranslateFunc error = %v", err)
			}
			ir := b.String()
			if !strings.Contains(ir, "%reg_DX = alloca i64") {
				t.Fatalf("expected %%reg_DX alloca for implicit DX write/read, got:\n%s", ir)
			}
			if strings.Contains(ir, "zext i64 0 to i128") || strings.Contains(ir, "trunc i64 0 to i32") {
				t.Fatalf("IDIV loaded constant 0 instead of %%reg_DX:\n%s", ir)
			}
		})
	}
}

func TestX86OpSpecGroupsAgreeOnImplicit(t *testing.T) {
	groups := []struct {
		name  string
		specs []asm.OpSpec
	}{
		{"x86ScalarSpecs", x86ScalarSpecs},
		{"x86BranchAndSystemSpecs", x86BranchAndSystemSpecs},
		{"x86VecBinOpSpecs", x86VecBinOpSpecs},
		{"x86VecOtherSpecs", x86VecOtherSpecs},
		{"x86ExtraScalarSpecs", x86ExtraScalarSpecs},
		{"x86ExtraSIMDSpecs", x86ExtraSIMDSpecs},
		{"x86M2FMACVTSpecs", x86M2FMACVTSpecs},
		{"x86M2VecExtSpecs", x86M2VecExtSpecs},
		{"x86M3TailSpecs", x86M3TailSpecs},
	}
	type firstSeen struct {
		group    string
		implicit asm.RegMask
	}
	seen := make(map[asm.Op]firstSeen)
	for _, g := range groups {
		for _, spec := range g.specs {
			if prev, ok := seen[spec.Op]; ok {
				if prev.implicit != spec.Implicit {
					t.Errorf("duplicate op %q implicit mask mismatch: %s has 0x%x, %s has 0x%x",
						spec.Op, prev.group, prev.implicit, g.name, spec.Implicit)
				}
			} else {
				seen[spec.Op] = firstSeen{group: g.name, implicit: spec.Implicit}
			}
			got, ok := OpTable.Lookup(spec.Op)
			if !ok {
				t.Errorf("op %q from %s missing from OpTable", spec.Op, g.name)
				continue
			}
			if got.Implicit != spec.Implicit {
				t.Errorf("OpTable[%q].Implicit = 0x%x, want 0x%x (from %s)", spec.Op, got.Implicit, spec.Implicit, g.name)
			}
		}
	}
	for _, tc := range []struct {
		op   asm.Op
		want asm.RegMask
	}{
		{"DIVQ", asm.ImplicitAX | asm.ImplicitDX},
		{"IDIVL", asm.ImplicitAX | asm.ImplicitDX},
		{"IDIVQ", asm.ImplicitAX | asm.ImplicitDX},
		{"CWD", asm.ImplicitAX | asm.ImplicitDX},
		{"XLAT", asm.ImplicitAX | asm.ImplicitBX},
	} {
		got, ok := OpTable.Lookup(tc.op)
		if !ok || got.Implicit != tc.want {
			t.Errorf("OpTable[%q] = (ok=%v, implicit=0x%x), want (true, 0x%x)", tc.op, ok, got.Implicit, tc.want)
		}
	}
}

func TestX86CallMultiFieldRetAndIndirectStarSB(t *testing.T) {
	t.Run("call_multi_field_return_allocates_abi_return_regs", func(t *testing.T) {
		src := `TEXT ·caller(SB),NOSPLIT,$0-0
	CALL	·callee(SB)
	RET
`
		f, err := asm.Parse(asm.ArchAMD64, src)
		if err != nil {
			t.Fatal(err)
		}
		sigs := map[string]asm.FuncSig{
			"example.callee": {Name: "example.callee", Ret: asm.LLVMType("{ptr, i64}")},
		}
		var out strings.Builder
		s := asm.FuncSig{Name: "example.caller", Ret: asm.Void}
		if err := TranslateFunc(&out, f.Funcs[0], s, testResolveSym("example"), sigs, "386", "i386-unknown-linux-gnu", asm.X87Auto, false); err != nil {
			t.Fatalf("TranslateFunc(CALL multi-field) error = %v", err)
		}
		if !strings.Contains(out.String(), "%reg_BX = alloca i64") {
			t.Fatalf("missing %%reg_BX alloca for multi-field CALL return:\n%s", out.String())
		}
	})

	t.Run("indirect_star_call_and_jmp_symbol_or_reg", func(t *testing.T) {
		src := `TEXT ·indCall(SB),NOSPLIT,$0-0
	CALL	*foo(SB)
	JMP	*foo(SB)
`
		f, err := asm.Parse(asm.ArchAMD64, src)
		if err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		s := asm.FuncSig{Name: "example.indCall", Ret: asm.Void}
		if err := TranslateFunc(&out, f.Funcs[0], s, testResolveSym("example"), nil, "386", "i386-unknown-linux-gnu", asm.X87Auto, false); err != nil {
			t.Fatalf("TranslateFunc(CALL *foo(SB)) error = %v", err)
		}
		ir := out.String()
		if !strings.Contains(ir, `load ptr, ptr @"example.foo", align 1`) || !strings.Contains(ir, "ptrtoint ptr ") {
			t.Fatalf("expected indirect pointer load from @\"example.foo\", got:\n%s", ir)
		}

		// Also cover *REG tokenized as OpSym (plus error path for malformed *sym(SB)).
		fnReg := asm.Func{
			Instrs: []asm.Instr{
				{Op: "CALL", Args: []asm.Operand{{Kind: asm.OpSym, Sym: "*CX"}}},
				{Op: "JMP", Args: []asm.Operand{{Kind: asm.OpSym, Sym: "*DX"}}},
			},
		}
		var outReg strings.Builder
		if err := TranslateFunc(&outReg, fnReg, s, testResolveSym("example"), nil, "amd64", "x86_64-unknown-linux-gnu", asm.X87Auto, false); err != nil {
			t.Fatalf("TranslateFunc(CALL *CX / JMP *DX) error = %v", err)
		}
		if !strings.Contains(outReg.String(), "%reg_CX = alloca i64") || !strings.Contains(outReg.String(), "%reg_DX = alloca i64") {
			t.Fatalf("expected CX/DX allocas for *REG OpSym, got:\n%s", outReg.String())
		}
		fnBad := asm.Func{
			Instrs: []asm.Instr{
				{Op: "CALL", Args: []asm.Operand{{Kind: asm.OpSym, Sym: "*(SB)"}}},
			},
		}
		var outBad strings.Builder
		if err := TranslateFunc(&outBad, fnBad, s, testResolveSym("example"), nil, "amd64", "x86_64-unknown-linux-gnu", asm.X87Auto, false); err == nil {
			t.Fatalf("expected error for malformed CALL *(SB)")
		}
	})
}
