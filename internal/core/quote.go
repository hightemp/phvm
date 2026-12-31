package core

import (
	"path/filepath"
	"strings"
)

// QuoteIniPath returns an ini string for a path passed with php -d. PHP parses
// an unquoted value as an expression, where ~ ( ) & and | are operators.
func QuoteIniPath(path string) string {
	if !strings.Contains(path, "'") {
		return "'" + path + "'"
	}
	// Single-quoted ini strings have no escapes; double-quoted ones do.
	return `"` + strings.ReplaceAll(filepath.ToSlash(path), `"`, `\"`) + `"`
}
