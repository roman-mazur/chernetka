package extsyntaxhl

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"rmazur.io/chernetka/internal/content/code"
	"rmazur.io/chernetka/internal/editor"
	"rmazur.io/chernetka/internal/editor/styles"
	"rmazur.io/chernetka/internal/vt/escape"
)

// TestVisual renders highlighted buffers into the test log so the colors can be
// inspected by eye with `go test -v ./internal/editor/extsyntaxhl/`. It asserts
// nothing beyond the buffer being highlighted at all: it is here to be looked
// at, not to catch regressions. The exact offsets are covered by the tests in
// markdown_test.go and treesitter_test.go.
func TestVisual(t *testing.T) {
	t.Log("token colors:\n" + tokenLegend())

	for _, tc := range []struct{ path, text string }{
		{"visual.md", visualMarkdown},
		{"visual.go", visualGo},
		{"visual.nix", visualNix},
		{"visual.cue", visualCUE},
		{"visual.json", visualJSON},
		{"visual.yaml", visualYAML},
		{"visual.sh", visualShell},
		{"visual.sql", visualSQL},
		{"visual.c", visualC},
		{"visual.cpp", visualCPP},
		{"visual.cs", visualCSharp},
		{"visual.java", visualJava},
		{"visual.kt", visualKotlin},
		{"visual.ts", visualTypeScript},
		{"visual.tsx", visualTSX},
		{"visual.js", visualJavaScript},
		{"visual.rs", visualRust},
		{"visual.py", visualPython},
		{"visual.toml", visualTOML},
		{"visual.tf", visualHCL},
		{"visual.html", visualHTML},
		{"visual.css", visualCSS},
		{"visual.svg", visualXML},
		{"visual.proto", visualProto},
		{"visual.mk", visualMakefile},
		{"visual.dockerfile", visualDockerfile},
		{"visual.lisp", visualCommonLisp},
		{"queries/visual.scm", visualTreeSitterQuery},
		{".git/COMMIT_EDITMSG", visualGitMsg},
		{".git/rebase-merge/git-rebase-todo", visualGitRebase},
	} {
		t.Run(tc.path, func(t *testing.T) {
			h := editor.NewTestHarness(t)
			h.Extend(new(Integration))
			if err := h.OpenReader(tc.path, strings.NewReader(tc.text)); err != nil {
				t.Fatal(err)
			}
			buf := h.Top()

			hl, ok := buf.ExtensionData("syntaxhl").(editor.SyntaxHighlighter)
			if !ok {
				t.Fatalf("no syntax highlighter for %q", tc.path)
			}

			t.Log("rendered:\n" + h.RenderBuffer(100))

			// The same content again, annotated with the token type behind every
			// colorized run, for when the colors alone are ambiguous.
			var spans strings.Builder
			for i, line := range buf.Content.Lines() {
				text := line.String()
				names := make([]string, 0, 8)
				for _, s := range hl.SyntaxSpans(i, text) {
					names = append(names, fmt.Sprintf("%s=%q", s.TokenType, text[s.Start:s.End]))
				}
				fmt.Fprintf(&spans, "%2d | %-52s | %s\n", i+1, text, strings.Join(names, " "))
			}
			t.Log("spans:\n" + spans.String())
		})
	}
}

func tokenLegend() string {
	var out bytes.Buffer
	for token := code.TtNothing; token <= code.TtQuote; token++ {
		escape.StyleText(&out, token.String(), styles.ResolveTokenStyle(token))
		out.WriteString("  ")
	}
	return out.String()
}

const visualMarkdown = "# Chernetka notes\n" + `
Plain text with **bold**, *italic*, ` + "`inline code`" + `, ~~struck~~ and a
backslash \*escape\* that stays literal.

Setext Heading
--------------

## Lists

- [x] markdown syntax highlight
- [ ] commit description highlight
  - nested item with *emphasis*
1. ordered item
2) also ordered

> A block quote with **emphasis** inside.
> ### and a heading nested in the quote

| Language | Backend      | Done |
|----------|--------------|:----:|
| Go       | tree-sitter  | yes  |
| Markdown | ` + "`mdScanner`" + `  | yes  |

` + "```go" + `
func main() {
	fmt.Println("inside a fence, not highlighted as Go")
}
` + "```" + `

    an indented code block

Links: [inline](https://example.com "Title"), [ref][r], <https://autolink.example>,
a bare https://go.dev/ref/spec URL, and an ![image](./demo.png).

[r]: https://example.com/reference "Reference Title"

---

An <b>HTML</b> tag, and snake_case_words that must not turn italic.
`

