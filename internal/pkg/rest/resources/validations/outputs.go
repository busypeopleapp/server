package validations

import (
	"net/http"

	"busypeople.tech/server/internal/pkg/rest/route"
)

// Output represents a validation output.
type Output struct {
	Valid    bool     `json:"valid"`
	Messages []string `json:"messages,omitempty"`
}

// ScoreOutput represents an output with score.
type ScoreOutput struct {
	Output

	Score float32 `json:"score" validate:"min=0,max=1"`
}

//nolint:unused // Unused ... for now.
func outputResponse(valid bool, messages ...string) route.Response {
	return route.Response{
		StatusCode: http.StatusOK,
		Response: Output{
			Valid:    valid,
			Messages: messages,
		},
	}
}

func scoreOutputResponse(valid bool, score float32, messages ...string) route.Response {
	return route.Response{
		StatusCode: http.StatusOK,
		Response: ScoreOutput{
			Output: Output{
				Valid:    valid,
				Messages: messages,
			},
			Score: score,
		},
	}
}
