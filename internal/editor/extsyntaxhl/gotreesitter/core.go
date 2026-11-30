package treesitter

// The core is compiled here: this file can't have other declarations in the preamble.

/*
#cgo CFLAGS: -I${SRCDIR}/include -I${SRCDIR}/src -std=c11 -D_POSIX_C_SOURCE=200112L -D_DEFAULT_SOURCE
#include "src/lib.c"
*/
import "C"