const visualGo = `//go:build !windows

// Package visual is here to be looked at.
package visual

import (
	"fmt"
	"strings"
)

//go:generate go run golang.org/x/tools/cmd/stringer -type=Greeter

// Greeter greets.
type Greeter struct {
	Name  string
	Count int
}

const defaultName = "world"

func (g *Greeter) Greet(w *strings.Builder) error {
	if g.Name == "" {
		g.Name = defaultName
	}
	for i := range g.Count {
		fmt.Fprintf(w, "hello %s\t#%d\n", g.Name, i+1)
	}
	return nil
}

var banner = ` + "`" + `a raw string
that spans
three lines` + "`" + `

/*
A block comment
across lines.
*/

func main() {
	g := &Greeter{Name: "chernetka", Count: 3}
	literals := []any{0x1f, 1.5e3, 'r', true, false, nil}
	_, _ = g, literals
}
`

const visualNix = `# A package, to be looked at.
{ lib, stdenv, fetchurl, enableTests ? true, ... }@args:

let
  version = "1.2.${toString 3}";
  greet = name: "hello \${name}\n";
  script = ''
    echo ${lib.escapeShellArg version} ''${literal}
  '';
in
stdenv.mkDerivation rec {
  pname = "chernetka";
  inherit version;
  src = fetchurl {
    url = "https://example.com/${pname}-${version}.tar.gz";
    hash = lib.fakeHash;
  };
  doCheck = enableTests && args ? lib;
  paths = [ ./src ~/config <nixpkgs> https://nixos.org ];
  meta = with lib; {
    license = licenses.mit or null;
    count = builtins.length [ 1 2.5 ];
    broken = if stdenv.isDarwin then false else null;
  };
}
`

const visualCUE = `// Package config is here to be looked at.
package config

import (
	"strings"
	"list"
)

// #Service describes a service.
#Service: {
	name!:     string & strings.MinRunes(1)
	port:      int | *8080
	replicas?: >=1 & <=10
	labels: [string]: string
	...
}

_#internal: {tags: [...string]}

svc: #Service & {
	name: "api"
	url:  "http://\(name):\(port + 1)/\n"
	if port > 80 {tls: true}
	sorted: list.Sort([3, 1.5], list.Ascending)
	count:  len(sorted)
	extra:  null | _ | _|_
	let base = "x"
	items: [for i, x in sorted {"\(base)-\(i)": x}]
	id: string @go(ID)
}
`

const visualJSON = `{
  // JSONC allows comments.
  "name": "chernetka",
  "version": 1.5e3,
  "escaped \"key\"": "tab\there \u00e9",
  "tags": ["editor", "go"],
  "nested": {"enabled": true, "disabled": false, "missing": null}
}
`

const visualYAML = `%YAML 1.2
---
# A workflow, to be looked at.
name: CI
on:
  push:
    branches: [main, "release/*"]
defaults: &defaults
  timeout: 30
  retries: 2.5
  enabled: yes
  nothing: ~
  since: 2026-09-26
jobs:
  test:
    <<: *defaults
    runs-on: 'ubuntu-latest'
    env: !!map {GOFLAGS: -mod=mod, "CGO": "1"}
    steps:
      - uses: actions/checkout@v4
      - run: |
          go test ./...
          echo "done\n"
...
`

const visualShell = `#!/usr/bin/env bash
# Build and test, to be looked at.
set -euo pipefail
export GOFLAGS=-mod=mod
readonly root="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

log() {
  local level=$1; shift
  printf '%s: %s\n' "$level" "$*" >&2
}

for pkg in ./cmd/... ./internal/...; do
  if [[ -d "$root/$pkg" && $# -gt 0 ]]; then
    go test -count=1 "$pkg" 2>/dev/null || log error "failed: $pkg ($?)"
  elif [ -z "${SKIP:-}" ]; then
    echo $'tab\there' $((2 + 3)) ` + "`date`" + `
  fi
done

case "$(uname)" in
  Darwin) open . ;;
  *) diff <(ls a) <(ls b) | grep -E '^[<>]' ;;
esac

cat <<EOF
Built in $root at $(date).
EOF
`

