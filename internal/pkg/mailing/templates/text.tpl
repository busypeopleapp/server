{{- if .Workspace}}{{.Workspace.Name}} · {{end}}BusyPeople
{{if .Label}}{{.Label}}
{{end}}
{{- if .Title}}
{{.Title}}
{{end}}
{{- if .Lead}}
{{.Lead}}
{{end}}
{{- range .Lines}}
{{.}}
{{end}}
{{- if .Facts}}
{{range .Facts}}{{.Label}}: {{.Value}}
{{end}}
{{- end}}
{{- if .Items}}
{{range .Items}}- {{if .At}}{{.At}}  {{end}}{{.Text}}{{if .Key}} [{{.Key}}]{{end}}{{if .Place}} ({{.Place}}){{end}}
{{if .Excerpt}}  "{{.Excerpt}}"
{{end}}{{end}}
{{- end}}
{{- if .More}}{{.More}}
{{end}}
{{- if .Choices}}
{{range .Choices}}{{.Text}}: {{.Link}}
{{end}}
{{- end}}
{{- if .Action}}
{{.Action.Text}}: {{.Action.Link}}
{{end}}
{{- if .Secondary}}{{.Secondary.Text}}: {{.Secondary.Link}}
{{end}}
{{- if .Notes}}
{{range .Notes}}{{.}}
{{end}}
{{- end}}
{{- if .Help}}
{{.Help.Text}}: {{.Help.Link}}
{{end}}
{{- if or .FooterNote .LegalText .ContactPreferences.Link}}
--
{{- if .FooterNote}}
{{.FooterNote}}
{{- end}}
{{- if .LegalText}}
{{.LegalText}}
{{- end}}
{{- if .ContactPreferences.Link}}
{{.ContactPreferences.Text}}: {{.ContactPreferences.Link}}
{{- end}}
{{- end}}
