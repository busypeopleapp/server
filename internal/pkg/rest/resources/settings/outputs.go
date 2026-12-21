package settings

import (
	"encoding/base64"
	"time"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/settings"
)

// SettingOutput represents a single setting in REST responses.
type SettingOutput struct {
	Key         string               `json:"key"                   description:"Unique key of the setting"                                                                     example:"common.insecure_mode" validate:"required"`
	Type        string               `json:"type"                                                                                                                              example:"bool"                 validate:"required,oneof=string uuid null_uuid uint8 uint16 uint32 uint64 int8 int16 int32 int64 float32 float64 bool time duration"`
	Default     string               `json:"default"               description:"Default value"                                                                                 example:"false"`
	Category    string               `json:"category"              description:"Category"                                                                                      example:"common"               validate:"required"`
	Title       string               `json:"title"                 description:"Short setting title"                                                                                                          validate:"required"`
	Description string               `json:"description,omitempty" description:"Setting description"`
	Warning     string               `json:"warning,omitempty"     description:"Warning message"`
	Public      bool                 `json:"public,omitzero"       description:"If setting is a public value"                                                                  example:"true"`
	Sensitive   bool                 `json:"sensitive,omitzero"    description:"If setting is a sensitive value"                                                               example:"true"`
	Multiline   bool                 `json:"multiline,omitzero"    description:"If a string value spans lines (a PEM key): edit it in a text area"                             example:"true"`
	Value       string               `json:"value"                 description:"Setting value as string, base64 encoded if sensitive"                                          example:"true"`
	LastEdited  *time.Time           `json:"last_edited,omitempty" description:"When the setting was last edited"`
	Min         *string              `json:"min,omitempty"         description:"Lowest value allowed, in the form of value (a duration in nanoseconds); absent when unbounded" example:"1"`
	Max         *string              `json:"max,omitempty"         description:"Highest value allowed, in the form of value; absent when unbounded"                            example:"100"`
	Values      []SettingValueOutput `json:"values,omitempty"      description:"The only values allowed, with their labels; absent when any value of the type goes"`
}

// SettingValueOutput is one of the values a setting can take.
type SettingValueOutput struct {
	Value string `json:"value"           description:"The value, in the form of the setting's value"                          example:"en_US" validate:"required"`
	Label string `json:"label,omitempty" description:"Translated label of the value; absent when the value speaks for itself"`
}

// PublicSettingOutput represents a single public setting in REST responses.
type PublicSettingOutput struct {
	Key   string `json:"key"   description:"Unique key of the setting" example:"common.insecure_mode" validate:"required"`
	Type  string `json:"type"                                          example:"bool"                 validate:"required,oneof=string uuid null_uuid uint8 uint16 uint32 uint64 int8 int16 int32 int64 float32 float64 bool time duration"`
	Value string `json:"value" description:"Setting value as string"   example:"true"                 validate:"required"`
}

// CategoryCountOutput represents the count of settings in a category.
type CategoryCountOutput struct {
	Key   string `json:"key"   description:"Category key"       example:"common" validate:"required"`
	Count uint64 `json:"count" description:"Number of settings" example:"5"`
}

// SettingsOutput represents a paginated list of settings in REST responses.
//
//nolint:revive // Name convention for resources
type SettingsOutput struct {
	List            []SettingOutput       `json:"list"              description:"List of settings"               validate:"required"`
	CountByCategory []CategoryCountOutput `json:"count_by_category" description:"Count of settings per category" validate:"required"`
}