const visualC = `// Count the words of the files, to be looked at.
#include <stdio.h>
#include "words.h"

#define BUF_SIZE 4096
#define IS_SPACE(c) ((c) == ' ' || (c) == '\n')

typedef struct {
	const char *path;
	unsigned long words;
} result_t;

static int count(FILE *f, result_t *r) {
	char buf[BUF_SIZE];
	size_t n;
	int in_word = 0;
	while ((n = fread(buf, 1, sizeof buf, f)) > 0) {
		for (size_t i = 0; i < n; i++) {
			if (IS_SPACE(buf[i])) {
				in_word = 0;
			} else if (!in_word) {
				in_word = 1;
				r->words++;
			}
		}
	}
	return ferror(f) ? -1 : 0;
}

int main(int argc, char **argv) {
	for (int i = 1; i < argc; i++) {
		result_t r = {.path = argv[i], .words = 0};
		/* A missing file is reported, not fatal. */
		FILE *f = fopen(r.path, "r");
		if (f == NULL || count(f, &r) != 0) {
			fprintf(stderr, "%s: failed\n", r.path);
			continue;
		}
		printf("%8lu %s\t%c\n", r.words, r.path, 'w');
		fclose(f);
	}
	return 0;
}
`

const visualCPP = `// A small cache, to be looked at.
#pragma once
#include <memory>
#include <unordered_map>

namespace app::cache {

template <typename K, typename V>
class LRU final {
public:
	explicit LRU(std::size_t cap) noexcept : cap_(cap) {}
	~LRU() = default;

	[[nodiscard]] std::shared_ptr<V> get(const K& key) const;
	void put(K key, V value);
	bool operator==(const LRU& o) const = delete;

private:
	std::size_t cap_;
	std::unordered_map<K, std::shared_ptr<V>> items_;
};

template <typename K, typename V>
std::shared_ptr<V> LRU<K, V>::get(const K& key) const {
	if (auto it = items_.find(key); it != items_.end()) {
		return it->second;
	}
	return nullptr;
}

} // namespace app::cache

int main() {
	using namespace app::cache;
	auto c = std::make_unique<LRU<std::string, int>>(16);
	c->put("one", 1);
	constexpr auto msg = R"(raw "string")";
	try {
		std::cout << msg << u8"\u00e9" << 1.5e3f << '\n';
	} catch (const std::exception& e) {
		throw;
	}
	return this == nullptr ? 0 : 1;
}
`

const visualCSharp = `// A repository, to be looked at.
#nullable enable
using System;
using System.Collections.Generic;
using System.Linq;

namespace App.Data;

[Serializable]
public sealed record Item(int Id, string Name);

public interface IRepo<T> where T : class
{
    Task<T?> FindAsync(int id);
}

/// <summary>Keeps the items in memory.</summary>
public class MemoryRepo : IRepo<Item>, IDisposable
{
    private readonly List<Item> items = new();
    public int Count { get; private set; }
    public event EventHandler? Changed;

    public MemoryRepo(IEnumerable<Item> seed) => items.AddRange(seed);

    public async Task<Item?> FindAsync(int id)
    {
        await Task.Delay(1_000);
        var found = from i in items where i.Id == id select i;
        return found.FirstOrDefault() is { } item ? item : null;
    }

    public void Log(Item item)
    {
        Console.WriteLine($"{item.Id,5}: {item.Name} \t{DateTime.Now:HH:mm}");
        Console.WriteLine(@"C:\data" + """raw "text" """ + 'x');
    }

    public void Dispose() { }

    enum State { Open = 0x1, Closed = 2 }
}
`

