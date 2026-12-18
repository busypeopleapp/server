package settings

import (
	"context"
	"fmt"
	"strconv"
	"time"
)

// GetTime retrieves a [time.Time] setting from the settings.
func (i *Instance) GetTime(ctx context.Context, category, key Key, forceRefresh ...bool) (time.Time, error) {
	str, err := i.getCached(ctx, category, key, forceRefresh...)
	if err != nil {
		return time.Time{}, err
	}
	unixMs, err := strconv.ParseInt(str, 10, 64)
	if err != nil {
		return time.Time{}, err
	}
	return time.UnixMilli(unixMs), nil
}

// GetDuration retrieves a [time.Duration] setting from the settings.
func (i *Instance) GetDuration(ctx context.Context, category, key Key, forceRefresh ...bool) (time.Duration, error) {
	v, err := i.getCached(ctx, category, key, forceRefresh...)
	if err != nil {
		return time.Duration(0), err
	}
	vv, err := parseStrInt[int64](v)
	if err != nil {
		return time.Duration(0), err
	}
	if vv < 0 {
		return time.Duration(0), fmt.Errorf("negative duration value: %d", vv)
	}
	return time.Duration(vv), nil
}

func parseTime(str string) (any, error) {
	unixMs, err := strconv.ParseInt(str, 10, 64)
	if err != nil {
		return nil, err
	}
	return time.UnixMilli(unixMs), nil
}

func parseDuration(str string) (any, error) {
	vv, err := parseStrInt[int64](str)
	if err != nil {
		return time.Duration(0), err
	}
	if vv < 0 {
		return time.Duration(0), fmt.Errorf("negative duration value: %d", vv)
	}
	return time.Duration(vv), nil
}
