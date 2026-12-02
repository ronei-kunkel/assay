package impact

import (
	"os"
	"path/filepath"
	"strings"
)

// osStat is a test seam for file existence checks.
var osStat = os.Stat

func trimRoot(root, abs string) (string, bool) {
	rel, err := filepath.Rel(root, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}
