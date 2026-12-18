package workspacesettings

import (
	"errors"
	"fmt"
	"strconv"
	"sync"

	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
)

// Key identifies a workspace setting, e.g. `chats.group.max_members`.
type Key string

// Kind is the value type of a workspace setting.
type Kind string

const (
	// KindInt is an integer setting, bounded by a minimum and an instance cap.
	KindInt Kind = "int"
	// KindBool is a boolean setting.
	KindBool Kind = "bool"
	// KindString is a text setting, checked by its `Normalize`.
	KindString Kind = "string"
)

// FormatDomains is the [RegisterParams.Format] of a string setting holding
// domains separated by commas.
const FormatDomains = "domains"

// ErrInvalidRegistration is returned when registering an invalid setting.
var ErrInvalidRegistration = errors.New("invalid workspace setting registration")

// RegisterParams declares a workspace setting.
//
// `Default` is an int64 (a [KindInt] setting), a bool (a [KindBool] one)
// or a string (a [KindString] one, which needs `Normalize`).
// An int setting must name the instance setting that caps it
// (`CapCategory`, `CapKey`, an int64 setting of the [settings] package):
// workspaces cannot go above it, and values above a lowered cap are read
// as the cap. A bool setting may name an instance bool setting that caps
// it the same way: while the instance's is off, the workspace's reads as
// off (its stored value is kept) and cannot be turned on. `Title` and
// `Description` are registered with
// `i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "...")` (and
// `SETTING_DESCRIPTION_CONTEXT`) so they get extracted for translation.
type RegisterParams struct {
	Key     Key
	Default any
	Min     int64
	// Max is a fixed maximum of an int setting, for one without an
	// instance cap (CapCategory, CapKey); with both, the lower applies.
	Max int64
	// Step, when set, makes an int setting's values multiples of it.
	Step int64
	// CapCategory and CapKey name the instance setting capping an int
	// setting (an int64) or a bool one (a bool).
	CapCategory settings.Key
	CapKey      settings.Key
	Title       string
	Description string
	// Normalize checks a string setting's value and returns it in its
	// stored form; false refuses it.
	Normalize func(string) (string, bool)
	// Format tells clients how to edit a string setting's value
	// ([FormatDomains]); empty for plain text.
	Format string
	// Feature is the plan feature a bool setting needs (registered with
	// plans.RegisterFeature): when the workspace's plan does not include
	// it, the setting reads as false and cannot be turned on.
	Feature plans.Feature
	// PlanLimit is the plan limit capping an int setting (registered with
	// plans.RegisterLimit): it reads as at most the plan's value, and
	// cannot be set above it.
	PlanLimit plans.LimitKey
}

type spec struct {
	RegisterParams

	kind Kind
}

var (
	registry    = make(map[Key]*spec)
	registered  []Key
	registryMtx sync.RWMutex
)

// Register declares workspace settings, typically from an `init()`. The
// category of each (see [CategoryOf]) must be registered first.
func Register(params ...RegisterParams) error {
	registryMtx.Lock()
	defer registryMtx.Unlock()

	for _, p := range params {
		s, err := newSpec(p)
		if err != nil {
			return err
		}
		if !knownCategory(CategoryOf(p.Key)) {
			return fmt.Errorf("%w: %s: its category %q is not registered", ErrInvalidRegistration, p.Key,
				CategoryOf(p.Key))
		}
		if _, exists := registry[p.Key]; exists {
			return fmt.Errorf("%w: %s already registered", ErrInvalidRegistration, p.Key)
		}
		registry[p.Key] = s
		registered = append(registered, p.Key)
	}
	return nil
}

func newSpec(p RegisterParams) (*spec, error) {
	if p.Key == "" || p.Title == "" {
		return nil, fmt.Errorf("%w: key and title are required", ErrInvalidRegistration)
	}
	s := &spec{RegisterParams: p}
	switch def := p.Default.(type) {
	case int64:
		if err := checkInt(p, def); err != nil {
			return nil, err
		}
		s.kind = KindInt
	case bool:
		s.kind = KindBool
	case string:
		if p.Normalize == nil {
			return nil, fmt.Errorf("%w: %s needs a Normalize", ErrInvalidRegistration, p.Key)
		}
		if _, ok := p.Normalize(def); !ok {
			return nil, fmt.Errorf("%w: %s default is not valid", ErrInvalidRegistration, p.Key)
		}
		s.kind = KindString
	default:
		return nil, fmt.Errorf("%w: %s default must be an int64, a bool or a string", ErrInvalidRegistration, p.Key)
	}
	if p.Feature != "" && (s.kind != KindBool || !plans.KnownFeature(p.Feature)) {
		return nil, fmt.Errorf("%w: %s: a feature is for bool settings, and registered first", ErrInvalidRegistration,
			p.Key)
	}
	if p.PlanLimit != "" && (s.kind != KindInt || !plans.KnownLimit(p.PlanLimit)) {
		return nil, fmt.Errorf("%w: %s: a plan limit is for int settings, and registered first", ErrInvalidRegistration,
			p.Key)
	}
	return s, nil
}

func getSpec(key Key) (*spec, bool) {
	registryMtx.RLock()
	defer registryMtx.RUnlock()
	s, ok := registry[key]
	return s, ok
}

func registeredSpecs() []*spec {
	registryMtx.RLock()
	defer registryMtx.RUnlock()
	out := make([]*spec, 0, len(registered))
	for _, k := range registered {
		out = append(out, registry[k])
	}
	return out
}

// defaultString is the default value in its stored form.
func (s *spec) defaultString() string {
	switch def := s.Default.(type) {
	case int64:
		return strconv.FormatInt(def, 10)
	case bool:
		return strconv.FormatBool(def)
	case string:
		return def
	}
	return ""
}

// checkInt checks the bounds of an int setting: a cap or a maximum, and a
// default within them and on its step.
func checkInt(p RegisterParams, def int64) error {
	if (p.CapCategory == "" || p.CapKey == "") && p.Max == 0 {
		return fmt.Errorf("%w: %s needs an instance cap or a maximum", ErrInvalidRegistration, p.Key)
	}
	if def < p.Min || p.Max != 0 && def > p.Max {
		return fmt.Errorf("%w: %s default is out of its bounds", ErrInvalidRegistration, p.Key)
	}
	if p.Step < 0 || p.Step > 0 && def%p.Step != 0 {
		return fmt.Errorf("%w: %s default is not a multiple of its step", ErrInvalidRegistration, p.Key)
	}
	return nil
}
