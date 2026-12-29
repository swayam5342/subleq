# subleq

A SUBLEQ one-instruction computer in Go, split into a pure CPU core and a VM around it.

[Try it in your browser](https://swayam.li/demos/subleq), or read [how it works](https://blog.swayam.li/writing/subleq-computer/).

```
core/   the instruction, nothing else: CPU{PC}, Step(Bus), Decode
vm/     memory, port-mapped devices, loader, Run(ctx), step limit, trace, dump
asm/    two-pass assembler (labels, ?, data, strings) + raw integer loader
web/    browser debugger (used by `subleq gui` and the window)
cmd/subleq/          CLI
cmd/subleq-window/   desktop window: screen + keyboard ports
examples/     hello, echo, countdown (terminal); paddle, paint, rainbow, dodge (window)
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

## Window (screen + keyboard)

`subleq-window` runs a program in a desktop window with a 128x128, 16-colour screen, so SUBLEQ programs can be 2D games:

```
go build ./cmd/subleq-window
./subleq-window examples/paddle.sqa      # arrows or A/D move the paddle
./subleq-window examples/paint.sqa       # arrows/WASD draw, Space changes colour
./subleq-window examples/rainbow.sqa     # animated full-screen bands, ~93k instructions a frame
./subleq-window examples/dodge.sqa       # dodge falling blocks; shows a subroutine call
```

| port | dir | effect |
|---|---|---|
| `-3` | out | cursor x |
| `-4` | out | cursor y |
| `-5` | out | draw colour 0-15 at the cursor, then x++ |
| `-6` | out | clear the screen to a colour |
| `-6` | in  | end of frame: show it, wait for the next (60/s) |
| `-7` | in  | -1 left, +1 right, else 0 |
| `-8` | in  | -1 up, +1 down, else 0 |
| `-9` | in  | 1 while Space/Z is held |

Output on ports -1 and -2 goes to the terminal, and input on -1 reads as EOF. `-speed N` caps instructions per frame (default 200000), `-scale N` sets the window size.

The window also starts the browser debugger on the same CPU at http://127.0.0.1:8080 (`-http ADDR` to move it, `-http ""` to turn it off). It shows the PC, the instruction and its source line, memory and output live. **Pause** freezes the game, **Step** runs one instruction at a time (watch the window change), and **Load / Reset** puts edited code straight into the window.

`.sq`/`.txt` files load as plain integer lists, and anything else is assembled (override with `-format`).
Flags go before the file name.

```
go test ./...
```

## License

[MIT](LICENSE)