// PublicSettingsOutput represents a list of public settings in REST responses.
type PublicSettingsOutput struct {
	List            []PublicSettingOutput `json:"list"             description:"List of settings"                                                                                                                                                                                                                                                                        validate:"required"`
	RealtimeEnabled bool                  `json:"realtime_enabled" description:"Whether live updates (the realtime socket) run on the instance; without them, clients poll and documents are saved as whole versions"`
	MailingEnabled  bool                  `json:"mailing_enabled"  description:"Whether the instance sends emails; without them, email preferences (notification and chat emails) are not offered"`
	PDFEnabled      bool                  `json:"pdf_enabled"      description:"Whether documents can be exported as PDF (a Gotenberg service is configured); without it, PDF exports answer 501"`
	AppMinVersions  map[string]string     `json:"app_min_versions" description:"The oldest version (major.minor.patch) the instance takes of each app kind that has a minimum: desktop, android, iphone, ipad, cli; the kinds without one are left out. An older app is answered 426 AppUpdateRequired, except here, on GET /monitoring/version and on DELETE /sessions" validate:"required"`
}

// CategoryOutput represents a single setting category in REST responses.
type CategoryOutput struct {
	Key         string `json:"key"                   description:"Unique key of the category" example:"common"                      validate:"required"`
	Title       string `json:"title"                 description:"Short category title"       example:"Common"                      validate:"required"`
	Description string `json:"description,omitempty" description:"Category description"       example:"Common application settings"`
}

// CategoriesOutput represents a list of setting categories in REST responses.
type CategoriesOutput struct {
	List []CategoryOutput `json:"list" description:"List of categories" validate:"required"`
}

// CategoryToOutput converts a category to its REST output representation.
func CategoryToOutput(c module.CategoryRegisterParams, loc i18n.Locale) CategoryOutput {
	title := c.Title
	if title != "" {
		title = loc.GetC(module.SETTING_CATEGORY_TITLE_CONTEXT, title)
	}
	description := c.Description
	if description != "" {
		description = loc.GetC(module.SETTING_CATEGORY_DESCRIPTION_CONTEXT, description)
	}
	return CategoryOutput{
		Key:         string(c.Key),
		Title:       title,
		Description: description,
	}
}

// SettingToOutput converts a setting to its REST output representation.
func SettingToOutput(s module.Setting, revealSensitive bool, loc i18n.Locale) SettingOutput {
	value := s.Value
	if s.Sensitive && !revealSensitive {
		value = "**************"
	} else if s.Sensitive {
		value = base64.RawURLEncoding.EncodeToString([]byte(value))
	}

	title := s.Title
	if title != "" {
		title = loc.GetC(module.SETTING_TITLE_CONTEXT, title)
	}
	description := s.Description
	if description != "" {
		description = loc.GetC(module.SETTING_DESCRIPTION_CONTEXT, description)
	}
	warning := s.Warning
	if warning != "" {
		warning = loc.GetC(module.SETTING_WARNING_CONTEXT, warning)
	}
	return SettingOutput{
		Category:    string(s.Category),
		Default:     s.Default,
		Description: description,
		Key:         string(module.FullKey(s.Category, s.Key)),
		LastEdited:  s.LastEdited,
		Public:      s.Public,
		Sensitive:   s.Sensitive,
		Multiline:   s.Multiline,
		Title:       title,
		Type:        string(s.Type),
		Value:       value,
		Warning:     warning,
		Min:         s.Lowest(),
		Max:         s.Highest(),
		Values:      SettingValuesToOutput(s.Options(), loc),
	}
}

// SettingValuesToOutput converts the values a setting can take to their REST
// output representation, labels translated; nil for none.
func SettingValuesToOutput(options []module.Option, loc i18n.Locale) []SettingValueOutput {
	if len(options) == 0 {
		return nil
	}
	res := make([]SettingValueOutput, 0, len(options))
	for _, o := range options {
		label := o.Label
		if label != "" {
			label = loc.GetC(module.SETTING_VALUE_CONTEXT, label)
		}
		res = append(res, SettingValueOutput{Value: o.Value, Label: label})
	}
	return res
}

// SettingToPublicOutput converts a public setting to its REST output representation.
func SettingToPublicOutput(s module.Setting) PublicSettingOutput {
	return PublicSettingOutput{
		Key:   string(module.FullKey(s.Category, s.Key)),
		Type:  string(s.Type),
		Value: s.Value,
	}
}
