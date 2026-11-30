// Package treesitter binds the part of the tree-sitter core library the highlighting needs.
//
// The C sources of the core under src and include are copied from
// https://github.com/tree-sitter/tree-sitter by fetchcore, and compiled with the package.
// To update them, change the revision below and run go generate. The official bindings,
// github.com/tree-sitter/go-tree-sitter, are not used: their releases stay behind the core,
// and the older cores may loop forever in the error recovery, see TestCUEErrorRecovery.
//
// The values wrapping the C objects must be closed by the caller, and are not safe for
// concurrent use, except for Language and Query that are immutable and never freed.
package treesitter

//go:generate go run ./fetchcore v0.27.2
