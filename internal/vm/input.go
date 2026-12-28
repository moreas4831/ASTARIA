package vm

import (
	"bufio"
	"sync"
)

// The underlying reader can be a terminal or any blocking io.Reader. Share
// one in-flight logical line. Cancelling a waiter does not discard that line
// or start another read against the same bufio.Reader.
type inputState struct {
	mu      sync.Mutex
	pending *inputLine
}

type inputLine struct {
	done    chan struct{}
	value   any
	failure any
}

func (line *inputLine) read(in *bufio.Reader) {
	defer func() {
		line.failure = recover()
		close(line.done)
	}()
	line.value = readInput(in)
}

func (m *Machine) nextInput() any {
	if m.In == nil {
		return nil
	}
	state := m.input
	ctx := m.operationContext()
	for {
		state.mu.Lock()
		if ctx.Err() != nil {
			state.mu.Unlock()
			panic(interrupt{})
		}
		line := state.pending
		if line == nil {
			// In a single-threaded program no task can cancel this read.
			if m.serial.Load() == 0 {
				state.mu.Unlock()
				return readInput(m.In)
			}
			line = &inputLine{done: make(chan struct{})}
			state.pending = line
			go line.read(m.In)
		}
		state.mu.Unlock()
		select {
		case <-ctx.Done():
			panic(interrupt{})
		case <-line.done:
		}
		state.mu.Lock()
		if state.pending != line {
			state.mu.Unlock()
			continue
		}
		if ctx.Err() != nil {
			state.mu.Unlock()
			panic(interrupt{})
		}
		state.pending = nil
		state.mu.Unlock()
		if line.failure != nil {
			panic(line.failure)
		}
		return line.value
	}
}
