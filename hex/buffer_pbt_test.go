package hex

import (
	"bytes"
	"fmt"
	"slices"
	"testing"

	"go.ymotongpoo.com/pbt"
)

// bufModel is what the test believes a Buffer holds: its bytes and, for
// Undo and Redo, the bytes before each step done and before each step
// undone.
type bufModel struct {
	offset  int64
	data    []byte
	initial []byte
	history [][]byte // the bytes before each step, the last on top
	future  [][]byte // the bytes before each step undone, the last on top
}

func (m bufModel) String() string {
	return fmt.Sprintf("offset=0x%x data=% x history=%d future=%d", m.offset, m.data, len(m.history), len(m.future))
}

// edited is m after a step that leaves data (nothing to undo when step is
// false).
func (m bufModel) edited(data []byte, step bool) bufModel {
	if !step {
		return m
	}
	m.history = append(slices.Clip(m.history), m.data)
	m.future = nil
	m.data = data
	return m
}

func (m bufModel) undone() (bufModel, int) {
	if len(m.history) == 0 {
		return m, 0
	}
	last := len(m.history) - 1
	m.future = append(slices.Clip(m.future), m.data)
	m.data, m.history = m.history[last], m.history[:last]
	return m, len(m.history)
}

func (m bufModel) redone() (bufModel, int) {
	if len(m.future) == 0 {
		return m, 0
	}
	last := len(m.future) - 1
	m.history = append(slices.Clip(m.history), m.data)
	m.data, m.future = m.future[last], m.future[:last]
	return m, len(m.future)
}

// in says whether addr is an address of the buffer (or its end).
func (m bufModel) in(addr int64, end bool) bool {
	i := addr - m.offset
	return i >= 0 && (i < int64(len(m.data)) || end && i == int64(len(m.data)))
}

// substituted is data with each pattern (-1: any byte) from addr, before
// addr+n, replaced with repl: the matches that do not overlap, from the
// left, in the bytes before the substitution.
func substituted(data []byte, offset, addr int64, n int, pattern []int, repl []byte) ([]byte, int) {
	if len(pattern) == 0 {
		return data, 0
	}
	from, to := max(addr-offset, 0), min(addr-offset+int64(n), int64(len(data)))
	var out []byte
	count, last := 0, int64(0)
	for i := from; i+int64(len(pattern)) <= to; {
		if matchAt(data, i, pattern) {
			out = append(append(out, data[last:i]...), repl...)
			i += int64(len(pattern))
			last = i
			count++
			continue
		}
		i++
	}
	if count == 0 {
		return data, 0
	}
	return append(out, data[last:]...), count
}

func matchAt(data []byte, i int64, pattern []int) bool {
	for k, p := range pattern {
		if p >= 0 && data[i+int64(k)] != byte(p) {
			return false
		}
	}
	return true
}

// bufState is what a command saw of the buffer after it ran.
type bufState struct {
	ret      any
	err      error
	data     []byte
	changed  map[int64]bool
	modified bool
}

func stateOf(b *Buffer, ret any, err error) bufState {
	return bufState{ret: ret, err: err, data: b.Bytes(b.Offset(), b.Size()), changed: b.Changed(), modified: b.Modified()}
}

// check compares what the buffer holds with want, and its changed
// addresses with its range.
func (s bufState) check(want bufModel) error {
	if !bytes.Equal(s.data, want.data) {
		return fmt.Errorf("bytes % x, want % x", s.data, want.data)
	}
	if s.modified != (len(want.history) > 0) {
		return fmt.Errorf("modified %v with %d steps to undo", s.modified, len(want.history))
	}
	for a := range s.changed {
		if !want.in(a, false) {
			return fmt.Errorf("changed 0x%x is out of the buffer (0x%x, %d bytes): %v", a, want.offset, len(want.data), s.changed)
		}
	}
	return nil
}

