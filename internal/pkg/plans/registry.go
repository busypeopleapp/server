package plans

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sync"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/settings"
)

// Feature is something a plan includes or not, gating workspace settings
// (e.g. `calendars` gates `calendars.enabled`).
type Feature string

// LimitKey names a limit a plan sets on workspace settings (e.g.
// `group_members` caps `chats.group.max_members`).
type LimitKey string

// LimitCallParticipants is the plan's most people in a call: its
// `call_participants` column, read as a limit on settings too.
const LimitCallParticipants LimitKey = "call_participants"

var (
	// ErrInvalidRegistration is returned when registering an invalid or
	// duplicate feature or limit.
	ErrInvalidRegistration = errors.New("invalid plan feature or limit registration")
	// ErrUnknownFeature is returned for a feature no package registered.
	ErrUnknownFeature = errors.New("unknown plan feature")
	// ErrUnknownLimit is returned for a limit no package registered, or
	// one set another way (call_participants is its own field).
	ErrUnknownLimit = errors.New("unknown plan limit")
)

// FeatureInfo describes a feature. Title and Description are registered
// with `i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "...")` (and
// `SETTING_DESCRIPTION_CONTEXT`), so they are extracted for translation.
type FeatureInfo struct {
	Key         Feature
	Title       string
	Description string
}

// LimitInfo describes a limit on settings, translated like [FeatureInfo].
type LimitInfo struct {
	Key         LimitKey
	Title       string
	Description string
	// column tells the limit is a column of the plan (call_participants),
	// not one of its limits rows.
	column bool
}

var (
	keyPattern  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	registryMtx sync.RWMutex
	features    []FeatureInfo
	limits      []LimitInfo
)

// RegisterFeature declares features, typically from the `init()` of the
// package they gate.
func RegisterFeature(infos ...FeatureInfo) error {
	registryMtx.Lock()
	defer registryMtx.Unlock()
	for _, f := range infos {
		if !keyPattern.MatchString(string(f.Key)) || f.Title == "" ||
			slices.ContainsFunc(features, func(o FeatureInfo) bool { return o.Key == f.Key }) {
			return fmt.Errorf("%w: feature %q", ErrInvalidRegistration, f.Key)
		}
		features = append(features, f)
	}
	return nil
}

// RegisterLimit declares limits on settings, typically from the `init()`
// of the package whose settings they cap.
func RegisterLimit(infos ...LimitInfo) error {
	registryMtx.Lock()
	defer registryMtx.Unlock()
	for _, l := range infos {
		if !keyPattern.MatchString(string(l.Key)) || l.Title == "" ||
			slices.ContainsFunc(limits, func(o LimitInfo) bool { return o.Key == l.Key }) {
			return fmt.Errorf("%w: limit %q", ErrInvalidRegistration, l.Key)
		}
		limits = append(limits, l)
	}
	return nil
}

// Features lists the registered features, in registration order.
func Features() []FeatureInfo {
	registryMtx.RLock()
	defer registryMtx.RUnlock()
	return slices.Clone(features)
}

// Limits lists the registered limits on settings, in registration order,
// but call_participants, a field of plans of its own.
func Limits() []LimitInfo {
	registryMtx.RLock()
	defer registryMtx.RUnlock()
	return slices.DeleteFunc(slices.Clone(limits), func(l LimitInfo) bool { return l.column })
}

// KnownFeature tells whether a feature is registered.
func KnownFeature(f Feature) bool {
	registryMtx.RLock()
	defer registryMtx.RUnlock()
	return slices.ContainsFunc(features, func(o FeatureInfo) bool { return o.Key == f })
}

// KnownLimit tells whether a limit is registered (call_participants
// included).
func KnownLimit(k LimitKey) bool {
	registryMtx.RLock()
	defer registryMtx.RUnlock()
	return slices.ContainsFunc(limits, func(o LimitInfo) bool { return o.Key == k })
}

// checkContents checks the features and the limits rows given to a plan.
func checkContents(fs []Feature, ls map[LimitKey]int64) error {
	for _, f := range fs {
		if !KnownFeature(f) {
			return fmt.Errorf("%w: %s", ErrUnknownFeature, f)
		}
	}
	for k, v := range ls {
		if !KnownLimit(k) || k == LimitCallParticipants || v < 0 {
			return fmt.Errorf("%w: %s", ErrUnknownLimit, k)
		}
	}
	return nil
}

func init() {
	if err := RegisterLimit(LimitInfo{
		Key:    LimitCallParticipants,
		Title:  i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Call size"),
		column: true,
	}); err != nil {
		panic(err)
	}
}
