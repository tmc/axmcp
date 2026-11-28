package appstate

import (
	"context"
	"runtime"
	"unsafe"

	"github.com/tmc/apple/corefoundation"
)

// The request limit bounds our temporary containers; it is not an OS limit.
const contextHierarchyAttributeLimit = 16384

type contextHierarchyRequest struct {
	root                 uintptr
	ordinary, structural []uintptr
	maxArrayCount        int
}

// contextHierarchyOutput owns the copied dictionary. Its members remain borrowed
// until close; a future capture lease must explicitly transfer this ownership.
type contextHierarchyOutput struct {
	root      uintptr
	status    int32
	functions *contextHierarchyFunctions
}

func (o *contextHierarchyOutput) close() {
	if o != nil && o.root != 0 {
		o.functions.release(o.root)
		o.root = 0
	}
}

// copy consumes one synchronous native-call allowance supplied by the caller.
// It never resets the caller's deadline or messaging timeout.
func (f *contextHierarchyFunctions) copy(ctx context.Context, r contextHierarchyRequest) (out *contextHierarchyOutput, err error) {
	defer func() {
		if e := ctx.Err(); e != nil {
			if out != nil {
				out.close()
			}
			out, err = nil, e
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r.root == 0 || r.maxArrayCount < 0 {
		return nil, ErrContextTreeUnavailable
	}
	if len(r.ordinary) > contextHierarchyAttributeLimit || len(r.structural) > contextHierarchyAttributeLimit {
		return nil, ErrCaptureResourceLimit
	}
	stringType := f.stringType()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for _, array := range [][]uintptr{r.ordinary, r.structural} {
		for _, value := range array {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if value == 0 {
				return nil, ErrContextTreeUnavailable
			}
			kind := f.typeID(value)
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if kind != stringType {
				return nil, ErrContextTreeUnavailable
			}
		}
	}
	var owned []uintptr
	defer func() {
		for i := len(owned) - 1; i >= 0; i-- {
			f.release(owned[i])
		}
	}()
	own := func(v uintptr) error {
		if v != 0 {
			owned = append(owned, v)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if v == 0 {
			return ErrCaptureResourceLimit
		}
		return nil
	}
	ordinary := f.arrayCreate(0, unsafe.SliceData(r.ordinary), len(r.ordinary), f.arrayCallbacks)
	runtime.KeepAlive(r.ordinary)
	if err := own(ordinary); err != nil {
		return nil, err
	}
	structural := f.arrayCreate(0, unsafe.SliceData(r.structural), len(r.structural), f.arrayCallbacks)
	runtime.KeepAlive(r.structural)
	if err := own(structural); err != nil {
		return nil, err
	}
	maximum := int64(r.maxArrayCount)
	number := f.numberCreate(0, int(corefoundation.KCFNumberSInt64Type), &maximum)
	runtime.KeepAlive(&maximum)
	if err := own(number); err != nil {
		return nil, err
	}
	values := []uintptr{ordinary, structural, f.trueValue, number}
	options := f.dictionaryCreate(0, &f.keys[0], unsafe.SliceData(values), len(values), f.keyCallbacks, f.valueCallbacks)
	runtime.KeepAlive(values)
	runtime.KeepAlive(f)
	if err := own(options); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var result uintptr
	status := f.copyHierarchy(r.root, ordinary, options, &result)
	runtime.KeepAlive(&result)
	runtime.KeepAlive(r)
	out = &contextHierarchyOutput{root: result, status: status, functions: f}
	// Arm copied-output cleanup before observing cancellation or decoding type.
	defer func() {
		if err != nil && out != nil {
			out.close()
			out = nil
		}
	}()
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if result == 0 {
		return out, nil
	}
	kind := f.typeID(result)
	if err := ctx.Err(); err != nil {
		return out, err
	}
	dictionaryType := f.dictionaryType()
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if kind != dictionaryType {
		return out, ErrContextTreeUnavailable
	}
	return out, nil
}
