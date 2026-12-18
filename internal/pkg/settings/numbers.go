package settings

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"unsafe"

	"golang.org/x/exp/constraints"
)

// GetUint8 retrieves an Uint8 setting from the settings.
func (i *Instance) GetUint8(ctx context.Context, category, key Key, forceRefresh ...bool) (uint8, error) {
	v, err := i.getCached(ctx, category, key, forceRefresh...)
	if err != nil {
		return 0, err
	}
	return parseStrUint[uint8](v)
}

// GetUint16 retrieves an Uint16 setting from the settings.
func (i *Instance) GetUint16(ctx context.Context, category, key Key, forceRefresh ...bool) (uint16, error) {
	v, err := i.getCached(ctx, category, key, forceRefresh...)
	if err != nil {
		return 0, err
	}
	return parseStrUint[uint16](v)
}

// GetUint32 retrieves an Uint16 setting from the settings.
func (i *Instance) GetUint32(ctx context.Context, category, key Key, forceRefresh ...bool) (uint32, error) {
	v, err := i.getCached(ctx, category, key, forceRefresh...)
	if err != nil {
		return 0, err
	}
	return parseStrUint[uint32](v)
}

// GetUint64 retrieves an Uint64 setting from the settings.
func (i *Instance) GetUint64(ctx context.Context, category, key Key, forceRefresh ...bool) (uint64, error) {
	v, err := i.getCached(ctx, category, key, forceRefresh...)
	if err != nil {
		return 0, err
	}
	return parseStrUint[uint64](v)
}

// GetInt8 retrieves an Int8 setting from the settings.
func (i *Instance) GetInt8(ctx context.Context, category, key Key, forceRefresh ...bool) (int8, error) {
	v, err := i.getCached(ctx, category, key, forceRefresh...)
	if err != nil {
		return 0, err
	}
	return parseStrInt[int8](v)
}

// GetInt16 retrieves an Int16 setting from the settings.
func (i *Instance) GetInt16(ctx context.Context, category, key Key, forceRefresh ...bool) (int16, error) {
	v, err := i.getCached(ctx, category, key, forceRefresh...)
	if err != nil {
		return 0, err
	}
	return parseStrInt[int16](v)
}

// GetInt32 retrieves an Int16 setting from the settings.
func (i *Instance) GetInt32(ctx context.Context, category, key Key, forceRefresh ...bool) (int32, error) {
	v, err := i.getCached(ctx, category, key, forceRefresh...)
	if err != nil {
		return 0, err
	}
	return parseStrInt[int32](v)
}

// GetInt64 retrieves an Int64 setting from the settings.
func (i *Instance) GetInt64(ctx context.Context, category, key Key, forceRefresh ...bool) (int64, error) {
	v, err := i.getCached(ctx, category, key, forceRefresh...)
	if err != nil {
		return 0, err
	}
	return parseStrInt[int64](v)
}

// GetFloat32 retrieves an Float32 setting from the settings.
func (i *Instance) GetFloat32(ctx context.Context, category, key Key, forceRefresh ...bool) (float32, error) {
	v, err := i.getCached(ctx, category, key, forceRefresh...)
	if err != nil {
		return 0, err
	}
	return parseStrFloat[float32](v)
}

// GetFloat64 retrieves an Float64 setting from the settings.
func (i *Instance) GetFloat64(ctx context.Context, category, key Key, forceRefresh ...bool) (float64, error) {
	v, err := i.getCached(ctx, category, key, forceRefresh...)
	if err != nil {
		return 0, err
	}
	return parseStrFloat[float64](v)
}

func parseStrInt[T constraints.Signed](v string) (T, error) {
	var vv T
	size := unsafe.Sizeof(vv)
	vvv, err := strconv.ParseInt(v, 10, int(size)*8)
	if err != nil {
		return vv, fmt.Errorf("%q: invalid value: %w", v, err)
	}
	return T(vvv), nil
}

func parseStrUint[T constraints.Unsigned](v string) (T, error) {
	var vv T
	size := unsafe.Sizeof(vv)
	vvv, err := strconv.ParseUint(v, 10, int(size)*8)
	if err != nil {
		return vv, fmt.Errorf("%q: invalid value: %w", v, err)
	}
	return T(vvv), nil
}

func parseStrFloat[T constraints.Float](v string) (T, error) {
	var vv T
	size := unsafe.Sizeof(vv)
	vvv, err := strconv.ParseFloat(v, int(size)*8)
	if err != nil {
		return vv, fmt.Errorf("%q: invalid value: %w", v, err)
	}
	return T(vvv), nil
}

func parseInt(size int) func(v string) (any, error) {
	return func(v string) (any, error) {
		var res any
		var err error

		switch size {
		case 8:
			res, err = parseStrInt[int8](v)
		case 16:
			res, err = parseStrInt[int16](v)
		case 32:
			res, err = parseStrInt[int32](v)
		case 64:
			res, err = parseStrInt[int64](v)
		default:
			err = errors.New("unknown bit size")
		}

		return res, err
	}
}

func parseUint(size int) func(v string) (any, error) {
	return func(v string) (any, error) {
		var res any
		var err error

		switch size {
		case 8:
			res, err = parseStrUint[uint8](v)
		case 16:
			res, err = parseStrUint[uint16](v)
		case 32:
			res, err = parseStrUint[uint32](v)
		case 64:
			res, err = parseStrUint[uint64](v)
		default:
			err = errors.New("unknown bit size")
		}

		return res, err
	}
}

func parseFloat(size int) func(v string) (any, error) {
	return func(v string) (any, error) {
		var res any
		var err error

		switch size {
		case 32:
			res, err = parseStrFloat[float32](v)
		case 64:
			res, err = parseStrFloat[float64](v)
		default:
			err = errors.New("unknown bit size")
		}

		return res, err
	}
}
