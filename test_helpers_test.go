package p9ir

import (
	"fmt"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
)

func rosettaAvailable() bool {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		return false
	}
	return exec.Command("arch", "-x86_64", "/usr/bin/true").Run() == nil
}

var goABISuffixRe = regexp.MustCompile(`<ABI[^>]+>$`)

func goStripABISuffix(sym string) string {
	sym = goABISuffixRe.ReplaceAllString(sym, "")
	return strings.TrimSuffix(sym, "<>")
}

func goAlignOff(off, a int64) int64 {
	if a <= 1 {
		return off
	}
	m := off % a
	if m == 0 {
		return off
	}
	return off + (a - m)
}

func wasmGoNativeFuncSig(name string) (FuncSig, bool) {
	local := strings.HasSuffix(name, "$local")
	base := strings.TrimSuffix(name, "$local")
	if i := strings.LastIndexByte(base, '.'); i >= 0 {
		base = base[i+1:]
	}
	native := func(args []LLVMType, ret LLVMType) FuncSig {
		regs := make([]Reg, len(args))
		for i := range regs {
			regs[i] = Reg(fmt.Sprintf("R%d", i))
		}
		return FuncSig{Name: name, Args: args, Ret: ret, ArgRegs: regs, WASMNative: true}
	}
	switch base {
	case "_rt0_wasm_js", "_rt0_wasm_wasip1", "_rt0_wasm_wasip1_lib",
		"wasm_export_resume", "wasm_pc_f_loop", "wasm_export_lib", "notInitialized":
		return native(nil, Void), true
	case "wasm_export_run":
		return native([]LLVMType{I32, I32}, Void), true
	case "wasm_export_getsp":
		return native(nil, I32), true
	case "wasm_pc_f_loop_export":
		return native([]LLVMType{I32}, Void), true
	case "wasmDiv":
		return native([]LLVMType{I64, I64}, I64), true
	case "wasmTruncS", "wasmTruncU":
		return native([]LLVMType{LLVMType("double")}, I64), true
	case "gcWriteBarrier":
		if local {
			return native([]LLVMType{I64}, I64), true
		}
		return native([]LLVMType{I64, I64}, Void), true
	case "gcWriteBarrier1", "gcWriteBarrier2", "gcWriteBarrier3", "gcWriteBarrier4",
		"gcWriteBarrier5", "gcWriteBarrier6", "gcWriteBarrier7", "gcWriteBarrier8":
		return native(nil, I64), true
	case "cmpbody":
		return native([]LLVMType{I64, I64, I64, I64}, I64), true
	case "memeqbody":
		return native([]LLVMType{I64, I64, I64}, I64), true
	case "memcmp", "memchr":
		return native([]LLVMType{I32, I32, I32}, I32), true
	}
	return FuncSig{}, false
}
