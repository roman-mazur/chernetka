// Package sql provides the tree-sitter grammar for SQL.
//
// The sources under src are copied from https://github.com/DerekStride/tree-sitter-sql
// by fetchgrammar, which moves the parse tables to tables.zlib to keep them
// compressed in the binary. Upstream records the commit. The main branch has
// no generated parser: it's published on the gh-pages branch, so the reference
// is a commit of that branch. To update them, change the reference below, run
// go generate and check that the highlight query still compiles.
package sql

//go:generate go run ../fetchgrammar https://github.com/DerekStride/tree-sitter-sql 39fdb006403747241244326e8af3b3e96b85381c
