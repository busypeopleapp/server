{{- /*
Template of the go-enum declarations of metrics: see README.md.

The enum's doc comment names its package and category:
    // metrics: <package>/<category>
Each value is a metric, its comment its declaration:
    name // type[label,label:int,label:bool](bucket,bucket){max series}: English help
type is counter, gauge, histogram or gaugefunc; labels, buckets (histograms
only) and max series are optional.
*/ -}}
{{- $keywords := list "break" "case" "chan" "const" "continue" "default" "defer" "else" "fallthrough" "for" "func" "go" "goto" "if" "import" "interface" "map" "package" "range" "return" "select" "struct" "switch" "type" "var" -}}
{{- $where := regexFind "metrics: *[a-z][a-z0-9_]*/[a-z][a-z0-9_]*" .enum.Comment -}}
{{- if not $where -}}{{ fail (printf "%s: its doc comment needs a line metrics: <package>/<category>" .enum.Name) }}{{- end -}}
{{- $pc := splitList "/" (trim (trimPrefix "metrics:" $where)) -}}
{{- $pkg := index $pc 0 -}}
{{- $cat := index $pc 1 }}

{{- $catVar := printf "_%s" (untitle .enum.Name) }}
// {{ $catVar }} declares the metrics of {{ .enum.Name }}: bp_{{ $pkg }}_{{ $cat }}_....
var {{ $catVar }} = metrics.RegisterPackage("{{ $pkg }}").RegisterCategory("{{ $cat }}")
{{ range $value := .enum.Values }}
{{- $c := trim $value.Comment }}
{{- $type := regexFind "^[a-z]+" $c }}
{{- $labels := trimAll "[]" (regexFind "\\[[^\\]]*\\]" $c) }}
{{- $help := index (splitn ": " 2 $c) "_1" | trim }}
{{- $handle := printf "%s%s" ($cat | camelcase) ($value.RawName | camelcase) }}
{{- $impl := untitle $handle }}
{{- $params := list }}
{{- $args := list }}
{{- range $l := splitList "," $labels }}
{{- if $l }}
{{- $parts := splitList ":" $l }}
{{- $name := index $parts 0 | camelcase | untitle }}
{{- if has $name $keywords }}{{ $name = printf "%sLabel" $name }}{{ end }}
{{- $kind := "string" }}
{{- if gt (len $parts) 1 }}{{ $kind = index $parts 1 }}{{ end }}
{{- if not (has $kind (list "string" "int" "bool")) }}{{ fail (printf "%s: label %s of unknown type %s" $value.PrefixedName (index $parts 0) $kind) }}{{ end }}
{{- $params = append $params (printf "%s %s" $name $kind) }}
{{- if eq $kind "int" }}{{ $args = append $args (printf "strconv.Itoa(%s)" $name) }}
{{- else if eq $kind "bool" }}{{ $args = append $args (printf "strconv.FormatBool(%s)" $name) }}
{{- else }}{{ $args = append $args $name }}{{ end }}
{{- end }}
{{- end }}
{{- $p := join ", " $params }}
{{- $a := join ", " $args }}

{{- if not (regexMatch "^(counter|gauge|histogram|gaugefunc)(\\[[a-z0-9_:,]*\\])?(\\([0-9.,e+-]*\\))?(\\{[0-9]+\\})?: \\S.*$" $c) }}
{{- fail (printf "%s: %q is not type[labels](buckets){max series}: help" $value.PrefixedName $c) }}
{{- end }}
{{- $buckets := trimAll "()" (regexFind "\\([^)]*\\)" (index (splitn ": " 2 $c) "_0")) }}
{{- $max := trimAll "{}" (regexFind "\\{[0-9]+\\}" (index (splitn ": " 2 $c) "_0")) }}
{{- if and $buckets (ne $type "histogram") }}{{ fail (printf "%s: buckets on a %s" $value.PrefixedName $type) }}{{ end }}
{{- if and $labels (eq $type "gaugefunc") }}{{ fail (printf "%s: a gaugefunc has no labels" $value.PrefixedName) }}{{ end }}
{{- $kind := "GaugeFunc" }}
{{- if eq $type "counter" }}{{ $kind = "Counter" }}{{ else if eq $type "gauge" }}{{ $kind = "Gauge" }}{{ else if eq $type "histogram" }}{{ $kind = "Histogram" }}{{ end }}

// {{ $handle }} is bp_{{ $pkg }}_{{ $cat }}_{{ $value.RawName }} ({{ $type }}): {{ $help }}.
var {{ $handle }} = {{ $impl }}{m: {{ $catVar }}.{{ $kind }}(metrics.Spec{
	Name: "{{ $value.RawName }}", Help: {{ printf "%q" $help }},
{{- if $labels }}
	Labels: []string{ {{- range $k, $l := splitList "," $labels }}{{ if $k }}, {{ end }}"{{ index (splitList ":" $l) 0 }}"{{ end -}} },
{{- end }}
{{- if $max }}
	MaxSeries: {{ $max }},
{{- end }}
{{- if $buckets }}
	Buckets: []float64{ {{- $buckets | replace "," ", " -}} },
{{- end }}
})}

type {{ $impl }} struct{ m *metrics.{{ $kind }} }
{{- if eq $type "counter" }}

// Inc adds one.
func (h {{ $impl }}) Inc({{ $p }}) { h.m.Add(1{{ if $a }}, {{ $a }}{{ end }}) }

// Add adds v, not negative.
func (h {{ $impl }}) Add(v float64{{ if $p }}, {{ $p }}{{ end }}) { h.m.Add(v{{ if $a }}, {{ $a }}{{ end }}) }
{{- else if eq $type "gauge" }}

// Inc adds one.
func (h {{ $impl }}) Inc({{ $p }}) { h.m.Add(1{{ if $a }}, {{ $a }}{{ end }}) }

// Dec removes one.
func (h {{ $impl }}) Dec({{ $p }}) { h.m.Add(-1{{ if $a }}, {{ $a }}{{ end }}) }

// Add adds v, negative to remove.
func (h {{ $impl }}) Add(v float64{{ if $p }}, {{ $p }}{{ end }}) { h.m.Add(v{{ if $a }}, {{ $a }}{{ end }}) }

// Set sets the value.
func (h {{ $impl }}) Set(v float64{{ if $p }}, {{ $p }}{{ end }}) { h.m.Set(v{{ if $a }}, {{ $a }}{{ end }}) }
{{- else if eq $type "histogram" }}

// Observe records a value.
func (h {{ $impl }}) Observe(v float64{{ if $p }}, {{ $p }}{{ end }}) { h.m.Observe(v{{ if $a }}, {{ $a }}{{ end }}) }
{{- if hasSuffix "seconds" $value.RawName }}

// Since records the time elapsed since start, in seconds.
func (h {{ $impl }}) Since(start time.Time{{ if $p }}, {{ $p }}{{ end }}) {
	h.m.Observe(time.Since(start).Seconds(){{ if $a }}, {{ $a }}{{ end }})
}
{{- end }}
{{- else }}

// Use sets how the value is computed when read; 0 until then.
func (h {{ $impl }}) Use(fn func() float64) { h.m.Use(fn) }
{{- end }}
{{ end }}
