//go:build arm

package display

import "unsafe"

var (
	_ = [1]struct{}{}[unsafe.Sizeof(fbVarScreeninfo{})-160]
	_ = [1]struct{}{}[unsafe.Sizeof(fbFixScreeninfo{})-68]
)
