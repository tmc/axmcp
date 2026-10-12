package appstate

import (
	"context"
	"math"
	"unsafe"

	"github.com/tmc/apple/corefoundation"
)

type contextOptionalUnsigned struct {
	value   uint64
	present bool
	status  scalarObservationStatus
}

// unsigned converts the original borrowed ordinary CF object. The caller keeps
// the object alive; rejected ordinary casts differ from unavailable provenance.
func (f *contextUnsignedFunctions) unsigned(ctx context.Context, value uintptr) (result contextOptionalUnsigned, err error) {
	defer func() {
		if e := ctx.Err(); e != nil {
			result, err = contextOptionalUnsigned{}, e
		}
	}()
	result.status = scalarUnavailable
	if err := ctx.Err(); err != nil {
		return contextOptionalUnsigned{}, err
	}
	if value == 0 {
		return result, nil
	}
	kind := f.scalar.typeID(value)
	if err := ctx.Err(); err != nil {
		return contextOptionalUnsigned{}, err
	}
	btype := f.scalar.booleanType()
	if err := ctx.Err(); err != nil {
		return contextOptionalUnsigned{}, err
	}
	if kind == btype {
		b := f.scalar.booleanValue(value)
		if err := ctx.Err(); err != nil {
			return contextOptionalUnsigned{}, err
		}
		result = contextOptionalUnsigned{present: true, status: scalarObserved}
		if b {
			result.value = 1
		}
		return result, nil
	}
	ntype := f.scalar.numberType()
	if err := ctx.Err(); err != nil {
		return contextOptionalUnsigned{}, err
	}
	if kind != ntype {
		for _, getType := range []func() uintptr{f.scalar.stringType, f.scalar.dateType, f.scalar.urlType, f.scalar.dataType} {
			t := getType()
			if err := ctx.Err(); err != nil {
				return contextOptionalUnsigned{}, err
			}
			if kind == t {
				return contextOptionalUnsigned{status: scalarObserved}, nil
			}
		}
		return result, nil
	}
	ordinary, err := f.scalar.ordinaryNumber(ctx, value)
	if err != nil {
		return contextOptionalUnsigned{}, err
	}
	if !ordinary {
		return result, nil
	}
	isFloat := f.scalar.numberFloat(value)
	if err := ctx.Err(); err != nil {
		return contextOptionalUnsigned{}, err
	}
	if isFloat {
		var d float64
		ok := f.scalar.numberDouble(value, int(corefoundation.KCFNumberFloat64Type), &d)
		if err := ctx.Err(); err != nil {
			return contextOptionalUnsigned{}, err
		}
		result.status = scalarObserved
		if ok && !math.IsNaN(d) && !math.IsInf(d, 0) && d >= 0 && d < 0x1p64 && math.Trunc(d) == d {
			result.value, result.present = uint64(d), true
		}
		return result, nil
	}
	var n int64
	ok := f.scalar.numberInteger(value, int(corefoundation.KCFNumberSInt64Type), &n)
	if err := ctx.Err(); err != nil {
		return contextOptionalUnsigned{}, err
	}
	if !ok {
		return contextOptionalUnsigned{status: scalarObserved}, nil
	}
	p := f.bytes(value, f.objCType)
	if err := ctx.Err(); err != nil {
		return contextOptionalUnsigned{}, err
	}
	if p == nil {
		return result, nil
	}
	encoding := unsafe.Slice(p, 2)
	if encoding[1] != 0 {
		return result, nil
	}
	switch encoding[0] {
	case 'c', 's', 'i', 'l', 'q':
		result.status = scalarObserved
		if n >= 0 {
			result.value, result.present = uint64(n), true
		}
	case 'C', 'S', 'I', 'L', 'Q':
		result = contextOptionalUnsigned{value: uint64(n), present: true, status: scalarObserved}
	}
	return result, nil
}
