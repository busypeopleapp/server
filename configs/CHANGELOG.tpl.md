{{- /*
  Renders one release's commits as "### Type" sections, each split into
  "#### scope" sections. A commit with several scopes is listed under each of
  them; commits without a scope come first, right under the type heading.
  Skipped: "[skip ci]" commits and "wip" commits.
  Types are grouped case-insensitively ("Chore" and "chore" merge).
  Expects a dict with "groups" (the CommitGroups) and "url" (the repository URL).
*/ -}}
{{- define "commits" -}}
{{- $url := .url -}}
{{- $kept := list -}}
{{- range .groups -}}
{{- range .Commits -}}
{{- $subject := lower (trim .Subject) -}}
{{- /* git-chglog's contains and hasPrefix take the string first, unlike Sprig's. */ -}}
{{- $wip := or (eq $subject "wip") (hasPrefix $subject "wip ") (hasPrefix $subject "wip:") -}}
{{- if not (or $wip (contains .Subject "[skip ci]")) -}}
{{- $kept = append $kept . -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- $types := list -}}
{{- range $kept -}}
{{- $types = append $types (lower .Type) -}}
{{- end -}}
{{- range $type := $types | uniq | sortAlpha }}
### {{ upperFirst $type }}
{{ $scopes := list -}}
{{- range $kept -}}
{{- if eq (lower .Type) $type -}}
{{- if .Scope -}}
{{- range splitList "," .Scope -}}
{{- $scopes = append $scopes (trim .) -}}
{{- end -}}
{{- else -}}
- {{ .Subject }} ([{{ .Hash.Short }}]({{ $url }}/commit/{{ .Hash.Long }}))
{{ end -}}
{{- end -}}
{{- end -}}
{{- range $scope := $scopes | uniq | sortAlpha }}
#### {{ $scope }}
{{ range $kept -}}
{{- $own := list -}}
{{- range splitList "," .Scope -}}
{{- $own = append $own (trim .) -}}
{{- end -}}
{{- if and (eq (lower .Type) $type) (has $scope $own) -}}
- {{ .Subject }} ([{{ .Hash.Short }}]({{ $url }}/commit/{{ .Hash.Long }}))
{{ end -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
# Changelog
All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](http://keepachangelog.com/en/1.0.0/)
and this project adheres to [Semantic Versioning](http://semver.org/spec/v2.0.0.html).

{{ if .Versions -}}
<a name="unreleased"></a>

## [Unreleased]
{{ if .Unreleased.CommitGroups -}}
{{ template "commits" (dict "groups" .Unreleased.CommitGroups "url" .Info.RepositoryURL) }}
{{ end -}}
{{ end -}}

{{ range .Versions }}
<a name="{{ .Tag.Name }}"></a>

## {{ if .Tag.Previous }}[{{ .Tag.Name }}]{{ else }}{{ .Tag.Name }}{{ end }} - {{ if .Tag.Date.IsZero }}{{ now | date "2006-01-02" }}{{ else }}{{ datetime "2006-01-02" .Tag.Date }}{{ end }}
{{ template "commits" (dict "groups" .CommitGroups "url" $.Info.RepositoryURL) }}

{{- if .RevertCommits -}}
### Reverts
{{ range .RevertCommits -}}
- {{ .Revert.Header }}
{{ end }}
{{ end -}}

{{- if .NoteGroups -}}
{{ range .NoteGroups -}}
### {{ .Title }}
{{ range .Notes }}
{{ .Body }}
{{ end }}
{{ end -}}
{{ end -}}
{{ end -}}

{{- if .Versions }}
[Unreleased]: {{ .Info.RepositoryURL }}/compare/{{ $latest := index .Versions 0 }}{{ $latest.Tag.Name }}...HEAD
{{ range .Versions -}}
{{ if .Tag.Previous -}}
[{{ .Tag.Name }}]: {{ $.Info.RepositoryURL }}/compare/{{ .Tag.Previous.Name }}...{{ .Tag.Name }}
{{ end -}}
{{ end -}}
{{ end -}}
