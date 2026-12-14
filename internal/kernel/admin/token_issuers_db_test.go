package admin_test

import (
	"strings"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

func namesMember(p adminapi.Problem, member string) bool {
	for _, f := range fieldsOf(p) {
		if f == member || strings.HasPrefix(f, member+".") || strings.HasPrefix(f, member+"[") || strings.HasPrefix(f, member+"/") {
			return true
		}
	}
	return false
}

var defaultAlgorithms = []string{"RS256", "ES256"}