const visualJava = `// A word counter, to be looked at.
package app.words;

import java.io.IOException;
import java.nio.file.*;
import java.util.Map;
import java.util.stream.Collectors;

/** Counts the words of the files. */
@FunctionalInterface
interface Counter {
    long count(Path path) throws IOException;
}

public sealed class Report permits Report.Text {
    private static final int TOP = 10;
    protected final Map<String, Long> words;

    public Report(Map<String, Long> words) { this.words = words; }

    public static Report of(Path dir) throws IOException {
        try (var files = Files.walk(dir)) {
            var words = files.filter(Files::isRegularFile)
                .flatMap(p -> lines(p).stream())
                .collect(Collectors.groupingBy(w -> w, Collectors.counting()));
            return new Text(words);
        }
    }

    @Override
    public String toString() {
        return switch (words.size()) {
            case 0 -> "none";
            default -> String.format("%d words\t%s", words.size(), 'w');
        };
    }

    static final class Text extends Report {
        Text(Map<String, Long> words) { super(words); }
    }

    enum Order { ASC, DESC }
}
`

const visualKotlin = `// A word counter, to be looked at.
@file:JvmName("Words")
package app.words

import java.io.File
import kotlin.math.min

/** Counts the words of the files. */
fun interface Counter {
    fun count(file: File): Long
}

data class Report(val words: Map<String, Long>, var order: Order = Order.DESC) {
    private val total get() = words.values.sum()

    override fun toString(): String = when {
        words.isEmpty() -> "none"
        else -> "${words.size} words, $total in all\t${'w'}"
    }

    companion object {
        const val TOP = 10

        fun of(dir: File): Report? {
            if (!dir.isDirectory) return null
            val words = dir.walk()
                .filter { it.isFile }
                .flatMap { f -> f.readLines().asSequence() }
                .groupingBy { it }
                .eachCount()
                .mapValues { (_, n) -> n.toLong() }
            return Report(words)
        }
    }
}

enum class Order { ASC, DESC }

sealed interface Result<out T>
object Empty : Result<Nothing>

suspend inline fun <reified T> Any.cast(): T? = this as? T ?: run { null }

val sizes = listOf(1, 2L, 0xFFu, 1.5f, 0b101).take(min(3, Report.TOP))
`

const visualTypeScript = `// A word counter, to be looked at.
import { readFile } from "node:fs/promises";
import type { Stats } from "node:fs";
export * as path from "node:path";

/** Counts the words of the files. */
interface Counter {
  count(path: string): Promise<number>;
  readonly name?: string;
}

type Order = "asc" | "desc";
type Counts = Record<string, number> & { total: number };

enum Level { Low = 1, High = 0xff }

function sealed<T extends new (...args: any[]) => object>(ctor: T): T {
  return Object.freeze(ctor);
}

@sealed
export abstract class Report<T = string> implements Counter {
  static readonly TOP = 10;
  #cache = new Map<string, number>();

  constructor(protected readonly dir: string, private order: Order = "desc") {}

  abstract render(counts: Counts): T;

  async count(path: string): Promise<number> {
    const text = await readFile(path, { encoding: "utf8" });
    const words = text.split(/\s+/u).filter(Boolean);
    this.#cache.set(path, words.length);
    return words.length ?? 0;
  }

  get summary(): string {
    return ` + "`${this.#cache.size} files, top ${Report.TOP}\\n`" + `;
  }
}

export const isStats = (x: unknown): x is Stats => typeof x === "object" && x !== null;
let level: keyof typeof Level = "High";
const big = 1_000n as const satisfies bigint;
`

const visualTSX = `"use client";
// A component, to be looked at.
import { useState, type ReactNode } from "react";

type Props = { title: string; children?: ReactNode };

export default function Panel({ title, children }: Props) {
  const [open, setOpen] = useState<boolean>(false);
  return (
    <section className="panel" aria-expanded={open}>
      <Header title={title.toUpperCase()} onClick={() => setOpen(!open)} />
      {open && <div>{children}</div>}
      <p>Tom &amp; Jerry &#8212; {` + "`${title}!`" + `}</p>
      <></>
    </section>
  );
}
`

