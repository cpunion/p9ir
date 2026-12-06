//go:build !go1.23

package p9ir

import "go/types"

func newAliasTypeForTest(_ *types.TypeName, rhs types.Type) types.Type {
	return rhs
}
