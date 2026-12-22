// SPDX-License-Identifier: MPL-2.0

package engine

import (
	"errors"
	"fmt"
	"runtime"
)

// LimitError is returned when an input exceeds one of the limits.
type LimitError struct {
	// Limit is the name of the field of Limits.
	Limit string
	Max   int64
	Path  string
}

func (e *LimitError) Error() string {
	msg := fmt.Sprintf("input exceeds %s (%d)", e.Limit, e.Max)
	if e.Path != "" {
		msg += " at " + e.Path
	}
	return msg
}

// NodeError is an error of a node of the input. Path is where it is, e.g.
// "div > p[1] > img".
type NodeError struct {
	Path string
	Err  error
}

func (e *NodeError) Error() string { return e.Path + ": " + e.Err.Error() }
func (e *NodeError) Unwrap() error { return e.Err }

// InternalError is a bug of this package that an input triggered.
type InternalError struct {
	Err   error
	Stack string
}

func (e *InternalError) Error() string { return e.Err.Error() }
func (e *InternalError) Unwrap() error { return e.Err }

// addErrorPath is deferred by functions that process an element, to add its
// path to what they throw, unless an inner element did.
func addErrorPath(el *Element) {
	r := recover()
	if r == nil {
		return
	}
	switch v := r.(type) {
	case *NodeError, *abortError:
		panic(v)
	case runtime.Error:
		stack := make([]byte, 8<<10)
		stack = stack[:runtime.Stack(stack, false)]
		panic(&NodeError{Path: el.Path, Err: &InternalError{Err: fmt.Errorf("internal error: %w", v), Stack: string(stack)}})
	case error:
		if el.Path == "" {
			panic(v)
		}
		panic(&NodeError{Path: el.Path, Err: v})
	default:
		panic(r)
	}
}

// boundary recovers what a render threw as its error.
// FatalError ends the render when Fetch returns it, instead of leaving the
// image out.
type FatalError struct{ Err error }

func (e *FatalError) Error() string { return e.Err.Error() }

func (e *FatalError) Unwrap() error { return e.Err }

func boundary(err *error) {
	r := recover()
	if r == nil {
		return
	}
	if v, ok := r.(runtime.Error); ok {
		stack := make([]byte, 8<<10)
		stack = stack[:runtime.Stack(stack, false)]
		*err = &InternalError{Err: fmt.Errorf("internal error: %w", v), Stack: string(stack)}
		return
	}
	e := recoverError(r)
	var a *abortError
	if errors.As(e, &a) {
		e = a.err
	}
	*err = e
}