const visualJavaScript = `#!/usr/bin/env node
// A script, to be looked at.
"use strict";

const { join } = require("node:path");
const DEFAULT_DIR = process.env.DIR ?? ".";

/** Prints the files of a directory. */
async function* walk(dir = DEFAULT_DIR) {
  for await (const entry of await opendir(dir)) {
    if (entry.isDirectory()) yield* walk(join(dir, entry.name));
    else yield entry.name;
  }
}

class Printer extends EventTarget {
  #count = 0;
  static create() { return new Printer(); }
  print(name) {
    this.#count++;
    console.log(` + "`${this.#count}\\t${name}`" + `, /\.js$/i.test(name), 0x1f, 1e3);
  }
}

module.exports = { walk, Printer, render: () => <b>done</b> };
`

const visualRust = `#!/usr/bin/env rust-script
//! A word counter, to be looked at.
#![allow(dead_code)]

use std::collections::{BTreeMap, HashMap};
use std::{fs, io, path::Path};

const TOP: usize = 10;
static mut CALLS: u64 = 0;

/// Counts the words of the files.
pub trait Counter {
    fn count(&mut self, path: &Path) -> io::Result<usize>;
}

#[derive(Debug, Default, Clone)]
pub struct Report<'a> {
    pub dir: &'a str,
    words: HashMap<String, usize>,
}

#[derive(Debug, PartialEq, Eq)]
pub enum Order { Asc, Desc(u8) }

impl<'a> Counter for Report<'a> {
    fn count(&mut self, path: &Path) -> io::Result<usize> {
        let text = fs::read_to_string(path)?;
        for word in text.split_whitespace() {
            *self.words.entry(word.to_lowercase()).or_insert(0) += 1;
        }
        Ok(self.words.len())
    }
}

impl Report<'_> {
    pub fn top(&self, order: Order) -> Vec<(&str, usize)> {
        let sorted: BTreeMap<_, _> = self.words.iter().map(|(w, n)| (*n, w.as_str())).collect();
        let iter = sorted.into_iter().map(|(n, w)| (w, n));
        match order {
            Order::Asc => iter.take(TOP).collect(),
            Order::Desc(limit) if limit > 0 => iter.rev().take(limit as usize).collect(),
            Order::Desc(_) => Vec::new(),
        }
    }
}

macro_rules! report {
    ($dir:expr) => { Report { dir: $dir, ..Default::default() } };
}

fn main() -> Result<(), Box<dyn std::error::Error>> {
    let mut r = report!(".");
    unsafe { CALLS += 1 };
    let n = r.count(Path::new("README.md"))?;
    println!("{n} words\t{:?} {}", r.top(Order::Desc(3)), 'w');
    let bytes = b"raw\x00" as &[u8];
    assert_eq!(bytes.len(), 4, r"no \escapes");
    Ok(())
}
`

const visualTreeSitterQuery = `; A highlight query, to be looked at.

; Declarations

(function_declaration
  name: (identifier) @function)

(method_declaration
  receiver: (parameter_list
    (parameter_declaration
      type: [
        (type_identifier) @type
        (pointer_type (type_identifier) @type)
      ]))
  name: (field_identifier) @function)

; The first comment of a block, and the ones following it.
(block
  .
  (comment)+ @comment.doc
  (_)? @rest)

((identifier) @constant
  (#match? @constant "^[A-Z][A-Z\\d_]+$")
  (#not-eq? @constant "MAX"))

(call_expression
  function: (identifier) @function.builtin
  (#any-of? @function.builtin "len" "cap" "append")
  (#set! priority 105))

(composite_literal !type) @literal
(ERROR) @error
(MISSING ")") @missing

[
  "break"
  "continue"
] @keyword
`

