package licences

import (
	"busypeople.tech/server/internal/pkg/licences"
)

// ListOutput lists the third-party packages the server ships.
type ListOutput struct {
	Licences []LicenceOutput `json:"licences" validate:"required,dive" description:"Third-party packages shipped, sorted by name"`
}

// LicenceOutput is a third-party package, with its licence.
type LicenceOutput struct {
	Name         string `json:"name"         validate:"required" description:"Name of the package"                                                                    example:"github.com/example/module"`
	Version      string `json:"version"      validate:"required" description:"Version shipped"                                                                        example:"v1.2.3"`
	Licence      string `json:"licence"      validate:"required" description:"SPDX licence expression: an identifier, or several joined with AND or OR"               example:"MIT"`
	Source       string `json:"source"                           description:"URL of the source of this version; empty when unknown"                                  example:"https://github.com/example/module/tree/v1.2.3"`
	Modification string `json:"modification"                     description:"What BusyPeople changed in the package, in English; empty when nothing"`
	Text         string `json:"text"         validate:"required" description:"Full text of the licences, then of the NOTICE files when there are some, in plain text"`
}

func getListOutput(list []licences.Licence) ListOutput {
	out := ListOutput{Licences: make([]LicenceOutput, 0, len(list))}
	for _, l := range list {
		out.Licences = append(out.Licences, LicenceOutput(l))
	}
	return out
}
