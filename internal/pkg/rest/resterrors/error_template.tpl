
// GetMessage returns the localized message of the error.
func (x {{.enum.Name}}) GetMessage(locale ...i18n.Locale) string {
	loc := i18n.DefaultLocale
	if len(locale) > 0 {
		loc = locale[0]
	}

  switch (x) {
{{- range $rIndex, $value := .enum.Values }}
    case {{$value.PrefixedName}}:
      return loc.GetC(REST_ERRORS_CONTEXT, "{{index (splitn ":" 2 $value.Comment) "_1" | trim}}")
{{- end}}
  }
  return "N/A"
}

// GetStatus gets the http status code for the error.
func (x {{.enum.Name}}) GetStatus() int {
  switch (x) {
{{- range $rIndex, $value := .enum.Values }}
    case {{$value.PrefixedName}}:
      return {{index (splitn ":" 2 $value.Comment) "_0" | trim}}
{{- end}}
    default:
      return 500
  }
}

{{ range $rIndex, $value := .enum.Values }}
// New{{$value.PrefixedName}} creates a new error with the {{$value.PrefixedName}} type.
// {{$value.PrefixedName}} : {{index (splitn ":" 2 $value.Comment) "_1" | trim}}.
func New{{$value.PrefixedName}}(details ...string) *Error {
	return New({{$value.PrefixedName}}, details...)
}

{{- end}}
