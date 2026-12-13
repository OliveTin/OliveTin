package config

import (
	"slices"
	"strings"
)

// OliveTin passes each argument to the command as an environment variable
// named after the argument, in upper case. These names would replace
// variables that change how the shell, the dynamic linker or a language
// runtime behaves, so they cannot be used as argument names.
var reservedEnvironmentArgumentNames = []string{
	"PATH", "IFS", "HOME", "SHELL", "ENV", "BASH_ENV", "CDPATH", "PS4",
	"SHELLOPTS", "BASHOPTS", "PYTHONPATH", "PERL5LIB", "NODE_OPTIONS",
}

var reservedEnvironmentArgumentPrefixes = []string{"LD_", "DYLD_"}

// ArgumentEnvironmentName is the environment variable an argument is passed as.
func ArgumentEnvironmentName(argName string) string {
	return strings.TrimSpace(strings.ToUpper(argName))
}

// IsReservedEnvironmentArgumentName reports whether an argument with this name
// would override an environment variable that OliveTin does not allow
// arguments to set.
func IsReservedEnvironmentArgumentName(argName string) bool {
	envName := ArgumentEnvironmentName(argName)

	if slices.Contains(reservedEnvironmentArgumentNames, envName) {
		return true
	}

	return slices.ContainsFunc(reservedEnvironmentArgumentPrefixes, func(prefix string) bool {
		return strings.HasPrefix(envName, prefix)
	})
}