// The edits of a Buffer, Undo and Redo against a model of its bytes and of
// the steps to undo and to redo. After each command the bytes are those of
// the model and the addresses changed are in the buffer; undoing all
// gives the bytes it started with, and Redo after Undo the bytes before
// the Undo. Open and Write (files) are not in it: the buffer starts with
// bytes set in it.
func TestPBTBuffer(t *testing.T) {
	pbt.Check(t, func(t *pbt.T) {
		// A few bytes, for the patterns to match.
		byteGen := pbt.SampledFrom([]byte{0x00, 0x41, 0xff})
		offset := pbt.SampledFrom([]int64{0, 1, 0x100}).Draw(t, "offset")
		initial := pbt.SliceOfN(byteGen, 0, 8).Draw(t, "initial")

		b := NewBuffer()
		b.offset, b.data, b.origSize = offset, slices.Clone(initial), len(initial)

		var m bufModel
		init := func() { m = bufModel{offset: offset, data: initial, initial: initial} }

		// addrGen is an address of the buffer (or its end), or one just
		// out of it.
		addrGen := func() pbt.Gen[int64] {
			return pbt.Frequency(
				pbt.W(9, pbt.Int64Range(m.offset, m.offset+int64(len(m.data)))),
				pbt.W(1, pbt.SampledFrom([]int64{m.offset - 1, m.offset + int64(len(m.data)) + 1})),
			)
		}
		dataGen := pbt.SliceOfN(byteGen, 0, 4)

		// edit is a command whose result is checked against next(m).
		edit := func(name string, args []any, run func() bufState, next func(bufModel) (bufModel, any, bool)) pbt.Command {
			return pbt.Command{
				Name: name, Args: args,
				Run: func(pbt.Env) any { return run() },
				Next: func(pbt.Var) {
					m, _, _ = next(m)
				},
				Post: func(_ pbt.Env, got any) error {
					s := got.(bufState)
					want, ret, ok := next(m)
					if ok != (s.err == nil) {
						return fmt.Errorf("error %v, want an error: %v", s.err, !ok)
					}
					if ret != nil && s.ret != nil && fmt.Sprint(s.ret) != fmt.Sprint(ret) {
						return fmt.Errorf("returned %v, want %v", s.ret, ret)
					}
					return s.check(want)
				},
			}
		}

		insert := func() pbt.CommandGen {
			return pbt.Bind(addrGen(), func(addr int64) pbt.Gen[pbt.Command] {
				return pbt.Map(dataGen, func(data []byte) pbt.Command {
					return edit("Insert", []any{addr, data},
						func() bufState { return stateOf(b, nil, b.Insert(addr, data)) },
						func(m bufModel) (bufModel, any, bool) {
							if !m.in(addr, true) {
								return m, nil, false
							}
							i := addr - m.offset
							return m.edited(slices.Concat(m.data[:i], data, m.data[i:]), len(data) > 0), nil, true
						})
				})
			})
		}
		change := func() pbt.CommandGen {
			return pbt.Bind(addrGen(), func(addr int64) pbt.Gen[pbt.Command] {
				return pbt.Map(dataGen, func(data []byte) pbt.Command {
					return edit("Change", []any{addr, data},
						func() bufState { return stateOf(b, nil, b.Change(addr, data)) },
						func(m bufModel) (bufModel, any, bool) {
							if !m.in(addr, true) {
								return m, nil, false
							}
							// Past the end, the buffer grows.
							i := int(addr - m.offset)
							out := slices.Clone(m.data)
							if end := i + len(data); end > len(out) {
								out = append(out, make([]byte, end-len(out))...)
							}
							copy(out[i:], data)
							return m.edited(out, len(data) > 0), nil, true
						})
				})
			})
		}
		remove := func() pbt.CommandGen {
			return pbt.Bind(addrGen(), func(addr int64) pbt.Gen[pbt.Command] {
				return pbt.Map(pbt.IntRange(-1, len(m.data)+1), func(n int) pbt.Command {
					return edit("Remove", []any{addr, n},
						func() bufState {
							old, err := b.Remove(addr, n)
							return stateOf(b, fmt.Sprintf("% x", old), err)
						},
						func(m bufModel) (bufModel, any, bool) {
							i := int(addr - m.offset)
							if !m.in(addr, false) || n < 0 || i+n > len(m.data) {
								return m, nil, false
							}
							// Nothing removed is no step, as an
							// empty Insert or Change.
							old := m.data[i : i+n]
							return m.edited(slices.Concat(m.data[:i], m.data[i+n:]), n > 0), fmt.Sprintf("% x", old), true
						})
				})
			})
		}
		patternGen := pbt.SliceOfN(pbt.SampledFrom([]int{-1, 0x00, 0x41, 0xff}), 1, 3)
		substitute := func() pbt.CommandGen {
			return pbt.Bind(addrGen(), func(addr int64) pbt.Gen[pbt.Command] {
				return pbt.Bind(pbt.IntRange(-1, len(m.data)+2), func(n int) pbt.Gen[pbt.Command] {
					return pbt.Bind(patternGen, func(pattern []int) pbt.Gen[pbt.Command] {
						return pbt.Map(dataGen, func(repl []byte) pbt.Command {
							return edit("Substitute", []any{addr, n, pattern, repl},
								func() bufState { return stateOf(b, b.Substitute(addr, n, pattern, repl), nil) },
								func(m bufModel) (bufModel, any, bool) {
									out, count := substituted(m.data, m.offset, addr, n, pattern, repl)
									return m.edited(out, count > 0), count, true
								})
						})
					})
				})
			})
		}
		undo := pbt.Just(edit("Undo", nil,
			func() bufState { return stateOf(b, b.Undo(), nil) },
			func(m bufModel) (bufModel, any, bool) {
				m, left := m.undone()
				return m, left, true
			}))
		redo := pbt.Just(edit("Redo", nil,
			func() bufState { return stateOf(b, b.Redo(), nil) },
			func(m bufModel) (bufModel, any, bool) {
				m, left := m.redone()
				return m, left, true
			}))
		// undoAll undoes until nothing is left: the bytes it started with.
		undoAll := pbt.Just(edit("UndoAll", nil,
			func() bufState {
				for b.Undo() > 0 {
				}
				return stateOf(b, nil, nil)
			},
			func(m bufModel) (bufModel, any, bool) {
				for len(m.history) > 0 {
					m, _ = m.undone()
				}
				if !bytes.Equal(m.data, m.initial) {
					panic("the model does not undo to its start")
				}
				return m, nil, true
			}))
		// undoRedo is Redo just after Undo: the bytes before the Undo.
		undoRedo := pbt.Just(pbt.Command{
			Name: "UndoRedo",
			Pre:  func() bool { return len(m.history) > 0 },
			Run: func(pbt.Env) any {
				b.Undo()
				b.Redo()
				return stateOf(b, nil, nil)
			},
			Next: func(pbt.Var) {
				m, _ = m.undone()
				m, _ = m.redone()
			},
			Post: func(_ pbt.Env, got any) error {
				s := got.(bufState)
				if !bytes.Equal(s.data, m.data) {
					return fmt.Errorf("bytes % x after Undo and Redo, % x before", s.data, m.data)
				}
				return s.check(m)
			},
		})

		commands := func() pbt.CommandGen {
			alts := []pbt.Weighted[pbt.Command]{
				pbt.W(3, insert()),
				pbt.W(3, change()),
				pbt.W(3, remove()),
				pbt.W(3, substitute()),
				pbt.W(2, undo),
				pbt.W(2, redo),
				pbt.W(1, undoAll),
			}
			if len(m.history) > 0 {
				alts = append(alts, pbt.W(1, undoRedo))
			}
			return pbt.Frequency(alts...)
		}
		prog := pbt.Commands(init, commands, pbt.Length(1, 40), pbt.ModelState(func() any { return m.String() })).Draw(t, "cmds")
		prog.RunSequential(t)
	})
}
