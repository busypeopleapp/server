package labelsrest

import (
	"context"
	"errors"
	"strconv"

	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
)

// Error maps the errors of labels to REST errors; other errors are
// returned as they are. Filter syntax errors carry `reason:` and
// `offset:` details, unknown names `category:` and `value:` ones.
func Error(ctx context.Context, err error) error {
	if restErr := RESTError(ctx, err); restErr != nil {
		return restErr
	}
	return err
}

// RESTError is the REST error of a labels error; nil for another error.
func RESTError(ctx context.Context, err error) *resterrors.Error {
	loc := locale.Get(ctx)
	if syntax, ok := errors.AsType[*labels.SyntaxError](err); ok {
		out := resterrors.NewInvalidRequest(filterErrorMessage(ctx, syntax.Err))
		out.Details = append(out.Details,
			"reason:"+filterErrorReason(syntax.Err), "offset:"+strconv.Itoa(syntax.Offset))
		return out
	}
	if unknown, ok := errors.AsType[*labels.UnknownError](err); ok {
		if unknown.Value == "" {
			out := resterrors.NewInvalidRequest(loc.Get("unknown label category"))
			out.Details = append(out.Details, "category:"+unknown.Category)
			return out
		}
		out := resterrors.NewInvalidRequest(loc.Get("unknown label value"))
		out.Details = append(out.Details, "category:"+unknown.Category, "value:"+unknown.Value)
		return out
	}
	switch {
	case errors.Is(err, labels.ErrNoSuchCategory):
		return resterrors.NewNotFound(loc.Get("label category does not exist"))
	case errors.Is(err, labels.ErrNoSuchValue):
		return resterrors.NewNotFound(loc.Get("label value does not exist"))
	case errors.Is(err, labels.ErrInvalidName):
		return resterrors.NewInvalidRequest(loc.Get(
			"invalid label name: 1 to 16 letters, digits, -, _ or ., starting with a letter or a digit"))
	case errors.Is(err, labels.ErrInvalidShort):
		return resterrors.NewInvalidRequest(loc.Get(
			"invalid label short name: 1 to 5 letters, digits, -, _ or ., starting with a letter or a digit"))
	case errors.Is(err, labels.ErrInvalidDescription):
		return resterrors.NewInvalidRequest(loc.Get("label description too long"))
	case errors.Is(err, labels.ErrInvalidColor):
		return resterrors.NewInvalidRequest(loc.Get("invalid label color: #rrggbb expected"))
	case errors.Is(err, labels.ErrInvalidPriority):
		return resterrors.NewInvalidRequest(loc.Get("invalid label category priority: 0 to 5 expected"))
	case errors.Is(err, labels.ErrInvalidPosition):
		return resterrors.NewInvalidRequest(loc.Get("invalid label value position"))
	case errors.Is(err, labels.ErrUsedName):
		return resterrors.NewConflict(loc.Get("label name already used"))
	case errors.Is(err, labels.ErrUsedShort):
		return resterrors.NewConflict(loc.Get("label short name already used"))
	case errors.Is(err, labels.ErrSeveralValues):
		return resterrors.NewConflict(loc.Get("a task or page has several values of this label category"))
	case errors.Is(err, labels.ErrSingleValue):
		return resterrors.NewInvalidRequest(loc.Get("one value only for this label category"))
	case errors.Is(err, labels.ErrTooManyLabels):
		return resterrors.NewInvalidRequest(loc.Get("too many labels"))
	case errors.Is(err, labels.ErrCategoryManagedByGroup):
		return resterrors.New(resterrors.LabelCategoryManagedByGroup)
	case errors.Is(err, labels.ErrInvalidLabel):
		return resterrors.NewInvalidRequest(loc.Get("invalid label: category::value expected"))
	}
	return nil
}

// filterErrorMessage is the translated message of a filter syntax error.
func filterErrorMessage(ctx context.Context, reason error) string {
	loc := locale.Get(ctx)
	switch {
	case errors.Is(reason, labels.ErrFilterTooLong):
		return loc.Get("label filter too long")
	case errors.Is(reason, labels.ErrFilterTooComplex):
		return loc.Get("label filter too complex")
	case errors.Is(reason, labels.ErrFilterTooDeep):
		return loc.Get("label filter nested too deep")
	case errors.Is(reason, labels.ErrFilterList):
		return loc.Get("invalid list in label filter")
	case errors.Is(reason, labels.ErrFilterName):
		return loc.Get("invalid name in label filter")
	case errors.Is(reason, labels.ErrFilterEnd):
		return loc.Get("unexpected end of label filter")
	}
	return loc.Get("unexpected text in label filter")
}

// filterErrorReason is the code of a filter syntax error.
func filterErrorReason(reason error) string {
	for code, err := range map[string]error{
		"too_long": labels.ErrFilterTooLong, "too_complex": labels.ErrFilterTooComplex,
		"too_deep": labels.ErrFilterTooDeep, "list": labels.ErrFilterList, "name": labels.ErrFilterName,
		"end": labels.ErrFilterEnd,
	} {
		if errors.Is(reason, err) {
			return code
		}
	}
	return "unexpected"
}
