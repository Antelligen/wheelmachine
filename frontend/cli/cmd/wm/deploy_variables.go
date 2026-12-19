package main

import (
	"maps"
	"slices"
	"strings"

	"wheelmachine/frontend/cli/api"
)

// varFlag gathers wm deploy's --var: a deployment's own variables, each NAME=value - NAME= an empty one, and a value holding = or a
// comma as it is - repeated for more. What is given is checked once every flag is read (checked), in words that never say it
// back: the flag package would, and a value put where a name goes would be said with it.
type varFlag struct {
	values map[string]string
	// the first refusal, said once every flag is read
	refused string
}

func (v *varFlag) String() string { return "" }

func (v *varFlag) Set(given string) error {
	if v.refused != "" {
		return nil
	}
	name, value, ok := strings.Cut(given, "=")
	_, twice := v.values[name]
	switch {
	case !ok || name == "":
		v.refused = "--var is NAME=value, such as --var LOG_LEVEL=debug (NAME= for an empty value)"
	case !api.ValidSecretName(name):
		v.refused = "--var's NAME is capitals, digits and _, not beginning with a digit, at most 64: --var LOG_LEVEL=debug"
	case twice:
		v.refused = "--var " + name + " is given twice: give it once"
	default:
		if v.values == nil {
			v.values = map[string]string{}
		}
		v.values[name] = value
	}
	return nil
}

// The variables given - none, nil - or how they were refused; and one given with --secret as well refused: a name goes in one of
// the two.
func (v *varFlag) checked(secrets []string) (map[string]string, error) {
	if v.refused != "" {
		return nil, usagef("%s", v.refused)
	}
	for _, name := range slices.Sorted(maps.Keys(v.values)) {
		if slices.Contains(secrets, name) {
			return nil, usagef("%s is given with both --var and --secret: give it with one of them", name)
		}
	}
	return v.values, nil
}
