// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package enginetest

import "context"

// Call is one call of the port, by its name. Close is none: it asks nothing.
type Call string

const (
	Everything     Call = "Everything" // all the others
	Facts          Call = "Facts"
	Self           Call = "Self"
	Digest         Call = "Digest"
	Image          Call = "Image"
	Pull           Call = "Pull"
	Images         Call = "Images"
	RemoveImage    Call = "RemoveImage"
	Uplink         Call = "Uplink"
	OpenJobNetwork Call = "OpenJobNetwork"
	Ranges         Call = "Ranges"
	Changes        Call = "Changes"
	Create         Call = "Create"
	Copy           Call = "Copy"
	Start          Call = "Start"
	Input          Call = "Input"
	Output         Call = "Output"
	State          Call = "State"
	Wait           Call = "Wait"
	Stop           Call = "Stop"
	Run            Call = "Run"
	MakeVolume     Call = "MakeVolume"
	Owned          Call = "Owned"
	Remove         Call = "Remove"
)

// Calls is how many times something was asked, whatever was answered.
func (e *Engine) Calls(call Call) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.calls[call]
}

// ask counts a call and does what it asks, or what its fault says. The context
// that it gives ends also when the engine goes away.
func ask[T any](ctx context.Context, e *Engine, call Call, do func(ctx context.Context) (T, error)) (T, error) {
	var nothing T
	if ctx.Err() != nil {
		return nothing, context.Cause(ctx)
	}
	e.mu.Lock()
	e.calls[call]++
	e.calls[Everything]++
	here, fault := e.here, e.faultOf(call)
	e.mu.Unlock()
	if here.Err() != nil {
		return nothing, context.Cause(here)
	}
	ctx, end := context.WithCancelCause(ctx)
	defer end(nil)
	defer context.AfterFunc(here, func() { end(context.Cause(here)) })()
	if fault == nil {
		return do(ctx)
	}
	return play(ctx, end, call, *fault, do)
}

// on is ask for a call to one container, which nothing else changes meanwhile.
func on[T any](ctx context.Context, e *Engine, call Call, id string, do func(c *container) (T, error)) (T, error) {
	return ask(ctx, e, call, func(context.Context) (T, error) {
		e.mu.Lock()
		defer e.mu.Unlock()
		c, err := e.containerOf(id)
		if err != nil {
			var nothing T
			return nothing, err
		}
		return do(c)
	})
}

// none is the answer of a call that has only its error.
type none struct{}
