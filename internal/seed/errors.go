package seed

import (
	"fmt"
	"strings"
)

type errString string

func (e errString) Error() string {
	return string(e)
}

type validationErrors []string

func (e validationErrors) Error() string {
	if len(e) == 1 {
		return e[0]
	}
	return fmt.Sprintf("%d seed validation errors: %s", len(e), strings.Join(e[:min(5, len(e))], "; "))
}

func (e *validationErrors) add(format string, args ...any) {
	*e = append(*e, fmt.Sprintf(format, args...))
}