const visualPython = `#!/usr/bin/env python3
"""A word counter, to be looked at."""
from __future__ import annotations

import os.path as osp
import sys
from collections import Counter
from dataclasses import dataclass, field
from typing import Iterator, TypeVar

T = TypeVar("T")
TOP_WORDS: int = 10
SEPARATORS = frozenset(" \t\n")


@dataclass(frozen=True)
class Report:
    """Counts of the words of a file."""

    path: str
    words: dict[str, int] = field(default_factory=dict)

    @property
    def total(self) -> int:
        return sum(self.words.values())

    def render(self, top: int | None = None) -> str:
        lines = [f"{self.path!r}: {self.total:,} words"]
        for word, n in sorted(self.words.items(), key=lambda kv: -kv[1])[:top]:
            lines.append(f"  {word:<20} {n:>{width}}  {{literal}}")
        return "\n".join(lines)


def split(line: str) -> Iterator[str]:
    word = []
    for ch in line:
        if ch not in SEPARATORS:
            word.append(ch)
        elif word:
            yield "".join(word)
            word.clear()
    if word:
        yield "".join(word)


async def count_words(path: os.PathLike, *, top=TOP_WORDS, **kw) -> Report:
    counter: Counter[str] = Counter()
    with open(path, encoding="utf-8") as f:
        for line in f:
            counter.update(w.lower() for w in split(line) if w is not None)
    match top:
        case 0 | None:
            pass
        case int(n) if n > 0:
            counter = Counter(dict(counter.most_common(n)))
    type Words = dict[str, int]
    return Report(osp.basename(path), dict(counter))


if __name__ == "__main__":
    try:
        print(asyncio.run(count_words(sys.argv[1])).render(), end="")
    except (OSError, IndexError) as e:
        print(e, file=sys.stderr)
        raise SystemExit(1) from None
`

const visualTOML = `# The package.
[package]
name = "che"
version = "0.1.0"
edition = 2021
"quoted key" = 'literal\n'
escaped = "tab\there"

[dependencies.serde]
features = ["derive"]
optional = true
inline = { path = "../x", ratio = 1.5e3 }

[[bin]]
built = 1979-05-27T07:32:00Z
`

const visualHCL = `# A server.
terraform {
  required_version = ">= 1.5"
}

variable "region" {
  type    = string
  default = null
}

resource "aws_instance" "web" {
  ami           = data.aws_ami.ubuntu.id
  count         = var.enabled ? 2 : 0
  tags = {
    Name = "web-${count.index}"
    Env  = upper(local.env)
  }
  user_data = <<-EOT
    %{ if var.debug ~}
    echo ${var.region}
    %{ endif ~}
  EOT
  ports = [for p in var.ports : p * 2 if p > 0]
}
`

const visualHTML = `<!DOCTYPE html>
<html lang="en">
<!-- The page. -->
<head><meta charset=utf-8><title>Tom &amp; Jerry</title></head>
<body class='main'>
  <p id="x" hidden>Hello<br/></p>
  <script>let x = 1;</script>
</body>
</html>
`

const visualCSS = `@import url("base.css");
/* Layout. */
:root { --gap: 4px; }
body > .card:hover, #main::before, a[href^="http"] {
  color: #ff0000 !important;
  margin: calc(var(--gap) * 2) 1.5em;
  font-family: "Fira Code", monospace;
}
@media (max-width: 600px) and (orientation: landscape) {
  .card { display: none; }
}
@keyframes spin { from { opacity: 0; } to { opacity: 1; } }
`

const visualXML = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE svg [
  <!ENTITY accent "#e91e63">
]>
<!-- A badge. -->
<svg xmlns="http://www.w3.org/2000/svg" width="120" height="20">
  <title>Tom &amp; Jerry</title>
  <rect width="120" height="20" rx="3" fill="&accent;"/>
  <text x="10" y="14">passing &#x2713;</text>
  <style><![CDATA[text { font: 11px sans-serif; }]]></style>
</svg>
`

const visualProto = `// The greeter service.
syntax = "proto3";

package demo.v1;

import "google/protobuf/timestamp.proto";

option go_package = "example.com/demo/v1;demov1";

message HelloRequest {
  string name = 1 [deprecated = true, json_name = "n\t"];
  repeated int64 ids = 2;
  map<string, google.protobuf.Timestamp> seen = 3;
  oneof kind {
    Status status = 4;
  }
  reserved 5 to 9, 100 to max;
}

enum Status {
  STATUS_UNSPECIFIED = 0;
  STATUS_OK = 1 [(custom.label) = "ok"];
}

service Greeter {
  rpc SayHello(HelloRequest) returns (stream HelloReply);
}
`

const visualMakefile = `# Build.
GO ?= go
BIN := che
SRCS = $(wildcard *.go) $(shell ls cmd)

