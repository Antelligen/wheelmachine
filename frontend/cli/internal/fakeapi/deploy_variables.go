package fakeapi

import (
	"maps"
	"slices"

	"wheelmachine/frontend/cli/api"
)

// A deployment's own variables, as the API takes them as it is made: each a plain value by a variable's name, none given from
// Secrets as well - refused in the API's words before anything is made, never saying a value.
func variablesRefused(vars map[string]string, secrets []string) *Refusal {
	for _, name := range slices.Sorted(maps.Keys(vars)) {
		switch {
		case !api.ValidSecretName(name):
			return &Refusal{Status: 400, Code: "invalid_request", Detail: "a variable's name is capitals, digits and _, not beginning with a digit, at most 64: API_URL"}
		case slices.Contains(secrets, name):
			return &Refusal{Status: 400, Code: "invalid_request", Detail: name + " is given in both variables and secrets: give it in one of them"}
		}
	}
	return nil
}
