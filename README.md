# subleq

A SUBLEQ one-instruction computer in Go, split into a pure CPU core and a VM around it.

```
core/   the instruction, nothing else: CPU{PC}, Step(Bus), Decode
vm/     memory, port-mapped devices, loader, Run(ctx), step limit, trace, dump
asm/    two-pass assembler (labels, ?, data, strings) + raw integer loader
cmd/subleq/   CLI
examples/     hello, echo, countdown
```

## Semantics

For words `a b c` at PC:

| case | effect |
|---|---|
| `a>=0, b>=0` | `mem[b] -= mem[a]`; if `mem[b] <= 0` jump to `c`, else `PC += 3` |
| `a<0` | `mem[b] = In(a)`; `PC += 3` |
| `b<0` | `Out(b, mem[a])`; `PC += 3` |
| PC < 0 | halt |

Port `-1` is the console (byte in/out, input returns `-1` on EOF), matching the classic
sqrun convention so existing `.sq` programs run. Port `-2` prints a decimal integer.

## Why the split

`core` depends only on a two-method interface:

```go
type Bus interface {
    Load(addr Word) (Word, error)
    Store(addr Word, v Word) error
}
type IOBus interface { Bus; In(port Word) (Word, error); Out(port, v Word) error }
```

It has no memory, no devices and no OS. On a fault it leaves the PC on the faulting
instruction and returns a `*core.Fault`. The VM owns everything else, so you can
swap in a different memory model (paged, mmapped, watched) or attach new devices
without touching the core:

```go
m := vm.New(vm.Config{MaxSteps: 1e6})
m.Attach(-5, myTimer)          // any type with In()/Out()
m.Load(words)
err := m.Run(ctx)
```

## Assembler

```
label:            define label
a b c             instruction
a b               c = ?   (next instruction)
a                 a a ?   (clear a)
. 1 x "hi\n" 'c'  data words
```

`?` is the next instruction's address (or the next word, in data). Expressions use `+`/`-`.
`#` starts a comment and `;` separates statements.

## CLI

```
go build ./cmd/subleq
./subleq run examples/hello.sqa
echo hi | ./subleq run examples/echo.sqa
./subleq run -trace -steps 500 examples/countdown.sqa
./subleq asm -o hello.sq examples/hello.sqa && ./subleq run hello.sq
./subleq run -stats -dump 0:48 examples/hello.sqa
```

```
./subleq gui            # debugger in the browser at http://127.0.0.1:8080
```

The GUI lets you edit or open a program, step through it or run it at a set speed, and watch the PC, the decoded instruction, the output and a live memory grid.

`.sq`/`.txt` files load as plain integer lists, and anything else is assembled (override with `-format`).
Flags go before the file name.

```
go test ./...
```