.PHONY: all clean

all: $(BIN)

$(BIN): $(SRCS)
	@echo building $@ from $<
	-$(GO) build -o ${BIN} ./cmd/che

ifeq ($(OS),"Windows_NT")
include win.mk
endif

define HELP
usage
endef
`

const visualDockerfile = `# syntax=docker/dockerfile:1
# check=error=true

# The build stage.
ARG GO_VERSION=1.23
FROM --platform=$BUILDPLATFORM golang:${GO_VERSION} AS build
WORKDIR /src
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=bind,source=go.mod,target=go.mod \
    go mod download -x
COPY <<EOF /etc/app.conf
port=${PORT:-8080}
EOF
RUN <<-'SH' sh
	echo "$HOME"
	SH

FROM gcr.io/distroless/static AS final
LABEL org.opencontainers.image.source="https://example.com" version=1
ENV TZ=UTC \
    PATH="/app:$PATH"
COPY --from=build --chown=nonroot /out/app /app
EXPOSE 8080/tcp
USER nonroot
HEALTHCHECK --interval=30s CMD ["/app", "health"]
ENTRYPOINT ["/app"]
`

const visualCommonLisp = `;;;; A word counter, to be looked at.
(defpackage :words
  (:use :cl)
  (:export #:count-words #:report))
(in-package :words)

(defparameter *top* 10 "How many words to report.")
(defconstant +separators+ '(#\Space #\Tab #\Newline))

(defstruct report
  (path "" :type string)
  (words (make-hash-table :test #'equal)))

(defgeneric render (report stream)
  (:documentation "Writes the report."))

(defun split (line)
  "Splits LINE at the separators."
  (loop with start = 0
        for i from 0 to (length line)
        when (or (= i (length line)) (member (char line i) +separators+))
          collect (subseq line start i) into parts
          and do (setf start (1+ i))
        finally (return (remove "" parts :test #'string=))))

(defun count-words (path &key (top *top*))
  (let* ((report (make-report :path path))
         (table (report-words report)))
    (with-open-file (in path :direction :input)
      (loop for line = (read-line in nil)
            while line
            do (dolist (word (split line))
                 (incf (gethash (string-downcase word) table 0)))))
    (flet ((by-count (a b) (> (cdr a) (cdr b))))
      (subseq (sort (alexandria:hash-table-alist table) #'by-count)
              0 (min top (hash-table-count table))))))

(defmethod render ((r report) stream)
  (format stream "~&~A: ~D words~%" (report-path r) (hash-table-count (report-words r))))

#+sbcl (sb-ext:gc :full t)
#-(or sbcl ccl) (error "Unsupported implementation")
#| A block comment. |#
(handler-case (count-words "README.md")
  (file-error (e) (format *error-output* "~A~%" e) nil))
`

const visualSQL = `-- A schema, to be looked at.
CREATE TABLE IF NOT EXISTS app.users (
  id bigserial PRIMARY KEY,
  name varchar(64) NOT NULL DEFAULT 'it''s',
  created_at timestamptz DEFAULT now(),
  active boolean
);

/* A view over the users
   and their orders. */
CREATE VIEW active_users AS
SELECT u.id, count(o.id) AS orders, sum(o.total)::numeric(10, 2) total
FROM app.users u
LEFT JOIN orders o ON o.user_id = u.id
WHERE u.active = true AND u.name NOT LIKE E'test\_%' OR u.id IN (1, 2.5, -3)
GROUP BY u.id
HAVING count(*) > 0
ORDER BY orders DESC NULLS LAST
LIMIT 10;

create function add(a int, b int) returns int as $$
  select a + b
$$ language sql;

INSERT INTO app.users (id, name) VALUES ($1, 'x') RETURNING id;
UPDATE app.users SET name = CAST(id AS text) WHERE name IS NULL;
`

const visualGitMsg = `some/path: change title

Test commit message

Signed-off-by: chernetka@rmazur.io
Another-tag: something

P.S.

# Some comment 1
# Some comment 2
`

const visualGitRebase = `
p abcdef # pick a commit
edit ab123 # edit a commit
x go test ./... # verify
f another # continue
squash one more
# this should be it
something irrelevant
`
